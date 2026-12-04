package types_test

import (
	"context"
	"testing"

	"github.com/garyblankenship/wormhole/v4/providers/anthropic"
	"github.com/garyblankenship/wormhole/v4/providers/codex"
	"github.com/garyblankenship/wormhole/v4/providers/gemini"
	"github.com/garyblankenship/wormhole/v4/providers/ollama"
	"github.com/garyblankenship/wormhole/v4/providers/openai"
	"github.com/garyblankenship/wormhole/v4/types"
)

var (
	_ types.TextAdapter = (*openai.Provider)(nil)
	_ types.TextAdapter = (*anthropic.Provider)(nil)
	_ types.TextAdapter = (*gemini.Gemini)(nil)
	_ types.TextAdapter = (*ollama.Provider)(nil)
	_ types.TextAdapter = (*codex.Provider)(nil)
	_ types.TextAdapter = textOnly{}
)

type textOnly struct{}

func (textOnly) Close() error                                   { return nil }
func (textOnly) Name() string                                   { return "text-only" }
func (textOnly) SupportedCapabilities() []types.ModelCapability { return nil }
func (textOnly) Text(context.Context, types.TextRequest) (*types.TextResponse, error) {
	return &types.TextResponse{Text: "hello"}, nil
}
func (textOnly) Stream(context.Context, types.TextRequest) (<-chan types.TextChunk, error) {
	stream := make(chan types.TextChunk)
	close(stream)
	return stream, nil
}

func TestTextAdapterStandalone(t *testing.T) {
	t.Parallel()
	var adapter types.TextAdapter = textOnly{}
	resp, err := adapter.Text(t.Context(), types.TextRequest{})
	if err != nil || resp.Text != "hello" {
		t.Fatalf("Text() = %v, %v", resp, err)
	}
}
