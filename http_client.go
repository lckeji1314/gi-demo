package main

import (
	"bytes"
	"context"
	"fmt"
	json "github.com/json-iterator/go"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ================================
// 全局 HTTP 客户端（连接池复用）
// ================================

// globalHttpClient 全局 HTTP 客户端，启用长连接（Keep-Alive）
var globalHTTPTransport = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	MaxIdleConns:          500,              // 最大空闲连接数
	MaxIdleConnsPerHost:   100,              // 每个Host最大空闲连接
	IdleConnTimeout:       90 * time.Second, // 空闲超时
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
	DisableKeepAlives:     false, // 开启 Keep-Alive
}

var globalHttpClient = &http.Client{
	Transport: &observedRoundTripper{next: globalHTTPTransport},
	Timeout:   30 * time.Second, // 默认超时，具体请求可覆盖
}

// ================================
// getClientIPBestEffort 尝试获取客户端真实IP
var (
	trustedProxyCountOnce  sync.Once
	trustedProxyCountValue int
)

func getTrustedProxyCount() int {
	trustedProxyCountOnce.Do(func() {
		n, err := strconv.Atoi(strings.TrimSpace(getEnv("TRUSTED_PROXY_COUNT", "0")))
		if err != nil || n < 0 {
			trustedProxyCountValue = 0
			return
		}
		trustedProxyCountValue = n
	})
	return trustedProxyCountValue
}

func getClientIPBestEffort(r *http.Request) string {
	remoteIP := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		remoteIP = host
	}

	trustedProxyCount := getTrustedProxyCount()

	if trustedProxyCount <= 0 {
		return remoteIP
	}
	var chain []string
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		for _, p := range strings.Split(xff, ",") {
			if ip := strings.TrimSpace(p); ip != "" {
				chain = append(chain, ip)
			}
		}
	}
	chain = append(chain, remoteIP)

	idx := len(chain) - 1 - trustedProxyCount
	if idx < 0 {
		return remoteIP
	}
	candidate := strings.TrimSpace(chain[idx])
	if net.ParseIP(candidate) == nil {
		return remoteIP
	}
	return candidate
}

// ================================
// 模板执行引擎相关函数
// ================================

// HttpDo 发送HTTP请求（使用全局连接池）
func HttpDo(ctx context.Context, method string, fullURL string, params map[string]string, headers map[string]string, encode string, timeoutMs int) ([]byte, int, error) {
	if timeoutMs <= 0 {
		timeoutMs = 10000
	}
	headers = canonicalizeHTTPHeaders(headers)

	// 设置请求超时
	reqTimeout := time.Duration(timeoutMs) * time.Millisecond
	reqCtx, cancel := context.WithTimeout(ctx, reqTimeout)
	defer cancel()

	var req *http.Request
	var err error

	switch strings.ToUpper(method) {
	case "GET":
		u, parseErr := url.Parse(fullURL)
		if parseErr != nil {
			return nil, 0, fmt.Errorf("解析请求URL失败: %w", parseErr)
		}
		q := u.Query()
		for k, v := range params {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
		req, err = http.NewRequestWithContext(reqCtx, "GET", u.String(), nil)
	default:
		// POST/PUT etc
		if encode == "json" {
			bs, _ := json.Marshal(params)
			req, err = http.NewRequestWithContext(reqCtx, method, fullURL, bytes.NewReader(bs))
			if err == nil {
				if _, ok := headers["Content-Type"]; !ok {
					headers["Content-Type"] = "application/json"
				}
			}
		} else {
			form := url.Values{}
			for k, v := range params {
				form.Set(k, v)
			}
			req, err = http.NewRequestWithContext(reqCtx, method, fullURL, strings.NewReader(form.Encode()))
			if err == nil {
				if _, ok := headers["Content-Type"]; !ok {
					headers["Content-Type"] = "application/x-www-form-urlencoded"
				}
			}
		}
	}
	if err != nil {
		return nil, 0, err
	}

	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := globalHttpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	observeUpstreamResponse(ctx, upstreamOperation(req), resp.StatusCode, string(body))
	if err != nil {
		logUpstreamFailure(ctx, upstreamOperation(req), err, "")
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

// canonicalizeHTTPHeaders normalizes template/header names before defaults are
// added. HTTP header names are case-insensitive; without this step a template
// containing "content-type" could coexist with the default "Content-Type",
// making the eventual value depend on map iteration order.
func canonicalizeHTTPHeaders(headers map[string]string) map[string]string {
	normalized := make(map[string]string, len(headers))
	for key, value := range headers {
		name := http.CanonicalHeaderKey(strings.TrimSpace(key))
		if name == "" {
			continue
		}
		normalized[name] = value
	}
	return normalized
}

// CallExternalAPI 统一外部 API 调用
// 自动处理：超时控制、重试机制、JSON 解析、错误处理
// resultObj 需要传入指针，用于接收反序列化结果
func CallExternalAPI(ctx context.Context, url string, method string, body interface{}, resultObj interface{}) (int, error) {
	var bodyReader io.Reader
	if body != nil {
		bs, err := json.Marshal(body)
		if err != nil {
			return 0, fmt.Errorf("请求体序列化失败: %w", err)
		}
		bodyReader = bytes.NewReader(bs)
	}

	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return 0, fmt.Errorf("创建请求失败: %w", err)
	}

	// 设置默认 Header
	if req.Header == nil {
		req.Header = http.Header{}
	}
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}

	// 执行请求（使用全局连接池）
	resp, err := globalHttpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("请求执行失败: %w", err)
	}
	defer resp.Body.Close()

	// 读取响应体
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, fmt.Errorf("读取响应失败: %w", err)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return resp.StatusCode, &upstreamAPIError{
			Kind:       "http",
			HTTPStatus: http.StatusBadGateway,
			Message:    upstreamMessageFromRaw(string(respBody), fmt.Sprintf("上游HTTP状态异常: %d", resp.StatusCode)),
			Raw:        string(respBody),
		}
	}

	// 如果传入了 resultObj，尝试解析 JSON
	if resultObj != nil && len(respBody) > 0 {
		if err := json.Unmarshal(respBody, resultObj); err != nil {
			// 解析失败不中断，返回原始响应供调用方处理
			return resp.StatusCode, fmt.Errorf("响应 JSON 解析失败: %w", err)
		}
	}

	return resp.StatusCode, nil
}

// CallExternalAPIRaw 发起外部 HTTP 请求并读取原始响应体。
// 非 2xx、超时、读取失败都会返回 error，避免 404/520/HTML 错误页被后续 code=0 误判为成功。
func CallExternalAPIRaw(ctx context.Context, method, reqURL string, headers map[string]string, body io.Reader) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, reqURL, body)
	if err != nil {
		return nil, fmt.Errorf("创建上游请求失败: %w", err)
	}
	// 默认 Content-Type，如果有 headers 则覆盖
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := globalHttpClient.Do(req)
	if err != nil {
		return nil, normalizeUpstreamRequestError(err)
	}
	defer resp.Body.Close()

	respBody, readErr := io.ReadAll(resp.Body)
	observeUpstreamResponse(ctx, upstreamOperation(req), resp.StatusCode, string(respBody))
	if readErr != nil {
		logUpstreamFailure(ctx, upstreamOperation(req), readErr, "")
		return nil, &upstreamAPIError{Kind: "network", HTTPStatus: http.StatusBadGateway, Message: "读取上游响应失败: " + readErr.Error(), Cause: readErr}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, &upstreamAPIError{
			Kind:       "http",
			HTTPStatus: http.StatusBadGateway,
			Message:    upstreamMessageFromRaw(string(respBody), fmt.Sprintf("上游HTTP状态异常: %d", resp.StatusCode)),
			Raw:        string(respBody),
		}
	}
	return respBody, nil
}
