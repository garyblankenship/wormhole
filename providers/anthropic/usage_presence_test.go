package anthropic

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestAnthropicUsagePresence(t *testing.T) {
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
		{name: "unknown counter", usage: map[string]any{"unknown_tokens": 0}},
		{name: "zero", usage: map[string]any{"input_tokens": 0}, present: true},
		{name: "positive", usage: map[string]any{"input_tokens": 7}, present: true},
		{name: "cache zero", usage: map[string]any{"cache_creation": map[string]any{"ephemeral_5m_input_tokens": 0}}, present: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := map[string]any{"id": "message", "model": "claude", "stop_reason": "end_turn", "content": []any{map[string]any{"type": "text", "text": "{}"}}}
			if !tc.omit {
				payload["usage"] = tc.usage
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Stream bool `json:"stream"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				if !request.Stream {
					_ = json.NewEncoder(w).Encode(payload)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				for _, event := range []any{
					map[string]any{"type": "message_start", "message": payload},
					map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"}, "usage": map[string]any{}},
					map[string]any{"type": "message_stop"},
				} {
					data, _ := json.Marshal(event)
					_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
				}
			}))
			t.Cleanup(server.Close)
			provider := New(types.ProviderConfig{APIKey: "test-key", BaseURL: server.URL}.WithNoRetries())
			t.Cleanup(func() { _ = provider.Close() })
			request := types.TextRequest{BaseRequest: types.BaseRequest{Model: "claude"}}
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
			structured, err := provider.Structured(t.Context(), types.StructuredRequest{BaseRequest: request.BaseRequest, Mode: types.StructuredModeJSON, Schema: map[string]any{"type": "object"}})
			if err != nil {
				t.Fatal(err)
			}
			if (structured.Usage != nil) != tc.present {
				t.Fatalf("structured usage=%+v, want present=%t", structured.Usage, tc.present)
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
				if chunk.IsDone() {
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

func TestAnthropicNestedStreamUsageExplicitZero(t *testing.T) {
	t.Parallel()
	data, _ := json.Marshal(map[string]any{"type": "message_delta", "usage": map[string]any{}, "delta": map[string]any{"usage": map[string]any{"output_tokens": 0}}})
	chunk, err := (&Provider{}).parseStreamChunk(data)
	if err != nil || chunk.Usage == nil {
		t.Fatalf("chunk=%+v, err=%v", chunk, err)
	}
}
