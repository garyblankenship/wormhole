package wormhole_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/providers/openai"
	"github.com/garyblankenship/wormhole/v4/types"
)

func TestOpenAICacheUsageParity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		usage map[string]any
		want  int
	}{
		{name: "fallback", usage: map[string]any{"prompt_tokens": 10, "prompt_cache_hit_tokens": 7}, want: 7},
		{name: "precedence", usage: map[string]any{"prompt_cache_hit_tokens": 7, "prompt_tokens_details": map[string]int{"cached_tokens": 3}}, want: 3},
		{name: "zero_detail_fallback", usage: map[string]any{"prompt_cache_hit_tokens": 7, "prompt_tokens_details": map[string]int{"cached_tokens": 0}}, want: 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Stream bool `json:"stream"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("decode request: %v", err)
					return
				}
				if !request.Stream {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"choices": []any{map[string]any{"message": map[string]string{"content": "hello"}, "finish_reason": "stop"}},
						"usage":   tc.usage,
					})
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				for _, event := range []map[string]any{
					{"choices": []any{map[string]any{"delta": map[string]string{"content": "hello"}}}},
					{"choices": []any{map[string]any{"delta": map[string]string{}, "finish_reason": "stop"}}},
					{"choices": []any{}, "usage": tc.usage},
					{"choices": []any{}, "usage": map[string]any{}},
				} {
					data, err := json.Marshal(event)
					if err != nil {
						t.Errorf("encode event: %v", err)
						return
					}
					_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
				}
				_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			t.Cleanup(server.Close)
			provider := openai.New(types.ProviderConfig{BaseURL: server.URL, APIKey: "fixture"})
			client := collectClient(t, provider)
			request := types.TextRequest{BaseRequest: types.BaseRequest{Model: "fixture"}, Messages: []types.Message{types.NewUserMessage("hello")}}
			response, err := provider.Text(t.Context(), request)
			require.NoError(t, err)
			require.NotNil(t, response.Usage)
			require.Equal(t, tc.want, response.Usage.CacheReadTokens)
			stream, err := provider.Stream(t.Context(), request)
			require.NoError(t, err)
			var reported *types.Usage
			for chunk := range stream {
				require.NoError(t, chunk.Error)
				if chunk.Usage != nil {
					reported = chunk.Usage
				}
			}
			require.NotNil(t, reported)
			require.Equal(t, tc.want, reported.CacheReadTokens)
			stream, result, err := client.Text().Model("fixture").Prompt("hello").StreamAndCollect(t.Context())
			require.NoError(t, err)
			for chunk := range stream {
				require.NoError(t, chunk.Error)
			}
			response, err = result()
			require.NoError(t, err)
			require.NotNil(t, response.Usage)
			require.Equal(t, tc.want, response.Usage.CacheReadTokens)
			require.Equal(t, float64(7), response.Metadata["provider_usage"].(map[string]any)["prompt_cache_hit_tokens"])
		})
	}
}
