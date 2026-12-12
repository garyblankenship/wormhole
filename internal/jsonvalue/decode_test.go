package jsonvalue

import (
	"encoding/json"
	"testing"
)

func TestDecodeNumberCompatibility(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		raw  string
		want any
	}{
		{"42", float64(42)},
		{"0.1", 0.1},
		{"9007199254740991", float64(9007199254740991)},
		{"9007199254740993", json.Number("9007199254740993")},
		{"-9007199254740993", json.Number("-9007199254740993")},
		{"9223372036854775807", json.Number("9223372036854775807")},
		{"1.0000000000000001", json.Number("1.0000000000000001")},
		{"1e999999999", json.Number("1e999999999")},
		{"1e-999999999", json.Number("1e-999999999")},
	} {
		t.Run(test.raw, func(t *testing.T) {
			value, err := Decode([]byte(test.raw))
			if err != nil || value != test.want {
				t.Fatalf("value = %#v, want %#v; err = %v", value, test.want, err)
			}
		})
	}
	for _, raw := range []string{`1 2`, `1 {}`, `1x`, `{"n":1} false`} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Errorf("accepted trailing data %q", raw)
		}
	}
}

func TestExactNumberExpansionBound(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"1e999999999", "1e-999999999"} {
		if _, ok := Number(json.Number(raw)); ok {
			t.Errorf("accepted unbounded number %q", raw)
		}
	}
}
