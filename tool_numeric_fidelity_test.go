package wormhole

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestTypedToolNumericFidelity(t *testing.T) {
	client := New(WithDiscovery(false))
	t.Cleanup(func() { _ = client.Close() })
	type arguments struct {
		ID int64 `json:"id" tool:"required"`
	}
	var got int64
	err := RegisterTypedTool(client, "lookup", "Lookup an exact ID", func(_ context.Context, args arguments) (string, error) {
		got = args.ID
		return "found", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	executor := client.newToolExecutor(client.toolRegistry)
	result := executor.Execute(context.Background(), types.ToolCall{
		ID: "lookup-1", Function: &types.ToolCallFunction{Name: "lookup", Arguments: `{"id":9007199254740993}`},
	})
	if result.Error != "" {
		t.Fatal(result.Error)
	}
	if got != 9007199254740993 {
		t.Fatalf("handler ID = %d", got)
	}
	result = executor.Execute(context.Background(), types.ToolCall{
		ID: "lookup-2", Function: &types.ToolCallFunction{Name: "lookup", Arguments: `{"id":9.007199254740993e15}`},
	})
	if result.Error != "" || got != 9007199254740993 {
		t.Fatalf("exponent integer changed: %d, error %q", got, result.Error)
	}
}

func TestAgentAddToolNumericFidelity(t *testing.T) {
	client := New(WithDiscovery(false))
	t.Cleanup(func() { _ = client.Close() })
	builder := client.Agent()
	type arguments struct {
		ID int64 `json:"id" tool:"required"`
	}
	if err := AgentAddTool(builder, "lookup", "Lookup an exact ID", func(_ context.Context, args arguments) (int64, error) {
		return args.ID, nil
	}); err != nil {
		t.Fatal(err)
	}
	definition := builder.tools.Get("lookup")
	for _, value := range []any{json.Number("9007199254740993"), json.Number("9.007199254740993e15"), int64(9007199254740993), float64(42)} {
		result, err := definition.Handler(t.Context(), map[string]any{"id": value})
		if err != nil {
			t.Fatalf("value %#v: %v", value, err)
		}
		want := int64(9007199254740993)
		if value == float64(42) {
			want = 42
		}
		if result != want {
			t.Fatalf("value %#v: got %#v, want %d", value, result, want)
		}
	}
}

func TestTypedToolCanonicalNumbersBoundedExponent(t *testing.T) {
	for _, literal := range []json.Number{"1e999999999", "1e-999999999", "18446744073709551616", "-9223372036854775809"} {
		if got := canonicalTypedToolNumbers(literal); got != literal {
			t.Fatalf("literal %q expanded to %#v", literal, got)
		}
	}
	if got := canonicalTypedToolNumbers(json.Number("1.8446744073709551615e19")); got != json.Number("18446744073709551615") {
		t.Fatalf("uint64 maximum changed: %#v", got)
	}
}

func TestTypedToolNumericFidelityGenerate(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, `{"id":"first","choices":[{"message":{"role":"assistant","tool_calls":[{"id":"lookup-1","type":"function","function":{"name":"lookup","arguments":"{\"id\":9007199254740993}"}}]},"finish_reason":"tool_calls"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"last","choices":[{"message":{"role":"assistant","content":"found"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(server.Close)
	client := New(WithDiscovery(false), WithIdempotencyKey("numeric-fidelity"), WithOpenAI("test-key", types.ProviderConfig{BaseURL: server.URL}))
	t.Cleanup(func() { _ = client.Close() })
	type arguments struct {
		ID int64 `json:"id" tool:"required"`
	}
	var got int64
	if err := RegisterTypedTool(client, "lookup", "Lookup an exact ID", func(_ context.Context, args arguments) (string, error) {
		got = args.ID
		return "found", nil
	}); err != nil {
		t.Fatal(err)
	}
	response, err := client.Text().Model("test-model").Prompt("lookup").Generate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got != 9007199254740993 || response.Text != "found" {
		t.Fatalf("handler ID = %d, response = %#v", got, response)
	}
	if _, err := client.Text().Model("test-model").Prompt("lookup").Generate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("cached generation made %d upstream calls, want 2", calls.Load())
	}
}
