package types

import "fmt"

// ValidateEmbeddingsResponse requires exactly one uniquely indexed vector for
// each effective input. It preserves the provider's wire order and metadata.
func ValidateEmbeddingsResponse(response *EmbeddingsResponse, inputCount int) error {
	var detail string
	switch {
	case response == nil:
		detail = "provider returned nil embeddings response"
	case len(response.Embeddings) != inputCount:
		detail = fmt.Sprintf("got %d vectors for %d inputs", len(response.Embeddings), inputCount)
	default:
		seen := make([]bool, inputCount)
		for _, embedding := range response.Embeddings {
			if embedding.Index < 0 || embedding.Index >= inputCount {
				detail = fmt.Sprintf("response index %d out of range [0,%d)", embedding.Index, inputCount)
				break
			}
			if seen[embedding.Index] {
				detail = fmt.Sprintf("duplicate response index %d", embedding.Index)
				break
			}
			seen[embedding.Index] = true
		}
	}
	if detail == "" {
		return nil
	}
	err := NewWormholeError(ErrorCodeProvider, "invalid embeddings response", false).
		WithDetails(detail).WithStatusCode(502)
	if response != nil {
		err.Provider = response.Provider
		err.Model = response.Model
		err.ResponseMetadata = CloneResponseMetadata(response.ResponseMetadata)
	}
	return err
}
