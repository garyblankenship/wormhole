# Changelog

## v4.1.2 (2026-12-12)

### Fixes
- Preserve large numbers and precise decimals in structured results, tool arguments and proxy requests. Values that would lose precision can now arrive as `json.Number`.
- Stop automatic tool execution on incomplete turns, enforce tool choice before dispatch and reuse validated tool output across agent callbacks.
- Reject input overrides and reordering in `GenerateBatched` so embeddings stay aligned with the caller's inputs.
- Isolate cached responses and idempotent replays by request and caller. Prevent late requests from changing a newer circuit breaker cycle.
- Bound retained tool and proxy stream data, and guard discovery cache reads and updates against oversized or stale entries.

## v4.1.1 (2026-12-12)

### Fixes
- Keep model-cache memory and disk publications aligned, and prevent an in-flight discovery fetch from undoing a cache clear.
- Preserve a timeout error when a streaming consumer falls behind. Bound proxy JSON response writes.
- Reject provider HTTP redirects to prevent credentials from being forwarded. Configure provider URLs to point directly to the intended endpoint.

## v4.1.0 (2026-12-04)

### Features
- Report total provider usage across automatic tool runs in `TextResponse.OperationUsage`. Failed runs expose counts through `ToolRunError`; `TextResponse.Usage` still describes the final response.
- Add typed inline reference images and token usage for Gemini image generation. Adapters that do not support reference images reject them before sending a request.
- Add the narrower `types.TextAdapter` interface for text and streaming consumers. Export Ollama's `ModelsResponse` and `ModelInfo` so callers can name the model-list result.

### Fixes
- Distinguish missing usage from explicitly reported zero across OpenAI-compatible, Anthropic, Gemini, Ollama, and Codex responses. Preserve cache and reasoning counts where reported.
- Stop retrying explicit `insufficient_quota` errors. Return the upstream error instead of retrying earlier than `Retry-After` when the wait exceeds the configured cap or request deadline.
- Keep Codex and `WithLocalOpenAI` retries opt-in through per-route configuration, even when a global retry budget is set.

## v4.0.0 (2026-12-02)

### Breaking changes
- The Go module and imports move to `github.com/garyblankenship/wormhole/v4`. See the [v4 migration guide](docs/v4-migration.md).
- Provider-decoded numbers in untyped tool arguments use `json.Number` instead of `float64`. Use `Int64()` or `Float64()` and handle conversion errors, or use typed tools.

### Features and fixes
- Configure stable proxy model names with repeatable `--model-alias NAME=PROVIDER/MODEL` flags. Aliases appear in `/v1/models` even if their provider catalog is unavailable.
- Reject missing, duplicate, and out-of-range embedding results before caching them. The proxy returns HTTP 502 for malformed upstream results.
- Bound proxy SSE writes and flushes. Cancel OpenAI Chat Completions and Anthropic streams when cumulative tool arguments exceed 10 MiB.
- Fall back after primary provider initialization failures. Once an automatic tool handler starts, do not replay the attempt on a fallback. Snapshot the offered tools and their handlers for the run.
- Stop non-idempotent HTTP requests on transport failure by default; an explicit retry budget opts back into transport replay. Retryable HTTP responses still use the configured budget.
- Enforce memory-cache capacity even when an entry has an empty key.

## v3.7.1 (2026-11-19)

### Fixes
- **Proxy & configuration:** Route custom configured providers via `provider/model` prefixes; cancel active SSE streams on `Shutdown` with a bounded fallback context for client cleanup; reject `"input": null` on `/v1/embeddings` and prefix-only models (such as `openai/`) with `400`; populate fallback IDs/timestamps, response metadata headers, and stream creation error logs on `/v1/responses`; reject negative duration environment variables in `config`.
- **Core SDK & builders:** Copy caller slices in `EmbeddingsRequestBuilder.Input` and clear pooled slices before returning to `sync.Pool`; guard spent `EmbeddingsRequestBuilder` setters and `Validate()`; snapshot `BatchBuilder` requests before worker fan-out; emit typed timeout errors from `WithStreamIdleTimeout` and exit promptly on context cancellation; propagate `ctx.Err()` in `StreamAndAccumulate`; emit terminal `StreamError` on cancellation and populate pre-chunk failure metadata in `StreamTrace`; isolate fallback routes from primary `BaseURL` overrides; forward `AudioFormat` through `SpeechToTextBuilder.Transcribe` to OpenAI STT; allocate `SimpleFactory.WithCache` lazily inside the option closure.
- **Tooling & safety:** Preserve started tool handler errors and adaptive latency recording on cooperative cancellation/timeout; persist client-configured per-tool circuit breakers (`WithToolSafetyConfig`) across `Text().Generate()` and `Agent().Run()`; preserve comma-containing `pattern=` and `default=` struct tags without semicolons; allow adaptive tool batches to scale workers up to `AdaptiveMaxCapacity`; guard `ToolRegistry.Register` against `nil` definitions; detach caller `Messages` slices in `ToolExecutor.ExecuteWithTools`.
- **Concurrency, middleware & discovery:** Serialize `DiscoveryService.StartBackgroundRefresh` against `Stop()` and treat non-positive `RefreshInterval` as disabled; enforce `DiscoveryConfig.OfflineMode` on fallback cache hits and `RefreshModels`; include `baseURL` in `GeminiFetcher.AccountDiscriminator`; emit timeout error chunks on mid-stream `TypedTimeoutMiddleware` expiry; add nil response/usage guards in `ProviderLoggingMiddleware`; prevent nil-stream goroutine leaks in `withMeasuredStream`; emit cumulative Prometheus histogram buckets; aggregate external metrics across `error_type` labels, wire configured error-rate parameters into `AdjustCapacity`, and enforce `MaxModelStates` when `IdleStateTTL <= 0`; honor `JSONCleaningMiddleware` provider allowlists and sync `resp.Data`; defer cleanup on factory panics in `initializeCachedProvider`; preserve errors in `TypedLoggingMiddleware.ApplyStream` when `LogErrors` is false.
- **Types, shared providers & Ollama:** Mark `types.NotImplementedError` non-retryable and tighten `IsNotSupportedError`; accept `[]uint16` in `WithTLSConfigParam("cipher_suites", ...)`; skip unexported and `json:"-"` struct fields in `ObjectSchema.Validate`; implement `Close()` and `SupportedCapabilities()` on `types.ProviderWrapper`; map HTTP `529` to `ErrorCodeProvider` and HTTP `403` to `ErrorCodeAuth` in `HTTPStatusToError`; clone maps in `ProviderConfig` value builders; send explicit `"stream": false` in Ollama `Text` and `PullModel`, reject unsupported tools explicitly, and merge `DefaultProviderOptions`/`ProviderOptionsByModel`.
- **OpenAI, Anthropic & Gemini:** Clone Gemini streaming warning slices to eliminate a data race; support `json.RawMessage` schemas, coalesce adjacent `function`+`user` turns, normalize prefixed `gemini-3` model names for `thoughtSignature`, fall back to `toolCall.Function`, and populate/validate `Gemini.Structured()` responses; omit illegal empty text blocks, fall back to `ToolMessage.Error`, default `nil` tool schemas, clone `ResponseMetadata`, and emit typed SSE error chunks in Anthropic; restrict OpenAI Chat Completions markdown JSON extraction to whole-block JSON so prose is preserved, separate Responses API refusals and handle `response.refusal.delta`/`response.failed`, honor `ProviderOptions["stream_options"]` overrides and `nil`, and replace an unchecked `FileReferenceMedia` type assertion.

## v3.7.0 (2026-11-17)

### Features

- Add `ProviderWithHandleContext(ctx, name)`. A canceled caller can stop waiting for a cold provider while other callers reuse the same initialization.

### Fixes and efficiency
- Validate single-route streaming requests once. Unsupported requests still fail before provider acquisition.
- Expose ordered causes from exhausted stream routes through `StreamAttemptErrors() []error`. The proxy uses the final failure for status, retry hints and Responses error codes while keeping the client message safe.
- Reduce copying when collecting tool arguments, accumulating Gemini citations and rendering Chat stream extensions. Write each Chat SSE frame in one call.

## v3.6.1 (2026-11-04)

### Fixes and efficiency
- Compile streaming-transform extraction paths once per transformer instead of re-splitting path strings and allocating parse errors for every SSE chunk.
- Reuse the decoded stream event object for `provider_usage` fidelity metadata on the OpenAI-compatible path instead of unmarshaling every chunk a second time; unknown usage fields still pass through, and the streaming contract is now pinned by a test.

## v3.6.0 (2026-11-02)

### Features
- Add an explicit account-bound Codex provider for text generation and streaming, with bounded credential parsing and zero retries by default.
- Add a synchronous, bounded HTTP-attempt callback for request observability.

### Fixes
- Stop HTTP retries when the request context is already canceled.
- Preserve typed Z.AI reasoning controls in OpenAI-compatible requests and configure the Z.AI profile default.

### Compatibility notes
- Module path and provider interface remain unchanged. No new dependencies.
- Codex authentication does not refresh credentials or verify token signatures. Local fixtures do not establish live-provider access or behavior.

## v3.5.0 (2026-10-31)

### Features
- Add opt-in bounded coordination of overlapping typed response-cache fills with caller-supplied effective identity, isolated stored entries, detached responses, and independent waiter cancellation. Coordination remains disabled by default; callers must supply a nonempty identity and positive in-flight limit.

### Fixes and efficiency
- Preserve stream text, reasoning, refusal, tool deltas and terminal frames; close blocked provider response bodies on cancellation and measure the complete streaming lifecycle.
- Collect text streams and SSE frame data with linear accumulation; incrementally decode streamed custom-tool input while retaining final JSON semantics.
- Reuse validated tool-result JSON in automatic tool loops while preserving typed public results, output limits, and errors.
- Index memory-cache expiration, use circular adaptive-latency samples, and bound disk-catalog reloads without extending the original catalog lifetime.
- Correct model-discovery pagination, endpoint/account isolation, Gemini token limits and OpenRouter provider identity.
- Preserve injected HTTP-client ownership, close owned idle transports outside cache locks, and honor TLS handshake settings.
- Harden tool circuit-breaker reservations, typed enum constraints, builder snapshots, nil batch requests and rate-limiter shutdown.
- Classify authorization failures separately from exhausted quota and transient rate limits.

### Compatibility notes
- Module path and provider interface remain unchanged. No new dependencies.
- Enum alternatives may include words such as `required`; constraints following `enum=` must use semicolons (for example, `tool:"enum=optional,required;required"`). Numeric and boolean enum alternatives are emitted with their field types.
- Cache-fill identity must include the effective credential, tenant, route and other context-dependent behavior. Missing identity or full in-flight capacity bypasses sharing; failed or canceled leaders do not determine waiter outcomes.
- Efficiency changes are supported by local regression checks; no live-provider throughput, latency or billing gains are claimed.

## v3.4.0 (2026-10-23)

- Add supported OpenAI-compatible HTTP-client injection; injected clients remain caller-owned and all requests use the supplied transport.
- Add optional nonstreaming Chat Completions generation evidence with exact bounded response bodies, all original choices/function calls, response metadata and presence-aware usage.
- Derive normalized output and untrusted wire evidence from one request; preserve complete bodies when normalization fails. Other API families and streaming evidence are unsupported.
- Document custom-provider factory adoption without builder fallback or orchestration changes.

## v3.3.0 (2026-10-22)

### Features
- Add `StreamAndCollect` with detached full-response collection, including usage trailers and terminal errors.
- Add cache-aware usage cost estimates with explicit prompt accounting and unknown-price categories, without changing existing `EstimateCost` behavior.
- Add `wormholetest.NewScriptedProvider` for ordered offline text and stream fixtures.
- Add response-scoped provider request IDs, status codes, filtered headers, and response warnings without changing the provider interface.
- Preserve provider cache accounting, including cache-write lifetime breakdowns, and support explicit OpenAI Responses prewarming that bypasses local response memoization.
- Preserve explicit reasoning controls and add `IncludeThoughts` for summary visibility separately from generation settings.
- Combine structured output with caller-controlled application tool turns, including a validated synthetic-result-tool fallback and typed `ToolCallsRequiredError` from `GenerateAs`.
- Normalize provider-returned sources and citations, with optional UTF-8 byte ranges and provider annotations retained for details that cannot be normalized.
- Accept references to files already owned by a registered provider, validate native representations, and prevent references crossing incompatible fallback routes.
- Add opt-in proxy response extensions for metadata, usage details, sources, citations, and warnings, plus explicit structured-tools and prewarm controls.
- Register eligible local OpenAI-compatible profiles only when their documented base-URL environment variable is explicitly set; forward compatible proxy `thinking` and `chat_template_kwargs` controls.

### Fixes
- Bound local schema validation, reject unsupported assertions clearly, and preserve application tool names that prefix the structured-result tool.
- Keep upstream success statuses in response metadata while returning gateway errors for malformed provider responses.
- Preserve generation on malformed optional citations, expose OpenAI reasoning summaries, and keep streamed source IDs stable across content items.
- Recognize supported numeric zero values consistently for explicit cache prewarming.

### Documentation
- Document application controls, tools-plus-JSON round trips, provider limitations, and unchanged provider-bridge boundaries in the [provider fidelity guide](docs/guides/provider-fidelity.md).
- Keep local endpoint setup explicit and use exact server model IDs.

### Compatibility notes
- Structured requests now reject missing schemas, unsupported schema assertions and malformed definitions before provider I/O, and validate final results locally. Applications relying on previously ignored constraints must use the documented supported subset.
- Tools-mode final results use the reserved `__wormhole_structured_output` name; update custom wire fixtures rather than relying on the previous synthetic tool name.

### Release scope
- `/v3` SDK and proxy feature release; module path and provider interface stay unchanged. The date records local preparation; publication is tracked separately by the Git tag and GitHub release.
- No live-provider performance or billing verification is claimed.

## v3.2.0 (2026-10-13)

### Features
- OpenRouter: add direct Jev Decisions requests with typed noul, choice and score answers, probabilities and confidence, plus request and response validation.
- Structured output: add `ProviderOptions`, `Reasoning` and `TopP` builder controls.
- Proxy: accept and forward Chat Completions `reasoning_effort` through the existing provider reasoning controls.

### Fixes
- Harden SDK lifecycle, structured schema handling and request cancellation.
- Repair example provider setup, terminal stream handling, tool results and diagnostic output; allow the OpenAI-compatible example endpoint to be configured with `VLLM_BASE_URL`.

### Other
- Add the SDK tour and focused regression coverage for the new request controls and Decisions adapter.
- Document the separate Jev router and direct Decisions workflows, and refresh example usage guidance.

## v3.1.0 (2026-10-04)

SDK and proxy hardening release: provider-scoped model lookup, exact
schema-number validation, occurrence-based tool message pairing, terminal
SSE error handling, tool stream wire-index accumulation under the published
fragments-consumed contract, strict structured-output schemas, idempotency
panic safety, lifecycle and provider-state fixes, generation cancellation
discipline, agent loop guarantees, tool executor policies and output limits,
typed schema generation via encoding/json rules, proxy auth and stream
hardening.

### Fixes
- CLI: return failure when proxy shutdown fails.
- Providers: preserve streaming completion and usage contracts.
- Types: provider-scoped model lookup and exact schema-number validation.
- Providers: occurrence-based tool message pairing and bounded retry delays.
- Stream: treat SSE error frames as terminal.
- Providers: tool stream indices and strict structured-output schemas,
  including pre-HTTP rejection of permissive objects and omitted required
  fields.
- Core: lifecycle, provider state, idempotency, and cache semantics.
- Core: cancellation discipline, prompt preparation, agent loop guarantees,
  and step-limit results that retain accumulated history.
- Tools: executor policies, admission bounds, normalized per-tool breakers,
  raw JSON tool results, and typed schema generation via encoding/json rules.
- Proxy: case-insensitive auth schemes with constant-time token comparison,
  bounded error responses, and stream cancellation on write failure.
- Stream: honor published stream contracts for fragments and cancellation.

### Documentation
- Document hardened SDK and proxy behaviors, including raw JSON results,
  strict nullable fields, live tool deltas, proxy fallback codes, and TLS
  deployment guidance.

### Other
- Bump testify to v1.12.1.
- Scope gocyclo and dupl lint exclusions for linear dispatchers.

## v3.0.2 (2026-08-29)

### Features
- Types: add `IncompleteGenerationError` with truncation classification.

### Fixes
- Server: skip non-portable tool types instead of rejecting.
- Health: keep health check callbacks stable during each background sweep.

## v3.0.1 (2026-08-01)

### Fixes
- Proxy: make the existing effective 1 MiB request-header ceiling explicit in
  server configuration.
- Discovery: keep live cache entries scoped to exact provider and account keys,
  serialize persistence and cleanup admission with clear and close, remove only
  verified owned shards while preserving oversized shards (>32 MiB) as
  unverified user data, bound catalog responses at 32 MiB, and treat nonpositive
  cleanup intervals as disabled.
- Tool execution: prevent canceled calls from starting handlers or leaking
  permits, and exclude handlers canceled before start from adaptive latency
  samples.

### Documentation
- Document the proxy's best-effort model catalog behavior and add a v1.24.0
  `pkg/`-layout path to the v3 migration guide.

### Other
- Pin GoReleaser v2.17.1, make module-tidiness checks non-mutating, and run
  preparation gates before publishing a release.

## v3.0.0 (2026-07-31)

### Purpose
- Focus v3 on a typed, application-facing provider bridge for generation,
  streaming, structured output, tool calling, embeddings, reranking, audio, and
  images. Provider administration and resource management remain with the
  official provider SDKs.

### Breaking changes
- v3 module path: import `github.com/garyblankenship/wormhole/v3`; see
  [the v3 migration guide](docs/v3-migration.md).
- Remove legacy any-typed middleware, retry and load-balancing middleware,
  public PID controls, raw provider access, deprecated discovery journal APIs,
  and unsupported tool resource-isolation settings. Typed provider middleware,
  provider retry config, fallback routing, adaptive concurrency, and provider
  handles are the supported replacements.

### Features
- Idempotency: expose `WithIdempotencyMaxEntries` and
  `GetIdempotencyCacheStats` for the bounded cache, whose finite default remains
  10,000 entries.
- Metrics: bound enhanced per-label aggregation with `MaxLabelSets` (default
  1,000), aggregate excess label sets into global metrics, and export overflow
  telemetry.
- Provider conformance: add opt-in stream-cancellation checks through
  `CheckStreamCancellation`.

### Fixes
- Idempotency: evict only completed entries at capacity and return a retryable
  HTTP 503-classified error before provider execution when all entries are
  in-flight.
- Tool execution: share one client-owned admission budget across text and agent
  loops, reject more than 32 tool calls per provider response, and bound queue
  admission with the existing 30-second default.
- Provider ownership: require releasable `ProviderWithHandle` leases for direct
  provider access so idle providers remain eligible for cache eviction.

## v2.4.0 (2026-07-30)

### Features
- Metrics: expose typed rerank statistics through `GetRerankStats()` and
  include rerank in aggregate snapshots and reset behavior.

### Fixes
- Request lifecycle: begin idempotency response TTLs at owner completion and
  keep matching in-flight requests coalesced; deprecate raw `Provider()` access
  in favor of releasable `ProviderWithHandle()` ownership.
- Shutdown and transport: keep cleanup draining after a caller-local shutdown
  timeout, reject late provider construction, preserve raw-request replay and
  cancellation, and rebuild multipart bodies independently for retries.
- Streaming fallback: preserve the underlying attempt errors for inspection
  while keeping provider details out of the public aggregate message.
- Metrics: make token and concurrency controls behavioral, preserve the live
  in-flight gauge across reset, use canonical structured label identity with
  valid escaped Prometheus labels, and return detached provider snapshots.
  `GetAllStats()` and `JSONExporter()` per-label keys now use canonical named
  labels instead of the collision-prone colon-delimited v2 format; consumers
  should treat keys as opaque or read the embedded identity fields.
- Provider requests: prepare repaired messages once before payload selection,
  remove the unused OpenAI Responses raw decode, and bound pooled response
  buffers while preserving the 32 MiB response limit.

### Performance
- Metrics: avoid constructing an unused label bucket on steady-state
  label-aggregation hits.

### Documentation
- Refresh current provider examples to OpenAI `gpt-5.6`, Anthropic
  `claude-sonnet-5`, Gemini `gemini-3.6-flash`, and the corresponding
  OpenRouter route IDs.

## v2.3.0 (2026-07-22)

### Features
- Anthropic: add opt-in typed cache control for native tool definitions, including default and one-hour TTLs, explicit marker placement, and pre-request validation.

### Fixes
- Errors: preserve direct and wrapped validation-error classification through middleware and default retry handling.

## v2.2.0 (2026-07-22)

### Features
- Model validation: enforce provider ownership and operation capabilities across text, streaming, agents, structured output, embeddings, reranking, image, and audio requests while validating fallback attempts independently.
- Model selection: add deterministic name sorting and expose reranking as a first-class model capability.

### Fixes
- Runtime concurrency: keep adaptive-limiter states pinned while tokens are active, serialize load-balancer health-check lifecycle changes, and exclude queue wait from per-tool execution timeouts.
- Provider transport: preserve original requests across retries, safely replay request bodies, and reject oversized SSE lines and accumulated frames with explicit errors.
- Proxy and tools: preserve upstream `Retry-After`, reject unsupported semantic tool types before provider calls, reject malformed tool arguments, and isolate registry-owned tool definitions from caller mutation.
- Builders: detach batched embedding inputs and validate models before leasing or invoking providers.

### Other
- Split oversized source files, remove unused request pools, add hardened local-daemon deployment guidance, and expand concurrency, performance, boundary, and regression coverage.

## v2.1.0 (2026-07-14)

### Features
- Text generation: add typed frequency-penalty, presence-penalty, seed, and parallel-tool-call controls with explicit provider compatibility checks.
- Embeddings: add float and OpenAI-compatible base64 response encodings to the SDK, batched path, and proxy.
- Proxy: accept the matching OpenAI chat controls, validate single-choice requests, and document the existing `/v1/rerank` endpoint.

### Fixes
- Anthropic: reject `parallel_tool_calls` when `tool_choice` is `none` instead of emitting an invalid wire payload.
- Gemini: surface prompt block reasons across text, structured, image, and streaming responses.

### Other
- Align the documented Go requirement with `go.mod` and replace stale generated-release marketing with the provider-bridge scope and blocking lint checks.

## v2.0.0 (2026-07-14)

### Breaking changes
- Prepare the v2 module and package-layout migration; see the [v2 migration guide](docs/v2-migration.md) for import mappings and removed implementation packages.

### Other
- Move provider stream, retry, multipart, JSON, and discovery cache-path helpers to the packages that own them.
- Deprecate the v1 adapter and implementation-only packages scheduled for removal or internalization in v2.

## v1.26.0 (2026-07-13)

### Features
- Proxy: add an OpenAI-compatible `POST /v1/rerank` endpoint with provider/model routing, `top_n`, and usage reporting.

### Fixes
- Agent tools: preserve tool-call correlation by emitting one result message per tool call, including parallel calls.

### Other
- Add the Codex-through-Z.AI bridge guide and ready-to-copy configuration assets.
- Prune stale documentation, repair retained guides and examples, and restore navigation across the supported docs.
- Stop tracking the ignored local API-contract audit artifact.

## v1.25.0 (2026-07-13)

### Features
- Proxy: complete sequenced Responses streaming lifecycles for text, refusals, function calls, custom tools, and detailed usage.
- Provider configuration: support `APIKeys`-only authentication consistently through runtime requests and model discovery.
- Types: add safe structured logging helpers and detached cloning for mutable request, model, registry, and provider-profile state.

### Fixes
- Security: prevent raw upstream bodies, causes, prompts, credentials, and unbounded provider-controlled metadata from reaching default logs.
- Proxy: reject malformed or undeclared tools and tool choices before provider I/O, preserve refusal content, and map unknown finish reasons to `other`.
- Middleware: isolate circuit breakers by provider and operation so one failed route cannot block healthy fallbacks.
- Providers: normalize tool calls before serialization and stop Gemini and Ollama transformations from mutating caller-owned data.
- Discovery: preserve stale catalogs for ordinary reads, make manual refresh strict and deterministic, and cancel in-flight refreshes promptly on shutdown.
- Registries and builders: detach nested mutable state across clones, getters, registration, and option merging.

### Other
- Resolve the deterministic lint backlog and expand race/regression coverage across logging, circuits, discovery, proxy streaming, provider transforms, and ownership boundaries.

## v1.24.0 (2026-07-11)

### Features
- Proxy: add a Codex-compatible `/v1/responses` bridge with text streaming, function and custom tools, tool continuations, image input, usage, and incomplete-response mapping.
- Text builder: add explicit cross-provider fallback routes for generation and streaming.

### Fixes
- Proxy: preserve custom and `allowed_tools` constraints, map Z.AI reasoning requests to `thinking.type`, emit complete streaming tool lifecycles, and reject malformed tool results locally.
- Discovery: isolate cached model values from caller mutation and prevent provider shard-name collisions while preserving legacy cache migration.
- Streaming and lifecycle: cancel failed provider attempts cleanly, enforce idle timeouts per attempt, and harden shutdown coordination.

### Other
- Add Codex model-list compatibility and expand fallback, lifecycle, discovery-cache, and production-hardening regression coverage.

## v1.23.0 (2026-07-09)

### Features
- Types: add `ToolResultMessage.Error` and `WithError` so tool execution failures can be represented explicitly.

### Fixes
- Gemini: account for hidden thinking tokens by mapping `thoughtsTokenCount` into completion usage and `ReasoningTokens`.
- Gemini: exclude thought parts from structured-output JSON parsing and emit `functionResponse.error` on failed tool results.
- OpenAI: surface `reasoning_tokens` and refusals.
- Server: forward `max_completion_tokens` and embedding dimensions, omit empty tool-call names, and map SDK-internal auth/rate/timeout errors to the correct HTTP status.
- Providers: preserve native generation/finish reasons and serialize tool-call names correctly.
- Anthropic: populate non-streaming tool-use arguments and emit `is_error` on failed tool results.
- Ollama: stop marking intermediate streaming chunks as terminal.
- Adaptive concurrency: default zero `AdjustmentInterval` safely.

### Other
- Restore Gemini transform tests and add Ollama wire-conformance streaming coverage.

## v1.22.0 (2026-07-03)

### Compatibility Notes
- `ProviderMiddleware` implementations must now provide `ApplyRerank`.
- Provider `AuthStrategy` implementations must now provide `ExtractKey`.
- `StreamAndAccumulate` now returns `func() (string, error)` so callers can observe stream-level accumulation errors.

### Features
- Add retryability-aware tool execution so retry loops can avoid duplicating non-retryable tool side effects.
- Add profile-aware OpenAI-compatible provider registration, including OpenRouter image-path defaults.

### Fixes
- Streaming: close Ollama NDJSON streams, report premature EOF, preserve default request deadlines for streaming and audio requests, and make `StreamAndAccumulate` safe for abandoned consumers and concurrent result reads.
- OpenAI: preserve streamed tool-call indexes so parallel tool calls are accumulated independently instead of being merged into one corrupted call.
- Gemini: report prematurely truncated streams, restore keyless custom-gateway operation, and preserve API-key rotation behavior for query-param auth.
- Proxy: resolve OpenRouter `provider/model` routing against the effective default provider and return actionable `400 invalid_request_error` responses for client-side validation failures.
- Middleware: unwrap `WormholeError` through composed middleware, cap provider `Retry-After`, namespace cache entries by provider, isolate cached values from caller mutation, and bound load-balancer health-check goroutines.
- Discovery: preserve account-scoped fallback and migration behavior, prevent migration writes after `Clear`/`Close`, and keep stale shards from reappearing.
- Adaptive concurrency: default partial PID configs instead of freezing capacity with zero output bounds.
- TLS: preserve custom `RootCAs`, `ServerName`, and `CipherSuites` while flooring insecure TLS settings.
- Structured output: clear stale schema marshal errors after a later valid `Schema()` call.
- Idempotency: honor owner request cancellation/deadlines and avoid starting the sweeper when idempotency is disabled.

### Other
- Expand regression coverage across streaming, proxy routing, middleware caching/retry behavior, discovery cache lifecycle, adaptive config defaults, TLS config preservation, and provider profile registration.

## v1.21.0 (2026-06-27)

### Features
- OpenAI/DeepSeek: surface `reasoning_content` into `TextResponse.Thinking` on non-streaming responses and as `Thinking` deltas on streamed chunks, exposing DeepSeek-R1-style reasoning traces through the unified interface.
- OpenAI/DeepSeek: decode `prompt_cache_hit_tokens` into `Usage.CacheReadTokens` so DeepSeek prompt-cache savings are reported.

### Fixes
- Anthropic: guard a nil `Tool.Function` in `transformTools` — proxy-routed tool requests (which populate the top-level `Tool` fields, not `Function`) no longer panic into an opaque HTTP 500.
- Anthropic: emit the correct `tool_choice` wire format (`auto`/`any`/`none`/`{type:tool,name}`) instead of the generic internal shape, fixing structured-output and forced-tool requests that the real Anthropic API rejected.
- Anthropic: set the top-level `ToolCall.Name` on non-streaming tool calls so the proxy emits a populated `function.name` (previously empty).
- Streaming: guard the `StreamAndAccumulate` send against an abandoned consumer (context cancel / early return) and drain the source channel, preventing a goroutine leak.
- Proxy: wait for graceful shutdown to complete before exiting, so the client-pool `Close()` and in-flight request drain actually run on SIGINT/SIGTERM.
- Errors: include the wrapped cause in `RequestError.Details` so the root cause reaches logs and client responses.

### Other
- OpenAI: extract the Structured response decode into an `extractStructuredData` helper and collapse duplicated Responses tool-call stream-chunk construction.
- Docs: add a DeepSeek provider page (V4 models, reasoning passthrough) and retire the stale `deepseek-chat` reference.
- Tests: add `reasoning_content` surfacing and DeepSeek cache-hit usage coverage.

## v1.20.0 (2026-06-24)

### Features
- Embeddings: add `GenerateBatched(ctx, batchSize)` to split large embedding inputs into provider-sized batches, validate provider response indexes, merge usage, and return vectors in caller input order.
- OpenAI-compatible smoke checks: add optional streaming and embeddings checks, provider-options passthrough, and per-check result details.

### Fixes
- Proxy: preserve upstream HTTP errors when a streaming chat request fails before SSE headers are committed; after commit, emit an SSE error payload instead of a misleading `[DONE]`.
- Streaming: surface the original single-model stream error when first-chunk stream fallback has no alternate model to try.

### Other
- Add regression coverage for batched embeddings, extended OpenAI-compatible smoke checks, and proxy streaming error behavior.

## v1.19.0 (2026-06-22)

### Features
- Proxy: OpenAI-compatible tool-call passthrough — accept `tools`/`tool_choice` on requests, return `tool_calls` on responses and as indexed `tool_call` deltas while streaming, and reconstruct inbound assistant tool calls for multi-turn conversations.
- Errors: preserve provider retry timing on `WormholeError` via a new `RetryAfter` field and `WithRetryAfter` setter; add `types.ParseRetryAfterHeader` to normalize `Retry-After` (seconds or HTTP-date) and `x-ratelimit-reset-requests` (seconds or a Go-style duration like `1m26.4s`). `GetRetryAfter` now prefers an explicit provider hint over its code-based defaults.
- Proxy: log a startup warning when `WORMHOLE_API_KEY` is unset and `/v1/` endpoints are served without authentication.
- Proxy: accept OpenAI `response_format` (structured output) and thread it through to OpenAI and OpenAI-compatible providers. Anthropic, Gemini, and native Ollama return a clear `400` instead of silently producing unstructured output — drive structured output for those providers through the SDK.
### Fixes
- Gemini: send the real function name in `functionResponse.name` instead of the synthetic call ID, fixing HTTP 400 on multi-turn tool calling.
- Ollama: guard the streaming `stampProvider` send with `ctx.Done()` to prevent a goroutine leak on cancellation.
- Proxy: compare the API key in constant time and add `ReadTimeout`/`IdleTimeout` for slowloris hardening (`WriteTimeout` is left unset to preserve long-lived SSE streams).
- Proxy: redact upstream provider error details from client responses — the full error still reaches the server logs.
- HTTP: log a failed re-auth during key rotation instead of silently swallowing the error.
- AdaptiveLimiter: `Stop()` now waits for the adjustment goroutine to exit instead of leaking it.

### Other
- Docs: document the proxy tool-call passthrough, auth/redaction, and `response_format` behavior in the README.
- Tests: add proxy tool-call mapper, streaming delta indexing, error-redaction, and Gemini `functionResponse.name` coverage; add `response_format` gate tests; add wire-conformance replay tests (real-payload SSE fixtures driven through the actual parse path) for Gemini, Anthropic, and OpenAI streaming.

## v1.18.0 (2026-06-20)

### Fixes
- OpenAI: honor `StructuredModeStrict` with native `json_schema` structured output (previously a silent downgrade to function-calling) on both Chat Completions and the Responses API
- Gemini: pass structured tool-result JSON through `functionResponse.response` as an object instead of a double-encoded string

### Other
- Raise the minimum Go version to 1.25 (enables `testing/synctest`-based concurrency tests)

## v1.17.0 (2026-06-20)

### Features
- Gemini: preserve and replay thinking-model `thoughtSignature` tokens across multi-turn and cross-provider calls, including a sentinel for Gemini-3
- Gemini: normalize JSON Schema union/nullable types and emit an explicit `type` on every typed-schema node for full structured-output fidelity
- Anthropic: replay signed thinking blocks on multi-turn, guarded to same-provider origin
- Flag malformed tool-call arguments (`ArgsInvalid`) instead of silently swallowing them, via a centralized parser in `pkg/types`
- Add `ValidateMessageSequence` and cross-provider message-sequence repair: orphaned tool calls and stranded tool results are dropped before dispatch

### Fixes
- Anthropic: emit proper `tool_result` blocks for tool messages; guard nil Function on tool-call replay; capture `message_start` usage on streamed chunks; treat 529 `overloaded_error` as retryable; coalesce consecutive same-role messages into one turn
- Gemini: request SSE framing (`alt=sse`) on `streamGenerateContent`; surface top-level `usageMetadata` and `cachedContentTokenCount` on the stream path; route thought parts to Thinking instead of answer text; strip the `google/` model prefix; coalesce consecutive same-role messages
- OpenAI: set `stream_options.include_usage` and capture `cached_tokens` on streamed requests; nil partial args on malformed Responses-API tool calls; deterministically honor a canceled context in the stream send guard
- Proxy: map the `developer` role to system and `function`/`tool` roles to tool-result messages; map upstream `WormholeError` status onto the HTTP response
- Ollama: include `UserMessage` media images in the chat payload; route messages through the `PrepareMessages` repair seam
- Errors: classify `insufficient_quota` 429 as a quota error rather than a retryable rate-limit; make auth errors non-retryable; surface provider error type/code in `Details`
- Streaming: raise the SSE scanner buffer above 64KB to avoid truncating large events; don't let an empty trailing usage frame clobber real usage
- Embeddings: backfill response `Model` from the request for OpenAI and Gemini

### Other
- Centralize tool-call argument parsing and the `ArgsInvalid` contract in `pkg/types/tool_args.go`
- Expand provider regression coverage (Anthropic, Gemini, Ollama, OpenAI), including golden round-trips for `thoughtSignature` passthrough and message-sequence repair

## v1.16.1 (2026-06-19)

### Features
- add first-class no-auth local OpenAI-compatible setup and smoke diagnostics
- add cross-provider message-sequence repair: orphaned tool calls and stranded tool results are silently repaired (and tool-call IDs normalized) before provider dispatch

### Fixes
- preserve low-level network causes in top-level provider errors
- skip OpenAI key-prefix validation for custom OpenAI-compatible base URLs

### Other
- document local-compatible base URL expectations and retry behavior

## v1.16.0 (2026-06-14)

### Features
- add provider-neutral reasoning controls for OpenAI, Anthropic, and Gemini text requests
- add profile-backed request policy for provider/model token parameter quirks

### Other
- expand provider option and response streaming regression coverage

## v1.14.0 (2026-06-09)

### Features
- add Gemini image generation support with native `generateContent` image responses

### Other
- update package metadata files
- update package tests

## v1.13.0 (2026-06-04)

### Features
- add per-chunk stream idle timeout via `WithStreamIdleTimeout` option and watchdog wrapper
- add stream lifecycle trace events via `StreamTraceFunc` and `WithStreamTrace` (started/ended/error)
- derive proxy route prefixes from `provider_profiles.json` data instead of hardcoded provider lists

### Fixes
- repair tool-call conversations at the `PrepareMessages` boundary — UTF-8 sanitization, ID synthesis, duplicate detection

### Other
- split anthropic transform into focused files (messages, response, stream, tools) and extract gemini system-message handling; broaden test coverage

## v1.10.0 (2026-05-29)

### Features
- add context-aware model discovery methods and guard background refresh startup
- harden proxy server request handling with capped bodies, context propagation, and flexible embedding input forms

### Fixes
- preserve Anthropic system messages sent through normal message lists
- merge partial discovery config with defaults and add explicit discovery opt-outs
- make proxy model listing use configured and discoverable providers
- make load-balancer health-check shutdown and test mock providers race-safe
- restore local lint, example, and release verification targets
- update CLI version reporting to use build metadata

### Other
- refresh GoReleaser config for current syntax and release paths
- tune lint policy and clean existing lint findings
- format existing Go files touched by verification

## v1.9.2 (2026-05-16)

### Other
- trim non-library files from generated source archives

## v1.9.1 (2026-05-16)

### Fixes
- remove local `.work` scratch files from the published module

## v1.9.0 (2026-05-16)

### Features
- add OpenAI-compatible proxy server with model prefix routing
- add agentic loop primitive with scoped tool registry

### Fixes
- wire OpenAI image generation capability through the public image builder
- harden orchestration usage handling

### Other
- refresh project README and banner
- prune unused indirect modules
- expand deterministic test coverage
- align provider and guide examples
- document proxy server usage, installation, and model prefix routing
- document agent loop with usage examples
- update model names in package docs to current versions
- fix API signatures, import paths, broken links, and remove doc test files
- move scratch files to `.work` and normalize doc filenames to lowercase
- update copyright year and Makefile comment
