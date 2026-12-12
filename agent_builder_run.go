package wormhole

import (
	"context"
	"fmt"

	"github.com/garyblankenship/wormhole/v4/types"
)

// Run executes the agent loop with the given prompt.
// It returns the final result after all tool executions complete, or an error.
func (b *AgentBuilder) Run(ctx context.Context, prompt string) (*AgentResult, error) {
	if b.maxSteps <= 0 {
		return nil, fmt.Errorf("agent: max steps must be positive, got %d", b.maxSteps)
	}
	if b.model == "" {
		return nil, fmt.Errorf("agent: model is required")
	}
	if !b.wormhole.trackRequest() {
		return nil, fmt.Errorf("agent: client is shutting down")
	}
	defer b.wormhole.untrackRequest()

	maxSteps := b.maxSteps

	// Merge agent-scoped tools with global registry tools.
	// Agent tools take precedence over global tools with the same name.
	mergedRegistry := b.mergeTools()

	if mergedRegistry.Count() == 0 {
		return nil, fmt.Errorf("agent: no tools registered — use AddTool() or AgentAddTool()")
	}

	// Resolve provider
	providerName := b.provider
	if providerName == "" {
		providerName = b.wormhole.config.DefaultProvider
	}
	if err := b.wormhole.validateModelAttempt(providerName, b.model, textModelCapabilities, []types.ModelCapability{types.CapabilityFunctions}); err != nil {
		return nil, fmt.Errorf("agent: %w", err)
	}

	provider, release, err := b.wormhole.leaseProviderContext(ctx, providerName)
	if err != nil {
		return nil, fmt.Errorf("agent: %w", err)
	}
	defer release()

	// Build initial request
	request := types.TextRequest{
		Messages: []types.Message{types.NewUserMessage(prompt)},
		Tools:    mergedRegistry.List(),
	}
	request.Model = b.model
	request.SystemPrompt = b.systemPrompt
	if b.temperature != nil {
		request.Temperature = b.temperature
	}
	if b.maxTokens != nil {
		request.MaxTokens = b.maxTokens
	}

	// Prepare messages (inject system prompt)
	request.Messages = prepareExecutionMessages(request.SystemPrompt, request.Messages)
	request.SystemPrompt = ""

	// Create executor for tool calls
	executor := b.wormhole.newToolExecutor(mergedRegistry)

	var steps []StepEvent
	ctx = contextWithProviderOperation(ctx, provider, "agent", "")
	handler := provider.Text
	if b.wormhole.providerMiddleware != nil {
		handler = b.wormhole.providerMiddleware.ApplyText(handler)
	}

	for step := 1; step <= maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("agent step %d: %w", step, err)
		}

		// Reuse the same middleware state for every step in this run.
		resp, err := handler(ctx, request)
		if err != nil {
			return nil, fmt.Errorf("agent step %d: %w", step, err)
		}

		// Leave calls from incomplete turns on the response for inspection only.
		if len(resp.ToolCalls) == 0 || resp.FinishReason.IsIncomplete() {
			event := StepEvent{
				Step:     step,
				Response: resp,
				Done:     true,
			}
			steps = append(steps, event)
			b.fireStepEvent(event)
			return &AgentResult{
				Response:   resp,
				Steps:      steps,
				TotalSteps: step,
			}, nil
		}
		if err := executor.validateToolCallBatch(resp.ToolCalls); err != nil {
			return nil, fmt.Errorf("agent step %d: invalid tool call batch: %w", step, err)
		}

		// Execute tool calls
		toolResults, encoded := executor.executeAll(ctx, resp.ToolCalls, true)

		// Freeze the continuation before callbacks can mutate the response or
		// typed results. Replay exactly the JSON accepted by output validation.
		// Thinking carries the signed reasoning block required for tool replay.
		assistantMsg := types.CloneMessage(&types.AssistantMessage{
			Content:   resp.Text,
			ToolCalls: resp.ToolCalls,
			Thinking:  resp.Thinking,
		})
		request.Messages = append(request.Messages, assistantMsg)
		for i, result := range toolResults {
			request.Messages = append(request.Messages, buildToolResultMessageWithEncoding(result, encoded[i]))
		}

		event := StepEvent{
			Step:        step,
			Response:    resp,
			ToolCalls:   resp.ToolCalls,
			ToolResults: toolResults,
			Done:        false,
		}
		steps = append(steps, event)
		b.fireStepEvent(event)
	}

	return &AgentResult{
		Response:   steps[len(steps)-1].Response,
		Steps:      steps,
		TotalSteps: len(steps),
	}, fmt.Errorf("agent: max steps (%d) reached without final response", maxSteps)
}
