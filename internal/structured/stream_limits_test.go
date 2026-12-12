package structured

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestStreamToolsAggregateLimits(t *testing.T) {
	for _, tc := range []struct {
		name     string
		calls    []types.ToolCall
		metadata *types.ResponseMetadata
	}{
		{name: "slots", calls: func() []types.ToolCall {
			calls := make([]types.ToolCall, maxStreamCalls+1)
			for i := range calls {
				calls[i] = types.ToolCall{ID: fmt.Sprint(i), Name: ResultToolName}
			}
			return calls
		}()},
		{name: "map arguments", calls: []types.ToolCall{{Name: ResultToolName, Arguments: map[string]any{"payload": strings.Repeat("x", maxStreamBytes)}}}},
		{name: "aggregate arguments", calls: []types.ToolCall{{Name: ResultToolName, Arguments: map[string]any{"payload": strings.Repeat("x", maxStreamBytes/2)}}, {ID: "other", Name: ResultToolName, Arguments: map[string]any{"payload": strings.Repeat("x", maxStreamBytes/2)}}}},
		{name: "pending metadata", metadata: &types.ResponseMetadata{RequestID: strings.Repeat("x", maxStreamBytes)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := make(chan types.TextChunk, 1)
			in <- types.TextChunk{ToolCalls: tc.calls, ResponseMetadata: tc.metadata}
			close(in)
			chunk := <-StreamTools(context.Background(), map[string]any{}, in)
			if chunk.Error == nil || !strings.Contains(chunk.Error.Error(), "streaming limit") {
				t.Fatalf("expected limit error, got %#v", chunk)
			}
		})
	}
}

func TestStreamToolsMapProjectionAndIncompleteFinish(t *testing.T) {
	for _, finish := range []types.FinishReason{types.FinishReasonToolCalls, types.FinishReasonLength, types.FinishReasonContentFilter, types.FinishReasonIncomplete} {
		t.Run(string(finish), func(t *testing.T) {
			in := make(chan types.TextChunk, 2)
			calls := []types.ToolCall{{ID: "result", Name: ResultToolName, Arguments: map[string]any{"answer": "yes"}}}
			in <- types.TextChunk{ToolCalls: calls}
			in <- types.TextChunk{FinishReason: &finish}
			close(in)
			var final types.TextChunk
			for chunk := range StreamTools(context.Background(), map[string]any{"type": "object"}, in) {
				final = chunk
			}
			expected := finish
			if finish == types.FinishReasonToolCalls {
				expected = types.FinishReasonStop
			}
			out, err := FinishTools(map[string]any{"type": "object"}, &types.TextResponse{FinishReason: finish, ToolCalls: calls})
			if err != nil || out.FinishReason != expected || out.Text != `{"answer":"yes"}` {
				t.Fatalf("unexpected non-stream projection: %#v, error = %v", out, err)
			}
			if final.Error != nil || final.FinishReason == nil || *final.FinishReason != expected || final.Text != `{"answer":"yes"}` {
				t.Fatalf("unexpected projection: %#v", final)
			}
		})
	}
}
