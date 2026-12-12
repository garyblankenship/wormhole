package middleware

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/types"
)

type promptEchoProvider struct {
	*types.BaseProvider
	calls int
}

func (p *promptEchoProvider) Text(_ context.Context, r types.TextRequest) (*types.TextResponse, error) {
	p.calls++
	return &types.TextResponse{Text: r.SystemPrompt}, nil
}

func (p *promptEchoProvider) Structured(_ context.Context, r types.StructuredRequest) (*types.StructuredResponse, error) {
	p.calls++
	return &types.StructuredResponse{Data: r.SystemPrompt}, nil
}

func TestAuditSystemPromptCacheIsolation(t *testing.T) {
	t.Parallel()
	cache := NewMemoryCache(8)
	t.Cleanup(func() { require.NoError(t, cache.Close()) })
	provider := &promptEchoProvider{BaseProvider: types.NewBaseProvider("prompt-echo")}
	wrapped := types.NewProviderWrapper(provider, NewTypedCacheMiddleware(CacheConfig{Cache: cache, TTL: time.Hour}))
	for _, prompt := range []string{"first", "second", "", "first"} {
		text := types.TextRequest{SystemPrompt: prompt}
		structured := types.StructuredRequest{SystemPrompt: prompt}
		for _, pair := range [][2]any{{text, &text}, {structured, &structured}} {
			valueKey, err := DefaultCacheKeyGenerator(pair[0])
			require.NoError(t, err)
			pointerKey, err := DefaultCacheKeyGenerator(pair[1])
			require.NoError(t, err)
			require.Equal(t, valueKey, pointerKey)
		}
		plain, err := wrapped.Text(t.Context(), text)
		require.NoError(t, err)
		require.Equal(t, prompt, plain.Text)
		data, err := wrapped.Structured(t.Context(), structured)
		require.NoError(t, err)
		require.Equal(t, prompt, data.Data)
	}
	require.Equal(t, 6, provider.calls)
}
