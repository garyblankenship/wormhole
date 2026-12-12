package wormhole

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

type agentContinuationStatefulOutput struct {
	calls atomic.Int32
}

func (o *agentContinuationStatefulOutput) MarshalJSON() ([]byte, error) {
	value := "accepted"
	if o.calls.Add(1) > 1 {
		value = strings.Repeat("x", 1024)
	}
	return json.Marshal(value)
}

func agentContinuationClient(t *testing.T, provider *mockToolProvider, limit int) *Wormhole {
	t.Helper()
	safety := DefaultToolSafetyConfig()
	safety.MaxToolOutputSize = limit
	client := New(
		WithDefaultProvider("mock"),
		WithCustomProvider("mock", func(types.ProviderConfig) (types.Provider, error) { return provider, nil }),
		WithProviderConfig("mock", types.ProviderConfig{}),
		WithDiscovery(false),
		WithToolSafetyConfig(safety),
	)
	t.Cleanup(func() { _ = client.Shutdown(context.Background()) })
	return client
}

func TestAgentContinuationReusesValidatedEncoding(t *testing.T) {
	t.Parallel()
	provider := &mockToolProvider{responses: []*types.TextResponse{
		{ToolCalls: []types.ToolCall{{ID: "one", Name: "tool"}}},
		{Text: "done"},
	}}
	client := agentContinuationClient(t, provider, 32)
	output := &agentContinuationStatefulOutput{}
	var callbackResult any
	result, err := client.Agent().Model("test").AddTool("tool", "tool", nil,
		func(context.Context, map[string]any) (any, error) { return output, nil },
	).OnStep(func(event StepEvent) {
		if !event.Done {
			callbackResult = event.ToolResults[0].Result
		}
	}).Run(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if output.calls.Load() != 1 {
		t.Fatalf("output encodings = %d, want one validated encoding", output.calls.Load())
	}
	if callbackResult != output || result.Steps[0].ToolResults[0].Result != output {
		t.Fatal("callback and step history must preserve the typed output")
	}
	if result.TotalSteps != 2 || result.Response.Text != "done" || len(provider.requests) != 2 {
		t.Fatalf("result=%#v requests=%d", result, len(provider.requests))
	}
	message := provider.requests[1].Messages[2].(*types.ToolResultMessage)
	want, err := json.Marshal("accepted")
	if err != nil {
		t.Fatal(err)
	}
	if message.Content != string(want) || message.Error != "" {
		t.Fatalf("continuation = %#v, want validated output %s", message, want)
	}
}

func TestAgentContinuationDetachedBeforeCallback(t *testing.T) {
	t.Parallel()
	provider := &mockToolProvider{responses: []*types.TextResponse{
		{
			Text: "working",
			ToolCalls: []types.ToolCall{{
				ID: "one", Name: "tool", Arguments: map[string]any{"nested": map[string]any{"value": "original"}},
				Function: &types.ToolCallFunction{Name: "tool"},
			}},
			Thinking: &types.Thinking{Content: "reasoning", Signature: "signed", Provider: "mock"},
		},
		{Text: "done"},
	}}
	client := agentContinuationClient(t, provider, 32)
	output := map[string]any{"value": "ok"}
	_, err := client.Agent().Model("test").AddTool("tool", "tool", nil,
		func(context.Context, map[string]any) (any, error) { return output, nil },
	).OnStep(func(event StepEvent) {
		if event.Done {
			return
		}
		event.Response.Text = "changed"
		event.Response.Thinking.Signature = "changed"
		event.ToolCalls[0].ID = "changed"
		event.ToolCalls[0].Function.Name = "changed"
		event.ToolCalls[0].Arguments["nested"].(map[string]any)["value"] = "changed"
		event.ToolResults[0].Result.(map[string]any)["value"] = strings.Repeat("x", 1024)
		event.ToolResults[0] = types.ToolResult{ToolCallID: "changed", Name: "changed", Result: strings.Repeat("y", 1024)}
	}).Run(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	messages := provider.requests[1].Messages
	assistant := messages[1].(*types.AssistantMessage)
	if assistant.Content != "working" || assistant.Thinking.Signature != "signed" || assistant.Thinking.Content != "reasoning" {
		t.Fatalf("assistant continuation changed: %#v", assistant)
	}
	call := assistant.ToolCalls[0]
	if call.ID != "one" || call.Name != "tool" || call.Function.Name != "tool" || call.Arguments["nested"].(map[string]any)["value"] != "original" {
		t.Fatalf("assistant tool call changed: %#v", call)
	}
	message := messages[2].(*types.ToolResultMessage)
	want, err := json.Marshal(map[string]any{"value": "ok"})
	if err != nil {
		t.Fatal(err)
	}
	if message.Content != string(want) || message.ToolCallID != "one" || message.FunctionName != "tool" || message.Error != "" {
		t.Fatalf("tool continuation changed: %#v", message)
	}
}

func TestAgentContinuationPreservesRejectionsBeforeCallback(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		output any
		err    error
		reason string
	}{
		{name: "size", output: strings.Repeat("x", 64), reason: "exceeds limit"},
		{name: "serialization", output: make(chan int), reason: "failed to serialize"},
		{name: "handler", err: errors.New("handler failed"), reason: "handler failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			provider := &mockToolProvider{responses: []*types.TextResponse{
				{ToolCalls: []types.ToolCall{{ID: "one", Name: "tool"}}},
				{Text: "done"},
			}}
			client := agentContinuationClient(t, provider, 32)
			var observedError string
			_, err := client.Agent().Model("test").AddTool("tool", "tool", nil,
				func(context.Context, map[string]any) (any, error) { return tc.output, tc.err },
			).OnStep(func(event StepEvent) {
				if !event.Done {
					observedError = event.ToolResults[0].Error
					event.ToolResults[0].Error = ""
					event.ToolResults[0].Result = strings.Repeat("y", 1024)
				}
			}).Run(context.Background(), "go")
			if err != nil {
				t.Fatal(err)
			}
			message := provider.requests[1].Messages[2].(*types.ToolResultMessage)
			if !strings.Contains(observedError, tc.reason) || message.Error != observedError || !strings.Contains(message.Content, tc.reason) {
				t.Fatalf("observed error=%q continuation=%#v", observedError, message)
			}
		})
	}
}
