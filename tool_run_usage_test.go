package wormhole

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestToolRunUsage(t *testing.T) {
	t.Parallel()
	first := &types.Usage{PromptTokens: 3, CompletionTokens: 4, TotalTokens: 7, ReasoningTokens: 2, CacheReadTokens: 1, CacheWriteTokens: 3, CacheWriteTokensByTTL: map[string]int{"5m": 3}}
	last := &types.Usage{PromptTokens: 8, CompletionTokens: 2, TotalTokens: 10, ReasoningTokens: 1, CacheReadTokens: 4, CacheWriteTokens: 6, CacheWriteTokensByTTL: map[string]int{"5m": 1, "1h": 5}}
	both := &types.Usage{PromptTokens: 11, CompletionTokens: 6, TotalTokens: 17, ReasoningTokens: 3, CacheReadTokens: 5, CacheWriteTokens: 9, CacheWriteTokensByTTL: map[string]int{"5m": 4, "1h": 5}}
	for _, tt := range []struct {
		name        string
		first, last *types.Usage
		err         error
		limit       int
		want        types.OperationUsage
	}{
		{"complete", first, last, nil, 2, types.OperationUsage{Reported: both, Calls: 2, CallsWithUsage: 2}},
		{"missing final", first, nil, nil, 2, types.OperationUsage{Reported: first, Calls: 2, CallsWithUsage: 1}},
		{"missing both", nil, nil, nil, 2, types.OperationUsage{Calls: 2}},
		{"reported zero", nil, &types.Usage{}, nil, 2, types.OperationUsage{Reported: &types.Usage{}, Calls: 2, CallsWithUsage: 1}},
		{"failed continuation", first, nil, types.ErrProviderUnavailable, 2, types.OperationUsage{Reported: first, Calls: 2, CallsWithUsage: 1}},
		{"response with error", first, last, context.Canceled, 2, types.OperationUsage{Reported: both, Calls: 2, CallsWithUsage: 2}},
		{"iteration limit", first, nil, nil, 1, types.OperationUsage{Reported: first, Calls: 1, CallsWithUsage: 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			executor := remediationToolExecutor(t, DefaultToolSafetyConfig(), map[string]types.ToolHandler{"lookup": func(context.Context, map[string]any) (any, error) { return "found", nil }})
			handlerCalls := 0
			final := &types.TextResponse{Text: "done", Usage: tt.last}
			handler := func(context.Context, types.TextRequest) (*types.TextResponse, error) {
				handlerCalls++
				if handlerCalls == 1 {
					return &types.TextResponse{ToolCalls: []types.ToolCall{{Name: "lookup", ID: "1"}}, Usage: tt.first}, nil
				}
				return final, tt.err
			}
			response, err := executor.executeWithTools(t.Context(), types.TextRequest{}, handler, tt.limit)
			require.Equal(t, tt.want.Calls, handlerCalls)
			if tt.err != nil || tt.limit == 1 {
				var run *ToolRunError
				require.ErrorAs(t, err, &run)
				require.Equal(t, &tt.want, run.OperationUsage)
				var effect *toolContinuationError
				require.ErrorAs(t, err, &effect)
				if tt.err != nil {
					require.ErrorIs(t, err, tt.err)
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, &tt.want, response.OperationUsage)
			require.Equal(t, tt.last, response.Usage)
			require.Nil(t, final.OperationUsage)
			copy := types.CloneTextResponse(response)
			copy.OperationUsage.Calls = 99
			if copy.OperationUsage.Reported != nil && copy.OperationUsage.Reported.CacheWriteTokensByTTL != nil {
				copy.OperationUsage.Reported.CacheWriteTokensByTTL["5m"] = 99
			}
			require.Equal(t, &tt.want, response.OperationUsage)
		})
	}
}

func TestToolRunUsageBuilderFallbackAndCache(t *testing.T) {
	t.Parallel()
	first := &providerFallbackTextProvider{BaseProvider: types.NewBaseProvider("primary"), err: types.NewIncompleteGenerationError(&types.TextResponse{Usage: &types.Usage{TotalTokens: 9}})}
	second := &providerFallbackTextProvider{BaseProvider: types.NewBaseProvider("secondary"), response: "done"}
	client := New(WithDiscovery(false), WithIdempotencyKey("tool-run"), WithProviderConfig("primary", types.ProviderConfig{}), WithProviderConfig("secondary", types.ProviderConfig{}),
		WithCustomProvider("primary", func(types.ProviderConfig) (types.Provider, error) { return first, nil }), WithCustomProvider("secondary", func(types.ProviderConfig) (types.Provider, error) { return second, nil }))
	t.Cleanup(func() { _ = client.Close() })
	request := client.Text().Using("primary").Model("m").WithToolsEnabled().WithProviderFallback(TextRoute{Provider: "secondary", Model: "m"}).Prompt("hello")
	resp, err := request.Generate(t.Context())
	require.NoError(t, err)
	want := &types.OperationUsage{Reported: &types.Usage{TotalTokens: 9}, Calls: 2, CallsWithUsage: 1}
	require.Equal(t, want, resp.OperationUsage)
	resp.OperationUsage.Reported.TotalTokens = 99
	first.err = errors.New("unexpected replay")
	resp, err = request.Generate(t.Context())
	require.NoError(t, err)
	require.Equal(t, want, resp.OperationUsage)
}
