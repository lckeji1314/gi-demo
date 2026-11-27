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
// 优优 开题报告生成模块
// 与任务书模块同构（handler_youyou_taskbook.go），仅 service_type 与上游路径不同。
// 复用 handler_youyou.go 基础设施；FLAT 单价（computeYouyouPrice Service="proposal"）。
// 上游协议见 yysdk/Api.php：/api/proposal/generate-by-title|generate-by-file|status/{id}|download/{id}|history，DELETE /api/proposal/task/{id}。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   sub.Post("/proposal/generate-by-title", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalByTitleHandler))))
//   sub.Post("/proposal/generate-by-file", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalByFileHandler))))
//   sub.Get("/proposal/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalStatusHandler))))
//   sub.Get("/proposal/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalDownloadHandler))))
//   sub.Get("/proposal/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalHistoryHandler))))
//   sub.Delete("/proposal/task/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalDeleteHandler))))
//
// 注：/proposal/download 走文件二进制透传，需在 main.go 的 skipGzipFilePrefixes 加入 "/api/youyou/proposal/download"
// （由控制器统一处理，本文件仅声明）。

// youyouProposalServiceType 开题报告订单的 service_type。
const youyouProposalServiceType = "proposal"

// ================================
// 1. 按标题生成（异步，上游成功返回 task_id 后才扣费落单）
// ================================

// youyouProposalByTitleReq 按标题生成请求参数（透传给上游，title 必填）。
type youyouProposalByTitleReq struct {
	Title        string `json:"title" validate:"required"`
	Major        string `json:"major"`
	AuthorName   string `json:"author_name"`
	Requirements string `json:"requirements"`
}

func youyouProposalByTitleHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}
	var req youyouProposalByTitleReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：标题不能为空", 400)
		return
	}

	priceDec, base, rate, perr := youyouProposalPrice(ctx, uid)
	if perr != nil {
		sendError(w, perr.Error(), 500)
		return
	}
	if !youyouProposalCheckBalance(w, ctx, uid, priceDec) {
		return
	}

	resp, status, err := doYouyouRequest(ctx, http.MethodPost, "/api/proposal/generate-by-title", bodyBytes, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendError(w, upstreamMessageFromRaw(bodyStr, "开题报告生成任务创建失败"), upstreamFailureWebCode(int64(status)))
		return
	}

	_, _ = chargeYouyouAfterSuccess(ctx, uid, youyouProposalServiceType, taskID, req.Title,
		0, base, rate, priceDec, "", false, "优优开题报告")

	sendSuccess(w, map[string]interface{}{"task_id": taskID}, "已提交生成任务")
}

// ================================
// 2. 按文件生成（multipart file，异步，上游成功返回 task_id 后才扣费落单）
// ================================

func youyouProposalByFileHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	priceDec, base, rate, perr := youyouProposalPrice(ctx, uid)
	if perr != nil {
		sendError(w, perr.Error(), 500)
		return
	}
	if !youyouProposalCheckBalance(w, ctx, uid, priceDec) {
		return
	}

	title := youyouUploadTitle(r)

	resp, status, err := proxyYouyouProposalUpload(ctx, "/api/proposal/generate-by-file", r, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendError(w, upstreamMessageFromRaw(bodyStr, "开题报告生成任务创建失败"), upstreamFailureWebCode(int64(status)))
		return
	}

	_, _ = chargeYouyouAfterSuccess(ctx, uid, youyouProposalServiceType, taskID, title,
		0, base, rate, priceDec, "", false, "优优开题报告")

	sendSuccess(w, map[string]interface{}{"task_id": taskID}, "已提交生成任务")
}

// ================================
// 3. 状态（轮询，completed 时回写本地订单）
// ================================

func youyouProposalStatusHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}
	if !youyouProposalOwns(w, ctx, uid, taskID) {
		return
	}

	resp, status, err := doYouyouRequest(ctx, http.MethodGet, "/api/proposal/status/"+taskID, nil, false)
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
		filename := strings.TrimSpace(gjson.Get(bodyStr, "filename").String())
		_, _ = db.ExecContext(ctx,
			"UPDATE lc_study_yy_order SET status = 'completed', download_url = ? WHERE task_id = ? AND service_type = ?",
			filename, taskID, youyouProposalServiceType)
	}

	var data interface{}
	if gjson.Valid(bodyStr) {
		data = gjson.Parse(bodyStr).Value()
	}
	sendSuccess(w, data, "成功")
}

// ================================
// 4. 下载（二进制代理，校验 PK 头，校验归属）
// ================================

func youyouProposalDownloadHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	order, ok := youyouProposalGetOrder(w, ctx, uid, taskID)
	if !ok {
		return
	}

	respBody, status, err := doYouyouRequest(ctx, http.MethodGet, "/api/proposal/download/"+taskID, nil, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices ||
		len(respBody) < 2 || respBody[0] != 'P' || respBody[1] != 'K' {
		sendError(w, upstreamMessageFromRaw(string(respBody), "文件下载失败或尚未生成"), upstreamFailureWebCode(int64(status)))
		return
	}

	title := strings.TrimSpace(order.Title)
	if title == "" {
		title = taskID
	}
	fileName := title + "-开题报告.docx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", buildAttachmentDisposition(fileName))
	w.Header().Set("Content-Length", strconv.Itoa(len(respBody)))
	_, _ = w.Write(respBody)
}

// ================================
// 5. 历史（本地 lc_study_yy_order，service_type 限定，分页，最新在前，普通用户仅看自己）
// ================================

func youyouProposalHistoryHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	youyouServeHistory(w, r, uid, youyouProposalServiceType)
}

// ================================
// 6. 删除（上游 DELETE + 本地按 service_type 标记，归属校验）
// ================================

func youyouProposalDeleteHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}
	if !youyouProposalOwns(w, ctx, uid, taskID) {
		return
	}

	resp, status, err := doYouyouRequest(ctx, http.MethodDelete, "/api/proposal/task/"+taskID, nil, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		sendError(w, upstreamMessageFromRaw(string(resp), "删除失败"), upstreamFailureWebCode(int64(status)))
		return
	}

	_, _ = db.ExecContext(ctx,
		"DELETE FROM lc_study_yy_order WHERE task_id = ? AND service_type = ?",
		taskID, youyouProposalServiceType)

	sendSuccess(w, nil, "删除成功")
}

// ================================
// helpers（开题报告侧私有副本，与任务书侧同构）
// ================================

// youyouProposalPrice 计算 FLAT 单价（priceDec=带费率，base=单价，rate=用户费率）。
func youyouProposalPrice(ctx context.Context, uid int64) (decimal.Decimal, decimal.Decimal, decimal.Decimal, error) {
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, errors.New("获取计费配置失败")
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq := YouyouPriceReq{Service: youyouProposalServiceType}
	priceDec := computeYouyouPrice(cfg, priceReq, rate)
	base := computeYouyouPrice(cfg, priceReq, decimal.NewFromInt(1))
	return priceDec, base, rate, nil
}

// youyouProposalCheckBalance 预检余额（真正扣费仍走 chargeYouyouAfterSuccess 的相对值事务）。
func youyouProposalCheckBalance(w http.ResponseWriter, ctx context.Context, uid int64, priceDec decimal.Decimal) bool {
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

// youyouProposalOrder 订单归属字段。
type youyouProposalOrder struct {
	UID   int64  `db:"uid"`
	Title string `db:"title"`
}

// youyouProposalGetOrder 取订单并校验归属（管理员 uid==1 放行）。
func youyouProposalGetOrder(w http.ResponseWriter, ctx context.Context, uid int64, taskID string) (youyouProposalOrder, bool) {
	var order youyouProposalOrder
	if err := db.GetContext(ctx, &order,
		"SELECT uid, title FROM lc_study_yy_order WHERE task_id = ? AND service_type = ? LIMIT 1",
		taskID, youyouProposalServiceType); err != nil {
		sendError(w, "订单不存在", 404)
		return order, false
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权操作该任务", 403)
		return order, false
	}
	return order, true
}

// youyouProposalOwns 仅做归属校验（status/delete 用）。
func youyouProposalOwns(w http.ResponseWriter, ctx context.Context, uid int64, taskID string) bool {
	_, ok := youyouProposalGetOrder(w, ctx, uid, taskID)
	return ok
}

// proxyYouyouProposalUpload 把当前请求里的 file 字段透传到优优上游（开题报告私有副本，避免改动试点）。
func proxyYouyouProposalUpload(ctx context.Context, path string, r *http.Request, isRetry bool) ([]byte, int, error) {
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
	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode == http.StatusUnauthorized && !isRetry {
		if _, lerr := getYouyouToken(ctx, true); lerr == nil {
			return proxyYouyouProposalUpload(ctx, path, r, true)
		}
	}
	return respBody, resp.StatusCode, nil
}
