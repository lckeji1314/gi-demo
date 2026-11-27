package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	json "github.com/json-iterator/go"
)

const (
	copProtocolVersion      = "260901"
	copRetriesPerUpstream   = 3
	copMaxConfiguredSources = 12
)

var copHTTPClient = &http.Client{
	Transport: globalHttpClient.Transport,
	Timeout:   120 * time.Second,
}

type CopPlatformAdapter struct {
	JSONPathUpstreamAdapter
}

func NewCopPlatformAdapter() CopPlatformAdapter {
	return CopPlatformAdapter{JSONPathUpstreamAdapter: JSONPathUpstreamAdapter{SuccessPath: "code", SuccessValues: []string{"0"}, MessagePaths: []string{"msg", "message", "error_msg", "error", "detail", "data.msg", "data.message", "data.error"}}}
}

func (a CopPlatformAdapter) huoyuan(ctx context.Context) (*HuoyuanRow, error) {
	return upstreamPlatformConfig(ctx, "泰山", "未找到泰山货源配置")
}

func splitCopUpstreamURLValues(values []string) []string {
	var result []string
	for _, value := range values {
		result = append(result, strings.FieldsFunc(value, func(r rune) bool {
			return r == '\r' || r == '\n' || r == ',' || r == ';' || r == '；'
		})...)
	}
	return result
}

func canonicalizeCopUpstreamURLs(values []string) ([]string, error) {
	parts := splitCopUpstreamURLValues(values)
	urls := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, value := range parts {
		value = strings.TrimRight(strings.TrimSpace(value), "/")
		if value == "" {
			continue
		}
		parsed, err := url.Parse(value)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, fmt.Errorf("无效的泰山对接地址：%s", value)
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		urls = append(urls, value)
		if len(urls) > copMaxConfiguredSources {
			return nil, fmt.Errorf("泰山对接地址最多配置 %d 个", copMaxConfiguredSources)
		}
	}
	return urls, nil
}

func copUpstreamURLs(ctx context.Context, fallback string) []string {
	cfg, err := loadCopUnifiedConfig(ctx)
	if err == nil && len(cfg.UpstreamURLs) > 0 {
		if urls, parseErr := canonicalizeCopUpstreamURLs(cfg.UpstreamURLs); parseErr == nil && len(urls) > 0 {
			return urls
		}
	}
	urls, err := canonicalizeCopUpstreamURLs([]string{fallback})
	if err != nil {
		return nil
	}
	return urls
}

func cloneCopPayload(payload map[string]interface{}) map[string]interface{} {
	result := make(map[string]interface{}, len(payload)+3)
	for key, value := range payload {
		result[key] = value
	}
	return result
}

func (a CopPlatformAdapter) prepareRequest(ctx context.Context, payload map[string]interface{}) ([]string, map[string]interface{}, error) {
	huoyuan, err := a.huoyuan(ctx)
	if err != nil {
		return nil, nil, err
	}
	urls := copUpstreamURLs(ctx, huoyuan.URL)
	if len(urls) == 0 {
		return nil, nil, &upstreamAPIError{Kind: "config", HTTPStatus: http.StatusInternalServerError, Message: "泰山对接地址配置无效"}
	}
	prepared := cloneCopPayload(payload)
	prepared["admin"] = SafeStr(huoyuan.User)
	prepared["token"] = SafeStr(huoyuan.Pass)
	prepared["ts_version"] = copProtocolVersion
	return urls, prepared, nil
}

func buildCopRequestForBase(ctx context.Context, baseURL, endpoint string, payload map[string]interface{}) (*http.Request, error) {
	return buildUpstreamJSONRequest(ctx, http.MethodPost, upstreamAppendPath(baseURL, endpoint), payload, map[string]string{"Content-Type": "application/json;charset=UTF-8"})
}

func (a CopPlatformAdapter) BuildRequest(ctx context.Context, endpoint string, payload map[string]interface{}) (*http.Request, error) {
	urls, prepared, err := a.prepareRequest(ctx, payload)
	if err != nil {
		return nil, err
	}
	return buildCopRequestForBase(ctx, urls[0], endpoint, prepared)
}

func validateCopJSONContainer(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return &upstreamAPIError{Kind: "invalid_response", HTTPStatus: http.StatusBadGateway, Message: "泰山上游返回为空"}
	}
	var decoded interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return &upstreamAPIError{Kind: "invalid_response", HTTPStatus: http.StatusBadGateway, Message: "泰山上游返回非JSON响应", Raw: raw}
	}
	switch decoded.(type) {
	case map[string]interface{}, []interface{}:
		return nil
	default:
		return &upstreamAPIError{Kind: "invalid_response", HTTPStatus: http.StatusBadGateway, Message: "泰山上游JSON结构无效", Raw: raw}
	}
}

func (a CopPlatformAdapter) DoRaw(ctx context.Context, endpoint string, payload map[string]interface{}) (string, error) {
	urls, prepared, err := a.prepareRequest(ctx, payload)
	if err != nil {
		return "", err
	}

	// addOrder 的网络结果不明确时不能切换地址重发，交由业务层按账号回查，
	// 避免源台已落单但响应丢失时产生重复订单。
	attempts := copRetriesPerUpstream
	if endpoint == "addOrder" {
		attempts = 1
		urls = urls[:1]
	}

	var lastErr error
	for _, baseURL := range urls {
		for attempt := 0; attempt < attempts; attempt++ {
			if err := ctx.Err(); err != nil {
				return "", normalizeUpstreamRequestError(err)
			}
			req, reqErr := buildCopRequestForBase(ctx, baseURL, endpoint, prepared)
			if reqErr != nil {
				lastErr = reqErr
				continue
			}
			raw, requestErr := doCopRawRequest(req)
			if requestErr == nil {
				requestErr = validateCopJSONContainer(raw)
			}
			if requestErr == nil {
				return raw, nil
			}
			logUpstreamFailure(ctx, "cop."+endpoint, requestErr, raw)
			lastErr = requestErr
		}
	}
	if lastErr == nil {
		lastErr = &upstreamAPIError{Kind: "network", HTTPStatus: http.StatusBadGateway, Message: "泰山上游无法连接"}
	}
	return "", lastErr
}

func doCopRawRequest(req *http.Request) (string, error) {
	resp, err := copHTTPClient.Do(req)
	if err != nil {
		return "", normalizeUpstreamRequestError(err)
	}
	defer resp.Body.Close()
	return readUpstreamRawResponse(resp, "泰山")
}

func (a CopPlatformAdapter) DoJSON(ctx context.Context, endpoint string, payload map[string]interface{}, successCodes ...int64) (string, error) {
	raw, err := a.DoRaw(ctx, endpoint, payload)
	if err != nil {
		return raw, err
	}
	if len(successCodes) == 0 {
		successCodes = []int64{0}
	}
	if err := parseUpstreamSuccessByCodes(raw, "泰山", successCodes...); err != nil {
		return raw, err
	}
	return raw, nil
}

func isCopSchoolJSONPayload(raw string) bool {
	var decoded interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return false
	}
	switch value := decoded.(type) {
	case []interface{}:
		return true
	case map[string]interface{}:
		_, ok := value["data"].([]interface{})
		return ok
	default:
		return false
	}
}

func CallCopJSON(ctx context.Context, endpoint string, payload map[string]interface{}, successCodes ...int64) (string, error) {
	return NewCopPlatformAdapter().DoJSON(ctx, endpoint, payload, successCodes...)
}

// CallCopSchoolJSON accepts a valid JSON object/array even when the upstream omits code.
func CallCopSchoolJSON(ctx context.Context, endpoint string, payload map[string]interface{}, successCodes ...int64) (string, error) {
	raw, err := NewCopPlatformAdapter().DoRaw(ctx, endpoint, payload)
	if err != nil {
		return raw, err
	}
	code := upstreamJSONCode(raw, "code")
	if code == invalidUpstreamCode {
		if isCopSchoolJSONPayload(raw) {
			return raw, nil
		}
		return raw, &upstreamAPIError{Kind: "invalid_response", HTTPStatus: http.StatusBadGateway, Message: "泰山学校列表响应不是有效数组", Raw: raw}
	}
	if len(successCodes) == 0 {
		successCodes = []int64{0}
	}
	for _, successCode := range successCodes {
		if code == successCode {
			return raw, nil
		}
	}
	return raw, &upstreamAPIError{Kind: "business", HTTPStatus: http.StatusBadRequest, Message: upstreamMessageFromRaw(raw, "泰山学校列表获取失败"), Raw: raw}
}
