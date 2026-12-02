# Wormhole

<p align="center">
  <img src="docs/assets/wormhole-banner.webp" alt="Wormhole portal banner with a Go gopher and AI-themed circuitry" width="100%">
</p>

A portal-grade Go SDK for LLM apps that would prefer not to learn six provider
dialects before lunch.

OpenAI lives in one dimension. Anthropic insists the couch goes over there.
Gemini brought its own adapter. Ollama is running locally in the garage and
refuses to put on shoes. Wormhole gives your Go application one control panel
for the useful parts: text, streaming, structured output, embeddings, reranking,
tool calling, image generation, audio, middleware, fallback, batching, and an
OpenAI-compatible proxy.

It is not trying to replace every official provider SDK. That way lies a wall of
generated clients, beta endpoints, and a whiteboard that just says "why?" in
three colors. Wormhole handles the app-facing path. If you need provider-admin
resources like files, batches, fine-tuning, vector stores, assistants, or
realtime APIs, use the provider SDKs or REST APIs directly.

[![Go](https://img.shields.io/badge/Go-1.25+-blue.svg)](https://go.dev)
[![License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Upgrading from v2? See the [v3 migration guide](docs/v3-migration.md). The
[v2 migration guide](docs/v2-migration.md) remains available for v1 users.

## Open A Portal

```bash
go get github.com/garyblankenship/wormhole/v4@latest
```

Upgrading from v3? See the [v4 migration guide](docs/v4-migration.md).

```go
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/garyblankenship/wormhole/v4"
)

func main() {
	ctx := context.Background()

	client := wormhole.New(
		wormhole.WithDefaultProvider("openai"),
		wormhole.WithOpenAI(os.Getenv("OPENAI_API_KEY")),
	)
	defer client.Close()

	resp, err := client.Text().
		Model("gpt-5.6").
		Prompt("Explain wormholes in one sentence.").
		Generate(ctx)
	if err != nil {
		panic(err)
	}

	fmt.Println(resp.Content())
}
```

For one-off experiments, `QuickText` opens a temporary portal, sends the prompt,
and closes the blast door:

```go
resp, err := wormhole.QuickText("gpt-5.6", "Hello", os.Getenv("OPENAI_API_KEY"))
```

## Dashboard In The Garage

The common stuff is one builder chain away. No provider SDK séance, no "just
this one special client" taped to the side of your service.

| Workflow | API |
| --- | --- |
| Text generation | `client.Text().Model("gpt-5.6").Prompt("...").Generate(ctx)` |
| Streaming | `client.Text().Model("gpt-5.6").Prompt("...").Stream(ctx)` |
| Stream and collect text | `chunks, fullText, err := builder.StreamAndAccumulate(ctx)` |
| Stream and collect response | `chunks, result, err := builder.StreamAndCollect(ctx)` |
| [Direct Jev Decisions (OpenRouter alpha)](docs/providers/openrouter.md#jev-chat-router-and-direct-decisions) | `client.Decisions().Using("openrouter").Model("typesafe/jev-1.13").State(state).Questions(questions).Evaluate(ctx)` |
| Structured output | `client.Structured().Model("gpt-5.6").Schema(schema).GenerateAs(ctx, &out)` |
| Embeddings | `client.Embeddings().Model("text-embedding-3-small").Input("...").Generate(ctx)` |
| Image generation | `client.Image().Model("gpt-image-1").Prompt("...").Generate(ctx)` |
| Speech to text | `client.Audio().SpeechToText().Model("whisper-1").Audio(data, "wav").Transcribe(ctx)` |
| Text to speech | `client.Audio().TextToSpeech().Model("tts-1").Input("...").Voice("alloy").Generate(ctx)` |
| Tool calling | `wormhole.RegisterTypedTool(client, name, desc, handler)` |
| Agent loop | `client.Agent().Model("gpt-5.6").Run(ctx, "task")` |
| Reasoning controls | `client.Text().Model("gpt-5.6").Reasoning(types.Reasoning{Effort: types.ReasoningEffortLow})` |
| Model fallback | `client.Text().Model("gpt-5.6").WithFallback("gpt-5-mini").Generate(ctx)` |
| Model selection | `client.SelectModel(ctx, wormhole.ModelQuery{Capabilities: []types.ModelCapability{types.CapabilityText}})` |
| Attempt tracing | `wormhole.WithAttemptTrace(func(ctx context.Context, e wormhole.AttemptEvent) { ... })` |
| Batch execution | `client.Batch().Add(req1).Add(req2).Concurrency(5).Execute(ctx)` |
| OpenAI-compatible endpoint | `client.Text().BaseURL("http://localhost:11434/v1").Generate(ctx)` |
| Provider capabilities | `client.ProviderCapabilities("openai").SupportsToolCalling()` |

## Provider Dimensions

Wormhole talks to providers through local HTTP adapters. No official OpenAI,
Anthropic, Gemini, or Ollama SDK is bolted into the runtime. The dependency tree
does not need a second garage.

| Provider | Configuration | Supported core resources |
| --- | --- | --- |
| OpenAI | `WithOpenAI(key)` or `WithOpenAIResponses(key)` | text, streaming, structured output, embeddings, images, audio, tools |
| Anthropic | `WithAnthropic(key)` | text, streaming, structured output, tools, vision input |
| Gemini | `WithGemini(key)` | text, streaming, structured output, embeddings, images, tools, vision input |
| Ollama | `WithOllama(config)` | text, streaming, structured output, embeddings, local model helpers |
| Local OpenAI-compatible | `WithLocalOpenAI(baseURL)` or `QuickLocalOpenAI(baseURL)` | no-auth local text and streaming |
| OpenRouter | `WithOpenAICompatible(...)` or `QuickOpenRouter()` | OpenAI-compatible text, streaming, structured output, tools, reranking where supported |
| Z.AI | `WithProfiledOpenAICompatible("zai", config)` or `WithAllProvidersFromEnv()` | OpenAI-compatible text, streaming, structured output, tools, Codex through the proxy |
| DeepSeek | `WithProfiledOpenAICompatible("deepseek", config)` | OpenAI-compatible text, streaming, structured output, tools, reasoning output |
| Groq | `WithGroq(key)` | OpenAI-compatible text and streaming |
| Mistral | `WithMistral(config)` | OpenAI-compatible text, streaming, structured output, tools, and embeddings |
| LM Studio | `WithLMStudio(config)` | OpenAI-compatible local text and streaming |
| vLLM | `WithVLLM(config)` | OpenAI-compatible local text and streaming |
| Custom | `WithCustomProvider(name, factory)` | whatever your provider implements |

For caller-owned HTTP clients and lossless nonstreaming generation evidence, see
[Generation evidence](docs/concepts/generation-evidence.md).

Known providers are described by `provider_profiles.json` and exposed through
`KnownProviderProfiles()` / `ProviderProfileByName()`. The profile data owns
default OpenAI-compatible base URLs, environment variable names, local-provider
flags, and discovery mode; Go code keeps the routing logic generic.

## More Guides

- Core concepts: [errors](docs/concepts/errors.md), [messages](docs/concepts/messages.md), and [options](docs/concepts/options.md)
- App workflows: [model discovery](docs/model-discovery.md) and [tool calling](docs/tool-calling.md)
- Application controls: [metadata, caching, reasoning, tools plus JSON, citations, and provider-owned file references](docs/guides/provider-fidelity.md)
- Providers: [OpenAI](docs/providers/openai.md), [Anthropic](docs/providers/anthropic.md), [Gemini](docs/providers/gemini.md), [OpenRouter](docs/providers/openrouter.md), [DeepSeek](docs/providers/deepseek.md), and [Z.AI](docs/providers/zai.md)

Generation responses expose filtered `ResponseMetadata`, normalized `Sources`
and `Citations`, and condition-specific `Warnings`. Proxy clients opt into these
additions without changing ordinary Chat Completions responses:

```json
{
  "model": "openai/gpt-5.6",
  "messages": [{"role": "user", "content": "Explain prompt caching."}],
  "wormhole": {"include": ["response_metadata", "usage_details", "warnings"]}
}
```

Structured requests can also return application tool calls. Your application
executes them and supplies their results before requesting final JSON; Wormhole
does not run tools through `Structured().Generate()`. See the
[caller-controlled round trip](docs/guides/provider-fidelity.md#tools-plus-json).

OpenAI text generation uses Chat Completions by default. Opt into the Responses
API when you want OpenAI's newer `/v1/responses` wire format:

```go
client := wormhole.New(
	wormhole.WithDefaultProvider("openai"),
	wormhole.WithOpenAIResponses(os.Getenv("OPENAI_API_KEY")),
)
```

For local OpenAI-compatible servers, use the dedicated local helper. It
registers provider name `local`, makes it the default when no default provider
is already set, skips authentication, enables dynamic model names, and disables
automatic retries unless you pass retry settings explicitly:

```go
client := wormhole.New(
	wormhole.WithLocalOpenAI("http://127.0.0.1:8000/v1"),
)

resp, err := client.Text().
	Model("default").
	Prompt("hello").
	Generate(ctx)
```

Pass the OpenAI-compatible API root as the base URL. Wormhole appends
`/chat/completions`, so local servers usually need `http://host:port/v1`, not
just `http://host:port`. Use `types.ProviderConfig{APIKey: "..."}`
or `WithOpenAICompatible(...)` when the compatible endpoint expects bearer auth.
`WithOpenAI(key, types.ProviderConfig{BaseURL: ...})` still names the provider
`openai`; when the base URL is not `api.openai.com`, Wormhole treats the key as
OpenAI-compatible and does not enforce the `sk-` OpenAI key prefix.

For endpoint diagnostics, run one built-in smoke request:

```go
result, err := wormhole.RunOpenAICompatibleSmoke(ctx, wormhole.OpenAICompatibleSmokeConfig{
	BaseURL: "http://127.0.0.1:8000/v1",
	Model:   "default",
})
```

The smoke uses the same adapter as normal generation, sends one chat completion,
parses the response, and returns errors that include the underlying network
cause when connection setup fails. Requested-versus-reported model identity,
finish reason, usage, thinking diagnostics and the optional caller-defined
`ValidateResponse` hook are described in [Smoke checks](docs/guides/smoke-checks.md).

### What The Portal Does Not Do

Use Wormhole when you want a common application API across providers. Use the
official provider SDKs or direct REST calls when you need provider-admin or
platform-specific resources:

- OpenAI Assistants, Threads, Runs, Files, Vector Stores, Batches, Fine-tuning,
  Moderation, Realtime, image edits, or audio translation.
- Anthropic Files API, Message Batches, provider beta resources, Bedrock,
  Vertex, or AWS platform adapters.
- Gemini Enterprise or Vertex-specific resources, files/caches beyond the core
  generation and embedding paths.
- Full Ollama model administration beyond the helper methods exposed on the
  concrete Ollama provider.

That boundary is deliberate. A stable app-facing API is useful. Rebuilding every
provider's entire space station by hand is how a normal Thursday becomes a
three-week expedition into `final_final_rewrite_3`.

## Configuration: Put The Keys In The Right Drawer

```go
client := wormhole.New(
	wormhole.WithDefaultProvider("anthropic"),
	wormhole.WithOpenAI(os.Getenv("OPENAI_API_KEY")),
	wormhole.WithAnthropic(os.Getenv("ANTHROPIC_API_KEY")),
	wormhole.WithGemini(os.Getenv("GEMINI_API_KEY")),
	wormhole.WithTimeout(30*time.Second),
)
```

Environment-backed helpers are available when you want the client to assemble
itself from the usual keys and stop asking where the screwdriver went:

```go
client := wormhole.New(wormhole.WithAllProvidersFromEnv())
```

Common environment variables:

| Variable | Used for |
| --- | --- |
| `OPENAI_API_KEY` | OpenAI |
| `ANTHROPIC_API_KEY` | Anthropic |
| `GEMINI_API_KEY` or `GOOGLE_API_KEY` | Gemini |
| `OPENROUTER_API_KEY` | OpenRouter |
| `GROQ_API_KEY` | Groq |
| `MISTRAL_API_KEY` | Mistral |
| `ZAI_API_KEY` | Z.AI |
| `ZAI_BASE_URL` | Optional Z.AI upstream override |
| `OLLAMA_BASE_URL` | Ollama native API |
| `LMSTUDIO_BASE_URL` | Opt in to LM Studio in `wormhole serve` |
| `LMSTUDIO_API_KEY` | Optional LM Studio upstream bearer token |
| `VLLM_BASE_URL` | Opt in to a vLLM / oMLX OpenAI-compatible upstream |
| `VLLM_API_KEY` | Optional vLLM / oMLX upstream bearer token |
| `OLLAMA_OPENAI_BASE_URL` | Opt in to Ollama’s OpenAI-compatible API |
| `OLLAMA_OPENAI_API_KEY` | Optional Ollama OpenAI-compatible upstream bearer token |
| `WORMHOLE_API_KEY` | Optional proxy ingress bearer token |

Never hardcode provider keys in source code. The multiverse already has enough
ways to ruin your week; leaked credentials do not need to audition.

## Text, Streaming, and Conversations

```go
resp, err := client.Text().
	Model("gpt-5.6").
	SystemPrompt("You are concise.").
	Prompt("Summarize Go interfaces.").
	MaxTokens(200).
	Temperature(0.2).
	FrequencyPenalty(0.1).
	PresencePenalty(0.1).
	Seed(42).
	Generate(ctx)
```

Portable sampling controls use typed builder methods. `FrequencyPenalty()` and
`PresencePenalty()` accept values from `-2.0` to `2.0`; `Seed()` requests
repeatable sampling where the selected provider supports it.

Use `ParallelToolCalls(false)` to request at most one tool call in a model turn.
OpenAI Chat Completions supports all four controls. Anthropic rejects frequency
penalty, presence penalty, and seed; Gemini and Ollama reject
`ParallelToolCalls`; OpenAI Responses rejects frequency penalty, presence
penalty, and seed. Unsupported combinations fail before provider I/O instead of
being silently dropped.

```go
stream, err := client.Text().
	Model("gpt-5.6").
	Prompt("Write a short haiku about latency.").
	Stream(ctx)
if err != nil {
	return err
}

for chunk := range stream {
	if chunk.HasError() {
		return chunk.Error
	}
	fmt.Print(chunk.Content())
}
```

Consume the stream through channel closure, or cancel `ctx` when stopping early.
Stream fallback tries the primary model, its `WithFallback` models, then
`WithProviderFallback` routes. Delivering any chunk, including metadata alone,
commits that attempt. A subsequent failure arrives once in `chunk.Error` and
ends the stream. Check every chunk for errors even after receiving text.
`WithStreamIdleTimeout` emits a typed timeout error (`types.IsTimeoutError` /
`errors.Is(err, types.ErrTimeout)`), `TypedTimeoutMiddleware` emits a timeout
error chunk on mid-stream expiry, and `StreamTrace` emits a terminal
`StreamError` on context cancellation as well as upstream failure.

```go
conv := types.NewConversation().
	System("You are a careful code reviewer.").
	User("Review this function.").
	Assistant("Paste the function.").
	User("func add(a, b int) int { return a + b }")

resp, err := client.Text().Conversation(conv).Model("gpt-5.6").Generate(ctx)
```

## Structured Output: Make The Model Use The Measuring Cup

```go
type Verdict struct {
	Status     string  `json:"status"`
	Confidence float64 `json:"confidence"`
	Reason     string  `json:"reason"`
}

var out Verdict
err := client.Structured().
	Model("gpt-5.6").
	Prompt("Classify this bug report as valid or invalid.").
	Schema(wormhole.MustSchemaFromStruct(Verdict{})).
	GenerateAs(ctx, &out)
```

Structured output uses the best provider-specific path available: JSON mode,
tool calling, or schema-backed generation depending on the provider. You ask for
a shape; Wormhole handles the provider dialect and tries to keep the glowing
liquid in the beaker.

## Embeddings: Vectors Without The Ritual Circle

```go
resp, err := client.Embeddings().
	Model("text-embedding-3-small").
	Input("first document", "second document").
	Dimensions(512).
	Generate(ctx)

for _, emb := range resp.Embeddings {
	fmt.Println(emb.Index, len(emb.Embedding))
}
```

Each effective input must have exactly one result at its zero-based index.
`Generate` preserves the provider's order, so use `Index` to match a vector
to its input. A missing vector, duplicate index or out-of-range index fails
the whole request. The proxy returns HTTP 502 for these provider errors.
For OpenAI-compatible providers, an `input` override determines the expected
count. A flat token array denotes one input. `GenerateBatched` also requires
one result per original sub-batch input and assembles results in input order.

For an OpenAI-compatible base64 representation, request
`EncodingFormat(types.EmbeddingEncodingBase64)`. Each result then uses
`Embedding.Base64`, containing little-endian float32 bytes, and leaves
`Embedding.Embedding` empty:

```go
resp, err := client.Embeddings().
	Model("text-embedding-3-small").
	Input("first document").
	EncodingFormat(types.EmbeddingEncodingBase64).
	Generate(ctx)

encoded := resp.Embeddings[0].Base64
```

Provider notes:

| Provider | Notes |
| --- | --- |
| OpenAI | Supports `Dimensions()` for compatible embedding models. |
| Gemini | Supports embedding task metadata through `ProviderOptions`. |
| Ollama | Processes local embedding models through the native Ollama API. |
| OpenAI-compatible | Works when the endpoint implements `/embeddings`. |

## Model Selection

Discovery returns provider model metadata; `SelectModels` filters and sorts that
metadata for app-facing choices:

```go
model, err := client.SelectModel(ctx, wormhole.ModelQuery{
	Capabilities: []types.ModelCapability{
		types.CapabilityText,
		types.CapabilityStream,
	},
	PreferProviders: []string{"anthropic", "openai"},
	SortBy:          wormhole.ModelSortCost,
})
```

This is intentionally a small selector, not a benchmark oracle. It filters by
capability, provider, name, context length, token limit, cost, and deprecation
state, then returns deterministic results.

## Images and Audio: The Portal Has Speakers Now

OpenAI image generation:

```go
img, err := client.Image().
	Using("openai").
	Model("gpt-image-1").
	Prompt("A clean architecture diagram for an LLM gateway").
	Size("1024x1024").
	ResponseFormat("url").
	Generate(ctx)
```

OpenAI speech to text (the `format` passed to `Audio(bytes, format)` is forwarded in the multipart filename and defaults to `"wav"` when empty):

```go
transcript, err := client.Audio().
	Using("openai").
	SpeechToText().
	Model("whisper-1").
	Audio(wavBytes, "wav").
	Language("en").
	Transcribe(ctx)
```

OpenAI text to speech:

```go
speech, err := client.Audio().
	Using("openai").
	TextToSpeech().
	Model("tts-1").
	Input("Ship small diffs.").
	Voice("alloy").
	ResponseFormat("mp3").
	Generate(ctx)
```

## Type-Safe Tool Calling

In `tool` tags, commas and pipes separate enum alternatives. Use a semicolon
for constraints after an enum: `tool:"enum=optional,required;required"` includes
the literal option `required` and makes the field required. An enum ending in
`,required` remains optional; migrate required-field constraints to `;required`.
Comma-containing `pattern=` regexes (such as `tool:"pattern=^[a-z]{1,5}$"`) and
`default=` values are preserved intact even without a semicolon.
Numeric and boolean enum alternatives are converted to the field's scalar type
and rejected during schema creation when invalid or out of range.

Define a Go struct and register a typed handler. Wormhole derives the tool
schema, executes tool calls, and feeds results back to the model. No hand-rolled
JSON schema séance required. The model asks for a tool, your Go code runs, the
result goes back through the portal, and nobody has to cast `map[string]any`
under fluorescent lighting.

```go
type WeatherArgs struct {
	City string `json:"city" tool:"required" desc:"City name"`
	Unit string `json:"unit" tool:"enum=celsius,fahrenheit" desc:"Temperature unit"`
}

type WeatherResult struct {
	Summary string `json:"summary"`
}

err := wormhole.RegisterTypedTool(client, "get_weather", "Get current weather",
	func(ctx context.Context, args WeatherArgs) (WeatherResult, error) {
		return WeatherResult{Summary: "Foggy, 58F"}, nil
	},
)
if err != nil {
	return err
}

resp, err := client.Text().
	Model("gpt-5.6").
	Prompt("What is the weather in San Francisco?").
	WithToolsEnabled().
	Generate(ctx)
```

For manual tool handling, keep handlers in caller-owned storage, explicitly
send `client.ListTools()`, and continue with exported message types:

```go
handlers := map[string]types.ToolHandler{"get_weather": getWeather}
tools := client.ListTools()
prompt := "What is the weather in San Francisco?"

resp, err := client.Text().
	Model("gpt-5.6").
	Prompt(prompt).
	Tools(tools...).
	WithToolsDisabled().
	Generate(ctx)
if err != nil {
	return err
}

normalizedCalls := make([]types.ToolCall, 0, len(resp.ToolCalls))
for _, call := range resp.ToolCalls {
	normalized, err := types.NormalizeToolCall(call)
	if err != nil {
		return err
	}
	normalizedCalls = append(normalizedCalls, normalized)
}

assistant := types.NewAssistantMessage(resp.Text)
assistant.ToolCalls = normalizedCalls
assistant.Thinking = resp.Thinking
messages := []types.Message{types.NewUserMessage(prompt), assistant}
for _, call := range normalizedCalls {
	handler, ok := handlers[call.Name]
	if !ok {
		return fmt.Errorf("tool %q is not admitted", call.Name)
	}
	result, err := handler(ctx, call.Arguments)
	if err != nil {
		return err
	}
	content, err := json.Marshal(result)
	if err != nil {
		return err
	}
	message := types.NewToolResultMessage(call.ID, string(content))
	message.FunctionName = call.Name
	messages = append(messages, message)
}

continued, err := client.Text().
	Model("gpt-5.6").
	Messages(messages...).
	Tools(tools...).
	WithToolsDisabled().
	Generate(ctx)
```

Manual mode bypasses the SDK executor, so the caller owns validation, handler
admission, timeouts, and retries. For automatic execution, one client-wide
admission budget and per-tool circuit-breaker store cover text and agent
handlers across calls. The defaults reject more than 32 calls in one provider
response and allow a 30-second queue wait; configure them with
`WithToolSafetyConfig`. Process isolation belongs outside the provider bridge.
See the [tool-calling guide](docs/tool-calling.md).

## Agent Loop

Agents run multiple tool-use steps until the model reaches a final answer or the
step limit is hit. Think less "magic autonomous intern" and more "bounded loop
with tools, telemetry, and a stop condition." The important part is the stop
condition. The garage has rules now.

```go
result, err := client.Agent().
	Model("gpt-5.6").
	System("You are a research assistant.").
	MaxSteps(10).
	OnStep(func(e wormhole.StepEvent) {
		fmt.Printf("step=%d tools=%d done=%v\n", e.Step, len(e.ToolCalls), e.Done)
	}).
	Run(ctx, "Compare today's provider options for a low-latency chat app.")
```

The default step limit is ten. `MaxSteps` must be positive; zero and negative
values fail before provider/tool execution or admission. Agent middleware is
applied once around the loop. When the step limit is reached, `Run` returns the
step-limit error together with the accumulated `AgentResult`, including completed
steps, tool results, and the latest response. Inspect that result even when
`err` is nonnil.

Agent-scoped tools are available through `AgentAddTool`:

```go
builder := client.Agent().Model("gpt-5.6")
err := wormhole.AgentAddTool(builder, "search", "Search local docs",
	func(ctx context.Context, args SearchArgs) (string, error) {
		return searchDocs(args.Query), nil
	},
)
```

## Middleware and Production Controls

Wormhole has provider middleware for retrying, timeouts, metrics, logging,
rate-limiting, circuit breaking, caching, and health-aware routing. This is the
part where the prototype gets seatbelts, brakes, and a dashboard light that
means something.

For enhanced metrics, `EnableTokenTracking` controls whether middleware
estimates and records input/output tokens, and `EnableConcurrencyTracking`
controls the live `in_flight_requests` gauge. Both default to `true`.
`in_flight_requests` counts active middleware handler invocations and is
intentionally not reset by `Reset()`. Label aggregation is opt-in; when it is
enabled, the collector uses the complete provider, model, method, and error
type tuple as the metric identity, and Prometheus output emits those values as
escaped named labels. `EnhancedMetricsConfig.MaxLabelSets` bounds retained
per-label buckets and defaults to 1,000. Requests beyond the bound aggregate
into global metrics and increment `label_overflow_requests`, exported as
`wormhole_label_overflow_requests_total` in Prometheus output. `Reset()`
synchronizes with recording, clears cumulative metrics and overflow telemetry,
and retains the live gauge.

Compatibility note: `GetAllStats()` and `JSONExporter()` now key `per_label`
entries with canonical named labels such as
`provider="openai",model="gpt-5.6",method="text",error_type=""`. Earlier v2
releases used a collision-prone colon-delimited string. If you consume these
maps, treat the key as opaque or read the embedded `provider`, `model`,
`method`, and `error_type` fields instead of constructing the key yourself.

`middleware.TypedMetrics` exposes `GetRerankStats()` alongside its other
per-operation getters; rerank is also included in `GetAllStats()` and
`Reset()`. For provider middleware, `GetMetrics()` returns a detached
snapshot, so callers cannot mutate the live counters.

Circuit-breaker state is isolated by provider and operation, so a failed text
route cannot block a healthy fallback, another provider, or embeddings on the
same provider. Direct middleware calls without provider metadata share one
stable default circuit. Caller cancellation is neutral; a provider deadline
with a live caller counts as failure.

The LRU middleware cache replaces both value and expiry on `Set`, removes
expired entries on access, and expires nonpositive TTLs immediately. `Get`
promotes entries and therefore uses exclusive locking. Rate admission bounds
waiting and rejects excess callers; it does not promise FIFO ordering.

```go
openAIConfig := types.NewProviderConfig(os.Getenv("OPENAI_API_KEY")).
	WithRetries(2, 200*time.Millisecond).
	WithMaxRetryDelay(5 * time.Second)

client := wormhole.New(
	wormhole.WithDefaultProvider("openai"),
	wormhole.WithOpenAI(os.Getenv("OPENAI_API_KEY"), openAIConfig),
	wormhole.WithProviderMiddleware(
		middleware.NewTypedTimeoutMiddleware(30*time.Second),
	),
)
```

Provider HTTP retry budgets count retries after the initial attempt: `MaxRetries: 2`
allows up to three attempts; `0` disables retries. With key rotation enabled, an
explicit `APIKey` selects the initial key, and HTTP 429 retries may select another
available key. See [retry and key configuration](docs/concepts/options.md#http-retries-and-key-rotation).

An exhausted HTTP 429 preserves the final upstream error details, request ID,
and rate-limit headers. Exhaustion alone does not close the client; later
successful requests receive fresh response metadata. See
[error inspection and recovery](docs/concepts/errors.md#exhausted-http-retries-and-recovery).

Adaptive concurrency can be enabled per client. It watches latency and adjusts
capacity instead of sleeping for a random second and hoping the universe becomes
emotionally available:

```go
client.EnableAdaptiveConcurrency(&wormhole.EnhancedAdaptiveConfig{
	AdaptiveConfig: wormhole.AdaptiveConfig{
		MinCapacity:   2,
		MaxCapacity:   50,
		TargetLatency: 500 * time.Millisecond,
	},
})
```

Configure adaptive concurrency with the stable high-level controls: `TargetLatency`,
`MinCapacity`, `MaxCapacity`, and `InitialCapacity`. Wormhole will continue to
own the low-level controller tuning rather than replacing it with another
public tuning API. The original controller retains its idle-only adjustment
safeguard; controller redesign is deferred. The enhanced controller bounds
latency history and preserves actual occupied permits across capacity resizes.
Enabling adaptive concurrency after shutdown is a no-op.

Graceful shutdown closes request and provider admission immediately, then drains
in-flight requests and provider construction before cleaning up shared resources:

```go
ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()
_ = client.Shutdown(ctx)
```

A shutdown timeout applies only to that caller. Cleanup keeps draining once in
the background, and a later `Shutdown` call can wait for the same lifecycle and
receive its eventual cleanup result. `Close` waits without a deadline.

Idempotency coalesces duplicate in-flight requests with the same key, then
caches a completed response for the configured TTL. The TTL starts only after
the owner request completes, so it never permits a second in-flight provider
call merely because the configured duration elapsed:

```go
client := wormhole.New(
	wormhole.WithOpenAI(os.Getenv("OPENAI_API_KEY")),
	wormhole.WithIdempotencyKey("request-123", 5*time.Minute),
	wormhole.WithIdempotencyMaxEntries(10_000),
)
```

The finite default is 10,000 retained entries. At capacity, the cache evicts
the oldest completed entry but never an in-flight owner. If every entry is
in-flight, a new distinct request fails before provider execution with a
retryable HTTP 503-classified capacity error. `GetIdempotencyCacheStats()`
reports current entries, capacity, evictions, and rejections.

Implicit and explicit selection of the same effective provider share the same
idempotency scope. If an owner panics, the panic remains visible to that owner
and followers receive a generic nonretryable failure retained for the normal
TTL. The uncertain external effect is not replayed.

Use `ProviderWithHandleContext(ctx, name)` for direct provider access with a
cancellable acquisition wait:

```go
handle, err := client.ProviderWithHandleContext(ctx, "openai")
if err != nil {
	return err
}
defer handle.Close()
```

`ProviderWithHandle(name)` waits with a background context. Both return a handle
whose `Close` releases its cache lease. Finish direct handle operations before
calling `Shutdown`, which closes cached providers.

Concurrent acquisitions share initial provider construction. Canceling one
waiter returns its context error while other callers continue waiting for the
same factory result. SDK requests also use their caller context for acquisition.
Shutdown drains outstanding construction before cleanup, including construction
whose waiters canceled. Request-specific `.BaseURL(...)` overrides keep temporary
providers, which close after request completion or abandoned acquisition.

Attempt tracing is available when callers need to observe fallback behavior
without storing a route ledger:

```go
client := wormhole.New(
	wormhole.WithOpenAI(os.Getenv("OPENAI_API_KEY")),
	wormhole.WithAttemptTrace(func(ctx context.Context, e wormhole.AttemptEvent) {
		log.Printf("%s %s/%s attempt=%d phase=%s", e.Operation, e.Provider, e.Model, e.Attempt, e.Phase)
	}),
)
```

## OpenAI-Compatible Proxy: One Door, Many Dimensions

The `wormhole` binary can run a local OpenAI-compatible proxy. Point OpenAI-style
clients at one address and route models across provider dimensions with
prefixes.

To run Codex with GLM-5.2 on the Z.AI Coding Plan, use the focused
[Codex with Z.AI guide](docs/providers/zai.md). It includes the named Codex
profile, model metadata catalog, smoke tests, and 404 troubleshooting.

```bash
go build -o wormhole ./cmd/wormhole

export OPENAI_API_KEY=sk-...
export ANTHROPIC_API_KEY=sk-ant-...
export GEMINI_API_KEY=...
export OLLAMA_BASE_URL=http://localhost:11434

# Binds 127.0.0.1:8080 by default. To expose on another interface, add
# --addr :8080 AND set WORMHOLE_API_KEY (an unauthenticated non-loopback bind is refused).
./wormhole serve --default-provider openai
```

Local OpenAI-compatible backends require their explicit `*_BASE_URL` to opt in.
When the matching `*_API_KEY` above is nonempty, the proxy sends that backend’s
`Authorization: Bearer` credential; otherwise it retains no-auth local behavior.
A backend key alone does not enable the service. These credentials are independent
of `WORMHOLE_API_KEY`, which authenticates callers to the proxy and is not forwarded
as an upstream key. For an authenticated oMLX server, use `VLLM_BASE_URL` with a
separate inference-only `VLLM_API_KEY`, not the oMLX admin key.

Model prefixes select a built-in or custom configured provider (prefix-only strings such as `openai/` are rejected with `400 model_required`, and graceful `Shutdown` cancels active SSE streams so client cleanup completes):

| Request model | Provider | Sent model |
| --- | --- | --- |
| `anthropic/claude-sonnet-5` | Anthropic | `claude-sonnet-5` |
| `gemini/gemini-3.6-flash` | Gemini | `gemini-3.6-flash` |
| `ollama/llama3.2` | Ollama | `llama3.2` |
| `gpt-5.6` | default provider | `gpt-5.6` |

Give clients a stable model name with a repeatable startup flag:

```bash
./wormhole serve --model-alias support-chat=anthropic/claude-sonnet-5 \
  --model-alias search-vector=openai/text-embedding-3-small
```

Send `"model":"support-chat"` from any client. Restart the proxy with a new
target to move clients together. All model-taking endpoints resolve aliases
before applying provider-specific controls. Responses and streams report the
concrete model as on a direct route. Rerank uses the upstream response model
when supplied.

Aliases match exact, case-sensitive bare names and take precedence over a
default provider's model of the same name. Use `provider/model` to address
that model directly. Names start with an ASCII letter or digit and may also
contain dots, underscores and hyphens. Duplicate aliases, reserved provider
names and targets with an unconfigured provider fail startup. The part after
the first slash is the literal upstream model ID, including any further slashes.

Supported proxy endpoints:

| Method | Path |
| --- | --- |
| `POST` | `/v1/chat/completions` |
| `POST` | `/v1/responses` |
| `POST` | `/v1/embeddings` |
| `POST` | `/v1/rerank` |
| `GET` | `/v1/models` |
| `GET` | `/health` |

`/v1/models` performs best-effort aggregation across provider catalogs. It
returns HTTP 200 with models from every catalog that succeeds and omits
providers whose catalogs fail. Configured aliases appear under their bare names,
even when a target catalog is unavailable. With no aliases and no successful
catalogs, the model list is empty.

`/v1/chat/completions` accepts `frequency_penalty`, `presence_penalty`, `seed`,
`n` (currently only `1`), and `parallel_tool_calls`, subject to the provider
support rules above. `/v1/embeddings` accepts `encoding_format` as `float`
(default) or `base64`.

The Responses bridge translates function and custom tools to Chat Completions.
Tool types without a portable bridge, including `namespace` and `web_search`,
return `400 invalid_request_error` instead of being silently omitted. The proxy
also rejects empty tool names, malformed or undeclared `tool_choice` values,
and malformed assistant tool-call arguments before provider I/O. No-argument
function calls are normalized to `{}`.

Responses tool streaming opens a stable function item per completed tool
call, emits its arguments once, and finishes each item once. Chat streaming
emits the assistant role once and preserves provider tool indices. Both routes
cancel upstream work on cancellation or encoding/write failure and stop further
completion output after a failure.

Every Responses SSE event has a monotonically increasing `sequence_number`.
Text streams emit item/content creation, text deltas, final text/content, and
item completion before the terminal response; refusals use the matching
refusal lifecycle. Usage includes cached-input and reasoning-output token
details plus additive `cache_write_tokens` when available. Empty or unknown
provider finish reasons map to `other`.

The proxy binds `127.0.0.1:8080` by default. To expose it on another interface
(e.g. `--addr :8080`) you MUST set `WORMHOLE_API_KEY` — an unauthenticated
non-loopback bind is refused at startup. Setting the key requires
`Authorization: Bearer <token>` on `/v1/` requests. When the key is unset on a
loopback bind the proxy logs a startup warning and serves `/v1/` endpoints
without authentication. Authentication scheme matching is case-insensitive, while tokens match exactly;
fixed-size SHA-256 token digests are compared in constant time. Authenticated
non-loopback cleartext serving logs one startup warning. Deploy it behind a
trusted TLS reverse proxy and restrict direct access to the cleartext listener.
Upstream
provider errors are mapped to bounded client messages. Default proxy and
middleware logs contain only bounded error classification and safe request
metadata; they do not emit raw upstream bodies, prompts, credential-bearing
URLs, `WormholeError.Details`, or causes. SDK callers can still inspect
`Details` and `Cause` directly when they intentionally need raw diagnostics.

The proxy accepts OpenAI-style image chat content parts. Data URLs are converted
to inline media before routing, so Gemini models can receive image-aware chat
requests through the same `/v1/chat/completions` endpoint:

```bash
curl -s http://localhost:8080/v1/chat/completions \
	-H 'Content-Type: application/json' \
	-d '{
		"model": "gemini/gemini-2.5-flash-image",
		"messages": [{
			"role": "user",
			"content": [
				{"type": "text", "text": "Describe this image."},
				{"type": "image_url", "image_url": {"url": "data:image/png;base64,..."}}
			]
		}]
	}'
```

### Tool calling through the proxy

The proxy passes tool calling through in both directions. Send OpenAI-style
`tools` and `tool_choice` on a request and the model's `tool_calls` come back on
the response — and as indexed `tool_call` deltas when `"stream": true`. To
continue a multi-turn tool conversation, send the assistant's `tool_calls` and
the matching `tool` results on the next turn.

```bash
curl -s http://localhost:8080/v1/chat/completions \
	-H 'Content-Type: application/json' \
	-d '{
		"model": "anthropic/claude-sonnet-5",
		"messages": [{"role": "user", "content": "What is the weather in SF?"}],
		"tools": [{
			"type": "function",
			"function": {
				"name": "get_weather",
				"description": "Get the current weather for a city",
				"parameters": {
					"type": "object",
					"properties": {"city": {"type": "string"}},
					"required": ["city"]
				}
			}
		}],
		"tool_choice": "auto"
	}'
```

### Structured output through the proxy

Send an OpenAI `response_format` (`{"type": "json_object"}` or a
`{"type": "json_schema", ...}`) and the proxy threads it through to OpenAI and
OpenAI-compatible providers. Anthropic, Gemini, and native Ollama return a clear
`400` for `response_format` — drive structured output for those providers through
the SDK instead.

## Custom Providers

OpenAI-compatible providers only need a name and base URL. Congratulations, you
have installed a new dimension:

```go
client := wormhole.New(
	wormhole.WithOpenAICompatible("perplexity", "https://api.perplexity.ai", types.ProviderConfig{
		APIKey: os.Getenv("PERPLEXITY_API_KEY"),
	}),
)
```

For non-compatible providers, implement `types.Provider` and register a factory.
Yes, you can bring your own weird machine:

```go
client := wormhole.New(
	wormhole.WithCustomProvider("internal", func(config types.ProviderConfig) (types.Provider, error) {
		return NewInternalProvider(config), nil
	}),
	wormhole.WithProviderConfig("internal", types.ProviderConfig{}),
	wormhole.WithDefaultProvider("internal"),
)
```

Custom providers can use `wormholetest` conformance checks to verify the public
provider contract:

```go
func TestInternalProviderConformance(t *testing.T) {
	wmtest.RunProviderConformance(t, wmtest.ProviderConformanceConfig{
		Provider:                NewInternalProviderForTest(),
		CheckStreamCancellation: true,
	})
}
```

`CheckStreamCancellation` is opt-in because the harness passes a pre-canceled
context to `Stream` and requires the provider to return `context.Canceled`,
produce a cancellation chunk, or close promptly.

## Testing: Simulate The Universe First

Use the mock provider to test application logic without network calls. Burning
real tokens to unit-test branching logic is not science; it is a billing event.

```go
import wmtest "github.com/garyblankenship/wormhole/v4/wormholetest"

func TestSummarize(t *testing.T) {
	mock := wmtest.NewMockProvider("openai").
		WithTextResponse(wmtest.TextResponseWith("mock response"))

	client := wormhole.New(
		wormhole.WithCustomProvider("openai", wmtest.MockProviderFactory(mock)),
		wormhole.WithProviderConfig("openai", types.ProviderConfig{}),
		wormhole.WithDefaultProvider("openai"),
	)

	resp, err := client.Text().Model("test-model").Prompt("test").Generate(context.Background())
	require.NoError(t, err)
	require.Equal(t, "mock response", resp.Content())
}
```

For ordered scenarios, `wormholetest.NewScriptedProvider` takes a shared sequence
of `ScriptText` responses and `ScriptStream` chunk fixtures. Register it with
`WithCustomProvider` and `ScriptedProviderFactory`, just like the mock above:

```go
stop := types.FinishReasonStop
scripted, err := wmtest.NewScriptedProvider("fixture", wmtest.Script{
	Operation: wmtest.ScriptStream,
	Chunks: []types.TextChunk{
		{Text: "Hello "},
		{Text: "world", FinishReason: &stop},
		{Usage: &types.Usage{PromptTokens: 4, CompletionTokens: 1}},
	},
})
if err != nil { return err }
client := wormhole.New(
	wormhole.WithCustomProvider("fixture", wmtest.ScriptedProviderFactory(scripted)),
	wormhole.WithProviderConfig("fixture", types.ProviderConfig{}),
	wormhole.WithDefaultProvider("fixture"),
)
defer client.Close()
chunks, result, err := client.Text().Model("offline").Prompt("hello").StreamAndCollect(ctx)
if err != nil { return err }
for chunk := range chunks { fmt.Print(chunk.Content()) }
full, err := result() // drain chunks, or cancel ctx, before waiting for the result
if err != nil { return err } // full retains any collected partial response
fmt.Println(full.Text, full.Usage)
```

`StreamAndCollect` retains text, refusal, thinking, tools, usage and terminal
fields available in the stream. It continues through finish markers to retain
usage trailers and errors; each result and delivered chunk owns detached data.
Metadata, sources, citations and warnings are retained; terminal reference
snapshots replace prior additions. Native metadata is merged by key with later
values taking precedence. Cumulative usage snapshots use the maximum reported
value for each field and cache-write lifetime.
Completed tool calls take precedence over raw argument fragments, and terminal
tool lists replace earlier lists. ID-less completed calls with ambiguous identity
cannot reliably be deduplicated. Streams do not expose response `Created`;
the scalar thinking type cannot preserve multiple block boundaries
or signatures. `StreamAndAccumulate` keeps its text-only behavior and returns
`ctx.Err()` alongside any accumulated partial text when canceled.

Scripts run without network calls, invented responses or timing defaults.
Mismatched operations return `ErrScriptMismatch` without consuming the next
entry; exhaustion returns `ErrScriptExhausted`. An immediate `Script.Error`
consumes its matching entry; use a chunk error for partial stream failures.
A stream lacking a finish marker or chunk error emits `io.ErrUnexpectedEOF`.
Pre-canceled calls consume nothing; cancellation after reservation consumes the
entry. Concurrent callers reserve atomically in lock acquisition order, with
no guarantee about which caller wins. Cancel contexts to stop pending streams;
`Close` is a no-op. Unsupported operations leave the sequence untouched.
JSON-like fixtures are copied; opaque values follow `types.CloneValue` ownership.

### Cache-aware usage estimates

`types.EstimateUsageCost` accepts base rates and explicit cache rates per 1,000
tokens in the same currency. Choose `PromptTokensInclusiveCache` when reported
prompt tokens include cache reads/writes, or `PromptTokensUncached` when prompt
tokens already exclude them. This prevents charging cached input twice.

```go
// Illustrative caller-supplied rates; use your provider's applicable rates.
readRate, writeRate := 0.2, 2.0
estimate, err := types.EstimateUsageCost(
	&types.ModelCost{InputTokens: 1, OutputTokens: 3, Currency: "USD"},
	types.Usage{PromptTokens: 1000, CompletionTokens: 100, CacheReadTokens: 200, CacheWriteTokens: 300},
	types.UsageCostOptions{
		PromptAccounting: types.PromptTokensInclusiveCache,
		CacheReadRate: &readRate, CacheWriteRate: &writeRate,
	},
)
if err != nil { return err }
if estimate.Known { fmt.Println(estimate.Currency, *estimate.Total) }
```

The estimate exposes separate input, output, cache-read and cache-write charges.
A nil price means unknown; a nonnil zero means priced as free. Missing cache
rates matter only when that category has tokens. Missing base pricing leaves
the total unknown. Invalid accounting, token counts and rates return errors.
Reasoning tokens are not charged again on top of completion tokens. Registry
lookups are available through `ModelRegistry.EstimateUsageCost` and
`types.EstimateModelUsageCost`; missing models return an error. Existing
`EstimateCost` APIs keep their prior behavior. Estimates use supplied data and
do not promise invoice accuracy. The offline examples in
`pi_ai_adoption_example_test.go` exercise both APIs.

Project checks:

```bash
make test-short
make test
go test ./...
```

## Development

```bash
git clone https://github.com/garyblankenship/wormhole
cd wormhole
go test -short ./...
go test ./...
```

Benchmarks:

```bash
make bench
go test -bench=. -benchmem .
```

## Security: Do Not Lick The Glowing Cable

- Read provider credentials from environment variables or a secret manager.
- Do not log raw request headers or API keys.
- Use HTTPS for remote provider endpoints.
- Set context deadlines or client timeouts for production requests.
- The proxy binds loopback by default and refuses an unauthenticated non-loopback bind; set `WORMHOLE_API_KEY` to expose it beyond localhost.
- Treat logs like hazardous waste: useful, but not where secrets belong.

## License

MIT. See [LICENSE](LICENSE). If the portal opens, that part is on you.
