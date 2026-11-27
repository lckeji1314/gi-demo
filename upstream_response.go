package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

const invalidUpstreamCode int64 = -1 << 62

type upstreamAPIError struct {
	Kind       string
	HTTPStatus int
	Message    string
	Raw        string
	// Cause is diagnostic-only: do not change Error/Is/As used by existing retries.
	Cause error
}

func (e *upstreamAPIError) Error() string {
	if e == nil || strings.TrimSpace(e.Message) == "" {
		return "上游API调用失败"
	}
	return e.Message
}

func normalizeUpstreamRequestError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &upstreamAPIError{Kind: "network", HTTPStatus: http.StatusBadGateway, Message: "上游请求超时", Cause: err}
	}
	if errors.Is(err, context.Canceled) {
		return &upstreamAPIError{Kind: "network", HTTPStatus: http.StatusBadGateway, Message: "上游请求已取消", Cause: err}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &upstreamAPIError{Kind: "network", HTTPStatus: http.StatusBadGateway, Message: "上游请求超时", Cause: err}
	}
	return &upstreamAPIError{Kind: "network", HTTPStatus: http.StatusBadGateway, Message: "请求上游API失败: " + err.Error(), Cause: err}
}

func upstreamErrorMessage(err error, fallback string) string {
	return upstreamPublicMessage(err, fallback)
}

func upstreamMessageFromRawOptional(raw string) string {
	return upstreamMessageFromPaths(raw)
}

func upstreamMessageFromPaths(raw string, preferredPaths ...string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !gjson.Valid(raw) {
		return ""
	}
	paths := append(append([]string{}, preferredPaths...), "msg", "message", "error_msg", "error_message", "error", "detail", "error.message", "error.msg", "data.msg", "data.message", "data.error", "data.error.message", "errors.0.message")
	for _, path := range paths {
		result := gjson.Get(raw, path)
		if result.Type != gjson.String {
			continue
		}
		msg := strings.TrimSpace(result.String())
		if msg != "" {
			return msg
		}
	}
	return ""
}

func upstreamMessageFromRaw(raw, fallback string) string {
	if msg := upstreamMessageFromRawOptional(raw); msg != "" {
		return msg
	}
	fallback = strings.TrimSpace(fallback)
	if fallback != "" {
		return fallback
	}
	return "上游API调用失败"
}

func upstreamJSONCode(raw, path string) int64 {
	code, ok := parseUpstreamJSONCode(gjson.Get(strings.TrimSpace(raw), path))
	if !ok {
		return invalidUpstreamCode
	}
	return code
}

func upstreamJSONValue(raw, path string) (interface{}, bool) {
	raw = strings.TrimSpace(raw)
	path = strings.TrimSpace(path)
	if raw == "" || path == "" || !gjson.Valid(raw) {
		return nil, false
	}

	result := gjson.Get(raw, path)
	if !result.Exists() || result.Type == gjson.Null {
		return nil, false
	}

	return result.Value(), true
}

func parseUpstreamJSONCode(result gjson.Result) (int64, bool) {
	if !result.Exists() || result.Type == gjson.Null {
		return 0, false
	}
	switch result.Type {
	case gjson.Number:
		return result.Int(), true
	case gjson.String:
		s := strings.TrimSpace(result.String())
		if s == "" {
			return 0, false
		}
		code, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0, false
		}
		return code, true
	default:
		return 0, false
	}
}

func validateUpstreamJSONSuccess(raw string, successCodes ...int64) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return &upstreamAPIError{Kind: "invalid_response", HTTPStatus: http.StatusBadGateway, Message: "上游返回为空"}
	}
	if !gjson.Valid(raw) {
		return &upstreamAPIError{Kind: "invalid_response", HTTPStatus: http.StatusBadGateway, Message: upstreamMessageFromRaw(raw, "上游返回非JSON响应"), Raw: raw}
	}
	if len(successCodes) == 0 {
		successCodes = []int64{0}
	}
	code := upstreamJSONCode(raw, "code")
	if code == invalidUpstreamCode {
		return &upstreamAPIError{Kind: "invalid_response", HTTPStatus: http.StatusBadGateway, Message: upstreamMessageFromRaw(raw, "上游响应缺少有效的code字段"), Raw: raw}
	}
	for _, successCode := range successCodes {
		if code == successCode {
			return nil
		}
	}
	return &upstreamAPIError{Kind: "business", HTTPStatus: http.StatusBadRequest, Message: upstreamMessageFromRaw(raw, "上游操作失败"), Raw: raw}
}

func upstreamFailureWebCode(code int64) int {
	if code >= http.StatusBadRequest && code <= 599 {
		return int(code)
	}
	return http.StatusBadGateway
}
