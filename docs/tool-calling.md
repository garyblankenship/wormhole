# Native Tool Use / Function Calling

## Overview

Wormhole now supports **native tool calling** (also known as function calling), allowing you to register Go functions that LLMs can automatically discover and execute. This enables building powerful AI agents that can interact with external systems, databases, APIs, and more.

## Key Features

- ✅ **Automatic Execution** - Tools are executed automatically when the model requests them
- ✅ **Multi-Turn Conversations** - SDK handles the back-and-forth between model and tools seamlessly
- ✅ **Parallel Tool Execution** - Multiple tools are executed concurrently for performance
- ✅ **Error Recovery** - Tool errors are sent back to the model for intelligent retry/adjustment
- ✅ **Thread-Safe Registry** - Register tools from anywhere in your application
- ✅ **Manual Mode** - Opt-out of automatic execution when you need fine-grained control
- ✅ **Infinite Loop Protection** - Max iteration limits prevent runaway tool execution

## Quick Start

### 1. Register Tools

```go
import (
    "context"
    "github.com/garyblankenship/wormhole/v4"
)

client := wormhole.New(wormhole.WithOpenAI("your-api-key"))

// Register a tool with schema and handler
client.RegisterTool(
    "get_weather",                          // Tool name
    "Get current weather for a city",       // Description for the AI
    map[string]any{                         // JSON Schema for validation
        "type": "object",
        "properties": map[string]any{
            "city": map[string]any{
                "type":        "string",
                "description": "City name",
            },
            "unit": map[string]any{
                "type": "string",
                "enum": []string{"celsius", "fahrenheit"},
            },
        },
        "required": []string{"city"},
    },
    func(ctx context.Context, args map[string]any) (any, error) {
        city := args["city"].(string)
        // ... fetch actual weather data ...
        return map[string]any{
            "temperature": 72,
            "condition":   "sunny",
            "humidity":    65,
        }, nil
    },
)
```

### 2. Use Normally - Automatic Execution!

```go
response, err := client.Text().
    Prompt("What's the weather in San Francisco?").
    Generate(context.Background())

fmt.Println(response.Content())
// Output: "The weather in San Francisco is 72°F and sunny with 65% humidity."
```

**What Happens Behind the Scenes:**

1. SDK sends request to model with available tools
2. Model decides to call `get_weather(city="San Francisco")`
3. **SDK automatically executes the tool**
4. SDK sends the result back to the model
5. Model generates the final natural language response
6. You get the complete answer

## Architecture

### Components

```
┌─────────────────────────────────────────────────────────────┐
│                      Wormhole Client                         │
│  ┌──────────────────────────────────────────────────────┐   │
│  │              Tool Registry (Thread-Safe)              │   │
│  │  - get_weather: ToolDefinition{schema, handler}      │   │
│  │  - calculate: ToolDefinition{schema, handler}        │   │
│  │  - search_db: ToolDefinition{schema, handler}        │   │
│  └──────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────┘
                            │
                            ▼
┌─────────────────────────────────────────────────────────────┐
│                    Tool Executor                             │
│  ┌──────────────────────────────────────────────────────┐   │
│  │  1. Execute(toolCall) → runs handler                 │   │
│  │  2. ExecuteAll(toolCalls) → parallel execution       │   │
│  │  3. ExecuteWithTools() → multi-turn orchestration    │   │
│  └──────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────┘
                            │
                            ▼
┌─────────────────────────────────────────────────────────────┐
│                Multi-Turn Conversation Flow                  │
│                                                              │
│  User Prompt                                                 │
│      ↓                                                       │
│  LLM Request (with tools)                                    │
│      ↓                                                       │
│  Tool Calls Returned? ─── No ──→ Final Response             │
│      │                                                       │
│     Yes                                                      │
│      ↓                                                       │
│  Execute Tools (parallel)                                    │
│      ↓                                                       │
│  Send Results to LLM                                         │
│      ↓                                                       │
│  (Repeat until no more tool calls or max iterations)         │
│      ↓                                                       │
│  Final Response                                              │
└─────────────────────────────────────────────────────────────┘
```

### Tool Handler Signature

All tool handlers must implement this signature:

```go
type ToolHandler func(ctx context.Context, arguments map[string]any) (result any, err error)
```

- **ctx**: Context for cancellation and timeouts
- **arguments**: Tool arguments as a map (keys match your schema)

Provider-decoded numbers in untyped argument maps use `json.Number` to preserve
large IDs and decimal precision. Call `Int64()` or `Float64()` and handle the
conversion error. Caller-supplied argument maps retain their numeric types.
`RegisterTypedTool` and `AgentAddTool` convert arguments to the declared Go
fields automatically.
- **result**: Any JSON-serializable value (maps, structs, primitives)
- **err**: Error if execution failed (sent back to model as error message)

## Configuration Options

### Enable/Disable Automatic Execution

```go
// Automatic execution (default when tools are registered)
response, _ := client.Text().
    Prompt("What's the weather?").
    WithToolsEnabled().  // Explicit opt-in
    Generate(ctx)

handlers := map[string]types.ToolHandler{"get_weather": getWeather}
tools := client.ListTools()
prompt := "What's the weather?"

response, err := client.Text().
    Model("gpt-5.6").
    Prompt(prompt).
    Tools(tools...).
    WithToolsDisabled().
    Generate(ctx)
if err != nil {
    return err
}

normalizedCalls := make([]types.ToolCall, 0, len(response.ToolCalls))
for _, call := range response.ToolCalls {
    normalized, err := types.NormalizeToolCall(call)
    if err != nil {
        return err
    }
    normalizedCalls = append(normalizedCalls, normalized)
}

assistant := types.NewAssistantMessage(response.Text)
assistant.ToolCalls = normalizedCalls
assistant.Thinking = response.Thinking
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

`WithToolsDisabled` disables SDK execution; it does not remove the need to send
tool definitions. In manual mode, the caller-owned handler map is the admission
boundary, and the caller owns schema validation, concurrency limits, timeouts,
and retries. The executable
[`examples/tool_calling`](../examples/tool_calling/main.go) example also turns
handler failures into correlated tool-result messages before continuing.

### Generated schemas and validation

Typed schemas recurse through slices, fixed arrays, and nested pointers. Cyclic
types return a schema-generation error. Embedded struct fields follow
`encoding/json` tag, depth, and conflict selection. Numeric constraint tags must
parse completely and be finite. Integer validation accepts finite integral
numbers; enums also enforce their declared type. Generated and JSON-decoded
`required`/`enum` lists are supported. An array schema without `items` accepts
unconstrained JSON array contents.

### Tool result messages

Successful automatically generated tool-result messages contain raw JSON in
`Content`: a string result `hello` becomes `"hello"`, a nil result becomes
`null`, and objects remain JSON objects. Decode `Content` as JSON when consuming
successful results. Handler and serialization failures populate `Error` and
provide readable failure text in `Content`; a value that cannot be serialized
is an execution failure even when the output byte limit is disabled.

Circuit-breaker state is isolated by normalized tool name. Retries track the
current attempt separately from historical metrics, so cancellation during
backoff does not leave an active-handler state.

### Max Iteration Limits

Prevent infinite loops by setting a maximum number of tool execution rounds:

```go
response, _ := client.Text().
    WithMaxToolIterations(5).  // Default is 10 (values <= 0 use default)
    Generate(ctx)
```

### Bound Automatic Tool Execution

Start from the safe defaults, then override only the limits your handlers need:

```go
safety := wormhole.DefaultToolSafetyConfig()
safety.MaxConcurrentTools = 4
safety.ToolQueueTimeout = 5 * time.Second

client := wormhole.New(
    wormhole.WithOpenAI(apiKey),
    wormhole.WithToolSafetyConfig(safety),
)
```

The client shares this admission budget and per-tool circuit-breaker state
across automatic text (`Text().Generate()`) and agent (`Agent().Run()`) tool
execution. When `EnableAdaptiveConcurrency` is enabled, intra-batch worker
parallelism scales up to `AdaptiveMaxCapacity`. A provider response with too
many tool calls is rejected before any handler starts. Once the concurrency
limit is full, `ToolQueueTimeout` bounds the wait for a permit; `ToolTimeout`
starts only after admission. A timed-out handler keeps its permit until it
actually returns. Remaining accepted calls continue through shared admission
and receive a result or an explicit admission/cancellation error. Admission is
bounded and does not promise FIFO ordering.

| Option | Go type | Default | Behavior | Source |
|--------|---------|---------|----------|--------|
| `MaxToolCallsPerRound` | `int` | `32` | Maximum tool calls accepted from one provider response; non-positive values use the default. | `tool_executor_config.go` |
| `MaxConcurrentTools` | `int` | `10` | Maximum handlers running for one client; `0` is unlimited. | `tool_executor_config.go` |
| `ToolQueueTimeout` | `time.Duration` | `30s` | Maximum wait for shared admission; non-positive values use the default. | `tool_executor_config.go` |
| `ToolTimeout` | `time.Duration` | `30s` | Maximum time Wormhole waits for a handler after admission; `0` disables it. | `tool_executor_config.go` |
| `MaxToolOutputSize` | `int` | `10 MiB` | Maximum serialized JSON output bytes, including quotes and `null`; `0` uses the default and a negative value disables the limit. | `tool_executor_config.go` |

`WithToolSafetyConfig` is defined in `options_runtime.go`. Timed-out or canceled
handlers must still return when their context is canceled; see
[Handler Isolation](#handler-isolation).

The output limit applies to single and batch execution. It does not bound
handler allocations or memory used before or during serialization.

Run untrusted tools in a separately isolated process; process isolation is
outside Wormhole's provider-bridge scope.

## Tool Registry API

### Register Tools

```go
client.RegisterTool(name string, description string, schema Schema, handler ToolHandler)
```

### Manage Tools

```go
// Check if tool exists
if client.HasTool("get_weather") {
    // ...
}

// List all registered tools
tools := client.ListTools()
fmt.Printf("Registered: %d tools\n", len(tools))

// Remove a tool
err := client.UnregisterTool("get_weather")

// Remove all tools
client.ClearTools()

// Get count
count := client.ToolCount()
```

## Examples

### Example 1: Weather Tool

```go
client.RegisterTool(
    "get_weather",
    "Get current weather for a city",
    map[string]any{
        "type": "object",
        "properties": map[string]any{
            "city": map[string]any{"type": "string"},
            "unit": map[string]any{
                "type": "string",
                "enum": []string{"celsius", "fahrenheit"},
            },
        },
        "required": []string{"city"},
    },
    func(ctx context.Context, args map[string]any) (any, error) {
        city := args["city"].(string)
        unit := "fahrenheit"
        if u, ok := args["unit"].(string); ok {
            unit = u
        }

        // Fetch from weather API...
        return map[string]any{
            "city":        city,
            "temperature": 72,
            "unit":        unit,
            "condition":   "sunny",
        }, nil
    },
)

response, _ := client.Text().
    Prompt("What's the weather in NYC?").
    Generate(ctx)
```

### Example 2: Database Query Tool

```go
client.RegisterTool(
    "search_users",
    "Search for users in the database",
    map[string]any{
        "type": "object",
        "properties": map[string]any{
            "query": map[string]any{
                "type":        "string",
                "description": "Search query",
            },
            "limit": map[string]any{
                "type":    "integer",
                "minimum": 1,
                "maximum": 100,
            },
        },
        "required": []string{"query"},
    },
    func(ctx context.Context, args map[string]any) (any, error) {
        query := args["query"].(string)
        limit := 10
        if l, ok := args["limit"].(json.Number); ok {
            value, err := l.Int64()
            if err != nil {
                return nil, fmt.Errorf("invalid limit: %w", err)
            }
            limit = int(value)
        }

        // Query your database...
        users, err := db.SearchUsers(ctx, query, limit)
        if err != nil {
            return nil, fmt.Errorf("database error: %w", err)
        }

        return users, nil
    },
)

response, _ := client.Text().
    Prompt("Find users named John").
    Generate(ctx)
```

### Example 3: Multi-Tool Workflow

```go
// Register multiple tools
client.RegisterTool("get_weather", ...)
client.RegisterTool("calculate", ...)
client.RegisterTool("get_current_time", ...)

// The AI can use multiple tools in one conversation
response, _ := client.Text().
    Prompt("What's the weather in London? Also calculate 25 + 17").
    Generate(ctx)

// The SDK automatically:
// 1. Calls get_weather(city="London")
// 2. Calls calculate(expression="25 + 17")
// 3. Sends both results to the model
// 4. Model generates final response using both results
```

## Best Practices

### 1. Clear Tool Descriptions

Help the AI understand when to use each tool:

```go
// ❌ Bad: Vague description
"Get weather"

// ✅ Good: Clear, specific description
"Get the current weather conditions for a given city. Returns temperature, conditions, and humidity."
```

### 2. Comprehensive Schemas

Define proper JSON schemas with descriptions and validation:

```go
map[string]any{
    "type": "object",
    "properties": map[string]any{
        "city": map[string]any{
            "type":        "string",
            "description": "The city name (e.g., 'San Francisco', 'London')",
        },
        "unit": map[string]any{
            "type":        "string",
            "description": "Temperature unit",
            "enum":        []string{"celsius", "fahrenheit"},
        },
    },
    "required": []string{"city"},
}
```

### 3. Descriptive Error Messages

Return errors that help the model understand what went wrong:

```go
func searchTool(ctx context.Context, args map[string]any) (any, error) {
    query := args["query"].(string)

    if len(query) < 3 {
        // ✅ Descriptive error the model can understand
        return nil, fmt.Errorf("search query must be at least 3 characters long, got: %q", query)
    }

    // ❌ Bad: Generic error
    // return nil, fmt.Errorf("invalid input")
}
```

### 4. Context Awareness

Use context for cancellation and timeouts:

```go
func slowTool(ctx context.Context, args map[string]any) (any, error) {
    resultChan := make(chan result)

    go func() {
        // Long-running operation...
        resultChan <- fetchData()
    }()

    select {
    case <-ctx.Done():
        return nil, ctx.Err()  // Respect cancellation
    case r := <-resultChan:
        return r, nil
    }
}
```

### 5. Idempotency

Tools may be called multiple times with the same arguments:

```go
func incrementCounter(ctx context.Context, args map[string]any) (any, error) {
    // ❌ Bad: Side effects without idempotency checks
    counter++

    // ✅ Good: Idempotent design
    key := args["key"].(string)
    value, _ := cache.GetOrSet(key, 1)
    return value, nil
}
```

### 6. Input Validation

Always validate and sanitize inputs:

```go
func queryDB(ctx context.Context, args map[string]any) (any, error) {
    query := args["query"].(string)

    // ✅ Validate before using
    if strings.Contains(query, ";") {
        return nil, fmt.Errorf("invalid query: semicolons not allowed")
    }

    // ✅ Use parameterized queries
    rows, err := db.QueryContext(ctx, "SELECT * FROM users WHERE name = ?", query)
    // ...
}
```

## Advanced Usage

### Error Recovery

Tool errors are sent back to the model, allowing intelligent recovery:

```go
client.RegisterTool(
    "api_call",
    "Call external API",
    schema,
    func(ctx context.Context, args map[string]any) (any, error) {
        result, err := callExternalAPI(args)
        if err != nil {
            // Model receives this error and can:
            // 1. Retry with different parameters
            // 2. Try an alternative approach
            // 3. Inform the user
            return nil, fmt.Errorf("API call failed: %w", err)
        }
        return result, nil
    },
)
```

### Tool-call normalization

Before provider serialization, Wormhole reconciles the provider-neutral
`ToolCall.Name` and `ToolCall.Arguments` fields with the nested OpenAI-compatible
`ToolCall.Function`. Top-level values take precedence and the nested function
fills missing values. No-argument calls become `{}` in both representations.
Conflicting or malformed arguments fail before HTTP I/O instead of being
silently changed or sent upstream.

### Streaming with Tools

Tool calling works with streaming responses:

```go
stream, err := client.Text().
    Prompt("What's the weather?").
    Stream(ctx)

for chunk := range stream {
    if chunk.Error != nil {
        // Handle error
        continue
    }

    // Complete tool calls arrive once on the terminal chunk.
    if len(chunk.ToolCalls) > 0 {
        // Execute the completed calls.
    }

    fmt.Print(chunk.Content())
}
```

OpenAI and Anthropic consume tool fragments internally and emit each complete
call exactly once on the terminal chunk, stamped with the provider wire index
(including Anthropic content-block indices, with identity separation for
streams that omit indices). Custom providers may still surface fragments in
`Delta.ToolCalls`; consumers must treat them as partial and must not execute
them. Execute complete calls, rather than partial argument JSON.

### Manual Tool Execution

Use the exported-only continuation under
[Enable/Disable Automatic Execution](#enabledisable-automatic-execution). The
caller-owned handler map deliberately replaces access to Wormhole's private
registry.

## Troubleshooting

### Tools Not Being Called

**Problem**: Model doesn't use registered tools

**Solutions**:
- ✅ Make tool descriptions clear and specific
- ✅ Verify schema matches expected inputs
- ✅ Check model supports function calling (gpt-5.6, claude-sonnet-5, gemini-3.6-flash)
- ✅ Use explicit prompts: "Use the get_weather tool to..."

### Infinite Tool Loops

**Problem**: Tools called repeatedly without convergence

**Solutions**:
- ✅ Set `WithMaxToolIterations()` to reasonable limit (default: 10)
- ✅ Review tool outputs - ensure they provide useful data
- ✅ Check for circular dependencies between tools
- ✅ Add logging to see what's being called

### Type Assertion Errors

**Problem**: Runtime panic on type assertions

**Solutions**:
- ✅ Use safe type assertions: `if val, ok := args["key"].(string); ok`
- ✅ Define strict schemas to enforce types
- ✅ Validate all inputs before use
- ✅ Return errors instead of panicking

## Handler Isolation

Tool timeouts and cancellation bound Wormhole's wait and retain admission
capacity while a handler is still running. Arbitrary in-process Go handlers
cannot be forcibly killed; isolate hostile or untrusted code in a separate
process. Process isolation is outside the provider-bridge scope.

## See Also

- [Main README](../README.md) - Full Wormhole documentation
- [Examples](../examples/tool_calling/) - Complete working examples
- [Package Reference](https://pkg.go.dev/github.com/garyblankenship/wormhole/v4) - Exported API
