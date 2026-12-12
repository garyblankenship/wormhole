package openai

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	providerstream "github.com/garyblankenship/wormhole/v4/providers/internal/stream"
	"github.com/garyblankenship/wormhole/v4/types"
)

func TestAuditStreamDistinctToolCalls(t *testing.T) {
	t.Parallel()
	fragments := make([]types.ToolCall, providerstream.MaxToolCalls+1)
	for i := range fragments {
		fragments[i].Index = i
	}
	acc := newStreamFragmentAccumulator()
	require.NoError(t, acc.add(fragments[:providerstream.MaxToolCalls]))
	require.NoError(t, acc.add([]types.ToolCall{{Index: 0, ID: "updated"}}))
	require.ErrorIs(t, acc.add(fragments[providerstream.MaxToolCalls:]), types.ErrStreamToolCallsLimit)
	require.Empty(t, acc.calls)
	require.Empty(t, acc.order)
	require.Zero(t, acc.metadataBytes)
	require.Empty(t, acc.finish())

	upstream, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	input := make(chan types.TextChunk, 1)
	input <- types.TextChunk{Delta: &types.ChunkDelta{ToolCalls: fragments}}
	close(input)
	out := (&Provider{}).accumulatingStream(t.Context(), input, cancel)
	chunk, ok := <-out
	require.True(t, ok)
	require.ErrorIs(t, chunk.Error, types.ErrStreamToolCallsLimit)
	require.Empty(t, chunk.ToolCalls)
	require.ErrorIs(t, upstream.Err(), context.Canceled)
	_, ok = <-out
	require.False(t, ok)
}

func TestAuditStreamToolMetadataBudget(t *testing.T) {
	t.Parallel()
	acc := newStreamFragmentAccumulator()
	big := types.ToolCall{Index: 1, Name: strings.Repeat("x", providerstream.MaxToolMetadataBytes-3)}
	require.NoError(t, acc.add([]types.ToolCall{big, {Index: 2, ID: "ab", Type: "c"}}))
	require.NoError(t, acc.add([]types.ToolCall{big, {Index: 2, ID: "d", Type: "ef"}}))
	require.Equal(t, providerstream.MaxToolMetadataBytes, acc.metadataBytes)
	require.ErrorIs(t, acc.add([]types.ToolCall{{Index: 2, Type: "efg"}}), types.ErrStreamToolCallsLimit)
	require.Empty(t, acc.calls)
	require.Zero(t, acc.metadataBytes)
	require.Empty(t, acc.finish())
}
