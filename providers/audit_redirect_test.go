package providers

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuditProviderRedirectRejectsCredentialForwarding(t *testing.T) {
	t.Parallel()
	var received atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
	}))
	t.Cleanup(destination.Close)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(source.Close)
	cache := NewTransportCache()
	clients := []*http.Client{
		NewSecureHTTPClient(time.Second, nil, nil, source.URL),
		cache.newSecureHTTPClient(time.Second, nil, nil, source.URL),
		cache.newSecureHTTPClient(time.Second, nil, nil, source.URL),
	}
	for _, client := range clients {
		req, err := http.NewRequest(http.MethodPost, source.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("x-api-key", "test-secret")
		resp, err := client.Do(req)
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if err == nil {
			t.Fatal("redirect unexpectedly succeeded")
		}
	}
	if received.Load() != 0 {
		t.Fatal("credential destination was contacted")
	}
}
