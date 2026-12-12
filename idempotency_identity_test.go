package wormhole

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/middleware"
	"github.com/garyblankenship/wormhole/v4/types"
)

type auditTenantKey struct{}

type auditTenantProvider struct {
	*types.BaseProvider
	calls int
}

func (p *auditTenantProvider) Text(ctx context.Context, _ types.TextRequest) (*types.TextResponse, error) {
	p.calls++
	return &types.TextResponse{Text: fmt.Sprintf("%s-%d", ctx.Value(auditTenantKey{}), p.calls)}, nil
}

func TestAuditIdempotencyRespectsFillIdentity(t *testing.T) {
	t.Parallel()
	const name = "tenant-fixture"
	provider := &auditTenantProvider{BaseProvider: types.NewBaseProvider(name)}
	cache := middleware.NewMemoryCache(8)
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	client := New(
		WithDiscovery(false), WithModelValidation(false), WithDefaultProvider(name),
		WithCustomProvider(name, func(types.ProviderConfig) (types.Provider, error) { return provider, nil }),
		WithProviderConfig(name, types.ProviderConfig{}), WithIdempotencyKey("shared"),
		WithProviderMiddleware(middleware.NewTypedCacheMiddleware(middleware.CacheConfig{
			Cache: cache, TTL: time.Hour, CoordinateFills: true, MaxConcurrentFills: 1,
			FillIdentity: func(ctx context.Context, req any) string {
				require.IsType(t, types.TextRequest{}, req)
				require.Equal(t, name, ctx.Value(middleware.CtxKeyProvider))
				require.Equal(t, "text", ctx.Value(middleware.CtxKeyMethod))
				return ctx.Value(auditTenantKey{}).(string)
			},
		})),
	)
	t.Cleanup(func() { require.NoError(t, client.Close()) })

	for _, tc := range []struct{ tenant, want string }{
		{"a", "a-1"}, {"b", "b-2"}, {"a", "a-1"}, {"", "-3"}, {"", "-4"}, {"b", "b-2"},
	} {
		cache.Clear() // Only client idempotency can supply a replay.
		ctx := context.WithValue(t.Context(), auditTenantKey{}, tc.tenant)
		response, err := client.Text().Model("fixture").Prompt("same").Generate(ctx)
		require.NoError(t, err)
		require.Equal(t, tc.want, response.Text)
	}
	require.Equal(t, 4, provider.calls)
}
