package openai

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestOpenAIUsagePresence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		present bool
		value   any
		want    bool
	}{
		{name: "absent"},
		{name: "null", present: true},
		{name: "empty", present: true, value: map[string]any{}},
		{name: "null_count", present: true, value: map[string]any{"total_tokens": nil}},
		{name: "unknown_count", present: true, value: map[string]any{"search_units": 1}},
		{name: "zero", present: true, value: map[string]any{"total_tokens": 0}, want: true},
		{name: "positive", present: true, value: map[string]any{"total_tokens": 7}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			envelope := map[string]any{"choices": []any{}, "status": "completed"}
			if tc.present {
				envelope["usage"] = tc.value
			}
			body, err := json.Marshal(envelope)
			require.NoError(t, err)
			p := New(types.NewProviderConfig("key"))
			t.Cleanup(func() { _ = p.Close() })
			var chat chatCompletionResponse
			require.NoError(t, json.Unmarshal(body, &chat))
			require.Equal(t, tc.want, p.transformTextResponse(&chat).Usage != nil, "chat")
			var responses responsesResponse
			require.NoError(t, json.Unmarshal(body, &responses))
			require.Equal(t, tc.want, p.transformResponsesTextResponse(&responses).Usage != nil, "responses")
			var embeddings embeddingsResponse
			require.NoError(t, json.Unmarshal(body, &embeddings))
			require.Equal(t, tc.want, p.transformEmbeddingsResponse(&embeddings, "model").Usage != nil, "embeddings")
			var rerank rerankResponse
			require.NoError(t, json.Unmarshal(body, &rerank))
			require.Equal(t, tc.want, p.transformRerankResponse(&rerank, "model").Usage != nil, "rerank")
			chunk, err := p.parseStreamChunk(body)
			require.NoError(t, err)
			require.NotNil(t, chunk)
			require.Equal(t, tc.want, chunk.Usage != nil, "chat stream")
			p.streamingTransformer = nil
			chunk, err = p.parseStreamChunk(body)
			require.NoError(t, err)
			require.Equal(t, tc.want, chunk != nil && chunk.Usage != nil, "fallback chat stream")
			event, err := json.Marshal(map[string]any{"type": responsesEventCompleted, "response": envelope})
			require.NoError(t, err)
			chunk, err = p.parseResponsesStreamChunk(event)
			require.NoError(t, err)
			require.NotNil(t, chunk)
			require.Equal(t, tc.want, chunk.Usage != nil, "responses stream")
			envelope["choices"] = []any{map[string]any{
				"message": map[string]string{"content": "{}"}, "finish_reason": "stop",
			}}
			structuredProvider, _ := newOpenAITestProvider(t, func(w http.ResponseWriter, _ *http.Request) {
				if err := json.NewEncoder(w).Encode(envelope); err != nil {
					t.Errorf("encode structured response: %v", err)
				}
			})
			t.Cleanup(func() { _ = structuredProvider.Close() })
			structuredResponse, err := structuredProvider.Structured(t.Context(), types.StructuredRequest{
				BaseRequest: types.BaseRequest{Model: "fixture"}, Messages: []types.Message{types.NewUserMessage("hello")},
				Mode: types.StructuredModeJSON, Schema: map[string]any{"type": "object"},
			})
			require.NoError(t, err)
			require.Equal(t, tc.want, structuredResponse.Usage != nil, "structured")
		})
	}
}

func TestOpenAINestedUsagePresence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, field, detail string }{
		{"chat_cache", "prompt_tokens_details", "cached_tokens"},
		{"chat_reasoning", "completion_tokens_details", "reasoning_tokens"},
		{"responses_cache", "input_tokens_details", "cached_tokens"},
		{"responses_reasoning", "output_tokens_details", "reasoning_tokens"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body, err := json.Marshal(map[string]any{tc.field: map[string]int{tc.detail: 0}})
			require.NoError(t, err)
			if tc.name == "chat_cache" || tc.name == "chat_reasoning" {
				var raw usage
				require.NoError(t, json.Unmarshal(body, &raw))
				require.NotNil(t, (&Provider{}).convertUsage(raw))
			} else {
				var raw responsesUsage
				require.NoError(t, json.Unmarshal(body, &raw))
				require.NotNil(t, raw.toUsage())
			}
		})
	}
}
