package types

import (
	"context"
	"fmt"
	"io"
)

// TextAdapter is the provider contract for generating and streaming text.
type TextAdapter interface {
	io.Closer

	// Core provider info
	Name() string
	SupportedCapabilities() []ModelCapability

	// Text generation
	Text(ctx context.Context, request TextRequest) (*TextResponse, error)

	// Stream returns chunks until the channel closes. Usage and errors may follow
	// the finish reason. Inspect every chunk and cancel ctx if you stop
	// reading early. EOF without a provider completion event or supported end
	// marker is a stream error; a completed response may contain no text.
	Stream(ctx context.Context, request TextRequest) (<-chan TextChunk, error)
}

// Provider is the full SDK adapter contract.
type Provider interface {
	TextAdapter

	// Structured output
	Structured(ctx context.Context, request StructuredRequest) (*StructuredResponse, error)

	// Embeddings
	Embeddings(ctx context.Context, request EmbeddingsRequest) (*EmbeddingsResponse, error)

	// Rerank
	Rerank(ctx context.Context, request RerankRequest) (*RerankResponse, error)

	// Audio operations
	Audio(ctx context.Context, request AudioRequest) (*AudioResponse, error)
	SpeechToText(ctx context.Context, request SpeechToTextRequest) (*SpeechToTextResponse, error)
	TextToSpeech(ctx context.Context, request TextToSpeechRequest) (*TextToSpeechResponse, error)

	// Image operations
	Images(ctx context.Context, request ImagesRequest) (*ImagesResponse, error)
	GenerateImage(ctx context.Context, request ImageRequest) (*ImageResponse, error)
}

// BaseProvider provides default "not implemented" implementations for all methods
// Embed this in your provider and override only the methods you support
type BaseProvider struct {
	name string
}

// NewBaseProvider creates a new base provider
func NewBaseProvider(name string) *BaseProvider {
	return &BaseProvider{name: name}
}

// Name returns the provider name
func (bp *BaseProvider) Name() string {
	return bp.name
}

// SupportedCapabilities returns an empty slice of capabilities by default
func (bp *BaseProvider) SupportedCapabilities() []ModelCapability {
	return []ModelCapability{}
}

// NotImplementedError returns a standard not implemented error
func (bp *BaseProvider) NotImplementedError(method string) error {
	return NewWormholeError(ErrorCodeProvider, fmt.Sprintf("%s provider does not support %s", bp.name, method), false)
}

// Default implementations that return not implemented errors
func (bp *BaseProvider) Text(ctx context.Context, request TextRequest) (*TextResponse, error) {
	return nil, bp.NotImplementedError("Text")
}

func (bp *BaseProvider) Stream(ctx context.Context, request TextRequest) (<-chan TextChunk, error) {
	return nil, bp.NotImplementedError("Stream")
}

func (bp *BaseProvider) Structured(ctx context.Context, request StructuredRequest) (*StructuredResponse, error) {
	return nil, bp.NotImplementedError("Structured")
}

func (bp *BaseProvider) Embeddings(ctx context.Context, request EmbeddingsRequest) (*EmbeddingsResponse, error) {
	return nil, bp.NotImplementedError("Embeddings")
}

func (bp *BaseProvider) Rerank(ctx context.Context, request RerankRequest) (*RerankResponse, error) {
	return nil, bp.NotImplementedError("Rerank")
}

func (bp *BaseProvider) Audio(ctx context.Context, request AudioRequest) (*AudioResponse, error) {
	return nil, bp.NotImplementedError("Audio")
}

func (bp *BaseProvider) SpeechToText(ctx context.Context, request SpeechToTextRequest) (*SpeechToTextResponse, error) {
	return nil, bp.NotImplementedError("SpeechToText")
}

func (bp *BaseProvider) TextToSpeech(ctx context.Context, request TextToSpeechRequest) (*TextToSpeechResponse, error) {
	return nil, bp.NotImplementedError("TextToSpeech")
}

func (bp *BaseProvider) Images(ctx context.Context, request ImagesRequest) (*ImagesResponse, error) {
	if len(request.ReferenceImages) > 0 {
		return nil, NewValidationError("reference_images", "unsupported", nil, "provider does not support reference images")
	}
	return nil, bp.NotImplementedError("Images")
}

func (bp *BaseProvider) GenerateImage(ctx context.Context, request ImageRequest) (*ImageResponse, error) {
	if len(request.ReferenceImages) > 0 {
		return nil, NewValidationError("reference_images", "unsupported", nil, "provider does not support reference images")
	}
	return nil, bp.NotImplementedError("GenerateImage")
}

// Close implements io.Closer interface for BaseProvider
func (bp *BaseProvider) Close() error {
	// Base provider has no resources to clean up
	return nil
}
