package gemini

import (
	"encoding/json"
	"testing"
)

func TestToolNumericFidelityNativeResponse(t *testing.T) {
	var response geminiTextResponse
	if err := json.Unmarshal([]byte(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup","args":{"id":9007199254740993}}}]}}]}`), &response); err != nil {
		t.Fatal(err)
	}
	call := response.Candidates[0].Content.Parts[0].FunctionCall
	if call.Args["id"] != json.Number("9007199254740993") {
		t.Fatalf("ID changed: %#v", call)
	}
	provider := &Gemini{}
	chunks := provider.processStreamCandidate(response.Candidates[0])
	if chunks[0].ToolCall.Arguments["id"] != json.Number("9007199254740993") {
		t.Fatalf("stream ID changed: %#v", chunks[0])
	}
}
