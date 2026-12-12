package wormhole

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/middleware"
	"github.com/garyblankenship/wormhole/v4/providers/openai"
	"github.com/garyblankenship/wormhole/v4/types"
)

type batchInputEmbeddedAdapter struct {
	*openai.Provider
}

func TestEmbeddingsRequestBuilderGenerateBatchedRejectsInputOverrides(t *testing.T) {
	for _, adapter := range []string{"openai", "embedded", "wrapped"} {
		for _, tc := range []struct {
			name    string
			config  types.ProviderConfig
			options map[string]any
		}{
			{name: "request same count", options: map[string]any{"input": []string{"wrong-a", "wrong-b"}}},
			{name: "request scalar", options: map[string]any{"input": "wrong"}},
			{name: "request tokens", options: map[string]any{"input": [][]int{{1}, {2}}}},
			{name: "request null", options: map[string]any{"input": nil}},
			{name: "provider default", config: types.ProviderConfig{DefaultProviderOptions: map[string]any{"input": []string{"wrong-a", "wrong-b"}}}},
			{name: "model default", config: types.ProviderConfig{ProviderOptionsByModel: map[string]map[string]any{"fixture": {"input": []string{"wrong-a", "wrong-b"}}}}},
		} {
			t.Run(adapter+"/"+tc.name, func(t *testing.T) {
				var calls atomic.Int32
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.WriteHeader(http.StatusInternalServerError)
				}))
				defer upstream.Close()
				config := tc.config
				config.BaseURL, config.NoAuth, config.DynamicModels = upstream.URL, true, true
				client := New(WithDiscovery(false),
					WithCustomProvider("fixture", func(cfg types.ProviderConfig) (types.Provider, error) {
						provider := openai.NewWithName("fixture", cfg)
						switch adapter {
						case "embedded":
							return &batchInputEmbeddedAdapter{Provider: provider}, nil
						case "wrapped":
							return types.NewProviderWrapper(types.NewProviderWrapper(provider)), nil
						default:
							return provider, nil
						}
					}), WithProviderConfig("fixture", config))
				t.Cleanup(func() { require.NoError(t, client.Close()) })
				for _, batchSize := range []int{2, 4} {
					response, err := client.Embeddings().Using("fixture").Model("fixture").
						Input("a", "b", "c", "d").ProviderOptions(tc.options).
						GenerateBatched(context.Background(), batchSize)
					require.Error(t, err)
					require.Nil(t, response)
					whErr, ok := types.AsWormholeError(err)
					require.True(t, ok)
					require.Equal(t, types.ErrorCodeValidation, whErr.Code)
					require.Contains(t, err.Error(), "input overrides")
					require.Zero(t, calls.Load(), "reject before the first upstream dispatch")
				}
			})
		}
	}
}

type batchInputMiddleware struct {
	types.ProviderMiddleware
	replaceContext bool
	mutate         func(types.EmbeddingsRequest) types.EmbeddingsRequest
	calls          int
}

func (m *batchInputMiddleware) ApplyEmbeddings(next types.EmbeddingsHandler) types.EmbeddingsHandler {
	return func(ctx context.Context, request types.EmbeddingsRequest) (*types.EmbeddingsResponse, error) {
		m.calls++
		if m.replaceContext {
			ctx = context.Background()
		}
		return next(ctx, m.mutate(request))
	}
}

func TestEmbeddingsRequestBuilderGenerateBatchedMiddlewareInputOverride(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		changeModel, wrapped bool
	}{
		{"request option", false, false},
		{"model option", true, false},
		{"wrapped request option", false, true},
		{"wrapped model option", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer upstream.Close()
			mw := &batchInputMiddleware{mutate: func(request types.EmbeddingsRequest) types.EmbeddingsRequest {
				if tc.changeModel {
					request.Model = "overridden"
				} else {
					request.ProviderOptions = map[string]any{"input": []string{"wrong-a", "wrong-b"}}
				}
				return request
			}}
			var outer []types.ProviderMiddleware
			if !tc.wrapped {
				outer = append(outer, mw)
			}
			client := New(WithDiscovery(false),
				WithCustomProvider("fixture", func(cfg types.ProviderConfig) (types.Provider, error) {
					provider := openai.NewWithName("fixture", cfg)
					if tc.wrapped {
						return types.NewProviderWrapper(provider, mw), nil
					}
					return provider, nil
				}), WithProviderConfig("fixture", types.ProviderConfig{
					BaseURL: upstream.URL, NoAuth: true, DynamicModels: true,
					ProviderOptionsByModel: map[string]map[string]any{"overridden": {"input": []string{"wrong-a", "wrong-b"}}},
				}), WithProviderMiddleware(outer...))
			t.Cleanup(func() { require.NoError(t, client.Close()) })
			response, err := client.Embeddings().Using("fixture").Model("fixture").Input("a", "b", "c", "d").GenerateBatched(context.Background(), 2)
			require.Error(t, err)
			require.Nil(t, response)
			require.Contains(t, err.Error(), "input overrides")
			require.Equal(t, 1, mw.calls)
			require.Zero(t, calls.Load())
		})
	}
}

func TestEmbeddingsRequestBuilderGenerateBatchedPlainOpenAIWithMiddleware(t *testing.T) {
	var batches [][]string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Input []string `json:"input"`
			User  string   `json:"user"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if request.User != "batch-caller" {
			t.Errorf("user = %q, want batch-caller", request.User)
		}
		batches = append(batches, request.Input)
		data := make([]map[string]any, len(request.Input))
		for i, input := range request.Input {
			data[len(data)-1-i] = map[string]any{"index": i, "embedding": []float64{float64(input[0])}}
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"data": data}); err != nil {
			t.Error(err)
		}
	}))
	defer upstream.Close()
	metrics := middleware.NewTypedMetrics()
	client := New(WithDiscovery(false),
		WithCustomProvider("fixture", func(cfg types.ProviderConfig) (types.Provider, error) {
			return openai.NewWithName("fixture", cfg), nil
		}), WithProviderConfig("fixture", types.ProviderConfig{BaseURL: upstream.URL, NoAuth: true, DynamicModels: true}),
		WithProviderMiddleware(middleware.NewTypedMetricsMiddleware(metrics)))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	response, err := client.Embeddings().Using("fixture").Model("fixture").Input("a", "b", "c", "d").
		ProviderOptions(map[string]any{"user": "batch-caller"}).GenerateBatched(context.Background(), 2)
	require.NoError(t, err)
	require.Equal(t, [][]string{{"a", "b"}, {"c", "d"}}, batches)
	require.Len(t, response.Embeddings, 4)
	for i, embedding := range response.Embeddings {
		require.Equal(t, i, embedding.Index)
		require.Equal(t, []float64{float64('a' + i)}, embedding.Embedding)
	}
	requests, _, _ := metrics.GetEmbeddingsStats()
	require.Equal(t, int64(2), requests)
}

func TestEmbeddingsRequestBuilderGenerateBatchedRejectsChangedInput(t *testing.T) {
	for _, wrapped := range []bool{false, true} {
		for _, change := range []string{"in-place reorder", "substitute"} {
			t.Run(fmt.Sprintf("wrapped=%t/%s", wrapped, change), func(t *testing.T) {
				var calls atomic.Int32
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.WriteHeader(http.StatusInternalServerError)
				}))
				defer upstream.Close()
				mw := &batchInputMiddleware{replaceContext: change == "substitute", mutate: func(request types.EmbeddingsRequest) types.EmbeddingsRequest {
					if change == "in-place reorder" {
						request.Input[0], request.Input[1] = request.Input[1], request.Input[0]
					} else {
						request.Input = []string{"other", "a"}
					}
					return request
				}}
				var outer []types.ProviderMiddleware
				if !wrapped {
					outer = append(outer, mw)
				}
				client := New(WithDiscovery(false), WithCustomProvider("fixture", func(cfg types.ProviderConfig) (types.Provider, error) {
					provider := openai.NewWithName("fixture", cfg)
					if wrapped {
						return types.NewProviderWrapper(provider, mw), nil
					}
					return provider, nil
				}), WithProviderConfig("fixture", types.ProviderConfig{BaseURL: upstream.URL, NoAuth: true, DynamicModels: true}), WithProviderMiddleware(outer...))
				t.Cleanup(func() { require.NoError(t, client.Close()) })
				response, err := client.Embeddings().Using("fixture").Model("fixture").Input("b", "a").GenerateBatched(context.Background(), 2)
				require.Error(t, err)
				require.Nil(t, response)
				whErr, ok := types.AsWormholeError(err)
				require.True(t, ok)
				require.Equal(t, types.ErrorCodeValidation, whErr.Code)
				require.Contains(t, err.Error(), "batch input or order")
				require.Equal(t, 1, mw.calls)
				require.Zero(t, calls.Load())
			})
		}
	}
}
