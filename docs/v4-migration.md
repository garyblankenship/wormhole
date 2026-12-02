# Migrate from Wormhole v3 to v4

Install the new module and change all Wormhole imports from
`github.com/garyblankenship/wormhole/v3` to
`github.com/garyblankenship/wormhole/v4`, including subpackages such as `/types`.
Then run `go mod tidy` in your application.

```sh
go get github.com/garyblankenship/wormhole/v4@v4.0.0
```

## Untyped tool arguments

Numbers decoded from provider tool arguments use `json.Number`, not `float64`.
Update type assertions in untyped handlers and code that reads `ToolCall.Arguments`.
Call `Int64()` for integer values or `Float64()` for approximate values, and check
conversion errors. To preserve exact decimals or values larger than `int64`, keep
the numeric literal with `String()`. Typed handlers registered through
`RegisterTypedTool` or `AgentAddTool` still receive their declared Go field types.
Caller-supplied argument maps retain their numeric types.

## Retry and response behavior

- The default retry budget no longer replays non-idempotent requests after a
  transport error. Set an explicit retry budget only when replay is acceptable.
  Retryable HTTP responses still use the configured budget.
- An automatic tool run does not switch models or providers after a handler
  starts. If the continuation fails, handle the error without assuming no work
  occurred.
- Embedding generation rejects responses that do not return exactly one vector
  per effective input. Valid responses still preserve provider order.
