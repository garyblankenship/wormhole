package wormhole

import (
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// A JSON integer may use decimal or exponent notation. Canonicalize exact
// integral values before encoding/json converts them to integer struct fields.
func canonicalTypedToolNumbers(value any) any {
	switch current := value.(type) {
	case json.Number:
		literal := string(current)
		if index := strings.IndexAny(literal, "eE"); index >= 0 {
			exponent, err := strconv.Atoi(literal[index+1:])
			// An exponent larger than the literal cannot be offset by its
			// mantissa. Keep allocation proportional to the supplied input.
			if err != nil || exponent > len(literal)+20 || exponent < -len(literal)-20 {
				return current
			}
		}
		if number, ok := new(big.Rat).SetString(literal); ok && number.IsInt() && (number.Num().IsInt64() || number.Num().IsUint64()) {
			return json.Number(number.Num().String())
		}
	case map[string]any:
		copy := make(map[string]any, len(current))
		for key, item := range current {
			copy[key] = canonicalTypedToolNumbers(item)
		}
		return copy
	case []any:
		copy := make([]any, len(current))
		for index, item := range current {
			copy[index] = canonicalTypedToolNumbers(item)
		}
		return copy
	}
	return value
}

// parseFloat parses a complete finite float, returning nil on invalid input.
func parseFloat(s string) *float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

// parseInt parses a complete integer, returning nil on invalid input.
func parseInt(s string) *int {
	i, err := strconv.Atoi(s)
	if err != nil {
		return nil
	}
	return &i
}
