// Package jsonvalue provides lossless JSON values at structured-data boundaries.
package jsonvalue

import (
	"encoding/json"
	"math/big"
	"reflect"
	"strconv"
	"strings"
)

// Number returns a bounded, exact decimal representation of a JSON number.
// Float inputs use their shortest decimal representation, matching JSON encoding.
func Number(value any) (*big.Rat, bool) {
	var text string
	if n, ok := value.(json.Number); ok {
		text = string(n)
	} else {
		v := reflect.ValueOf(value)
		if !v.IsValid() {
			return nil, false
		}
		switch v.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			text = strconv.FormatInt(v.Int(), 10)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			text = strconv.FormatUint(v.Uint(), 10)
		case reflect.Float32, reflect.Float64:
			text = strconv.FormatFloat(v.Float(), 'g', -1, v.Type().Bits())
		default:
			return nil, false
		}
	}
	// Bound allocation before big.Rat expands an untrusted exponent or mantissa.
	const limit = 4096
	if len(text) > limit {
		return nil, false
	}
	if index := strings.IndexAny(text, "eE"); index >= 0 {
		exponent, err := strconv.Atoi(text[index+1:])
		if err != nil || exponent > limit || exponent < -limit {
			return nil, false
		}
	}
	if !json.Valid([]byte(text)) {
		return nil, false
	}
	return new(big.Rat).SetString(text)
}
