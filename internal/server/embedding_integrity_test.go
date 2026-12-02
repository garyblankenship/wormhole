package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	wormhole "github.com/garyblankenship/wormhole/v4"
	"github.com/garyblankenship/wormhole/v4/types"
)

func TestEmbeddingIntegritySDKAndProxy(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		valid      bool
	}{
		{"partial", `[{"index":0,"embedding":[10]}]`, false},
		{"out of order", `[{"index":1,"embedding":[20]},{"index":0,"embedding":[10]}]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/embeddings" {
					http.NotFound(w, r)
					return
				}
				var wire struct {
					Model string
					Input []string
				}
				if err := json.NewDecoder(r.Body).Decode(&wire); err != nil || wire.Model != "vec" || len(wire.Input) != 2 {
					http.Error(w, "invalid fixture request", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-Id", "fixture-id")
				_, _ = io.WriteString(w, `{"model":"vec","usage":{"prompt_tokens":7,"total_tokens":7},"data":`+tc.data+`}`)
			}))
			t.Cleanup(upstream.Close)
			p := New(Config{DefaultProvider: "fixture", WormholeOpts: []wormhole.Option{
				wormhole.WithOpenAICompatible("fixture", upstream.URL, types.ProviderConfig{NoAuth: true, DynamicModels: true}),
				wormhole.WithDiscovery(false),
			}})
			t.Cleanup(func() { require.NoError(t, p.Shutdown(context.Background())) })
			resp, err := p.wh.Embeddings().Model("vec").Input("first", "second").Generate(context.Background())
			rec := performRequest(p, http.MethodPost, "/v1/embeddings", `{"model":"vec","input":["first","second"]}`)
			if !tc.valid {
				require.Error(t, err)
				require.Nil(t, resp)
				require.Equal(t, http.StatusBadGateway, rec.Code, rec.Body.String())
				require.NotContains(t, rec.Body.String(), `"data"`)
				return
			}
			require.NoError(t, err)
			require.Equal(t, []types.Embedding{{Index: 1, Embedding: []float64{20}}, {Index: 0, Embedding: []float64{10}}}, resp.Embeddings)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, "fixture-id", rec.Header().Get("X-Request-Id"))
			require.JSONEq(t, `{"object":"list","model":"vec","data":[{"object":"embedding","index":1,"embedding":[20]},{"object":"embedding","index":0,"embedding":[10]}],"usage":{"prompt_tokens":7,"total_tokens":7}}`, rec.Body.String())
		})
	}
}
