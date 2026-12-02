package wormhole

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/middleware"
	"github.com/garyblankenship/wormhole/v4/providers"
	"github.com/garyblankenship/wormhole/v4/providers/openai"
	"github.com/garyblankenship/wormhole/v4/types"
)

type integrityEmbeddingProvider struct {
	*providers.BaseProvider
	response *types.EmbeddingsResponse
	calls    int
}

func (p *integrityEmbeddingProvider) Embeddings(context.Context, types.EmbeddingsRequest) (*types.EmbeddingsResponse, error) {
	p.calls++
	return p.response, nil
}

func TestEmbeddingIntegrityDoesNotCacheMalformedSuccess(t *testing.T) {
	provider := &integrityEmbeddingProvider{
		BaseProvider: providers.NewBaseProvider("fixture", types.ProviderConfig{}),
		response:     &types.EmbeddingsResponse{Embeddings: []types.Embedding{{Index: 0}}},
	}
	cache := middleware.NewMemoryCache(10)
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	client := New(WithDiscovery(false),
		WithCustomProvider("fixture", func(types.ProviderConfig) (types.Provider, error) { return provider, nil }),
		WithProviderConfig("fixture", types.ProviderConfig{}),
		WithProviderMiddleware(middleware.NewTypedCacheMiddleware(middleware.CacheConfig{Cache: cache, TTL: time.Hour})))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	generate := func() (*types.EmbeddingsResponse, error) {
		return client.Embeddings().Using("fixture").Model("fixture").Input("a", "b").Generate(context.Background())
	}
	response, err := generate()
	require.Error(t, err)
	require.Nil(t, response)
	provider.response = &types.EmbeddingsResponse{Embeddings: []types.Embedding{{Index: 1}, {Index: 0}}}
	response, err = generate()
	require.NoError(t, err)
	require.Len(t, response.Embeddings, 2)
	require.Equal(t, 2, provider.calls)
	_, err = generate()
	require.NoError(t, err)
	require.Equal(t, 2, provider.calls, "only the corrected response should be cached")
}

func (p *integrityEmbeddingProvider) SupportedCapabilities() []types.ModelCapability {
	return []types.ModelCapability{types.CapabilityEmbeddings}
}

func TestEmbeddingIntegrityRejectsInvalidSuccess(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response *types.EmbeddingsResponse
	}{
		{"nil", nil},
		{"missing", &types.EmbeddingsResponse{Embeddings: []types.Embedding{{Index: 0}}}},
		{"duplicate", &types.EmbeddingsResponse{Embeddings: []types.Embedding{{Index: 0}, {Index: 0}}}},
		{"negative", &types.EmbeddingsResponse{Embeddings: []types.Embedding{{Index: -1}, {Index: 0}}}},
		{"out of range", &types.EmbeddingsResponse{Embeddings: []types.Embedding{{Index: 0}, {Index: 2}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &integrityEmbeddingProvider{BaseProvider: providers.NewBaseProvider("fixture", types.ProviderConfig{}), response: tc.response}
			client := New(WithDiscovery(false), WithIdempotencyKey("embedding-integrity"), WithCustomProvider("fixture", func(types.ProviderConfig) (types.Provider, error) { return provider, nil }), WithProviderConfig("fixture", types.ProviderConfig{}))
			t.Cleanup(func() { require.NoError(t, client.Close()) })
			response, err := client.Embeddings().Using("fixture").Model("fixture").Input("a", "b").Generate(context.Background())
			require.Nil(t, response)
			whErr, ok := types.AsWormholeError(err)
			require.True(t, ok)
			require.Equal(t, types.ErrorCodeProvider, whErr.Code)
			require.Equal(t, http.StatusBadGateway, whErr.StatusCode)
			provider.response = &types.EmbeddingsResponse{Embeddings: []types.Embedding{{Index: 1}, {Index: 0}}}
			response, err = client.Embeddings().Using("fixture").Model("fixture").Input("a", "b").Generate(context.Background())
			require.NoError(t, err, "an invalid provider result must not settle as a successful idempotent result")
			require.Len(t, response.Embeddings, 2)
		})
	}
}

func TestEmbeddingIntegrityUsesEffectiveWireInput(t *testing.T) {
	for _, tc := range []struct {
		name     string
		config   types.ProviderConfig
		options  map[string]any
		expected any
		count    int
	}{
		{"original", types.ProviderConfig{}, nil, []any{"a", "b"}, 2},
		{"default", types.ProviderConfig{DefaultProviderOptions: map[string]any{"input": "default"}}, nil, "default", 1},
		{"model", types.ProviderConfig{DefaultProviderOptions: map[string]any{"input": "default"}, ProviderOptionsByModel: map[string]map[string]any{"fixture": {"input": []string{"x", "y", "z"}}}}, nil, []any{"x", "y", "z"}, 3},
		{"request", types.ProviderConfig{DefaultProviderOptions: map[string]any{"input": "default"}}, map[string]any{"input": []int{1, 2, 3}}, []any{float64(1), float64(2), float64(3)}, 1},
		{"token batch", types.ProviderConfig{}, map[string]any{"input": json.RawMessage(`[[1],[2],[3]]`)}, []any{[]any{float64(1)}, []any{float64(2)}, []any{float64(3)}}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
				require.Equal(t, tc.expected, request["input"])
				data := make([]map[string]any, tc.count)
				for i := range data {
					index := tc.count - i - 1
					data[i] = map[string]any{"index": index, "embedding": []float64{float64(index)}}
				}
				w.Header().Set("Request-Id", "embedding-fixture")
				require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"model": "wire-model", "data": data, "usage": map[string]int{"prompt_tokens": 7, "total_tokens": 7}}))
			}))
			defer upstream.Close()
			config := tc.config
			config.BaseURL = upstream.URL
			config.NoAuth = true
			config.DynamicModels = true
			client := New(WithDiscovery(false), WithCustomProvider("fixture", func(cfg types.ProviderConfig) (types.Provider, error) { return openai.NewWithName("fixture", cfg), nil }), WithProviderConfig("fixture", config))
			t.Cleanup(func() { require.NoError(t, client.Close()) })
			response, err := client.Embeddings().Using("fixture").Model("fixture").Input("a", "b").ProviderOptions(tc.options).Generate(context.Background())
			require.NoError(t, err)
			require.Len(t, response.Embeddings, tc.count)
			require.Equal(t, tc.count-1, response.Embeddings[0].Index)
			require.Equal(t, []float64{float64(tc.count - 1)}, response.Embeddings[0].Embedding)
			require.Equal(t, "wire-model", response.Model)
			require.Equal(t, 7, response.Usage.TotalTokens)
			require.Equal(t, "embedding-fixture", response.ResponseMetadata.RequestID)
		})
	}
}
