package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

// UpstreamPlatformAdapter 是各平台 handler 后续统一迁移的适配器接口。
// 当前先提供稳定抽象和 JSONPath 默认实现，避免一次性大改所有平台导致业务风险。
type UpstreamPlatformAdapter interface {
	BuildRequest(ctx context.Context, action string, payload map[string]interface{}) (*http.Request, error)
	ParseSuccess(raw string) bool
	ParseMessage(raw string) string
	ParseOrderID(raw string) string
	ParseRefundCount(raw string) int
}

type JSONPathUpstreamAdapter struct {
	SuccessPath   string
	SuccessValues []string
	MessagePaths  []string
	OrderIDPath   string
	RefundPath    string
}

func (a JSONPathUpstreamAdapter) ParseSuccess(raw string) bool {
	path := strings.TrimSpace(a.SuccessPath)
	if path == "" {
		path = "code"
	}
	val := gjson.Get(raw, path)
	if !val.Exists() || val.Type == gjson.Null {
		return false
	}
	actual := strings.TrimSpace(val.String())
	if len(a.SuccessValues) == 0 {
		a.SuccessValues = []string{"0", "1", "true", "success"}
	}
	for _, success := range a.SuccessValues {
		if strings.EqualFold(actual, strings.TrimSpace(success)) {
			return true
		}
	}
	return false
}

func (a JSONPathUpstreamAdapter) ParseMessage(raw string) string {
	return firstNonEmpty(upstreamMessageFromPaths(raw, a.MessagePaths...), "上游操作失败")
}

func (a JSONPathUpstreamAdapter) ParseOrderID(raw string) string {
	for _, path := range []string{a.OrderIDPath, "data.oid", "data.id", "oid", "id", "order_id", "data.order_id"} {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		if result := gjson.Get(raw, path); result.Exists() && result.Type != gjson.Null {
			if id := strings.TrimSpace(result.String()); id != "" {
				return id
			}
		}
	}
	return ""
}

func (a JSONPathUpstreamAdapter) ParseRefundCount(raw string) int {
	for _, path := range []string{a.RefundPath, "data.count", "data.refund_count", "count", "refund_count"} {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		if result := gjson.Get(raw, path); result.Exists() && result.Type != gjson.Null {
			if result.Type == gjson.Number {
				return int(result.Int())
			}
			if n, err := strconv.Atoi(strings.TrimSpace(result.String())); err == nil {
				return n
			}
		}
	}
	return 0
}

func (a JSONPathUpstreamAdapter) BuildRequest(ctx context.Context, action string, payload map[string]interface{}) (*http.Request, error) {
	return nil, fmt.Errorf("JSONPathUpstreamAdapter BuildRequest 未实现，请使用具体平台 adapter")
}
