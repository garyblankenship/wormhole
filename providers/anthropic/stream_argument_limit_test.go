package anthropic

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
			frame := map[string]any{"type": "content_block_delta", "index": i % 2, "delta": map[string]any{"type": "input_json_delta", "partial_json": fragment}}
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

func TestAuditToolCallCountLimitIncludingCollisions(t *testing.T) {
	for _, collision := range []bool{false, true} {
		t.Run(fmt.Sprintf("collision=%v", collision), func(t *testing.T) {
			acc := newStreamFragmentAccumulator()
			for i := range providerstream.MaxToolCalls {
				index := i
				if collision {
					index = 0
				}
				if err := acc.add([]types.ToolCall{{Index: index, ID: fmt.Sprint(i)}}); err != nil {
					t.Fatalf("call %d: %v", i, err)
				}
			}
			if err := acc.add([]types.ToolCall{{Index: providerstream.MaxToolCalls, ID: "overflow"}}); !errors.Is(err, types.ErrStreamToolCallsLimit) {
				t.Fatalf("overflow error = %v", err)
			}
			if len(acc.calls) != 0 || len(acc.order) != 0 {
				t.Fatal("overflow retained partial calls")
			}
		})
	}
}

func TestAuditToolMetadataBudgetTracksReplacements(t *testing.T) {
	acc := newStreamFragmentAccumulator()
	large := strings.Repeat("x", providerstream.MaxToolMetadataBytes-2)
	if err := acc.add([]types.ToolCall{{ID: "i", Type: "t", Function: &types.ToolCallFunction{Name: large}}}); err != nil {
		t.Fatalf("exact budget rejected: %v", err)
	}
	if err := acc.add([]types.ToolCall{{Name: "short"}}); err != nil {
		t.Fatalf("replacement rejected: %v", err)
	}
	if err := acc.add([]types.ToolCall{{ID: strings.Repeat("y", providerstream.MaxToolMetadataBytes)}}); !errors.Is(err, types.ErrStreamToolCallsLimit) {
		t.Fatalf("metadata overflow error = %v", err)
	}
	if len(acc.calls) != 0 || len(acc.order) != 0 {
		t.Fatal("overflow retained partial calls")
	}
}

func TestAuditToolMetadataOverflowDeliversUsageAndStops(t *testing.T) {
	input := make(chan types.StreamChunk, 2)
	input <- types.StreamChunk{Usage: &types.Usage{PromptTokens: 7}}
	input <- types.StreamChunk{Usage: &types.Usage{CompletionTokens: 3}, Delta: &types.ChunkDelta{ToolCalls: []types.ToolCall{{
		Name: strings.Repeat("n", providerstream.MaxToolMetadataBytes+1),
	}}}}
	canceled := make(chan struct{})
	output := (&Provider{}).accumulatingStream(context.Background(), input, sync.OnceFunc(func() { close(canceled) }))
	<-output
	chunk := <-output
	if !errors.Is(chunk.Error, types.ErrStreamToolCallsLimit) {
		t.Fatalf("overflow error = %v", chunk.Error)
	}
	if chunk.Usage == nil || chunk.Usage.PromptTokens != 7 || chunk.Usage.CompletionTokens != 3 {
		t.Fatalf("usage = %+v", chunk.Usage)
	}
	if chunk.Delta != nil && len(chunk.Delta.ToolCalls) != 0 || len(chunk.ToolCalls) != 0 || chunk.ToolCall != nil {
		t.Fatal("overflow emitted partial calls")
	}
	if _, ok := <-output; ok {
		t.Fatal("overflow left stream open")
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("overflow did not cancel upstream")
	}
}
