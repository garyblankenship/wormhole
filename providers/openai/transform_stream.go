package openai

import (
	"encoding/json"

	providerTransform "github.com/garyblankenship/wormhole/v4/providers/internal/transform"
	"github.com/garyblankenship/wormhole/v4/types"
)

// parseStreamChunk parses a streaming chunk
func (p *Provider) parseStreamChunk(data []byte) (*types.TextChunk, error) {
	// Try to use unified streaming transformer if available
	if p.streamingTransformer != nil {
		// ParseChunkWithMap returns the decoded chunk plus the root JSON
		// object, so the provider_usage fidelity metadata reuses the
		// already-decoded usage map instead of unmarshaling every stream
		// event a second time.
		chunk, root, err := p.streamingTransformer.ParseChunkWithMap(data)
		if chunk != nil && err == nil && root != nil {
			if raw, ok := root["usage"].(map[string]any); ok && len(raw) > 0 {
				chunk.Metadata = map[string]any{"provider_usage": raw}
			}
		}
		return chunk, err
	}

	// Fall back to original implementation
	var response streamResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, err
	}

	if len(response.Choices) == 0 && (response.Usage == nil || len(response.Usage.Raw) == 0) {
		return nil, nil
	}

	chunk := &types.StreamChunk{
		ID:    response.ID,
		Model: response.Model,
	}
	if response.Usage != nil && len(response.Usage.Raw) > 0 {
		chunk.Usage = p.convertUsage(*response.Usage)
		chunk.Metadata = map[string]any{"provider_usage": response.Usage.Raw}
	}
	if len(response.Choices) == 0 {
		return chunk, nil
	}

	choice := response.Choices[0]
	chunk.Text = choice.Delta.Content
	chunk.Delta = &types.ChunkDelta{
		Content: choice.Delta.Content,
	}

	if choice.Delta.Refusal != "" {
		chunk.Refusal = choice.Delta.Refusal
		chunk.Delta.Refusal = choice.Delta.Refusal
	}

	if choice.Delta.ReasoningContent != "" {
		thinking := &types.Thinking{Content: choice.Delta.ReasoningContent}
		chunk.Thinking = thinking
		chunk.Delta.Thinking = thinking
	}

	if len(choice.Delta.ToolCalls) > 0 {
		chunk.ToolCalls = p.convertToolCalls(choice.Delta.ToolCalls)
	}

	if choice.FinishReason != "" {
		reason := p.mapFinishReason(choice.FinishReason)
		chunk.FinishReason = &reason
	}

	return chunk, nil
}

// Helper functions

func (p *Provider) convertToolCalls(toolCalls []toolCall) []types.ToolCall {
	result := make([]types.ToolCall, len(toolCalls))

	for i, tc := range toolCalls {
		// Parse arguments from JSON string to map[string]any. For streaming
		// fragments tc.Function.Arguments is partial JSON that will not parse;
		// the accumulator (stream_accumulator.go) stitches fragments by index
		// and parses once. We always carry the raw fragment string in
		// Function.Arguments so the accumulator can reassemble it.
		// Empty default nil: an absent arg set stays a nil map here (the streaming
		// accumulator carries the raw fragment in Function.Arguments and reparses).
		argsMap, parseErrMsg := types.ParseToolArgs(tc.Function.Arguments, nil)

		toolCall := types.ToolCall{
			Index:     i,
			ID:        tc.ID,
			Type:      tc.Type,
			Name:      tc.Function.Name,
			Arguments: argsMap,
			Function: &types.ToolCallFunction{
				Name:      tc.Function.Name,
				Arguments: tc.Function.Arguments,
			},
		}
		if tc.Index != nil {
			toolCall.Index = *tc.Index
		}
		toolCall.MarkArgsError(parseErrMsg)
		result[i] = toolCall
	}

	return result
}

func (p *Provider) convertUsage(u usage) *types.Usage {
	if u.Raw != nil {
		return providerTransform.OpenAIUsageFromMap(u.Raw)
	}
	if u.PromptTokens == 0 && u.CompletionTokens == 0 && u.TotalTokens == 0 &&
		u.PromptCacheHitTokens == 0 && u.PromptTokensDetails == nil && u.CompletionTokensDetails == nil {
		return nil
	}
	usage := &types.Usage{
		PromptTokens:     u.PromptTokens,
		CompletionTokens: u.CompletionTokens,
		TotalTokens:      u.TotalTokens,
	}
	if u.PromptTokensDetails != nil {
		usage.CacheReadTokens = u.PromptTokensDetails.CachedTokens
	}
	if usage.CacheReadTokens == 0 && u.PromptCacheHitTokens > 0 {
		usage.CacheReadTokens = u.PromptCacheHitTokens
	}
	if u.CompletionTokensDetails != nil {
		usage.ReasoningTokens = u.CompletionTokensDetails.ReasoningTokens
	}
	return usage
}

func (p *Provider) mapFinishReason(reason string) types.FinishReason {
	return providerTransform.MapFinishReason(reason)
}
