package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/tidwall/gjson"
)

type LightningPlatformAdapter struct {
	JSONPathUpstreamAdapter
}

func NewLightningPlatformAdapter() LightningPlatformAdapter {
	return LightningPlatformAdapter{
		JSONPathUpstreamAdapter: JSONPathUpstreamAdapter{
			SuccessPath:   "code",
			SuccessValues: []string{"0"},
			MessagePaths:  []string{"msg", "message", "error_msg", "error", "detail", "data.msg", "data.message", "data.error"},
			OrderIDPath:   "data.agg_order_id",
			RefundPath:    "data.cnt",
		},
	}
}

func (a LightningPlatformAdapter) BuildRequest(ctx context.Context, action string, payload map[string]interface{}) (*http.Request, error) {
	action = strings.TrimSpace(action)
	if action == "" {
		return nil, fmt.Errorf("闪电上游 action 不能为空")
	}

	huoyuan, err := GetHuoyuanCached(ctx, "闪电")
	if err != nil || huoyuan == nil || huoyuan.URL == "" {
		return nil, &upstreamAPIError{Kind: "config", HTTPStatus: http.StatusInternalServerError, Message: "未找到闪电货源配置"}
	}

	baseURL := strings.TrimRight(huoyuan.URL, "/")

	form := url.Values{}
	form.Set("login_uid", SafeStr(huoyuan.User))
	form.Set("login_key", SafeStr(huoyuan.Pass))
	for key, value := range payload {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		form.Set(key, upstreamPayloadString(value))
	}

	apiURL := baseURL + "/flash/api.php?act=" + url.QueryEscape(action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

func (a LightningPlatformAdapter) DoRaw(ctx context.Context, action string, payload map[string]interface{}) (string, error) {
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
		return raw, &upstreamAPIError{Kind: "network", HTTPStatus: http.StatusBadGateway, Message: "读取闪电上游响应失败: " + readErr.Error(), Raw: raw, Cause: readErr}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return raw, &upstreamAPIError{
			Kind:       "http",
			HTTPStatus: http.StatusBadGateway,
			Message:    upstreamMessageFromRaw(raw, fmt.Sprintf("闪电上游HTTP异常：%d", resp.StatusCode)),
			Raw:        raw,
		}
	}
	return raw, nil
}

func (a LightningPlatformAdapter) DoJSON(ctx context.Context, action string, payload map[string]interface{}) (string, error) {
	raw, err := a.DoRaw(ctx, action, payload)
	if err != nil {
		return raw, err
	}
	if !a.ParseSuccess(raw) {
		kind := "business"
		if !gjson.Valid(raw) {
			kind = "invalid_response"
		}
		return raw, &upstreamAPIError{Kind: kind, HTTPStatus: http.StatusBadRequest, Message: a.ParseMessage(raw), Raw: raw}
	}
	return raw, nil
}

func (a LightningPlatformAdapter) DataAndMessage(raw string) (interface{}, string) {
	data, _ := upstreamJSONValue(raw, "data")
	return data, upstreamMessageFromRawOptional(raw)
}

func CallLightningJSONData(ctx context.Context, action string, payload map[string]interface{}) (string, interface{}, string, error) {
	adapter := NewLightningPlatformAdapter()
	raw, err := adapter.DoJSON(ctx, action, payload)
	if err != nil {
		return raw, nil, "", err
	}
	data, msg := adapter.DataAndMessage(raw)
	return raw, data, msg, nil
}

func sendLightningUpstreamError(w http.ResponseWriter, err error) {
	if err == nil {
		sendError(w, "请求上游API失败，请稍后重试", http.StatusBadGateway)
		return
	}

	code := http.StatusBadRequest
	var upstreamErr *upstreamAPIError
	if errors.As(err, &upstreamErr) {
		code = upstreamFailureWebCode(int64(upstreamErr.HTTPStatus))
	}

	sendUpstreamError(w, err, "请求上游API失败，请稍后重试", code)
}
