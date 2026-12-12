package wormhole

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/garyblankenship/wormhole/v4/types"
)

type auditToolProvider struct {
	*types.BaseProvider
	text func(context.Context, types.TextRequest) (*types.TextResponse, error)
}

func (p *auditToolProvider) Text(ctx context.Context, request types.TextRequest) (*types.TextResponse, error) {
	return p.text(ctx, request)
}

func auditToolClient(t *testing.T, text func(context.Context, types.TextRequest) (*types.TextResponse, error), options ...Option) *Wormhole {
	t.Helper()
	p := &auditToolProvider{BaseProvider: types.NewBaseProvider("primary"), text: text}
	base := []Option{WithDiscovery(false), WithModelValidation(false), WithDefaultProvider("primary"), WithProviderConfig("primary", types.ProviderConfig{}), WithCustomProvider("primary", func(types.ProviderConfig) (types.Provider, error) { return p, nil })}
	client := New(append(base, options...)...)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func auditToolCall(name string) types.ToolCall {
	return types.ToolCall{ID: "call-" + name, Name: name, Arguments: map[string]any{}}
}

func TestAuditToolScopeRejectsWholeBatch(t *testing.T) {
	var executions atomic.Int32
	client := auditToolClient(t, func(context.Context, types.TextRequest) (*types.TextResponse, error) {
		return &types.TextResponse{ToolCalls: []types.ToolCall{auditToolCall("allowed"), auditToolCall("secret")}}, nil
	})
	for _, name := range []string{"allowed", "secret"} {
		client.RegisterTool(name, "", nil, func(context.Context, map[string]any) (any, error) { executions.Add(1); return "done", nil })
	}
	_, err := client.Text().Model("model").Prompt("hello").Tools(types.Tool{Name: "allowed"}).WithToolsEnabled().Generate(context.Background())
	if err == nil || !strings.Contains(err.Error(), "was not offered") {
		t.Fatalf("error = %v", err)
	}
	if executions.Load() != 0 {
		t.Fatalf("executed %d handlers from rejected batch", executions.Load())
	}
}

func TestAuditToolRunSnapshotsHandler(t *testing.T) {
	var original, replacement atomic.Int32
	var client *Wormhole
	client = auditToolClient(t, func(_ context.Context, request types.TextRequest) (*types.TextResponse, error) {
		if len(request.Messages) > 1 {
			return &types.TextResponse{Text: "done"}, nil
		}
		client.RegisterTool("run", "replacement", nil, func(context.Context, map[string]any) (any, error) { replacement.Add(1); return "replacement", nil })
		return &types.TextResponse{ToolCalls: []types.ToolCall{auditToolCall("run")}}, nil
	})
	client.RegisterTool("run", "original", nil, func(context.Context, map[string]any) (any, error) { original.Add(1); return "original", nil })
	if _, err := client.Text().Model("model").Prompt("hello").Generate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if original.Load() != 1 || replacement.Load() != 0 {
		t.Fatalf("original/replacement = %d/%d", original.Load(), replacement.Load())
	}
}

func TestAuditToolEffectStopsFallback(t *testing.T) {
	for _, maxIterations := range []int{1, 3} {
		t.Run(strconv.Itoa(maxIterations), func(t *testing.T) {
			var executions, fallback atomic.Int32
			failure := errors.New("continuation failed")
			client := auditToolClient(t, func(_ context.Context, request types.TextRequest) (*types.TextResponse, error) {
				if request.Model != "model" {
					fallback.Add(1)
					return &types.TextResponse{Text: "fallback"}, nil
				}
				if len(request.Messages) > 1 {
					return nil, failure
				}
				return &types.TextResponse{ToolCalls: []types.ToolCall{auditToolCall("run")}}, nil
			}, WithProviderConfig("backup", types.ProviderConfig{}), WithCustomProvider("backup", func(types.ProviderConfig) (types.Provider, error) { fallback.Add(1); return nil, failure }))
			client.RegisterTool("run", "", nil, func(context.Context, map[string]any) (any, error) { executions.Add(1); return "done", nil })
			_, err := client.Text().Model("model").Prompt("hello").WithMaxToolIterations(maxIterations).WithFallback("other").WithProviderFallback(TextRoute{Provider: "backup", Model: "other"}).Generate(context.Background())
			var continuation *toolContinuationError
			if !errors.As(err, &continuation) {
				t.Fatalf("error = %v", err)
			}
			if executions.Load() != 1 || fallback.Load() != 0 {
				t.Fatalf("executions/fallback = %d/%d", executions.Load(), fallback.Load())
			}
		})
	}
}

func TestAuditToolIdempotencyExecutionMode(t *testing.T) {
	var executions, calls atomic.Int32
	client := auditToolClient(t, func(_ context.Context, request types.TextRequest) (*types.TextResponse, error) {
		calls.Add(1)
		if len(request.Messages) > 1 {
			return &types.TextResponse{Text: "done"}, nil
		}
		return &types.TextResponse{ToolCalls: []types.ToolCall{auditToolCall("run")}}, nil
	}, WithIdempotencyKey("audit-mode"))
	client.RegisterTool("run", "", nil, func(context.Context, map[string]any) (any, error) { executions.Add(1); return "done", nil })
	base := client.Text().Model("model").Prompt("hello").Tools(types.Tool{Name: "run"})
	manual, err := base.Clone().WithToolsDisabled().Generate(context.Background())
	if err != nil || len(manual.ToolCalls) != 1 {
		t.Fatalf("manual = %v, %v", manual, err)
	}
	for range 2 {
		auto, err := base.Clone().WithToolsEnabled().Generate(context.Background())
		if err != nil || auto.Text != "done" {
			t.Fatalf("auto = %v, %v", auto, err)
		}
	}
	if executions.Load() != 1 || calls.Load() != 3 {
		t.Fatalf("executions/calls = %d/%d", executions.Load(), calls.Load())
	}
}

func TestAuditToolIdempotencyLimitAndDefinitions(t *testing.T) {
	var calls atomic.Int32
	client := auditToolClient(t, func(context.Context, types.TextRequest) (*types.TextResponse, error) {
		calls.Add(1)
		return &types.TextResponse{Text: "done"}, nil
	}, WithIdempotencyKey("audit-definitions"))
	register := func(description string) {
		client.RegisterTool("run", description, nil, func(context.Context, map[string]any) (any, error) { return "done", nil })
	}
	register("first")
	for _, limit := range []int{2, 3, 3} {
		if _, err := client.Text().Model("model").Prompt("hello").WithMaxToolIterations(limit).Generate(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	register("second")
	if _, err := client.Text().Model("model").Prompt("hello").WithMaxToolIterations(3).Generate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
}

func TestAuditGenerateFallsBackAfterFactoryFailure(t *testing.T) {
	var primary, backup atomic.Int32
	var starts []int
	client := auditToolClient(t, nil,
		WithAttemptTrace(func(_ context.Context, event AttemptEvent) {
			if event.Phase == AttemptStarted {
				starts = append(starts, event.Attempt)
			}
		}),
		WithCustomProvider("primary", func(types.ProviderConfig) (types.Provider, error) {
			primary.Add(1)
			return nil, errors.New("factory unavailable")
		}),
		WithProviderConfig("backup", types.ProviderConfig{}), WithCustomProvider("backup", func(types.ProviderConfig) (types.Provider, error) {
			backup.Add(1)
			return &auditToolProvider{BaseProvider: types.NewBaseProvider("backup"), text: func(context.Context, types.TextRequest) (*types.TextResponse, error) {
				return &types.TextResponse{Text: "recovered"}, nil
			}}, nil
		}))
	response, err := client.Text().Model("model").Prompt("hello").WithFallback("same-provider").WithProviderFallback(TextRoute{Provider: "backup", Model: "backup-model"}).Generate(context.Background())
	if err != nil || response.Text != "recovered" {
		t.Fatalf("response = %v, %v", response, err)
	}
	if primary.Load() != 1 || backup.Load() != 1 {
		t.Fatalf("factories = %d/%d", primary.Load(), backup.Load())
	}
	if len(starts) != 2 || starts[0] != 1 || starts[1] != 2 {
		t.Fatalf("attempts = %v", starts)
	}
}

func TestAuditToolSubsetRetainsRegisteredValidator(t *testing.T) {
	var executions atomic.Int32
	client := auditToolClient(t, func(_ context.Context, request types.TextRequest) (*types.TextResponse, error) {
		if len(request.Messages) > 1 {
			result, ok := request.Messages[len(request.Messages)-1].(*types.ToolResultMessage)
			if !ok || result.Error == "" {
				t.Fatalf("tool validation result = %#v", request.Messages[len(request.Messages)-1])
			}
			return &types.TextResponse{Text: "validation failed"}, nil
		}
		return &types.TextResponse{ToolCalls: []types.ToolCall{auditToolCall("run")}}, nil
	})
	client.RegisterTool("run", "", map[string]any{"type": "object", "required": []string{"id"}, "properties": map[string]any{"id": map[string]any{"type": "string"}}}, func(context.Context, map[string]any) (any, error) { executions.Add(1); return "done", nil })
	if _, err := client.Text().Model("model").Prompt("hello").Tools(types.Tool{Name: "run"}).WithToolsEnabled().Generate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if executions.Load() != 0 {
		t.Fatalf("executions = %d", executions.Load())
	}
}

func TestAuditToolSubsetIgnoresUnrelatedRegistryChanges(t *testing.T) {
	var calls atomic.Int32
	client := auditToolClient(t, func(context.Context, types.TextRequest) (*types.TextResponse, error) {
		calls.Add(1)
		return &types.TextResponse{Text: "done"}, nil
	}, WithIdempotencyKey("audit-subset"))
	handler := func(context.Context, map[string]any) (any, error) { return "done", nil }
	client.RegisterTool("selected", "", nil, handler)
	builder := client.Text().Model("model").Prompt("hello").Tools(types.Tool{Name: "selected"}).WithToolsEnabled()
	if _, err := builder.Generate(context.Background()); err != nil {
		t.Fatal(err)
	}
	client.RegisterTool("unrelated", "", nil, handler)
	if _, err := builder.Generate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("provider calls = %d", calls.Load())
	}
	client.RegisterTool("selected", "replacement", nil, handler)
	if _, err := builder.Generate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("provider calls after selected replacement = %d", calls.Load())
	}
}

func TestAuditStructuredToolsExcludeAutomaticRegistryTools(t *testing.T) {
	var executions atomic.Int32
	client := auditToolClient(t, func(_ context.Context, request types.TextRequest) (*types.TextResponse, error) {
		if len(request.Tools) != 1 || request.Tools[0].Name != "__wormhole_structured_output" {
			t.Fatalf("structured tools = %#v", request.Tools)
		}
		if request.ToolChoice == nil || request.ToolChoice.Type != types.ToolChoiceTypeSpecific {
			t.Fatalf("tool choice = %#v", request.ToolChoice)
		}
		return &types.TextResponse{ToolCalls: []types.ToolCall{{ID: "result", Name: "__wormhole_structured_output", Arguments: map[string]any{"answer": "done"}}}}, nil
	})
	client.RegisterTool("run", "", nil, func(context.Context, map[string]any) (any, error) { executions.Add(1); return "done", nil })
	format := map[string]any{"type": "json_schema", "json_schema": map[string]any{"schema": map[string]any{"type": "object", "properties": map[string]any{"answer": map[string]any{"type": "string"}}, "required": []string{"answer"}}}}
	if _, err := client.Text().Model("model").Prompt("hello").ProviderOptions(map[string]any{"structured_mode": "tools"}).ResponseFormat(format).Generate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if executions.Load() != 0 {
		t.Fatalf("executions = %d", executions.Load())
	}
}

func TestAuditToolEffectFailureRemainsIdempotent(t *testing.T) {
	var executions, calls atomic.Int32
	client := auditToolClient(t, func(context.Context, types.TextRequest) (*types.TextResponse, error) {
		calls.Add(1)
		return &types.TextResponse{ToolCalls: []types.ToolCall{auditToolCall("run")}}, nil
	}, WithIdempotencyKey("audit-tool-effect"))
	client.RegisterTool("run", "", nil, func(context.Context, map[string]any) (any, error) { executions.Add(1); return "done", nil })
	builder := client.Text().Model("model").Prompt("hello").WithMaxToolIterations(1).WithFallback("other")
	for range 2 {
		_, err := builder.Generate(context.Background())
		var continuation *toolContinuationError
		if !errors.As(err, &continuation) {
			t.Fatalf("error = %v", err)
		}
	}
	if calls.Load() != 1 || executions.Load() != 1 {
		t.Fatalf("calls/executions = %d/%d", calls.Load(), executions.Load())
	}
}

func TestAuditToolCancellationPreservesEffectFence(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var executions atomic.Int32
	client := auditToolClient(t, func(context.Context, types.TextRequest) (*types.TextResponse, error) {
		return &types.TextResponse{ToolCalls: []types.ToolCall{auditToolCall("run")}}, nil
	})
	client.RegisterTool("run", "", nil, func(context.Context, map[string]any) (any, error) { executions.Add(1); cancel(); return "done", nil })
	_, err := client.Text().Model("model").Prompt("hello").WithMaxToolIterations(1).WithFallback("other").Generate(ctx)
	var continuation *toolContinuationError
	if !errors.As(err, &continuation) {
		t.Fatalf("error = %v", err)
	}
	if executions.Load() != 1 {
		t.Fatalf("executions = %d", executions.Load())
	}
}

func TestAuditToolIncompleteTurnsStopBeforeDispatch(t *testing.T) {
	for _, reason := range []types.FinishReason{types.FinishReasonLength, types.FinishReasonContentFilter, types.FinishReasonIncomplete} {
		t.Run(string(reason), func(t *testing.T) {
			var requests, executions atomic.Int32
			client := auditToolClient(t, func(context.Context, types.TextRequest) (*types.TextResponse, error) {
				requests.Add(1)
				return &types.TextResponse{FinishReason: reason, ToolCalls: []types.ToolCall{auditToolCall("run")}}, nil
			})
			client.RegisterTool("run", "", nil, func(context.Context, map[string]any) (any, error) {
				executions.Add(1)
				return "done", nil
			})
			resp, err := client.Text().Model("model").Prompt("go").WithToolsEnabled().Generate(context.Background())
			if err != nil || resp == nil || resp.FinishReason != reason || len(resp.ToolCalls) != 1 {
				t.Fatalf("text response = %#v, error = %v", resp, err)
			}
			result, err := client.Agent().Model("model").Run(context.Background(), "go")
			if err != nil || result == nil || result.Response.FinishReason != reason || len(result.Response.ToolCalls) != 1 ||
				len(result.Steps) != 1 || !result.Steps[0].Done || len(result.Steps[0].ToolResults) != 0 {
				t.Fatalf("agent result = %#v, error = %v", result, err)
			}
			if requests.Load() != 2 || executions.Load() != 0 {
				t.Fatalf("requests = %d, executions = %d", requests.Load(), executions.Load())
			}
		})
	}
}

func TestAuditToolChoiceRejectsWholeBatch(t *testing.T) {
	for _, choice := range []types.ToolChoice{{Type: types.ToolChoiceTypeNone}, {Type: types.ToolChoiceTypeSpecific, ToolName: "allowed"}} {
		t.Run(string(choice.Type), func(t *testing.T) {
			var executions atomic.Int32
			client := auditToolClient(t, func(context.Context, types.TextRequest) (*types.TextResponse, error) {
				return &types.TextResponse{ToolCalls: []types.ToolCall{auditToolCall("allowed"), auditToolCall("other")}}, nil
			})
			for _, name := range []string{"allowed", "other"} {
				client.RegisterTool(name, "", nil, func(context.Context, map[string]any) (any, error) {
					executions.Add(1)
					return "done", nil
				})
			}
			_, err := client.Text().Model("model").Prompt("go").WithToolsEnabled().ToolChoice(choice).Generate(context.Background())
			if err == nil || !strings.Contains(err.Error(), "was not offered") || executions.Load() != 0 {
				t.Fatalf("error = %v, executions = %d", err, executions.Load())
			}
		})
	}
}

func TestAuditToolChoiceAllowsMatchingCall(t *testing.T) {
	var executions atomic.Int32
	client := auditToolClient(t, func(context.Context, types.TextRequest) (*types.TextResponse, error) {
		if executions.Load() != 0 {
			return &types.TextResponse{Text: "done"}, nil
		}
		return &types.TextResponse{ToolCalls: []types.ToolCall{auditToolCall("allowed")}}, nil
	})
	client.RegisterTool("allowed", "", nil, func(context.Context, map[string]any) (any, error) {
		executions.Add(1)
		return "done", nil
	})
	choice := types.ToolChoice{Type: types.ToolChoiceTypeSpecific, ToolName: "allowed"}
	resp, err := client.Text().Model("model").Prompt("go").WithToolsEnabled().ToolChoice(choice).Generate(context.Background())
	if err != nil || resp.Text != "done" || executions.Load() != 1 {
		t.Fatalf("response = %#v, error = %v, executions = %d", resp, err, executions.Load())
	}
}
