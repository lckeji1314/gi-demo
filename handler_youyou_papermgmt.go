package main

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// ================================
// 优优 论文管理：任务书 / 开题报告 事后付费补生成 + 状态轮询
// 对齐 vendor React PaperManagement：completed 的论文可付费补生成任务书/开题，
// 已生成则直接可下载（不重复扣费）。
//
// ROUTES（由控制器集中注册到 /youyou 路由组）：
//   sub.Post("/paper-management/{taskId}/generate-taskbook", ...youyouPaperTaskbookGenerateHandler)
//   sub.Post("/paper-management/{taskId}/generate-proposal", ...youyouPaperProposalGenerateHandler)
//   sub.Get ("/paper-management/{taskId}/taskbook-status",   ...youyouPaperTaskbookStatusHandler)
//   sub.Get ("/paper-management/{taskId}/proposal-status",   ...youyouPaperProposalStatusHandler)
// 任务书/开题单价复用 /youyou/config 的 prices.taskbook / prices.proposal（已 × 用户费率）。
// ================================

// youyouPaperMgmtOwnedTaskID 校验 taskId 归属当前用户（管理员放行），返回论文标题。
func youyouPaperMgmtOwnedTaskID(w http.ResponseWriter, r *http.Request) (taskID, title string, ok bool) {
	taskID = chiURLParamTrim(r, "taskId")
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return "", "", false
	}
	uid := mustGetUID(r)
	var order struct {
		UID   int64  `db:"uid"`
		Title string `db:"title"`
	}
	if err := db.GetContext(r.Context(), &order,
		"SELECT uid, title FROM lc_study_yy_order WHERE task_id = ? AND service_type = ? LIMIT 1",
		taskID, youyouPaperServiceType); err != nil {
		sendError(w, "订单不存在", 404)
		return "", "", false
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权操作该任务", 403)
		return "", "", false
	}
	return taskID, order.Title, true
}

func chiURLParamTrim(r *http.Request, key string) string {
	return strings.TrimSpace(chi.URLParam(r, key))
}

// youyouPaperGenerateDoc 任务书/开题 补生成公共逻辑。
// docType: "taskbook" | "proposal"；statusPath/generatePath 为上游路径段；
// hasField 为上游 status 里"已生成"标志字段（has_task_book / has_proposal）；
// priceOf 取单价；logName 账务日志名。
func youyouPaperGenerateDoc(w http.ResponseWriter, r *http.Request, docType, statusSeg, generateSeg, hasField, logName string,
	priceOf func(*YouyouPriceConfig) decimal.Decimal) {
	taskID, title, ok := youyouPaperMgmtOwnedTaskID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	uid := mustGetUID(r)

	// 已生成则直接返回成功，不重复扣费（对齐 vendor PHP）。
	if resp, code, err := doYouyouRequest(ctx, http.MethodGet, "/api/paper-management/"+taskID+"/"+statusSeg, nil, false); err == nil &&
		code >= http.StatusOK && code < http.StatusMultipleChoices {
		if gjson.GetBytes(resp, hasField).Bool() {
			sendSuccess(w, map[string]interface{}{"task_id": taskID, "already": true}, "已生成")
			return
		}
	}

	// 计价（基础价 × 用户费率），预检本地余额。
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	rate := getYouyouUserRate(ctx, uid)
	base := priceOf(cfg)
	priceDec := base.Mul(rate)
	if priceDec.GreaterThan(decimal.Zero) {
		money, merr := getUserMoneyDecimal(ctx, uid)
		if merr != nil {
			sendError(w, "查询用户信息失败", 500)
			return
		}
		if money.LessThan(priceDec) {
			sendError(w, "余额不足，需要 "+FormatPrice(priceDec, ctx)+" "+GetCurrencyName(ctx), 400)
			return
		}
	}

	// 调上游补生成；失败不扣费。
	resp, code, err := doYouyouRequest(ctx, http.MethodPost, "/api/paper-management/"+taskID+"/"+generateSeg, nil, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	if code < http.StatusOK || code >= http.StatusMultipleChoices {
		sendError(w, upstreamMessageFromRaw(string(resp), "生成失败"), upstreamFailureWebCode(int64(code)))
		return
	}

	// 上游已接受：扣费 + 落单（service_type 用 docType，task_id 沿用论文 task_id）。
	_, _ = chargeYouyouAfterSuccess(ctx, uid, docType, taskID, title, 0, base, rate, priceDec, "", true, logName)
	sendSuccess(w, map[string]interface{}{"task_id": taskID}, "生成请求已提交")
}

// youyouPaperTaskbookGenerateHandler POST /youyou/paper-management/{taskId}/generate-taskbook
func youyouPaperTaskbookGenerateHandler(w http.ResponseWriter, r *http.Request) {
	// service_type 用 paper_taskbook 隔离：避免被独立任务书页(service_type='taskbook')的历史捡起后
	// 拿论文 task_id 去轮询 /api/taskbook/status 而 404（论文管理页补生成走 paper-management 体系）。
	youyouPaperGenerateDoc(w, r, "paper_taskbook", "taskbook-status", "generate-taskbook", "has_task_book", "优优论文管理-生成任务书",
		func(c *YouyouPriceConfig) decimal.Decimal { return c.TaskBook })
}

// youyouPaperProposalGenerateHandler POST /youyou/paper-management/{taskId}/generate-proposal
func youyouPaperProposalGenerateHandler(w http.ResponseWriter, r *http.Request) {
	youyouPaperGenerateDoc(w, r, "paper_proposal", "proposal-status", "generate-proposal", "has_proposal", "优优论文管理-生成开题报告",
		func(c *YouyouPriceConfig) decimal.Decimal { return c.Proposal })
}

// youyouPaperDocStatusProxy 透传上游 taskbook-status / proposal-status（前端轮询用）。
func youyouPaperDocStatusProxy(w http.ResponseWriter, r *http.Request, statusSeg string) {
	taskID, _, ok := youyouPaperMgmtOwnedTaskID(w, r)
	if !ok {
		return
	}
	resp, code, err := doYouyouRequest(r.Context(), http.MethodGet, "/api/paper-management/"+taskID+"/"+statusSeg, nil, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	processYouyouJSONResponse(w, resp, code, "查询状态失败")
}

// youyouPaperTaskbookStatusHandler GET /youyou/paper-management/{taskId}/taskbook-status
func youyouPaperTaskbookStatusHandler(w http.ResponseWriter, r *http.Request) {
	youyouPaperDocStatusProxy(w, r, "taskbook-status")
}

// youyouPaperProposalStatusHandler GET /youyou/paper-management/{taskId}/proposal-status
func youyouPaperProposalStatusHandler(w http.ResponseWriter, r *http.Request) {
	youyouPaperDocStatusProxy(w, r, "proposal-status")
}
