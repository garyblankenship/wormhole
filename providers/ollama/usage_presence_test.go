package ollama

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/types"
)

type usageFixtureClient struct {
	body []byte
}

func (c usageFixtureClient) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.Body != nil {
		_ = request.Body.Close()
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(c.body)),
	}, nil
}

func TestOllamaUsagePresence(t *testing.T) {
	t.Parallel()
	for _, fixture := range []struct {
		name   string
		counts map[string]any
		usage  *types.Usage
	}{
		{name: "absent"},
		{name: "null", counts: map[string]any{"prompt_eval_count": nil, "eval_count": nil}},
		{name: "empty usage", counts: map[string]any{"usage": map[string]any{}}},
		{name: "zero prompt", counts: map[string]any{"prompt_eval_count": 0}, usage: &types.Usage{}},
		{name: "zero completion", counts: map[string]any{"eval_count": 0}, usage: &types.Usage{}},
		{name: "positive", counts: map[string]any{"prompt_eval_count": 7, "eval_count": 3}, usage: &types.Usage{PromptTokens: 7, CompletionTokens: 3, TotalTokens: 10}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			t.Parallel()
			content, err := json.Marshal(map[string]any{"answer": 5})
			require.NoError(t, err)
			payload := map[string]any{
				"model": "fixture", "message": map[string]any{"role": "assistant", "content": string(content)},
				"done": true, "done_reason": "stop",
			}
			for key, value := range fixture.counts {
				payload[key] = value
			}
			body, err := json.Marshal(payload)
			require.NoError(t, err)
			provider, err := New(types.ProviderConfig{BaseURL: "http://fixture.invalid"})
			require.NoError(t, err)
			provider.GetHTTPClient().Transport = usageFixtureClient{body: body}
			t.Cleanup(func() { require.NoError(t, provider.Close()) })
			response, err := provider.Text(t.Context(), types.TextRequest{
				BaseRequest: types.BaseRequest{Model: "fixture"}, Messages: []types.Message{types.NewUserMessage("hello")},
			})
			require.NoError(t, err)
			require.Equal(t, fixture.usage, response.Usage)
			structured, err := provider.Structured(t.Context(), types.StructuredRequest{
				BaseRequest: types.BaseRequest{Model: "fixture"}, Messages: []types.Message{types.NewUserMessage("hello")},
				Schema: map[string]any{"type": "object"},
			})
			require.NoError(t, err)
			require.Equal(t, fixture.usage, structured.Usage)
			chunk, err := provider.parseStreamChunk(body)
			require.NoError(t, err)
			require.Equal(t, fixture.usage, chunk.Usage)
			provider.streamingTransformer = nil
			chunk, err = provider.parseStreamChunk(body)
			require.NoError(t, err)
			require.Equal(t, fixture.usage, chunk.Usage)
		})
	}
}

func TestOllamaUsageSnapshotSurvivesEmptyEvent(t *testing.T) {
	t.Parallel()
	provider, err := New(types.ProviderConfig{BaseURL: "http://fixture.invalid"})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, provider.Close()) })
	var snapshot *types.Usage
	for _, payload := range []map[string]any{
		{"prompt_eval_count": 7, "eval_count": 3, "done": true},
		{},
	} {
		body, err := json.Marshal(payload)
		require.NoError(t, err)
		chunk, err := provider.parseStreamChunk(body)
		require.NoError(t, err)
		if chunk.Usage != nil {
			snapshot = chunk.Usage
		}
	}
	require.Equal(t, &types.Usage{PromptTokens: 7, CompletionTokens: 3, TotalTokens: 10}, snapshot)
}
