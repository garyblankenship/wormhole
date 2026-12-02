package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

const streamWriteTimeout = 30 * time.Second

// streamResponseWriter bounds each write and flush independently so an active
// stream can run indefinitely while a stalled downstream releases upstream work.
type streamResponseWriter struct {
	http.ResponseWriter
	controller *http.ResponseController
	cancel     context.CancelFunc
	timeout    time.Duration
	err        error
}

func newStreamResponseWriter(w http.ResponseWriter, cancel context.CancelFunc) *streamResponseWriter {
	return &streamResponseWriter{ResponseWriter: w, controller: http.NewResponseController(w), cancel: cancel, timeout: streamWriteTimeout}
}

func (w *streamResponseWriter) prepare() error {
	if w.err != nil {
		return w.err
	}
	return w.setDeadline(time.Now().Add(w.timeout))
}

func (w *streamResponseWriter) setDeadline(deadline time.Time) error {
	err := w.controller.SetWriteDeadline(deadline)
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return w.fail(err)
}

func (w *streamResponseWriter) fail(err error) error {
	if err != nil && w.err == nil {
		w.err = err
		w.cancel()
	}
	return err
}

func (w *streamResponseWriter) finishOperation(err error) error {
	if err != nil {
		return w.fail(err)
	}
	// HTTP/2 deadlines also cover idle time. A model can pause between chunks
	// longer than the downstream write timeout without stalling a write.
	return w.setDeadline(time.Time{})
}

func (w *streamResponseWriter) Write(data []byte) (int, error) {
	if err := w.prepare(); err != nil {
		return 0, err
	}
	n, err := w.ResponseWriter.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	return n, w.finishOperation(err)
}

func (w *streamResponseWriter) FlushError() error {
	if err := w.prepare(); err != nil {
		return err
	}
	return w.finishOperation(w.controller.Flush())
}

func (w *streamResponseWriter) Flush() { _ = w.FlushError() }

func (w *streamResponseWriter) clearDeadline() {
	// A subsequent request on this connection owns its own deadline.
	_ = w.controller.SetWriteDeadline(time.Time{})
}
