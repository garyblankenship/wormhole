package types

import (
	"encoding/json"
	"testing"
)

func TestToolNumericFidelity(t *testing.T) {
	arguments, parseError := ParseToolArgs(`{"id":9007199254740993,"nested":[{"value":1.0000000000000001}]}`, nil)
	if parseError != "" {
		t.Fatal(parseError)
	}
	call, err := NormalizeToolCall(ToolCall{
		Name: "lookup", Arguments: arguments,
		Function: &ToolCallFunction{Name: "lookup", Arguments: `{"id":9007199254740993,"nested":[{"value":1.0000000000000001}]}`},
	})
	if err != nil {
		t.Fatal(err)
	}
	if call.Arguments["id"] != json.Number("9007199254740993") {
		t.Fatalf("ID changed: %#v", call.Arguments["id"])
	}
	encoded, err := json.Marshal(TextResponse{ToolCalls: []ToolCall{call}})
	if err != nil {
		t.Fatal(err)
	}
	var cached TextResponse
	if err := json.Unmarshal(encoded, &cached); err != nil {
		t.Fatal(err)
	}
	if cached.ToolCalls[0].Arguments["id"] != json.Number("9007199254740993") {
		t.Fatalf("cached ID changed: %#v", cached.ToolCalls[0])
	}
	nested := call.Arguments["nested"].([]any)[0].(map[string]any)
	if nested["value"] != json.Number("1.0000000000000001") {
		t.Fatalf("nested decimal changed: %#v", nested["value"])
	}
	integer := &NumberSchema{BaseSchema: BaseSchema{Type: "integer"}}
	if err := integer.Validate(call.Arguments["id"]); err != nil {
		t.Fatal(err)
	}
	if err := integer.Validate(nested["value"]); err == nil {
		t.Fatal("fractional literal accepted as integer")
	}
	maximum := float64(9007199254740992)
	integer.Maximum = &maximum
	if err := integer.Validate(call.Arguments["id"]); err == nil {
		t.Fatal("integer above maximum accepted after rounding")
	}
}

func TestNormalizeToolCallEquivalentNumericRepresentations(t *testing.T) {
	_, err := NormalizeToolCall(ToolCall{
		Name: "lookup", Arguments: map[string]any{"value": []any{float64(1)}},
		Function: &ToolCallFunction{Name: "lookup", Arguments: `{"value":[1.0]}`},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, parseError := ParseToolArgs(`{"id":1} {"id":2}`, nil)
	if parseError == "" {
		t.Fatal("trailing JSON accepted")
	}
}

func TestToolNumericFidelityExtremeExponents(t *testing.T) {
	number := &NumberSchema{BaseSchema: BaseSchema{Type: "number"}}
	integer := &NumberSchema{BaseSchema: BaseSchema{Type: "integer"}}
	for _, literal := range []json.Number{"1e-999999999", "1e999999999", "1e-999999999999999999999999"} {
		if err := number.Validate(literal); err == nil {
			t.Fatalf("unbounded exponent %q accepted", literal)
		}
		if equalSchemaNumbers(literal, json.Number("0")) {
			t.Fatalf("unsupported number %q compared equal to zero", literal)
		}
	}
	if err := integer.Validate(json.Number("1e-324")); err == nil {
		t.Fatal("tiny nonzero fraction accepted as integer")
	}
	zero := float64(0)
	number.Maximum = &zero
	if err := number.Validate(json.Number("1e-324")); err == nil {
		t.Fatal("tiny positive fraction accepted under zero maximum")
	}
	if err := number.Validate(json.Number("-1e-324")); err != nil {
		t.Fatalf("tiny negative fraction rejected under zero maximum: %v", err)
	}
	if _, err := NormalizeToolCall(ToolCall{
		Name: "lookup", Arguments: map[string]any{"id": json.Number("1e-999999999")},
		Function: &ToolCallFunction{Name: "lookup", Arguments: `{"id":0}`},
	}); err == nil {
		t.Fatal("unsupported exponent compared equal to zero during normalization")
	}
}
