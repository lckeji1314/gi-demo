package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/tidwall/gjson"
)

type upstreamDiagnosticsKey struct{}

type upstreamObservation struct {
	Operation string
	Status    int
	Message   string
	Code      string
	Detail    string
}

type upstreamDiagnostics struct {
	mu           sync.Mutex
	observations []upstreamObservation
	failures     []upstreamObservation
	flushed      int
	closed       bool
}

func withUpstreamDiagnostics(ctx context.Context) (context.Context, func()) {
	if upstreamDiagnosticsFrom(ctx) != nil {
		return ctx, func() {}
	}
	d := &upstreamDiagnostics{}
	return context.WithValue(ctx, upstreamDiagnosticsKey{}, d), func() { d.flush() }
}

func upstreamDiagnosticsFrom(ctx context.Context) *upstreamDiagnostics {
	if ctx == nil {
		return nil
	}
	d, _ := ctx.Value(upstreamDiagnosticsKey{}).(*upstreamDiagnostics)
	return d
}

func upstreamLastMessage(ctx context.Context, fallback string) string {
	d := upstreamDiagnosticsFrom(ctx)
	if d == nil {
		return fallback
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if n := len(d.observations); n > 0 {
		return firstNonEmpty(d.observations[n-1].Message, fallback)
	}
	if n := len(d.failures); n > 0 {
		failure := d.failures[n-1]
		if failure.Message != "" {
			return failure.Message
		}
		if isUpstreamNetworkError(errors.New(failure.Detail)) {
			return upstreamNetworkMessage(nil, failure.Detail)
		}
	}
	return fallback
}

func upstreamOperation(req *http.Request) string {
	if req == nil || req.URL == nil {
		return "upstream"
	}
	operation := req.Method + " " + safeRequestURL(req)
	// Keep action identity, never credentials from the query string.
	if action := req.URL.Query().Get("act"); action != "" {
		operation += "?act=" + url.QueryEscape(action)
	}
	return operation
}

// Observation records response metadata only. Binary files and SSE are not
// classified as invalid JSON, and no business success condition is evaluated.
func observeUpstreamResponse(ctx context.Context, operation string, status int, raw string) {
	operation = safeUpstreamOperation(operation)
	d := upstreamDiagnosticsFrom(ctx)
	if d == nil {
		return
	}
	observation := upstreamObservation{Operation: operation, Status: status, Message: upstreamMessageFromRawOptional(raw)}
	if gjson.Valid(raw) {
		observation.Code = gjson.Get(raw, "code").String()
	}
	d.mu.Lock()
	d.observations = append(d.observations, observation)
	d.mu.Unlock()
}

func logUpstreamError(ctx context.Context, operation string, err error, raw string) {
	logUpstreamFailure(ctx, operation, err, raw)
}

func logUpstreamFailure(ctx context.Context, operation string, err error, raw string) {
	if err == nil && raw == "" {
		return
	}
	if upstreamTransportCause(err) != nil || isUpstreamNetworkError(err) {
		// Authentication failures may be returned through a different business
		// operation; retain the identity of the request that actually failed.
		if origin := upstreamDiagnosticURL.FindString(upstreamDiagnostic(err)); origin != "" {
			operation = origin
		}
	}
	operation = safeUpstreamOperation(operation)
	o := upstreamObservation{Operation: operation, Message: upstreamMessageFromRawOptional(raw), Detail: redactUpstreamDiagnostic(upstreamDiagnostic(err))}
	if gjson.Valid(raw) {
		o.Code = gjson.Get(raw, "code").String()
	}
	if d := upstreamDiagnosticsFrom(ctx); d != nil {
		d.mu.Lock()
		d.addFailure(o)
		d.mu.Unlock()
		return
	}
	logRateLimitedUpstreamError(operation+"\x00"+o.Detail+"\x00"+o.Message, "[UPSTREAM ERROR] operation=%q code=%q message=%q detail=%q", operation, o.Code, redactUpstreamDiagnostic(o.Message), o.Detail)
}

func safeUpstreamOperation(operation string) string {
	return upstreamDiagnosticURL.ReplaceAllStringFunc(operation, func(value string) string {
		parsed, err := url.Parse(value)
		if err != nil {
			return "[URL]"
		}
		action := parsed.Query().Get("act")
		parsed.User, parsed.RawQuery, parsed.Fragment = nil, "", ""
		if action != "" {
			parsed.RawQuery = url.Values{"act": {action}}.Encode()
		}
		return parsed.String()
	})
}

func (d *upstreamDiagnostics) addFailure(o upstreamObservation) {
	// Enrich an existing transport observation instead of printing it again at
	// the adapter, handler and response layers.
	for i := len(d.failures) - 1; i >= 0; i-- {
		old := &d.failures[i]
		if sameUpstreamOperation(old.Operation, o.Operation) && ((old.Message != "" && old.Message == o.Message) || (old.Detail != "" && (old.Detail == o.Detail || strings.Contains(o.Detail, old.Detail) || strings.Contains(old.Detail, o.Detail)))) {
			if old.Message == "" {
				old.Message = o.Message
			}
			if old.Code == "" {
				old.Code = o.Code
			}
			if old.Status == 0 {
				old.Status = o.Status
			}
			return
		}
	}
	d.failures = append(d.failures, o)
	if d.closed {
		d.writePending()
	}
}

func sameUpstreamOperation(a, b string) bool {
	if a == b || a == "upstream" || b == "upstream" {
		return true
	}
	host := func(value string) string {
		value = upstreamDiagnosticURL.FindString(value)
		parsed, _ := url.Parse(value)
		if parsed == nil {
			return ""
		}
		return parsed.Host
	}
	if left, right := host(a), host(b); left != "" && right != "" && left != right {
		return false
	}
	identity := func(value string) string {
		if index := strings.Index(value, "http://"); index >= 0 {
			value = value[index:]
		}
		if index := strings.Index(value, "https://"); index >= 0 {
			value = value[index:]
		}
		if index := strings.Index(value, " "); index >= 0 {
			value = value[index+1:]
		}
		parsed, err := url.Parse(value)
		if err == nil {
			if action := parsed.Query().Get("act"); action != "" {
				return action
			}
			value = parsed.Path
		}
		value = strings.Trim(value, "/")
		if index := strings.LastIndex(value, "/"); index >= 0 {
			value = value[index+1:]
		}
		if index := strings.LastIndex(value, "."); index >= 0 && !strings.HasSuffix(value, ".php") {
			value = value[index+1:]
		}
		return value
	}
	return identity(a) != "" && identity(a) == identity(b)
}

func (d *upstreamDiagnostics) recordError(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	o := upstreamObservation{Operation: "upstream", Detail: redactUpstreamDiagnostic(upstreamDiagnostic(err))}
	if n := len(d.observations); n > 0 {
		last := d.observations[n-1]
		o.Operation, o.Status, o.Message, o.Code = last.Operation, last.Status, last.Message, last.Code
	}
	var apiErr *upstreamAPIError
	if errors.As(err, &apiErr) && apiErr != nil {
		if msg := upstreamMessageFromRawOptional(apiErr.Raw); msg != "" {
			o.Message = msg
		}
	}
	// A handler may choose a different fallback for the same HTTP response.
	// Keep the original transport/parse diagnostic rather than logging that
	// display text as a second failure.
	if o.Status != 0 {
		for i := len(d.failures) - 1; i >= 0; i-- {
			old := &d.failures[i]
			if sameUpstreamOperation(old.Operation, o.Operation) && (old.Status == 0 || old.Status == o.Status) {
				old.Status = o.Status
				if old.Message == "" {
					old.Message = o.Message
				}
				if old.Code == "" {
					old.Code = o.Code
				}
				return
			}
		}
	}
	if len(d.observations) == 0 && len(d.failures) == 1 {
		old := &d.failures[0]
		if old.Message != "" || o.Detail == old.Detail || strings.Contains(o.Detail, old.Detail) {
			return
		}
	}
	d.addFailure(o)
}

func (d *upstreamDiagnostics) flush() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	d.writePending()
	return len(d.failures) > 0
}

func (d *upstreamDiagnostics) writePending() {
	for _, o := range d.failures[d.flushed:] {
		log.Printf("[UPSTREAM ERROR] operation=%q status=%d code=%q message=%q detail=%q", o.Operation, o.Status, o.Code, redactUpstreamDiagnostic(o.Message), o.Detail)
	}
	d.flushed = len(d.failures)
}

var upstreamDiagnosticURL = regexp.MustCompile(`https?://[^\s"<>]+`)
var upstreamDiagnosticSecret = regexp.MustCompile(`(?i)(password|passwd|token|key|authorization|cookie|login_key|auth_token)(["']?\s*[:=]\s*["']?)[^\s,;"'}]+`)

func redactUpstreamDiagnostic(detail string) string {
	detail = upstreamDiagnosticURL.ReplaceAllStringFunc(detail, func(value string) string {
		parsed, err := url.Parse(value)
		if err != nil {
			return "[URL]"
		}
		parsed.User, parsed.RawQuery, parsed.Fragment = nil, "", ""
		return parsed.String()
	})
	detail = upstreamDiagnosticSecret.ReplaceAllString(detail, "$1$2[REDACTED]")
	if len([]rune(detail)) > 2000 {
		detail = string([]rune(detail)[:2000]) + "…"
	}
	return detail
}

func sendUpstreamError(w http.ResponseWriter, err error, fallback string, code int) {
	once := &upstreamErrorResponseWriter{ResponseWriter: w}
	recordUpstreamResponseError(once, err)
	sendError(once, upstreamErrorMessage(err, fallback), code)
}

type upstreamErrorResponseWriter struct {
	http.ResponseWriter
	recorded bool
}

func (w *upstreamErrorResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *upstreamErrorResponseWriter) recordResponseError(category, caller, detail string) {
	if w.recorded {
		return
	}
	w.recorded = true
	recordResponseError(w.ResponseWriter, category, caller, detail)
}
func (w *upstreamErrorResponseWriter) recordUpstreamError(err error) {
	if w.recorded {
		return
	}
	w.recorded = true
	recordUpstreamResponseError(w.ResponseWriter, err)
}

func recordUpstreamResponseError(w http.ResponseWriter, err error) {
	for current := w; current != nil; {
		if recorder, ok := current.(interface{ recordUpstreamError(error) }); ok {
			recorder.recordUpstreamError(err)
			return
		}
		unwrapper, ok := current.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			break
		}
		next := unwrapper.Unwrap()
		if next == current {
			break
		}
		current = next
	}
	recordResponseError(w, "UPSTREAM ERROR", diagnosticCaller(2), fmt.Sprintf("%s", redactUpstreamDiagnostic(upstreamDiagnostic(err))))
}
