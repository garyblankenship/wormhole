package transform

import (
	"encoding/json"
	"testing"
)

func TestToolNumericFidelityNativeMap(t *testing.T) {
	transformer := NewStreamingTransformer(StreamingConfig{ToolCallFieldPath: "calls"})
	chunk, err := transformer.ParseChunk([]byte(`{"calls":[{"index":3,"name":"lookup","args":{"id":9007199254740993}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if chunk.ToolCalls[0].Arguments["id"] != json.Number("9007199254740993") || chunk.ToolCalls[0].Index != 3 {
		t.Fatalf("tool call changed: %#v", chunk.ToolCalls[0])
	}
}
