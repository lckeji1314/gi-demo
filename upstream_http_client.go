package main

import "net/http"

var upstreamSSEHTTPClient = &http.Client{Transport: globalHttpClient.Transport}

// upstreamUploadHTTPClient 用于上传 / 解析 / 降重等耗时上游请求，不使用 globalHttpClient 的 30 秒死超时。
// 复用同一套 Transport 连接池，实际超时由调用方传入的 request context 控制。
var upstreamUploadHTTPClient = &http.Client{Transport: globalHttpClient.Transport}

// DoUpstreamHTTPRequest 是所有上游 HTTP 请求的薄封装入口。
// 业务代码不直接操作 globalHttpClient.Do 时，后续才能统一增加超时、日志、限流、HTML 错误页识别等策略。
func DoUpstreamHTTPRequest(req *http.Request) (*http.Response, error) {
	resp, err := globalHttpClient.Do(req)
	if err != nil {
		return nil, normalizeUpstreamRequestError(err)
	}
	return resp, nil
}

// DoUpstreamSSEHTTPRequest 用于 SSE / 长连接上游请求，不使用 globalHttpClient 的 30 秒超时。
// 仍复用同一套 Transport 连接池，取消和断开由 request context 控制。
func DoUpstreamSSEHTTPRequest(req *http.Request) (*http.Response, error) {
	resp, err := upstreamSSEHTTPClient.Do(req)
	if err != nil {
		return nil, normalizeUpstreamRequestError(err)
	}
	return resp, nil
}
