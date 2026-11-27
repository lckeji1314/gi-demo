package main

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"unicode"
)

func sendClientSafeError(w http.ResponseWriter, err error, fallback string, code int) {
	var upstreamErr *upstreamAPIError
	var presentation interface{ UpstreamMessage() string }
	if errors.As(err, &upstreamErr) || errors.As(err, &presentation) || errors.Is(err, ErrNetwork) || isUpstreamNetworkError(err) {
		sendUpstreamError(w, err, fallback, code)
		return
	}
	if category, ok := handlerErrorLogCategory(err, code); ok {
		recordResponseError(w, category, diagnosticCaller(2), err.Error())
	}
	sendError(w, clientSafeErrorMessage(err, fallback), code)
}

func handlerErrorLogCategory(err error, code int) (string, bool) {
	if err == nil {
		return "", false
	}

	var upstreamErr *upstreamAPIError
	if errors.As(err, &upstreamErr) {
		if upstreamErr == nil || upstreamErr.Kind == "business" {
			return "", false
		}
		return "UPSTREAM ERROR", true
	}
	if errors.Is(err, ErrNetwork) {
		return "UPSTREAM ERROR", true
	}
	if code >= http.StatusInternalServerError {
		return "SYSTEM ERROR", true
	}
	return "", false
}

func recordResponseError(w http.ResponseWriter, category, caller, detail string) {
	type responseErrorRecorder interface {
		recordResponseError(category, caller, detail string)
	}
	for current := w; current != nil; {
		if recorder, ok := current.(responseErrorRecorder); ok {
			recorder.recordResponseError(category, caller, detail)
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
	log.Printf("[%s] caller=%s detail=%q", category, caller, detail)
}

func clientSafeErrorMessage(err error, fallback string) string {
	fallback = strings.TrimSpace(fallback)
	if fallback == "" {
		fallback = "操作失败"
	}
	if err == nil {
		return fallback
	}

	var upstreamErr *upstreamAPIError
	if errors.As(err, &upstreamErr) {
		if upstreamErr != nil && upstreamErr.Kind == "business" {
			if msg := strings.TrimSpace(upstreamErr.Message); msg != "" {
				return msg
			}
		}
		return fallback
	}
	if errors.Is(err, ErrNetwork) {
		return fallback
	}

	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		return fallback
	}

	lower := strings.ToLower(msg)
	internalTokens := []string{
		"sql:",
		"mysql",
		"mariadb",
		"sqlite",
		"driver:",
		"errno",
		"error 10",
		"dial tcp",
		"lookup ",
		"connection refused",
		"connection reset",
		"broken pipe",
		"i/o timeout",
		"no such host",
		"context deadline exceeded",
		"unsupported protocol scheme",
		"invalid connection",
	}
	for _, token := range internalTokens {
		if strings.Contains(lower, token) {
			if prefix := safeBusinessPrefix(msg); prefix != "" {
				return prefix
			}
			return fallback
		}
	}

	if prefix := safeBusinessPrefix(msg); prefix != "" {
		return prefix
	}
	return msg
}

func safeBusinessPrefix(msg string) string {
	idx := strings.Index(msg, ":")
	if idx <= 0 {
		return ""
	}
	prefix := strings.TrimSpace(msg[:idx])
	if prefix == "" || len([]rune(prefix)) > 48 || !containsHan(prefix) {
		return ""
	}
	return prefix
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}
