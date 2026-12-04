package wormhole

import (
	"context"
	"fmt"

	"github.com/garyblankenship/wormhole/v4/types"
)

// ImageRequestBuilder builds image generation requests
type ImageRequestBuilder struct {
	CommonBuilder
	request *types.ImageRequest
}

// Using sets the provider to use
func (b *ImageRequestBuilder) Using(provider string) *ImageRequestBuilder {
	b.setProvider(provider)
	return b
}

// BaseURL sets a custom base URL for OpenAI-compatible APIs
func (b *ImageRequestBuilder) BaseURL(url string) *ImageRequestBuilder {
	b.setBaseURL(url)
	return b
}

// Model sets the model to use
func (b *ImageRequestBuilder) Model(model string) *ImageRequestBuilder {
	b.request.Model = model
	return b
}

// Prompt sets the prompt for image generation
func (b *ImageRequestBuilder) Prompt(prompt string) *ImageRequestBuilder {
	b.request.Prompt = prompt
	return b
}

// ReferenceImages supplies inline images to guide image generation.
func (b *ImageRequestBuilder) ReferenceImages(images ...types.ImageMedia) *ImageRequestBuilder {
	b.request.ReferenceImages = types.CloneValue(images).([]types.ImageMedia)
	return b
}

// Size sets the size of the generated image
func (b *ImageRequestBuilder) Size(size string) *ImageRequestBuilder {
	b.request.Size = size
	return b
}

// Quality sets the quality of the generated image
func (b *ImageRequestBuilder) Quality(quality string) *ImageRequestBuilder {
	b.request.Quality = quality
	return b
}

// Style sets the style of the generated image
func (b *ImageRequestBuilder) Style(style string) *ImageRequestBuilder {
	b.request.Style = style
	return b
}

// N sets the number of images to generate
func (b *ImageRequestBuilder) N(n int) *ImageRequestBuilder {
	b.request.N = n
	return b
}

// ResponseFormat sets the response format (url or b64_json)
func (b *ImageRequestBuilder) ResponseFormat(format string) *ImageRequestBuilder {
	b.request.ResponseFormat = format
	return b
}

// ProviderOptions sets provider-specific image generation options.
func (b *ImageRequestBuilder) ProviderOptions(options map[string]any) *ImageRequestBuilder {
	b.request.ProviderOptions = options
	return b
}

// Generate executes the request and returns generated images
func (b *ImageRequestBuilder) Generate(ctx context.Context) (*types.ImageResponse, error) {
	request := cloneImageRequest(b.request)

	// Validate request
	for _, image := range request.ReferenceImages {
		if len(image.Data) == 0 && image.Base64Data == "" {
			return nil, types.NewValidationError("reference_images", "inline", nil, "reference images require inline data")
		}
	}
	if request.Prompt == "" {
		return nil, fmt.Errorf("no prompt provided")
	}
	if request.Model == "" {
		return nil, fmt.Errorf("no model specified")
	}
	if err := b.getWormhole().validateModelAttempt(b.getProvider(), request.Model, nil, []types.ModelCapability{types.CapabilityImages}); err != nil {
		return nil, err
	}

	// Set defaults
	if request.N == 0 {
		request.N = 1
	}

	return executeTrackedRequest(ctx, b.getWormhole(), b.idempotencyScope("image.generate"), request, func(ctx context.Context) (*types.ImageResponse, error) {
		return executeProviderOperation(ctx, &b.CommonBuilder, "image", func(ctx context.Context, provider types.Provider) (*types.ImageResponse, error) {
			if len(request.ReferenceImages) > 0 {
				encoder, ok := provider.(types.ReferenceImageSupport)
				if !ok || !encoder.SupportsReferenceImages() {
					return nil, types.NewProviderValidationError(provider.Name(), "reference images are unsupported by this image adapter")
				}
			}
			if b.getWormhole().providerMiddleware != nil {
				handler := b.getWormhole().providerMiddleware.ApplyImage(provider.GenerateImage)
				return handler(ctx, *request)
			}

			return provider.GenerateImage(ctx, *request)
		})
	})
}

func cloneImageRequest(src *types.ImageRequest) *types.ImageRequest {
	if src == nil {
		return &types.ImageRequest{}
	}

	cloned := &types.ImageRequest{
		Model:          src.Model,
		Prompt:         src.Prompt,
		Size:           src.Size,
		Quality:        src.Quality,
		Style:          src.Style,
		N:              src.N,
		ResponseFormat: src.ResponseFormat,
	}
	cloned.ProviderOptions = cloneProviderOptions(src.ProviderOptions)
	cloned.ReferenceImages = types.CloneValue(src.ReferenceImages).([]types.ImageMedia)
	return cloned
}
