package providers

import (
	"crypto/rand"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/garyblankenship/wormhole/v4/config"
	"github.com/garyblankenship/wormhole/v4/types"
)

// retryConfig holds configuration for provider HTTP retries.
type retryConfig struct {
	MaxRetries      int           // Maximum number of retry attempts
	InitialDelay    time.Duration // Initial delay between retries
	MaxDelay        time.Duration // Maximum delay between retries
	BackoffMultiple float64       // Multiplier for exponential backoff
	Jitter          bool          // Add random jitter to prevent thundering herd
	// ReplayNonIdempotentTransportErrors is enabled only by an explicit retry
	// budget. A transport failure cannot establish whether a POST was processed.
	ReplayNonIdempotentTransportErrors bool
}

func defaultRetryConfig() retryConfig {
	explicitRetryBudget, explicitRetryBudgetErr := strconv.Atoi(os.Getenv("WORMHOLE_MAX_RETRIES"))
	return retryConfig{
		MaxRetries:                         config.GetDefaultMaxRetries(),
		InitialDelay:                       config.GetDefaultInitialDelay(),
		MaxDelay:                           config.GetDefaultMaxDelay(),
		BackoffMultiple:                    config.DefaultBackoffMultiple,
		Jitter:                             config.DefaultJitterEnabled,
		ReplayNonIdempotentTransportErrors: explicitRetryBudgetErr == nil && explicitRetryBudget >= 0,
	}
}

// maxErrorBodyBytes bounds how much of a provider error body we retain for
// downstream classification (error bodies are small; this is a safety cap).
const maxErrorBodyBytes = 64 << 10

type retryableError struct {
	Err         error
	StatusCode  int
	ShouldRetry bool
	RetryAfter  time.Duration // From Retry-After header
	Headers     http.Header
	Body        []byte // Bounded copy of the error response body, for downstream classification
}

func (e *retryableError) Error() string {
	return fmt.Sprintf("retryable error (status: %d, should_retry: %t): %v", e.StatusCode, e.ShouldRetry, e.Err)
}

// Unwrap returns the underlying error for error unwrapping
func (e *retryableError) Unwrap() error {
	return e.Err
}

// statusOverloaded is Anthropic's 529 overloaded_error — a transient
// "server overloaded" signal with no stdlib http.Status* constant.
const statusOverloaded = 529

func isRetryableStatusCode(statusCode int) bool {
	switch statusCode {
	case http.StatusRequestTimeout, // 408 - Request timeout
		http.StatusTooManyRequests,     // 429 - Rate limited
		http.StatusInternalServerError, // 500 - Internal server error
		http.StatusBadGateway,          // 502 - Bad gateway
		http.StatusServiceUnavailable,  // 503 - Service unavailable
		http.StatusGatewayTimeout,      // 504 - Gateway timeout
		statusOverloaded:               // 529 - Anthropic overloaded_error
		return true
	default:
		return false
	}
}

type retryableHTTPClient struct {
	Client        HTTPClient
	Config        retryConfig
	OnHTTPAttempt func(types.HTTPAttemptEvent)
	// OnRetry, if non-nil, is invoked on the cloned request before a retry
	// attempt (attempt >= 1). retryErr describes the previous failed attempt
	// and previousRequest is the exact request that produced it.
	OnRetry func(reqClone *http.Request, attempt int, retryErr *retryableError, previousRequest *http.Request)
}

func newRetryableHTTPClient(client HTTPClient, config retryConfig) *retryableHTTPClient {
	if client == nil {
		// Default to no timeout - let context timeouts handle this
		client = &http.Client{}
	}

	return &retryableHTTPClient{
		Client: client,
		Config: config,
	}
}

// Do executes an HTTP request with retry logic
func (r *retryableHTTPClient) Do(req *http.Request) (*http.Response, error) {
	var lastErr error
	var lastRetryErr *retryableError
	var previousRequest *http.Request

	for attempt := 0; attempt <= r.Config.MaxRetries; attempt++ {
		requestForAttempt := req
		if attempt > 0 {
			requestForAttempt = req.Clone(req.Context())
			if req.Body != nil {
				if req.GetBody == nil {
					return nil, fmt.Errorf("request body is not replayable for retry attempt %d", attempt+1)
				}
				body, err := req.GetBody()
				if err != nil {
					return nil, fmt.Errorf("recreate request body: %w", err)
				}
				requestForAttempt.Body = body
			}

			// Rotate credentials on retries (e.g. next API key after a 429).
			if r.OnRetry != nil {
				r.OnRetry(requestForAttempt, attempt, lastRetryErr, previousRequest)
			}
		}

		// Cancellation between retries (or before the first attempt) must not
		// emit a start event or issue another underlying request.
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
		resp, err := r.observeHTTPAttempt(requestForAttempt, attempt)
		previousRequest = requestForAttempt
		if err != nil && !r.Config.ReplayNonIdempotentTransportErrors && !idempotentHTTPMethod(req.Method) {
			return resp, err
		}

		// If no error and successful status, return immediately
		if err == nil && !isRetryableStatusCode(resp.StatusCode) {
			return resp, nil
		}

		// If MaxRetries is 0, return immediately regardless of status
		// This allows the caller to handle HTTP error responses directly
		if r.Config.MaxRetries == 0 {
			return resp, err
		}

		// Handle different error scenarios
		if err != nil {
			lastRetryErr = &retryableError{
				Err:         err,
				ShouldRetry: true, // Network errors are generally retryable
			}
		} else {
			// HTTP error response
			retryAfter := types.ParseRetryAfterHeader(resp.Header, time.Now())
			// Capture a bounded copy of the error body before closing it, so the
			// provider's structured error (e.g. insufficient_quota) survives to the
			// final surfaced error even after retries are exhausted.
			body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
			lastRetryErr = &retryableError{
				Err:         fmt.Errorf("HTTP %d", resp.StatusCode),
				StatusCode:  resp.StatusCode,
				ShouldRetry: !isPermanentQuotaError(body),
				RetryAfter:  retryAfter,
				Body:        body,
				Headers:     resp.Header.Clone(),
			}
			if err := resp.Body.Close(); err != nil {
				log.Printf("warning: failed to close response body: %v", err)
			}
		}
		lastErr = lastRetryErr

		// Don't retry if this is not a retryable error
		if lastRetryErr != nil && !lastRetryErr.ShouldRetry {
			return nil, lastErr
		}

		// Don't wait after the last attempt
		if attempt == r.Config.MaxRetries {
			break
		}

		// Calculate delay for next attempt
		delay := r.calculateDelay(attempt, lastRetryErr.RetryAfter)
		if lastRetryErr.RetryAfter > 0 {
			if delay > r.Config.MaxDelay {
				return nil, lastErr
			}
			if deadline, ok := req.Context().Deadline(); ok && delay >= time.Until(deadline) {
				return nil, lastErr
			}
		}

		// Wait before retry, respecting context cancellation
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-time.After(delay):
			// Continue to next attempt
		}
	}

	return nil, fmt.Errorf("max retries (%d) exceeded: %w", r.Config.MaxRetries, lastErr)
}

func idempotentHTTPMethod(method string) bool {
	switch method {
	case "", http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace, http.MethodPut, http.MethodDelete:
		return true
	default:
		return false
	}
}

// calculateDelay computes the delay before the next retry attempt
func (r *retryableHTTPClient) calculateDelay(attempt int, retryAfter time.Duration) time.Duration {
	// If server specified Retry-After, respect it
	if retryAfter > 0 {
		return retryAfter
	}

	jitter := 0.0
	if r.Config.Jitter {
		jitter = secureRandomFloat()
	}
	return r.backoffDelay(attempt, jitter)
}

// backoffDelay clamps deterministic backoff before applying ±20% jitter.
// A negative sample therefore remains effective on the first retry and after
// exponential backoff reaches its cap. The resulting wait stays positive and
// never exceeds MaxDelay.
func (r *retryableHTTPClient) backoffDelay(attempt int, jitter float64) time.Duration {
	maximum := max(float64(time.Nanosecond), float64(r.Config.MaxDelay))
	initial := max(float64(time.Nanosecond), float64(r.Config.InitialDelay))
	delay := initial * math.Pow(r.Config.BackoffMultiple, float64(attempt))
	delay = min(max(delay, initial), maximum)
	if r.Config.Jitter {
		delay += delay * 0.2 * jitter
	}
	delay = min(max(delay, float64(time.Nanosecond)), maximum)
	if delay >= maximum {
		return max(time.Nanosecond, r.Config.MaxDelay)
	}
	return time.Duration(delay)
}

// secureRandomFloat returns a cryptographically secure random float between -1 and 1
func secureRandomFloat() float64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0
	}
	// Keep the top 53 bits so conversion to float64 is exact, then scale the
	// result from [0, 1) to [-1, 1).
	const denominator = float64(uint64(1) << 53)
	n := uint64(b[0])<<56 | uint64(b[1])<<48 | uint64(b[2])<<40 | uint64(b[3])<<32 |
		uint64(b[4])<<24 | uint64(b[5])<<16 | uint64(b[6])<<8 | uint64(b[7])
	return (float64(n>>11)/denominator)*2 - 1
}
