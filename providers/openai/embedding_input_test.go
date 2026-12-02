package openai

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEmbeddingInputCountRejectsUnknownShape(t *testing.T) {
	for _, input := range []any{nil, []string{}, []any{"a", 1}, []any{1, nil}, [][]any{{1, nil}}, map[string]any{"text": "a"}, json.RawMessage(`[[1],null]`), []float64{1.5}} {
		_, err := embeddingInputCount(input)
		require.Error(t, err, "input %v", input)
	}
}
