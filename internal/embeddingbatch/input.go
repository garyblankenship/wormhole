// Package embeddingbatch keeps each batch tied to the builder's sliced input
// through middleware and provider-specific option merging.
package embeddingbatch

import (
	"context"

	"github.com/garyblankenship/wormhole/v4/internal/embeddingbatch/constraint"
	"github.com/garyblankenship/wormhole/v4/types"
)

// WithBatch propagates a private copy of the expected input through wrappers.
func WithBatch(ctx context.Context, input []string) context.Context {
	return constraint.WithInput(ctx, input)
}

func Forward(original, next context.Context) context.Context {
	return constraint.Forward(original, next)
}

func Active(ctx context.Context) bool { return constraint.Active(ctx) }

func ValidateInput(ctx context.Context, input []string) error {
	if !constraint.Matches(ctx, input) {
		return types.NewValidationError("input", "batch_override", nil, "GenerateBatched cannot change batch input or order")
	}
	return nil
}

func ValidateOptions(options map[string]any) error {
	if _, ok := options["input"]; ok {
		return types.NewValidationError("input", "batch_override", nil, "GenerateBatched cannot use provider option input overrides. Use Input or Generate instead")
	}
	return nil
}
