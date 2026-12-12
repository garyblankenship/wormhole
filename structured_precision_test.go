package wormhole

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestStructuredBuilderLargeIntegerPrecision(t *testing.T) {
	t.Parallel()
	for _, mode := range []types.StructuredMode{types.StructuredModeJSON, types.StructuredModeStrict, types.StructuredModeTools} {
		t.Run(string(mode), func(t *testing.T) {
			t.Parallel()
			const result = `{"id":9007199254740993}`
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				message := map[string]any{"role": "assistant", "content": result}
				finish := "stop"
				if mode == types.StructuredModeTools {
					message["content"] = nil
					message["tool_calls"] = []map[string]any{{
						"id": "final", "type": "function",
						"function": map[string]any{"name": "__wormhole_structured_output", "arguments": result},
					}}
					finish = "tool_calls"
				}
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(map[string]any{
					"id": "precise", "model": "stub-chat",
					"choices": []map[string]any{{"index": 0, "message": message, "finish_reason": finish}},
				}); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(srv.Close)
			client := New(WithLocalOpenAI(srv.URL + "/v1"))
			t.Cleanup(func() { _ = client.Close() })
			builder := client.Structured().Model("stub-chat").Prompt("return id").Schema(json.RawMessage(`{"type":"object","properties":{"id":{"type":"integer"}},"required":["id"]}`)).Mode(mode)
			var resultTyped struct {
				ID int64 `json:"id"`
			}
			if err := builder.GenerateAs(context.Background(), &resultTyped); err != nil {
				t.Fatal(err)
			}
			if resultTyped.ID != 9007199254740993 {
				t.Fatalf("GenerateAs rounded ID: %d", resultTyped.ID)
			}
			response, err := builder.Generate(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if err := response.ContentAs(&resultTyped); err != nil {
				t.Fatal(err)
			}
			if resultTyped.ID != 9007199254740993 {
				t.Fatalf("ContentAs rounded ID: %d", resultTyped.ID)
			}
		})
	}
}
