package providers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
)

type replaySafetyHTTPClient func(*http.Request) (*http.Response, error)

func (f replaySafetyHTTPClient) Do(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestAuditDefaultPOSTTransportFailureStopsEveryRequestPath(t *testing.T) {
	for _, env := range []string{"", "invalid", "-1"} {
		t.Run("retry_env_"+env, func(t *testing.T) {
			t.Setenv("WORMHOLE_MAX_RETRIES", env)
			for _, path := range []string{"json", "stream", "raw"} {
				t.Run(path, func(t *testing.T) {
					attempts := 0
					transportErr := errors.New("response lost after request delivery")
					client := replaySafetyHTTPClient(func(req *http.Request) (*http.Response, error) {
						attempts++
						if req.Body != nil {
							_, _ = io.Copy(io.Discard, req.Body)
							_ = req.Body.Close()
						}
						return nil, transportErr
					})
					wrapper := NewHTTPClientWrapper("test", types.ProviderConfig{}, nil, &NoAuthStrategy{}, client)
					t.Cleanup(func() { _ = wrapper.Close() })
					var err error
					switch path {
					case "json":
						err = wrapper.DoRequest(context.Background(), http.MethodPost, "https://provider.example/generate", map[string]any{"prompt": "hello"}, nil)
					case "stream":
						_, err = wrapper.StreamRequest(context.Background(), http.MethodPost, "https://provider.example/generate", map[string]any{"prompt": "hello"})
					case "raw":
						_, err = wrapper.DoRawRequest(context.Background(), http.MethodPost, "https://provider.example/generate", "application/octet-stream", []byte("audio"))
					}
					if err == nil || attempts != 1 {
						t.Fatalf("error = %v, attempts = %d, want error and one attempt", err, attempts)
					}
				})
			}
		})
	}
}

func TestAuditTransportReplayPreservesExplicitBudgetsAndHTTPResponses(t *testing.T) {
	for _, mode := range []string{"provider", "environment", "get", "http_status"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("WORMHOLE_MAX_RETRIES", "")
			cfg := types.ProviderConfig{}
			oneRetry := 1
			shortDelay := time.Nanosecond
			cfg.RetryDelay, cfg.RetryMaxDelay = &shortDelay, &shortDelay
			if mode == "provider" {
				cfg.MaxRetries = &oneRetry
			}
			if mode == "environment" {
				t.Setenv("WORMHOLE_MAX_RETRIES", "1")
			}
			attempts := 0
			client := replaySafetyHTTPClient(func(req *http.Request) (*http.Response, error) {
				attempts++
				if req.Body != nil {
					_, _ = io.Copy(io.Discard, req.Body)
					_ = req.Body.Close()
				}
				status := http.StatusOK
				if attempts == 1 {
					if mode != "http_status" {
						return nil, errors.New("response lost after request delivery")
					}
					status = http.StatusServiceUnavailable
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"text":"ok"}`)), Request: req}, nil
			})
			wrapper := NewHTTPClientWrapper("test", cfg, nil, &NoAuthStrategy{}, client)
			t.Cleanup(func() { _ = wrapper.Close() })
			method := http.MethodPost
			if mode == "get" {
				method = http.MethodGet
			}
			var result struct{ Text string }
			err := wrapper.DoRequest(context.Background(), method, "https://provider.example/generate", map[string]any{"prompt": "hello"}, &result)
			if err != nil || attempts != 2 || result.Text != "ok" {
				t.Fatalf("error = %v, attempts = %d, result = %#v", err, attempts, result)
			}
		})
	}
}
