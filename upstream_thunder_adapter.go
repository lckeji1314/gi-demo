package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

type ThunderPlatformAdapter struct {
	JSONPathUpstreamAdapter
}

func NewThunderPlatformAdapter() ThunderPlatformAdapter {
	return ThunderPlatformAdapter{
		JSONPathUpstreamAdapter: JSONPathUpstreamAdapter{
			SuccessPath:   "code",
			SuccessValues: []string{"1", "200"},
			MessagePaths:  []string{"message", "msg", "data.message", "data.msg"},
			OrderIDPath:   "id",
			RefundPath:    "residue_num",
		},
	}
}

func (a ThunderPlatformAdapter) BuildRequest(ctx context.Context, action string, payload map[string]interface{}) (*http.Request, error) {
	action = strings.TrimSpace(action)
	if action == "" {
		return nil, fmt.Errorf("雷电上游 action 不能为空")
	}

	huoyuan, err := GetHuoyuanCached(ctx, "雷电")
	if err != nil || huoyuan == nil || huoyuan.URL == "" {
		return nil, &upstreamAPIError{Kind: "config", HTTPStatus: http.StatusInternalServerError, Message: "未找到雷电货源配置"}
	}

	form := url.Values{}
	form.Set("login_uid", SafeStr(huoyuan.User))
	form.Set("login_key", SafeStr(huoyuan.Pass))
	for key, value := range payload {
		addThunderPayloadValue(form, key, value)
	}

	apiURL, err := thunderAPIURL(huoyuan.URL, action)
	if err != nil {
		return nil, &upstreamAPIError{Kind: "config", HTTPStatus: http.StatusBadRequest, Message: "雷电货源地址无效", Cause: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

func thunderAPIURL(base, action string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("雷电货源地址无效")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	for _, part := range strings.Split(u.Path, "/") {
		if part == "." || part == ".." {
			return "", fmt.Errorf("雷电货源地址无效")
		}
	}
	for _, value := range base {
		if value <= ' ' || value == 127 {
			return "", fmt.Errorf("雷电货源地址无效")
		}
	}
	if u.RawQuery != "" {
		if !strings.HasSuffix(strings.ToLower(u.Path), "/ldrun/api.php") {
			return "", fmt.Errorf("雷电货源地址无效")
		}
		for key := range u.Query() {
			if key != "act" {
				return "", fmt.Errorf("雷电货源地址无效")
			}
		}
	}
	if !strings.HasSuffix(strings.ToLower(u.Path), "/ldrun/api.php") {
		if strings.HasSuffix(strings.ToLower(u.Path), "/ldrun") {
			u.Path += "/api.php"
		} else {
			u.Path += "/ldrun/api.php"
		}
	}
	q := u.Query()
	q.Set("act", action)
	u.RawQuery, u.Fragment = q.Encode(), ""
	return u.String(), nil
}

func (a ThunderPlatformAdapter) ParseSuccess(raw string) bool {
	if !gjson.Valid(raw) {
		return false
	}
	if success := gjson.Get(raw, "success"); success.Exists() {
		if success.Type != gjson.True && !((success.Type == gjson.String || success.Type == gjson.Number) && (success.String() == "1" || success.String() == "true")) {
			return false
		}
	}
	code := gjson.Get(raw, "code")
	return (code.Type == gjson.Number || code.Type == gjson.String) && (code.String() == "1" || code.String() == "200")
}

func (a ThunderPlatformAdapter) ParseMessage(raw string) string {
	return thunderMessage(raw, "操作失败")
}

func thunderMessage(raw, fallback string) string {
	msg := upstreamMessageFromPaths(raw, "message", "msg")
	if msg == "" || killerSensitiveMessage.MatchString(msg) {
		return fallback
	}
	return msg
}

func (a ThunderPlatformAdapter) ParseOrderID(raw string) string {
	for _, path := range []string{"id", "data.id", "data.orderId", "orderId"} {
		result := gjson.Get(raw, path)
		id := strings.TrimSpace(result.String())
		if (result.Type != gjson.String && result.Type != gjson.Number) || id == "" || id == "0" || len(id) > 60 {
			continue
		}
		valid := true
		for _, value := range id {
			if !(value >= '0' && value <= '9' || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value == '_' || value == '-') {
				valid = false
			}
		}
		if valid {
			return id
		}
	}
	return ""
}

func addThunderPayloadValue(form url.Values, key string, value interface{}) {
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

func (a ThunderPlatformAdapter) DoRaw(ctx context.Context, action string, payload map[string]interface{}) (string, error) {
	req, err := a.BuildRequest(ctx, action, payload)
	if err != nil {
		return "", err
	}
	resp, err := DoUpstreamHTTPRequest(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(resp.Body)
	raw := string(body)
	observeUpstreamResponse(ctx, upstreamOperation(req), resp.StatusCode, raw)
	if readErr != nil {
		return raw, &upstreamAPIError{Kind: "network", HTTPStatus: http.StatusBadGateway, Message: "读取雷电上游响应失败: " + readErr.Error(), Raw: raw, Cause: readErr}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return raw, &upstreamAPIError{
			Kind:       "http",
			HTTPStatus: http.StatusBadGateway,
			Message:    thunderMessage(raw, fmt.Sprintf("雷电上游HTTP异常：%d", resp.StatusCode)),
			Raw:        raw,
		}
	}
	return raw, nil
}

func (a ThunderPlatformAdapter) DoJSON(ctx context.Context, action string, payload map[string]interface{}) (string, error) {
	raw, err := a.DoRaw(ctx, action, payload)
	if action == "get_rule" {
		if ruleErr := thunderRuleError(raw); ruleErr != nil {
			return raw, ruleErr
		}
	}
	if err != nil {
		return raw, err
	}
	if !a.ParseSuccess(raw) {
		kind := "business"
		status := http.StatusBadRequest
		if !gjson.Valid(raw) {
			kind = "invalid_response"
			status = http.StatusBadGateway
		} else if code := gjson.Get(raw, "code").Int(); code >= 400 && code <= 599 {
			status = int(code)
		}
		return raw, &upstreamAPIError{Kind: kind, HTTPStatus: status, Message: a.ParseMessage(raw), Raw: raw}
	}
	return raw, nil
}

const thunderRuleNotFound = "未查询到跑步规则，请核对学生UID，并在对应App设置跑区后重新获取规则"

func thunderRuleError(raw string) error {
	if !gjson.Valid(raw) {
		return nil
	}
	message := ""
	for _, path := range []string{"message", "msg", "data.message", "data.msg", "data"} {
		reason := gjson.Get(raw, path)
		if reason.Type == gjson.String && (strings.Contains(reason.String(), "未查询到规则") || strings.Contains(reason.String(), "未查询到跑步规则")) {
			message = thunderRuleNotFound
			break
		}
	}
	if message == "" && NewThunderPlatformAdapter().ParseSuccess(raw) {
		for _, field := range []string{"rule", "run_zones"} {
			value := gjson.Get(raw, field)
			if !value.Exists() {
				value = gjson.Get(raw, "data."+field)
			}
			if value.IsArray() && len(value.Array()) == 0 {
				message = thunderRuleNotFound
				break
			}
			if !value.IsArray() {
				message = "跑步规则返回异常，请稍后重试"
			}
		}
	}
	if message == "" {
		return nil
	}
	return &upstreamAPIError{Kind: "business", HTTPStatus: http.StatusBadRequest, Message: message}
}

func (a ThunderPlatformAdapter) DataAndMessage(raw string) (interface{}, string) {
	data, _ := upstreamJSONValue(raw, "data")
	return data, thunderMessage(raw, "操作成功")
}

func (a ThunderPlatformAdapter) ParseRefundCountFloat(raw string) float64 {
	for _, path := range []string{a.RefundPath, "residue_num", "data.residue_num", "data.count", "data.refund_count", "count", "refund_count"} {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		result := gjson.Get(raw, path)
		if result.Exists() && result.Type != gjson.Null {
			value, err := strconv.ParseFloat(result.String(), 64)
			if err != nil || value < 0 || value > 100 || value != float64(int(value)) {
				return -1
			}
			return value
		}
	}
	return -1
}

func CallThunderJSONData(ctx context.Context, action string, payload map[string]interface{}) (string, interface{}, string, error) {
	adapter := NewThunderPlatformAdapter()
	raw, err := adapter.DoJSON(ctx, action, payload)
	if err != nil {
		return raw, nil, "", err
	}
	data, msg := adapter.DataAndMessage(raw)
	return raw, data, msg, nil
}

func sendThunderUpstreamError(w http.ResponseWriter, err error) {
	if err == nil {
		sendError(w, "请求上游API失败，请稍后重试", http.StatusBadGateway)
		return
	}
	code := http.StatusBadRequest
	var upstreamErr *upstreamAPIError
	if errors.As(err, &upstreamErr) {
		code = upstreamFailureWebCode(int64(upstreamErr.HTTPStatus))
	}

	if upstreamErr != nil && upstreamTransportCause(err) == nil {
		if message := thunderMessage(upstreamErr.Raw, ""); message != "" {
			sendError(w, message, code)
			return
		}
	}
	if killerSensitiveMessage.MatchString(err.Error()) {
		sendError(w, "操作失败，请稍后重试", code)
		return
	}
	sendClientSafeError(w, err, "请求上游API失败，请稍后重试", code)
}
