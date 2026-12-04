package transform

import (
	"encoding/json"
	"fmt"

	"github.com/garyblankenship/wormhole/v4/types"
)

// parseDefaultUsage parses usage information from generic interface{}
func (t *StreamingTransformer) parseDefaultUsage(data any) (*types.Usage, error) {
	usage := &types.Usage{}

	switch v := data.(type) {
	case map[string]any:
		if promptTokens, ok := v["prompt_tokens"].(float64); ok {
			usage.PromptTokens = int(promptTokens)
		}
		if completionTokens, ok := v["completion_tokens"].(float64); ok {
			usage.CompletionTokens = int(completionTokens)
		}
		if totalTokens, ok := v["total_tokens"].(float64); ok {
			usage.TotalTokens = int(totalTokens)
		}
		// Handle alternative field names
		if promptTokens, ok := v["promptTokenCount"].(float64); ok {
			usage.PromptTokens = int(promptTokens)
		}
		if completionTokens, ok := v["candidatesTokenCount"].(float64); ok {
			usage.CompletionTokens = int(completionTokens)
		}
		if totalTokens, ok := v["totalTokenCount"].(float64); ok {
			usage.TotalTokens = int(totalTokens)
		}
	case []byte:
		var m map[string]any
		if err := json.Unmarshal(v, &m); err != nil {
			return nil, err
		}
		return t.parseDefaultUsage(m)
	default:
		return nil, fmt.Errorf("unsupported usage data type: %T", data)
	}

	return usage, nil
}

// mapDefaultFinishReason maps a finish reason string to FinishReason enum
func (t *StreamingTransformer) mapDefaultFinishReason(reason string) types.FinishReason {
	return MapFinishReason(reason)
}

// Predefined configurations for common providers

// NewOpenAIStreamingTransformer creates a transformer configured for OpenAI
func NewOpenAIStreamingTransformer() *StreamingTransformer {
	return NewStreamingTransformer(StreamingConfig{
		TextFieldPath:       "choices.0.delta.content",
		ToolCallFieldPath:   "choices.0.delta.tool_calls",
		FinishReasonPath:    "choices.0.finish_reason",
		UsagePath:           "usage",
		IDPath:              "id",
		ModelPath:           "model",
		ThinkingPath:        "choices.0.delta.reasoning_content",
		RefusalPath:         "choices.0.delta.refusal",
		FinishReasonAdapter: MapFinishReason,
		UsageAdapter:        openAIStreamUsage,
		ReturnsBatch:        false,
		ChunkType:           "text_chunk",
	})
}

// openAIStreamUsage parses OpenAI streamed usage including the cached-token
// detail that parseDefaultUsage omits. OpenAI-specific: only the OpenAI
// transformer wires this adapter, so other providers keep parseDefaultUsage.
func openAIStreamUsage(data any) (*types.Usage, error) {
	m, ok := data.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unsupported usage data type: %T", data)
	}
	return OpenAIUsageFromMap(m), nil
}

// OpenAIUsageFromMap is shared by unary and streaming Chat Completions decoding.
// Only numeric token fields establish reported usage, including explicit zero.
func OpenAIUsageFromMap(raw map[string]any) *types.Usage {
	result := &types.Usage{}
	reported := false
	readOpenAITokenCount(raw, "prompt_tokens", &result.PromptTokens, &reported)
	readOpenAITokenCount(raw, "completion_tokens", &result.CompletionTokens, &reported)
	readOpenAITokenCount(raw, "total_tokens", &result.TotalTokens, &reported)
	readOpenAITokenCount(raw, "prompt_cache_hit_tokens", &result.CacheReadTokens, &reported)
	if details, ok := raw["prompt_tokens_details"].(map[string]any); ok {
		cached := 0
		readOpenAITokenCount(details, "cached_tokens", &cached, &reported)
		if cached > 0 {
			result.CacheReadTokens = cached
		}
	}
	if details, ok := raw["completion_tokens_details"].(map[string]any); ok {
		readOpenAITokenCount(details, "reasoning_tokens", &result.ReasoningTokens, &reported)
	}
	if !reported {
		return nil
	}
	return result
}

func readOpenAITokenCount(raw map[string]any, key string, destination *int, reported *bool) {
	if value, ok := raw[key].(float64); ok {
		*destination = int(value)
		*reported = true
	}
}

// NewAnthropicStreamingTransformer creates a transformer configured for Anthropic
func NewAnthropicStreamingTransformer() *StreamingTransformer {
	return NewStreamingTransformer(StreamingConfig{
		// Anthropic uses event-based streaming, so paths depend on event type
		// This is a simplified configuration for basic text extraction
		TextFieldPath:       "delta.text",
		FinishReasonPath:    "delta.stop_reason",
		UsagePath:           "usage",
		FinishReasonAdapter: MapFinishReason,
		ReturnsBatch:        false,
		ChunkType:           "stream_chunk",
	})
}

// NewOllamaStreamingTransformer creates a transformer configured for Ollama
func NewOllamaStreamingTransformer() *StreamingTransformer {
	return NewStreamingTransformer(StreamingConfig{
		TextFieldPath:         "message.content",
		FinishReasonPath:      "done",
		ExtraFinishReasonPath: "done_reason",
		IDPath:                "",
		ModelPath:             "model",
		FinishReasonAdapter:   MapFinishReason,
		ReturnsBatch:          false,
		ChunkType:             "text_chunk",
		UsageAdapter:          ollamaStreamUsage,
	})
}

func ollamaStreamUsage(v any) (*types.Usage, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unsupported usage data type: %T", v)
	}
	prompt, hasPrompt := m["prompt_eval_count"].(float64)
	completion, hasCompletion := m["eval_count"].(float64)
	if !hasPrompt && !hasCompletion {
		return nil, nil
	}
	return &types.Usage{PromptTokens: int(prompt), CompletionTokens: int(completion), TotalTokens: int(prompt) + int(completion)}, nil
}

// NewGeminiStreamingTransformer creates a transformer configured for Gemini
// Note: Gemini returns batches of chunks, so this requires custom handling
func NewGeminiStreamingTransformer() *StreamingTransformer {
	return NewStreamingTransformer(StreamingConfig{
		// Gemini requires custom adapter due to batch processing
		ReturnsBatch: true,
		ChunkType:    "text_chunk",
	})
}
