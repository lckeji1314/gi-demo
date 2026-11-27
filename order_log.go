package main

import (
	"context"
	"fmt"
	json "github.com/json-iterator/go"
	"github.com/tidwall/gjson"
	"net/http"
	"strings"
	"time"
)

func insertOrderOpLog(uid int64, oid string, remarks string) {
	entry := OrderLogEntry{
		UID:       uid,
		OID:       oid,
		Remarks:   remarks,
		CreatedAt: time.Now(),
	}

	select {
	case orderLogQueue <- entry:
		return
	default:
	}

	timer := time.NewTimer(50 * time.Millisecond)
	defer timer.Stop()

	select {
	case orderLogQueue <- entry:
		return
	case <-timer.C:
		if SyncLog != nil {
			SyncLog.With("task_type", "order_sync").Warnf("订单日志队列已满，丢弃日志 uid=%d oid=%s", uid, oid)
		}
		return
	}
}

func queryLogHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oid string `json:"oid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	requestUID := mustGetUID(r)

	userInfo, err := queryUserInfoByUID(requestUID)
	if err != nil || userInfo == nil {
		sendError(w, "用户不存在", 401)
		return
	}
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	type OrderLogRow struct {
		Yid string `db:"yid"`
		Hid string `db:"hid"`
		UID int64  `db:"uid"`
	}
	var order OrderLogRow
	err = db.Get(&order, "SELECT yid, hid, uid FROM lc_study_order WHERE oid = ? LIMIT 1", payload.Oid)
	if err != nil || order.Yid == "" {
		sendError(w, "订单不存在", 404)
		return
	}

	orderUIDStr := ""
	if order.UID != 0 {
		orderUIDStr = fmt.Sprintf("%d", order.UID)
	}
	if !isAdmin && orderUIDStr != fmt.Sprintf("%d", requestUID) {
		sendError(w, "权限不足，无法查看他人的订单日志", 403)
		return
	}

	hidStr := order.Hid

	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), hidStr)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendError(w, "货源配置不存在", 404)
		return
	}

	tplPtr, err := GetTemplateCached(hidStr, "query_log")
	if err != nil || tplPtr == nil {
		sendError(w, "未找到日志查询模板", 404)
		return
	}
	tpl := *tplPtr

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"url":  huoyuanRow.URL,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		},
		Order: map[string]interface{}{
			"yid": order.Yid,
		},
		Input:    map[string]interface{}{},
		Ddremark: nil,
	}

	var timeoutDuration time.Duration = 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeoutDuration)
	defer cancel()

	result, err := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)
	if err != nil {
		sendUpstreamError(w, err, "操作失败", 500)
		return
	}

	respStr := result["raw"].(string)
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

	isSuccess, apiMessage, _ := ParseAPIResponse(respStr, respMapCfg, cb)

	// --- 严格模板驱动区 ---
	formattedLogs := make([]map[string]interface{}, 0)

	if respMapCfg != nil && respMapCfg.Map != nil {
		// 必须在模板中显式配置了 "logs" 路径，否则直接跳过处理
		if logsPath, ok := respMapCfg.Map["logs"]; ok && logsPath != "" {
			logsResult := gjson.Get(respStr, logsPath)

			// 严格判断提取出来的是否为数组
			if logsResult.IsArray() {
				for _, item := range logsResult.Array() {
					if logObj, ok := item.Value().(map[string]interface{}); ok {
						formattedLogs = append(formattedLogs, formatLogItem(logObj, respMapCfg))
					}
				}
			}
		}
	}
	// --- 严格模板驱动区结束 ---

	if isSuccess {
		sendSuccess(w, formattedLogs, firstNonEmpty(apiMessage, "查询成功"))
	} else {
		sendError(w, firstNonEmpty(apiMessage, "查询失败"), 500)
	}
}

// parseStreamKVLog 专门解析上游传来的 KV 格式日志

func parseStreamKVLog(rawData string, timeField string, contentField string) map[string]interface{} {
	rawData = strings.TrimPrefix(rawData, "data:")
	rawData = strings.TrimSpace(rawData)

	tPrefix := timeField + "="
	msgPrefix := contentField + "="

	var timeVal, msgVal string

	// 1. 提取时间
	if timeField != "" {
		tIdx := strings.Index(rawData, tPrefix)
		if tIdx != -1 {
			start := tIdx + len(tPrefix)
			if start+19 <= len(rawData) {
				timeVal = rawData[start : start+19]
			} else {
				timeVal = rawData[start:]
			}
		}
	}

	// 2. 提取内容 (直接截取 msg= 后面的所有内容)
	if contentField != "" {
		msgIdx := strings.Index(rawData, msgPrefix)
		if msgIdx != -1 {
			msgVal = rawData[msgIdx+len(msgPrefix):]
		}
	}

	return map[string]interface{}{
		"time":    strings.TrimSpace(timeVal),
		"content": strings.TrimSpace(msgVal),
	}
}

func queryLogStreamHandler(w http.ResponseWriter, r *http.Request) {
	oid := strings.TrimSpace(r.URL.Query().Get("oid"))
	if oid == "" {
		http.Error(w, "订单ID不能为空", http.StatusBadRequest)
		return
	}

	// ================= 1. 权限与订单基础信息 =================
	requestUID := mustGetUID(r)
	userInfo, err := queryUserInfoByUID(requestUID)
	if err != nil || userInfo == nil {
		http.Error(w, "用户不存在", http.StatusUnauthorized)
		return
	}
	isAdmin := hasRole(userInfo["roles"], "role_admin")

	var order OrderRow
	err = db.Get(&order, "SELECT yid, hid, uid, user, pass FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	if err != nil || order.Yid == "" {
		http.Error(w, "订单不存在", http.StatusNotFound)
		return
	}

	orderUIDStr := fmt.Sprintf("%d", order.UID)
	if !isAdmin && orderUIDStr != fmt.Sprintf("%d", requestUID) {
		http.Error(w, "权限不足", http.StatusForbidden)
		return
	}

	hidStr := order.Hid

	// ================= 2. 获取货源配置与模板配置 =================
	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), hidStr)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		http.Error(w, "货源配置不存在", http.StatusNotFound)
		return
	}

	tplPtr, err := GetTemplateCached(hidStr, "query_log")
	if err != nil || tplPtr == nil {
		http.Error(w, "未找到日志查询模板", http.StatusNotFound)
		return
	}
	tpl := *tplPtr
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

	// ================= 3. 统一 SSE 工具代理上游日志流 =================
	_ = proxyTemplateOrderLogSSE(r.Context(), w, huoyuanRow, tpl, respMapCfg, TemplateLogOrderContext{
		Yid:  order.Yid,
		User: order.User,
		Pass: order.Pass,
	})
}
