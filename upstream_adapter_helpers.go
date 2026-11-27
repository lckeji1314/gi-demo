package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	json "github.com/json-iterator/go"
)

func upstreamPlatformConfig(ctx context.Context, platform, missingMessage string) (*HuoyuanRow, error) {
	huoyuan, err := GetHuoyuanCached(ctx, platform)
	if err != nil || huoyuan == nil || strings.TrimSpace(huoyuan.URL) == "" {
		if strings.TrimSpace(missingMessage) == "" {
			missingMessage = "未找到货源配置"
		}
		return nil, &upstreamAPIError{Kind: "config", HTTPStatus: http.StatusInternalServerError, Message: missingMessage}
	}
	return huoyuan, nil
}

func upstreamAppendPath(baseURL, path string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	path = strings.TrimSpace(path)
	if path == "" {
		return baseURL
	}
	if strings.HasPrefix(path, "?") {
		return baseURL + path
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return baseURL + path
}

func addUpstreamFormValue(form url.Values, key string, value interface{}) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	switch v := value.(type) {
	case nil:
		form.Set(key, "")
	case []string:
		for _, item := range v {
			form.Add(key, item)
		}
	case []int:
		for _, item := range v {
			form.Add(key, strconv.Itoa(item))
		}
	case []int64:
		for _, item := range v {
			form.Add(key, strconv.FormatInt(item, 10))
		}
	case []interface{}:
		for _, item := range v {
			form.Add(key, upstreamPayloadString(item))
		}
	default:
		form.Set(key, upstreamPayloadString(value))
	}
}

func buildUpstreamFormRequest(ctx context.Context, method, reqURL string, payload map[string]interface{}, headers map[string]string) (*http.Request, error) {
	form := url.Values{}
	for key, value := range payload {
		addUpstreamFormValue(form, key, value)
	}
	req, err := http.NewRequestWithContext(ctx, method, reqURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("创建上游请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	return req, nil
}

func buildUpstreamJSONRequest(ctx context.Context, method, reqURL string, payload map[string]interface{}, headers map[string]string) (*http.Request, error) {
	if payload == nil {
		payload = map[string]interface{}{}
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("请求体序列化失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, method, reqURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("创建上游请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	return req, nil
}

func readUpstreamRawResponse(resp *http.Response, platform string) (string, error) {
	if resp == nil {
		return "", &upstreamAPIError{Kind: "network", HTTPStatus: http.StatusBadGateway, Message: platform + "上游无响应"}
	}
	body, readErr := io.ReadAll(resp.Body)
	raw := string(body)
	if resp.Request != nil {
		observeUpstreamResponse(resp.Request.Context(), upstreamOperation(resp.Request), resp.StatusCode, raw)
	}
	if readErr != nil {
		if resp.Request != nil {
			logUpstreamFailure(resp.Request.Context(), upstreamOperation(resp.Request), readErr, "")
		}
		return raw, &upstreamAPIError{Kind: "network", HTTPStatus: http.StatusBadGateway, Message: "读取" + platform + "上游响应失败: " + readErr.Error(), Raw: raw, Cause: readErr}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return raw, &upstreamAPIError{
			Kind:       "http",
			HTTPStatus: http.StatusBadGateway,
			Message:    upstreamMessageFromRaw(raw, fmt.Sprintf("%s上游HTTP异常：%d", platform, resp.StatusCode)),
			Raw:        raw,
		}
	}
	return raw, nil
}

func doUpstreamRawRequest(req *http.Request, platform string) (string, error) {
	resp, err := DoUpstreamHTTPRequest(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	return readUpstreamRawResponse(resp, platform)
}

func parseUpstreamSuccessByCodes(raw, platform string, successCodes ...int64) error {
	if len(successCodes) == 0 {
		successCodes = []int64{0}
	}
	if strings.TrimSpace(raw) == "" {
		return &upstreamAPIError{Kind: "invalid_response", HTTPStatus: http.StatusBadGateway, Message: platform + "上游返回为空"}
	}
	code := upstreamJSONCode(raw, "code")
	if code == invalidUpstreamCode {
		return &upstreamAPIError{Kind: "invalid_response", HTTPStatus: http.StatusBadGateway, Message: upstreamMessageFromRaw(raw, platform+"上游响应缺少有效的code字段"), Raw: raw}
	}
	for _, successCode := range successCodes {
		if code == successCode {
			return nil
		}
	}
	return &upstreamAPIError{Kind: "business", HTTPStatus: http.StatusBadRequest, Message: upstreamMessageFromRaw(raw, platform+"上游操作失败"), Raw: raw}
}

func upstreamAwareWebCode(err error, fallback int) int {
	var upstreamErr *upstreamAPIError
	if errors.As(err, &upstreamErr) {
		return upstreamFailureWebCode(int64(upstreamErr.HTTPStatus))
	}
	if fallback <= 0 {
		return http.StatusBadRequest
	}
	return fallback
}

func sendUpstreamAwareError(w http.ResponseWriter, prefix string, err error, fallbackCode int) {
	sendUpstreamError(w, err, "请求上游API失败，请稍后重试", upstreamAwareWebCode(err, fallbackCode))
}

func upstreamPayloadString(value interface{}) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case int32:
		return strconv.FormatInt(int64(v), 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	case bool:
		if v {
			return "1"
		}
		return "0"
	default:
		return fmt.Sprint(v)
	}
}
