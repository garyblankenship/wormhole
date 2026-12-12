package jsonvalue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// Decode accepts exactly one JSON value. Ordinary numbers retain the familiar
// float64 representation; values that would lose digits remain json.Number.
func Decode(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("structured data contains trailing JSON")
	}
	return normalize(value), nil
}

func normalize(value any) any {
	switch v := value.(type) {
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return v
		}
		exact, ok := Number(v)
		if !ok {
			return v
		}
		// Integers beyond the interoperable range stay literal even when this
		// particular integer happens to be representable by float64.
		if exact.IsInt() && exact.Num().BitLen() > 53 {
			return v
		}
		rounded, ok := Number(f)
		if !ok || exact.Cmp(rounded) != 0 {
			return v
		}
		return f
	case map[string]any:
		for key, item := range v {
			v[key] = normalize(item)
		}
	case []any:
		for index, item := range v {
			v[index] = normalize(item)
		}
	}
	return value
}
