# Error Handling

Error types, patterns, and handling strategies in Wormhole.

## Overview

Wormhole provides a structured error handling system with context preservation, retry classification, and type-safe error checking. All errors implement standard Go interfaces for `errors.Is` and `errors.As` compatibility.

## Error Types

### WormholeError

Core structured error type with rich context:

```go
type WormholeError struct {
    Code             ErrorCode         // Error categorization
    Message          string            // Human-readable description
    Retryable        bool              // Can this error be retried?
    StatusCode       int               // HTTP status code (if applicable)
    Provider         string            // Provider name (e.g., "openai", "gemini")
    Model            string            // Model name (e.g., "gpt-5.6")
    Details          string            // Additional context
    Cause            error             // Underlying error
    RetryAfter       time.Duration     // Provider retry hint when available
    ResponseMetadata *ResponseMetadata // Filtered HTTP response metadata, if available
}
```

**Error Codes:**

| Code | Description | Retryable |
|------|-------------|-----------|
| `AUTH_ERROR` | Authentication failures | No |
| `MODEL_ERROR` | Model not available | No |
| `RATE_LIMIT_ERROR` | Rate limit exceeded | Yes |
| `REQUEST_ERROR` | Invalid request | No |
| `TIMEOUT_ERROR` | Request timeout | Yes |
| `PROVIDER_ERROR` | Provider-side failure | Contextual |
| `NETWORK_ERROR` | Network issues | Yes |
| `VALIDATION_ERROR` | Input validation failed | No |
| `MIDDLEWARE_ERROR` | Middleware failure | Contextual |
| `UNKNOWN_ERROR` | Unclassified error | No |

### ModelConstraintError

Model-specific constraint violations:

```go
type ModelConstraintError struct {
    *WormholeError
    Constraint string  // e.g., "max_tokens", "context_length"
    Expected   any     // Expected value/range
    Actual     any     // Actual value received
}
```

**Example:**

```go
if err != nil {
    var merr *ModelConstraintError
    if errors.As(err, &merr) {
        log.Printf("Constraint %s: expected %v, got %v",
            merr.Constraint, merr.Expected, merr.Actual)
    }
}
```

### IncompleteGenerationError

OpenAI-compatible endpoints can exhaust the completion budget in private
reasoning before producing visible text. Wormhole returns a typed,
non-retryable `IncompleteGenerationError` instead of discarding the provider's
safe response metadata:

```go
var incompleteErr *types.IncompleteGenerationError
if errors.As(err, &incompleteErr) {
    log.Printf("reason=%s finish=%s request=%s", incompleteErr.Reason,
        incompleteErr.FinishReason, incompleteErr.RequestID)
}
```

The error preserves provider, model, request ID, finish reason, and token usage.
`ReasoningPresent` reports only whether reasoning was returned; reasoning content
is never retained on the error. A length stop classifies as
`ErrorClassTruncation` and is not retryable. Incomplete generation is a
request outcome, not provider-health evidence, so it does not count against
provider circuit breakers.

### ValidationError

Field-level validation failures:

```go
type ValidationError struct {
    *WormholeError
    Field      string  // Field name that failed validation
    Constraint string  // Validation rule violated
    Value      any     // The invalid value
}
```

**Example:**

```go
if err != nil {
    var verr *ValidationError
    if errors.As(err, &verr) {
        log.Printf("Field '%s' failed '%s': %v", verr.Field, verr.Constraint, verr.Value)
    }
}
```

### ValidationErrors

Collection of multiple validation errors:

```go
type ValidationErrors struct {
    *WormholeError
    Errors []*ValidationError
}
```

### MiddlewareError

Middleware operation failures:

```go
type MiddlewareError struct {
    Operation  string    // Operation being performed
    Middleware string    // Middleware name (e.g., "circuit_breaker")
    Cause      error     // Underlying error
    Timestamp  time.Time // When error occurred
}
```

## Error Checking

### Type Checking with errors.As

Extract specific error types from wrapped errors:

```go
// Check if error is a WormholeError
var wormholeErr *WormholeError
if errors.As(err, &wormholeErr) {
    log.Printf("Error code: %s, retryable: %v", wormholeErr.Code, wormholeErr.Retryable)
}

// Check for constraint violations
var constraintErr *ModelConstraintError
if errors.As(err, &constraintErr) {
    // Handle constraint-specific logic
}

// Check for validation errors
var validErr *ValidationError
if errors.As(err, &validErr) {
    // Handle field validation
}
```

### Predicate Functions

Use built-in type-checking helpers:

```go
import "github.com/garyblankenship/wormhole/v4/types"

if types.IsAuthError(err) {
    // Handle authentication failures
}

if types.IsRateLimitError(err) {
    // Handle rate limiting
}

if types.IsTimeoutError(err) {
    // Handle timeouts
}

if types.IsValidationError(err) {
    // Handle validation failures
}

if types.IsMiddlewareError(err) {
    // Handle middleware errors
}
```

### Error Comparison with errors.Is

Check for specific error instances:

```go
import "github.com/garyblankenship/wormhole/v4/types"

if errors.Is(err, types.ErrInvalidAPIKey) {
    // Prompt for new API key
}

if errors.Is(err, types.ErrRateLimited) {
    // Apply backoff
}

if errors.Is(err, types.ErrCircuitOpen) {
    // Wait for circuit to close
}
```

## Error Wrapping Patterns

### Basic Wrapping

```go
// Standard Go error wrapping
err := fmt.Errorf("operation failed: %w", originalErr)
```

### Wormhole Error Wrapping

```go
import "github.com/garyblankenship/wormhole/v4/types"

// Create a classified WormholeError while preserving the cause
err := types.WrapError(types.ErrorCodeAuth, "authentication failed", false, originalErr)

// Create with formatting
err := types.Errorff("auth for %s failed", originalErr, userID)

// Wrap existing error with context
err := types.WrapError(types.ErrorCodeProvider, "provider unavailable", true, originalErr).
    WithProvider("openai").
    WithModel("gpt-5.6").
    WithStatusCode(503)
```

### Context Builders

Add context to WormholeError:

```go
err := types.NewWormholeError(types.ErrorCodeModel, "model error", false).
    WithProvider("anthropic").
    WithModel("claude-sonnet-5").
    WithDetails("temperature out of range").
    WithStatusCode(400)
```

### Middleware Wrapping

Middleware preserves WormholeError types:

```go
// In middleware implementation
if err != nil {
    return wrapIfNotWormholeError(err, "circuit_breaker", "execute")
}

// wrapIfNotWormholeError preserves WormholeError
// Non-WormholeErrors become MiddlewareError
```

## Retry Strategies

### Provider Retry Configuration

```go
maxRetries := 5
retryDelay := 2 * time.Second
retryMaxDelay := 30 * time.Second

client := wormhole.New(
    wormhole.WithOpenAI(apiKey, types.ProviderConfig{
        MaxRetries:    &maxRetries,
        RetryDelay:    &retryDelay,
        RetryMaxDelay: &retryMaxDelay,
    }),
)
```

Retries are provider-transport behavior in v3. Configure them on
`types.ProviderConfig`, or use `wormhole.WithRetries` for client defaults.
Wormhole retries only requests the provider transport classifies as safe and
retryable; application-level fallback belongs on the request builder.

### Exhausted HTTP retries and recovery

`MaxRetries` counts retries after the initial request: `1` allows up to two
attempts, and `0` disables automatic retries. See
[retry budgets and key rotation](options.md#http-retries-and-key-rotation).

When an HTTP 429 exhausts the configured retry budget, inspect the returned
`*types.WormholeError` with `errors.As`. It retains the final response's HTTP
status and provider, a bounded copy of the upstream error body in `Details`,
and filtered `ResponseMetadata` containing the request ID and safe rate-limit
headers. These describe the **last failed attempt**, not the first one. If the
last attempt fails without an HTTP response, response metadata may be absent.

```go
var providerErr *types.WormholeError
if errors.As(err, &providerErr) {
    requestID := ""
    if providerErr.ResponseMetadata != nil {
        requestID = providerErr.ResponseMetadata.RequestID
    }
    slog.Warn("provider request failed",
        "error", providerErr,
        "request_id", requestID,
        "retry_after", providerErr.RetryAfter,
    )
}
```

`WormholeError` implements structured `slog` logging without emitting `Details`
or `Cause`. Treat `Details` and raw `err.Error()` output as potentially sensitive
upstream content, not safe production log messages.

`RetryAfter` preserves the provider hint even when transport waits are capped
by `RetryMaxDelay`; reaching that cap does not mean the full provider cooldown
has elapsed. Exhaustion alone does not close the client. After the provider
recovers, the same client and text builder can be reused: a later successful
response gets its own metadata without stale failure headers, and does not
mutate the earlier error. Respect provider retry hints, caller context, and any
configured circuit-breaker or routing policy before another application-level
attempt; this is not a guarantee of immediate recovery.

### Default Retryable Errors

The following errors are considered retryable by default:

| Error Type | Description |
|------------|-------------|
| HTTP 429   | Rate limit exceeded |
| HTTP 500   | Internal server error |
| HTTP 502   | Bad gateway |
| HTTP 503   | Service unavailable |
| HTTP 504   | Gateway timeout |
| HTTP 529   | Provider overloaded (`ErrorCodeProvider`) |
| HTTP 408   | Request timeout |
| `ErrTimeout` | Wormhole timeout error |
| `ErrRateLimited` | Wormhole rate limit error |
| Network errors | Connection failures |

`NotImplementedError` is non-retryable (`ErrorClassConfig`) and matched by
`types.IsNotSupportedError`. HTTP `403` maps to `ErrorCodeAuth`.

### Stream lifetime and failures

The provider HTTP timeout covers the full stream lifetime, including response
body reads. A nonpositive precise HTTP timeout disables that deadline; the
caller context still controls cancellation. There is no separate stream-timeout
API. Close the stream body when using direct HTTP/provider infrastructure.

SSE `event: error` frames are terminal even when their payload is empty or
opaque. Existing provider error transformations (including typed
`*types.WormholeError` chunks on Anthropic SSE `error` events) are preserved,
and cancellation closes the body once. `WithStreamIdleTimeout` emits a typed
timeout error (`types.IsTimeoutError` / `errors.Is(err, types.ErrTimeout)`),
`TypedTimeoutMiddleware` emits a timeout error chunk on mid-stream expiry,
`StreamAndAccumulate` returns `ctx.Err()` alongside partial text on
cancellation, and `StreamTrace` emits a terminal `StreamError` on context
cancellation as well as upstream failure. Wormhole does not automatically retry
after partial stream output. HTTP retry backoff clamps its deterministic delay
before applying jitter, then keeps the final delay positive and within the
maximum.

OpenAI Chat Completions and Anthropic streams accept up to 10 MiB of tool
argument fragments across all calls in one stream. If the next fragment would
exceed the budget, the SDK cancels the upstream request. Use
`errors.Is(chunk.Error, types.ErrStreamToolArgumentsLimit)` to recognize the failure.

A primary provider initialization error advances to the configured provider
fallback when the caller context is live. In automatic tool execution, starting
a handler commits the attempt. A later continuation failure returns to the
caller so a fallback cannot repeat the action. When client idempotency is
enabled, duplicates receive the recorded outcome while its entry is retained.

Caller cancellation stops fallback before additional provider/model work.
It also ends a wait for provider initialization. Concurrent requests share cold
provider construction, so canceling one wait leaves construction available to
other callers. `ProviderWithHandleContext(ctx, name)` exposes the same behavior
for direct provider access. Shutdown waits for outstanding factories to return
before cleaning up their results.
Circuit-breaker middleware treats caller cancellation as neutral; a provider
deadline while the caller context is live counts as failure.

#### Collecting interrupted streams

With `StreamAndCollect`, drain the returned chunk channel, or cancel its context,
before calling the result function: that function waits for collection to end.
An interrupted stream returns the partial `TextResponse` together with an error;
check both. Partial text and HTTP 200 response metadata do not mean generation
completed successfully. For example, a truncated OpenAI-compatible HTTP body
can preserve the received text while returning an error that matches
`io.ErrUnexpectedEOF` via `errors.Is`.

After a chunk has been delivered, Wormhole does not automatically retry or
switch to a fallback model/provider. An application-level retry is a new
request, not a continuation of the partial answer; decide how to present or
discard earlier output rather than blindly appending another generation.
Once the interrupted operation has ended and the upstream is healthy, the same
client and builder can issue a fresh request. Its response has fresh metadata
and does not mutate the retained partial result.

### Proxy error contract

The proxy emits bounded, sanitized messages and lowercase error codes, including
SDK fallback classifications. Raw upstream response bodies are not exposed.
Streaming handlers cancel upstream work on caller cancellation, encoding
failure, or write failure. After a write failure they stop emitting events,
including completion events and Chat `[DONE]`. For exhausted routes, see the
[proxy status and header rules](../guides/provider-fidelity.md#response-metadata).

#### Errors after streaming begins

For streamed `POST /v1/chat/completions`, HTTP 200 means the stream has started,
not that generation succeeded. If the upstream fails after the proxy has sent
response headers, the status cannot change. Instead, the proxy attempts to send a
sanitized SSE error frame and closes the stream without adding a successful
finish or `[DONE]`.
For example, an upstream HTTP body truncated after partial text produces:

```text
data: {"error":{"message":"upstream provider error","type":"api_error","code":"upstream_error"}}

```

Inspect each SSE payload for `error`, even after receiving text. Treat that
frame as a failed generation and retain any earlier text only as partial
output. Neither HTTP 200 nor EOF alone proves success. An unexpected EOF without
an error frame or normal completion is also incomplete, not a successful answer.

An SSE error frame requires a running proxy and a writable downstream connection.
A broken connection or process exit can prevent that final frame entirely. For
example, if the CLI's [shutdown deadline](../guides/local-daemon-launchd.md#graceful-shutdown-and-active-streams)
expires while generation is stalled, it can exit nonzero and truncate the
stream without an SSE error, finish reason, or `[DONE]`. Handle transport errors
as well as SSE errors; retain earlier text only as partial output, even when
HTTP 200 and no error payload were received.

If the proxy is still running, a fresh request can reuse it after the upstream
recovers. If it exited, restart it before reconnecting. A new request does not
resume the failed generation or append to its partial answer automatically.

For streamed `POST /v1/chat/completions`, disconnecting the downstream HTTP
client cancels the request context and closes the upstream response body; the
proxy need not be restarted. A later request through the same proxy can stream
a fresh answer with its own request metadata and normal completion. This is a
new generation, not resumption of the disconnected stream. Cancellation does
not guarantee that a remote provider has stopped computing or billing, nor can
the disconnected client rely on receiving a final error or `[DONE]` event.

### Fallback Routing

Provider or model fallback is explicit request behavior, separate from
transport retry:

```go
response, err := client.Text().
    Using("openai").
    Model("gpt-5.6").
    WithFallback("gpt-5-mini").
    WithProviderFallback(wormhole.TextRoute{Provider: "anthropic", Model: "claude-sonnet-5"}).
    Prompt("Summarize this report.").
    Generate(ctx)
```

For `Stream(ctx)`, routes run in order: the primary model, model fallbacks, then
provider fallbacks. An open error, an error before the first chunk, or closure
before any chunk permits fallback while the caller context remains live. Every
delivered chunk commits the attempt, including metadata-only chunks. Later
errors are forwarded once and end that stream.

When multiple configured routes all fail before delivery, the stream emits one
aggregate error chunk. Its message is `all stream attempts failed before emitting a chunk`.
`errors.Is` and `errors.As` can inspect every underlying attempt. Use `errors.As` with an
`interface{ StreamAttemptErrors() []error }` target to obtain a copied slice of
underlying failures in attempt order.

For a single route, check the error returned by `Stream(ctx)` first. Capability
validation or provider acquisition can fail before a channel is returned. A
single-route failure reported through the channel retains its original error. Attempt
tracing reports a start and outcome for each attempted route. Stream tracing
reports starts for opened streams and one final outcome for the overall
operation, unless the caller cancels.

### Retry After

Get suggested retry delay from error:

```go
import "github.com/garyblankenship/wormhole/v4/types"

// GetRetryAfter returns a suggested delay, or 0 when the error is not retryable.
// It prefers a provider-supplied hint when present, then falls back to
// code-based defaults (rate limit 30s, network 5s, timeout 10s).
delay := types.GetRetryAfter(err)
if delay > 0 {
    log.Printf("Retry suggested after %v", delay)
    time.Sleep(delay)
}
```

#### Provider retry hints

HTTP providers normalize `Retry-After` and rate-limit reset headers onto the
error as `WormholeError.RetryAfter`. `GetRetryAfter` (above) returns this value
when it is positive before falling back to code-based defaults.

```go
var werr *types.WormholeError
if errors.As(err, &werr) && werr.RetryAfter > 0 {
    time.Sleep(werr.RetryAfter)
}
```

To parse a delay from raw response headers yourself, use
`types.ParseRetryAfterHeader`. It reads `Retry-After` (integer seconds or an
HTTP-date) and then `x-ratelimit-reset-requests` (integer seconds or a Go-style
duration such as `1m26.4s`), returning `0` when no usable hint is present:

```go
delay := types.ParseRetryAfterHeader(resp.Header, time.Now())
err = werr.WithRetryAfter(delay) // copy-style setter; returns a new *WormholeError
```

### Configuring Provider Retries

```go
client := wormhole.New(
    wormhole.WithOpenAI(os.Getenv("OPENAI_API_KEY")),
    wormhole.WithRetries(3, time.Second),
)
```

`WithRetries` sets the client default for providers that do not specify
`ProviderConfig.MaxRetries` or `ProviderConfig.RetryDelay`. Set `MaxRetries` on a
provider config when one provider needs different behavior.

## Error Creation Patterns

### Predefined Errors

Use predefined errors for common cases:

```go
import "github.com/garyblankenship/wormhole/v4/types"

var (
    ErrInvalidAPIKey    = types.ErrInvalidAPIKey
    ErrMissingAPIKey    = types.ErrMissingAPIKey
    ErrModelNotFound    = types.ErrModelNotFound
    ErrRateLimited      = types.ErrRateLimited
    ErrTimeout          = types.ErrTimeout
    ErrCircuitOpen      = types.ErrCircuitOpen
)
```

### Provider Error Creation

Convert HTTP status codes to WormholeErrors:

```go
import "github.com/garyblankenship/wormhole/v4/types"

statusCode := 429
err := types.HTTPStatusToError(statusCode, responseBody)
// Returns ErrRateLimited (retryable)
```

### Custom Error Creation

```go
import "github.com/garyblankenship/wormhole/v4/types"

// Simple error
err := types.NewWormholeError(
    types.ErrorCodeAuth,
    "invalid credentials",
    false, // not retryable
)

// Error with cause
err := types.NewWormholeError(
    types.ErrorCodeNetwork,
    "connection failed",
    true, // retryable
).WithCause(originalErr)

// Fully specified error
err := &types.WormholeError{
    Code:       types.ErrorCodeModel,
    Message:    "model not supported",
    Retryable:  false,
    StatusCode: 400,
    Provider:   "custom",
    Model:      "my-model",
    Details:    "requires v2 API",
    Cause:      nil,
}
```

## Best Practices

### DO

- Use `errors.As` for type checking
- Wrap errors with context at each layer
- Check `Retryable` field before retrying
- Use structured error types for domain-specific errors
- Preserve original error as `Cause`

### DON'T

- Use `errors.Is` for type checking (use `errors.As`)
- Ignore `WormholeError` context
- Retry non-retryable errors indefinitely
- Create generic errors without context
- Discard original errors when wrapping

### Error Handling Pattern

```go
func DoWork() error {
    // ... work ...
    if err != nil {
        // Wrap with context
        return types.WrapError(types.ErrorCodeProvider, "work failed", true, err).
            WithProvider("openai")
    }
    return nil
}

// Caller
if err := DoWork(); err != nil {
    var werr *types.WormholeError
    if errors.As(err, &werr) && werr.Retryable {
        // Retry logic
    } else {
        // Handle fatal error
    }
}
```

## See Also

- [Providers](../providers/anthropic.md) - Provider-specific error handling
