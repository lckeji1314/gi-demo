package main

import (
	"context"
	"errors"
	"net"
	"strings"
)

const (
	upstreamConnectionMessage = "连接上游失败，请稍后重试"
	upstreamTimeoutMessage    = "上游请求超时，请稍后重试"
	upstreamReadMessage       = "读取上游响应失败，请稍后重试"
	upstreamInvalidMessage    = "上游响应异常，请稍后重试"
)

func preferUpstreamMessage(raw, fallback string) string {
	if msg := upstreamMessageFromRawOptional(raw); msg != "" {
		return msg
	}
	return fallback
}

// Presentation only. Original error identities and text remain available to
// existing success checks, retry decisions and order recovery.
func upstreamPublicMessage(err error, fallback string) string {
	if err == nil {
		return firstNonEmpty(fallback, "上游API调用失败")
	}
	if transport := upstreamTransportCause(err); transport != nil {
		return upstreamNetworkMessage(transport, upstreamDiagnostic(err))
	}
	var messageSource interface{ UpstreamMessage() string }
	if errors.As(err, &messageSource) {
		if msg := strings.TrimSpace(messageSource.UpstreamMessage()); msg != "" {
			return msg
		}
	}
	var whaleErr *whaleAPIError
	if errors.As(err, &whaleErr) && whaleErr != nil {
		if whaleErr.Kind == whaleAPIErrorKindNetwork {
			return upstreamNetworkMessage(nil, whaleErr.Error()+" "+whaleErr.UpstreamDiagnostic())
		}
		if whaleErr.Kind == whaleAPIErrorKindHTTP || whaleErr.Kind == whaleAPIErrorKindInvalid {
			return upstreamInvalidMessage
		}
		return firstNonEmpty(whaleErr.Message, fallback, "上游操作失败")
	}
	var killerErr *killerRequestError
	if errors.As(err, &killerErr) && killerErr != nil && killerErr.Diagnostic != "" {
		if isUpstreamNetworkError(errors.New(killerErr.Diagnostic)) {
			return upstreamNetworkMessage(nil, killerErr.Diagnostic)
		}
	}
	var rawSource interface{ UpstreamResponseRaw() string }
	if errors.As(err, &rawSource) {
		if msg := upstreamMessageFromRawOptional(rawSource.UpstreamResponseRaw()); msg != "" {
			return msg
		}
	}
	var apiErr *upstreamAPIError
	if errors.As(err, &apiErr) && apiErr != nil {
		if apiErr.Kind != "network" {
			if msg := upstreamMessageFromRawOptional(apiErr.Raw); msg != "" {
				return msg
			}
		}
		switch apiErr.Kind {
		case "network":
			return upstreamNetworkMessage(apiErr.Cause, apiErr.Message)
		case "http", "invalid_response":
			return upstreamInvalidMessage
		case "business":
			return firstNonEmpty(apiErr.Message, fallback, "上游操作失败")
		default:
			return firstNonEmpty(fallback, "上游服务暂不可用")
		}
	}
	var diagnosticSource interface{ UpstreamDiagnosticError() error }
	if errors.As(err, &diagnosticSource) && diagnosticSource.UpstreamDiagnosticError() != nil {
		return upstreamPublicMessage(diagnosticSource.UpstreamDiagnosticError(), fallback)
	}
	var diagnosticText interface{ UpstreamDiagnostic() string }
	if errors.As(err, &diagnosticText) && isUpstreamNetworkError(errors.New(diagnosticText.UpstreamDiagnostic())) {
		return upstreamNetworkMessage(nil, diagnosticText.UpstreamDiagnostic())
	}
	if errors.Is(err, ErrNetwork) || isUpstreamNetworkError(err) {
		return upstreamNetworkMessage(err, err.Error())
	}
	return firstNonEmpty(strings.TrimSpace(err.Error()), fallback, "上游请求失败")
}

// Preserve sentinel matching and Error text while carrying response text only
// for presentation. Existing callers keep their original control flow.
type upstreamMessageError struct {
	cause      error
	raw        string
	diagnostic error
}

func (e *upstreamMessageError) Error() string           { return e.cause.Error() }
func (e *upstreamMessageError) Unwrap() error           { return e.cause }
func (e *upstreamMessageError) UpstreamMessage() string { return upstreamMessageFromRawOptional(e.raw) }
func (e *upstreamMessageError) UpstreamDiagnostic() string {
	if e.diagnostic != nil {
		return e.diagnostic.Error()
	}
	return e.cause.Error()
}

func isUpstreamNetworkError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	for _, token := range []string{"dial tcp", "lookup ", "connection refused", "connection reset", "broken pipe", "i/o timeout", "no such host", "tls:", "unexpected eof", "context deadline exceeded", "client.timeout", "context canceled"} {
		if strings.Contains(text, token) {
			return true
		}
	}
	return false
}

func upstreamNetworkMessage(cause error, detail string) string {
	text := strings.ToLower(detail)
	var netErr net.Error
	if errors.Is(cause, context.DeadlineExceeded) || (errors.As(cause, &netErr) && netErr.Timeout()) || strings.Contains(text, "timeout") || strings.Contains(text, "deadline exceeded") || strings.Contains(text, "超时") {
		return upstreamTimeoutMessage
	}
	if strings.Contains(text, "读取") || strings.Contains(text, "unexpected eof") {
		return upstreamReadMessage
	}
	if errors.Is(cause, context.Canceled) || strings.Contains(text, "已取消") || strings.Contains(text, "context canceled") {
		return "上游请求已取消，请稍后重试"
	}
	return upstreamConnectionMessage
}

func upstreamDiagnostic(err error) string {
	if err == nil {
		return ""
	}
	var source interface{ UpstreamDiagnostic() string }
	if errors.As(err, &source) {
		return source.UpstreamDiagnostic()
	}
	var original interface{ UpstreamDiagnosticError() error }
	if errors.As(err, &original) && original.UpstreamDiagnosticError() != nil {
		return upstreamDiagnostic(original.UpstreamDiagnosticError())
	}
	var apiErr *upstreamAPIError
	if errors.As(err, &apiErr) && apiErr != nil && apiErr.Cause != nil {
		return err.Error() + ": " + upstreamDiagnostic(apiErr.Cause)
	}
	return err.Error()
}

// Inspect diagnostic-only causes without changing the error chain visible to
// existing recovery/retry logic. A failed read must never expose a partial body.
func upstreamTransportCause(err error) error {
	if err == nil {
		return nil
	}
	var apiErr *upstreamAPIError
	if errors.As(err, &apiErr) && apiErr != nil && apiErr.Kind == "network" {
		if apiErr.Cause != nil {
			return apiErr.Cause
		}
		return apiErr
	}
	var whaleErr *whaleAPIError
	if errors.As(err, &whaleErr) && whaleErr != nil && whaleErr.Kind == whaleAPIErrorKindNetwork {
		return whaleErr
	}
	var decorated *upstreamMessageError
	if errors.As(err, &decorated) && decorated.diagnostic != nil {
		if cause := upstreamTransportCause(decorated.diagnostic); cause != nil {
			return cause
		}
	}
	var original interface{ UpstreamDiagnosticError() error }
	if errors.As(err, &original) && original.UpstreamDiagnosticError() != nil {
		return upstreamTransportCause(original.UpstreamDiagnosticError())
	}
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
