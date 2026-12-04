package wormhole_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/garyblankenship/wormhole/v4"
	"github.com/garyblankenship/wormhole/v4/providers/gemini"
	"github.com/garyblankenship/wormhole/v4/providers/openai"
	"github.com/garyblankenship/wormhole/v4/types"
)

func TestGeminiImageTypedReferencesAndBuilderUsage(t *testing.T) {
	t.Parallel()
	requests := make(chan map[string]any, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		requests <- payload
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
				map[string]any{"text": "created"},
				map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": "aW1hZ2U="}},
			}}}},
			"usageMetadata": map[string]any{"promptTokenCount": 8, "candidatesTokenCount": 2, "thoughtsTokenCount": 3, "cachedContentTokenCount": 4, "totalTokenCount": 13},
		})
	}))
	t.Cleanup(server.Close)
	config := types.ProviderConfig{BaseURL: server.URL}
	provider := gemini.New("key", config)
	t.Cleanup(func() { _ = provider.Close() })
	request := types.ImagesRequest{Model: "image-model", Prompt: "draw", ReferenceImages: []types.ImageMedia{{Data: []byte("reference"), MimeType: "image/png"}}}
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip types.ImagesRequest
	if err := json.Unmarshal(encoded, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Images(context.Background(), roundTrip); err != nil {
		t.Fatal(err)
	}
	typedPayload := <-requests
	if _, err := provider.Images(context.Background(), types.ImagesRequest{Model: request.Model, Prompt: request.Prompt, ProviderOptions: map[string]any{"images": []gemini.ImageInput{{Data: []byte("reference"), MimeType: "image/png"}}}}); err != nil {
		t.Fatal(err)
	}
	if legacyPayload := <-requests; !reflect.DeepEqual(typedPayload, legacyPayload) {
		t.Fatalf("typed=%#v legacy=%#v", typedPayload, legacyPayload)
	}
	client := wormhole.New(wormhole.WithDiscovery(false), wormhole.WithGemini("offline-fixture-key", config))
	t.Cleanup(func() { _ = client.Close() })
	images, err := client.Image().Using("gemini").Model("image-model").Prompt("draw").ReferenceImages(types.ImageMedia{Base64Data: "cmVmZXJlbmNl", MimeType: "image/png"}).Generate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	<-requests
	text, err := provider.Text(context.Background(), types.TextRequest{BaseRequest: types.BaseRequest{Model: "image-model"}, Messages: []types.Message{types.NewUserMessage("draw")}})
	if err != nil {
		t.Fatal(err)
	}
	<-requests
	if images.Usage == nil || !reflect.DeepEqual(images.Usage, text.Usage) || images.Usage.ReasoningTokens != 3 || images.Usage.CacheReadTokens != 4 {
		t.Fatalf("image usage=%#v text usage=%#v", images.Usage, text.Usage)
	}
}

func TestGeminiImageReferenceValidationBeforeHTTP(t *testing.T) {
	t.Parallel()
	provider := gemini.New("key", types.ProviderConfig{})
	t.Cleanup(func() { _ = provider.Close() })
	if !types.NewProviderWrapper(provider).SupportsReferenceImages() {
		t.Fatal("provider wrapper lost reference-image support")
	}
	for _, tc := range []struct {
		name    string
		request types.ImagesRequest
	}{
		{name: "conflict", request: types.ImagesRequest{ReferenceImages: []types.ImageMedia{{Data: []byte("a")}}, ProviderOptions: map[string]any{"images": []gemini.ImageInput{{Data: []byte("b")}}}}},
		{name: "URL only", request: types.ImagesRequest{ReferenceImages: []types.ImageMedia{{URL: "https://example.test/image.png"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := provider.Images(t.Context(), tc.request); !types.IsValidationError(err) {
				t.Fatal("expected validation error")
			}
		})
	}
	unsupported := openai.New(types.ProviderConfig{APIKey: "key"})
	t.Cleanup(func() { _ = unsupported.Close() })
	if _, err := unsupported.Images(context.Background(), types.ImagesRequest{ReferenceImages: []types.ImageMedia{{Data: []byte("a")}}}); !types.IsValidationError(err) {
		t.Fatal("expected unsupported reference validation error")
	}
	client := wormhole.New(
		wormhole.WithDiscovery(false),
		wormhole.WithCustomProvider("custom", func(types.ProviderConfig) (types.Provider, error) { return types.NewBaseProvider("custom"), nil }),
		wormhole.WithProviderConfig("custom", types.ProviderConfig{}),
	)
	t.Cleanup(func() { _ = client.Close() })
	_, err := client.Image().Using("custom").Model("image-model").Prompt("draw").ReferenceImages(types.ImageMedia{Data: []byte("a")}).Generate(context.Background())
	if !types.IsValidationError(err) {
		t.Fatalf("expected custom adapter validation error, got %v", err)
	}
}
