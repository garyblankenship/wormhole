package middleware

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

func TestAuditStreamTimeoutUnderBackpressure(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		upstream := make(chan types.StreamChunk, 2)
		upstream <- types.StreamChunk{}
		upstream <- types.StreamChunk{}
		stream, err := NewTypedTimeoutMiddleware(time.Second).ApplyStream(func(context.Context, types.TextRequest) (<-chan types.StreamChunk, error) {
			return upstream, nil
		})(context.Background(), types.TextRequest{})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		time.Sleep(time.Second)
		synctest.Wait()
		var got error
		for chunk := range stream {
			if chunk.Error != nil {
				got = chunk.Error
			}
		}
		if !errors.Is(got, context.DeadlineExceeded) {
			t.Fatalf("timeout error: %v", got)
		}
	})
}
