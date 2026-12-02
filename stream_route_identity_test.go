package wormhole

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/middleware"
	"github.com/garyblankenship/wormhole/v4/types"
)

type streamRouteIdentityProvider struct{ *types.BaseProvider }

func (p *streamRouteIdentityProvider) Stream(ctx context.Context, request types.TextRequest) (<-chan types.TextChunk, error) {
	baseURL, _ := ctx.Value(middleware.CtxKeyBaseURLOverride).(string)
	signature := request.Messages[0].(*types.AssistantMessage).Thinking.Signature
	return streamChunks(types.TextChunk{Text: baseURL + "/" + signature})()
}

func TestStreamKeepsRouteAfterBuilderReuse(t *testing.T) {
	const initialURL = "http://first.invalid"
	entered, resume := make(chan struct{}), make(chan struct{})
	provider := &streamRouteIdentityProvider{types.NewBaseProvider("first")}
	client := New(WithDiscovery(false), WithModelValidation(false), WithDefaultProvider("first"),
		WithProviderConfig("first", types.ProviderConfig{}),
		WithCustomProvider("first", func(types.ProviderConfig) (types.Provider, error) { return provider, nil }),
		WithAttemptTrace(func(ctx context.Context, event AttemptEvent) {
			if event.Phase == AttemptStarted {
				close(entered)
				select {
				case <-resume:
				case <-ctx.Done():
				}
			}
		}))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	builder := client.Text().BaseURL(initialURL).Model("model").Messages(&types.AssistantMessage{Thinking: &types.Thinking{Signature: "signature"}})
	stream, err := builder.Stream(ctx)
	require.NoError(t, err)
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	builder.Using("second").BaseURL("http://second.invalid")
	close(resume)
	chunks := collectStreamChunks(t, stream)
	require.Len(t, chunks, 1)
	require.Equal(t, initialURL+"/signature", chunks[0].Text)
}

func TestStreamPrimaryFactoryErrorUsesProviderFallback(t *testing.T) {
	failure := errors.New("primary failed to initialize")
	secondary := newNamedFallbackStreamProvider("secondary", map[string]func() (<-chan types.TextChunk, error){
		"backup": streamChunks(types.TextChunk{Text: "backup result"}),
	})
	var events []AttemptEvent
	client := New(WithDiscovery(false), WithModelValidation(false), WithDefaultProvider("primary"),
		WithProviderConfig("primary", types.ProviderConfig{}), WithProviderConfig("secondary", types.ProviderConfig{}),
		WithCustomProvider("primary", func(types.ProviderConfig) (types.Provider, error) { return nil, failure }),
		WithCustomProvider("secondary", func(types.ProviderConfig) (types.Provider, error) { return secondary, nil }),
		WithAttemptTrace(func(_ context.Context, event AttemptEvent) { events = append(events, event) }))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	stream, err := client.Text().Model("first").Prompt("hello").WithFallback("same-provider-model").
		WithProviderFallback(TextRoute{Provider: "secondary", Model: "backup"}).Stream(context.Background())
	require.NoError(t, err)
	chunks := collectStreamChunks(t, stream)
	require.Len(t, chunks, 1)
	require.Equal(t, "backup result", chunks[0].Text)
	require.Len(t, events, 4)
	require.ErrorIs(t, events[1].Error, failure)
	require.Equal(t, "secondary", events[2].Provider)
	require.True(t, events[2].Fallback)
}

func TestIdempotencySettlesSuccessOnLateCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	provider := &remediationCancellationProvider{BaseProvider: types.NewBaseProvider("primary"), text: func(context.Context, types.TextRequest) (*types.TextResponse, error) {
		calls++
		return &types.TextResponse{Text: "completed"}, nil
	}}
	client := New(WithDiscovery(false), WithModelValidation(false), WithDefaultProvider("primary"), WithIdempotencyKey("late-cancel"),
		WithProviderConfig("primary", types.ProviderConfig{}),
		WithCustomProvider("primary", func(types.ProviderConfig) (types.Provider, error) { return provider, nil }),
		WithAttemptTrace(func(_ context.Context, event AttemptEvent) {
			if event.Phase == AttemptSuccess {
				cancel()
			}
		}))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	builder := client.Text().Model("model").Prompt("hello")
	first, err := builder.Generate(ctx)
	require.NoError(t, err)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	duplicate, err := builder.Generate(context.Background())
	require.NoError(t, err)
	require.Equal(t, first.Text, duplicate.Text)
	require.Equal(t, 1, calls)
}
