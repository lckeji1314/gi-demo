package main

import (
	"bytes"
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
// 优优 论文生成（试点模块）
// 复用 handler_youyou.go 的 doYouyouRequest / computeYouyouPrice / chargeYouyouAfterSuccess 等基础设施。
// 上游协议见 uuwrite.com（题目/大纲同步，正文异步落单计费，状态轮询，下载二进制代理，开题解析上传，历史本地查询）。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   sub.Post("/paper/titles", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperTitlesHandler))))
//   sub.Post("/paper/outline", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperOutlineHandler))))
//   sub.Post("/paper/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperGenerateHandler))))
//   sub.Get("/paper/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperStatusHandler))))
//   sub.Get("/paper/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperDownloadHandler))))
//   sub.Post("/paper/parse-proposal", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperParseProposalHandler))))
//
// 注：/paper/download 走文件二进制透传，需在 main.go 的 skipGzipFilePrefixes 加入 "/api/youyou/paper/download"
// （由控制器统一处理，本文件仅声明）。

// youyouAdminUID 管理员 uid，下载/历史可越权查看全部，与 zhiwen 约定一致。
const youyouAdminUID int64 = 1

// youyouPaperServiceType 论文订单的 service_type。
const youyouPaperServiceType = "paper"

// processYouyouJSONResponse 透传上游 JSON 响应：成功(2xx)直接把上游 body 作为 data 返回；
// 否则提取上游 msg 作为错误。题目/大纲/解析开题这类无 data 包壳的同步接口统一走这里。
func processYouyouJSONResponse(w http.ResponseWriter, respBody []byte, status int, fallbackMsg string) {
	bodyStr := string(respBody)
	if status >= http.StatusOK && status < http.StatusMultipleChoices {
		var data interface{}
		if len(bytes.TrimSpace(respBody)) > 0 && gjson.Valid(bodyStr) {
			data = gjson.Parse(bodyStr).Value()
		}
		sendSuccess(w, data, upstreamMessageFromRaw(bodyStr, "成功"))
		return
	}
	sendPaperUpstreamResponseError(w, bodyStr, fallbackMsg, upstreamFailureWebCode(int64(status)))
}

// ================================
// 1. 题目（同步，无计费）
// ================================

func youyouPaperTitlesHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	resp, status, err := doYouyouRequest(r.Context(), http.MethodPost, "/api/paper/generate-titles", body, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	processYouyouJSONResponse(w, resp, status, "题目生成失败")
}

// ================================
// 2. 大纲（同步，无计费）
// ================================

func youyouPaperOutlineHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	resp, status, err := doYouyouRequest(r.Context(), http.MethodPost, "/api/paper/generate-outline", body, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	processYouyouJSONResponse(w, resp, status, "大纲生成失败")
}

// ================================
// 3. 正文（异步，上游成功后才扣费落单）
// ================================

// youyouPaperGenerateReq 正文生成请求参数。上游字段为下划线命名，这里照搬透传给上游，
// 同时用于本地计费（字数 + 三个加价开关）。
type youyouPaperGenerateReq struct {
	Title            string          `json:"title" validate:"required"`
	WordCount        int             `json:"word_count" validate:"required"`
	SubjectType      string          `json:"subject_type"`
	CustomOutline    string          `json:"custom_outline"`
	Requirements     string          `json:"requirements"`
	GenerateTaskBook bool            `json:"generate_task_book"`
	GenerateProposal bool            `json:"generate_proposal"`
	ReduceAIGC       bool            `json:"reduce_aigc"`
	EnableChart      bool            `json:"enable_chart"`
	EnableTable      bool            `json:"enable_table"`
	EnableAppendix   bool            `json:"enable_appendix"`
	EnableCitation   bool            `json:"enable_citation"`
	AuthorName       string          `json:"author_name"`
	Major            string          `json:"major"`
	CustomReferences string          `json:"custom_references"`
	SubCategory      string          `json:"sub_category"`
	TemplateConfig   json.RawMessage `json:"template_config"`
}

func youyouPaperGenerateHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}
	var req youyouPaperGenerateReq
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

	// 计费预算（上游成功后才真正扣费）：(字数/1000)×论文单价 + 任务书/开题/降AIGC 加价，再 ×用户费率。
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq := YouyouPriceReq{
		Service:     youyouPaperServiceType,
		WordCount:   req.WordCount,
		GenTaskbook: req.GenerateTaskBook,
		GenProposal: req.GenerateProposal,
		ReduceAIGC:  req.ReduceAIGC,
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
	resp, status, err := doYouyouRequest(ctx, http.MethodPost, "/api/paper/generate", bodyBytes, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendPaperUpstreamResponseError(w, bodyStr, "论文生成任务创建失败", upstreamFailureWebCode(int64(status)))
		return
	}

	// 上游已接受，落单 + 扣费。加价开关与 subject_type 写入 ext_json。
	ext := map[string]interface{}{
		"generate_task_book": req.GenerateTaskBook,
		"generate_proposal":  req.GenerateProposal,
		"reduce_aigc":        req.ReduceAIGC,
		"subject_type":       req.SubjectType,
	}
	extBytes, _ := json.Marshal(ext)
	if _, chargeErr := chargeYouyouAfterSuccess(ctx, uid, youyouPaperServiceType, taskID, req.Title,
		req.WordCount, base, rate, priceDec, string(extBytes), false, "优优论文生成"); chargeErr != nil {
		// 上游任务已创建成功（taskID 已返回），但本地落单+扣费失败。不能静默吞掉，
		// 否则用户免费拿到论文任务且无任何记录可追溯。记详细告警供人工核对补扣。
		SyncLog.With("task_type", "youyou_charge").Errorf(
			"优优论文扣费失败需人工核对: uid=%d task_id=%s 应扣=%s err=%v",
			uid, taskID, FormatPrice(priceDec, ctx), chargeErr)
	}

	sendSuccess(w, map[string]interface{}{"task_id": taskID}, upstreamMessageFromRaw(string(resp), "已提交生成任务"))
}

// ================================
// 4. 状态（轮询，completed 时回写本地订单）
// ================================

func youyouPaperStatusHandler(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	resp, status, err := doYouyouRequest(r.Context(), http.MethodGet, "/api/paper/status/"+taskID, nil, false)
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
		// 同步状态 + 主文件路径到本地订单（论文无失败退款，failed 不动账）。
		filepath := strings.TrimSpace(gjson.Get(bodyStr, "filepath").String())
		_, _ = db.ExecContext(r.Context(),
			"UPDATE lc_study_yy_order SET status = 'completed', download_url = ? WHERE task_id = ? AND service_type = ?",
			filepath, taskID, youyouPaperServiceType)
	}

	var data interface{}
	if gjson.Valid(bodyStr) {
		data = gjson.Parse(bodyStr).Value()
	}
	sendSuccess(w, data, upstreamMessageFromRaw(string(resp), "成功"))
}

// ================================
// 5. 下载（二进制代理，校验 PK 头，校验归属）
// ================================

func youyouPaperDownloadHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	// 归属校验：订单 uid 必须等于当前用户（管理员 uid==1 放行）。
	// 论文管理页统一下载论文/改写文档/润色文档（service_type ∈ youyouPaperListServiceTypes），
	// 上游 /api/paper-management/{id}/download 也统一服务这三类，故归属查询需覆盖全部论文族类型，
	// 否则改写/润色订单点下载会因仅查 'paper' 而报"订单不存在"。
	var order struct {
		UID   int64  `db:"uid"`
		Title string `db:"title"`
	}
	svcPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(youyouPaperListServiceTypes)), ",")
	ownArgs := make([]interface{}, 0, len(youyouPaperListServiceTypes)+1)
	ownArgs = append(ownArgs, taskID)
	for _, st := range youyouPaperListServiceTypes {
		ownArgs = append(ownArgs, st)
	}
	if err := db.GetContext(ctx, &order,
		"SELECT uid, title FROM lc_study_yy_order WHERE task_id = ? AND service_type IN ("+svcPlaceholders+") LIMIT 1",
		ownArgs...); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权下载该文件", 403)
		return
	}

	// file_type: ""(正文) / taskbook(任务书) / proposal(开题报告)，决定上游参数与下载文件名。
	fileType := strings.TrimSpace(r.URL.Query().Get("file_type"))
	path := "/api/paper-management/" + taskID + "/download"
	suffix := ""
	switch fileType {
	case "taskbook":
		path += "?file_type=taskbook"
		suffix = "-任务书"
	case "proposal":
		path += "?file_type=proposal"
		suffix = "-开题报告"
	case "":
		// 正文，无后缀
	default:
		sendError(w, "无效的文件类型", 400)
		return
	}

	respBody, status, err := doYouyouRequest(ctx, http.MethodGet, path, nil, false)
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
	fileName := title + suffix + ".docx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", buildAttachmentDisposition(fileName))
	w.Header().Set("Content-Length", strconv.Itoa(len(respBody)))
	_, _ = w.Write(respBody)
}

// ================================
// 6. 解析开题（同步 multipart 上传，复用 zhiwen 上传工具）
// ================================

func youyouPaperParseProposalHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	// .docx ≤ 10MB（上游限制），在通用 50MB 校验之外再补一道。
	const maxProposalBytes int64 = 10 << 20
	if fhs := r.MultipartForm.File["file"]; len(fhs) > 0 && fhs[0] != nil && fhs[0].Size > maxProposalBytes {
		sendError(w, "开题文件过大，最大支持 10MB", http.StatusRequestEntityTooLarge)
		return
	}

	resp, status, err := proxyYouyouUpload(ctx, "/api/paper/parse-proposal", r, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	processYouyouJSONResponse(w, resp, status, "开题文件解析失败")
}

// proxyYouyouUpload 把当前请求里的 file 字段透传到优优上游（带 Cookie auth_token，401 重登重试一次）。
// 复用 handler_zhiwen.go 的临时文件 multipart 构造工具，避免大文件占内存。
func proxyYouyouUpload(ctx context.Context, path string, r *http.Request, isRetry bool) (responseRaw []byte, responseStatus int, responseErr error) {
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
	// 显式设置 Content-Length，避免 Go 对 *os.File 走 chunked 传输——uuwrite(PHP)上游不接受
	// chunked multipart 会一直挂起直至超时。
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
			return proxyYouyouUpload(ctx, path, r, true)
		}
	}
	return respBody, resp.StatusCode, nil
}
