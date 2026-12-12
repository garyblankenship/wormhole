// Package constraint carries the immutable input expected for an embedding batch.
package constraint

import (
	"context"
	"slices"
)

type batchKey struct{}
type batch struct{ input []string }

func WithInput(ctx context.Context, input []string) context.Context {
	return context.WithValue(ctx, batchKey{}, &batch{input: slices.Clone(input)})
}

// Forward preserves the original batch even if middleware passes a fresh
// context to the next handler. Cancellation and other values follow next.
func Forward(original, next context.Context) context.Context {
	expected, _ := original.Value(batchKey{}).(*batch)
	if expected != nil && next.Value(batchKey{}) != expected {
		return context.WithValue(next, batchKey{}, expected)
	}
	return next
}

// Matches permits ordinary requests and checks the input of batched requests.
func Matches(ctx context.Context, input []string) bool {
	expected, _ := ctx.Value(batchKey{}).(*batch)
	return expected == nil || slices.Equal(expected.input, input)
}

func Active(ctx context.Context) bool {
	return ctx.Value(batchKey{}) != nil
}
