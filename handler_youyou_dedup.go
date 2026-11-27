package main

import (
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// ================================
// 优优 智能降重（统一页：降重复率 / 降AIGC率 / 降重+降AIGC / 润色修改）
// 与上游 youyou_dedup.php 一致——这是一个带模式选择器的统一页，按 模式×输入类型 分发：
//   - 文本 + duplicate/aigc/both → rewrite_text（同步，本文件 youyouRewriteTextHandler）
//   - 文本 + polish              → polish_text（同步，复用 handler_youyou_polish.go）
//   - 文档 + duplicate/aigc/both → rewrite_document（异步，本文件 youyouRewriteDocumentHandler）
//   - 文档 + polish              → polish_document（异步，复用 handler_youyou_polish.go）
// 即「润色」是降重页的一个模式，不再单独成页；其后端走已有的 /youyou/polish/* 接口（润色计费用 polish 单价）。
// 镜像 handler_youyou_paper.go 的结构：同步接口上游成功后记账，异步接口提交→成功后扣费落单，
// 状态轮询按 service_type 限定，下载二进制代理校验 PK 头与归属，历史本地查询。
// 复用 handler_youyou.go 的 doYouyouRequest / computeYouyouPrice / chargeYouyouAfterSuccess 等基础设施。
// 上游协议见 uuwrite.com：rewrite_text(POST /api/rewrite/text, 同步返回 {rewritten})，
// rewrite_document(POST /api/rewrite/document multipart file, 异步返回 task_id)，
// 状态(GET /api/rewrite/status/{id})，下载(GET /api/rewrite/download/{id} 二进制)。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   降重/降AIGC/双降（本文件）：
//     sub.Post("/dedup/text", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouRewriteTextHandler))))
//     sub.Post("/dedup/document", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouRewriteDocumentHandler))))
//     sub.Get("/dedup/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouRewriteStatusHandler))))
//     sub.Get("/dedup/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouRewriteDownloadHandler))))
//     sub.Get("/dedup/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouRewriteHistoryHandler))))
//   润色模式复用润色接口（handler_youyou_polish.go，前端在 polish 模式下直接调用）：
//     sub.Post("/polish/text"|"/polish/document"); sub.Get("/polish/status/{taskId}"|"/polish/download/{taskId}")
//
// 注：/dedup/download 走文件二进制透传，需在 main.go 的 skipGzipFilePrefixes 加入 "/api/youyou/dedup/download"
// （由控制器统一处理，本文件仅声明）。

// 降重 service_type：文本改写同步，文档改写异步，共用 lc_study_yy_order 单表。
const (
	youyouRewriteTextServiceType = "rewrite_text"
	youyouRewriteDocServiceType  = "rewrite_document"
)

// rewriteFineMode 判定是否精修（双降）模式：与上游一致，mode=="both" 触发 ×2 计费。
func rewriteFineMode(mode string) bool {
	return mode == "both"
}

// ================================
// 1. 文本改写（同步：上游成功后记账落单，订单直接 completed）
// ================================

// youyouRewriteTextReq 文本改写请求。text 必填(100-3000 字符)，mode: duplicate/aigc/both，
// platform/language 在 aigc/both 时透传给上游（language: zh/en，en 时 platform 为 gptzero）。
type youyouRewriteTextReq struct {
	Text     string `json:"text" validate:"required"`
	Mode     string `json:"mode"`
	Platform string `json:"platform"`
	Language string `json:"language"`
}

func youyouRewriteTextHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	var req youyouRewriteTextReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" {
		sendError(w, "请输入要改写的文本", 400)
		return
	}
	if req.Mode == "" {
		req.Mode = "duplicate"
	}
	if req.Platform == "" {
		req.Platform = "cnki"
	}
	if req.Language == "" {
		req.Language = "zh"
	}

	// 字数按真实字符数计（与上游 mb_strlen 一致），并校验 100-3000 区间。
	textLen := utf8.RuneCountInString(req.Text)
	if textLen < 100 {
		sendError(w, "文本长度至少需要100个字符", 400)
		return
	}
	if textLen > 3000 {
		sendError(w, "文本长度不能超过3000个字符，当前："+strconv.Itoa(textLen)+"字", 400)
		return
	}

	// 计费预算（上游成功后才真正扣费）：(字数/1000)×文本改写单价，双降 ×2，再 ×用户费率。
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq := YouyouPriceReq{
		Service:   youyouRewriteTextServiceType,
		WordCount: textLen,
		FineMode:  rewriteFineMode(req.Mode),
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

	// 调用上游：text + mode，aigc/both 附带 platform + language（en 时 platform 为 gptzero）。上游失败一律不扣费。
	upReq := map[string]interface{}{"text": req.Text, "mode": req.Mode}
	if req.Mode == "aigc" || req.Mode == "both" {
		upReq["platform"] = req.Platform
		upReq["language"] = req.Language
	}
	upBody, _ := json.Marshal(upReq)
	resp, status, err := doYouyouRequest(ctx, http.MethodPost, "/api/rewrite/text", upBody, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	bodyStr := string(resp)
	rewritten := gjson.Get(bodyStr, "rewritten").String()
	if status < http.StatusOK || status >= http.StatusMultipleChoices || rewritten == "" {
		sendError(w, upstreamMessageFromRaw(bodyStr, "改写失败"), upstreamFailureWebCode(int64(status)))
		return
	}

	// 同步改写：上游已成功，记账落单。文本无可下载文件，落单仅作账务/历史记录，
	// 用文本前 100 字符作标题，task_id 用合成值，落单后即标记 completed。
	title := string([]rune(req.Text)[:minInt(100, textLen)])
	taskID := "text_" + strconv.FormatInt(time.Now().Unix(), 10) + "_" + strconv.Itoa(1000+rand.Intn(9000))
	ext := map[string]interface{}{"mode": req.Mode, "platform": req.Platform, "language": req.Language}
	extBytes, _ := json.Marshal(ext)
	orderID, _ := chargeYouyouAfterSuccess(ctx, uid, youyouRewriteTextServiceType, taskID, title,
		textLen, base, rate, priceDec, string(extBytes), false, "优优文本改写")
	if orderID > 0 {
		_, _ = db.ExecContext(ctx,
			"UPDATE lc_study_yy_order SET status = 'completed' WHERE id = ?", orderID)
	}

	sendSuccess(w, map[string]interface{}{
		"rewritten": rewritten,
		"task_id":   taskID,
	}, "改写成功")
}

// ================================
// 2. 文档改写（异步：multipart 上传，上游成功后才扣费落单）
// ================================

func youyouRewriteDocumentHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	// .docx ≤ 30MB（与源台降重/降AI页一致；未超基础设施 50MB 硬限 zhiwenMaxUploadBytes）。
	const maxDocBytes int64 = 30 << 20
	fhs := r.MultipartForm.File["file"]
	if len(fhs) == 0 || fhs[0] == nil {
		sendError(w, "请上传文件", 400)
		return
	}
	if fhs[0].Size > maxDocBytes {
		sendError(w, "文档过大，最大支持 30MB", http.StatusRequestEntityTooLarge)
		return
	}
	if !strings.HasSuffix(strings.ToLower(fhs[0].Filename), ".docx") {
		sendError(w, "只支持 DOCX 文档", 400)
		return
	}

	mode := strings.TrimSpace(r.FormValue("mode"))
	if mode == "" {
		mode = "duplicate"
	}
	platform := strings.TrimSpace(r.FormValue("platform"))
	if platform == "" {
		platform = "cnki"
	}
	language := strings.TrimSpace(r.FormValue("language"))
	if language == "" {
		language = "zh"
	}
	wordCount, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("word_count")))
	if wordCount <= 0 {
		sendError(w, "缺少文档字数，请重新上传", 400)
		return
	}

	// 计费预算：(字数/1000)×文档改写单价，双降 ×2，再 ×用户费率。
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq := YouyouPriceReq{
		Service:   youyouRewriteDocServiceType,
		WordCount: wordCount,
		FineMode:  rewriteFineMode(mode),
	}
	priceDec := computeYouyouPrice(cfg, priceReq, rate)
	base := computeYouyouPrice(cfg, priceReq, decimal.NewFromInt(1))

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

	// 上传到上游（透传 file + mode/platform/language 表单字段）。上游失败一律不扣费。
	resp, status, err := proxyYouyouUpload(ctx, "/api/rewrite/document", r, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendError(w, upstreamMessageFromRaw(bodyStr, "文档改写任务创建失败"), upstreamFailureWebCode(int64(status)))
		return
	}

	ext := map[string]interface{}{"mode": mode, "platform": platform, "language": language}
	extBytes, _ := json.Marshal(ext)
	_, _ = chargeYouyouAfterSuccess(ctx, uid, youyouRewriteDocServiceType, taskID, fhs[0].Filename,
		wordCount, base, rate, priceDec, string(extBytes), false, "优优文档改写")

	sendSuccess(w, map[string]interface{}{"task_id": taskID}, "已提交改写任务")
}

// ================================
// 3. 状态（轮询，本地按 service_type=rewrite_document 限定；降重无退款）
// ================================

func youyouRewriteStatusHandler(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	resp, status, err := doYouyouRequest(r.Context(), http.MethodGet, "/api/rewrite/status/"+taskID, nil, false)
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
	if taskStatus == "completed" {
		// 同步状态 + 结果文件路径到本地文档改写订单（降重无失败退款，failed 不动账）。
		filepath := strings.TrimSpace(gjson.Get(bodyStr, "filepath").String())
		_, _ = db.ExecContext(r.Context(),
			"UPDATE lc_study_yy_order SET status = 'completed', download_url = ? WHERE task_id = ? AND service_type = ?",
			filepath, taskID, youyouRewriteDocServiceType)
	}

	var data interface{}
	if gjson.Valid(bodyStr) {
		data = gjson.Parse(bodyStr).Value()
	}
	sendSuccess(w, data, "成功")
}

// ================================
// 4. 下载（二进制代理，校验 PK 头，校验归属，仅文档改写有结果文件）
// ================================

func youyouRewriteDownloadHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	// 归属校验：订单 uid 必须等于当前用户（管理员 uid==1 放行）。
	var order struct {
		UID   int64  `db:"uid"`
		Title string `db:"title"`
	}
	if err := db.GetContext(ctx, &order,
		"SELECT uid, title FROM lc_study_yy_order WHERE task_id = ? AND service_type = ? LIMIT 1",
		taskID, youyouRewriteDocServiceType); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权下载该文件", 403)
		return
	}

	respBody, status, err := doYouyouRequest(ctx, http.MethodGet, "/api/rewrite/download/"+taskID, nil, false)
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
	fileName := title
	if !strings.HasSuffix(strings.ToLower(fileName), ".docx") {
		fileName += ".docx"
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", buildAttachmentDisposition(fileName))
	w.Header().Set("Content-Length", strconv.Itoa(len(respBody)))
	_, _ = w.Write(respBody)
}

// ================================
// 5. 历史（本地 lc_study_yy_order，统一页含 文本/文档改写 + 文本/文档润色，分页，最新在前，普通用户仅看自己）
// ================================

func youyouRewriteHistoryHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	_, pageSize, offset := getPageParams(r)

	// 统一页（含润色模式）：历史覆盖降重与润色四种 service_type。
	where := "service_type IN (?, ?, ?, ?)"
	args := []interface{}{
		youyouRewriteTextServiceType, youyouRewriteDocServiceType,
		youyouPolishTextServiceType, youyouPolishDocumentServiceType,
	}
	if uid != youyouAdminUID {
		where += " AND uid = ?"
		args = append(args, uid)
	}

	var total int
	if err := db.Get(&total, "SELECT COUNT(*) FROM lc_study_yy_order WHERE "+where, args...); err != nil {
		sendError(w, "查询记录总数失败", 500)
		return
	}

	type yyOrderRow struct {
		ID          int64   `db:"id"`
		UID         int64   `db:"uid"`
		ServiceType string  `db:"service_type"`
		TaskID      string  `db:"task_id"`
		Title       string  `db:"title"`
		WordCount   int     `db:"word_count"`
		FinalPrice  string  `db:"final_price"`
		Status      string  `db:"status"`
		DownloadURL *string `db:"download_url"`
		ExtJSON     *string `db:"ext_json"`
		CreateTime  string  `db:"create_time"`
	}

	listQuery := "SELECT id, uid, service_type, task_id, title, word_count, final_price, status, download_url, ext_json, create_time " +
		"FROM lc_study_yy_order WHERE " + where + " ORDER BY id DESC LIMIT ? OFFSET ?"
	listArgs := append(append([]interface{}{}, args...), pageSize, offset)

	var rows []yyOrderRow
	if err := db.Select(&rows, listQuery, listArgs...); err != nil {
		sendError(w, "查询订单详情失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		var ext interface{}
		if row.ExtJSON != nil && gjson.Valid(*row.ExtJSON) {
			ext = gjson.Parse(*row.ExtJSON).Value()
		}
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
			"ext_json":     ext,
			"create_time":  row.CreateTime,
		})
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "success")
}
