package providers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/garyblankenship/wormhole/v4/config"
	"github.com/garyblankenship/wormhole/v4/types"
)

func TestApprovedRetryQuotaAndHints(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		code          string
		hint          string
		wantAttempts  int
		wantError     bool
		wantRetryable bool
		deadline      time.Duration
	}{
		{name: "permanent quota", code: "insufficient_quota", hint: "60", wantAttempts: 1, wantError: true},
		{name: "transient exhaustion recovers", code: "rate_limit_exceeded", wantAttempts: 2},
		{name: "hint exceeds cap", code: "rate_limit_exceeded", hint: "60", wantAttempts: 1, wantError: true, wantRetryable: true},
		{name: "hint exceeds deadline", code: "rate_limit_exceeded", hint: "1", deadline: 500 * time.Millisecond, wantAttempts: 1, wantError: true, wantRetryable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body, err := json.Marshal(map[string]any{"error": map[string]any{"code": tc.code, "message": "Resource quota exhausted temporarily"}})
			if err != nil {
				t.Fatal(err)
			}
			attempts := 0
			client := replaySafetyHTTPClient(func(req *http.Request) (*http.Response, error) {
				attempts++
				status, payload := http.StatusTooManyRequests, string(body)
				if attempts > 1 {
					status, payload = http.StatusOK, "{}"
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": []string{tc.hint}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
			})
			budget, delay, cap := 3, time.Nanosecond, time.Millisecond
			if tc.deadline > 0 {
				cap = 2 * time.Second
			}
			wrapper := NewHTTPClientWrapper("policy", types.ProviderConfig{APIKeys: []string{"key-one", "key-two"}, MaxRetries: &budget, RetryDelay: &delay, RetryMaxDelay: &cap}, nil, &BearerAuthStrategy{}, client)
			t.Cleanup(func() { _ = wrapper.Close() })
			ctx := t.Context()
			if tc.deadline > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.deadline)
				t.Cleanup(cancel)
			}
			err = wrapper.DoRequest(ctx, http.MethodPost, "https://provider.example/generate", nil, nil)
			if attempts != tc.wantAttempts {
				t.Fatalf("attempts = %d, want %d", attempts, tc.wantAttempts)
			}
			if !tc.wantError {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var providerErr *types.WormholeError
			if !errors.As(err, &providerErr) {
				t.Fatalf("error = %v, want typed provider error", err)
			}
			if providerErr.Provider != "policy" || providerErr.StatusCode != 429 || providerErr.Retryable != tc.wantRetryable || !strings.Contains(providerErr.Details, tc.code) {
				t.Fatalf("provider error = %+v", providerErr)
			}
			if tc.hint == "60" && providerErr.RetryAfter != time.Minute {
				t.Fatalf("retry hint = %v", providerErr.RetryAfter)
			}
		})
	}
}

func TestApprovedRetryCancellationDuringAllowedWait(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		attempts := 0
		client := replaySafetyHTTPClient(func(req *http.Request) (*http.Response, error) {
			attempts++
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": []string{"1"}}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		})
		budget, cap := 3, 2*time.Second
		wrapper := NewHTTPClientWrapper("policy", types.ProviderConfig{MaxRetries: &budget, RetryMaxDelay: &cap}, nil, &NoAuthStrategy{}, client)
		t.Cleanup(func() { _ = wrapper.Close() })
		result := make(chan error, 1)
		// This goroutine exits after the canceled request returns.
		go func() {
			result <- wrapper.DoRequest(ctx, http.MethodPost, "https://provider.example/generate", nil, nil)
		}()
		synctest.Wait()
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
		if attempts != 1 {
			t.Fatalf("attempts = %d", attempts)
		}
	})
}

// This test changes the process environment and runs serially.
func TestApprovedRetryEnvironmentPrecedence(t *testing.T) {
	for _, env := range []string{"", "5"} {
		t.Run("environment_"+env, func(t *testing.T) {
			t.Setenv("WORMHOLE_MAX_RETRIES", env)
			for _, budget := range []int{-1, 0, 3} {
				cfg := types.ProviderConfig{}
				if budget >= 0 {
					cfg.MaxRetries = &budget
				}
				wrapper := NewHTTPClientWrapper("policy", cfg, nil, &NoAuthStrategy{}, nil)
				t.Cleanup(func() { _ = wrapper.Close() })
				want := budget
				if budget < 0 {
					want = config.FallbackMaxRetries
					if env == "5" {
						want = 5
					}
				}
				if wrapper.retryClient.Config.MaxRetries != want {
					t.Fatalf("budget %d, environment %q: got %d, want %d", budget, env, wrapper.retryClient.Config.MaxRetries, want)
				}
			}
		})
	}
}
