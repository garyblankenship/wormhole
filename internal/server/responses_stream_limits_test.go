package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
	wmtest "github.com/garyblankenship/wormhole/v4/wormholetest"
)

func TestResponsesStreamRetainedLimitsCancelUpstream(t *testing.T) {
	tool := func(id, arguments string) types.TextChunk {
		return types.TextChunk{ToolCalls: []types.ToolCall{{ID: id, Name: "tool", Function: &types.ToolCallFunction{Arguments: arguments}}}}
	}
	cases := []struct {
		name   string
		chunks []types.TextChunk
		custom bool
	}{
		{name: "text across chunks", chunks: []types.TextChunk{{Text: strings.Repeat("x", 40)}, {Text: strings.Repeat("x", 25)}}},
		{name: "refusal across chunks", chunks: []types.TextChunk{{Refusal: strings.Repeat("x", 40)}, {Refusal: strings.Repeat("x", 25)}}},
		{name: "combined text and refusal", chunks: []types.TextChunk{{Text: strings.Repeat("x", 40)}, {Refusal: strings.Repeat("x", 25)}}},
		{name: "arguments across chunks", chunks: []types.TextChunk{tool("call", strings.Repeat("x", 20)), tool("", strings.Repeat("x", 20))}},
		{name: "custom decoded input", custom: true, chunks: []types.TextChunk{tool("call", `{"input":"`+strings.Repeat("x", 15)), tool("", strings.Repeat("x", 15)+`"}`)}},
		{name: "output items", chunks: []types.TextChunk{tool("a", ""), tool("b", ""), tool("c", "")}},
		{name: "message shares item budget", chunks: []types.TextChunk{tool("a", ""), tool("b", ""), {Text: "message"}}},
		{name: "tool metadata", chunks: []types.TextChunk{tool(strings.Repeat("i", 65), "")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := &remediationStreamProvider{MockProvider: wmtest.NewMockProvider("openai"), source: make(chan types.TextChunk, len(tc.chunks)), started: make(chan context.Context, 1)}
			for _, chunk := range tc.chunks {
				provider.source <- chunk
			}
			// Keep upstream open: only overflow/cancellation can end this stream.
			p := remediationProxyProvider(provider)
			execution, err := p.responsesBuilder(responsesRequest{Model: "gpt-test", Input: responsesInput{Text: "hello"}}, p.resolveModelRoute("gpt-test"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.custom {
				execution.customTools = map[string]bool{"tool": true}
			}
			recorder := httptest.NewRecorder()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			request := remediationStreamRequest("/v1/responses").WithContext(ctx)
			done := make(chan struct{})
			go func() {
				p.streamResponsesWithLimits(recorder, request, execution, responsesStreamLimits{bytes: 64, items: 2})
				close(done)
			}()
			var upstream context.Context
			select {
			case upstream = <-provider.started:
			case <-time.After(time.Second):
				t.Fatal("upstream did not start")
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("overflow did not stop the handler")
			}
			select {
			case <-upstream.Done():
			case <-time.After(time.Second):
				t.Fatal("overflow did not cancel upstream")
			}
			body := recorder.Body.String()
			if strings.Count(body, "event: response.failed\n") != 1 || !strings.Contains(body, "response_limit_exceeded") {
				t.Fatalf("expected one resource-limit failure: %s", body)
			}
			for _, forbidden := range []string{"response.completed", "response.incomplete", "response.output_item.done"} {
				if strings.Contains(body, forbidden) {
					t.Fatalf("terminal success after overflow: %s", forbidden)
				}
			}
			assertResponsesSequenceNumbers(t, body)
		})
	}
}

func TestResponsesStreamExactRetainedBoundaryCompletes(t *testing.T) {
	mock := wmtest.NewMockProvider("openai").WithStreamChunks([]types.TextChunk{{Text: strings.Repeat("a", 32)}, {Refusal: strings.Repeat("b", 32)}})
	p := newTestProxy(mock)
	execution, err := p.responsesBuilder(responsesRequest{Model: "gpt-test", Input: responsesInput{Text: "hello"}}, p.resolveModelRoute("gpt-test"))
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	p.streamResponsesWithLimits(recorder, remediationStreamRequest("/v1/responses"), execution, responsesStreamLimits{bytes: 64, items: 1})
	body := recorder.Body.String()
	if !strings.Contains(body, "event: response.completed\n") || strings.Contains(body, "response.failed") {
		t.Fatalf("exact boundary should complete: %s", body)
	}
	assertResponsesSequenceNumbers(t, body)
}

func TestResponsesStreamToolStateLimitsBeforeGrowth(t *testing.T) {
	for _, mode := range []string{"identity aliases", "wire indices"} {
		t.Run(mode, func(t *testing.T) {
			state := newStreamToolState()
			budget := responsesStreamBudget{limits: responsesStreamLimits{bytes: 128, items: 2}}
			for i := 0; i < 3; i++ {
				fragment := types.ToolCall{ID: string(rune('a' + i)), Index: 0}
				if mode == "wire indices" {
					fragment.ID = "a"
					fragment.Index = i
				}
				_, err := budget.toolDelta(context.Background(), state, fragment, true)
				if i < 2 && err != nil {
					t.Fatal(err)
				}
				if i == 2 && err != errResponsesStreamLimit {
					t.Fatalf("expected limit before third state slot, got %v", err)
				}
				if len(state.index) > 2 || len(state.opened) > 2 {
					t.Fatal("tool state grew past its bound")
				}
			}
		})
	}
}

func TestResponsesStreamReusedIDCountsPerOutputItem(t *testing.T) {
	state := newStreamToolState()
	budget := responsesStreamBudget{limits: responsesStreamLimits{bytes: 7, items: 2}}
	fragment := types.ToolCall{ID: "call"}
	if _, err := budget.toolDelta(context.Background(), state, fragment, true); err != nil {
		t.Fatal(err)
	}
	fragment.Index = 1
	if _, err := budget.toolDelta(context.Background(), state, fragment, true); err != errResponsesStreamLimit || state.opened[1] {
		t.Fatalf("second item retained an over-budget ID, error = %v", err)
	}
}

func TestResponsesStreamCanceledToolFragmentDoesNotGrow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	state := newStreamToolState()
	budget := responsesStreamBudget{limits: responsesStreamLimits{bytes: 64, items: 2}}
	_, err := budget.toolDelta(ctx, state, types.ToolCall{ID: "call", Name: "tool"}, true)
	if err != context.Canceled || len(state.index) != 0 || len(state.opened) != 0 || budget.bytes != 0 {
		t.Fatal("canceled fragment changed retained state")
	}
}

func TestResponsesStreamToolBytesRejectedBeforeStateGrowth(t *testing.T) {
	state := newStreamToolState()
	budget := responsesStreamBudget{limits: responsesStreamLimits{bytes: 32, items: 2}}
	_, err := budget.toolDelta(context.Background(), state, types.ToolCall{
		ID: "call", Name: "tool", Function: &types.ToolCallFunction{Arguments: strings.Repeat("x", 17)},
	}, false)
	if err != errResponsesStreamLimit || len(state.index) != 0 || len(state.opened) != 0 {
		t.Fatal("oversize arguments grew tool state before rejection")
	}
}
