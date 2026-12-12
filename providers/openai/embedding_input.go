package openai

import (
	"bytes"
	"encoding/json"
	"strconv"

	"github.com/garyblankenship/wormhole/v4/internal/embeddingbatch"
	"github.com/garyblankenship/wormhole/v4/types"
)

// EmbeddingInputCount reports the number of inputs after provider defaults,
// model-specific options and request options have been merged. Embedded
// OpenAI-compatible adapters inherit the same wire input semantics.
func (p *Provider) EmbeddingInputCount(request types.EmbeddingsRequest) (int, error) {
	input, ok := p.Config.MergedProviderOptions(request.Model, request.ProviderOptions)["input"]
	if !ok {
		return len(request.Input), nil
	}
	return embeddingInputCount(input)
}

// ValidateEmbeddingBatchInput rejects effective wire input overrides whose
// vectors cannot be mapped to the caller's sub-batch. Embedded OpenAI-compatible
// adapters inherit this guard alongside their input override semantics.
func (p *Provider) ValidateEmbeddingBatchInput(request types.EmbeddingsRequest) error {
	return embeddingbatch.ValidateOptions(p.Config.MergedProviderOptions(request.Model, request.ProviderOptions))
}

func embeddingInputCount(input any) (int, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return 0, types.NewValidationError("input", "encoding", nil, "embedding input cannot be encoded as JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var decoded any
	if decoder.Decode(&decoded) != nil {
		return 0, invalidEmbeddingInputShape()
	}
	if _, ok := decoded.(string); ok {
		return 1, nil
	}
	values, ok := decoded.([]any)
	if !ok || len(values) == 0 {
		return 0, invalidEmbeddingInputShape()
	}
	switch values[0].(type) {
	case string:
		for _, value := range values {
			if _, ok := value.(string); !ok {
				return 0, invalidEmbeddingInputShape()
			}
		}
		return len(values), nil
	case []any:
		for _, value := range values {
			tokens, ok := value.([]any)
			if !ok || !embeddingTokenValues(tokens) {
				return 0, invalidEmbeddingInputShape()
			}
		}
		return len(values), nil
	case json.Number:
		if embeddingTokenValues(values) {
			return 1, nil
		}
	}
	return 0, invalidEmbeddingInputShape()
}

func embeddingTokenValues(values []any) bool {
	for _, value := range values {
		number, ok := value.(json.Number)
		if !ok {
			return false
		}
		if _, err := strconv.ParseUint(string(number), 10, 64); err != nil {
			return false
		}
	}
	return true
}

func invalidEmbeddingInputShape() error {
	return types.NewValidationError("input", "shape", nil, "embedding input must contain uniformly typed texts or nonnegative integer token arrays")
}
