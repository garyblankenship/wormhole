package gemini

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestAuditStructuredPrecision(t *testing.T) {
	t.Parallel()
	for _, mode := range []types.StructuredMode{types.StructuredModeJSON, types.StructuredModeStrict} {
		for _, rawMessage := range []bool{false, true} {
			t.Run(string(mode)+map[bool]string{false: "/bytes", true: "/raw"}[rawMessage], func(t *testing.T) {
				t.Parallel()
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, err := io.ReadAll(r.Body)
					if err != nil || !strings.Contains(string(body), `"minimum":9007199254740993`) {
						t.Errorf("schema lost precision: %s (err %v)", body, err)
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"{\"n\":9007199254740993,\"small\":3}"}]},"finishReason":"STOP"}]}`)
				}))
				t.Cleanup(server.Close)
				raw := []byte(`{"type":"object","properties":{"n":{"type":"integer","minimum":9007199254740993},"small":{"type":"integer"}},"required":["n","small"]}`)
				var schema types.Schema = raw
				if rawMessage {
					schema = json.RawMessage(raw)
				}
				g := New("key", types.ProviderConfig{BaseURL: server.URL})
				response, err := g.Structured(t.Context(), types.StructuredRequest{BaseRequest: types.BaseRequest{Model: "test"}, Messages: []types.Message{types.NewUserMessage("go")}, Schema: schema, Mode: mode})
				if err != nil {
					t.Fatal(err)
				}
				data := response.Data.(map[string]any)
				if data["n"] != json.Number("9007199254740993") || data["small"] != float64(3) {
					t.Fatalf("data: %#v", data)
				}
				var typed struct {
					N int64 `json:"n"`
				}
				if err := response.ContentAs(&typed); err != nil || typed.N != 9007199254740993 {
					t.Fatalf("ContentAs: %#v, %v", typed, err)
				}
				if response.Model != "test" || response.Metadata["provider"] != "gemini" {
					t.Fatalf("metadata: %#v", response)
				}
			})
		}
	}
}
