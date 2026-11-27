package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type KillerPlatformAdapter struct {
	JSONPathUpstreamAdapter
	PlatformName string
	SourceName   string
	APIPrefix    string
}

func NewKillerYDSJAdapter() KillerPlatformAdapter {
	return KillerPlatformAdapter{
		JSONPathUpstreamAdapter: JSONPathUpstreamAdapter{SuccessPath: "code", SuccessValues: []string{"1"}, MessagePaths: []string{"msg", "message", "error_msg", "error", "detail", "data.msg", "data.message", "data.error"}, OrderIDPath: "data.yid"},
		PlatformName:            "杀手运动",
		SourceName:              "杀手",
		APIPrefix:               "/ydsj/api.php?act=",
	}
}

func NewKillerSportsAdapter() KillerPlatformAdapter {
	return KillerPlatformAdapter{
		JSONPathUpstreamAdapter: JSONPathUpstreamAdapter{SuccessPath: "code", SuccessValues: []string{"0"}, MessagePaths: []string{"msg", "message", "error_msg", "error", "detail", "data.msg", "data.message", "data.error"}, RefundPath: "data.cnt"},
		PlatformName:            "杀手运动",
		SourceName:              "杀手运动",
		APIPrefix:               "/killer/api.php?act=",
	}
}

func (a KillerPlatformAdapter) BuildRequest(ctx context.Context, action string, payload map[string]interface{}) (*http.Request, error) {
	action = strings.TrimSpace(action)
	if action == "" {
		return nil, fmt.Errorf("%s上游 action 不能为空", a.PlatformName)
	}
	huoyuan, err := upstreamPlatformConfig(ctx, a.SourceName, "未找到"+a.PlatformName+"货源配置")
	if err != nil {
		return nil, err
	}
	if payload == nil {
		payload = map[string]interface{}{}
	}
	payload["login_uid"] = SafeStr(huoyuan.User)
	payload["login_key"] = SafeStr(huoyuan.Pass)
	apiURL := upstreamAppendPath(huoyuan.URL, a.APIPrefix+url.QueryEscape(action))
	return buildUpstreamFormRequest(ctx, http.MethodPost, apiURL, payload, nil)
}

func (a KillerPlatformAdapter) DoRaw(ctx context.Context, action string, payload map[string]interface{}) (string, error) {
	req, err := a.BuildRequest(ctx, action, payload)
	if err != nil {
		logUpstreamError(ctx, "upstream", err, "")
		return "", err
	}
	return doUpstreamRawRequest(req, a.PlatformName)
}

func (a KillerPlatformAdapter) DoJSON(ctx context.Context, action string, payload map[string]interface{}, successCodes ...int64) (raw string, resultErr error) {
	defer func() {
		if resultErr != nil {
			logUpstreamError(ctx, "upstream", resultErr, raw)
		}
	}()
	var err error
	raw, err = a.DoRaw(ctx, action, payload)
	if err != nil {
		return raw, err
	}
	if len(successCodes) > 0 {
		if err := parseUpstreamSuccessByCodes(raw, a.PlatformName, successCodes...); err != nil {
			return raw, err
		}
		return raw, nil
	}
	if !a.ParseSuccess(raw) {
		return raw, &upstreamAPIError{Kind: "business", HTTPStatus: http.StatusBadRequest, Message: a.ParseMessage(raw), Raw: raw}
	}
	return raw, nil
}

func CallKillerYDSJJSON(ctx context.Context, action string, payload map[string]interface{}) (string, error) {
	return NewKillerYDSJAdapter().DoJSON(ctx, action, payload)
}

func CallKillerSportsJSON(ctx context.Context, action string, payload map[string]interface{}) (string, error) {
	return NewKillerSportsAdapter().DoJSON(ctx, action, payload)
}

func CallKillerPriceJSON(ctx context.Context, schoolName, token string) (raw string, resultErr error) {
	defer func() {
		if resultErr != nil {
			logUpstreamError(ctx, "upstream", resultErr, raw)
		}
	}()
	payload := map[string]interface{}{"schoolName": schoolName, "type": "1", "token": token}
	req, err := buildUpstreamFormRequest(ctx, http.MethodPost, "http://123.57.244.107:9999/getPrice.php", payload, nil)
	if err != nil {
		return "", err
	}
	raw, err = doUpstreamRawRequest(req, "杀手运动查价")
	if err != nil {
		return raw, err
	}
	if err := parseUpstreamSuccessByCodes(raw, "杀手运动查价", 200); err != nil {
		return raw, err
	}
	return raw, nil
}
