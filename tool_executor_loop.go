package wormhole

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/garyblankenship/wormhole/v4/types"
)

// ==================== Multi-Turn Orchestration ====================

// ExecuteWithTools orchestrates multi-turn conversations with automatic tool execution.
// It will:
//  1. Call the LLM with tools available
//  2. If tool calls are returned, execute them
//  3. Send results back to LLM
//  4. Repeat until no more tool calls (or max iterations reached)
//  5. Return the final text response
//
// Parameters:
//   - ctx: Context for cancellation
//   - request: The text request (should have tools set)
//   - provider: The provider to use for LLM calls
//   - maxIterations: Maximum number of tool execution rounds (default: 10)
//
// Returns:
//   - Final TextResponse after all tool executions
//   - Error if any step fails
func (e *ToolExecutor) ExecuteWithTools(
	ctx context.Context,
	request types.TextRequest,
	provider types.Provider,
	maxIterations int,
) (*types.TextResponse, error) {
	return e.executeWithTools(ctx, request, provider.Text, maxIterations)
}

// executeWithTools runs the tool loop through the supplied text handler. This
// lets builders apply provider middleware once and reuse the wrapped handler
// for the initial request and every continuation turn.
func (e *ToolExecutor) executeWithTools(
	ctx context.Context,
	request types.TextRequest,
	handler types.TextHandler,
	maxIterations int,
) (*types.TextResponse, error) {
	registry, tools, _ := e.registry.snapshot(request.Tools)
	request.Tools = tools
	var usage toolRunUsage
	return usage.finish(e.withRegistry(registry).executeWithToolSnapshot(ctx, request, handler, maxIterations, &usage))
}

func (e *ToolExecutor) withRegistry(registry *ToolRegistry) *ToolExecutor {
	return &ToolExecutor{
		registry: registry, safetyConfig: e.safetyConfig, limiter: e.limiter,
		adaptiveLimiter: e.adaptiveLimiter, breakers: e.breakers,
		retryExecutor: e.retryExecutor, configErr: e.configErr, admission: e.admission,
	}
}

func (e *ToolExecutor) executeWithToolSnapshot(
	ctx context.Context, request types.TextRequest, handler types.TextHandler, maxIterations int, usage *toolRunUsage,
) (responseResult *types.TextResponse, resultErr error) {
	execution := e.withRegistry(e.registry)
	var effects atomic.Bool
	execution.toolEffects = &effects
	e = execution
	defer func() {
		if resultErr != nil && effects.Load() {
			resultErr = &toolContinuationError{cause: resultErr}
		}
	}()
	if maxIterations <= 0 {
		maxIterations = 10 // Default safety limit
	}

	// Make a copy of the request and detach Messages so appending continuation
	// turns never mutates the caller's backing array.
	currentRequest := request
	currentRequest.Messages = append([]types.Message(nil), request.Messages...)

	// Ensure tools are set in the request
	currentRequest.Tools = types.CloneTools(request.Tools)
	allowed := make(map[string]struct{}, len(currentRequest.Tools))
	for _, tool := range currentRequest.Tools {
		name := tool.Name
		if name == "" && tool.Function != nil {
			name = tool.Function.Name
		}
		// Freeze dispatch eligibility before middleware or the provider sees the request.
		if choice := request.ToolChoice; choice != nil {
			if choice.Type == types.ToolChoiceTypeNone || (choice.Type == types.ToolChoiceTypeSpecific && choice.ToolName != name) {
				continue
			}
		}
		allowed[name] = struct{}{}
	}

	iteration := 0
	for iteration < maxIterations {
		iteration++

		// Call the provider
		response, err := handler(ctx, currentRequest)
		usage.record(response, err)
		if err != nil {
			return nil, fmt.Errorf("provider call failed (iteration %d): %w", iteration, err)
		}

		if response == nil {
			return nil, fmt.Errorf("provider returned a nil response (iteration %d)", iteration)
		}

		// An incomplete turn can still contain syntactically valid calls.
		if len(response.ToolCalls) == 0 || response.FinishReason.IsIncomplete() {
			return response, nil
		}
		if err := e.validateToolCallBatch(response.ToolCalls); err != nil {
			return nil, fmt.Errorf("invalid tool call batch: %w", err)
		}
		for _, call := range response.ToolCalls {
			name := call.Name
			if name == "" && call.Function != nil {
				name = call.Function.Name
			}
			if _, ok := allowed[name]; !ok {
				return nil, fmt.Errorf("tool %q was not offered in this request", name)
			}
		}

		// Execute all tool calls
		toolResults, encoded := e.executeAll(ctx, response.ToolCalls, true)

		// Build assistant message with the tool calls (for conversation history).
		// Thinking carries the provider's signed reasoning block so Anthropic
		// extended-thinking + tool_use round-trips don't hard-400 on replay.
		assistantMessage := &types.AssistantMessage{
			Content:   response.Text,
			ToolCalls: response.ToolCalls,
			Thinking:  response.Thinking,
		}

		currentRequest.Messages = append(currentRequest.Messages, assistantMessage)
		for i, result := range toolResults {
			currentRequest.Messages = append(currentRequest.Messages, buildToolResultMessageWithEncoding(result, encoded[i]))
		}

		// Continue loop - will call provider again with updated messages
	}

	// Max iterations reached
	return nil, fmt.Errorf("max tool execution iterations (%d) reached without final response", maxIterations)
}

// toolContinuationError fences replay once user code has started.
type toolContinuationError struct{ cause error }

func (e *toolContinuationError) Error() string { return e.cause.Error() }
func (e *toolContinuationError) Unwrap() error { return e.cause }
