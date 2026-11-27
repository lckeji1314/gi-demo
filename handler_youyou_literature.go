package main

import (
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// ================================
// 优优 文献综述（literature review）
// 复用 handler_youyou.go 的 doYouyouRequest / computeYouyouPrice / chargeYouyouAfterSuccess /
// refundYouyouByTask 等基础设施。镜像论文试点 handler_youyou_paper.go。
// 上游协议见 uuwrite.com：关键词/搜索同步透传(无计费)，生成异步(成功后按千字计费)，
// 状态轮询(service_type 域内)，failed 自动退款(refundYouyouByTask)，下载二进制代理，历史本地查询。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   sub.Post("/literature/keywords", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureKeywordsHandler))))
//   sub.Post("/literature/search", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureSearchHandler))))
//   sub.Post("/literature/search-english", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureSearchEnglishHandler))))
//   sub.Post("/literature/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureGenerateHandler))))
//   sub.Get("/literature/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureStatusHandler))))
//   sub.Get("/literature/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureDownloadHandler))))
//   sub.Get("/literature/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureHistoryHandler))))
//   sub.Delete("/literature/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureDeleteHandler))))
//
// 注：/literature/download 走文件二进制透传，需在 main.go 的 skipGzipFilePrefixes 加入
//     "/api/youyou/literature/download"（由控制器统一处理，本文件仅声明）。

// youyouLiteratureServiceType 文献综述订单的 service_type（计费/状态/历史/退款全部按此过滤）。
const youyouLiteratureServiceType = "literature"

// ================================
// 1. 关键词（同步，无计费）
// ================================

func youyouLiteratureKeywordsHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	resp, status, err := doYouyouRequest(r.Context(), http.MethodPost, "/api/literature-review/keywords", body, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	processYouyouJSONResponse(w, resp, status, "关键词生成失败")
}

// ================================
// 2. 搜索中文文献（同步，无计费）
// ================================

func youyouLiteratureSearchHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	resp, status, err := doYouyouRequest(r.Context(), http.MethodPost, "/api/literature-review/search", body, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	processYouyouJSONResponse(w, resp, status, "文献搜索失败")
}

// ================================
// 3. 搜索英文文献（同步，无计费）
// ================================

func youyouLiteratureSearchEnglishHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	resp, status, err := doYouyouRequest(r.Context(), http.MethodPost, "/api/literature-review/search-english", body, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	processYouyouJSONResponse(w, resp, status, "英文文献搜索失败")
}

// ================================
// 4. 生成（异步，上游成功后才扣费落单）
// ================================

// youyouLiteratureGenerateReq 综述生成请求参数。透传给上游，同时用于本地按千字计费。
// selected_literature 透传上游，本地不解析。
type youyouLiteratureGenerateReq struct {
	Title              string          `json:"title" validate:"required"`
	WordCount          int             `json:"word_count" validate:"required"`
	SelectedLiterature json.RawMessage `json:"selected_literature"`
}

func youyouLiteratureGenerateHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}
	var req youyouLiteratureGenerateReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：标题和字数不能为空", 400)
		return
	}
	if req.WordCount <= 0 {
		sendError(w, "字数必须大于 0", 400)
		return
	}

	// 计费预算（上游成功后才真正扣费）：(字数/1000)×文献综述单价 ×用户费率。
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq := YouyouPriceReq{
		Service:   youyouLiteratureServiceType,
		WordCount: req.WordCount,
	}
	priceDec := computeYouyouPrice(cfg, priceReq, rate)
	base := computeYouyouPrice(cfg, priceReq, decimal.NewFromInt(1))

	// 预检余额（真正扣费仍走 chargeYouyouAfterSuccess 的相对值事务，避免并发超扣）。
	if priceDec.GreaterThan(decimal.Zero) {
		userMoney, merr := getUserMoneyDecimal(ctx, uid)
		if merr != nil {
			sendError(w, "查询用户信息失败", 500)
			return
		}
		if userMoney.LessThan(priceDec) {
			sendError(w, "余额不足，需要 "+FormatPrice(priceDec, ctx)+" "+GetCurrencyName(ctx), 400)
			return
		}
	}

	// 调用上游（透传原始 body）。上游失败一律不扣费。
	resp, status, err := doYouyouRequest(ctx, http.MethodPost, "/api/literature-review/generate", bodyBytes, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendError(w, upstreamMessageFromRaw(bodyStr, "文献综述任务创建失败"), upstreamFailureWebCode(int64(status)))
		return
	}

	// 上游已接受，落单 + 扣费（status=processing）。failed 时由状态轮询触发 refundYouyouByTask 退款。
	_, _ = chargeYouyouAfterSuccess(ctx, uid, youyouLiteratureServiceType, taskID, req.Title,
		req.WordCount, base, rate, priceDec, "", false, "优优文献综述")

	sendSuccess(w, map[string]interface{}{"task_id": taskID}, "已提交生成任务")
}

// ================================
// 5. 状态（轮询，completed 回写下载地址；failed 自动退款）
// ================================

func youyouLiteratureStatusHandler(w http.ResponseWriter, r *http.Request) {
	// completed 回写下载地址（download_url 优先、filepath 兜底）；failed 幂等退款。
	youyouPollStatusAndSettle(w, r, youyouStatusOptions{
		ServiceType:     youyouLiteratureServiceType,
		UpstreamPath:    "/api/literature-review/status/",
		DownloadURLKeys: []string{"download_url", "filepath"},
		RefundOnFailed:  true,
		RefundReason:    "文献综述生成失败",
		RefundBillNote:  "优优文献综述",
	})
}

// ================================
// 6. 下载（二进制代理，校验 PK 头，校验归属）
// ================================

func youyouLiteratureDownloadHandler(w http.ResponseWriter, r *http.Request) {
	youyouDownloadBinary(w, r, youyouDownloadOptions{
		ServiceType:  youyouLiteratureServiceType,
		UpstreamPath: "/api/literature-review/download/",
		BuildFileName: func(title string) string {
			return "文献综述-" + title + ".docx"
		},
	})
}

// ================================
// 7. 历史（本地 lc_study_yy_order，分页，最新在前，普通用户仅看自己）
// ================================

func youyouLiteratureHistoryHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	_, pageSize, offset := getPageParams(r)

	where := "service_type = ?"
	args := []interface{}{youyouLiteratureServiceType}
	if uid != youyouAdminUID {
		where += " AND uid = ?"
		args = append(args, uid)
	}

	var total int
	if err := db.Get(&total, "SELECT COUNT(*) FROM lc_study_yy_order WHERE "+where, args...); err != nil {
		sendError(w, "查询记录总数失败", 500)
		return
	}

	type yyLiteratureOrderRow struct {
		ID          int64   `db:"id"`
		UID         int64   `db:"uid"`
		ServiceType string  `db:"service_type"`
		TaskID      string  `db:"task_id"`
		Title       string  `db:"title"`
		WordCount   int     `db:"word_count"`
		FinalPrice  string  `db:"final_price"`
		Status      string  `db:"status"`
		DownloadURL *string `db:"download_url"`
		CreateTime  string  `db:"create_time"`
	}

	listQuery := "SELECT id, uid, service_type, task_id, title, word_count, final_price, status, download_url, create_time " +
		"FROM lc_study_yy_order WHERE " + where + " ORDER BY id DESC LIMIT ? OFFSET ?"
	listArgs := append(append([]interface{}{}, args...), pageSize, offset)

	var rows []yyLiteratureOrderRow
	if err := db.Select(&rows, listQuery, listArgs...); err != nil {
		sendError(w, "查询订单详情失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		downloadURL := ""
		if row.DownloadURL != nil {
			downloadURL = *row.DownloadURL
		}
		records = append(records, map[string]interface{}{
			"id":           row.ID,
			"uid":          row.UID,
			"service_type": row.ServiceType,
			"task_id":      row.TaskID,
			"title":        row.Title,
			"word_count":   row.WordCount,
			"final_price":  row.FinalPrice,
			"status":       row.Status,
			"download_url": downloadURL,
			"create_time":  row.CreateTime,
		})
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "success")
}

// ================================
// 8. 删除（上游删除 + 本地删除，校验归属，service_type 域内）
// ================================

func youyouLiteratureDeleteHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	var order struct {
		UID int64 `db:"uid"`
	}
	if err := db.GetContext(ctx, &order,
		"SELECT uid FROM lc_study_yy_order WHERE task_id = ? AND service_type = ? LIMIT 1",
		taskID, youyouLiteratureServiceType); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权删除该任务", 403)
		return
	}

	// 上游删除尽力而为，失败不阻断本地删除（镜像 vendor literature_delete）。
	_, _, _ = doYouyouRequest(ctx, http.MethodDelete, "/api/literature-review/task/"+taskID, nil, false)

	_, _ = db.ExecContext(ctx,
		"DELETE FROM lc_study_yy_order WHERE task_id = ? AND service_type = ?",
		taskID, youyouLiteratureServiceType)

	sendSuccess(w, nil, "删除成功")
}
