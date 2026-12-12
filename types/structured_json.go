package types

import (
	"encoding/json"

	"github.com/garyblankenship/wormhole/v4/internal/jsonvalue"
)

// UnmarshalJSON preserves structured number literals through cache and
// idempotency replay, without changing numeric decoding of response metadata.
func (r *StructuredResponse) UnmarshalJSON(data []byte) error {
	type plain StructuredResponse
	wire := struct {
		*plain
		Data json.RawMessage `json:"data"`
	}{plain: (*plain)(r)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.Data == nil {
		return nil
	}
	value, err := jsonvalue.Decode(wire.Data)
	if err != nil {
		return err
	}
	r.Data = value
	return nil
}
