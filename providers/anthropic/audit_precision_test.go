package anthropic

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestAuditSchemaPrecisionWire(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), `"minimum":9007199254740993`) {
			t.Errorf("wire schema: %s (err %v)", body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"message","model":"test","stop_reason":"end_turn","content":[{"type":"text","text":"{\"n\":9007199254740993}"}]}`)
	}))
	t.Cleanup(server.Close)
	provider := New(types.ProviderConfig{APIKey: "key", BaseURL: server.URL})
	schema := json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer","minimum":9007199254740993}},"required":["n"]}`)
	_, err := provider.Structured(t.Context(), types.StructuredRequest{BaseRequest: types.BaseRequest{Model: "test"}, Messages: []types.Message{types.NewUserMessage("go")}, Schema: schema, Mode: types.StructuredModeStrict})
	if err != nil {
		t.Fatal(err)
	}
}
