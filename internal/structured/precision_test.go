package structured

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestStructuredNumericPrecision(t *testing.T) {
	t.Parallel()
	const raw = `{"id":9007199254740993,"small":42,"decimal":0.1}`
	schema := json.RawMessage(`{"type":"object","properties":{"id":{"type":"integer","enum":[9007199254740993]}}}`)
	for _, mode := range []types.StructuredMode{types.StructuredModeJSON, types.StructuredModeStrict, types.StructuredModeTools} {
		t.Run(string(mode), func(t *testing.T) {
			response := &types.TextResponse{Text: raw}
			if mode == types.StructuredModeTools {
				response.ToolCalls = []types.ToolCall{{Name: ResultToolName, Function: &types.ToolCallFunction{Name: ResultToolName, Arguments: raw}}}
			}
			out, err := Convert(types.StructuredRequest{Schema: schema, Mode: mode}, response)
			if err != nil {
				t.Fatal(err)
			}
			data := out.Data.(map[string]any)
			if data["id"] != json.Number("9007199254740993") || data["small"] != float64(42) || data["decimal"] != 0.1 {
				t.Fatalf("numeric data changed: %#v", data)
			}
			var typed struct {
				ID int64 `json:"id"`
			}
			if err := out.ContentAs(&typed); err != nil || typed.ID != 9007199254740993 {
				t.Fatalf("typed result = %d, err = %v", typed.ID, err)
			}
		})
	}
}

func TestStructuredExactNumericAssertions(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, schema, data string
		valid              bool
	}{
		{"integer", `{"type":"integer"}`, `9007199254740993`, true},
		{"fraction", `{"type":"integer"}`, `9007199254740993.1`, false},
		{"tiny fraction", `{"type":"integer"}`, `1.0000000000000001`, false},
		{"enum neighbor", `{"enum":[9007199254740992]}`, `9007199254740993`, false},
		{"nested enum", `{"enum":[{"id":9007199254740992}]}`, `{"id":9007199254740993}`, false},
		{"nested enum equal", `{"enum":[{"id":9007199254740993,"n":1.0}]}`, `{"id":9007199254740993,"n":1}`, true},
		{"minimum", `{"minimum":9007199254740993}`, `9007199254740992`, false},
		{"maximum", `{"maximum":9007199254740992}`, `9007199254740993`, false},
		{"exclusive minimum", `{"exclusiveMinimum":9007199254740992}`, `9007199254740993`, true},
		{"exclusive maximum", `{"exclusiveMaximum":9007199254740993}`, `9007199254740992`, true},
		{"multiple", `{"multipleOf":3}`, `9007199254740993`, true},
		{"distinct", `{"uniqueItems":true}`, `[9007199254740992,9007199254740993]`, true},
		{"trailing", `{}`, `9007199254740993 {}`, false},
		{"huge exponent", `{"type":"integer"}`, `1e999999999`, false},
		{"unrepresentable string bound", `{"minLength":1e999}`, `"short"`, false},
		{"unrepresentable array bound", `{"minItems":1e999}`, `[]`, false},
		{"fractional array bound", `{"maxItems":1.0000000000000001}`, `[]`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := Convert(types.StructuredRequest{Schema: json.RawMessage(test.schema), Mode: types.StructuredModeJSON}, &types.TextResponse{Text: test.data})
			if (err == nil) != test.valid {
				t.Fatalf("valid = %v, error = %v", test.valid, err)
			}
		})
	}
}

func TestStructuredStreamNumericPrecision(t *testing.T) {
	t.Parallel()
	const raw = `{"id":9007199254740993}`
	input := make(chan types.TextChunk, 3)
	input <- types.TextChunk{ToolCalls: []types.ToolCall{{ID: "final", Name: ResultToolName, Function: &types.ToolCallFunction{Name: ResultToolName, Arguments: raw[:12]}}}}
	input <- types.TextChunk{ToolCalls: []types.ToolCall{{Function: &types.ToolCallFunction{Arguments: raw[12:]}}}}
	finish := types.FinishReasonToolCalls
	input <- types.TextChunk{FinishReason: &finish}
	close(input)
	var result types.TextChunk
	for chunk := range StreamTools(context.Background(), json.RawMessage(`{"type":"object","properties":{"id":{"type":"integer","const":9007199254740993}}}`), input) {
		result = chunk
	}
	if result.Error != nil || result.Text != raw {
		t.Fatalf("stream result = %q, err = %v", result.Text, result.Error)
	}
}
