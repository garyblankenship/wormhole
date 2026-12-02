package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
	wmtest "github.com/garyblankenship/wormhole/v4/wormholetest"
)

type deadlineStreamRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
	flushErr  error
	ready     <-chan struct{}
}

func (w *deadlineStreamRecorder) SetWriteDeadline(deadline time.Time) error {
	w.deadlines = append(w.deadlines, deadline)
	return nil
}

func (w *deadlineStreamRecorder) FlushError() error {
	if w.ready != nil {
		<-w.ready
	}
	if w.flushErr != nil {
		return w.flushErr
	}
	w.Flush()
	return nil
}

func TestStreamWriterRefreshesWriteAndFlushDeadlines(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := &deadlineStreamRecorder{ResponseRecorder: httptest.NewRecorder()}
	writer := newStreamResponseWriter(rec, cancel)
	for range 2 {
		if _, err := writer.Write([]byte("data: event\n\n")); err != nil {
			t.Fatal(err)
		}
		if !rec.deadlines[len(rec.deadlines)-1].IsZero() {
			t.Fatal("successful write retained a deadline during model idle time")
		}
		if err := writer.FlushError(); err != nil {
			t.Fatal(err)
		}
		if !rec.deadlines[len(rec.deadlines)-1].IsZero() {
			t.Fatal("successful flush retained a deadline during model idle time")
		}
	}
	writer.clearDeadline()
	if ctx.Err() != nil || len(rec.deadlines) != 9 {
		t.Fatalf("context=%v, deadline calls=%d", ctx.Err(), len(rec.deadlines))
	}
	for i, deadline := range rec.deadlines[:8] {
		if i%2 == 0 && time.Until(deadline) <= 0 {
			t.Fatal("write received an expired deadline")
		}
		if i%2 == 1 && !deadline.IsZero() {
			t.Fatal("successful operation retained its deadline")
		}
	}
	if !rec.deadlines[8].IsZero() {
		t.Fatal("stream retained its deadline after returning")
	}
}

func TestStreamWriterFailedFlushRetainsDeadlineUntilCleanup(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := &deadlineStreamRecorder{ResponseRecorder: httptest.NewRecorder(), flushErr: os.ErrDeadlineExceeded}
	writer := newStreamResponseWriter(rec, cancel)
	if err := writer.FlushError(); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("flush error = %v", err)
	}
	if ctx.Err() != context.Canceled || len(rec.deadlines) != 1 || rec.deadlines[0].IsZero() {
		t.Fatalf("context=%v, deadlines=%v", ctx.Err(), rec.deadlines)
	}
	writer.clearDeadline()
	if !rec.deadlines[len(rec.deadlines)-1].IsZero() {
		t.Fatal("endpoint cleanup retained failed operation deadline")
	}
}

func TestStreamWriterSupportsResponseRecorder(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := httptest.NewRecorder()
	writer := newStreamResponseWriter(rec, cancel)
	if _, err := writer.Write([]byte("data: event\n\n")); err != nil {
		t.Fatal(err)
	}
	if err := writer.FlushError(); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil || !rec.Flushed {
		t.Fatalf("context=%v, flushed=%v", ctx.Err(), rec.Flushed)
	}
}

type stalledStreamWriter struct {
	net.Conn
	header http.Header
}

func (w *stalledStreamWriter) Header() http.Header { return w.header }
func (w *stalledStreamWriter) WriteHeader(int)     {}
func (w *stalledStreamWriter) Flush()              {}

func TestStreamWriterDeadlineUnblocksStalledConnection(t *testing.T) {
	t.Parallel()
	server, client := net.Pipe()
	t.Cleanup(func() {
		_ = server.Close()
		_ = client.Close()
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	writer := newStreamResponseWriter(&stalledStreamWriter{Conn: server, header: make(http.Header)}, cancel)
	writer.timeout = 10 * time.Millisecond
	done := make(chan error, 1)
	go func() {
		_, err := writer.Write([]byte("data: event\n\n"))
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("write error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("stalled connection ignored write deadline")
	}
	if ctx.Err() != context.Canceled {
		t.Fatalf("upstream context = %v", ctx.Err())
	}
}

func TestProxyStreamFlushTimeoutCancelsUpstream(t *testing.T) {
	t.Parallel()
	for _, endpoint := range []string{"/v1/chat/completions", "/v1/responses"} {
		t.Run(endpoint, func(t *testing.T) {
			t.Parallel()
			provider := &remediationStreamProvider{MockProvider: wmtest.NewMockProvider("openai"), source: make(chan types.TextChunk, 1), started: make(chan context.Context, 1)}
			provider.source <- types.TextChunk{Text: "one"}
			p := remediationProxyProvider(provider)
			t.Cleanup(func() { _ = p.wh.Close() })
			ready := make(chan struct{})
			rec := &deadlineStreamRecorder{ResponseRecorder: httptest.NewRecorder(), flushErr: os.ErrDeadlineExceeded, ready: ready}
			done := make(chan struct{})
			go func() {
				p.server.Handler.ServeHTTP(rec, remediationStreamRequest(endpoint))
				close(done)
			}()
			var upstream context.Context
			select {
			case upstream = <-provider.started:
				close(ready)
			case <-time.After(time.Second):
				close(ready)
				t.Fatal("provider did not start")
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("handler retained stream after flush timeout")
			}
			select {
			case <-upstream.Done():
			case <-time.After(time.Second):
				t.Fatal("flush timeout did not cancel upstream")
			}
			if len(rec.deadlines) < 2 || !rec.deadlines[len(rec.deadlines)-1].IsZero() {
				t.Fatal("stream failed to set and clear its deadline")
			}
			if strings.Contains(rec.Body.String(), "[DONE]") || strings.Contains(rec.Body.String(), "response.completed") {
				t.Fatal("stream emitted normal completion after timeout")
			}
		})
	}
}
