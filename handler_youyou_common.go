package main

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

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
