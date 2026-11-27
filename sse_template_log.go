package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	json "github.com/goccy/go-json"
)

type TemplateLogOrderContext struct {
	Yid  string
	User string
	Pass string
}

func proxyTemplateOrderLogSSE(ctx context.Context, w http.ResponseWriter, huoyuanRow *HuoyuanRow, tpl ApiTemplate, respMapCfg *RespMapConfig, order TemplateLogOrderContext) (resultErr error) {
	defer func() {
		if resultErr != nil {
			logUpstreamFailure(ctx, "template.log.sse", resultErr, "")
		}
	}()
	sw, err := NewSSEWriter(w)
	if err != nil {
		return err
	}

	req, err := buildTemplateOrderLogRequest(ctx, huoyuanRow, tpl, order)
	if err != nil {
		_ = writeTemplateLogData(sw, map[string]string{"content": "构造日志请求失败"})
		return err
	}

	resp, err := DoUpstreamSSEHTTPRequest(req)
	if err != nil {
		_ = writeTemplateLogData(sw, map[string]string{"content": upstreamErrorMessage(err, "连接上游日志服务器失败")})
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(resp.Body)
		observeUpstreamResponse(ctx, upstreamOperation(req), resp.StatusCode, string(body))
		msg := upstreamMessageFromRaw(string(body), fmt.Sprintf("上游日志流HTTP异常：%d", resp.StatusCode))
		_ = writeTemplateLogData(sw, map[string]string{"content": msg})
		return &upstreamAPIError{Kind: "http", HTTPStatus: http.StatusBadGateway, Message: msg, Raw: string(body)}
	}

	timeField := "t"
	contentField := "msg"
	if respMapCfg != nil && respMapCfg.TimeField != "" {
		timeField = respMapCfg.TimeField
	}
	if respMapCfg != nil && respMapCfg.ContentField != "" {
		contentField = respMapCfg.ContentField
	}

	return ProxyReaderToSSE(ctx, sw, resp.Body, SSEProxyOptions{
		HeartbeatInterval: defaultSSEHeartbeatInterval,
		HeartbeatComment:  true,
		ErrorEvent:        "error",
		TransformLine: func(line []byte) ([]byte, bool, error) {
			text := strings.TrimSpace(string(line))
			if !strings.HasPrefix(text, "data:") {
				return nil, false, nil
			}
			logItem := parseStreamKVLog(text, timeField, contentField)
			if logItem["content"] == "" {
				return nil, false, nil
			}
			bs, _ := json.Marshal(logItem)
			return []byte(fmt.Sprintf("data: %s\n\n", bs)), true, nil
		},
	})
}

func buildTemplateOrderLogRequest(ctx context.Context, huoyuanRow *HuoyuanRow, tpl ApiTemplate, order TemplateLogOrderContext) (*http.Request, error) {
	replacer := strings.NewReplacer(
		"@Huoyuan.pass", huoyuanRow.Pass,
		"@Huoyuan.user", huoyuanRow.User,
		"@Order.yid", order.Yid,
		"@Order.user", order.User,
		"@Order.pass", order.Pass,
	)

	reqPath := replacer.Replace(SafeStr(tpl.Path))
	fullURL := huoyuanRow.URL + reqPath
	if strings.HasPrefix(reqPath, "http") {
		fullURL = reqPath
	}

	reqMethod := strings.ToUpper(SafeStr(tpl.Method))
	if reqMethod == "" {
		reqMethod = "GET"
	}

	reqDataStr := replacer.Replace(SafeStr(tpl.ParamsJSON))
	encodeType := SafeStr(tpl.Encode)

	var reqBody io.Reader
	if reqMethod == "GET" || encodeType == "query" {
		if reqDataStr != "" {
			var params map[string]interface{}
			if err := json.Unmarshal([]byte(reqDataStr), &params); err == nil {
				query := []string{}
				for k, v := range params {
					query = append(query, fmt.Sprintf("%s=%v", k, v))
				}
				if len(query) > 0 {
					if strings.Contains(fullURL, "?") {
						fullURL += "&" + strings.Join(query, "&")
					} else {
						fullURL += "?" + strings.Join(query, "&")
					}
				}
			}
		}
	} else if reqMethod == "POST" || reqMethod == "PUT" {
		if encodeType == "form" && reqDataStr != "" {
			var params map[string]interface{}
			if err := json.Unmarshal([]byte(reqDataStr), &params); err == nil {
				formQuery := []string{}
				for k, v := range params {
					formQuery = append(formQuery, fmt.Sprintf("%s=%v", k, v))
				}
				reqBody = strings.NewReader(strings.Join(formQuery, "&"))
			} else {
				reqBody = strings.NewReader(reqDataStr)
			}
		} else {
			reqBody = bytes.NewBufferString(reqDataStr)
		}
	}

	req, err := http.NewRequestWithContext(ctx, reqMethod, fullURL, reqBody)
	if err != nil {
		return nil, err
	}
	if reqMethod == "POST" || reqMethod == "PUT" {
		if encodeType == "form" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	req.Header.Set("Accept", "text/event-stream")
	return req, nil
}

func writeTemplateLogData(sw *SSEWriter, data interface{}) error {
	bs, _ := json.Marshal(data)
	return sw.RawString(fmt.Sprintf("data: %s\n\n", bs))
}
