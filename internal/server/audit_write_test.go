package server

import (
	"net/http/httptest"
	"testing"
	"time"
)

type auditDeadlineWriter struct {
	*httptest.ResponseRecorder
	deadline             time.Time
	deadlineBeforeHeader bool
}

func (w *auditDeadlineWriter) SetWriteDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}
func (w *auditDeadlineWriter) WriteHeader(status int) {
	w.deadlineBeforeHeader = !w.deadline.IsZero()
	w.ResponseRecorder.WriteHeader(status)
}
func TestAuditJSONWriteSetsDeadlineBeforeHeader(t *testing.T) {
	t.Parallel()
	w := &auditDeadlineWriter{ResponseRecorder: httptest.NewRecorder()}
	writeJSON(w, 200, map[string]string{"status": "ok"})
	if !w.deadlineBeforeHeader || w.Code != 200 {
		t.Fatal("response was written without a deadline")
	}
}
