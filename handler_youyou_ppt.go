package main

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// ================================
// 优优 答辩PPT 模块
// 复用 handler_youyou.go 的 doYouyouRequest / computeYouyouPrice / chargeYouyouAfterSuccess /
// refundYouyouByTask 等基础设施；镜像论文试点 handler_youyou_paper.go。
//
// 三步流程：上传出大纲(不计费) → 更新大纲(可选) → 生成PPT(在此计费) → 轮询(failed 已扣费则退款) → 下载。
//
// 计费时机与落单（最棘手的一点）：
//   - 上传步骤仅向上游创建任务并取回大纲，本地不落单、不扣费（与论文题目/大纲同步步骤一致）。
//   - 生成PPT 步骤上游接受后，调用 chargeYouyouAfterSuccess 原子地「扣费 + 落单」，
//     使「扣费」与「订单行」同生共死，避免上传即落单导致的脏单/对账歧义。
//     这与 vendor 在 ppt_generate 处置 is_charged=1 的语义一致（vendor 在 upload 预落单 is_charged=0，
//     这里改为生成步骤一次落单，更简单且与基础设施 chargeYouyouAfterSuccess 对齐）。
//   - is_charged 写入 ext_json（基础设施 chargeYouyouAfterSuccess 的 isCharged 参数仅占位）。
//   - failed 且已扣费时，状态轮询调用 refundYouyouByTask(service_type="ppt") 退款（幂等 + service_type 域内）。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   sub.Get("/ppt/templates", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptTemplatesHandler))))
//   sub.Post("/ppt/upload", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptUploadHandler))))
//   sub.Post("/ppt/update-outline", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptUpdateOutlineHandler))))
//   sub.Post("/ppt/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptGenerateHandler))))
//   sub.Get("/ppt/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptStatusHandler))))
//   sub.Post("/ppt/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptDownloadHandler))))
//   sub.Get("/ppt/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptHistoryHandler))))
//
// 注：/ppt/download 走 .pptx 文件二进制透传，需在 main.go 的 skipGzipFilePrefixes 加入 "/api/youyou/ppt/download"
// （由控制器统一处理，本文件仅声明）。

// youyouPptServiceType 答辩PPT 订单的 service_type。
const youyouPptServiceType = "ppt"

// doYouyouPptForm 表单(application/x-www-form-urlencoded)请求上游，带 Cookie: auth_token，401 自动重登重试一次。
// 上游 ppt 的 update-outline / generate-ppt / download 走表单（见 yysdk/Api.php postForm/postFormDownload），
// 与 doYouyouRequest 的 JSON Content-Type 不同，故模块内自建（前缀 Ppt，不污染其他模块）。
func doYouyouPptForm(ctx context.Context, path string, form url.Values, isRetry bool) ([]byte, int, error) {
	token, err := getYouyouToken(ctx, false)
	if err != nil {
		return nil, 500, err
	}
	hy, err := getYouyouHuoyuan()
	if err != nil {
		return nil, 500, err
	}
	endpoint := strings.TrimRight(hy.URL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 500, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", "auth_token="+token)
	resp, err := DoUpstreamHTTPRequest(req)
	if err != nil {
		return nil, 502, normalizeUpstreamRequestError(err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusUnauthorized && !isRetry {
		if _, lerr := getYouyouToken(ctx, true); lerr == nil {
			return doYouyouPptForm(ctx, path, form, true)
		}
	}
	return respBody, resp.StatusCode, nil
}

// ================================
// 1. 模板列表（GET local-templates 透传，无计费）
// ================================

func youyouPptTemplatesHandler(w http.ResponseWriter, r *http.Request) {
	resp, status, err := doYouyouRequest(r.Context(), http.MethodGet, "/api/ppt/local-templates", nil, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	if status >= http.StatusOK && status < http.StatusMultipleChoices {
		resp = absolutizeYouyouPptPreviews(resp)
	}
	processYouyouJSONResponse(w, resp, status, "获取模板列表失败")
}

// absolutizeYouyouPptPreviews 把 PPT 模板列表里 preview 的相对路径补成完整 URL(镜像 vendor ppt_templates)。
// 兼容 templates 在响应顶层或 data.templates 下两种结构。
func absolutizeYouyouPptPreviews(body []byte) []byte {
	hy, err := getYouyouHuoyuan()
	if err != nil {
		return body
	}
	base := strings.TrimRight(hy.URL, "/")
	bodyStr := string(body)
	if !gjson.Valid(bodyStr) {
		return body
	}
	for _, prefix := range []string{"templates", "data.templates"} {
		arr := gjson.Get(bodyStr, prefix)
		if !arr.IsArray() {
			continue
		}
		arr.ForEach(func(key, val gjson.Result) bool {
			preview := val.Get("preview").String()
			if preview != "" && !strings.HasPrefix(preview, "http") {
				if updated, serr := sjson.Set(bodyStr, prefix+"."+key.String()+".preview", base+preview); serr == nil {
					bodyStr = updated
				}
			}
			return true
		})
	}
	return []byte(bodyStr)
}

// ================================
// 2. 上传出大纲（异步 multipart 上传，不计费、不落单）
// 上传后镜像 vendor 自动触发 generate-outline；返回 task_id（大纲后续由状态轮询取回）。
// ================================

func youyouPptUploadHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	templateID := strings.TrimSpace(r.FormValue("template_id"))
	if templateID == "" {
		sendError(w, "请选择模板", 400)
		return
	}

	// .docx ≤ 10MB（与论文解析开题一致的上游限制）。
	const maxPptBytes int64 = 10 << 20
	if fhs := r.MultipartForm.File["file"]; len(fhs) > 0 && fhs[0] != nil {
		if fhs[0].Size > maxPptBytes {
			sendError(w, "上传文件过大，最大支持 10MB", http.StatusRequestEntityTooLarge)
			return
		}
		if !strings.HasSuffix(strings.ToLower(fhs[0].Filename), ".docx") {
			sendError(w, "只支持 .docx 格式", 400)
			return
		}
	}

	// 上传到上游（透传 file + title + template_id 表单字段）。不计费、不落单。
	resp, status, err := proxyYouyouUpload(ctx, "/api/ppt/upload", r, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendError(w, upstreamMessageFromRaw(bodyStr, "上传失败"), upstreamFailureWebCode(int64(status)))
		return
	}

	// 上传成功后自动触发生成大纲（镜像 vendor）；失败不阻塞，前端仍可凭 task_id 轮询/重试。
	_, _, _ = doYouyouPptForm(ctx, "/api/ppt/generate-outline", url.Values{
		"task_id":     {taskID},
		"template_id": {templateID},
	}, false)

	sendSuccess(w, map[string]interface{}{"task_id": taskID}, "上传成功，正在生成大纲")
}

// ================================
// 3. 更新大纲（可选，表单透传，无计费）
// ================================

type youyouPptUpdateOutlineReq struct {
	TaskID  string      `json:"task_id" validate:"required"`
	Outline interface{} `json:"outline"`
}

func youyouPptUpdateOutlineHandler(w http.ResponseWriter, r *http.Request) {
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}
	var req youyouPptUpdateOutlineReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	if strings.TrimSpace(req.TaskID) == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}
	// 上游 outline 字段要求 JSON 字符串（见 yysdk updatePPTOutline json_encode）。
	outlineJSON := gjson.GetBytes(bodyBytes, "outline").Raw
	if strings.TrimSpace(outlineJSON) == "" {
		outlineJSON = "[]"
	}
	resp, status, err := doYouyouPptForm(r.Context(), "/api/ppt/update-outline", url.Values{
		"task_id": {req.TaskID},
		"outline": {outlineJSON},
	}, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	processYouyouJSONResponse(w, resp, status, "更新大纲失败")
}

// ================================
// 4. 生成PPT（CHARGE：上游接受后扣费 + 落单，is_charged=true）
// ================================

type youyouPptGenerateReq struct {
	TaskID string `json:"task_id" validate:"required"`
	Title  string `json:"title"`
}

func youyouPptGenerateHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}
	var req youyouPptGenerateReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	req.TaskID = strings.TrimSpace(req.TaskID)
	if req.TaskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = req.TaskID
	}

	// PPT 计费为 FLAT（每份固定单价 × 用户费率），与字数无关。
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq := YouyouPriceReq{Service: youyouPptServiceType}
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

	// 幂等保护:同一 task_id 的 ppt 订单若已存在(即已扣费落单),直接返回,不重复扣费。
	// 对齐源台 ppt_generate 的 is_charged 守卫,防止重复/重放请求二次扣费。
	var existingPptOrder int
	_ = db.GetContext(ctx, &existingPptOrder,
		"SELECT COUNT(1) FROM lc_study_yy_order WHERE task_id = ? AND service_type = ?",
		req.TaskID, youyouPptServiceType)
	if existingPptOrder > 0 {
		sendSuccess(w, map[string]interface{}{"task_id": req.TaskID}, "已提交生成任务")
		return
	}

	// 调用上游生成（表单）。上游失败一律不扣费、不落单。
	resp, status, err := doYouyouPptForm(ctx, "/api/ppt/generate-ppt", url.Values{"task_id": {req.TaskID}}, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		sendError(w, upstreamMessageFromRaw(string(resp), "PPT生成任务提交失败"), upstreamFailureWebCode(int64(status)))
		return
	}

	// 上游已接受，原子地「扣费 + 落单」。is_charged 记入 ext_json。
	ext := map[string]interface{}{"is_charged": true}
	extBytes, _ := json.Marshal(ext)
	_, _ = chargeYouyouAfterSuccess(ctx, uid, youyouPptServiceType, req.TaskID, title,
		0, base, rate, priceDec, string(extBytes), true, "优优答辩PPT")

	sendSuccess(w, map[string]interface{}{"task_id": req.TaskID}, "已提交生成任务")
}

// ================================
// 5. 状态（轮询，service_type 域内；completed 回写下载地址；failed 且已扣费自动退款）
// ================================

func youyouPptStatusHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	resp, status, err := doYouyouRequest(ctx, http.MethodGet, "/api/ppt/status/"+taskID, nil, false)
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
		// 同步状态 + 下载地址到本地订单（service_type 域内）。
		downloadURL := strings.TrimSpace(gjson.Get(bodyStr, "download_url").String())
		if downloadURL == "" {
			downloadURL = strings.TrimSpace(gjson.Get(bodyStr, "filepath").String())
		}
		_, _ = db.ExecContext(ctx,
			"UPDATE lc_study_yy_order SET status = 'completed', download_url = ? WHERE task_id = ? AND service_type = ?",
			downloadURL, taskID, youyouPptServiceType)
	case "failed":
		// 失败：已扣费(已落单)则退款（refundYouyouByTask 幂等 + service_type 域内 + final_price>0 才退）。
		// 注：上传步骤未落单，仅大纲阶段失败时无订单行，refundYouyouByTask 找不到行直接返回 nil，安全。
		reason := strings.TrimSpace(gjson.Get(bodyStr, "message").String())
		if reason == "" {
			reason = "PPT生成失败"
		}
		_ = refundYouyouByTask(ctx, taskID, youyouPptServiceType, reason, "优优答辩PPT")
	}

	var data interface{}
	if gjson.Valid(bodyStr) {
		data = gjson.Parse(bodyStr).Value()
	}
	sendSuccess(w, data, "成功")
}

// ================================
// 6. 下载（POST form 二进制代理，校验 PK 头，校验归属）
// pptx 本质是 zip，故以 "PK" 开头；非 PK 视为上游 JSON 错误，透传其 msg。
// ================================

func youyouPptDownloadHandler(w http.ResponseWriter, r *http.Request) {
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
		taskID, youyouPptServiceType); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权下载该文件", 403)
		return
	}

	respBody, status, err := doYouyouPptForm(ctx, "/api/ppt/download", url.Values{"task_id": {taskID}}, false)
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
	fileName := title + ".pptx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.presentationml.presentation")
	w.Header().Set("Content-Disposition", buildAttachmentDisposition(fileName))
	w.Header().Set("Content-Length", strconv.Itoa(len(respBody)))
	_, _ = w.Write(respBody)
}

// ================================
// 7. 历史（本地 lc_study_yy_order，service_type='ppt'，分页，最新在前，普通用户仅看自己）
// ================================

func youyouPptHistoryHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	_, pageSize, offset := getPageParams(r)

	where := "service_type = ?"
	args := []interface{}{youyouPptServiceType}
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
		FinalPrice  string  `db:"final_price"`
		Status      string  `db:"status"`
		DownloadURL *string `db:"download_url"`
		ExtJSON     *string `db:"ext_json"`
		CreateTime  string  `db:"create_time"`
		UpdateTime  string  `db:"update_time"`
	}

	listQuery := "SELECT id, uid, service_type, task_id, title, final_price, status, download_url, ext_json, create_time, update_time " +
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
		// 下载链接24小时后过期：仅 completed 计算，以 update_time（完成状态写入时刷新）为基准。
		downloadExpired := false
		if row.Status == "completed" {
			downloadExpired = youyouPptDownloadExpired(row.UpdateTime)
		}
		records = append(records, map[string]interface{}{
			"id":               row.ID,
			"uid":              row.UID,
			"service_type":     row.ServiceType,
			"task_id":          row.TaskID,
			"title":            row.Title,
			"final_price":      row.FinalPrice,
			"status":           row.Status,
			"download_url":     downloadURL,
			"ext_json":         ext,
			"create_time":      row.CreateTime,
			"download_expired": downloadExpired,
		})
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "success")
}

// youyouPptDownloadExpired 判断下载链接是否已过期(完成后 24 小时)。
// 镜像 vendor ppt_history 的 download_expired 逻辑；以完成状态写入时刷新的 update_time 为基准。
// 解析失败按已过期处理(与 vendor strtotime===false 一致)。
func youyouPptDownloadExpired(updateTime string) bool {
	updateTime = strings.TrimSpace(updateTime)
	if updateTime == "" {
		return true
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", updateTime, time.Local)
	if err != nil {
		return true
	}
	return time.Since(t) > 24*time.Hour
}
