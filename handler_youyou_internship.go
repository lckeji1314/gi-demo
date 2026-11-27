package main

import (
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
// 优优 实习系列（日志 / 周志 / 报告）
// 复用 handler_youyou.go 的 doYouyouRequest / computeYouyouPrice / chargeYouyouAfterSuccess 等基础设施，
// 镜像 handler_youyou_paper.go 试点：异步落单(上游成功后扣费)、状态轮询(service_type 限定)、二进制下载代理(校验 PK + 归属)、本地历史。
// 三个子类型共用一份订单表 lc_study_yy_order，靠 service_type 区分；无失败退款。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   sub.Post("/internship/log/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipLogGenerateHandler))))
//   sub.Get("/internship/log/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipLogStatusHandler))))
//   sub.Get("/internship/log/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipLogDownloadHandler))))
//   sub.Get("/internship/log/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipLogHistoryHandler))))
//   sub.Post("/internship/weekly/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipWeeklyGenerateHandler))))
//   sub.Get("/internship/weekly/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipWeeklyStatusHandler))))
//   sub.Get("/internship/weekly/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipWeeklyDownloadHandler))))
//   sub.Get("/internship/weekly/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipWeeklyHistoryHandler))))
//   sub.Post("/internship/report/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipReportGenerateHandler))))
//   sub.Get("/internship/report/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipReportStatusHandler))))
//   sub.Get("/internship/report/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipReportDownloadHandler))))
//   sub.Get("/internship/report/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipReportHistoryHandler))))
//
// 注：三个 download 走文件二进制透传，需在 main.go 的 skipGzipFilePrefixes 加入
//   "/api/youyou/internship/log/download"
//   "/api/youyou/internship/weekly/download"
//   "/api/youyou/internship/report/download"
// （由控制器统一处理，本文件仅声明）。

// 三个子类型的 service_type，与计费(computeYouyouPrice)及历史/状态/下载的 service_type 限定一致。
const (
	youyouInternshipLogServiceType    = "internship_log"
	youyouInternshipWeeklyServiceType = "internship_weekly"
	youyouInternshipReportServiceType = "internship_report"
)

// youyouInternshipBaseReq 三个子类型的公共表单字段（透传给上游 + 计费 + 落单标题）。
type youyouInternshipBaseReq struct {
	Company     string `json:"company" validate:"required"`
	Department  string `json:"department"`
	Position    string `json:"position" validate:"required"`
	Mentor      string `json:"mentor"`
	StartDate   string `json:"start_date"`
	EndDate     string `json:"end_date"`
	WorkContent string `json:"work_content"`
}

// youyouInternshipTitle 以"公司-职位"作为本地订单标题，供历史与下载文件名使用。
func youyouInternshipTitle(company, position string) string {
	company = strings.TrimSpace(company)
	position = strings.TrimSpace(position)
	switch {
	case company != "" && position != "":
		return company + "-" + position
	case company != "":
		return company
	default:
		return position
	}
}

// youyouInternshipGenerate 三个子类型共用的提交流程：校验 → 计费预算 → 预检余额 → 调上游 → 成功后扣费落单。
// countField 为上游计费数量字段名(log_count / weekly_count)；wordCount 为报告字数(3000/5000)，仅报告用。
// orderCount 写入订单 word_count 列(日志/周志=篇数，报告=字数)，与前端历史展示一致。
func youyouInternshipGenerate(w http.ResponseWriter, r *http.Request, serviceType, upstreamPath string,
	base youyouInternshipBaseReq, priceReq YouyouPriceReq, upstreamBody map[string]interface{}, orderCount int, logName string) {
	uid := mustGetUID(r)
	ctx := r.Context()

	cfg, err := getYouyouPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq.Service = serviceType
	priceDec := computeYouyouPrice(cfg, priceReq, rate)
	basePrice := computeYouyouPrice(cfg, priceReq, decimal.NewFromInt(1))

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

	reqBody, _ := json.Marshal(upstreamBody)
	resp, status, err := doYouyouRequest(ctx, http.MethodPost, upstreamPath, reqBody, false)
	if err != nil {
		sendError(w, upstreamErrorMessage(err, "请求上游API失败，请稍后重试"), 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendError(w, upstreamMessageFromRaw(bodyStr, "任务创建失败"), upstreamFailureWebCode(int64(status)))
		return
	}

	// 上游已接受，落单 + 扣费。公司/部门/职位/导师/日期写入 ext_json 供历史展示。
	ext := map[string]interface{}{
		"company":      base.Company,
		"department":   base.Department,
		"position":     base.Position,
		"mentor":       base.Mentor,
		"start_date":   base.StartDate,
		"end_date":     base.EndDate,
		"work_content": base.WorkContent,
	}
	extBytes, _ := json.Marshal(ext)
	title := youyouInternshipTitle(base.Company, base.Position)
	_, _ = chargeYouyouAfterSuccess(ctx, uid, serviceType, taskID, title,
		orderCount, basePrice, rate, priceDec, string(extBytes), false, logName)

	sendSuccess(w, map[string]interface{}{"task_id": taskID}, "已提交生成任务")
}

// youyouInternshipStatus 三个子类型共用的状态轮询：completed 时回写本地订单(filename 入 download_url)。
func youyouInternshipStatus(w http.ResponseWriter, r *http.Request, serviceType, upstreamPrefix string) {
	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	resp, status, err := doYouyouRequest(r.Context(), http.MethodGet, upstreamPrefix+"/status/"+taskID, nil, false)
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
		// 实习系列无失败退款，failed 不动账；completed 同步状态 + 文件名到本地订单。
		filename := strings.TrimSpace(gjson.Get(bodyStr, "filename").String())
		_, _ = db.ExecContext(r.Context(),
			"UPDATE lc_study_yy_order SET status = 'completed', download_url = ? WHERE task_id = ? AND service_type = ?",
			filename, taskID, serviceType)
	}

	var data interface{}
	if gjson.Valid(bodyStr) {
		data = gjson.Parse(bodyStr).Value()
	}
	sendSuccess(w, data, "成功")
}

// youyouInternshipDownload 三个子类型共用的二进制下载代理：校验归属 + 校验 PK 头。
func youyouInternshipDownload(w http.ResponseWriter, r *http.Request, serviceType, upstreamPrefix, defaultName string) {
	uid := mustGetUID(r)
	ctx := r.Context()

	taskID := strings.TrimSpace(chi.URLParam(r, "taskId"))
	if taskID == "" {
		sendError(w, "缺少任务ID", 400)
		return
	}

	var order struct {
		UID   int64  `db:"uid"`
		Title string `db:"title"`
	}
	if err := db.GetContext(ctx, &order,
		"SELECT uid, title FROM lc_study_yy_order WHERE task_id = ? AND service_type = ? LIMIT 1",
		taskID, serviceType); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}
	if uid != youyouAdminUID && order.UID != uid {
		sendError(w, "无权下载该文件", 403)
		return
	}

	respBody, status, err := doYouyouRequest(ctx, http.MethodGet, upstreamPrefix+"/download/"+taskID, nil, false)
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
		title = defaultName
	}
	fileName := title + ".docx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", buildAttachmentDisposition(fileName))
	w.Header().Set("Content-Length", strconv.Itoa(len(respBody)))
	_, _ = w.Write(respBody)
}

// youyouInternshipHistory 三个子类型共用的本地历史(service_type 限定，分页，普通用户仅看自己)。
func youyouInternshipHistory(w http.ResponseWriter, r *http.Request, serviceType string) {
	uid := mustGetUID(r)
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

// ================================
// 实习日志（log_count 篇数计费）
// ================================

type youyouInternshipLogReq struct {
	youyouInternshipBaseReq
	LogCount int `json:"log_count" validate:"required"`
}

func youyouInternshipLogGenerateHandler(w http.ResponseWriter, r *http.Request) {
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}
	var req youyouInternshipLogReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：公司、职位、篇数不能为空", 400)
		return
	}
	if req.LogCount <= 0 {
		sendError(w, "日志篇数必须大于 0", 400)
		return
	}

	upstreamBody := map[string]interface{}{
		"company":      req.Company,
		"department":   req.Department,
		"position":     req.Position,
		"mentor":       req.Mentor,
		"start_date":   req.StartDate,
		"end_date":     req.EndDate,
		"log_count":    req.LogCount,
		"work_content": req.WorkContent,
	}
	youyouInternshipGenerate(w, r, youyouInternshipLogServiceType, "/api/internship/log/generate",
		req.youyouInternshipBaseReq, YouyouPriceReq{Count: req.LogCount}, upstreamBody, req.LogCount, "优优实习日志")
}

func youyouInternshipLogStatusHandler(w http.ResponseWriter, r *http.Request) {
	youyouInternshipStatus(w, r, youyouInternshipLogServiceType, "/api/internship/log")
}

func youyouInternshipLogDownloadHandler(w http.ResponseWriter, r *http.Request) {
	youyouInternshipDownload(w, r, youyouInternshipLogServiceType, "/api/internship/log", "实习日志")
}

func youyouInternshipLogHistoryHandler(w http.ResponseWriter, r *http.Request) {
	youyouInternshipHistory(w, r, youyouInternshipLogServiceType)
}

// ================================
// 实习周志（weekly_count 篇数计费）
// ================================

type youyouInternshipWeeklyReq struct {
	youyouInternshipBaseReq
	WeeklyCount int `json:"weekly_count" validate:"required"`
}

func youyouInternshipWeeklyGenerateHandler(w http.ResponseWriter, r *http.Request) {
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}
	var req youyouInternshipWeeklyReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：公司、职位、篇数不能为空", 400)
		return
	}
	if req.WeeklyCount <= 0 {
		sendError(w, "周志篇数必须大于 0", 400)
		return
	}

	upstreamBody := map[string]interface{}{
		"company":      req.Company,
		"department":   req.Department,
		"position":     req.Position,
		"mentor":       req.Mentor,
		"start_date":   req.StartDate,
		"end_date":     req.EndDate,
		"weekly_count": req.WeeklyCount,
		"work_content": req.WorkContent,
	}
	youyouInternshipGenerate(w, r, youyouInternshipWeeklyServiceType, "/api/internship/weekly/generate",
		req.youyouInternshipBaseReq, YouyouPriceReq{Count: req.WeeklyCount}, upstreamBody, req.WeeklyCount, "优优实习周志")
}

func youyouInternshipWeeklyStatusHandler(w http.ResponseWriter, r *http.Request) {
	youyouInternshipStatus(w, r, youyouInternshipWeeklyServiceType, "/api/internship/weekly")
}

func youyouInternshipWeeklyDownloadHandler(w http.ResponseWriter, r *http.Request) {
	youyouInternshipDownload(w, r, youyouInternshipWeeklyServiceType, "/api/internship/weekly", "实习周志")
}

func youyouInternshipWeeklyHistoryHandler(w http.ResponseWriter, r *http.Request) {
	youyouInternshipHistory(w, r, youyouInternshipWeeklyServiceType)
}

// ================================
// 实习报告（word_count 3000/5000 平价计费）
// ================================

type youyouInternshipReportReq struct {
	youyouInternshipBaseReq
	WordCount int `json:"word_count" validate:"required"`
}

func youyouInternshipReportGenerateHandler(w http.ResponseWriter, r *http.Request) {
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}
	var req youyouInternshipReportReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：公司、职位、字数不能为空", 400)
		return
	}
	// 报告仅支持 3000 / 5000 两档平价。
	if req.WordCount != 3000 && req.WordCount != 5000 {
		sendError(w, "字数仅支持 3000 或 5000", 400)
		return
	}

	upstreamBody := map[string]interface{}{
		"company":      req.Company,
		"department":   req.Department,
		"position":     req.Position,
		"mentor":       req.Mentor,
		"start_date":   req.StartDate,
		"end_date":     req.EndDate,
		"word_count":   req.WordCount,
		"work_content": req.WorkContent,
	}
	youyouInternshipGenerate(w, r, youyouInternshipReportServiceType, "/api/internship/report/generate",
		req.youyouInternshipBaseReq, YouyouPriceReq{WordCount: req.WordCount}, upstreamBody, req.WordCount, "优优实习报告")
}

func youyouInternshipReportStatusHandler(w http.ResponseWriter, r *http.Request) {
	youyouInternshipStatus(w, r, youyouInternshipReportServiceType, "/api/internship/report")
}

func youyouInternshipReportDownloadHandler(w http.ResponseWriter, r *http.Request) {
	youyouInternshipDownload(w, r, youyouInternshipReportServiceType, "/api/internship/report", "实习报告")
}

func youyouInternshipReportHistoryHandler(w http.ResponseWriter, r *http.Request) {
	youyouInternshipHistory(w, r, youyouInternshipReportServiceType)
}
