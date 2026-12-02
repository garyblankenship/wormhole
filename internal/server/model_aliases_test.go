package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	wormhole "github.com/garyblankenship/wormhole/v4"
	"github.com/garyblankenship/wormhole/v4/discovery"
	"github.com/garyblankenship/wormhole/v4/types"
)

func TestModelAliasInvalidConfigStopsBeforeBind(t *testing.T) {
	for _, tc := range []struct {
		definitions []string
		message     string
	}{
		{[]string{"team"}, "expected NAME"},
		{[]string{"bad/name=fixture/model"}, "unqualified alias"},
		{[]string{"team=model"}, "expected NAME"},
		{[]string{"team=fixture/"}, "expected NAME"},
		{[]string{"team=fixture/ model"}, "invalid target"},
		{[]string{"team=missing/model"}, "unconfigured provider"},
		{[]string{"team=fixture/one", "team=fixture/two"}, "duplicate"},
		{[]string{"fixture=fixture/model"}, "reserved provider name"},
	} {
		p := New(Config{Addr: "invalid-address", ModelAliases: tc.definitions, WormholeOpts: []wormhole.Option{
			wormhole.WithProviderConfig("fixture", types.ProviderConfig{}), wormhole.WithDiscovery(false),
		}})
		require.ErrorContains(t, p.Start(), tc.message)
		require.NoError(t, p.Shutdown(context.Background()))
	}
}

func TestModelAliasesRemainDiscoverableWhenTargetCatalogFails(t *testing.T) {
	upstream := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	p := New(Config{ModelAliases: []string{"support=fixture/two", "analysis=fixture/one"}, WormholeOpts: []wormhole.Option{
		wormhole.WithProviderConfig("fixture", types.ProviderConfig{BaseURL: upstream.URL}),
		wormhole.WithDiscoveryConfig(discovery.DiscoveryConfig{DisableFileCache: true, DisableBackgroundRefresh: true}),
	}})
	t.Cleanup(func() { require.NoError(t, p.Shutdown(context.Background())) })
	rec := performRequest(p, http.MethodGet, "/v1/models", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "1", rec.Header().Get("X-Wormhole-Discovery-Failed-Count"))
	var out ModelListResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.Len(t, out.Data, 2)
	require.Equal(t, "analysis", out.Data[0].ID)
	require.Equal(t, "support", out.Data[1].ID)
	require.Equal(t, "fixture", out.Data[1].OwnedBy)
}
