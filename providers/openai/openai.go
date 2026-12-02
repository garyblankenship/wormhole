package openai

import (
	"context"
	"net/http"

	"github.com/garyblankenship/wormhole/v4/providers"
	providerstream "github.com/garyblankenship/wormhole/v4/providers/internal/stream"
	transform "github.com/garyblankenship/wormhole/v4/providers/internal/transform"
	"github.com/garyblankenship/wormhole/v4/types"
)

const (
	defaultBaseURL = "https://api.openai.com/v1"
)

// Provider implements the OpenAI provider
type Provider struct {
	*providers.BaseProvider
	requestBuilder       *providers.RequestBuilder
	streamingTransformer *transform.StreamingTransformer
}

var _ types.Provider = (*Provider)(nil)

// New creates a new OpenAI provider
func New(config types.ProviderConfig) *Provider {
	return NewWithNameAndHTTPClient("openai", config, nil)
}

// NewWithName creates an OpenAI-compatible provider with a caller-visible provider name.
func NewWithName(name string, config types.ProviderConfig) *Provider {
	return NewWithNameAndHTTPClient(name, config, nil)
}

// NewWithHTTPClient creates an OpenAI provider using a caller-owned client.
// A nil client selects the existing secure default. Retry policy is unchanged.
func NewWithHTTPClient(config types.ProviderConfig, client providers.HTTPClient) *Provider {
	return NewWithNameAndHTTPClient("openai", config, client)
}

// NewWithNameAndHTTPClient creates a named provider using a caller-owned client.
// Close never closes the supplied client or its transport.
func NewWithNameAndHTTPClient(name string, config types.ProviderConfig, client providers.HTTPClient) *Provider {
	if config.BaseURL == "" {
		config.BaseURL = defaultBaseURL
	}

	return &Provider{
		BaseProvider:         providers.NewBaseProviderWithAuth(name, config, nil, nil, client),
		requestBuilder:       providers.NewRequestBuilder(),
		streamingTransformer: transform.NewOpenAIStreamingTransformer(),
	}
}

// chatCompletionsURL returns the chat-completions endpoint, honoring a
// configured ChatPath override (empty = the OpenAI default).
func (p *Provider) chatCompletionsURL() string {
	path := p.Config.ChatPath
	if path == "" {
		path = "/chat/completions"
	}
	return p.GetBaseURL() + path
}

// responsesURL returns the Responses API endpoint, honoring a configured
// ResponsesPath override (empty = the OpenAI default).
func (p *Provider) responsesURL() string {
	path := p.Config.ResponsesPath
	if path == "" {
		path = "/responses"
	}
	return p.GetBaseURL() + path
}

// imagesURL returns the image-generation endpoint, honoring a configured
// ImagePath override (empty = the OpenAI default).
func (p *Provider) imagesURL() string {
	path := p.Config.ImagePath
	if path == "" {
		path = "/images/generations"
	}
	return p.GetBaseURL() + path
}

// SupportedCapabilities returns the capabilities supported by OpenAI provider
func (p *Provider) SupportedCapabilities() []types.ModelCapability {
	return []types.ModelCapability{
		types.CapabilityText,
		types.CapabilityChat,
		types.CapabilityStructured,
		types.CapabilityEmbeddings,
		types.CapabilityAudio,
		types.CapabilityImages,
		types.CapabilityStream,
		types.CapabilityFunctions,
	}
}

// Text generates a text response
func (p *Provider) Text(ctx context.Context, request types.TextRequest) (*types.TextResponse, error) {
	if err := p.validateV330Request(request); err != nil {
		return nil, err
	}
	prepared, _, err := providers.PrepareMessages(request.Messages)
	if err != nil {
		return nil, err
	}
	if p.Config.UseResponsesAPI {
		return p.responsesText(ctx, request, prepared)
	}

	payload := p.buildChatPayload(&request, prepared)

	url := p.chatCompletionsURL()

	var response chatCompletionResponse
	metadata, err := p.DoRequestWithMetadata(ctx, http.MethodPost, url, payload, &response)
	if err != nil {
		return nil, err
	}

	textResponse := p.transformTextResponse(&response)
	textResponse.ResponseMetadata = metadata
	textResponse.Provider = p.Name()
	if textResponse.Model == "" {
		textResponse.Model = request.Model
	}

	// Preserve safe metadata when the provider ends generation without
	// app-visible output. Reasoning content itself stays out of the error.
	if textResponse.Text == "" && textResponse.Refusal == "" && len(textResponse.ToolCalls) == 0 {
		return nil, types.NewIncompleteGenerationError(textResponse)
	}

	return textResponse, nil
}

// Stream generates a streaming text response
func (p *Provider) Stream(ctx context.Context, request types.TextRequest) (<-chan types.TextChunk, error) {
	if err := p.validateV330Request(request); err != nil {
		return nil, err
	}
	prepared, _, err := providers.PrepareMessages(request.Messages)
	if err != nil {
		return nil, err
	}
	if p.Config.UseResponsesAPI {
		return p.responsesStream(ctx, request, prepared)
	}

	payload := p.buildChatPayload(&request, prepared)
	payload["stream"] = true
	if val, exists := payload["stream_options"]; !exists {
		// Ask OpenAI to emit a final usage-bearing chunk on streamed responses;
		// without this, streamed Usage is always nil.
		payload["stream_options"] = map[string]any{"include_usage": true}
	} else if val == nil {
		delete(payload, "stream_options")
	}

	url := p.chatCompletionsURL()

	streamCtx, cancel := context.WithCancel(ctx)
	body, metadata, err := p.StreamRequestWithMetadata(streamCtx, http.MethodPost, url, payload)
	if err != nil {
		cancel()
		return nil, err
	}

	return p.decorateStream(ctx, p.accumulatingStream(ctx, providerstream.ProcessSSE(streamCtx, body, p.parseStreamChunk, 100), cancel), metadata), nil
}
