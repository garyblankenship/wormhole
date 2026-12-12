package server

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/garyblankenship/wormhole/v4/types"
)

// Responses retains its output until the final envelope. Match the proxy's
// 20 MiB request cap for retained payload and allow at most 1,024 output items
// and tool identity/index slots. Argument bytes reserve a second copy for
// decoded custom input; builders, JSON framing and fixed item overhead add a
// bounded constant factor to this payload budget.
const (
	maxResponsesRetainedBytes = maxProxyRequestBodyBytes
	maxResponsesOutputItems   = 1024
)

var errResponsesStreamLimit = errors.New("retained output limit exceeded")

type responsesStreamLimits struct {
	bytes int
	items int
}

type responsesStreamBudget struct {
	limits responsesStreamLimits
	bytes  int
}

func (b *responsesStreamBudget) reserve(n int) error {
	if n < 0 || n > b.limits.bytes-b.bytes {
		return errResponsesStreamLimit
	}
	b.bytes += n
	return nil
}

// Check identity maps before streamToolState can grow them. Process one fragment
// at a time so even a single chunk with many tool calls has bounded local state.
func (b *responsesStreamBudget) toolDelta(ctx context.Context, state *streamToolState, fragment types.ToolCall, live bool) ([]ChatToolCall, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	idx, knownID := state.index[fragment.ID]
	if fragment.ID == "" {
		idx = state.last
		if idx < 0 {
			idx = state.next
		}
	} else if !knownID {
		idx = state.next
		if len(state.index) >= b.limits.items {
			return nil, errResponsesStreamLimit
		}
		if err := b.reserve(len(fragment.ID)); err != nil {
			return nil, err
		}
	}
	if live {
		idx = fragment.Index
	}
	name := fragment.Name
	if fragment.Function != nil && name == "" {
		name = fragment.Function.Name
	}
	if !state.opened[idx] {
		if len(state.opened) >= b.limits.items {
			return nil, errResponsesStreamLimit
		}
		// A provider can reuse an ID at a different wire index. Each new
		// output item retains that ID even when the lookup map already has it.
		if knownID {
			if err := b.reserve(len(fragment.ID)); err != nil {
				return nil, err
			}
		}
		if err := b.reserve(len(name)); err != nil {
			return nil, err
		}
	}
	args := ""
	if fragment.Function != nil {
		args = fragment.Function.Arguments
	} else if fragment.Arguments != nil {
		// Map-valued complete calls need one serialization before their byte
		// size is known. Do not retain or emit it until the budget accepts it.
		if encoded, err := json.Marshal(fragment.Arguments); err == nil {
			args = string(encoded)
		}
	}
	// Subtraction-based checks avoid integer overflow for untrusted lengths.
	if err := b.reserve(len(args)); err != nil {
		return nil, err
	}
	if err := b.reserve(len(args)); err != nil {
		return nil, err
	}
	fragment.Function = &types.ToolCallFunction{Name: name, Arguments: args}
	fragment.Arguments = nil
	chunk := types.TextChunk{ToolCalls: []types.ToolCall{fragment}}
	if live {
		chunk = types.TextChunk{Delta: &types.ChunkDelta{ToolCalls: []types.ToolCall{fragment}}}
	}
	return state.delta(chunk), nil
}

func writeResponsesLimitFailure(sse *responsesSSEWriter, responseID, model string, createdAt int64) {
	sse.write(responsesEvent{Type: "response.failed", Response: &responsesEnvelope{
		ID: responseID, Object: "response", CreatedAt: createdAt, Status: "failed", Model: model,
		Output: []responsesOutputItem{}, Error: map[string]any{
			"code": "response_limit_exceeded", "type": "server_error", "message": "Responses stream exceeded its retained output limit",
		},
	}})
}
