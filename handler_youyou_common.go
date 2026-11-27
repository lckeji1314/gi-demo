package main

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/tidwall/gjson"
)

// ================================
// 优优系列 status/download 通用模板
// 各业务（润色/文献/PPT/降重/开题…）的状态轮询与文件下载骨架完全一致，
// 差异仅在：上游路径、service_type、下载地址取值字段、failed 是否退款、文件名规则。
// 用下面两个函数 + 选项结构承接差异，各 handler 只需传参调用，消除大段复制粘贴。
// ================================

// youyouStatusOptions 状态轮询的差异参数。
type youyouStatusOptions struct {
	// ServiceType 本地订单 service_type 域（completed 回写 / failed 退款均限定在此域内）
	ServiceType string
	// UpstreamPath 上游状态路径前缀，taskID 会拼在其后，如 "/api/polish/status/"
	UpstreamPath string
	// DownloadURLKeys completed 时按顺序尝试从响应体取下载地址的字段名，
	// 取到第一个非空即用。如 ["filepath"] 或 ["download_url", "filepath"]
	DownloadURLKeys []string
	// RefundOnFailed failed 时是否自动退款（润色类无失败退款传 false）
	RefundOnFailed bool
	// RefundReason 上游未给 message 时的默认退款理由
	RefundReason string
	// RefundBillNote 退款账单备注，如 "优优文献综述"
	RefundBillNote string
}

// youyouPollStatusAndSettle 通用状态轮询：查上游状态，completed 回写下载地址，
// failed（若开启）幂等退款，最后透传上游 JSON 给前端。
func youyouPollStatusAndSettle(w http.ResponseWriter, r *http.Request, opt youyouStatusOptions) {
	ctx := r.Context()
	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	resp, status, err := doYouyouRequest(ctx, http.MethodGet, opt.UpstreamPath+taskID, nil, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		sendError(w, upstreamMessageFromRaw(string(resp), "查询任务状态失败"), upstreamFailureWebCode(int64(status)))
		return
	}

	bodyStr := string(resp)
	taskStatus := strings.TrimSpace(gjson.Get(bodyStr, "status").String())
	switch taskStatus {
	case "completed":
		downloadURL := ""
		for _, k := range opt.DownloadURLKeys {
			if v := strings.TrimSpace(gjson.Get(bodyStr, k).String()); v != "" {
				downloadURL = v
				break
			}
		}
		_, _ = db.ExecContext(ctx,
			"UPDATE lc_study_yy_order SET status = 'completed', download_url = ? WHERE task_id = ? AND service_type = ?",
			downloadURL, taskID, opt.ServiceType)
	case "failed":
		if opt.RefundOnFailed {
			reason := strings.TrimSpace(gjson.Get(bodyStr, "message").String())
			if reason == "" {
				reason = opt.RefundReason
			}
			_ = refundYouyouByTask(ctx, taskID, opt.ServiceType, reason, opt.RefundBillNote)
		}
	}

	var data interface{}
	if gjson.Valid(bodyStr) {
		data = gjson.Parse(bodyStr).Value()
	}
	sendSuccess(w, data, "成功")
}

// youyouDownloadOptions 文件下载的差异参数。
type youyouDownloadOptions struct {
	// ServiceType 归属校验时限定的 service_type 域
	ServiceType string
	// UpstreamPath 上游下载路径前缀，taskID 拼在其后，如 "/api/polish/download/"
	UpstreamPath string
	// BuildFileName 根据订单 title 生成下载文件名（title 已 Trim，空时以 taskID 兜底）
	BuildFileName func(title string) string
}

// youyouDownloadBinary 通用文件下载代理：校验订单归属，透传上游二进制，
// 校验 PK 文件头（docx），设置下载响应头。
func youyouDownloadBinary(w http.ResponseWriter, r *http.Request, opt youyouDownloadOptions) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	// 归属校验：订单 uid 必须等于当前用户（管理员 youyouAdminUID 放行），service_type 域内。
	var order struct {
		UID   int64  `db:"uid"`
		Title string `db:"title"`
	}
	if err := db.GetContext(ctx, &order,
		"SELECT uid, title FROM lc_study_yy_order WHERE task_id = ? AND service_type = ? LIMIT 1",
		taskID, opt.ServiceType); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权下载该文件", 403)
		return
	}

	respBody, status, err := doYouyouRequest(ctx, http.MethodGet, opt.UpstreamPath+taskID, nil, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	// docx 文件以 "PK" 开头；否则上游返回的是 JSON 错误，透传其 msg。
	if status < http.StatusOK || status >= http.StatusMultipleChoices ||
		len(respBody) < 2 || respBody[0] != 'P' || respBody[1] != 'K' {
		sendError(w, upstreamMessageFromRaw(string(respBody), "文件下载失败或尚未生成"), upstreamFailureWebCode(int64(status)))
		return
	}

	title := strings.TrimSpace(order.Title)
	if title == "" {
		title = taskID
	}
	fileName := opt.BuildFileName(title)
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", buildAttachmentDisposition(fileName))
	w.Header().Set("Content-Length", strconv.Itoa(len(respBody)))
	_, _ = w.Write(respBody)
}
