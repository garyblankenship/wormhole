package wormhole

import (
	"context"
	"strings"

	"github.com/garyblankenship/wormhole/v4/middleware"
	"github.com/garyblankenship/wormhole/v4/types"
)

// A replay hit bypasses the provider chain, including any tenant checks there.
// Resolve every coordinated cache's scope before joining or creating a flight.
func (p *Wormhole) scopedIdempotencyKey(ctx context.Context, operation string, request any) (string, bool) {
	key, ok := p.idempotencyCacheKey(operation, request)
	if !ok || len(p.config.ProviderMiddlewares) == 0 {
		return key, ok
	}
	var scopeCtx context.Context
	for _, mw := range p.config.ProviderMiddlewares {
		cache, ok := mw.(interface {
			IdempotencyScope(context.Context, any) (string, bool)
		})
		if !ok {
			continue
		}
		if scopeCtx == nil {
			// CommonBuilder.idempotencyScope appends provider and endpoint.
			// Audio operations have only a provider. Keep URL colons intact.
			action, route, _ := strings.Cut(operation, ":")
			method, _, _ := strings.Cut(action, ".")
			provider, endpoint, _ := strings.Cut(route, ":")
			scopeCtx = context.WithValue(ctx, middleware.CtxKeyProvider, provider)
			scopeCtx = context.WithValue(scopeCtx, middleware.CtxKeyBaseURLOverride, endpoint)
			scopeCtx = context.WithValue(scopeCtx, middleware.CtxKeyMethod, method)
			request, ok = providerCacheRequest(request)
			if !ok {
				// Operations outside the typed middleware chain keep their own key.
				return key, true
			}
		}
		scope, available := cache.IdempotencyScope(scopeCtx, request)
		if !available {
			return "", false
		}
		if scope != "" {
			key += ":fill:" + scope
		}
	}
	return key, true
}

// Builders track pointers and policy wrappers. FillIdentity receives the value
// type passed to the corresponding typed provider handler.
func providerCacheRequest(request any) (any, bool) {
	switch r := request.(type) {
	case textIdempotencyRequest:
		return *r.Request, true
	case *types.TextRequest:
		return *r, true
	case *types.StructuredRequest:
		return *r, true
	case *types.EmbeddingsRequest:
		return *r, true
	case *types.RerankRequest:
		return *r, true
	case *types.ImageRequest:
		return *r, true
	case types.AudioRequest, types.TextRequest, types.StructuredRequest, types.EmbeddingsRequest, types.RerankRequest, types.ImageRequest:
		return r, true
	default:
		return nil, false
	}
}
