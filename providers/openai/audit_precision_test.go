package openai

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestAuditStrictSchemaPrecisionWire(t *testing.T) {
	t.Parallel()
	provider, _ := newOpenAITestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), `"minimum":9007199254740993`) || !strings.Contains(string(body), `"additionalProperties":false`) {
			t.Errorf("wire schema: %s (err %v)", body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chatCompletionResponse{ID: "one", Model: "test", Choices: []chatCompletionChoice{{Message: message{Role: "assistant", Content: `{"n":9007199254740993}`}, FinishReason: "stop"}}})
	})
	schema := json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer","minimum":9007199254740993}},"required":["n"]}`)
	_, err := provider.Structured(t.Context(), types.StructuredRequest{BaseRequest: types.BaseRequest{Model: "test"}, Messages: []types.Message{types.NewUserMessage("go")}, Schema: schema, Mode: types.StructuredModeStrict})
	if err != nil {
		t.Fatal(err)
	}
}
