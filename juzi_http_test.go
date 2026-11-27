package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type jzDeadlineWriter struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *jzDeadlineWriter) SetWriteDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}

func TestJuziSlowRequestHasBoundedWriteDeadline(t *testing.T) {
	w := &jzDeadlineWriter{ResponseRecorder: httptest.NewRecorder()}
	started := time.Now()
	handler := smartCompressionMiddleware(jzRequestDeadline(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})))
	req := httptest.NewRequest(http.MethodPost, "/api/juzi/order/add", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	handler.ServeHTTP(&statusLoggingResponseWriter{ResponseWriter: w}, req)
	if w.Code != http.StatusAccepted || w.deadline.Before(started.Add(150*time.Second)) || w.deadline.After(started.Add(160*time.Second)) {
		t.Fatalf("invalid request deadline or handler result: %v %d", w.deadline, w.Code)
	}
}
