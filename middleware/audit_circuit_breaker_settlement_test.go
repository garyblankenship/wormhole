package middleware

import (
	"context"
	"testing"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestAuditCircuitBreakerPanicReleasesProbe(t *testing.T) {
	t.Parallel()
	for _, transport := range []string{"execute", "stream"} {
		t.Run(transport, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			mw := NewTypedCircuitBreakerMiddleware(6, time.Second)
			cb := mw.registry.breaker(providerIdentity(ctx), "stream")
			if transport == "execute" {
				cb = NewCircuitBreaker(6, time.Second)
			}
			cb.state = StateHalfOpen
			marker := &struct{}{}
			func() {
				defer func() {
					if got := recover(); got != marker {
						t.Fatalf("panic = %v, want marker", got)
					}
				}()
				if transport == "execute" {
					_, _ = cb.Execute(ctx, func() (any, error) { panic(marker) })
				} else {
					handler := mw.ApplyStream(func(context.Context, types.TextRequest) (<-chan types.StreamChunk, error) { panic(marker) })
					_, _ = handler(ctx, types.TextRequest{})
				}
			}()
			if got := cb.halfOpenCalls.Load(); got != 0 {
				t.Fatalf("probe slots after panic = %d, want 0", got)
			}
			for i := 0; i < 3; i++ {
				if _, err := cb.Execute(ctx, func() (any, error) { return nil, nil }); err != nil {
					t.Fatalf("healthy probe %d: %v", i, err)
				}
			}
			if got := cb.GetState(); got != StateClosed {
				t.Fatalf("state after healthy probes = %v, want closed", got)
			}
		})
	}
}

func TestAuditCircuitBreakerCanceledStreamClosureReleasesProbe(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"nil", "closed"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			mw := NewTypedCircuitBreakerMiddleware(6, time.Second)
			cb := mw.registry.breaker(providerIdentity(ctx), "stream")
			cb.state = StateHalfOpen
			handler := mw.ApplyStream(func(context.Context, types.TextRequest) (<-chan types.StreamChunk, error) {
				if kind == "nil" {
					return nil, nil
				}
				stream := make(chan types.StreamChunk)
				close(stream)
				return stream, nil
			})
			stream, err := handler(ctx, types.TextRequest{})
			if err != nil {
				t.Fatal(err)
			}
			if stream != nil {
				for range stream {
				}
			}
			if cb.successes != 0 || cb.halfOpenCalls.Load() != 0 || cb.GetState() != StateHalfOpen {
				t.Fatalf("canceled stream recorded outcome: successes=%d slots=%d state=%v", cb.successes, cb.halfOpenCalls.Load(), cb.GetState())
			}
		})
	}
}
