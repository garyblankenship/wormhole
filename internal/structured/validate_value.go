package structured

import (
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"regexp"
	"unicode/utf8"

	"github.com/garyblankenship/wormhole/v4/internal/jsonvalue"
)

func (state *validationState) validateObject(root, s map[string]any, value map[string]any, path string, depth int) error {
	if required, ok := s["required"].([]any); ok {
		for _, item := range required {
			if err := state.spend(depth); err != nil {
				return err
			}
			if name, ok := item.(string); ok {
				if _, exists := value[name]; !exists {
					return validationFailure(path, "missing required property "+name)
				}
			}
		}
	}
	properties, _ := s["properties"].(map[string]any)
	for key, item := range value {
		if err := state.spend(depth); err != nil {
			return err
		}
		if property, exists := properties[key]; exists {
			if m, ok := property.(map[string]any); ok {
				if err := state.validateValue(root, m, item, path+"."+key, depth+1); err != nil {
					return err
				}
			}
			continue
		}
		if additional, ok := s["additionalProperties"].(bool); ok && !additional {
			return validationFailure(path, "unexpected property "+key)
		}
		if additional, ok := s["additionalProperties"].(map[string]any); ok {
			if err := state.validateValue(root, additional, item, path+"."+key, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func (state *validationState) validateArray(root, s map[string]any, value []any, path string, depth int) error {
	if n, ok := lengthBound(s["minItems"]); ok && int64(len(value)) < n {
		return validationFailure(path, "array has too few items")
	}
	if n, ok := lengthBound(s["maxItems"]); ok && int64(len(value)) > n {
		return validationFailure(path, "array has too many items")
	}
	items, _ := s["items"].(map[string]any)
	for index, item := range value {
		if err := state.spend(depth); err != nil {
			return err
		}
		if items != nil {
			if err := state.validateValue(root, items, item, fmt.Sprintf("%s[%d]", path, index), depth+1); err != nil {
				return err
			}
		}
	}
	if unique, _ := s["uniqueItems"].(bool); unique {
		for i := range value {
			for j := 0; j < i; j++ {
				if err := state.spend(depth); err != nil {
					return err
				}
				if jsonEqual(value[i], value[j]) {
					return validationFailure(path, "array items are not unique")
				}
			}
		}
	}
	return nil
}

func validateString(s map[string]any, value string, path string) error {
	size := int64(utf8.RuneCountInString(value))
	if n, ok := lengthBound(s["minLength"]); ok && size < n {
		return validationFailure(path, "string is too short")
	}
	if n, ok := lengthBound(s["maxLength"]); ok && size > n {
		return validationFailure(path, "string is too long")
	}
	if pattern, ok := s["pattern"].(string); ok {
		matched, err := regexp.MatchString(pattern, value)
		if err != nil {
			return validationFailure(path, "invalid schema pattern")
		}
		if !matched {
			return validationFailure(path, "string does not match pattern")
		}
	}
	return nil
}

func validateNumber(s map[string]any, v any, path string) error {
	n, ok := jsonvalue.Number(v)
	if !ok {
		if _, numeric := v.(json.Number); numeric {
			return validationFailure(path, "number exceeds exact validation limits")
		}
		return nil
	}
	if divisor, exists := s["multipleOf"]; exists {
		b, bok := jsonvalue.Number(divisor)
		if !bok || b.Sign() <= 0 || !new(big.Rat).Quo(n, b).IsInt() {
			return validationFailure(path, "number is not a multipleOf")
		}
	}
	if bound, ok := jsonvalue.Number(s["minimum"]); ok && n.Cmp(bound) < 0 {
		return validationFailure(path, "number below minimum")
	}
	if bound, ok := jsonvalue.Number(s["maximum"]); ok && n.Cmp(bound) > 0 {
		return validationFailure(path, "number above maximum")
	}
	if bound, ok := jsonvalue.Number(s["exclusiveMinimum"]); ok && n.Cmp(bound) <= 0 {
		return validationFailure(path, "number below exclusive minimum")
	}
	if bound, ok := jsonvalue.Number(s["exclusiveMaximum"]); ok && n.Cmp(bound) >= 0 {
		return validationFailure(path, "number above exclusive maximum")
	}
	return nil
}

func matchesType(t string, v any) bool {
	switch t {
	case "null":
		return v == nil
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, ok := jsonvalue.Number(v)
		return ok
	case "integer":
		n, ok := jsonvalue.Number(v)
		return ok && n.IsInt()
	}
	return false
}

func lengthBound(v any) (int64, bool) {
	n, ok := jsonvalue.Number(v)
	if !ok || n.Sign() < 0 || !n.IsInt() || !n.Num().IsInt64() {
		return 0, false
	}
	return n.Num().Int64(), true
}

func jsonEqual(a, b any) bool {
	if av, ok := jsonvalue.Number(a); ok {
		bv, ok := jsonvalue.Number(b)
		return ok && av.Cmp(bv) == 0
	}
	switch av := a.(type) {
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for key, value := range av {
			other, exists := bv[key]
			if !exists || !jsonEqual(value, other) {
				return false
			}
		}
		return true
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for index, value := range av {
			if !jsonEqual(value, bv[index]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}
