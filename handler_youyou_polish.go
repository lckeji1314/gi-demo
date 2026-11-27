package main

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// ================================
// 优优 润色修改（文本同步 / 文档异步）
// 镜像 handler_youyou_paper.go 的约定：同步成功即扣费、异步上游接受后落单扣费、状态轮询 service_type 隔离、
// 下载二进制代理校验 PK 头 + 归属、历史本地查询。复用 handler_youyou.go 的基础设施。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   sub.Post("/polish/text", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPolishTextHandler))))
//   sub.Post("/polish/document", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPolishDocumentHandler))))
//   sub.Get("/polish/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPolishStatusHandler))))
//   sub.Get("/polish/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPolishDownloadHandler))))
//
// 注：/polish/download 走文件二进制透传，需在 main.go 的 skipGzipFilePrefixes 加入 "/api/youyou/polish/download"
// （由控制器统一处理，本文件仅声明）。

// 润色订单的 service_type（文本同步 / 文档异步）。
const (
	youyouPolishTextServiceType     = "polish_text"
	youyouPolishDocumentServiceType = "polish_document"
)

// ================================
// 1. 文本润色（同步，上游返回 polished 即视为成功，成功后扣费落单）
// ================================

// youyouPolishTextReq 文本润色请求参数（透传给上游 text/requirements）。
type youyouPolishTextReq struct {
	Text         string `json:"text" validate:"required"`
	Requirements string `json:"requirements" validate:"required"`
}

func youyouPolishTextHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}
	var req youyouPolishTextReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	req.Text = strings.TrimSpace(req.Text)
	req.Requirements = strings.TrimSpace(req.Requirements)
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：文本和修改要求不能为空", 400)
		return
	}
	wordCount := utf8.RuneCountInString(req.Text)
	if wordCount < 100 || wordCount > 3000 {
		sendError(w, "文本长度必须在 100-3000 字之间", 400)
		return
	}

	// 计费预算（上游成功后才真正扣费）：(字数/1000)×文本润色单价 ×用户费率。
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq := YouyouPriceReq{Service: youyouPolishTextServiceType, WordCount: wordCount}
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

	// 调用上游（仅透传 text/requirements）。上游失败一律不扣费。
	upBody, _ := json.Marshal(map[string]string{"text": req.Text, "requirements": req.Requirements})
	resp, status, err := doYouyouRequest(ctx, http.MethodPost, "/api/polish/text", upBody, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	bodyStr := string(resp)
	polished := gjson.Get(bodyStr, "polished").String()
	if status < http.StatusOK || status >= http.StatusMultipleChoices || polished == "" {
		sendPaperUpstreamResponseError(w, bodyStr, "文本润色失败", upstreamFailureWebCode(int64(status)))
		return
	}

	// 上游成功，落单 + 扣费。文本润色为同步结果，订单直接标记 completed。
	taskID := "polish_text_" + strconv.FormatInt(time.Now().Unix(), 10) + "_" + generateRandomString(6)
	title := buildYouyouTextPreview(req.Text)
	id, _ := chargeYouyouAfterSuccess(ctx, uid, youyouPolishTextServiceType, taskID, title,
		wordCount, base, rate, priceDec, "", false, "优优文本润色")
	if id > 0 {
		_, _ = db.ExecContext(ctx,
			"UPDATE lc_study_yy_order SET status = 'completed' WHERE id = ?", id)
	}

	sendSuccess(w, map[string]interface{}{
		"polished":   polished,
		"task_id":    taskID,
		"word_count": wordCount,
	}, upstreamMessageFromRaw(string(resp), "润色成功"))
}

// ================================
// 2. 文档润色（异步 multipart 上传，上游接受后才扣费落单）
// ================================

func youyouPolishDocumentHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	requirements := strings.TrimSpace(r.FormValue("requirements"))
	if utf8.RuneCountInString(requirements) < 2 {
		sendError(w, "请输入修改要求", 400)
		return
	}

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
	// .docx ≤ 30MB（与源台降重/降AI页一致；未超基础设施 50MB 硬限 zhiwenMaxUploadBytes）。
	const maxDocBytes int64 = 30 << 20
	if fileHeader.Size > maxDocBytes {
		sendError(w, "文档过大，最大支持 30MB", http.StatusRequestEntityTooLarge)
		return
	}

	// 计费字数：优先用前端传入的 word_count，否则按文件大小估算（KB×500，镜像上游）。
	wordCount, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("word_count")))
	if wordCount <= 0 {
		wordCount = int(fileHeader.Size/1024) * 500
	}
	if wordCount <= 0 {
		wordCount = 1000
	}

	// 计费预算（上游接受后才真正扣费）。
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	rate := getYouyouUserRate(ctx, uid)
	priceReq := YouyouPriceReq{Service: youyouPolishDocumentServiceType, WordCount: wordCount}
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

	// 透传文件 + requirements 给上游（401 自动重登重试一次）。上游失败一律不扣费。
	resp, status, err := proxyYouyouUpload(ctx, "/api/polish/document", r, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	bodyStr := string(resp)
	taskID := strings.TrimSpace(gjson.Get(bodyStr, "task_id").String())
	if status < http.StatusOK || status >= http.StatusMultipleChoices || taskID == "" {
		sendPaperUpstreamResponseError(w, bodyStr, "文档润色任务创建失败", upstreamFailureWebCode(int64(status)))
		return
	}

	// 上游已接受，落单 + 扣费。文件名记入 title 便于历史/下载命名。
	_, _ = chargeYouyouAfterSuccess(ctx, uid, youyouPolishDocumentServiceType, taskID, filename,
		wordCount, base, rate, priceDec, "", false, "优优文档润色")

	sendSuccess(w, map[string]interface{}{
		"task_id":    taskID,
		"word_count": wordCount,
	}, upstreamMessageFromRaw(string(resp), "已提交润色任务"))
}

// ================================
// 3. 状态（轮询，service_type 隔离，completed 时回写本地订单。润色无失败退款）
// ================================

func youyouPolishStatusHandler(w http.ResponseWriter, r *http.Request) {
	// 仅对文档润色异步订单回写（文本润色落单即 completed）。润色无失败退款，failed 不动账。
	youyouPollStatusAndSettle(w, r, youyouStatusOptions{
		ServiceType:     youyouPolishDocumentServiceType,
		UpstreamPath:    "/api/polish/status/",
		DownloadURLKeys: []string{"filepath"},
		RefundOnFailed:  false,
	})
}

// ================================
// 4. 下载（二进制代理，校验 PK 头，校验归属。仅文档润色）
// ================================

func youyouPolishDownloadHandler(w http.ResponseWriter, r *http.Request) {
	youyouDownloadBinary(w, r, youyouDownloadOptions{
		ServiceType:  youyouPolishDocumentServiceType,
		UpstreamPath: "/api/polish/download/",
		BuildFileName: func(title string) string {
			return strings.TrimSuffix(title, ".docx") + "-润色.docx"
		},
	})
}

// buildYouyouTextPreview 取文本前 30 字作为同步订单标题，便于历史展示。
func buildYouyouTextPreview(text string) string {
	const maxRunes = 30
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return string(runes)
}
