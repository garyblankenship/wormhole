package types

import (
	"context"

	"github.com/garyblankenship/wormhole/v4/internal/embeddingbatch/constraint"
)

// ReferenceImageSupport is an optional image-adapter capability. Third-party
// adapters that encode ImagesRequest.ReferenceImages expose this method so the
// public image builder can validate support before sending a request.
type ReferenceImageSupport interface {
	SupportsReferenceImages() bool
}

// ProviderWrapper wraps a provider with middleware capabilities
type ProviderWrapper struct {
	provider Provider
	chain    *ProviderMiddlewareChain
}

var _ Provider = (*ProviderWrapper)(nil)

// NewProviderWrapper creates a new provider wrapper with middleware
func NewProviderWrapper(provider Provider, middlewares ...ProviderMiddleware) *ProviderWrapper {
	return &ProviderWrapper{
		provider: provider,
		chain:    NewProviderChain(middlewares...),
	}
}

// Name returns the underlying provider name
func (w *ProviderWrapper) Name() string {
	return w.provider.Name()
}

// SupportedCapabilities returns the underlying provider's supported capabilities
func (w *ProviderWrapper) SupportedCapabilities() []ModelCapability {
	return w.provider.SupportedCapabilities()
}

// SupportsReferenceImages forwards the underlying adapter's optional capability.
func (w *ProviderWrapper) SupportsReferenceImages() bool {
	adapter, ok := w.provider.(ReferenceImageSupport)
	return ok && adapter.SupportsReferenceImages()
}

// Close closes the underlying provider
func (w *ProviderWrapper) Close() error {
	return w.provider.Close()
}

// Text implements text generation with middleware
func (w *ProviderWrapper) Text(ctx context.Context, request TextRequest) (*TextResponse, error) {
	handler := w.chain.ApplyText(w.provider.Text)
	return handler(ctx, request)
}

// Stream implements streaming with middleware
func (w *ProviderWrapper) Stream(ctx context.Context, request TextRequest) (<-chan TextChunk, error) {
	handler := w.chain.ApplyStream(w.provider.Stream)
	return handler(ctx, request)
}

// Structured implements structured output with middleware
func (w *ProviderWrapper) Structured(ctx context.Context, request StructuredRequest) (*StructuredResponse, error) {
	handler := w.chain.ApplyStructured(w.provider.Structured)
	return handler(ctx, request)
}

// Embeddings implements embeddings with middleware
func (w *ProviderWrapper) Embeddings(ctx context.Context, request EmbeddingsRequest) (*EmbeddingsResponse, error) {
	handler := w.chain.ApplyEmbeddings(func(next context.Context, forwarded EmbeddingsRequest) (*EmbeddingsResponse, error) {
		if !constraint.Matches(ctx, forwarded.Input) {
			return nil, NewValidationError("input", "batch_override", nil, "GenerateBatched cannot change batch input or order")
		}
		return w.provider.Embeddings(constraint.Forward(ctx, next), forwarded)
	})
	return handler(ctx, request)
}

// Rerank implements reranking with middleware.
func (w *ProviderWrapper) Rerank(ctx context.Context, request RerankRequest) (*RerankResponse, error) {
	handler := w.chain.ApplyRerank(w.provider.Rerank)
	return handler(ctx, request)
}

// Audio implements audio with middleware
func (w *ProviderWrapper) Audio(ctx context.Context, request AudioRequest) (*AudioResponse, error) {
	handler := w.chain.ApplyAudio(w.provider.Audio)
	return handler(ctx, request)
}

// GenerateImage implements image generation with middleware
func (w *ProviderWrapper) GenerateImage(ctx context.Context, request ImageRequest) (*ImageResponse, error) {
	handler := w.chain.ApplyImage(w.provider.GenerateImage)
	return handler(ctx, request)
}

// Images implements multiple image generation with middleware
func (w *ProviderWrapper) Images(ctx context.Context, request ImagesRequest) (*ImagesResponse, error) {
	// For now, delegate directly since we don't have middleware chain for Images yet
	return w.provider.Images(ctx, request)
}

// SpeechToText implements speech-to-text with middleware
func (w *ProviderWrapper) SpeechToText(ctx context.Context, request SpeechToTextRequest) (*SpeechToTextResponse, error) {
	// For now, delegate directly since we don't have middleware chain for SpeechToText yet
	return w.provider.SpeechToText(ctx, request)
}

// TextToSpeech implements text-to-speech with middleware
func (w *ProviderWrapper) TextToSpeech(ctx context.Context, request TextToSpeechRequest) (*TextToSpeechResponse, error) {
	// For now, delegate directly since we don't have middleware chain for TextToSpeech yet
	return w.provider.TextToSpeech(ctx, request)
}

// Unwrap returns the underlying provider
func (w *ProviderWrapper) Unwrap() Provider {
	return w.provider
}

// Decisions forwards the optional capability without applying chat middleware.
func (w *ProviderWrapper) Decisions(ctx context.Context, request DecisionsRequest) (*DecisionsResponse, error) {
	provider, ok := w.provider.(DecisionsProvider)
	if !ok {
		return nil, NotImplementedError(w.Name(), "Decisions")
	}
	return provider.Decisions(ctx, request)
}
