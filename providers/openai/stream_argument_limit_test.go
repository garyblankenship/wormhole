package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	providerstream "github.com/garyblankenship/wormhole/v4/providers/internal/stream"
	"github.com/garyblankenship/wormhole/v4/types"
)

func TestAuditToolArgumentBudgetAcrossCalls(t *testing.T) {
	acc := newStreamFragmentAccumulator()
	fragment := strings.Repeat("a", providerstream.MaxToolArgumentsBytes/2)
	for index := range 2 {
		if err := acc.add([]types.ToolCall{{Index: index, Function: &types.ToolCallFunction{Arguments: fragment}}}); err != nil {
			t.Fatalf("valid cumulative budget rejected: %v", err)
		}
	}
	if err := acc.add([]types.ToolCall{{Index: 2, Function: &types.ToolCallFunction{Arguments: "a"}}}); !errors.Is(err, types.ErrStreamToolArgumentsLimit) {
		t.Fatalf("overflow error = %v", err)
	}
	if len(acc.calls) != 0 || len(acc.order) != 0 {
		t.Fatal("overflow retained partial calls")
	}
}

func TestAuditStreamToolArgumentLimitCancelsUpstream(t *testing.T) {
	stopped := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(stopped)
		w.Header().Set("Content-Type", "text/event-stream")
		fragment := strings.Repeat("a", 2<<20)
		for i := range 6 {
			frame := map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": i % 2, "function": map[string]any{"arguments": fragment}}}}}}}
			data, err := json.Marshal(frame)
			if err != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	provider := New(types.ProviderConfig{APIKey: "test-key", BaseURL: server.URL})
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Error(err)
		}
	})
	stream, err := provider.Stream(ctx, types.TextRequest{
		BaseRequest: types.BaseRequest{Model: "test-model"},
		Messages:    []types.Message{types.NewUserMessage("hi")},
	})
	if err != nil {
		t.Fatal(err)
	}
	var failures int
	for chunk := range stream {
		if chunk.Error != nil {
			failures++
			if !errors.Is(chunk.Error, types.ErrStreamToolArgumentsLimit) {
				t.Fatalf("stream error = %v", chunk.Error)
			}
			if len(chunk.ToolCalls) != 0 || chunk.ToolCall != nil {
				t.Fatal("overflow emitted partial calls")
			}
		}
	}
	if failures != 1 {
		t.Fatalf("error chunks = %d, want 1", failures)
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("tool argument overflow left upstream request open")
	}
}

func TestAuditToolArgumentOverflowCancelsBeforeDelivery(t *testing.T) {
	input := make(chan types.StreamChunk, 1)
	input <- types.StreamChunk{Delta: &types.ChunkDelta{ToolCalls: []types.ToolCall{{
		Function: &types.ToolCallFunction{Arguments: strings.Repeat("a", providerstream.MaxToolArgumentsBytes+1)},
	}}}}
	canceled := make(chan struct{})
	output := (&Provider{}).accumulatingStream(context.Background(), input, sync.OnceFunc(func() { close(canceled) }))
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("overflow waited for downstream before canceling upstream")
	}
	select {
	case chunk := <-output:
		if !errors.Is(chunk.Error, types.ErrStreamToolArgumentsLimit) {
			t.Fatalf("overflow error = %v", chunk.Error)
		}
	case <-time.After(time.Second):
		t.Fatal("canceling upstream prevented error delivery")
	}
	if _, ok := <-output; ok {
		t.Fatal("overflow left the stream open")
	}
}
