package wormhole

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"math"

	"github.com/garyblankenship/wormhole/v4/internal/embeddingbatch"
	"github.com/garyblankenship/wormhole/v4/types"
)

func encodeEmbeddingsResponse(response *types.EmbeddingsResponse, format types.EmbeddingEncodingFormat) *types.EmbeddingsResponse {
	if response == nil || format != types.EmbeddingEncodingBase64 {
		return response
	}
	for i := range response.Embeddings {
		if response.Embeddings[i].Base64 == "" {
			vector := response.Embeddings[i].Embedding
			encoded := make([]byte, len(vector)*4)
			for j, value := range vector {
				binary.LittleEndian.PutUint32(encoded[j*4:], math.Float32bits(float32(value)))
			}
			response.Embeddings[i].Base64 = base64.StdEncoding.EncodeToString(encoded)
		}
		response.Embeddings[i].Embedding = nil
	}
	return response
}

func validEmbeddingEncodingFormat(format types.EmbeddingEncodingFormat) bool {
	return format == "" || format == types.EmbeddingEncodingFloat || format == types.EmbeddingEncodingBase64
}

func (b *EmbeddingsRequestBuilder) executeEmbeddingsRequest(ctx context.Context, request *types.EmbeddingsRequest, batched bool) (*types.EmbeddingsResponse, error) {
	if batched {
		ctx = embeddingbatch.WithBatch(ctx, request.Input)
	}
	return executeProviderOperation(ctx, &b.CommonBuilder, "embeddings", func(ctx context.Context, provider types.Provider) (*types.EmbeddingsResponse, error) {
		if batched && b.getWormhole().providerMiddleware != nil {
			if err := validateEmbeddingBatchInput(provider, *request); err != nil {
				return nil, err
			}
		}
		original := ctx
		handler := func(ctx context.Context, forwarded types.EmbeddingsRequest) (*types.EmbeddingsResponse, error) {
			if batched {
				ctx = embeddingbatch.Forward(original, ctx)
				if err := embeddingbatch.ValidateInput(ctx, forwarded.Input); err != nil {
					return nil, err
				}
				if err := validateEmbeddingBatchInput(provider, forwarded); err != nil {
					return nil, err
				}
			}
			count, err := embeddingRequestInputCount(provider, forwarded)
			if err != nil {
				return nil, err
			}
			response, err := provider.Embeddings(ctx, forwarded)
			if err != nil {
				return nil, err
			}
			if err := types.ValidateEmbeddingsResponse(response, count); err != nil {
				return nil, err
			}
			return response, nil
		}
		if b.getWormhole().providerMiddleware == nil {
			return handler(ctx, *request)
		}
		count, err := embeddingRequestInputCount(provider, *request)
		if err != nil {
			return nil, err
		}
		handler = b.getWormhole().providerMiddleware.ApplyEmbeddings(handler)
		response, err := handler(ctx, *request)
		if err != nil {
			return nil, err
		}
		if err := types.ValidateEmbeddingsResponse(response, count); err != nil {
			return nil, err
		}
		return response, nil
	})
}

func validateEmbeddingBatchInput(provider types.Provider, request types.EmbeddingsRequest) error {
	if err := embeddingbatch.ValidateOptions(request.ProviderOptions); err != nil {
		return err
	}
	for {
		if validator, ok := provider.(interface {
			ValidateEmbeddingBatchInput(types.EmbeddingsRequest) error
		}); ok {
			return validator.ValidateEmbeddingBatchInput(request)
		}
		wrapper, ok := provider.(*types.ProviderWrapper)
		if !ok {
			return nil
		}
		provider = wrapper.Unwrap()
	}
}

func embeddingRequestInputCount(provider types.Provider, request types.EmbeddingsRequest) (int, error) {
	// Adapters that permit wire input overrides report the effective count.
	if counter, ok := provider.(interface {
		EmbeddingInputCount(types.EmbeddingsRequest) (int, error)
	}); ok {
		return counter.EmbeddingInputCount(request)
	}
	return len(request.Input), nil
}

func placeEmbeddingBatch(out []types.Embedding, start, count int, embeddings []types.Embedding) error {
	if err := types.ValidateEmbeddingsResponse(&types.EmbeddingsResponse{Embeddings: embeddings}, count); err != nil {
		return err
	}
	for _, embedding := range embeddings {
		embedding.Index += start
		out[embedding.Index] = embedding
	}
	return nil
}

func cloneEmbeddingsResponseHeader(src *types.EmbeddingsResponse) *types.EmbeddingsResponse {
	if src == nil {
		return nil
	}
	cloned := &types.EmbeddingsResponse{
		ResponseMetadata: types.CloneResponseMetadata(src.ResponseMetadata),
		ID:               src.ID,
		Provider:         src.Provider,
		Model:            src.Model,
		Created:          src.Created,
	}
	if len(src.Metadata) > 0 {
		cloned.Metadata = make(map[string]any, len(src.Metadata))
		for key, value := range src.Metadata {
			cloned.Metadata[key] = value
		}
	}
	return cloned
}

func cloneEmbeddingsRequest(src *types.EmbeddingsRequest) *types.EmbeddingsRequest {
	cloned := cloneEmbeddingsRequestMetadata(src)
	if src != nil && len(src.Input) > 0 {
		cloned.Input = append([]string(nil), src.Input...)
	}
	return cloned
}

func cloneEmbeddingsRequestMetadata(src *types.EmbeddingsRequest) *types.EmbeddingsRequest {
	if src == nil {
		return &types.EmbeddingsRequest{}
	}

	cloned := &types.EmbeddingsRequest{
		Model:          src.Model,
		EncodingFormat: src.EncodingFormat,
	}
	if src.Dimensions != nil {
		dimensions := *src.Dimensions
		cloned.Dimensions = &dimensions
	}
	cloned.ProviderOptions = cloneProviderOptions(src.ProviderOptions)
	return cloned
}
