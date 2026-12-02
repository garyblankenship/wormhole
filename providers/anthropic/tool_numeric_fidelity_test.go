package anthropic

import (
	"encoding/json"
	"testing"
)

func TestToolNumericFidelityNativeResponse(t *testing.T) {
	var response messageResponse
	if err := json.Unmarshal([]byte(`{"content":[{"type":"tool_use","id":"lookup-1","name":"lookup","input":{"id":9007199254740993}}]}`), &response); err != nil {
		t.Fatal(err)
	}
	provider := &Provider{}
	result := provider.transformTextResponse(&response)
	if result.ToolCalls[0].Arguments["id"] != json.Number("9007199254740993") {
		t.Fatalf("ID changed: %#v", result.ToolCalls[0])
	}
}
