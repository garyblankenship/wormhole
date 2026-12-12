package anthropic

import (
	"context"
	"encoding/json"
	"errors"

	providerstream "github.com/garyblankenship/wormhole/v4/providers/internal/stream"
	"github.com/garyblankenship/wormhole/v4/types"
)

// accumulatedToolCall buffers one in-flight Anthropic tool_use block.
type accumulatedToolCall struct {
	id   string
	typ  string
	name string
	args []byte // accumulated partial_json fragments
}

// streamFragmentAccumulator correlates Anthropic fragments by their wire
// content-block index, which may include gaps occupied by text or thinking.
type streamFragmentAccumulator struct {
	calls         map[int]*accumulatedToolCall
	order         []int
	usage         *types.Usage
	ambiguous     bool // wire indices are not distinguishable; follow recency
	synthetic     int  // next synthetic slot key for collided indices
	argumentBytes int
	metadataBytes int
}

func newStreamFragmentAccumulator() *streamFragmentAccumulator {
	return &streamFragmentAccumulator{calls: make(map[int]*accumulatedToolCall)}
}

func (s *streamFragmentAccumulator) add(frags []types.ToolCall) error {
	for _, fragment := range frags {
		index := fragment.Index
		call, exists := s.calls[index]
		collision := fragment.ID != "" && exists && call.id != "" && call.id != fragment.ID
		if collision {
			// A reused wire index denotes a distinct call; continuations follow it.
			index = s.synthetic - 1
			call, exists = nil, false
		} else if fragment.ID == "" && s.ambiguous && len(s.order) > 0 {
			index = s.order[len(s.order)-1]
			call, exists = s.calls[index], true
		}
		if !exists && len(s.calls) >= providerstream.MaxToolCalls {
			s.discardCalls()
			return types.ErrStreamToolCallsLimit
		}

		var id, typ, name string
		if exists {
			id, typ, name = call.id, call.typ, call.name
		}
		oldMetadata := len(id) + len(typ) + len(name)
		if fragment.ID != "" {
			id = fragment.ID
		}
		if fragment.Type != "" {
			typ = fragment.Type
		}
		if fragment.Name != "" {
			name = fragment.Name
		}
		if fragment.Function != nil && fragment.Function.Name != "" && name == "" {
			name = fragment.Function.Name
		}
		// Check each field against the remaining budget before retaining it.
		metadata := s.metadataBytes - oldMetadata
		for _, field := range []string{id, typ, name} {
			if len(field) > providerstream.MaxToolMetadataBytes-metadata {
				s.discardCalls()
				return types.ErrStreamToolCallsLimit
			}
			metadata += len(field)
		}
		if fragment.Function != nil && len(fragment.Function.Arguments) > providerstream.MaxToolArgumentsBytes-s.argumentBytes {
			s.discardCalls()
			return types.ErrStreamToolArgumentsLimit
		}
		if collision {
			s.ambiguous = true
			s.synthetic = index
		}
		if !exists {
			call = &accumulatedToolCall{}
			s.calls[index] = call
			s.order = append(s.order, index)
		}
		call.id, call.typ, call.name = id, typ, name
		s.metadataBytes = metadata
		if fragment.Function != nil {
			s.argumentBytes += len(fragment.Function.Arguments)
			call.args = append(call.args, fragment.Function.Arguments...)
		}
	}
	return nil
}

func (s *streamFragmentAccumulator) discardCalls() {
	clear(s.calls)
	s.order = nil
	s.argumentBytes = 0
	s.metadataBytes = 0
}

func (s *streamFragmentAccumulator) finish() []types.ToolCall {
	if len(s.calls) == 0 {
		return nil
	}
	out := make([]types.ToolCall, 0, len(s.calls))
	for position, index := range s.order {
		acc := s.calls[index]
		if index < 0 {
			// Synthetic slots come from streams without distinguishable indices;
			// emit sequential positions for them.
			index = position
		}
		argsMap, parseErrMsg := types.ParseToolArgs(string(acc.args), map[string]any{})
		toolCall := types.ToolCall{
			Index:     index,
			ID:        acc.id,
			Type:      acc.typ,
			Name:      acc.name,
			Arguments: argsMap,
			Function: &types.ToolCallFunction{
				Name:      acc.name,
				Arguments: string(acc.args),
			},
		}
		toolCall.MarkArgsError(parseErrMsg)
		out = append(out, toolCall)
	}
	s.calls = nil
	return out
}

// mergeUsage folds cumulative usage counts into the accumulator and attaches
// the merged snapshot to usage and terminal chunks.
func (s *streamFragmentAccumulator) mergeUsage(chunk *types.StreamChunk) {
	if chunk.Usage != nil {
		if s.usage == nil {
			copy := *chunk.Usage
			s.usage = &copy
		} else {
			// Usage events contain cumulative counts, not increments.
			// Preserve input/cache counts omitted by later output updates.
			s.usage.PromptTokens = max(s.usage.PromptTokens, chunk.Usage.PromptTokens)
			s.usage.CompletionTokens = max(s.usage.CompletionTokens, chunk.Usage.CompletionTokens)
			s.usage.CacheReadTokens = max(s.usage.CacheReadTokens, chunk.Usage.CacheReadTokens)
			s.usage.CacheWriteTokens = max(s.usage.CacheWriteTokens, chunk.Usage.CacheWriteTokens)
			if len(chunk.Usage.CacheWriteTokensByTTL) > 0 {
				s.usage.CacheWriteTokensByTTL = cloneTTL(chunk.Usage.CacheWriteTokensByTTL)
			}
			s.usage.TotalTokens = s.usage.PromptTokens + s.usage.CompletionTokens
		}
	}
	if s.usage != nil && (chunk.Usage != nil || chunk.IsDone()) {
		copy := *s.usage
		copy.CacheWriteTokensByTTL = cloneTTL(s.usage.CacheWriteTokensByTTL)
		chunk.Usage = &copy
	}
}

// collectProviderUsage merges provider-native usage entries for the terminal snapshot.
func collectProviderUsage(chunk types.StreamChunk, providerUsage map[string]any) {
	if raw, ok := chunk.Metadata["provider_usage"].(map[string]any); ok {
		for k, v := range raw {
			providerUsage[k] = v
		}
	}
}

// attachNewCitations appends only the citations newly produced by this frame.
func attachNewCitations(raw json.RawMessage, refs *citationAccumulator, chunk *types.StreamChunk) {
	beforeSources, beforeCitations, beforeWarnings := len(refs.sources), len(refs.citations), len(refs.warnings)
	refs.add(raw)
	chunk.Sources = append([]types.Source(nil), refs.sources[beforeSources:]...)
	chunk.Citations = append([]types.Citation(nil), refs.citations[beforeCitations:]...)
	chunk.Warnings = append([]types.ResponseWarning(nil), refs.warnings[beforeWarnings:]...)
	delete(chunk.Metadata, "anthropic_citation")
}

// attachTerminalSnapshot publishes the full citation and provider-usage state
// on the terminal chunk.
func attachTerminalSnapshot(chunk *types.StreamChunk, refs *citationAccumulator, providerUsage map[string]any) {
	chunk.Sources = append([]types.Source(nil), refs.sources...)
	chunk.Citations = append([]types.Citation(nil), refs.citations...)
	chunk.Warnings = append([]types.ResponseWarning(nil), refs.warnings...)
	if len(providerUsage) > 0 {
		if chunk.Metadata == nil {
			chunk.Metadata = make(map[string]any)
		}
		copyUsage := make(map[string]any, len(providerUsage))
		for k, v := range providerUsage {
			copyUsage[k] = v
		}
		chunk.Metadata["provider_usage"] = copyUsage
	}
}

// pendingFragments selects inbound tool-call fragments, preferring the delta
// contract over compatibility aliases on non-terminal chunks.
func pendingFragments(chunk *types.StreamChunk) []types.ToolCall {
	var fragments []types.ToolCall
	if chunk.Delta != nil {
		fragments = chunk.Delta.ToolCalls
	}
	if len(fragments) > 0 || chunk.IsDone() || chunk.Error != nil {
		return fragments
	}
	if len(chunk.ToolCalls) > 0 {
		return chunk.ToolCalls
	}
	if chunk.ToolCall != nil {
		return []types.ToolCall{*chunk.ToolCall}
	}
	return nil
}

// settleToolCalls consumes inbound fragments and, on the terminal or error
// chunk, swaps in the accumulated calls, retaining parser terminal calls when
// nothing was accumulated.
func settleToolCalls(chunk *types.StreamChunk, acc *streamFragmentAccumulator, flushed *bool) {
	if chunk.Delta != nil {
		chunk.Delta.ToolCalls = nil
	}
	// Fragments are consumed here; only completed calls leave the accumulator.
	terminalCalls := chunk.ToolCalls
	chunk.ToolCall = nil
	chunk.ToolCalls = nil
	if *flushed || (!chunk.IsDone() && chunk.Error == nil) {
		return
	}
	chunk.ToolCalls = acc.finish()
	if len(chunk.ToolCalls) == 0 {
		chunk.ToolCalls = terminalCalls
	}
	*flushed = true
}

// streamAssembly owns the request-local interpretation of parsed chunks.
// Delivery and cancellation stay with accumulatingStream.
type streamAssembly struct {
	tools         *streamFragmentAccumulator
	citations     *citationAccumulator
	providerUsage map[string]any
	flushed       bool
}

func newStreamAssembly() *streamAssembly {
	return &streamAssembly{
		tools:         newStreamFragmentAccumulator(),
		citations:     newCitationAccumulator(),
		providerUsage: make(map[string]any),
	}
}

func (s *streamAssembly) apply(chunk types.StreamChunk) types.StreamChunk {
	s.tools.mergeUsage(&chunk)
	collectProviderUsage(chunk, s.providerUsage)
	if raw, ok := chunk.Metadata["anthropic_citation"].(json.RawMessage); ok {
		attachNewCitations(raw, s.citations, &chunk)
	}
	if chunk.IsDone() {
		attachTerminalSnapshot(&chunk, s.citations, s.providerUsage)
	}
	if !s.flushed {
		if err := s.tools.add(pendingFragments(&chunk)); err != nil {
			s.flushed = true
			chunk.Error = err
			chunk.ToolCall = nil
			chunk.ToolCalls = nil
			if chunk.Delta != nil {
				chunk.Delta.ToolCalls = nil
			}
			return chunk
		}
	}
	settleToolCalls(&chunk, s.tools, &s.flushed)
	return chunk
}

// close reports calls left incomplete when upstream closes without settling them.
// After a finish or error, the tool accumulator has already been drained.
func (s *streamAssembly) close() *types.StreamChunk {
	calls := s.tools.finish()
	if len(calls) == 0 {
		return nil
	}
	return &types.StreamChunk{
		Error:     errors.New("stream ended before tool-call completion"),
		ToolCalls: calls,
	}
}

// emitChunk forwards one chunk, letting cancellation win deterministically
// over a waiting receiver.
func emitChunk(ctx context.Context, out chan<- types.StreamChunk, chunk types.StreamChunk) bool {
	select {
	case <-ctx.Done():
		return false
	default:
	}
	select {
	case out <- chunk:
		return true
	case <-ctx.Done():
		return false
	}
}

// accumulatingStream wraps a raw Anthropic chunk channel and stitches streaming
// tool-call fragments. Sole closer of out; every send is ctx-guarded so the
// goroutine exits if the consumer stops reading. On the terminal chunk
// (FinishReason set via message_delta), assembled tool calls are attached.
func (p *Provider) accumulatingStream(ctx context.Context, in <-chan types.StreamChunk, cancel context.CancelFunc) <-chan types.StreamChunk {
	out := make(chan types.StreamChunk)
	go func() {
		defer close(out)
		defer cancel()
		assembly := newStreamAssembly()
		for {
			select {
			case <-ctx.Done():
				return
			case chunk, ok := <-in:
				if !ok {
					if ctx.Err() == nil {
						if tail := assembly.close(); tail != nil {
							emitChunk(ctx, out, *tail)
						}
					}
					return
				}
				assembled := assembly.apply(chunk)
				if assembled.Error != nil {
					cancel()
				}
				if !emitChunk(ctx, out, assembled) || assembled.Error != nil {
					return
				}
			}
		}
	}()
	return out
}
