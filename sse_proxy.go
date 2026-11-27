package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

type SSEProxyOptions struct {
	HeartbeatInterval time.Duration
	HeartbeatEvent    string
	HeartbeatData     func() interface{}
	HeartbeatComment  bool
	ErrorEvent        string
	TransformLine     func([]byte) ([]byte, bool, error)
}

type sseProxyLine struct {
	data []byte
	err  error
}

// ProxyHTTPResponseAsSSE 将上游已经建立成功的流式响应透传给前端。
// Header、Flush、断开检测、心跳和错误事件统一走 SSEWriter，避免各 handler 自己重复实现 SSE 细节。
func ProxyHTTPResponseAsSSE(ctx context.Context, w http.ResponseWriter, respBody io.Reader) error {
	sw, err := NewSSEWriter(w)
	if err != nil {
		return err
	}
	return ProxyReaderToSSE(ctx, sw, respBody, SSEProxyOptions{
		// 原样透传上游 SSE 时不主动插入 heartbeat，避免在上游多行事件中间插入空行导致浏览器提前派发事件。
		HeartbeatEvent: "",
		ErrorEvent:     "error",
	})
}

func ProxyReaderToSSE(ctx context.Context, sw *SSEWriter, respBody io.Reader, opts SSEProxyOptions) error {
	if sw == nil {
		return fmt.Errorf("SSE not supported")
	}
	if respBody == nil {
		return nil
	}
	if opts.HeartbeatInterval <= 0 {
		opts.HeartbeatInterval = defaultSSEHeartbeatInterval
	}
	if opts.ErrorEvent == "" {
		opts.ErrorEvent = "error"
	}

	lineCh := make(chan sseProxyLine, 1)
	go func() {
		reader := bufio.NewReader(respBody)
		for {
			line, readErr := reader.ReadBytes('\n')
			if len(line) > 0 {
				select {
				case lineCh <- sseProxyLine{data: line}:
				case <-ctx.Done():
					return
				}
			}
			if readErr != nil {
				select {
				case lineCh <- sseProxyLine{err: readErr}:
				case <-ctx.Done():
				}
				return
			}
		}
	}()

	heartbeat := time.NewTicker(opts.HeartbeatInterval)
	defer heartbeat.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-heartbeat.C:
			if opts.HeartbeatComment {
				sw.KeepAlive()
			} else if opts.HeartbeatEvent != "" {
				data := interface{}(map[string]string{"time": time.Now().Format("2006-01-02 15:04:05")})
				if opts.HeartbeatData != nil {
					data = opts.HeartbeatData()
				}
				if err := sw.WriteEvent(opts.HeartbeatEvent, data); err != nil {
					return err
				}
			}
		case item := <-lineCh:
			if item.err != nil {
				if item.err == io.EOF {
					return nil
				}
				if opts.ErrorEvent != "" {
					logUpstreamFailure(ctx, "sse.read", item.err, "")
					_ = sw.WriteEvent(opts.ErrorEvent, map[string]string{"message": upstreamNetworkMessage(item.err, "读取上游响应失败")})
				}
				return item.err
			}
			line := item.data
			sendLine := true
			var err error
			if opts.TransformLine != nil {
				line, sendLine, err = opts.TransformLine(line)
				if err != nil {
					if opts.ErrorEvent != "" {
						logUpstreamFailure(ctx, "sse.transform", err, "")
						_ = sw.WriteEvent(opts.ErrorEvent, map[string]string{"message": upstreamInvalidMessage})
					}
					return err
				}
			}
			if sendLine && len(line) > 0 {
				if err := sw.Raw(line); err != nil {
					return err
				}
			}
		}
	}
}

func ProxyUpstreamSSE(ctx context.Context, w http.ResponseWriter, req *http.Request, platform string) error {
	resp, err := DoUpstreamSSEHTTPRequest(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		respBody, _ := io.ReadAll(resp.Body)
		return &upstreamAPIError{
			Kind:       "http",
			HTTPStatus: http.StatusBadGateway,
			Message:    upstreamMessageFromRaw(string(respBody), fmt.Sprintf("%sSSE HTTP状态异常: %d", platform, resp.StatusCode)),
			Raw:        string(respBody),
		}
	}
	return ProxyHTTPResponseAsSSE(ctx, w, resp.Body)
}
