package wormhole

import (
	"context"
	"errors"
	"sync"

	"github.com/garyblankenship/wormhole/v4/internal/structured"
	"github.com/garyblankenship/wormhole/v4/types"
)

// Generate executes the request and returns a response
func (b *TextRequestBuilder) Generate(ctx context.Context) (*types.TextResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	baseRequest := cloneTextRequest(b.request)
	prepareTextExecutionRequest(baseRequest)

	if len(baseRequest.Messages) == 0 {
		return nil, types.ErrInvalidRequest.WithDetails("no messages provided")
	}
	if baseRequest.Model == "" {
		return nil, types.ErrInvalidRequest.WithDetails("no model specified")
	}

	// Build list of models to try (primary + fallbacks)
	modelsToTry := make([]string, 0, 1+len(b.fallbackModels))
	modelsToTry = append(modelsToTry, baseRequest.Model)
	modelsToTry = append(modelsToTry, b.fallbackModels...)
	wormhole := b.getWormhole()
	toolsEnabled := b.shouldAutoExecuteTools(wormhole) && baseRequest.ProviderOptions["structured_mode"] != "tools"
	registry := wormhole.toolRegistry
	maxIterations := b.maxToolIterations
	if maxIterations <= 0 {
		maxIterations = 10
	}
	var toolRevisions map[string]uint64
	if toolsEnabled {
		registry, baseRequest.Tools, toolRevisions = registry.snapshot(baseRequest.Tools)
	}
	providerFallbacks := append([]TextRoute(nil), b.providerFallbacks...)
	idempotencyRequest := textIdempotencyRequest{
		Request:           baseRequest,
		FallbackModels:    append([]string(nil), b.fallbackModels...),
		ProviderFallbacks: providerFallbacks,
		AutoExecuteTools:  toolsEnabled,
		MaxToolIterations: maxIterations,
		ToolRevisions:     toolRevisions,
	}
	if len(b.fallbackModels) == 0 && len(b.providerFallbacks) == 0 {
		if err := wormhole.validateModelAttempt(b.getProvider(), baseRequest.Model, textModelCapabilities, textRequiredCapabilities(baseRequest, toolsEnabled, false)); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			providerName, _ := wormhole.resolveProviderName(b.getProvider())
			wormhole.emitAttempt(ctx, AttemptEvent{Operation: "text.generate", Phase: AttemptStarted, Provider: providerName, Model: baseRequest.Model, Attempt: 1})
			wormhole.emitAttempt(ctx, AttemptEvent{Operation: "text.generate", Phase: AttemptError, Provider: providerName, Model: baseRequest.Model, Attempt: 1, Error: err})
			return nil, err
		}
	}

	return executeTrackedRequest(ctx, wormhole, b.idempotencyScope("text.generate"), idempotencyRequest, func(ctx context.Context) (result *types.TextResponse, resultErr error) {
		var usage *toolRunUsage
		if toolsEnabled {
			usage = &toolRunUsage{}
			defer func() { result, resultErr = usage.finish(result, resultErr) }()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		provider, release, primaryInitErr := b.getProviderWithBaseURLContext(ctx)
		if primaryInitErr != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			release = func() {}
		}
		primaryName, _ := wormhole.resolveProviderName(b.getProvider())
		if provider != nil {
			primaryName = provider.Name()
		}
		release = sync.OnceFunc(release)
		defer release()

		var lastErr error
		primaryAttempts := 0
		for attempt, model := range modelsToTry {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			primaryAttempts++
			request := cloneTextRequest(baseRequest)
			request.Model = model
			wormhole.emitAttempt(ctx, AttemptEvent{
				Operation: "text.generate",
				Phase:     AttemptStarted,
				Provider:  primaryName,
				Model:     model,
				Attempt:   attempt + 1,
				Fallback:  attempt > 0,
			})

			if err := ctx.Err(); err != nil {
				return nil, err
			}
			err := primaryInitErr
			if err == nil {
				err = wormhole.validateModelAttempt(b.getProvider(), model, textModelCapabilities, textRequiredCapabilities(request, toolsEnabled, false))
			}
			var resp *types.TextResponse
			if err == nil {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				resp, err = b.executeGenerate(ctx, provider, request, b.getBaseURL(), registry, usage, maxIterations)
			}
			if err == nil {
				wormhole.emitAttempt(ctx, AttemptEvent{
					Operation: "text.generate",
					Phase:     AttemptSuccess,
					Provider:  primaryName,
					Model:     model,
					Attempt:   attempt + 1,
					Fallback:  attempt > 0,
				})
				return resp, nil
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				var continuation *toolContinuationError
				if errors.As(err, &continuation) {
					return nil, err
				}
				return nil, ctxErr
			}
			wormhole.emitAttempt(ctx, AttemptEvent{
				Operation: "text.generate",
				Phase:     AttemptError,
				Provider:  primaryName,
				Model:     model,
				Attempt:   attempt + 1,
				Fallback:  attempt > 0,
				Error:     err,
			})
			lastErr = err
			var continuation *toolContinuationError
			if errors.As(err, &continuation) {
				return nil, err
			}
			if primaryInitErr != nil {
				break
			}
		}
		release()
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		for routeIndex, route := range providerFallbacks {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			attempt := primaryAttempts + routeIndex + 1
			wormhole.emitAttempt(ctx, AttemptEvent{
				Operation: "text.generate",
				Phase:     AttemptStarted,
				Provider:  route.Provider,
				Model:     route.Model,
				Attempt:   attempt,
				Fallback:  true,
			})

			response, err := func() (*types.TextResponse, error) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				request := cloneTextRequest(baseRequest)
				request.Model = route.Model
				if err := wormhole.validateModelAttempt(route.Provider, route.Model, textModelCapabilities, textRequiredCapabilities(request, toolsEnabled, false)); err != nil {
					return nil, err
				}
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				provider, release, err := wormhole.leaseProviderContext(ctx, route.Provider)
				if err != nil {
					return nil, err
				}
				defer release()
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				return b.executeGenerate(ctx, provider, request, "", registry, usage, maxIterations)
			}()
			if err == nil {
				wormhole.emitAttempt(ctx, AttemptEvent{
					Operation: "text.generate",
					Phase:     AttemptSuccess,
					Provider:  route.Provider,
					Model:     route.Model,
					Attempt:   attempt,
					Fallback:  true,
				})
				return response, nil
			}

			if ctxErr := ctx.Err(); ctxErr != nil {
				var continuation *toolContinuationError
				if errors.As(err, &continuation) {
					return nil, err
				}
				return nil, ctxErr
			}
			wormhole.emitAttempt(ctx, AttemptEvent{
				Operation: "text.generate",
				Phase:     AttemptError,
				Provider:  route.Provider,
				Model:     route.Model,
				Attempt:   attempt,
				Fallback:  true,
				Error:     err,
			})
			lastErr = err
			var continuation *toolContinuationError
			if errors.As(err, &continuation) {
				return nil, err
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}

		return nil, lastErr
	})
}

// executeGenerate performs the actual generation with the current request settings
func (b *TextRequestBuilder) executeGenerate(ctx context.Context, provider types.Provider, request *types.TextRequest, baseURL string, registry *ToolRegistry, usage *toolRunUsage, maxIterations int) (*types.TextResponse, error) {
	// Check if we should enable automatic tool execution
	wormhole := b.getWormhole()
	if err := wormhole.validateFileOwnership(request.Messages, provider.Name()); err != nil {
		return nil, err
	}
	original, _ := wormhole.resolveProviderName(b.getProvider())
	request.Messages = prepareAttemptMessages(request.Messages, original, provider.Name())
	ctx = contextWithProviderOperation(ctx, provider, "text", baseURL)
	adapted, schema, err := structured.PrepareText(*request)
	if err != nil {
		return nil, err
	}
	request = &adapted
	shouldAutoExecuteTools := usage != nil && schema == nil
	handler := types.TextHandler(provider.Text)
	if wormhole.providerMiddleware != nil {
		handler = wormhole.providerMiddleware.ApplyText(handler)
	}

	// If auto-execution is enabled, use the tool executor
	if shouldAutoExecuteTools {
		executor := wormhole.newToolExecutor(registry)

		return executor.executeWithToolSnapshot(ctx, *request, handler, maxIterations, usage)
	}

	// Standard execution without automatic tool handling
	response, err := handler(ctx, *request)
	if err != nil || schema == nil {
		return response, err
	}
	return structured.FinishTools(schema, response)
}

// shouldAutoExecuteTools determines if automatic tool execution should be enabled
func (b *TextRequestBuilder) shouldAutoExecuteTools(wormhole *Wormhole) bool {
	// Explicit WithToolsEnabled/WithToolsDisabled call always wins.
	if b.toolExecutionOverride != nil {
		return *b.toolExecutionOverride
	}

	// Unset: auto-enable if tools are registered on the client AND no tools
	// were explicitly set on the request (use registry tools).
	if wormhole.toolRegistry.Count() > 0 && len(b.request.Tools) == 0 {
		return true
	}
	return false
}
