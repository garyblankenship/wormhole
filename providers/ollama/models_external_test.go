package ollama_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/garyblankenship/wormhole/v4/providers/ollama"
	"github.com/garyblankenship/wormhole/v4/types"
)

type modelLister interface {
	ListModels(context.Context) (*ollama.ModelsResponse, error)
}

var _ modelLister = (*ollama.Provider)(nil)

type tagsFixtureTransport struct {
	body []byte
}

func (f tagsFixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(f.body)), Request: request}, nil
}

func TestNameableModelsResponse(t *testing.T) {
	t.Parallel()
	modified := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	body, err := json.Marshal(map[string]any{"models": []map[string]any{{
		"name": "fixture:latest", "model": "fixture", "size": 123, "digest": "fixture-digest",
		"modified_at": modified, "details": map[string]string{"format": "gguf"},
	}}})
	require.NoError(t, err)
	provider, err := ollama.New(types.ProviderConfig{BaseURL: "http://fixture.invalid"})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, provider.Close()) })
	provider.GetHTTPClient().Transport = tagsFixtureTransport{body: body}
	var lister modelLister = provider
	response, err := lister.ListModels(t.Context())
	require.NoError(t, err)
	require.Equal(t, []ollama.ModelInfo{{
		Name: "fixture:latest", Model: "fixture", ModifiedAt: modified, Size: 123,
		Digest: "fixture-digest", Details: map[string]string{"format": "gguf"},
	}}, response.Models)
}
