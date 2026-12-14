package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"golang.org/x/sync/singleflight"
)

// 页面查询、论文管理和后台补查使用相同的协议和结算规则。毕业设计有独立的草稿和结算流程。
type youyouStatusSpec struct {
	path         string
	fileKey      string
	readyKey     string
	refundNote   string
	refundReason string
}

var youyouStatusSpecs = map[string]youyouStatusSpec{
	youyouPaperServiceType:            {path: "/api/paper/status/%s", fileKey: "filepath"},
	youyouRewriteDocServiceType:       {path: "/api/rewrite/status/%s", fileKey: "filepath"},
	youyouPolishDocumentServiceType:   {path: "/api/polish/status/%s", fileKey: "filepath"},
	youyouFormatServiceType:           {path: "/api/format/status/%s", fileKey: "filepath"},
	youyouTaskbookServiceType:         {path: "/api/taskbook/status/%s", fileKey: "filename"},
	youyouProposalServiceType:         {path: "/api/proposal/status/%s", fileKey: "filename"},
	youyouInternshipLogServiceType:    {path: "/api/internship/log/status/%s", fileKey: "filename"},
	youyouInternshipWeeklyServiceType: {path: "/api/internship/weekly/status/%s", fileKey: "filename"},
	youyouInternshipReportServiceType: {path: "/api/internship/report/status/%s", fileKey: "filename"},
	youyouLiteratureServiceType:       {path: "/api/literature-review/status/%s", fileKey: "download_url", refundNote: "优优文献综述", refundReason: "文献综述生成失败"},
	youyouPptServiceType:              {path: "/api/ppt/status/%s", fileKey: "download_url", refundNote: "优优答辩PPT", refundReason: "PPT生成失败"},
	"paper_taskbook":                  {path: "/api/paper-management/%s/taskbook-status", readyKey: "has_task_book"},
	"paper_proposal":                  {path: "/api/paper-management/%s/proposal-status", readyKey: "has_proposal"},
}

type youyouTaskStatus struct {
	Raw         []byte
	State       string
	DownloadURL string
}

func youyouTerminal(state string) bool {
	return state == "completed" || state == "failed"
}

func parseYouyouTaskStatus(spec youyouStatusSpec, raw []byte) (youyouTaskStatus, error) {
	var result youyouTaskStatus
	if !gjson.ValidBytes(raw) {
		return result, errors.New("优优任务状态响应格式异常")
	}
	body := gjson.ParseBytes(raw)
	if !body.IsObject() {
		return result, errors.New("优优任务状态响应格式异常")
	}
	result.Raw = raw
	result.State = strings.TrimSpace(body.Get("status").String())
	if spec.readyKey != "" {
		// 补生成的 status 可能指向父论文，只以该附件自己的就绪标记判断完成。
		if body.Get(spec.readyKey).Bool() {
			result.State = "completed"
		} else if result.State != "failed" {
			result.State = "processing"
		}
	} else if result.State == "" {
		return result, errors.New("优优未返回任务状态")
	} else if result.State == "completed" {
		result.DownloadURL = strings.TrimSpace(body.Get(spec.fileKey).String())
		if result.DownloadURL == "" {
			result.DownloadURL = strings.TrimSpace(body.Get("filepath").String())
		}
	}
	return result, nil
}

// 普通轮询和补查都不能把已结算的订单改回处理中，也不能用迟到的成功覆盖失败退款。
func settleYouyouStatus(ctx context.Context, service, taskID string, result youyouTaskStatus) error {
	switch result.State {
	case "completed":
		_, err := db.ExecContext(ctx, `UPDATE lc_study_yy_order SET status = 'completed', download_url = COALESCE(NULLIF(?, ''), download_url)
			WHERE task_id = ? AND service_type = ? AND status NOT IN ('completed','failed') AND refunded = 0`, result.DownloadURL, taskID, service)
		return err
	case "failed":
		spec := youyouStatusSpecs[service]
		if spec.refundNote != "" {
			reason := strings.TrimSpace(gjson.GetBytes(result.Raw, "message").String())
			if reason == "" {
				reason = spec.refundReason
			}
			return refundYouyouByTask(ctx, taskID, service, reason, spec.refundNote)
		}
		_, err := db.ExecContext(ctx, `UPDATE lc_study_yy_order SET status = 'failed'
			WHERE task_id = ? AND service_type = ? AND status NOT IN ('completed','failed') AND refunded = 0`, taskID, service)
		return err
	}
	return nil
}

var youyouStatusFlights singleflight.Group

func syncYouyouTask(ctx context.Context, service, taskID string) (youyouTaskStatus, error) {
	spec, ok := youyouStatusSpecs[service]
	if !ok || taskID == "" || taskID == "." || taskID == ".." {
		return youyouTaskStatus{}, errors.New("无效的优优任务")
	}
	if err := ctx.Err(); err != nil {
		return youyouTaskStatus{}, err
	}
	// 只合并同时在途的查询；串行查询必须能读到最新进度。等待方可随请求取消退出。
	ch := youyouStatusFlights.DoChan(service+":"+taskID, func() (any, error) {
		pollCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		path := fmt.Sprintf(spec.path, url.PathEscape(taskID))
		raw, code, err := doYouyouRequest(pollCtx, http.MethodGet, path, nil, false)
		if err != nil {
			return nil, err
		}
		if code < 200 || code >= 300 {
			return nil, &upstreamAPIError{Kind: "http", HTTPStatus: code, Message: upstreamMessageFromRaw(string(raw), "查询任务状态失败"), Raw: string(raw)}
		}
		result, err := parseYouyouTaskStatus(spec, raw)
		if err != nil {
			return nil, err
		}
		if err := settleYouyouStatus(pollCtx, service, taskID, result); err != nil {
			return nil, errors.New("保存优优任务状态失败，请稍后重试")
		}
		return result, nil
	})
	select {
	case <-ctx.Done():
		return youyouTaskStatus{}, ctx.Err()
	case reply := <-ch:
		if reply.Err != nil {
			return youyouTaskStatus{}, reply.Err
		}
		return reply.Val.(youyouTaskStatus), nil
	}
}

func youyouPollStatusAndSettle(w http.ResponseWriter, r *http.Request, service string) {
	taskID := chiURLParamTrim(r, "taskId")
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}
	result, err := syncYouyouTask(r.Context(), service, taskID)
	if err != nil {
		code := http.StatusBadGateway
		var apiErr *upstreamAPIError
		if errors.As(err, &apiErr) {
			code = upstreamFailureWebCode(int64(apiErr.HTTPStatus))
		}
		sendUpstreamError(w, err, "查询任务状态失败，请稍后重试", code)
		return
	}
	processYouyouJSONResponse(w, result.Raw, http.StatusOK, "查询任务状态失败")
}
