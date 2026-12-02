package wormhole

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/garyblankenship/wormhole/v4/types"
)

// ToolExecutor handles the execution of tools and orchestration of multi-turn conversations
type ToolExecutor struct {
	registry        *ToolRegistry
	safetyConfig    ToolSafetyConfig
	limiter         *ConcurrencyLimiter
	adaptiveLimiter *AdaptiveLimiter
	breakerMu       sync.Mutex
	breakers        *toolBreakerStore
	retryExecutor   *RetryExecutor
	configErr       error
	admission       *toolAdmissionBudget
	ownsAdmission   bool
	toolEffects     *atomic.Bool
}

const (
	toolHandlerPending uint32 = iota
	toolHandlerStarted
	toolHandlerCanceled
)

// NewToolExecutor creates a new ToolExecutor with the given registry and default safety config
func NewToolExecutor(registry *ToolRegistry) *ToolExecutor {
	return NewToolExecutorWithConfig(registry, DefaultToolSafetyConfig())
}

// NewToolExecutorWithConfig creates a new ToolExecutor with custom safety configuration
func NewToolExecutorWithConfig(registry *ToolRegistry, config ToolSafetyConfig) *ToolExecutor {
	// Validate and apply defaults
	validationErr := config.Validate()

	executor := &ToolExecutor{
		registry:      registry,
		safetyConfig:  config,
		breakers:      newToolBreakerStore(),
		configErr:     validationErr,
		ownsAdmission: true,
	}

	if validationErr != nil {
		return executor
	}

	executor.admission = newToolAdmissionBudget(config)
	executor.limiter = executor.admission.limiter
	executor.adaptiveLimiter = executor.admission.adaptiveLimiter
	executor.initializeExecutionPolicies()

	return executor
}

// Execute executes a single tool call and returns the result
//
// Parameters:
//   - ctx: Context for cancellation and timeout
//   - toolCall: The tool call from the LLM (contains name, ID, arguments)
//
// Returns:
//   - ToolResult with the execution result or error
func (e *ToolExecutor) Execute(ctx context.Context, toolCall types.ToolCall) types.ToolResult {
	result, _ := e.execute(ctx, toolCall)
	return result
}

func (e *ToolExecutor) execute(ctx context.Context, toolCall types.ToolCall) (types.ToolResult, bool) {
	return e.executeWithEncoding(ctx, toolCall, nil)
}

func (e *ToolExecutor) executeWithEncoding(ctx context.Context, toolCall types.ToolCall, encoded *[]byte) (returned types.ToolResult, running bool) {
	name := toolCall.Name
	if name == "" && toolCall.Function != nil {
		name = toolCall.Function.Name
	}
	defer func() { returned.Name = name }()
	normalized, normalizationErr := types.NormalizeToolCall(toolCall)
	if normalizationErr != nil {
		return types.ToolResult{ToolCallID: toolCall.ID, Error: normalizationErr.Error()}, false
	}
	toolCall = normalized
	name = toolCall.Name
	if e.configErr != nil {
		return types.ToolResult{
			ToolCallID: toolCall.ID,
			Error:      e.configErr.Error(),
		}, false
	}
	if ctx.Err() != nil {
		return e.admissionCanceledResult(toolCall), false
	}

	var reservation *circuitReservation
	if breaker := e.breakerForTool(name); breaker != nil {
		var admitted bool
		reservation, admitted = breaker.reserve()
		if !admitted {
			return types.ToolResult{
				ToolCallID: toolCall.ID,
				Error:      "circuit breaker tripped - tool execution temporarily disabled",
			}, false
		}
	}
	var handlerState atomic.Uint32
	var everStarted atomic.Bool
	defer func() {
		entered := everStarted.Load() || handlerState.Load() == toolHandlerStarted
		if entered && e.toolEffects != nil {
			e.toolEffects.Store(true)
		}
		reservation.settle(entered, returned.Error == "")
	}()

	if result, rejected := e.rejectMalformedArguments(toolCall); rejected {
		return result, false
	}

	// Get tool definition from registry
	definition := e.registry.getStored(toolCall.Name)
	if definition == nil {
		return types.ToolResult{
			ToolCallID: toolCall.ID,
			Error:      fmt.Sprintf("tool %q not found in registry", toolCall.Name),
		}, false
	}

	// Arguments are already a map from the provider
	args := toolCall.Arguments

	// Validate arguments against schema if schema is provided
	if result, rejected := e.rejectInvalidArguments(definition, toolCall); rejected {
		return result, false
	}

	// Acquire capacity immediately before starting user code. Pre-start rejection
	// releases synchronously; once a handler starts, its goroutine retains the
	// permit because it may ignore cancellation and outlive Execute.
	queueCtx, cancelQueue := context.WithTimeout(ctx, e.safetyConfig.ToolQueueTimeout)
	releasePermit, ok := e.acquirePermit(queueCtx)
	cancelQueue()
	if !ok {
		return e.admissionCanceledResult(toolCall), false
	}
	var releaseOnce sync.Once
	release := func(handlerStarted bool) {
		releaseOnce.Do(func() {
			releasePermit(handlerStarted)
		})
	}

	// ToolTimeout bounds handler execution, not time spent waiting for capacity.
	// Derive it only after a permit is held, while preserving caller cancellation.
	if e.safetyConfig.HasTimeout() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.safetyConfig.ToolTimeout)
		defer cancel()
	}
	if ctx.Err() != nil {
		release(false)
		return e.admissionCanceledResult(toolCall), false
	}

	// Execute the tool handler with retry logic if configured. callHandler wraps the
	// user handler so a panic (e.g. nil-map deref on unexpected LLM args) becomes an
	// error instead of crashing the per-tool goroutine — nothing recovers above it,
	// so an unrecovered panic here would take down the whole process (and the proxy).
	var result any
	var err error
	callHandler := func(ctx context.Context) (res any, rerr error) {
		return callToolHandler(ctx, definition, args, &handlerState, &everStarted, e.toolEffects)
	}

	execute := func() (any, error) {
		if e.retryExecutor != nil {
			var r any
			rerr := e.retryExecutor.ExecuteWithRetry(ctx, func(ctx context.Context) error {
				res, herr := callHandler(ctx)
				if herr != nil {
					return herr
				}
				r = res
				return nil
			})
			return r, rerr
		}
		return callHandler(ctx)
	}

	// Race the handler against ctx.Done so a handler that ignores
	// cancellation can't hang Execute (and ExecuteAll/the proxy handler)
	// forever. If ctx fires first, the handler goroutine is left running
	// and its result is discarded via the buffered channel -- a leaked
	// goroutine is the lesser evil compared to an unkillable hang.
	type outcome struct {
		result any
		err    error
	}
	done := make(chan outcome, 1)
	if ctx.Err() != nil {
		release(false)
		return e.admissionCanceledResult(toolCall), false
	}
	go func() {
		defer func() {
			release(everStarted.Load())
		}()
		r, e := execute()
		done <- outcome{result: r, err: e}
	}()
	select {
	case o := <-done:
		result, err = o.result, o.err
	case <-ctx.Done():
		if handlerState.CompareAndSwap(toolHandlerPending, toolHandlerCanceled) {
			if !everStarted.Load() {
				release(false)
				return e.admissionCanceledResult(toolCall), false
			}
			err = fmt.Errorf("tool %q timed out or was canceled: %w", toolCall.Name, ctx.Err())
			return types.ToolResult{
				ToolCallID: toolCall.ID,
				Error:      err.Error(),
			}, false
		}
		if !everStarted.Load() && handlerState.Load() != toolHandlerStarted {
			release(false)
			return e.admissionCanceledResult(toolCall), false
		}
		err = fmt.Errorf("tool %q timed out or was canceled: %w", toolCall.Name, ctx.Err())
		return types.ToolResult{
			ToolCallID: toolCall.ID,
			Error:      err.Error(),
		}, true
	}

	if err != nil {
		if ctx.Err() != nil && !everStarted.Load() && handlerState.CompareAndSwap(toolHandlerPending, toolHandlerCanceled) {
			release(false)
			return e.admissionCanceledResult(toolCall), false
		}
		return types.ToolResult{
			ToolCallID: toolCall.ID,
			Error:      err.Error(),
		}, false
	}

	// Serialize once to validate the wire size. The automatic loop keeps these
	// immutable bytes; public Execute callers still receive the typed result.
	jsonData, err := e.validateOutputSize(result)
	if err != nil {
		return types.ToolResult{
			ToolCallID: toolCall.ID,
			Error:      fmt.Sprintf("tool output rejected: %v", err),
		}, false
	}
	if encoded != nil {
		*encoded = jsonData
	}

	return types.ToolResult{
		ToolCallID: toolCall.ID,
		Result:     result, // Result is any, not string
	}, false
}

func (e *ToolExecutor) admissionCanceledResult(toolCall types.ToolCall) types.ToolResult {
	return types.ToolResult{
		ToolCallID: toolCall.ID,
		Error:      "concurrency limit exceeded or context canceled while waiting for tool execution permit",
	}
}
