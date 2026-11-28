package main

import (
	"bufio"
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"time"
)

type statusLoggingResponseWriter struct {
	http.ResponseWriter
	status        int
	bytes         int
	errorCategory string
	errorCaller   string
	errorDetail   string
	diagnostics   *upstreamDiagnostics
	upstreamReply bool
}

func (w *statusLoggingResponseWriter) recordUpstreamError(err error) {
	w.upstreamReply = true
	if w.diagnostics != nil {
		w.diagnostics.recordError(err)
	}
}

func (w *statusLoggingResponseWriter) recordResponseError(category, caller, detail string) {
	if w.errorDetail != "" {
		return
	}
	w.errorCategory = category
	w.errorCaller = caller
	w.errorDetail = detail
}

func (w *statusLoggingResponseWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusLoggingResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += n
	return n, err
}

func (w *statusLoggingResponseWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *statusLoggingResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return hijacker.Hijack()
}

func (w *statusLoggingResponseWriter) Push(target string, opts *http.PushOptions) error {
	pusher, ok := w.ResponseWriter.(http.Pusher)
	if !ok {
		return http.ErrNotSupported
	}
	return pusher.Push(target, opts)
}

func (w *statusLoggingResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if readerFrom, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		n, err := readerFrom.ReadFrom(r)
		w.bytes += int(n)
		return n, err
	}
	n, err := io.Copy(w.ResponseWriter, r)
	w.bytes += int(n)
	return n, err
}

func (w *statusLoggingResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func requestErrorLoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		diagnostics := &upstreamDiagnostics{}
		lrw := &statusLoggingResponseWriter{ResponseWriter: w, diagnostics: diagnostics}
		ctx := context.WithValue(r.Context(), upstreamDiagnosticsKey{}, diagnostics)
		ctx = context.WithValue(ctx, requestLogContextKey{}, requestLogContext{
			Method: r.Method,
			Path:   safeRequestURL(r),
			Remote: getClientIP(r),
		})
		defer diagnostics.flush()
		next.ServeHTTP(lrw, r.WithContext(ctx))
		upstreamLogged := diagnostics.flush()
		if (!upstreamLogged || (lrw.errorDetail != "" && !lrw.upstreamReply)) && (lrw.errorDetail != "" || lrw.status >= http.StatusInternalServerError) {
			category := lrw.errorCategory
			if category == "" {
				category = "HTTP ERROR"
			}
			log.Printf("[%s] method=%s path=%s status=%d bytes=%d duration=%s remote=%s ua=%q caller=%s detail=%q",
				category,
				r.Method,
				safeRequestURL(r),
				lrw.status,
				lrw.bytes,
				time.Since(start),
				getClientIP(r),
				r.UserAgent(),
				lrw.errorCaller,
				lrw.errorDetail,
			)
		}
	})
}
