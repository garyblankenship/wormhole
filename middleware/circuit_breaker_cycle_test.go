package middleware

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

// Every delayed outcome belongs to its admission cycle, even when a later
// half-open cycle has probes pending or has already recovered to closed.
func TestCircuitBreakerIgnoresPriorCycleOutcomes(t *testing.T) {
	t.Parallel()
	for _, transport := range []string{"unary", "stream", "stream startup"} {
		for _, origin := range []CircuitState{StateClosed, StateHalfOpen} {
			for _, recovered := range []bool{false, true} {
				for _, outcome := range []string{"success", "failure", "cancellation", "neutral"} {
					name := transport + "/" + map[CircuitState]string{StateClosed: "closed", StateHalfOpen: "half-open"}[origin]
					name += "/" + map[bool]string{false: "pending probes", true: "recovered"}[recovered] + "/" + outcome
					t.Run(name, func(t *testing.T) {
						t.Parallel()
						mw := NewTypedCircuitBreakerMiddleware(4, -time.Second)
						cb := mw.registry.breaker("cycle-test", "stream")
						cb.state = origin
						ctx, cancel := context.WithCancel(circuitContext("cycle-test"))
						t.Cleanup(cancel)
						errOutcome := error(nil)
						switch outcome {
						case "failure":
							errOutcome = errors.New("late provider failure")
						case "cancellation":
							errOutcome = context.Canceled
						case "neutral":
							errOutcome = types.NewIncompleteGenerationError(&types.TextResponse{FinishReason: types.FinishReasonLength})
						}
						entered := make(chan struct{})
						release := make(chan struct{})
						done := make(chan error, 1)
						upstream := make(chan types.StreamChunk, 1)
						go func() {
							if transport == "unary" {
								_, err := cb.Execute(ctx, func() (any, error) {
									close(entered)
									<-release
									return "late result", errOutcome
								})
								done <- err
								return
							}
							handler := mw.ApplyStream(func(context.Context, types.TextRequest) (<-chan types.StreamChunk, error) {
								close(entered)
								if transport == "stream startup" {
									<-release
									return nil, errOutcome
								}
								return upstream, nil
							})
							stream, err := handler(ctx, types.TextRequest{})
							if stream != nil {
								for chunk := range stream {
									if chunk.Error != nil {
										err = chunk.Error
									}
								}
							}
							done <- err
						}()
						<-entered
						_, err := cb.Execute(context.Background(), func() (any, error) { return nil, types.ErrInvalidAPIKey })
						if err == nil || cb.GetState() != StateOpen {
							t.Fatal("failed to open circuit for next cycle")
						}

						probeEntered := make(chan struct{})
						probeRelease := make(chan struct{})
						probeDone := make(chan struct{})
						if recovered {
							for range cb.successThreshold {
								_, err := cb.Execute(context.Background(), func() (any, error) { return nil, nil })
								if err != nil {
									t.Fatal(err)
								}
							}
							_, _ = cb.Execute(context.Background(), func() (any, error) { return nil, errors.New("current cycle failure") })
						} else {
							go func() {
								_, _ = cb.Execute(context.Background(), func() (any, error) {
									close(probeEntered)
									<-probeRelease
									return nil, nil
								})
								close(probeDone)
							}()
							<-probeEntered
							t.Cleanup(func() {
								close(probeRelease)
								<-probeDone
							})
						}

						cb.mu.RLock()
						state, failures, successes := cb.state, cb.failures, cb.successes
						lastFailure, calls := cb.lastFailureTime, cb.halfOpenCalls.Load()
						cb.mu.RUnlock()
						if outcome == "cancellation" {
							cancel()
						}
						close(release)
						if transport == "stream" && outcome != "cancellation" {
							if errOutcome != nil {
								upstream <- types.StreamChunk{Error: errOutcome}
							}
							close(upstream)
						}
						gotErr := <-done
						if transport != "stream" || outcome != "cancellation" {
							if !errors.Is(gotErr, errOutcome) {
								t.Errorf("caller error = %v, want %v", gotErr, errOutcome)
							}
						}
						assertUnchangedCycle(t, cb, outcome, state, failures, successes, lastFailure, calls)
					})
				}
			}
		}
	}
}

func assertUnchangedCycle(t *testing.T, cb *CircuitBreaker, outcome string, state CircuitState, failures, successes int, lastFailure time.Time, calls int32) {
	t.Helper()
	cb.mu.RLock()
	defer cb.mu.RUnlock()
	if cb.state != state || cb.failures != failures || cb.successes != successes || cb.lastFailureTime != lastFailure || cb.halfOpenCalls.Load() != calls {
		t.Errorf("late %s changed current cycle: state=%v failures=%d successes=%d calls=%d; want state=%v failures=%d successes=%d calls=%d", outcome, cb.state, cb.failures, cb.successes, cb.halfOpenCalls.Load(), state, failures, successes, calls)
	}
}
