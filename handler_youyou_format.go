package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// ================================
// 优优 论文排版（异步上传，FLAT 计费：每份固定单价 ×用户费率）
// 镜像 handler_youyou_paper.go / handler_youyou_polish.go 的约定：上游接受后才扣费落单、
// 状态轮询 service_type 隔离、下载二进制代理校验 PK 头 + 归属、历史本地查询。复用 handler_youyou.go 基础设施。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   sub.Post("/format/submit", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouFormatSubmitHandler))))
//   sub.Get("/format/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouFormatStatusHandler))))
//   sub.Get("/format/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouFormatDownloadHandler))))
//   sub.Get("/format/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouFormatHistoryHandler))))
//   sub.Delete("/format/task/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouFormatDeleteHandler))))
//
// 注：/format/download 走文件二进制透传，需在 main.go 的 skipGzipFilePrefixes 加入 "/api/youyou/format/download"
// （由控制器统一处理，本文件仅声明）。

// youyouFormatServiceType 论文排版订单的 service_type。
const youyouFormatServiceType = "format"

// ================================
// 2. 提交排版（异步 multipart 上传，上游接受后才扣费落单。FLAT 计费）
// ================================

func youyouFormatSubmitHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	fhs := r.MultipartForm.File["file"]
	if len(fhs) == 0 || fhs[0] == nil || fhs[0].Size <= 0 {
		sendError(w, "请上传文件", 400)
		return
	}
	fileHeader := fhs[0]
	filename := fileHeader.Filename
	dot := strings.LastIndex(filename, ".")
	if dot < 0 || !strings.EqualFold(filename[dot+1:], "docx") {
		sendError(w, "只支持 DOCX 文档", 400)
		return
	}
	// .docx ≤ 10MB（与上游/其他模块一致）。
	const maxDocBytes int64 = 10 << 20
	if fileHeader.Size > maxDocBytes {
		sendError(w, "文档过大，最大支持 10MB", http.StatusRequestEntityTooLarge)
		return
	}

	// FLAT 计费：固定每份单价 ×用户费率（上游接受后才真正扣费）。
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq := YouyouPriceReq{Service: youyouFormatServiceType}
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

	// 透传文件 + 可选 template_id/template_config 给上游（401 自动重登重试一次）。上游失败一律不扣费。
	resp, status, err := proxyYouyouFormatUpload(ctx, "/api/format/format", r, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendPaperUpstreamResponseError(w, bodyStr, "排版任务创建失败", upstreamFailureWebCode(int64(status)))
		return
	}

	// 上游已接受，落单 + 扣费。文件名记入 title 便于历史/下载命名，模板名记入 ext_json。
	templateName := strings.TrimSpace(r.FormValue("template_name"))
	ext := map[string]interface{}{"template_name": templateName}
	extBytes, _ := json.Marshal(ext)
	_, _ = chargeYouyouAfterSuccess(ctx, uid, youyouFormatServiceType, taskID, filename,
		0, base, rate, priceDec, string(extBytes), false, "优优论文排版")

	sendSuccess(w, map[string]interface{}{"task_id": taskID}, upstreamMessageFromRaw(string(resp), "已提交排版任务"))
}

// ================================
// 3. 状态（轮询，service_type 隔离，completed 时回写本地订单。排版无失败退款）
// ================================

func youyouFormatStatusHandler(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	resp, status, err := doYouyouRequest(r.Context(), http.MethodGet, "/api/format/status/"+taskID, nil, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		sendPaperUpstreamResponseError(w, string(resp), "查询任务状态失败", upstreamFailureWebCode(int64(status)))
		return
	}

	bodyStr := string(resp)
	taskStatus := strings.TrimSpace(gjson.Get(bodyStr, "status").String())
	if taskStatus == "completed" {
		// 排版无失败退款，failed 不动账。completed 回写本地订单（service_type 隔离）。
		filepath := strings.TrimSpace(gjson.Get(bodyStr, "filepath").String())
		_, _ = db.ExecContext(r.Context(),
			"UPDATE lc_study_yy_order SET status = 'completed', download_url = ? WHERE task_id = ? AND service_type = ?",
			filepath, taskID, youyouFormatServiceType)
	}

	var data interface{}
	if gjson.Valid(bodyStr) {
		data = gjson.Parse(bodyStr).Value()
	}
	sendSuccess(w, data, upstreamMessageFromRaw(string(resp), "成功"))
}

// ================================
// 4. 下载（二进制代理，校验 PK 头，校验归属）
// ================================

func youyouFormatDownloadHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	// 归属校验：订单 uid 必须等于当前用户（管理员 uid==1 放行）。排版服务隔离。
	var order struct {
		UID   int64  `db:"uid"`
		Title string `db:"title"`
	}
	if err := db.GetContext(ctx, &order,
		"SELECT uid, title FROM lc_study_yy_order WHERE task_id = ? AND service_type = ? LIMIT 1",
		taskID, youyouFormatServiceType); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权下载该文件", 403)
		return
	}

	respBody, status, err := doYouyouRequest(ctx, http.MethodGet, "/api/format/download/"+taskID, nil, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	// docx 文件以 "PK" 开头；否则上游返回的是 JSON 错误，透传其 msg。
	if status < http.StatusOK || status >= http.StatusMultipleChoices ||
		len(respBody) < 2 || respBody[0] != 'P' || respBody[1] != 'K' {
		sendPaperUpstreamResponseError(w, string(respBody), "文件下载失败或尚未生成", upstreamFailureWebCode(int64(status)))
		return
	}

	title := strings.TrimSpace(order.Title)
	if title == "" {
		title = taskID
	}
	title = strings.TrimSuffix(title, ".docx")
	fileName := "排版_" + title + ".docx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", buildAttachmentDisposition(fileName))
	w.Header().Set("Content-Length", strconv.Itoa(len(respBody)))
	_, _ = w.Write(respBody)
}

// ================================
// 5. 历史（本地 lc_study_yy_order，service_type='format'，分页，最新在前，普通用户仅看自己）
// ================================

func youyouFormatHistoryHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	_, pageSize, offset := getPageParams(r)

	where := "service_type = ?"
	args := []interface{}{youyouFormatServiceType}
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

	// 下载链接 24 小时后过期（镜像 vendor format_history：从创建时间起算，超过 86400s 视为过期）。
	now := time.Now()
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
		downloadExpired := 0
		if isYouyouDownloadExpired(row.CreateTime, now) {
			downloadExpired = 1
		}
		records = append(records, map[string]interface{}{
			"id":               row.ID,
			"uid":              row.UID,
			"service_type":     row.ServiceType,
			"task_id":          row.TaskID,
			"title":            row.Title,
			"word_count":       row.WordCount,
			"final_price":      row.FinalPrice,
			"status":           row.Status,
			"download_url":     downloadURL,
			"download_expired": downloadExpired,
			"ext_json":         ext,
			"create_time":      row.CreateTime,
		})
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "success")
}

// ================================
// 6. 删除（上游删除任务 + 本地删除订单。归属校验）
// ================================

func youyouFormatDeleteHandler(w http.ResponseWriter, r *http.Request) {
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
		taskID, youyouFormatServiceType); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权删除该任务", 403)
		return
	}

	// 上游删除尽力而为，本地记录无论如何都删除（与 vendor 一致）。
	deleteResp, _, _ := doYouyouRequest(ctx, http.MethodDelete, "/api/format/task/"+taskID, nil, false)
	_, _ = db.ExecContext(ctx,
		"DELETE FROM lc_study_yy_order WHERE task_id = ? AND service_type = ?", taskID, youyouFormatServiceType)

	sendSuccess(w, nil, upstreamMessageFromRaw(string(deleteResp), "删除成功"))
}

// proxyYouyouFormatUpload 把当前请求里的 file 字段 + 表单值（template_id/template_config）透传到优优上游
// （带 Cookie auth_token，401 重登重试一次）。复用 handler_zhiwen.go 的临时文件 multipart 构造工具，避免大文件占内存。
// 按并行安全约束，私有复制实现，不依赖兄弟模块的同类函数。
func proxyYouyouFormatUpload(ctx context.Context, path string, r *http.Request, isRetry bool) (responseRaw []byte, responseStatus int, responseErr error) {
	defer func() {
		if responseErr != nil {
			logUpstreamFailure(ctx, path, responseErr, string(responseRaw))
		}
	}()
	if r.MultipartForm == nil {
		return nil, 0, errors.New("上传表单未解析")
	}
	token, err := getYouyouToken(ctx, false)
	if err != nil {
		return nil, 500, err
	}
	hy, err := getYouyouHuoyuan()
	if err != nil {
		return nil, 500, err
	}

	file, handler, err := r.FormFile("file")
	if err != nil {
		return nil, 400, errors.New("缺少有效载荷(File)")
	}
	defer file.Close()
	if handler == nil || handler.Size <= 0 {
		return nil, 400, errors.New("上传文件不能为空")
	}

	uploadPath, cleanupUpload, err := copyZhiwenUploadToTemp(file)
	if err != nil {
		return nil, 500, err
	}
	defer cleanupUpload()

	fileContentType := handler.Header.Get("Content-Type")
	if fileContentType == "" {
		fileContentType = "application/octet-stream"
	}

	bodyFile, contentType, cleanupBody, err := buildZhiwenMultipartBodyTemp(uploadPath, handler.Filename, fileContentType, r.MultipartForm.Value)
	if err != nil {
		return nil, 500, err
	}
	defer cleanupBody()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(hy.URL, "/")+path, bodyFile)
	if err != nil {
		return nil, 500, err
	}
	// 显式 Content-Length，避免 *os.File 走 chunked，uuwrite(PHP) 上游不接受 chunked。
	if fi, statErr := bodyFile.Stat(); statErr == nil {
		req.ContentLength = fi.Size()
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Cookie", "auth_token="+token)

	resp, err := upstreamUploadHTTPClient.Do(req)
	if err != nil {
		return nil, 502, normalizeUpstreamRequestError(err)
	}
	defer resp.Body.Close()
	respBody, readErr := io.ReadAll(resp.Body)
	observeYouyouResponse(ctx, path, resp.StatusCode, respBody)
	if readErr != nil {
		logUpstreamFailure(ctx, path, readErr, string(respBody))
	}

	if resp.StatusCode == http.StatusUnauthorized && !isRetry {
		if _, lerr := getYouyouToken(ctx, true); lerr == nil {
			return proxyYouyouFormatUpload(ctx, path, r, true)
		}
	}
	return respBody, resp.StatusCode, nil
}
