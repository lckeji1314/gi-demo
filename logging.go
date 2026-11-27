package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var errorLogKeywords = []string{
	"panic",
	"fatal",
	"error",
	"failed",
	"failure",
	"fail:",
	"timeout",
	"deadline exceeded",
	"refused",
	"denied",
	"forbidden",
	"unauthorized",
	"invalid",
	"cannot",
	"can't",
	"could not",
	"no such host",
	"connection reset",
	"connection refused",
	"broken pipe",
	"server has gone away",
	"bad connection",
	"invalid connection",
	"too many connections",
	"dial tcp",
	"listen:",
	"eof",
	"err=",
	"err:",
	"\u9519\u8bef",       // error
	"\u5931\u8d25",       // failed
	"\u5f02\u5e38",       // exception
	"\u8b66\u544a",       // warning
	"\u8d85\u65f6",       // timeout
	"\u62d2\u7edd",       // refused
	"\u65e0\u6548",       // invalid
	"\u65e0\u6cd5",       // cannot
	"\u4e0d\u80fd",       // cannot
	"\u5fc5\u987b",       // must
	"\u672a\u627e\u5230", // not found
	"\u4e0d\u5b58\u5728", // does not exist
	"\u65ad\u5f00",       // disconnected
	"\u4e2d\u65ad",       // interrupted
	"\u5d29\u6e83",       // crashed
	"\u9650\u6d41",       // rate limited
	"\u9501\u5b9a",       // locked
}

type classifiedLogWriter struct {
	mu     sync.Mutex
	stdout io.Writer
	stderr io.Writer
}

func initRuntimeLogging() {
	log.SetOutput(&classifiedLogWriter{
		stdout: os.Stdout,
		stderr: os.Stderr,
	})
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	zap.ReplaceGlobals(newRuntimeZapLogger())
}

func syncRuntimeLogging() {
	_ = zap.L().Sync()
}

func (w *classifiedLogWriter) Write(p []byte) (int, error) {
	target := w.stdout
	if shouldWriteErrorLog(p) {
		target = w.stderr
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	n, err := target.Write(p)
	if err != nil {
		return n, err
	}
	if n != len(p) {
		return n, io.ErrShortWrite
	}
	return len(p), nil
}

func shouldWriteErrorLog(p []byte) bool {
	line := strings.ToLower(string(p))
	for _, keyword := range errorLogKeywords {
		if strings.Contains(line, keyword) {
			return true
		}
	}
	return false
}

func newRuntimeZapLogger() *zap.Logger {
	encoderConfig := zap.NewProductionEncoderConfig()
	encoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	encoderConfig.EncodeLevel = zapcore.CapitalLevelEncoder
	encoderConfig.EncodeCaller = zapcore.ShortCallerEncoder

	encoder := zapcore.NewConsoleEncoder(encoderConfig)
	stdoutCore := zapcore.NewCore(
		encoder,
		zapcore.Lock(os.Stdout),
		zap.LevelEnablerFunc(func(level zapcore.Level) bool {
			return level < zapcore.WarnLevel
		}),
	)
	stderrCore := zapcore.NewCore(
		encoder,
		zapcore.Lock(os.Stderr),
		zap.LevelEnablerFunc(func(level zapcore.Level) bool {
			return level >= zapcore.WarnLevel
		}),
	)

	return zap.New(zapcore.NewTee(stdoutCore, stderrCore), zap.AddCaller())
}

type observedRoundTripper struct {
	next http.RoundTripper
}

const upstreamErrorLogInterval = 24 * time.Hour

type repeatedLogState struct {
	last       time.Time
	suppressed uint64
}

type repeatedLogLimiter struct {
	mu       sync.Mutex
	interval time.Duration
	entries  map[string]repeatedLogState
}

var upstreamErrorLogs = newRepeatedLogLimiter(upstreamErrorLogInterval)

func newRepeatedLogLimiter(interval time.Duration) *repeatedLogLimiter {
	return &repeatedLogLimiter{
		interval: interval,
		entries:  make(map[string]repeatedLogState),
	}
}

func (l *repeatedLogLimiter) allow(key string, now time.Time) (bool, uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()

	state, exists := l.entries[key]
	if exists && now.Sub(state.last) < l.interval {
		state.suppressed++
		l.entries[key] = state
		return false, 0
	}

	suppressed := state.suppressed
	l.entries[key] = repeatedLogState{last: now}
	if len(l.entries) > 1024 {
		cutoff := now.Add(-10 * l.interval)
		for entryKey, entry := range l.entries {
			if entry.last.Before(cutoff) {
				delete(l.entries, entryKey)
			}
		}
	}
	return true, suppressed
}

func logRateLimitedUpstreamError(key, format string, args ...interface{}) {
	allowed, suppressed := upstreamErrorLogs.allow(key, time.Now())
	if !allowed {
		return
	}
	if suppressed > 0 {
		format += " suppressed=%d"
		args = append(args, suppressed)
	}
	log.Printf(format, args...)
}

func (t *observedRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	next := t.next
	if next == nil {
		next = http.DefaultTransport
	}

	resp, err := next.RoundTrip(req)
	method := requestMethod(req)
	requestURL := safeRequestURL(req)
	if err != nil {
		if upstreamDiagnosticsFrom(req.Context()) != nil {
			logUpstreamFailure(req.Context(), upstreamOperation(req), err, "")
			return resp, err
		}
		// A caller closing the request is expected and should not look like an outage.
		if !errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			key := "transport\x00" + method + "\x00" + requestURL + "\x00" + upstreamTransportErrorKind(err)
			logRateLimitedUpstreamError(key, "[UPSTREAM ERROR] method=%s url=%s err=%v", method, requestURL, err)
		}
		return resp, err
	}
	if resp != nil && shouldLogUpstreamStatus(resp.StatusCode) && upstreamDiagnosticsFrom(req.Context()) == nil {
		key := "status\x00" + method + "\x00" + requestURL + "\x00" + strconv.Itoa(resp.StatusCode)
		logRateLimitedUpstreamError(key, "[UPSTREAM ERROR] method=%s url=%s status=%d", method, requestURL, resp.StatusCode)
	}
	return resp, nil
}

func upstreamTransportErrorKind(err error) string {
	text := strings.ToLower(err.Error())
	for _, kind := range []string{
		"tls: handshake failure",
		"no such host",
		"server misbehaving",
		"deadline exceeded",
		"timeout",
		"connection refused",
		"connection reset",
		"broken pipe",
		"eof",
	} {
		if strings.Contains(text, kind) {
			return kind
		}
	}
	return text
}

func shouldLogUpstreamStatus(status int) bool {
	switch status {
	case http.StatusUnauthorized,
		http.StatusForbidden,
		http.StatusProxyAuthRequired,
		http.StatusNotFound,
		http.StatusRequestTimeout,
		http.StatusTooManyRequests:
		return true
	default:
		return status >= http.StatusInternalServerError
	}
}

func requestMethod(req *http.Request) string {
	if req == nil {
		return ""
	}
	return req.Method
}

func safeRequestURL(req *http.Request) string {
	if req == nil || req.URL == nil {
		return ""
	}
	u := *req.URL
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}
