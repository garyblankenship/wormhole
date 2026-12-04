package codex

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestCodexUsagePresence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		omit    bool
		usage   any
		present bool
	}{
		{name: "absent", omit: true},
		{name: "null"},
		{name: "empty", usage: map[string]any{}},
		{name: "null counter", usage: map[string]any{"input_tokens": nil}},
		{name: "unknown", usage: map[string]any{"unknown_tokens": 0}},
		{name: "zero", usage: map[string]any{"input_tokens": 0}, present: true},
		{name: "positive", usage: map[string]any{"input_tokens": 7}, present: true},
		{name: "cache zero", usage: map[string]any{"input_tokens_details": map[string]any{"cached_tokens": 0}}, present: true},
		{name: "reasoning zero", usage: map[string]any{"output_tokens_details": map[string]any{"reasoning_tokens": 0}}, present: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := map[string]any{"id": "response", "model": "codex-test", "status": "completed", "output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": "hello"}}}}}
			if !tc.omit {
				payload["usage"] = tc.usage
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				data, _ := json.Marshal(map[string]any{"type": "response.completed", "response": payload})
				_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
			}))
			t.Cleanup(server.Close)
			credential := Credential{AccessToken: fixtureToken(time.Now().Add(time.Hour).Unix()), AccountID: "account"}
			provider, err := New(types.ProviderConfig{BaseURL: server.URL}.WithNoRetries(), credential, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = provider.Close() })
			request := types.TextRequest{BaseRequest: types.BaseRequest{Model: "codex-test"}, Messages: []types.Message{types.NewUserMessage("hello")}}
			response, err := provider.Text(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			if (response.Usage != nil) != tc.present {
				t.Fatalf("text usage=%+v, want present=%t", response.Usage, tc.present)
			}
			if tc.name == "positive" && response.Usage.PromptTokens != 7 {
				t.Fatalf("text prompt tokens=%d, want 7", response.Usage.PromptTokens)
			}
			chunks, err := provider.Stream(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			var terminal *types.Usage
			for chunk := range chunks {
				if chunk.Error != nil {
					t.Fatal(chunk.Error)
				}
				if chunk.FinishReason != nil {
					terminal = chunk.Usage
				}
			}
			if (terminal != nil) != tc.present {
				t.Fatalf("terminal usage=%+v, want present=%t", terminal, tc.present)
			}
			if tc.name == "positive" && terminal.PromptTokens != 7 {
				t.Fatalf("terminal prompt tokens=%d, want 7", terminal.PromptTokens)
			}
		})
	}
}
