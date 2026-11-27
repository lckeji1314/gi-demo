package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// ================================
// 优优 任务书生成模块
// 镜像 handler_youyou_paper.go 试点：按标题/按文件异步提交 → 上游返回 task_id 后扣费落单，
// 状态轮询（service_type 限定），二进制下载代理（PK 头校验 + 归属校验），本地历史，删除。
// 复用 handler_youyou.go 基础设施；FLAT 单价（computeYouyouPrice Service="taskbook"）。
// 上游协议见 yysdk/Api.php：/api/taskbook/generate-by-title|generate-by-file|status/{id}|download/{id}|history，DELETE /api/taskbook/task/{id}。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   sub.Post("/taskbook/generate-by-title", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookByTitleHandler))))
//   sub.Post("/taskbook/generate-by-file", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookByFileHandler))))
//   sub.Get("/taskbook/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookStatusHandler))))
//   sub.Get("/taskbook/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookDownloadHandler))))
//   sub.Get("/taskbook/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookHistoryHandler))))
//   sub.Delete("/taskbook/task/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookDeleteHandler))))
//
// 注：/taskbook/download 走文件二进制透传，需在 main.go 的 skipGzipFilePrefixes 加入 "/api/youyou/taskbook/download"
// （由控制器统一处理，本文件仅声明）。

// youyouTaskbookServiceType 任务书订单的 service_type。
const youyouTaskbookServiceType = "taskbook"

// ================================
// 1. 按标题生成（异步，上游成功返回 task_id 后才扣费落单）
// ================================

// youyouTaskbookByTitleReq 按标题生成请求参数（透传给上游，title 必填）。
type youyouTaskbookByTitleReq struct {
	Title        string `json:"title" validate:"required"`
	Major        string `json:"major"`
	AuthorName   string `json:"author_name"`
	Requirements string `json:"requirements"`
}

func youyouTaskbookByTitleHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}
	var req youyouTaskbookByTitleReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：标题不能为空", 400)
		return
	}

	priceDec, base, rate, perr := youyouTaskbookPrice(ctx, uid)
	if perr != nil {
		sendError(w, perr.Error(), 500)
		return
	}
	if !youyouTaskbookCheckBalance(w, ctx, uid, priceDec) {
		return
	}

	resp, status, err := doYouyouRequest(ctx, http.MethodPost, "/api/taskbook/generate-by-title", bodyBytes, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendPaperUpstreamResponseError(w, bodyStr, "任务书生成任务创建失败", upstreamFailureWebCode(int64(status)))
		return
	}

	_, _ = chargeYouyouAfterSuccess(ctx, uid, youyouTaskbookServiceType, taskID, req.Title,
		0, base, rate, priceDec, "", false, "优优任务书")

	sendSuccess(w, map[string]interface{}{"task_id": taskID}, upstreamMessageFromRaw(string(resp), "已提交生成任务"))
}

// ================================
// 2. 按文件生成（multipart file，异步，上游成功返回 task_id 后才扣费落单）
// ================================

func youyouTaskbookByFileHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	priceDec, base, rate, perr := youyouTaskbookPrice(ctx, uid)
	if perr != nil {
		sendError(w, perr.Error(), 500)
		return
	}
	if !youyouTaskbookCheckBalance(w, ctx, uid, priceDec) {
		return
	}

	title := youyouUploadTitle(r)

	resp, status, err := proxyYouyouTaskbookUpload(ctx, "/api/taskbook/generate-by-file", r, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendPaperUpstreamResponseError(w, bodyStr, "任务书生成任务创建失败", upstreamFailureWebCode(int64(status)))
		return
	}

	_, _ = chargeYouyouAfterSuccess(ctx, uid, youyouTaskbookServiceType, taskID, title,
		0, base, rate, priceDec, "", false, "优优任务书")

	sendSuccess(w, map[string]interface{}{"task_id": taskID}, upstreamMessageFromRaw(string(resp), "已提交生成任务"))
}

// ================================
// 3. 状态（轮询，completed 时回写本地订单）
// ================================

func youyouTaskbookStatusHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}
	if !youyouTaskbookOwns(w, ctx, uid, taskID) {
		return
	}

	resp, status, err := doYouyouRequest(ctx, http.MethodGet, "/api/taskbook/status/"+taskID, nil, false)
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
		filename := strings.TrimSpace(gjson.Get(bodyStr, "filename").String())
		_, _ = db.ExecContext(ctx,
			"UPDATE lc_study_yy_order SET status = 'completed', download_url = ? WHERE task_id = ? AND service_type = ?",
			filename, taskID, youyouTaskbookServiceType)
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

func youyouTaskbookDownloadHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	order, ok := youyouTaskbookGetOrder(w, ctx, uid, taskID)
	if !ok {
		return
	}

	respBody, status, err := doYouyouRequest(ctx, http.MethodGet, "/api/taskbook/download/"+taskID, nil, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices ||
		len(respBody) < 2 || respBody[0] != 'P' || respBody[1] != 'K' {
		sendPaperUpstreamResponseError(w, string(respBody), "文件下载失败或尚未生成", upstreamFailureWebCode(int64(status)))
		return
	}

	title := strings.TrimSpace(order.Title)
	if title == "" {
		title = taskID
	}
	fileName := title + "-任务书.docx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", buildAttachmentDisposition(fileName))
	w.Header().Set("Content-Length", strconv.Itoa(len(respBody)))
	_, _ = w.Write(respBody)
}

// ================================
// 5. 历史（本地 lc_study_yy_order，service_type 限定，分页，最新在前，普通用户仅看自己）
// ================================

func youyouTaskbookHistoryHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	youyouServeHistory(w, r, uid, youyouTaskbookServiceType)
}

// ================================
// 6. 删除（上游 DELETE + 本地按 service_type 标记，归属校验）
// ================================

func youyouTaskbookDeleteHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}
	if !youyouTaskbookOwns(w, ctx, uid, taskID) {
		return
	}

	resp, status, err := doYouyouRequest(ctx, http.MethodDelete, "/api/taskbook/task/"+taskID, nil, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		sendPaperUpstreamResponseError(w, string(resp), "删除失败", upstreamFailureWebCode(int64(status)))
		return
	}

	_, _ = db.ExecContext(ctx,
		"DELETE FROM lc_study_yy_order WHERE task_id = ? AND service_type = ?",
		taskID, youyouTaskbookServiceType)

	sendSuccess(w, nil, upstreamMessageFromRaw(string(resp), "删除成功"))
}

// ================================
// helpers（任务书/开题报告共用逻辑的任务书侧入口；为保持两模块独立各持一份私有副本）
// ================================

// youyouTaskbookPrice 计算 FLAT 单价（priceDec=带费率，base=单价，rate=用户费率）。
func youyouTaskbookPrice(ctx context.Context, uid int64) (decimal.Decimal, decimal.Decimal, decimal.Decimal, error) {
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, errors.New("获取计费配置失败")
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq := YouyouPriceReq{Service: youyouTaskbookServiceType}
	priceDec := computeYouyouPrice(cfg, priceReq, rate)
	base := computeYouyouPrice(cfg, priceReq, decimal.NewFromInt(1))
	return priceDec, base, rate, nil
}

// youyouTaskbookCheckBalance 预检余额（真正扣费仍走 chargeYouyouAfterSuccess 的相对值事务）。
func youyouTaskbookCheckBalance(w http.ResponseWriter, ctx context.Context, uid int64, priceDec decimal.Decimal) bool {
	if !priceDec.GreaterThan(decimal.Zero) {
		return true
	}
	userMoney, merr := getUserMoneyDecimal(ctx, uid)
	if merr != nil {
		sendError(w, "查询用户信息失败", 500)
		return false
	}
	if userMoney.LessThan(priceDec) {
		sendError(w, "余额不足，需要 "+FormatPrice(priceDec, ctx)+" "+GetCurrencyName(ctx), 400)
		return false
	}
	return true
}

// youyouTaskbookOrder 订单归属字段。
type youyouTaskbookOrder struct {
	UID   int64  `db:"uid"`
	Title string `db:"title"`
}

// youyouTaskbookGetOrder 取订单并校验归属（管理员 uid==1 放行）。
func youyouTaskbookGetOrder(w http.ResponseWriter, ctx context.Context, uid int64, taskID string) (youyouTaskbookOrder, bool) {
	var order youyouTaskbookOrder
	if err := db.GetContext(ctx, &order,
		"SELECT uid, title FROM lc_study_yy_order WHERE task_id = ? AND service_type = ? LIMIT 1",
		taskID, youyouTaskbookServiceType); err != nil {
		sendError(w, "订单不存在", 404)
		return order, false
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权操作该任务", 403)
		return order, false
	}
	return order, true
}

// youyouTaskbookOwns 仅做归属校验（status/delete 用）。
func youyouTaskbookOwns(w http.ResponseWriter, ctx context.Context, uid int64, taskID string) bool {
	_, ok := youyouTaskbookGetOrder(w, ctx, uid, taskID)
	return ok
}

// youyouUploadTitle 从上传文件名推导标题（去 .doc/.docx 后缀），缺失时回退占位。
// 任务书/开题报告共用（按文件生成时本地落单需要标题）。
func youyouUploadTitle(r *http.Request) string {
	if r.MultipartForm != nil {
		if fhs := r.MultipartForm.File["file"]; len(fhs) > 0 && fhs[0] != nil {
			name := fhs[0].Filename
			name = strings.TrimSuffix(name, ".docx")
			name = strings.TrimSuffix(name, ".doc")
			if s := strings.TrimSpace(name); s != "" {
				return s
			}
		}
	}
	return "上传文件"
}

// youyouServeHistory 本地历史查询（service_type 限定，分页，最新在前，普通用户仅看自己）。
// 任务书/开题报告共用本地订单历史结构。
func youyouServeHistory(w http.ResponseWriter, r *http.Request, uid int64, serviceType string) {
	_, pageSize, offset := getPageParams(r)

	where := "service_type = ?"
	args := []interface{}{serviceType}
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

// proxyYouyouTaskbookUpload 把当前请求里的 file 字段透传到优优上游（任务书/开题报告私有副本，避免改动试点）。
func proxyYouyouTaskbookUpload(ctx context.Context, path string, r *http.Request, isRetry bool) (responseRaw []byte, responseStatus int, responseErr error) {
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
			return proxyYouyouTaskbookUpload(ctx, path, r, true)
		}
	}
	return respBody, resp.StatusCode, nil
}
