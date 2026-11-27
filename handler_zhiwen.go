package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"golang.org/x/sync/singleflight"
)

type zhiwenStreamContextKey struct{}

// zhiwenStreamState 保存网站流式生成的正文、源台订单号和结算状态。
type zhiwenStreamState struct {
	remoteOrderNo         string
	settlementPending     bool
	streamMessage         string
	streamContent         strings.Builder
	streamContentOverflow bool
}

// ================================
// 智文 API 核心配置与 Token 管理
// ================================

var (
	zhiwenToken             string
	zhiwenTokenMutex        sync.RWMutex
	zhiwenSfg               singleflight.Group
	zhiwenOrderMappingMutex sync.Mutex
)

const (
	// 智文上传文件最大 50MB。前端需要明确限制 file <= 50MB。
	zhiwenMaxUploadBytes int64 = 50 << 20

	// multipart 表单解析时最多只把 8MB 放内存，超过部分落临时文件。
	zhiwenMultipartMemory int64 = 8 << 20

	// 请求体硬限制：文件 50MB + multipart/form 字段和边界预留 2MB。
	zhiwenUploadBodyLimit int64 = zhiwenMaxUploadBytes + (2 << 20)

	// 智文上传接口响应体最大读取 10MB，防止上游异常返回超大 body 打爆内存。
	zhiwenMaxUpstreamRespBytes int64 = 10 << 20
)

func parseZhiwenUploadForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, zhiwenUploadBodyLimit)

	if err := r.ParseMultipartForm(zhiwenMultipartMemory); err != nil {
		sendError(w, "上传文件超出限制或格式非法，文件最大支持 50MB", http.StatusRequestEntityTooLarge)
		return false
	}

	fileHeaders := r.MultipartForm.File["file"]
	if len(fileHeaders) == 0 || fileHeaders[0] == nil {
		sendError(w, "缺少有效载荷(File)", 400)
		return false
	}

	if fileHeaders[0].Size <= 0 {
		sendError(w, "上传文件不能为空", 400)
		return false
	}

	if fileHeaders[0].Size > zhiwenMaxUploadBytes {
		sendError(w, "上传文件过大，最大支持 50MB", http.StatusRequestEntityTooLarge)
		return false
	}

	return true
}

func cleanupZhiwenMultipartForm(r *http.Request) {
	if r != nil && r.MultipartForm != nil {
		_ = r.MultipartForm.RemoveAll()
	}
}

// zhiwenSlowUploadTimeout 上传/解析字数/文件降重 这类慢接口的业务超时上限。
const zhiwenSlowUploadTimeout = 5 * time.Minute

// prepareZhiwenSlowRequest 解除 http.Server 的连接级读写 deadline（ReadTimeout/WriteTimeout 会在
// 慢上传/上游降重还没返回时直接掐断 TCP，浏览器侧表现为 ERR_CONNECTION_RESET），
// 并返回一个带明确业务超时的 ctx，超时控制交给 ctx 而非连接 deadline。
func prepareZhiwenSlowRequest(w http.ResponseWriter, r *http.Request) (context.Context, context.CancelFunc) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	return context.WithTimeout(r.Context(), zhiwenSlowUploadTimeout)
}

func readZhiwenLimitedBody(reader io.Reader) ([]byte, error) {
	limited := io.LimitReader(reader, zhiwenMaxUpstreamRespBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > zhiwenMaxUpstreamRespBytes {
		return nil, errors.New("智文上游响应过大")
	}
	return body, nil
}

func safeMultipartFilename(filename string) string {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return "upload.bin"
	}
	replacer := strings.NewReplacer(
		"\\", "_",
		"/", "_",
		"\r", "_",
		"\n", "_",
		`"`, "_",
	)
	return replacer.Replace(filename)
}

func copyZhiwenUploadToTemp(file multipart.File) (string, func(), error) {
	tmp, err := os.CreateTemp("", "zhiwen-upload-*")
	if err != nil {
		return "", nil, fmt.Errorf("创建上传临时文件失败: %w", err)
	}

	cleanup := func() {
		name := tmp.Name()
		_ = tmp.Close()
		_ = os.Remove(name)
	}

	written, copyErr := io.CopyN(tmp, file, zhiwenMaxUploadBytes+1)
	if copyErr != nil && copyErr != io.EOF {
		cleanup()
		return "", nil, fmt.Errorf("保存上传临时文件失败: %w", copyErr)
	}
	if written > zhiwenMaxUploadBytes {
		cleanup()
		return "", nil, errors.New("上传文件过大，最大支持 50MB")
	}

	if err := tmp.Close(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("关闭上传临时文件失败: %w", err)
	}

	return tmp.Name(), cleanup, nil
}

func buildZhiwenMultipartBodyTemp(uploadPath, filename, contentType string, fields map[string][]string) (*os.File, string, func(), error) {
	bodyFile, err := os.CreateTemp("", "zhiwen-multipart-*")
	if err != nil {
		return nil, "", nil, fmt.Errorf("创建 multipart 临时文件失败: %w", err)
	}

	cleanup := func() {
		name := bodyFile.Name()
		_ = bodyFile.Close()
		_ = os.Remove(name)
	}

	writer := multipart.NewWriter(bodyFile)

	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, safeMultipartFilename(filename)))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	h.Set("Content-Type", contentType)

	part, err := writer.CreatePart(h)
	if err != nil {
		cleanup()
		return nil, "", nil, err
	}

	src, err := os.Open(uploadPath)
	if err != nil {
		cleanup()
		return nil, "", nil, fmt.Errorf("打开上传临时文件失败: %w", err)
	}
	if _, err := io.Copy(part, src); err != nil {
		_ = src.Close()
		cleanup()
		return nil, "", nil, fmt.Errorf("写入 multipart 文件字段失败: %w", err)
	}
	_ = src.Close()

	for key, values := range fields {
		if key == "file" {
			continue
		}
		for _, value := range values {
			if err := writer.WriteField(key, value); err != nil {
				cleanup()
				return nil, "", nil, err
			}
		}
	}

	if err := writer.Close(); err != nil {
		cleanup()
		return nil, "", nil, err
	}

	if _, err := bodyFile.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, "", nil, err
	}

	return bodyFile, writer.FormDataContentType(), cleanup, nil
}

func sendZhiwenUploadOnce(ctx context.Context, baseURL, path, token, uploadPath, filename, fileContentType string, fields map[string][]string) (responseRaw []byte, responseStatus int, responseErr error) {
	defer func() {
		if responseErr != nil {
			logUpstreamFailure(ctx, path, responseErr, string(responseRaw))
		}
	}()
	bodyFile, contentType, cleanup, err := buildZhiwenMultipartBodyTemp(uploadPath, filename, fileContentType, fields)
	if err != nil {
		return nil, 0, err
	}
	defer cleanup()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+path, bodyFile)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)

	// 使用长超时上传客户端，避免 globalHttpClient 的 30s 死超时掐断慢上传/解析/降重。
	resp, err := upstreamUploadHTTPClient.Do(req)
	if err != nil {
		return nil, 0, normalizeUpstreamRequestError(err)
	}
	defer resp.Body.Close()

	respBody, readErr := readZhiwenLimitedBody(resp.Body)
	respBody = normalizeZhiwenMessage(respBody)
	observeZhiwenResponse(ctx, path, resp.StatusCode, respBody)
	if readErr != nil {
		return nil, resp.StatusCode, fmt.Errorf("读取智文上传响应失败: %w", readErr)
	}

	return respBody, resp.StatusCode, nil
}

// ZhiwenPriceConfig 价格配置结构（全部使用 decimal.Decimal，禁止 float64）
type ZhiwenPriceConfig struct {
	Paper6000      decimal.Decimal `json:"paper_6000_price"`
	Paper8000      decimal.Decimal `json:"paper_8000_price"`
	Paper10000     decimal.Decimal `json:"paper_10000_price"`
	Paper12000     decimal.Decimal `json:"paper_12000_price"`
	Paper15000     decimal.Decimal `json:"paper_15000_price"`
	TaskBook       decimal.Decimal `json:"task_book_price"`
	Proposal       decimal.Decimal `json:"proposal_price"`
	EditParagraph  decimal.Decimal `json:"edit_paragraph_price"`
	ReduceRate     decimal.Decimal `json:"reduce重复率_price"`
	ReduceAIGCRate decimal.Decimal `json:"reduce_aigc_rate_price"`
	ReduceAIGC     decimal.Decimal `json:"reduce_aigc_price"`
}

// ZwOrderRow 本地订单表映射（Price 改为 *string 接收 NULL）
type ZwOrderRow struct {
	ID              int64  `db:"id"`
	UID             int64  `db:"uid"`
	OrderNo         string `db:"order_no"`
	ShopCode        string `db:"shop_code"`
	PaperTitle      string `db:"paper_title"`
	ProductName     string `db:"product_name"`
	StudentName     string `db:"student_name"`
	OrderStatus     int    `db:"order_status"`
	Price           string `db:"price"`
	CreateTime      string `db:"create_time"`
	ResultContent   string `db:"result_content"`
	ResultSnapshot  string `db:"result_snapshot"`
	ResultComplete  bool   `db:"result_complete"`
	ResultSavedAt   string `db:"result_saved_at"`
	SourceCheckedAt string `db:"source_checked_at"`
}

// ================================
// 智文下单请求参数（带 validator 强类型校验）
// ================================

// PaperOrderCreateReq 论文下单请求参数
type PaperOrderCreateReq struct {
	Shopcode    string `json:"shopcode" validate:"required"`
	Title       string `json:"title" validate:"required"`
	StudentName string `json:"studentName"`
	Ktbg        int    `json:"ktbg"`
	Rws         int    `json:"rws"`
	Jiangchong  int    `json:"jiangchong"`
}

// ================================
// 货源配置缓存
// ================================

// getZhiwenHuoyuan 获取智文货源配置（走缓存）
func getZhiwenHuoyuan() (*HuoyuanRow, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hy, err := GetHuoyuanCached(ctx, "智文")
	if err != nil || hy == nil {
		return nil, errors.New("未找到有效的智文货源配置")
	}
	if hy.URL == "" || hy.User == "" || hy.Pass == "" {
		return nil, errors.New("智文货源配置信息不完整")
	}
	return hy, nil
}

// ================================
// Token 管理
// ================================

func getZhiwenToken(ctx context.Context, forceRefresh bool) (string, error) {
	if !forceRefresh {
		zhiwenTokenMutex.RLock()
		t := zhiwenToken
		zhiwenTokenMutex.RUnlock()
		if t != "" {
			return t, nil
		}
	}

	v, err, _ := zhiwenSfg.Do("zhiwen_login", func() (interface{}, error) {
		hy, err := getZhiwenHuoyuan()
		if err != nil {
			return "", err
		}

		loginURL := strings.TrimRight(hy.URL, "/") + "/prod-api/login"
		payload := map[string]string{
			"username": hy.User,
			"password": hy.Pass,
		}
		bs, _ := json.Marshal(payload)

		req, err := http.NewRequestWithContext(ctx, "POST", loginURL, bytes.NewReader(bs))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := DoUpstreamHTTPRequest(req)
		if err != nil {
			return "", normalizeUpstreamRequestError(err)
		}
		defer resp.Body.Close()

		respBody, readErr := io.ReadAll(resp.Body)
		respBody = normalizeZhiwenMessage(respBody)
		observeZhiwenResponse(ctx, loginURL, resp.StatusCode, respBody)
		if readErr != nil {
			logUpstreamFailure(ctx, loginURL, readErr, string(respBody))
			return "", fmt.Errorf("读取智文登录响应失败: %w", readErr)
		}
		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			return "", &upstreamAPIError{Kind: "http", HTTPStatus: http.StatusBadGateway, Message: upstreamMessageFromRaw(string(respBody), fmt.Sprintf("智文登录HTTP状态异常: %d", resp.StatusCode)), Raw: string(respBody)}
		}

		var ret struct {
			Code  int    `json:"code"`
			Msg   string `json:"msg"`
			Token string `json:"token"`
		}
		if err := json.Unmarshal(respBody, &ret); err != nil {
			return "", &upstreamAPIError{Kind: "invalid_response", HTTPStatus: resp.StatusCode, Message: "解析智文登录响应失败", Raw: string(respBody)}
		}

		if ret.Code != 200 {
			return "", &upstreamAPIError{Kind: "business", HTTPStatus: resp.StatusCode, Message: "智文登录被拒绝: " + upstreamMessageFromRaw(string(respBody), ret.Msg), Raw: string(respBody)}
		}
		if strings.TrimSpace(ret.Token) == "" {
			return "", &upstreamAPIError{Kind: "invalid_response", HTTPStatus: resp.StatusCode, Message: "智文登录成功但未返回token", Raw: string(respBody)}
		}

		zhiwenTokenMutex.Lock()
		zhiwenToken = ret.Token
		zhiwenTokenMutex.Unlock()

		return ret.Token, nil
	})

	if err != nil {
		return "", err
	}
	return v.(string), nil
}

// doZhiwenRequest 智文 API 请求（接收外部传入的 ctx，防止 Goroutine 泄漏）
func doZhiwenRequest(ctx context.Context, method, path string, body []byte, isRetry bool) (responseRaw []byte, responseStatus int, responseErr error) {
	defer func() {
		if responseErr != nil {
			logUpstreamFailure(ctx, path, responseErr, string(responseRaw))
		}
	}()
	token, err := getZhiwenToken(ctx, false)
	if err != nil {
		return nil, 500, err
	}

	hy, err := getZhiwenHuoyuan()
	if err != nil {
		return nil, 500, err
	}

	fullURL := strings.TrimRight(hy.URL, "/") + path
	var req *http.Request

	if body != nil {
		req, err = http.NewRequestWithContext(ctx, method, fullURL, bytes.NewReader(body))
	} else {
		req, err = http.NewRequestWithContext(ctx, method, fullURL, nil)
	}
	if err != nil {
		return nil, 500, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := DoUpstreamHTTPRequest(req)
	if err != nil {
		return nil, 500, normalizeUpstreamRequestError(err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	respBody = normalizeZhiwenMessage(respBody)
	observeZhiwenResponse(ctx, path, resp.StatusCode, respBody)
	if err != nil {
		return nil, 500, fmt.Errorf("读取智文响应失败: %w", err)
	}

	if resp.StatusCode == 401 || bytes.Contains(respBody, []byte(`"code":401`)) {
		if !isRetry {
			_, _ = getZhiwenToken(ctx, true)
			return doZhiwenRequest(ctx, method, path, body, true)
		}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return respBody, resp.StatusCode, &upstreamAPIError{Kind: "http", HTTPStatus: http.StatusBadGateway, Message: upstreamMessageFromRaw(string(respBody), fmt.Sprintf("智文HTTP状态异常: %d", resp.StatusCode)), Raw: string(respBody)}
	}

	return respBody, resp.StatusCode, nil
}

// ================================
// 核心工具：gjson 极速响应解析（彻底消灭 map[string]interface{}）
// ================================

// processZhiwenResponse 使用 gjson 提取字段，禁止 json.Unmarshal
func processZhiwenResponse(w http.ResponseWriter, respBody []byte) {
	respBody = normalizeZhiwenMessage(respBody)
	bodyStr := string(respBody)
	code := upstreamJSONCode(bodyStr, "code")
	msg := upstreamMessageFromRawOptional(bodyStr)
	if msg == "" {
		if code == 200 {
			msg = "操作成功"
		} else {
			msg = "操作失败"
		}
	}

	if code == 200 {
		data := gjson.Get(bodyStr, "data")
		if !data.Exists() || data.String() == "" {
			// 清理外壳后 data 为空时，把 msg 内容作为 data 返回
			dataStr, _ := sjson.Delete(bodyStr, "code")
			dataStr, _ = sjson.Delete(dataStr, "msg")
			dataStr, _ = sjson.Delete(dataStr, "message")
			dataStr, _ = sjson.Delete(dataStr, "success")
			if dataStr == "{}" || dataStr == "" {
				if strings.HasPrefix(msg, "http://") || strings.HasPrefix(msg, "https://") {
					sendSuccess(w, map[string]string{"url": msg}, "获取下载地址成功")
					return
				}
				sendSuccess(w, msg, msg)
				return
			}
			sendSuccess(w, gjson.Parse(dataStr).Value(), msg)
			return
		}
		sendSuccess(w, data.Value(), msg)
	} else {
		errorCode := upstreamFailureWebCode(code)
		sendUpstreamError(w, &upstreamAPIError{
			Kind: "business", HTTPStatus: errorCode,
			Message: upstreamMessageFromRaw(bodyStr, msg), Raw: bodyStr,
		}, msg, errorCode)
	}
}

// Native versions use msg; nested platforms use message. Keep the existing
// shared error pipeline while making the standard message authoritative here.
func normalizeZhiwenMessage(body []byte) []byte {
	if !gjson.ValidBytes(body) {
		return body
	}
	message := gjson.GetBytes(body, "message")
	if message.Type == gjson.String && strings.TrimSpace(message.String()) != "" {
		if normalized, err := sjson.SetBytes(body, "msg", strings.TrimSpace(message.String())); err == nil {
			return normalized
		}
	}
	return body
}

// observeZhiwenResponse 只补充异常诊断，保留各调用点原有的成功条件。
func observeZhiwenResponse(ctx context.Context, operation string, status int, body []byte) {
	raw := string(body)
	observeUpstreamResponse(ctx, operation, status, raw)
	if !gjson.Valid(raw) && !bytes.HasPrefix(body, []byte("PK")) && !bytes.HasPrefix(body, []byte("%PDF-")) && !strings.HasPrefix(http.DetectContentType(body), "image/") {
		logUpstreamFailure(ctx, operation, &upstreamAPIError{Kind: "invalid_response", HTTPStatus: status, Message: "智文上游返回非JSON响应", Raw: raw}, raw)
	}
}

// ================================
// 价格测算工具（decimal 精确计算）
// ================================

func getZhiwenPriceConfig() (*ZhiwenPriceConfig, error) {
	cfgStr, err := GetConfigFromDB("paper_config")
	if err != nil || cfgStr == "" {
		return nil, errors.New("获取定价配置失败")
	}
	var cfg ZhiwenPriceConfig
	// 解析时先将 JSON 字符串转为 float64，再用 decimal.NewFromFloat 防止精度丢失
	var raw struct {
		Paper6000      float64 `json:"paper_6000_price"`
		Paper8000      float64 `json:"paper_8000_price"`
		Paper10000     float64 `json:"paper_10000_price"`
		Paper12000     float64 `json:"paper_12000_price"`
		Paper15000     float64 `json:"paper_15000_price"`
		TaskBook       float64 `json:"task_book_price"`
		Proposal       float64 `json:"proposal_price"`
		EditParagraph  float64 `json:"edit_paragraph_price"`
		ReduceRate     float64 `json:"reduce重复率_price"`
		ReduceAIGCRate float64 `json:"reduce_aigc_rate_price"`
		ReduceAIGC     float64 `json:"reduce_aigc_price"`
	}
	if err := json.Unmarshal([]byte(cfgStr), &raw); err != nil {
		return nil, errors.New("定价配置解析错误")
	}
	cfg.Paper6000 = decimal.NewFromFloat(raw.Paper6000)
	cfg.Paper8000 = decimal.NewFromFloat(raw.Paper8000)
	cfg.Paper10000 = decimal.NewFromFloat(raw.Paper10000)
	cfg.Paper12000 = decimal.NewFromFloat(raw.Paper12000)
	cfg.Paper15000 = decimal.NewFromFloat(raw.Paper15000)
	cfg.TaskBook = decimal.NewFromFloat(raw.TaskBook)
	cfg.Proposal = decimal.NewFromFloat(raw.Proposal)
	cfg.EditParagraph = decimal.NewFromFloat(raw.EditParagraph)
	cfg.ReduceRate = decimal.NewFromFloat(raw.ReduceRate)
	cfg.ReduceAIGCRate = decimal.NewFromFloat(raw.ReduceAIGCRate)
	cfg.ReduceAIGC = decimal.NewFromFloat(raw.ReduceAIGC)
	return &cfg, nil
}

// getUserAddPrice 获取用户加价倍率（返回 decimal.Decimal，优先走缓存）
func getUserAddPrice(ctx context.Context, uid int64) (decimal.Decimal, error) {
	addprice, err := GetUserAddpriceCached(ctx, uid)
	if err != nil {
		return decimal.NewFromInt(1), nil
	}
	if addprice <= 0 {
		return decimal.NewFromInt(1), nil
	}
	return decimal.NewFromFloat(addprice), nil
}

// ensureDecimalNonNegative 确保 decimal 不为负
func ensureDecimalNonNegative(d decimal.Decimal) decimal.Decimal {
	if d.IsNegative() {
		return decimal.Zero
	}
	return d
}

type zhiwenRemoteOrder struct {
	OrderNo  string
	Title    string
	Raw      string
	State    int
	HasState bool
}

func zhiwenOrderTime(value string) time.Time {
	value = strings.TrimSpace(value)
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed
	}
	parsed, _ := time.ParseInLocation("2006-01-02 15:04:05", value, time.FixedZone("CST", 8*60*60))
	return parsed
}

func zhiwenDisplayTime(value string) string {
	if parsed := zhiwenOrderTime(value); !parsed.IsZero() {
		return parsed.In(time.FixedZone("CST", 8*60*60)).Format("2006-01-02 15:04:05")
	}
	return value
}

func zhiwenMappingPending(orderNo string) bool {
	return strings.TrimSpace(orderNo) == "" || strings.HasPrefix(orderNo, "api-pending:")
}

func zhiwenOrderDisplayRow(local ZwOrderRow, remote gjson.Result, synced bool) map[string]interface{} {
	conflict := remote.Exists() && !zhiwenRemoteMatchesLocal(parseZhiwenRemoteOrder(remote.Raw), local)
	sourceAvailable := remote.Exists()
	if conflict {
		remote = gjson.Result{}
	}
	remote = zhiwenRetainedResult(local, remote)
	row := make(map[string]interface{})
	for key, value := range remote.Map() {
		row[key] = value.Value()
	}
	row["id"] = local.OrderNo
	if zhiwenMappingPending(local.OrderNo) {
		row["id"] = fmt.Sprintf("local-%d", local.ID)
	}
	row["local_id"], row["uid"], row["price"] = local.ID, local.UID, local.Price
	row["order_no"] = local.OrderNo
	row["createTime"] = zhiwenDisplayTime(local.CreateTime)
	if created := remote.Get("createTime").String(); created != "" {
		row["source_create_time"] = zhiwenDisplayTime(created)
	}
	row["source_deleted"] = false
	row["mapping_conflict"] = conflict
	row["mapping_pending"] = zhiwenMappingPending(local.OrderNo)
	row["sync_pending"] = conflict || !synced || !sourceAvailable
	row["result_saved"] = local.ResultComplete && local.ResultContent != ""
	row["result_saved_at"] = local.ResultSavedAt
	zhiwenSetDefault(row, "title", local.PaperTitle)
	zhiwenSetDefault(row, "shopname", local.ProductName)
	row["studentName"] = remote.Get("studentName").String()
	zhiwenSetDefault(row, "shopcode", local.ShopCode)
	zhiwenSetDefault(row, "state", local.OrderStatus)
	if local.ShopCode == "rws" || local.ShopCode == "ktbg" {
		row["shopcode"], row["shopname"] = local.ShopCode, local.ProductName
		row["url"] = remote.Get(local.ShopCode).String()
	}
	delete(row, "createBy")
	return row
}

// An exact result, matching service and submission window must identify one
// source order. Empty titles and the newest available order are not evidence.
func zhiwenFindStreamOrder(rows []gjson.Result, local ZwOrderRow, content string, submittedAt time.Time, known map[string]struct{}) (zhiwenRemoteOrder, bool) {
	normalize := func(value string) string { return strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n")) }
	content = normalize(content)
	if content == "" || submittedAt.IsZero() {
		return zhiwenRemoteOrder{}, false
	}
	var match zhiwenRemoteOrder
	for _, row := range rows {
		order := parseZhiwenRemoteOrder(row.Raw)
		if order.OrderNo == "" {
			continue
		}
		if _, exists := known[order.OrderNo]; exists {
			continue
		}
		code, name := row.Get("shopcode").String(), strings.ToLower(row.Get("shopname").String())
		serviceMatches := false
		switch local.ShopCode {
		case "aigc", "text_aigc":
			serviceMatches = code == "aigc_word" || code == "aigc"
		case "rewrite", "text_rewrite":
			serviceMatches = code == "rewrite" || (code == "jiangchong" && strings.Contains(name, "按字数"))
		case "para", "para_edit":
			serviceMatches = code == "para" || code == "xiugai" || strings.Contains(name, "段落修改")
		}
		created := zhiwenOrderTime(row.Get("createTime").String())
		if !serviceMatches || created.IsZero() || created.Before(submittedAt.Add(-5*time.Second)) || created.After(submittedAt.Add(5*time.Minute)) {
			continue
		}
		result := row.Get("reportContent").String()
		if result == "" {
			result = row.Get("content").String()
		}
		if normalize(result) != content {
			continue
		}
		if match.OrderNo != "" && match.OrderNo != order.OrderNo {
			return zhiwenRemoteOrder{}, false
		}
		match = order
	}
	return match, match.OrderNo != ""
}

// Honor source pagination, including servers that cap pageSize silently.
func zhiwenRemoteRows(ctx context.Context, params url.Values) ([]gjson.Result, string, error) {
	query := make(url.Values, len(params)+2)
	for key, values := range params {
		query[key] = append([]string(nil), values...)
	}
	params = query
	if params.Get("pageSize") == "" {
		params.Set("pageSize", "200")
	}
	rows := []gjson.Result{}
	seen := map[string]bool{}
	message := "获取成功"
	// 固定 20 页会把超过 4000 单的账号截断，被截断的老单会一直显示"未同步"、
	// 留存任务也永远补不回来。有 total 时按 total 推导页数，上限放宽到 200 页兜底。
	maxPages := 20
	for page := 1; page <= maxPages; page++ {
		params.Set("pageNum", strconv.Itoa(page))
		body, _, err := doZhiwenRequest(ctx, "GET", "/prod-api/system/lunwen/list?"+params.Encode(), nil, false)
		if err != nil {
			return rows, message, err
		}
		if upstreamJSONCode(string(body), "code") != 200 {
			return rows, message, &upstreamAPIError{Kind: "business", Message: upstreamMessageFromRaw(string(body), "查询订单失败"), Raw: string(body)}
		}
		message = upstreamMessageFromRaw(string(body), "获取成功")
		items := gjson.GetBytes(body, "rows")
		if !items.IsArray() {
			items = gjson.GetBytes(body, "data.rows")
		}
		if !items.IsArray() {
			return rows, message, errors.New("上游订单列表格式不正确")
		}
		batch, added := items.Array(), 0
		for _, item := range batch {
			id := zhiwenResultString(item.Get("id"))
			if id != "" && !seen[id] {
				seen[id] = true
				rows = append(rows, item)
				added++
			}
		}
		total := gjson.GetBytes(body, "total")
		if !total.Exists() {
			total = gjson.GetBytes(body, "data.total")
		}
		// 用"服务端这次真正返回的条数"而不是我们请求的 pageSize 推页数：
		// 上游可能把 pageSize 静默压到更小，按请求值推会少算页数、把账号截断。
		pageSize, _ := strconv.Atoi(params.Get("pageSize"))
		if effective := len(batch); effective > 0 && effective < pageSize {
			pageSize = effective
		}
		if total.Exists() && pageSize > 0 && page == 1 {
			if wanted := (int(total.Int()) + pageSize - 1) / pageSize; wanted > maxPages {
				// 必须封顶：上游把 pageSize 压小、total 又很大时，不封顶会放大成几千次上游请求。
				maxPages = wanted
				if maxPages > 200 {
					maxPages = 200
				}
			}
		}
		if len(batch) == 0 || added == 0 || (total.Exists() && int64(len(rows)) >= total.Int()) || (!total.Exists() && pageSize > 0 && len(batch) < pageSize) {
			return rows, message, nil
		}
		if page == 1 && pageSize > 0 && len(batch) < pageSize {
			params.Set("pageSize", strconv.Itoa(len(batch)))
		}
	}
	return rows, message, nil
}

func zhiwenLookupStreamOrder(ctx context.Context, shopCode, content string, submittedAt time.Time) (zhiwenRemoteOrder, bool, error) {
	rows, _, err := zhiwenRemoteRows(ctx, nil)
	if err != nil || len(rows) == 0 {
		return zhiwenRemoteOrder{}, false, err
	}
	var ids []string
	if err := db.SelectContext(ctx, &ids, "SELECT order_no FROM lc_study_zw_order WHERE order_no <> ''"); err != nil {
		return zhiwenRemoteOrder{}, false, err
	}
	known := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		known[id] = struct{}{}
	}
	order, ok := zhiwenFindStreamOrder(rows, ZwOrderRow{ShopCode: shopCode}, content, submittedAt, known)
	return order, ok, nil
}

func asyncResolveZhiwenStreamOrder(uid, localID int64, shopCode, content string, submittedAt time.Time) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for attempt := 0; attempt < 6; attempt++ {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			zhiwenOrderMappingMutex.Lock()
			order, found, err := zhiwenLookupStreamOrder(ctx, shopCode, content, submittedAt)
			if found {
				_, err = db.ExecContext(ctx, "UPDATE lc_study_zw_order SET order_no = ?, order_status = 2 WHERE id = ? AND uid = ? AND order_no LIKE 'api-pending:%'", order.OrderNo, localID, uid)
			}
			zhiwenOrderMappingMutex.Unlock()
			if found || err != nil {
				return
			}
		}
	}()
}

func loadZhiwenKnownOrderNos(ctx context.Context) map[string]struct{} {
	known := make(map[string]struct{})
	var orderNos []string
	if err := db.SelectContext(ctx, &orderNos, "SELECT order_no FROM lc_study_zw_order WHERE order_no <> ''"); err != nil {
		return known
	}
	for _, orderNo := range orderNos {
		orderNo = strings.TrimSpace(orderNo)
		if orderNo != "" {
			known[orderNo] = struct{}{}
		}
	}
	return known
}

func zhiwenResultString(result gjson.Result) string {
	if !result.Exists() {
		return ""
	}
	raw := strings.TrimSpace(result.Raw)
	if raw == "" {
		return strings.TrimSpace(result.String())
	}
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		if unquoted, err := strconv.Unquote(raw); err == nil {
			return strings.TrimSpace(unquoted)
		}
		return strings.Trim(raw, `"`)
	}
	if result.Type == gjson.Number || result.Type == gjson.True || result.Type == gjson.False {
		return raw
	}
	return strings.TrimSpace(result.String())
}

func parseZhiwenRemoteOrder(raw string) zhiwenRemoteOrder {
	order := zhiwenRemoteOrder{
		OrderNo: zhiwenResultString(gjson.Get(raw, "id")),
		Title:   zhiwenResultString(gjson.Get(raw, "title")),
		Raw:     raw,
	}
	stateText := zhiwenResultString(gjson.Get(raw, "state"))
	if stateText != "" {
		if state, err := strconv.Atoi(stateText); err == nil {
			order.State = state
			order.HasState = true
		}
	}
	return order
}

func zhiwenLooksLikeRemoteOrderNo(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) < 10 {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func zhiwenFirstJSONString(raw string, paths ...string) string {
	for _, path := range paths {
		if value := zhiwenResultString(gjson.Get(raw, path)); value != "" {
			return value
		}
	}
	return ""
}

func zhiwenRemoteOrderFromResponse(raw string) (zhiwenRemoteOrder, bool) {
	orderNo := zhiwenFirstJSONString(raw,
		"id", "orderId", "orderNo", "order_id", "order_no",
		"data.id", "data.orderId", "data.orderNo", "data.order_id", "data.order_no",
		"data.lunwenId", "data.lunwen.id", "rows.0.id",
	)
	if orderNo == "" {
		data := gjson.Get(raw, "data")
		if data.Exists() && (data.Type == gjson.String || data.Type == gjson.Number) {
			if value := zhiwenResultString(data); zhiwenLooksLikeRemoteOrderNo(value) {
				orderNo = value
			}
		}
	}
	if orderNo == "" {
		return zhiwenRemoteOrder{}, false
	}

	order := zhiwenRemoteOrder{
		OrderNo: orderNo,
		Title: zhiwenFirstJSONString(raw,
			"title", "paperTitle", "name",
			"data.title", "data.paperTitle", "data.name",
			"data.lunwen.title", "rows.0.title",
		),
		Raw: raw,
	}
	stateText := zhiwenFirstJSONString(raw, "state", "data.state", "rows.0.state")
	if stateText != "" {
		if state, err := strconv.Atoi(stateText); err == nil {
			order.State = state
			order.HasState = true
		}
	}
	return order, true
}

func zhiwenTitleWithoutDocExt(title string) string {
	title = strings.TrimSpace(title)
	lower := strings.ToLower(title)
	for _, ext := range []string{".docx", ".doc"} {
		if strings.HasSuffix(lower, ext) {
			return strings.TrimSpace(title[:len(title)-len(ext)])
		}
	}
	return title
}

func zhiwenTitlesLikelySame(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		return true
	}
	if a == b {
		return true
	}
	na := zhiwenTitleWithoutDocExt(a)
	nb := zhiwenTitleWithoutDocExt(b)
	if na == nb {
		return true
	}
	return strings.Contains(a, b) || strings.Contains(b, a) || strings.Contains(na, nb) || strings.Contains(nb, na)
}

func zhiwenUploadFileTitle(r *http.Request) string {
	if r == nil || r.MultipartForm == nil {
		return ""
	}
	files := r.MultipartForm.File["file"]
	if len(files) == 0 || files[0] == nil {
		return ""
	}
	name := strings.TrimSpace(files[0].Filename)
	if name == "" {
		return ""
	}
	if idx := strings.LastIndexAny(name, `/\`); idx >= 0 && idx+1 < len(name) {
		name = name[idx+1:]
	}
	return zhiwenTitleWithoutDocExt(name)
}

func findZhiwenOrderInRows(rows []gjson.Result, title string, exclude map[string]struct{}) (zhiwenRemoteOrder, bool) {
	wantTitle := strings.TrimSpace(title)
	if wantTitle == "" {
		return zhiwenRemoteOrder{}, false
	}
	var match zhiwenRemoteOrder

	for _, row := range rows {
		order := parseZhiwenRemoteOrder(row.Raw)
		if order.OrderNo == "" {
			continue
		}
		if exclude != nil {
			if _, ok := exclude[order.OrderNo]; ok {
				continue
			}
		}

		if zhiwenTitleWithoutDocExt(order.Title) == zhiwenTitleWithoutDocExt(wantTitle) {
			if match.OrderNo != "" && match.OrderNo != order.OrderNo {
				return zhiwenRemoteOrder{}, false
			}
			match = order
		}
	}
	return match, match.OrderNo != ""
}

func queryZhiwenRemoteOrder(ctx context.Context, shopName, shopId, title string, exclude map[string]struct{}) (zhiwenRemoteOrder, bool, error) {
	searchParams := url.Values{}
	searchParams.Set("pageNum", "1")
	searchParams.Set("pageSize", "20")
	if shopName != "" {
		searchParams.Set("shopname", shopName)
	}
	// 上游实测静默忽略 shopId，绝不能再拿它当过滤条件。这里传入的是源台雪花商品ID
	// （如 1893641739861135361），而源台的 shopcode 是 6000/jiangchong/aigc_word 这类商品编码：
	// 把前者当 shopcode 下发会返回零条，反而静默破坏降重类的订单匹配。只保留实测生效的 shopname 过滤。
	if title != "" {
		searchParams.Set("title", title)
	}

	respBody, status, err := doZhiwenRequest(ctx, "GET", "/prod-api/system/lunwen/list?"+searchParams.Encode(), nil, false)
	if err != nil {
		return zhiwenRemoteOrder{}, false, err
	}
	if status != http.StatusOK {
		return zhiwenRemoteOrder{}, false, fmt.Errorf("智文订单列表HTTP状态异常: %d", status)
	}

	bodyStr := string(respBody)
	if code := upstreamJSONCode(bodyStr, "code"); code != 200 {
		msg := upstreamMessageFromRawOptional(bodyStr)
		if msg == "" {
			msg = "智文订单列表查询失败"
		}
		responseErr := fmt.Errorf("%s", upstreamMessageFromRaw(bodyStr, msg))
		logUpstreamFailure(ctx, "/prod-api/system/lunwen/list", responseErr, bodyStr)
		return zhiwenRemoteOrder{}, false, responseErr
	}

	rows := gjson.Get(bodyStr, "rows")
	if !rows.Exists() || !rows.IsArray() {
		return zhiwenRemoteOrder{}, false, nil
	}
	order, ok := findZhiwenOrderInRows(rows.Array(), title, exclude)
	if ok {
		created := zhiwenOrderTime(gjson.Get(order.Raw, "createTime").String())
		if created.IsZero() || created.Before(time.Now().Add(-5*time.Minute)) {
			return zhiwenRemoteOrder{}, false, nil
		}
	}
	return order, ok, nil
}

func waitZhiwenRemoteOrder(ctx context.Context, shopName, shopId, title string, exclude map[string]struct{}, attempts int, delay time.Duration) (zhiwenRemoteOrder, bool, error) {
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		order, ok, err := queryZhiwenRemoteOrder(ctx, shopName, shopId, title, exclude)
		if ok {
			return order, true, nil
		}
		if err != nil {
			lastErr = err
		}
		if attempt == attempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			return zhiwenRemoteOrder{}, false, ctx.Err()
		case <-time.After(delay):
		}
	}
	return zhiwenRemoteOrder{}, false, lastErr
}

func updateZhiwenLocalOrderNo(ctx context.Context, localOrderID int64, order zhiwenRemoteOrder) {
	if order.OrderNo == "" {
		return
	}
	var local ZwOrderRow
	if err := db.GetContext(ctx, &local, "SELECT "+zhiwenOrderSelectFields+" FROM lc_study_zw_order WHERE id = ?", localOrderID); err != nil || !zhiwenRemoteMatchesLocal(order, local) {
		return
	}
	if order.Title != "" {
		_, _ = db.ExecContext(ctx, `UPDATE lc_study_zw_order SET order_no = ?, paper_title = ? WHERE id = ? AND order_no = ''`,
			CleanStr(order.OrderNo), CleanStr(order.Title), localOrderID)
	} else {
		_, _ = db.ExecContext(ctx, `UPDATE lc_study_zw_order SET order_no = ? WHERE id = ? AND order_no = ''`,
			CleanStr(order.OrderNo), localOrderID)
	}
	if order.HasState {
		// 已退款/失败(3)是资金终态，不能被源台随后回填的 state 改回 1/2，否则已退款的单会重新显示为处理中。
		_, _ = db.ExecContext(ctx, "UPDATE lc_study_zw_order SET order_status = ? WHERE id = ? AND order_status <> ?", order.State, localOrderID, zhiwenRefundedOrderStatus)
	}
}

func zhiwenRemoteMatchesLocal(order zhiwenRemoteOrder, local ZwOrderRow) bool {
	// These add-on rows refer to the original paper; its title and creation time
	// legitimately differ from the later task/proposal purchase.
	if local.ShopCode == "rws" || local.ShopCode == "ktbg" {
		return local.OrderNo != "" && order.OrderNo == local.OrderNo && !zhiwenMappingPending(local.OrderNo)
	}
	created := zhiwenOrderTime(gjson.Get(order.Raw, "createTime").String())
	localCreated := zhiwenOrderTime(local.CreateTime)
	if !created.IsZero() && !localCreated.IsZero() && created.Before(localCreated.Add(-5*time.Minute)) {
		return false
	}
	textOrder := local.ShopCode == "aigc" || local.ShopCode == "rewrite" || local.ShopCode == "para" || strings.HasPrefix(local.ShopCode, "text_") || local.ShopCode == "para_edit"
	if !textOrder && strings.TrimSpace(local.PaperTitle) != "" && order.Title != "" && !zhiwenTitlesLikelySame(order.Title, local.PaperTitle) {
		return false
	}
	remoteShopCode := strings.TrimSpace(gjson.Get(order.Raw, "shopcode").String())
	if remoteShopCode != "" && local.ShopCode != "" && remoteShopCode != local.ShopCode {
		name := strings.ToLower(gjson.Get(order.Raw, "shopname").String())
		switch local.ShopCode {
		case "aigc", "text_aigc":
			if remoteShopCode != "aigc_word" {
				return false
			}
		case "rewrite", "text_rewrite":
			if remoteShopCode != "jiangchong" || !strings.Contains(name, "按字数") {
				return false
			}
		case "para", "para_edit":
			if !strings.Contains(name, "段落修改") {
				return false
			}
		case "file_dedup":
			if remoteShopCode != "jiangchong" || strings.Contains(name, "按字数") {
				return false
			}
		default:
			return false
		}
	}
	remoteShopName := strings.TrimSpace(gjson.Get(order.Raw, "shopname").String())
	if remoteShopName != "" && local.ProductName != "" && remoteShopName != local.ProductName {
		if _, err := strconv.Atoi(local.ShopCode); err == nil {
			return false
		}
	}
	return true
}

func zhiwenValueBlank(v interface{}) bool {
	if v == nil {
		return true
	}
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val) == ""
	default:
		return false
	}
}

func zhiwenSetDefault(row map[string]interface{}, key string, value interface{}) {
	if zhiwenValueBlank(row[key]) {
		row[key] = value
	}
}

// ================================
// 异步订单写入（带 ctx 超时，防止 Goroutine 泄漏）
// ================================
// 异步轮询远端单号并更新本地订单表（防止重复插入）
func asyncUpdateZwOrder(uid, localOrderID int64, shopName, shopId, title string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		knownOrderNos := loadZhiwenKnownOrderNos(ctx)
		order, ok, _ := waitZhiwenRemoteOrder(ctx, shopName, shopId, title, knownOrderNos, 12, 5*time.Second)
		if ok {
			updateZhiwenLocalOrderNo(ctx, localOrderID, order)
		}
	}()
}

// syncThenAsyncUpdateZwOrder 【Bug5 同步+异步双保险】
// 下单/扣费建单后先快查几次拿 order_no 写库（降重类上游订单通常几秒内出现），
// 拿到立即返回；没拿到再在后台 60s 内轮询补偿，尽量不丢源台单号。
// 整体放在独立 goroutine 中执行，绝不阻塞 HTTP handler 返回。
func syncThenAsyncUpdateZwOrder(uid, localOrderID int64, shopName, shopId, title string) {
	go func() {
		syncCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()

		knownOrderNos := loadZhiwenKnownOrderNos(syncCtx)
		if order, ok, _ := waitZhiwenRemoteOrder(syncCtx, shopName, shopId, title, knownOrderNos, 3, 1500*time.Millisecond); ok {
			updateZhiwenLocalOrderNo(syncCtx, localOrderID, order)
			return
		}
		// 快查没拿到，交给更长时间窗的后台轮询兜底
		asyncUpdateZwOrder(uid, localOrderID, shopName, shopId, title)
	}()
}

// ================================
// Handler: 获取价格配置（decimal 计算）
// ================================

func getZhiwenConfigHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	cfg, err := getZhiwenPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	addPrice, err := getUserAddPrice(ctx, uid)
	if err != nil {
		addPrice = decimal.NewFromInt(1)
	}

	sendSuccess(w, map[string]string{
		"basePrice":     FormatPrice(ensureDecimalNonNegative(cfg.EditParagraph.Mul(addPrice)), ctx),
		"dedupPrice":    FormatPrice(ensureDecimalNonNegative(cfg.ReduceRate.Mul(addPrice)), ctx),
		"aigcRatePrice": FormatPrice(ensureDecimalNonNegative(cfg.ReduceAIGCRate.Mul(addPrice)), ctx),
		"rwsPrice":      FormatPrice(ensureDecimalNonNegative(cfg.TaskBook.Mul(addPrice)), ctx),
		"ktbgPrice":     FormatPrice(ensureDecimalNonNegative(cfg.Proposal.Mul(addPrice)), ctx),
		"jcPrice":       FormatPrice(ensureDecimalNonNegative(cfg.ReduceAIGC.Mul(addPrice)), ctx),
		"paper6000":     FormatPrice(ensureDecimalNonNegative(cfg.Paper6000.Mul(addPrice)), ctx),
		"paper8000":     FormatPrice(ensureDecimalNonNegative(cfg.Paper8000.Mul(addPrice)), ctx),
		"paper10000":    FormatPrice(ensureDecimalNonNegative(cfg.Paper10000.Mul(addPrice)), ctx),
		"paper12000":    FormatPrice(ensureDecimalNonNegative(cfg.Paper12000.Mul(addPrice)), ctx),
		"paper15000":    FormatPrice(ensureDecimalNonNegative(cfg.Paper15000.Mul(addPrice)), ctx),
	}, "获取成功")
}

// ================================
// Handler: 论文订单列表
// ================================

func paperOrderListHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	_, pageSize, offset := getPageParams(r)

	q := r.URL.Query()
	title := q.Get("title")
	shopname := q.Get("shopname")
	state := q.Get("state")
	uidFilter := strings.TrimSpace(q.Get("uid"))

	// 判断是否为管理员
	isAdmin := false
	if userInfo, err := queryUserInfoByUID(uid); err == nil && userInfo != nil {
		isAdmin = hasRole(userInfo["roles"], "role_admin")
	}

	var query string
	var args []interface{}

	// 管理员可以查看所有订单，非管理员只能查看自己的订单
	if isAdmin {
		query = "SELECT " + zhiwenOrderSelectFields + " FROM lc_study_zw_order WHERE 1=1"
	} else {
		query = "SELECT " + zhiwenOrderSelectFields + " FROM lc_study_zw_order WHERE uid = ?"
		args = append(args, uid)
	}
	query += " AND shop_code NOT IN ('outline', 'template', 'cover')"

	if title != "" {
		query += " AND paper_title LIKE ?"
		args = append(args, "%"+title+"%")
	}
	if shopname != "" {
		query += " AND product_name LIKE ?"
		args = append(args, "%"+shopname+"%")
	}
	if state != "" {
		query += " AND order_status = ?"
		args = append(args, state)
	}
	if isAdmin && uidFilter != "" {
		filterUID, err := strconv.ParseInt(uidFilter, 10, 64)
		if err != nil || filterUID <= 0 {
			sendError(w, "无效的UID", 400)
			return
		}
		query += " AND uid = ?"
		args = append(args, filterUID)
	}

	countQuery := "SELECT COUNT(*) FROM (" + query + ") AS t"
	var total int
	if err := db.Get(&total, countQuery, args...); err != nil {
		sendError(w, "查询记录总数失败", 500)
		return
	}

	query += " ORDER BY id DESC LIMIT ? OFFSET ?"
	args = append(args, pageSize, offset)

	var localRows []ZwOrderRow
	if err := db.Select(&localRows, query, args...); err != nil {
		sendError(w, "查询订单详情失败", 500)
		return
	}

	if len(localRows) == 0 {
		emptyRows := []interface{}{}
		sendSuccess(w, map[string]interface{}{"records": emptyRows, "total": total}, "success")
		return
	}

	// 解除连接级 deadline：列表同步是同步调用，源台分页 + 余额/快照写入可能超过 WriteTimeout=30s。
	syncCtx, syncCancel := prepareZhiwenSlowRequest(w, r)
	defer syncCancel()
	remoteOrders, message, remoteErr := zhiwenRemoteRows(syncCtx, nil)
	remoteByOrderNo := make(map[string]gjson.Result, len(remoteOrders))
	for _, order := range remoteOrders {
		remoteByOrderNo[zhiwenResultString(order.Get("id"))] = order
	}
	finalRows := make([]map[string]interface{}, 0, len(localRows))
	for _, local := range localRows {
		remote := remoteByOrderNo[local.OrderNo]
		if remote.Exists() && zhiwenRemoteMatchesLocal(parseZhiwenRemoteOrder(remote.Raw), local) {
			if err := zhiwenCacheRemoteResult(r.Context(), &local, remote); err != nil {
				logUpstreamFailure(r.Context(), "zhiwen.save-result", err, "")
			}
		}
		row := zhiwenOrderDisplayRow(local, remote, remoteErr == nil)
		if !local.ResultComplete && remote.Exists() && row["mapping_conflict"] != true && local.OrderStatus != zhiwenRefundedOrderStatus {
			order := parseZhiwenRemoteOrder(remote.Raw)
			if order.HasState && local.OrderStatus != order.State {
				_, _ = db.ExecContext(r.Context(), "UPDATE lc_study_zw_order SET order_status = ? WHERE id = ? AND uid = ?", order.State, local.ID, local.UID)
			}
		}
		finalRows = append(finalRows, row)
	}
	if remoteErr != nil {
		message = upstreamErrorMessage(remoteErr, "订单已显示，上游进度暂未同步")
	}
	sendSuccess(w, map[string]interface{}{
		"records": finalRows,
		"total":   total,
	}, message)
}

// ================================
// 【核心重构】论文下单：validator + decimal + 外部API + RunInTransactionCtx + 相对值扣款 + 异步日志
// ================================

func paperOrderCreateHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()
	if err := zhiwenRequireRetention(ctx); err != nil {
		sendError(w, "请先完成智文结果保存字段升级，当前未扣款", 503)
		return
	}

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}

	var req PaperOrderCreateReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	submittedSnapshot, err := zhiwenSubmissionSnapshot(bodyBytes)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}

	// 使用 validator 强类型校验，替代手写 if == ""
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：商品类型和标题不能为空", 400)
		return
	}

	cfg, err := getZhiwenPriceConfig()
	if err != nil {
		sendError(w, "计费配置读取失败", 500)
		return
	}
	addPrice, err := getUserAddPrice(ctx, uid)
	if err != nil {
		addPrice = decimal.NewFromInt(1)
	}

	// 【规范1】decimal 内存预计算总价
	var basePrice decimal.Decimal
	switch req.Shopcode {
	case "6000":
		basePrice = cfg.Paper6000
	case "8000":
		basePrice = cfg.Paper8000
	case "10000":
		basePrice = cfg.Paper10000
	case "12000":
		basePrice = cfg.Paper12000
	case "15000":
		basePrice = cfg.Paper15000
	default:
		sendError(w, "无效的字数规格", 400)
		return
	}

	totalPrice := ensureDecimalNonNegative(basePrice.Mul(addPrice))
	if req.Ktbg == 1 {
		totalPrice = ensureDecimalNonNegative(totalPrice.Add(cfg.Proposal.Mul(addPrice)))
	}
	if req.Rws == 1 {
		totalPrice = ensureDecimalNonNegative(totalPrice.Add(cfg.TaskBook.Mul(addPrice)))
	}
	if req.Jiangchong == 1 {
		// PHP: lunwen_api_jdaigchj_price（降AIGC合计价）
		totalPrice = ensureDecimalNonNegative(totalPrice.Add(cfg.ReduceAIGC.Mul(addPrice)))
	}
	if totalPrice.IsZero() {
		sendError(w, "费用计算异常", 400)
		return
	}

	// 查库预检余额（不锁行，提前拦截）
	userMoney, err := getUserMoneyDecimal(ctx, uid)
	if err != nil {
		sendError(w, "查询用户信息失败", 500)
		return
	}
	if userMoney.LessThan(totalPrice) {
		sendError(w, "余额不足，需要 "+FormatPrice(totalPrice, ctx)+" "+GetCurrencyName(ctx), 400)
		return
	}

	// 调用外部 API（预下单，不落本地库）
	respBytes, _, apiErr := doZhiwenRequest(ctx, "POST", "/prod-api/system/lunwen/xiadan", bodyBytes, false)
	if apiErr != nil {
		// 网络层/DNS/超时等底层错误：静态提示
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}
	bodyStr := string(respBytes)
	code := upstreamJSONCode(bodyStr, "code")
	if code != 200 {
		// 业务层：HTTP通了，上游返回了 JSON，透传上游 msg
		msg := upstreamMessageFromRawOptional(bodyStr)
		if msg == "" {
			msg = "远端接口拒绝请求"
		}
		errorCode := upstreamFailureWebCode(code)
		sendUpstreamError(w, &upstreamAPIError{
			Kind: "business", HTTPStatus: errorCode,
			Message: upstreamMessageFromRaw(bodyStr, msg), Raw: bodyStr,
		}, msg, errorCode)
		return
	}

	shopName := "论文" + req.Shopcode + "字"
	remoteOrder, remoteFound := zhiwenRemoteOrderFromResponse(bodyStr)
	if !remoteFound {
		knownOrderNos := loadZhiwenKnownOrderNos(ctx)
		lookupCtx, lookupCancel := context.WithTimeout(ctx, 10*time.Second)
		remoteOrder, remoteFound, _ = waitZhiwenRemoteOrder(lookupCtx, shopName, "", req.Title, knownOrderNos, 5, 2*time.Second)
		lookupCancel()
	}

	// 外部 API 成功，开启强一致性事务
	priceStr := FormatPrice(totalPrice, ctx)
	var actualNewBalance decimal.Decimal
	var localOrderID int64
	orderNo := ""
	paperTitle := req.Title
	orderStatus := 1
	if remoteFound {
		orderNo = remoteOrder.OrderNo
		if remoteOrder.Title != "" {
			paperTitle = remoteOrder.Title
		}
		if remoteOrder.HasState {
			orderStatus = remoteOrder.State
		}
	}
	txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		// 相对值扣款：money = money - ? WHERE money >= ?
		res, execErr := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
			totalPrice.String(), uid, totalPrice.String())
		if execErr != nil {
			return fmt.Errorf("扣费失败")
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return fmt.Errorf("余额不足")
		}

		// 查出最新余额供日志使用
		var newBalF float64
		_ = tx.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid).Scan(&newBalF)
		actualNewBalance, _ = decimal.NewFromString(strconv.FormatFloat(newBalF, 'f', -1, 64))

		// 写入本地订单（使用独立 res 捕获 LastInsertId）
		resInsert, execErr := tx.Exec(`INSERT INTO lc_study_zw_order
			(uid, order_no, shop_code, paper_title, product_name, student_name, order_status, price, create_time, result_snapshot)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, NOW(), ?)`,
			uid, CleanStr(orderNo), CleanStr(req.Shopcode), CleanStr(paperTitle),
			CleanStr(shopName), CleanStr(req.StudentName), orderStatus, priceStr, submittedSnapshot)
		if execErr != nil {
			return fmt.Errorf("创建订单失败")
		}
		localOrderID, _ = resInsert.LastInsertId()
		return nil
	})
	if txErr != nil {
		sendClientSafeError(w, txErr, "订单创建失败，请稍后重试", 400)
		return
	}

	// 事务成功后，异步写入资金流水日志（事务外）
	insertRequestLog(ctx, "智文下单",
		fmt.Sprintf("购买论文 %s 字，花费 -%s 元", req.Shopcode, priceStr),
		totalPrice.Neg(), actualNewBalance, uid)

	// 异步轮询远端单号（自建 Background ctx，防止 HTTP 生命周期绑定）
	if !remoteFound {
		asyncUpdateZwOrder(uid, localOrderID, shopName, "", req.Title)
	}

	processZhiwenResponse(w, respBytes)
}

// 生成任务书/开题报告：按网站本地订单 ID 查询，兼容历史源台订单号。
// 订单必须属于当前用户、论文已完成且已拿到源台单号，否则不调上游、不扣款。

func paperGenerateDocHandler(w http.ResponseWriter, r *http.Request, path, shopCode, productName string, priceBase func(*ZhiwenPriceConfig) decimal.Decimal) {
	uid := mustGetUID(r)
	ctx := r.Context()
	if err := zhiwenRequireRetention(ctx); err != nil {
		sendError(w, "请先完成智文结果保存字段升级，当前未扣款", 503)
		return
	}

	var req struct {
		Id string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Id == "" {
		sendError(w, "无效的请求参数", 400)
		return
	}

	// 网站传本地下单 ID（lc_study_zw_order.id），同时兼容历史源台订单号。
	// 先按本地 ID 查，查不到再按源台订单号查，并对两者都做 uid 归属校验。
	// 字段必须带 db tag：sqlx 默认按 ToLower 映射列名，order_no/order_status/shop_code
	// 这类下划线列名不加 tag 会直接 StructScan 失败（missing destination name order_no），
	// 整个生成任务书/开题报告接口会变成永久 404。
	var paperOrder struct {
		ID          int64  `db:"id"`
		UID         int64  `db:"uid"`
		OrderNo     string `db:"order_no"`
		OrderStatus int    `db:"order_status"`
		ShopCode    string `db:"shop_code"`
	}
	const paperOrderSelect = "SELECT id, uid, order_no, order_status, shop_code FROM lc_study_zw_order"

	resolved := false
	if localID, parseErr := strconv.ParseInt(strings.TrimSpace(req.Id), 10, 64); parseErr == nil && localID > 0 {
		// 归属校验放进 SQL，避免先取到别人的行再靠内存判断。
		if err := db.GetContext(ctx, &paperOrder, paperOrderSelect+" WHERE id = ? AND uid = ?", localID, uid); err == nil {
			resolved = true
		}
	}
	if !resolved {
		// 回退：兼容历史源台订单号，并保留用户归属校验。
		remoteNo := CleanStr(strings.TrimSpace(req.Id))
		if remoteNo == "" || zhiwenMappingPending(remoteNo) {
			sendError(w, "订单不存在或尚未获得源台订单号", 404)
			return
		}
		// (uid, order_no) 没有唯一索引，源台历史上出现过同一 order_no 多行，
		// 固定取一行会让标题/价格随查询结果摆动，用 id 倒序固定到最新那条。
		if err := db.GetContext(ctx, &paperOrder, paperOrderSelect+" WHERE order_no = ? AND uid = ? ORDER BY id DESC LIMIT 1", remoteNo, uid); err != nil {
			sendError(w, "论文订单不存在", 404)
			return
		}
	}
	// 论文订单的 shop_code 是字数规格（6000/8000/10000/12000/15000），不是字面量 "paper"。
	// 用 "paper" 比对会把所有正常论文订单判成"订单类型错误"。
	switch paperOrder.ShopCode {
	case "6000", "8000", "10000", "12000", "15000":
	default:
		sendError(w, "订单类型错误，该功能仅适用于论文订单", 400)
		return
	}
	if paperOrder.OrderStatus != 2 {
		sendError(w, "论文尚未生成完成，请等待论文生成后再试", 400)
		return
	}
	if paperOrder.OrderNo == "" || zhiwenMappingPending(paperOrder.OrderNo) {
		sendError(w, "论文订单正在处理中，尚未获得源台订单号", 409)
		return
	}

	cfg, err := getZhiwenPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	addPrice, err := getUserAddPrice(ctx, uid)
	if err != nil {
		addPrice = decimal.NewFromInt(1)
	}

	priceDec := ensureDecimalNonNegative(priceBase(cfg).Mul(addPrice))

	// priceDec > 0 时预检余额（priceDec == 0 不扣款，跳过预检）
	if priceDec.GreaterThan(decimal.Zero) {
		userMoney, err := getUserMoneyDecimal(ctx, uid)
		if err != nil {
			sendError(w, "查询用户信息失败", 500)
			return
		}
		if userMoney.LessThan(priceDec) {
			sendError(w, "余额不足，需要 "+FormatPrice(priceDec, ctx)+" "+GetCurrencyName(ctx), 400)
			return
		}
	}

	// 构造上游请求：使用源台订单号而不是本地订单 ID
	upstreamReq := struct {
		Id string `json:"id"`
	}{
		Id: paperOrder.OrderNo,
	}
	body, _ := json.Marshal(upstreamReq)
	resp, _, apiErr := doZhiwenRequest(ctx, "POST", path, body, false)
	if apiErr != nil {
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}
	bodyStr := string(resp)
	code := upstreamJSONCode(bodyStr, "code")
	if code != 200 {
		msg := upstreamMessageFromRawOptional(bodyStr)
		if msg == "" {
			msg = "云端文档生成失败"
		}
		errorCode := upstreamFailureWebCode(code)
		sendUpstreamError(w, &upstreamAPIError{
			Kind: "business", HTTPStatus: errorCode,
			Message: upstreamMessageFromRaw(bodyStr, msg), Raw: bodyStr,
		}, msg, errorCode)
		return
	}

	// priceDec > 0 才扣款；priceDec == 0 时 priceStr 为 "0"
	priceStr := FormatPrice(priceDec, ctx)
	var actualNewBalance decimal.Decimal

	// 扣款（不创建新订单，不修改原订单）
	txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		if priceDec.GreaterThan(decimal.Zero) {
			res, execErr := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
				priceDec.String(), uid, priceDec.String())
			if execErr != nil {
				return fmt.Errorf("扣费失败")
			}
			affected, _ := res.RowsAffected()
			if affected == 0 {
				return fmt.Errorf("余额不足")
			}
			var newBalF float64
			_ = tx.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid).Scan(&newBalF)
			actualNewBalance, _ = decimal.NewFromString(strconv.FormatFloat(newBalF, 'f', -1, 64))
		}
		return nil
	})
	if txErr != nil {
		sendClientSafeError(w, txErr, "上游已受理，本地扣款失败，请联系客服核对", 500)
		return
	}
	if priceDec.GreaterThan(decimal.Zero) {
		insertRequestLog(ctx, productName,
			fmt.Sprintf("%s，花费 -%s 元", productName, priceStr),
			priceDec.Neg(), actualNewBalance, uid)
	}

	processZhiwenResponse(w, resp)
}

// ================================
// 【核心重构】SSE 流式转接器：先事务扣款 → 后 SSE 穿透 → 失败退款补偿
// 【规范】：外部 API 网络层报错 → 静态提示；业务层报错（HTTP通、上游返回JSON）→ 透传上游 msg
// remoteShopName: 远端 API 查询时用的 shopname（如"论文降重"、"降aigc"、"段落修改"）
// productName: 本地订单表 product_name（如"智文降重"、"智文降AIGC"、"智文段落修改"）
// logName: 日志记录名称（如"智文降重"、"智文降AIGC"、"智文段落修改"）
// ================================

func proxySSEWithDeduct(w http.ResponseWriter, r *http.Request, upstreamPath, remoteShopName, remoteShopId, shopCode string,
	deductPriceKey func(*ZhiwenPriceConfig) decimal.Decimal, productName, logName string) {
	uid := mustGetUID(r)
	ctx := r.Context()
	if err := zhiwenRequireRetention(ctx); err != nil {
		sendError(w, "请先完成智文结果保存字段升级，当前未扣款", 503)
		return
	}
	state, _ := ctx.Value(zhiwenStreamContextKey{}).(*zhiwenStreamState)
	if state == nil {
		state = &zhiwenStreamState{}
		ctx = context.WithValue(ctx, zhiwenStreamContextKey{}, state)
	}
	submittedAt := time.Now()

	var req struct {
		Content string `json:"content"`
	}
	bodyBytes, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "请求文本格式错误", 400)
		return
	}

	// 官方按去空白字符计数；段落修改要求至少 100 字，降重/降AIGC 没有这个门槛。
	charCount := len([]rune(strings.Join(strings.Fields(req.Content), "")))
	if charCount < 50 {
		sendError(w, "投喂内容字数过低，无法重构", 400)
		return
	}
	if shopCode == "para" && charCount < 100 {
		sendError(w, "文本字数不能少于100字", 400)
		return
	}

	cfg, err := getZhiwenPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	addPrice, err := getUserAddPrice(ctx, uid)
	if err != nil {
		addPrice = decimal.NewFromInt(1)
	}

	basePrice := deductPriceKey(cfg)
	charCountDec := decimal.NewFromInt(int64(charCount))
	// 计费单位数：官方降重/降AIGC 用 Math.ceil(字数/1000)，段落修改用 字数/1000 直算。
	// 照直算会把不满 1000 字的部分算成小数，低于官方报价。
	billUnits := charCountDec.Div(decimal.NewFromInt(1000))
	if shopCode == "rewrite" || shopCode == "aigc" {
		billUnits = billUnits.Ceil()
	}
	totalPrice := ensureDecimalNonNegative(
		billUnits.Mul(basePrice).Mul(addPrice),
	)
	if totalPrice.IsZero() {
		sendError(w, "费用计算异常", 400)
		return
	}

	// 预检余额
	userMoney, err := getUserMoneyDecimal(ctx, uid)
	if err != nil {
		sendError(w, "查询用户信息失败", 500)
		return
	}
	if userMoney.LessThan(totalPrice) {
		sendError(w, "余额不足，需要 "+FormatPrice(totalPrice, ctx)+" "+GetCurrencyName(ctx), 400)
		return
	}

	// 1. 先开启强一致性事务扣钱，并【同步写入本地订单】
	priceStr := FormatPrice(totalPrice, ctx)
	var actualNewBalance decimal.Decimal
	var localOrderID int64

	err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		res, execErr := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
			totalPrice.String(), uid, totalPrice.String())
		if execErr != nil {
			return fmt.Errorf("扣费失败")
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return fmt.Errorf("余额不足")
		}
		var newBalF float64
		_ = tx.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid).Scan(&newBalF)
		actualNewBalance, _ = decimal.NewFromString(strconv.FormatFloat(newBalF, 'f', -1, 64))

		// 【修复1&2】在事务中直接同步 INSERT 本地订单（order_no 留空），绝不丢单
		orderNo := "api-pending:" + strconv.FormatInt(time.Now().UnixNano(), 10)
		title := []rune(strings.TrimSpace(req.Content))
		if len(title) > 24 {
			title = title[:24]
		}
		resInsert, execErr := tx.Exec(`INSERT INTO lc_study_zw_order
			(uid, order_no, shop_code, paper_title, product_name, student_name, order_status, price, create_time)
			VALUES (?, ?, ?, ?, ?, ?, 1, ?, NOW())`,
			uid, orderNo, CleanStr(shopCode), string(title), CleanStr(productName), "", priceStr)
		if execErr != nil {
			return fmt.Errorf("创建订单失败")
		}
		localOrderID, _ = resInsert.LastInsertId()

		return nil
	})
	if err != nil {
		sendClientSafeError(w, err, "余额不足或扣费失败", 402)
		return
	}
	// 扣费和订单创建成功，记录资金日志
	insertRequestLog(ctx, logName,
		fmt.Sprintf("%s 开启流式处理，花费 -%s 元", logName, priceStr),
		totalPrice.Neg(), actualNewBalance, uid)

	// 2. 扣完钱和创建完订单后，再进行 SSE 流穿透
	sseErr := proxyZhiwenSSE(ctx, w, "POST", upstreamPath, bodyBytes, false)

	// 3. SSE 穿透失败或中断，开启新事务退款补偿并更新刚才创建的订单状态
	if sseErr != nil {
		if state != nil {
			state.streamMessage = upstreamErrorMessage(sseErr, "上游流式处理失败")
			if ctx.Err() != nil {
				state.settlementPending = true
			}
			if state.settlementPending {
				if sw, err := NewSSEWriter(w); err == nil {
					sw.Event("error", APIResponse{Success: false, Code: 409, Message: state.streamMessage, Data: map[string]interface{}{"settlement_pending": true, "id": strconv.FormatInt(localOrderID, 10)}})
				}
				return
			}
		}
		// ctx 被取消（用户主动断开连接）：不退款，不补日志
		// 【修复2：订单因为已经在上方同步落库，这里直接 return 完美收场，不丢单】
		if ctx.Err() == context.Canceled {
			return
		}

		// 网络层/DNS/超时等底层错误：启动退款补偿
		var refundBalance decimal.Decimal
		refundErr := RunInTransactionCtx(context.Background(), func(tx *sqlx.Tx) error {
			_, txErr := tx.Exec("UPDATE lc_study_user SET money = money + ? WHERE uid = ?", totalPrice.String(), uid)
			if txErr != nil {
				return txErr
			}
			// 3 表示处理异常；2 是已完成，不能用于失败退款。
			_, _ = tx.Exec("UPDATE lc_study_zw_order SET order_status = 3 WHERE id = ?", localOrderID)

			var newBalF float64
			_ = tx.QueryRowContext(context.Background(), "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid).Scan(&newBalF)
			refundBalance, _ = decimal.NewFromString(strconv.FormatFloat(newBalF, 'f', -1, 64))
			return nil
		})
		if refundErr == nil {
			insertRequestLog(ctx, logName,
				fmt.Sprintf("%s 流式连接中断，已自动退款", logName),
				totalPrice, refundBalance, uid)
			if state != nil {
				if sw, err := NewSSEWriter(w); err == nil {
					sw.Event("error", APIResponse{Success: false, Code: 502, Message: state.streamMessage, Data: map[string]interface{}{"settlement_pending": false, "id": strconv.FormatInt(localOrderID, 10)}})
				}
			}
		} else if state != nil {
			state.settlementPending = true
			if sw, err := NewSSEWriter(w); err == nil {
				sw.Event("error", APIResponse{Success: false, Code: 409, Message: "上游处理失败，退款待核对", Data: map[string]interface{}{"settlement_pending": true, "id": strconv.FormatInt(localOrderID, 10)}})
			}
		}
		return
	}

	if state.streamContentOverflow || strings.TrimSpace(state.streamContent.String()) == "" {
		state.settlementPending = true
		if sw, err := NewSSEWriter(w); err == nil {
			sw.Event("error", APIResponse{Success: false, Code: 409, Message: "上游结果未完整保存，请勿重复提交，请联系管理员核实", Data: map[string]interface{}{"settlement_pending": true, "id": strconv.FormatInt(localOrderID, 10)}})
		}
		return
	}
	saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	saveErr := zhiwenSaveTextResult(saveCtx, uid, localOrderID, state.streamContent.String())
	saveCancel()
	if saveErr != nil {
		state.settlementPending = true
		if sw, err := NewSSEWriter(w); err == nil {
			sw.Event("error", APIResponse{Success: false, Code: 409, Message: "生成结果已返回但本地保存失败，请勿重复提交", Data: map[string]interface{}{"settlement_pending": true, "id": strconv.FormatInt(localOrderID, 10)}})
		}
		return
	}
	// Prefer the receipt from this stream. Native streams without a receipt
	// are matched only by exact generated content, service, and submission time.
	mappingSaved := false
	if state.remoteOrderNo == "" && !state.streamContentOverflow && state.streamContent.Len() > 0 {
		lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		zhiwenOrderMappingMutex.Lock()
		found, ok, lookupErr := zhiwenLookupStreamOrder(lookupCtx, shopCode, state.streamContent.String(), submittedAt)
		if ok {
			_, lookupErr = db.ExecContext(lookupCtx, "UPDATE lc_study_zw_order SET order_no = ?, order_status = 2 WHERE id = ? AND uid = ?", found.OrderNo, localOrderID, uid)
			if lookupErr == nil {
				state.remoteOrderNo = found.OrderNo
				mappingSaved = true
			}
		}
		zhiwenOrderMappingMutex.Unlock()
		cancel()
		if lookupErr != nil {
			logUpstreamFailure(ctx, "zhiwen.match-result", lookupErr, "")
		}
		if state.remoteOrderNo == "" {
			asyncResolveZhiwenStreamOrder(uid, localOrderID, shopCode, state.streamContent.String(), submittedAt)
		}
	}
	if state.remoteOrderNo != "" && !mappingSaved {
		_, err := db.ExecContext(ctx, "UPDATE lc_study_zw_order SET order_no = ?, order_status = 2 WHERE id = ? AND uid = ?", state.remoteOrderNo, localOrderID, uid)
		if err != nil {
			state.settlementPending = true
			state.streamMessage = "上游已处理，订单映射保存失败，请联系客服核对"
			if sw, e := NewSSEWriter(w); e == nil {
				sw.Event("error", APIResponse{Success: false, Code: 409, Message: state.streamMessage, Data: map[string]interface{}{"settlement_pending": true, "id": strconv.FormatInt(localOrderID, 10)}})
			}
			return
		}
	}
	state.settlementPending = false
	if sw, err := NewSSEWriter(w); err == nil {
		id := strconv.FormatInt(localOrderID, 10)
		sw.Event("paper_order", map[string]interface{}{"id": id, "mapping_pending": state.remoteOrderNo == ""})
		sw.Event("done", APIResponse{Success: true, Code: 200, Message: firstNonEmpty(state.streamMessage, "处理成功"), Data: map[string]string{"id": id}})
	}
}

func paperDedupRewriteHandler(w http.ResponseWriter, r *http.Request) {
	// 文本降重与文件降重使用不同的源台商品分类。
	proxySSEWithDeduct(w, r, "/prod-api/system/lunwen/rewrite/stream", "按字数降重", "", "rewrite",
		func(c *ZhiwenPriceConfig) decimal.Decimal { return c.ReduceRate }, "智文降重", "智文降重")
}

func paperDedupAigcHandler(w http.ResponseWriter, r *http.Request) {
	// 源台按字数服务使用 aigc_word，本地保留原 aigc 商品代码。
	proxySSEWithDeduct(w, r, "/prod-api/system/lunwen/rewrite-aigc/stream", "按字数降AIGC", "1893641739861135361", "aigc",
		func(c *ZhiwenPriceConfig) decimal.Decimal { return c.ReduceAIGCRate }, "智文降AIGC", "智文降AIGC")
}

func paperParaEditHandler(w http.ResponseWriter, r *http.Request) {
	// remoteShopName="段落修改"，shopId=1902960519628062721
	proxySSEWithDeduct(w, r, "/prod-api/system/lunwen/xiugai/stream", "段落修改", "1902960519628062721", "para",
		func(c *ZhiwenPriceConfig) decimal.Decimal { return c.EditParagraph }, "智文段落修改", "智文段落修改")
}

// ================================
// 【核心重构】文档上传降重：decimal + RunInTransactionCtx
// ================================

func paperDedupFileHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	// 解除连接级 deadline，取带业务超时的 ctx（文件降重上游耗时长，避免 ERR_CONNECTION_RESET）。
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()
	if err := zhiwenRequireRetention(ctx); err != nil {
		sendError(w, "请先完成智文结果保存字段升级，当前未扣款", 503)
		return
	}

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	aigc, _ := strconv.Atoi(r.FormValue("aigc"))
	jiangchong, _ := strconv.Atoi(r.FormValue("jiangchong"))
	countResponse, countErr := proxyZhiwenUpload(ctx, "/prod-api/system/lunwen/countWords", r, false)
	if countErr != nil {
		sendUpstreamError(w, countErr, "获取文件字数失败", 502)
		return
	}
	if upstreamJSONCode(string(countResponse), "code") != 200 {
		processZhiwenResponse(w, countResponse)
		return
	}
	count := gjson.GetBytes(countResponse, "data")
	if count.IsObject() {
		count = count.Get("wordCount")
	}
	if !count.Exists() {
		count = gjson.GetBytes(countResponse, "wordCount")
	}
	wordCount, _ := strconv.Atoi(count.String())
	r.Form.Set("wordCount", strconv.Itoa(wordCount))
	r.MultipartForm.Value["wordCount"] = []string{strconv.Itoa(wordCount)}
	if wordCount <= 0 || (aigc != 0 && aigc != 1) || (jiangchong != 0 && jiangchong != 1) || (aigc == 0 && jiangchong == 0) {
		sendError(w, "请提供有效字数和降重类型", 400)
		return
	}

	cfg, err := getZhiwenPriceConfig()
	if err != nil {
		sendError(w, "获取计费配置失败", 500)
		return
	}
	addPrice, err := getUserAddPrice(ctx, uid)
	if err != nil {
		addPrice = decimal.NewFromInt(1)
	}

	wordCountDec := decimal.NewFromInt(int64(wordCount))
	priceDec := decimal.Zero
	if aigc == 1 {
		priceDec = ensureDecimalNonNegative(
			priceDec.Add(wordCountDec.Div(decimal.NewFromInt(1000)).Mul(cfg.ReduceAIGCRate).Mul(addPrice)),
		)
	}
	if jiangchong == 1 {
		priceDec = ensureDecimalNonNegative(
			priceDec.Add(wordCountDec.Div(decimal.NewFromInt(1000)).Mul(cfg.ReduceRate).Mul(addPrice)),
		)
	}

	var execErr error
	if !priceDec.IsZero() {
		userMoney, err := getUserMoneyDecimal(ctx, uid)
		if err != nil {
			sendError(w, "查询用户信息失败", 500)
			return
		}
		if userMoney.LessThan(priceDec) {
			sendError(w, "余额不足，需要 "+FormatPrice(priceDec, ctx)+" "+GetCurrencyName(ctx), 400)
			return
		}
	}

	resp, apiErr := proxyZhiwenUpload(ctx, "/prod-api/system/lunwen/jiangchong", r, false)
	if apiErr != nil {
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}
	bodyStr := string(resp)
	code := upstreamJSONCode(bodyStr, "code")
	if code != 200 {
		msg := upstreamMessageFromRawOptional(bodyStr)
		if msg == "" {
			msg = "上游接口处理失败"
		}
		errorCode := upstreamFailureWebCode(code)
		sendUpstreamError(w, &upstreamAPIError{
			Kind: "business", HTTPStatus: errorCode,
			Message: upstreamMessageFromRaw(bodyStr, msg), Raw: bodyStr,
		}, msg, errorCode)
		return
	}

	fileTitle := zhiwenUploadFileTitle(r)
	remoteOrder, remoteFound := zhiwenRemoteOrderFromResponse(bodyStr)

	remoteShopName := "论文降重"
	remoteShopId := "1896193668599738369"
	productName := "智文降重"
	logName := "智文降重"
	if aigc == 1 && jiangchong == 1 {
		productName = "智文降重+降AIGC"
		logName = "智文降重+降AIGC"
	} else if aigc == 1 {
		productName = "智文降AIGC"
		logName = "智文降AIGC"
	}

	if !priceDec.IsZero() {
		priceStr := FormatPrice(priceDec, ctx)
		var actualNewBalance decimal.Decimal
		var localOrderID int64
		orderNo := ""
		paperTitle := fileTitle
		orderStatus := 1
		if remoteFound {
			orderNo = remoteOrder.OrderNo
			if remoteOrder.Title != "" {
				paperTitle = remoteOrder.Title
			}
			if remoteOrder.HasState {
				orderStatus = remoteOrder.State
			}
		}

		execErr = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			res, txErr := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
				priceDec.String(), uid, priceDec.String())
			if txErr != nil {
				return fmt.Errorf("扣费失败")
			}
			affected, _ := res.RowsAffected()
			if affected == 0 {
				return fmt.Errorf("余额不足")
			}

			var newBalF float64
			_ = tx.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid).Scan(&newBalF)
			actualNewBalance, _ = decimal.NewFromString(strconv.FormatFloat(newBalF, 'f', -1, 64))

			resInsert, txErr := tx.Exec(`INSERT INTO lc_study_zw_order
				(uid, order_no, shop_code, paper_title, product_name, student_name, order_status, price, create_time)
				VALUES (?, ?, 'file_dedup', ?, ?, ?, ?, ?, NOW())`,
				uid, CleanStr(orderNo), CleanStr(paperTitle), CleanStr(productName), "", orderStatus, priceStr)
			if txErr != nil {
				return fmt.Errorf("创建订单失败")
			}
			localOrderID, _ = resInsert.LastInsertId()

			return nil
		})
		if execErr != nil {
			sendClientSafeError(w, execErr, "订单创建失败，请稍后重试", 400)
			return
		}

		_ = insertRequestLog(ctx, logName,
			fmt.Sprintf("%s，花费 -%s 元", logName, priceStr),
			priceDec.Neg(), actualNewBalance, uid)

		if !remoteFound {
			syncThenAsyncUpdateZwOrder(uid, localOrderID, remoteShopName, remoteShopId, fileTitle)
		}
	}

	processZhiwenResponse(w, resp)
}

// ================================
// 文件上传代理
// ================================

func proxyZhiwenUpload(ctx context.Context, path string, r *http.Request, isRetry bool) ([]byte, error) {
	if r.MultipartForm == nil {
		return nil, errors.New("上传表单未解析")
	}

	token, err := getZhiwenToken(ctx, false)
	if err != nil {
		return nil, err
	}

	hy, err := getZhiwenHuoyuan()
	if err != nil {
		return nil, err
	}

	file, handler, err := r.FormFile("file")
	if err != nil {
		return nil, errors.New("缺少有效载荷(File)")
	}
	defer file.Close()

	if handler == nil || handler.Size <= 0 {
		return nil, errors.New("上传文件不能为空")
	}
	if handler.Size > zhiwenMaxUploadBytes {
		return nil, errors.New("上传文件过大，最大支持 50MB")
	}

	uploadPath, cleanupUpload, err := copyZhiwenUploadToTemp(file)
	if err != nil {
		return nil, err
	}
	defer cleanupUpload()

	fileContentType := handler.Header.Get("Content-Type")
	if fileContentType == "" {
		fileContentType = "application/octet-stream"
	}

	respBody, statusCode, err := sendZhiwenUploadOnce(
		ctx,
		hy.URL,
		path,
		token,
		uploadPath,
		handler.Filename,
		fileContentType,
		r.MultipartForm.Value,
	)
	if err != nil {
		return nil, err
	}

	if statusCode == http.StatusUnauthorized || bytes.Contains(respBody, []byte(`"code":401`)) {
		if !isRetry {
			newToken, tokenErr := getZhiwenToken(ctx, true)
			if tokenErr != nil {
				return respBody, tokenErr
			}

			respBody2, statusCode2, retryErr := sendZhiwenUploadOnce(
				ctx,
				hy.URL,
				path,
				newToken,
				uploadPath,
				handler.Filename,
				fileContentType,
				r.MultipartForm.Value,
			)
			if retryErr != nil {
				return nil, retryErr
			}
			if statusCode2 < http.StatusOK || statusCode2 >= http.StatusMultipleChoices {
				return respBody2, &upstreamAPIError{
					Kind:       "http",
					HTTPStatus: http.StatusBadGateway,
					Message:    upstreamMessageFromRaw(string(respBody2), fmt.Sprintf("智文上传HTTP状态异常: %d", statusCode2)),
					Raw:        string(respBody2),
				}
			}
			return respBody2, nil
		}
	}

	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return respBody, &upstreamAPIError{
			Kind:       "http",
			HTTPStatus: http.StatusBadGateway,
			Message:    upstreamMessageFromRaw(string(respBody), fmt.Sprintf("智文上传HTTP状态异常: %d", statusCode)),
			Raw:        string(respBody),
		}
	}

	return respBody, nil
}

// ================================
// 【核心重构】直连穿透查询（封堵所有 err.Error() 泄露）
// ================================

func paperGenerateTitleHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	resp, _, apiErr := doZhiwenRequest(r.Context(), "POST", "/prod-api/system/lunwen/generate-titles", body, false)
	if apiErr != nil {
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}
	processZhiwenResponse(w, resp)
}

func paperGenerateOutlineHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	resp, _, apiErr := doZhiwenRequest(r.Context(), "POST", "/prod-api/system/lunwen/generate-outline", body, false)
	if apiErr != nil {
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}
	processZhiwenResponse(w, resp)
}

func paperOutlineStatusHandler(w http.ResponseWriter, r *http.Request) {
	orderId := r.URL.Query().Get("orderId")
	resp, _, apiErr := doZhiwenRequest(r.Context(), "GET", "/prod-api/system/lunwen/outline-status/"+url.PathEscape(orderId), nil, false)
	if apiErr != nil {
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}
	processZhiwenResponse(w, resp)
}

func paperDedupCountHandler(w http.ResponseWriter, r *http.Request) {
	// 先解除连接级 deadline 并取得带业务超时的 ctx，再读上传体，避免大文件读取被 ReadTimeout 掐断。
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	resp, apiErr := proxyZhiwenUpload(ctx, "/prod-api/system/lunwen/countWords", r, false)
	if apiErr != nil {
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}
	processZhiwenResponse(w, resp)
}

func paperTemplateListHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Encode()
	resp, _, apiErr := doZhiwenRequest(r.Context(), "GET", "/prod-api/system/template/list?"+q, nil, false)
	if apiErr != nil {
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}

	// 上游 /prod-api/system/template/list 返回 RuoYi 分页格式 {code,msg,rows,total}，没有 data 字段。
	// 若走通用 processZhiwenResponse 会因取不到 data 而返回空，导致前端 res.data.rows 为空。
	// 这里直接提取 rows/total，按前端约定包成 data:{rows,total} 返回。
	bodyStr := string(resp)
	code := upstreamJSONCode(bodyStr, "code")
	if code != 200 {
		msg := upstreamMessageFromRawOptional(bodyStr)
		if msg == "" {
			msg = "模板列表查询失败"
		}
		errorCode := upstreamFailureWebCode(code)
		sendUpstreamError(w, &upstreamAPIError{
			Kind: "business", HTTPStatus: errorCode,
			Message: upstreamMessageFromRaw(bodyStr, msg), Raw: bodyStr,
		}, msg, errorCode)
		return
	}

	rows := gjson.Get(bodyStr, "rows")
	var rowsVal interface{}
	if rows.Exists() {
		rowsVal = rows.Value()
	} else {
		rowsVal = []interface{}{}
	}
	sendSuccess(w, map[string]interface{}{
		"rows":  rowsVal,
		"total": gjson.Get(bodyStr, "total").Int(),
	}, upstreamMessageFromRaw(bodyStr, "查询成功"))
}

func paperTemplateUploadHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	resp, apiErr := proxyZhiwenUpload(ctx, "/prod-api/system/template/uploadCover", r, false)
	if apiErr != nil {
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}
	processZhiwenResponse(w, resp)
}

func paperTemplateAddHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	resp, _, apiErr := doZhiwenRequest(r.Context(), "POST", "/prod-api/system/template", body, false)
	if apiErr != nil {
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}
	processZhiwenResponse(w, resp)
}

func paperDownloadHandler(w http.ResponseWriter, r *http.Request) {
	oid := r.URL.Query().Get("orderId")
	localID, err := strconv.ParseInt(strings.TrimSpace(oid), 10, 64)
	if err != nil || localID <= 0 {
		sendError(w, "本地订单号无效", 400)
		return
	}
	uid := mustGetUID(r)
	isAdmin := false
	if userInfo, err := queryUserInfoByUID(uid); err == nil && userInfo != nil {
		isAdmin = hasRole(userInfo["roles"], "role_admin")
	}
	order, err := zhiwenFindOrderAdmin(r.Context(), uid, strconv.FormatInt(localID, 10), isAdmin)
	if err != nil || order.OrderNo == "" || zhiwenMappingPending(order.OrderNo) {
		sendError(w, "订单不存在或尚未获得源台订单号", 404)
		return
	}
	field := map[string]string{"": "url", "paper": "url", "rws": "rws", "ktbg": "ktbg"}[r.URL.Query().Get("type")]
	if field == "" {
		sendError(w, "下载类型无效", 400)
		return
	}
	remote, _, remoteErr := zhiwenRemoteOrderResult(r.Context(), order)
	if remoteErr != nil {
		sendUpstreamError(w, remoteErr, "查询下载文件失败", 502)
		return
	}
	resource := zhiwenResultString(zhiwenRetainedResult(order, remote).Get(field))
	if resource == "" || resource == "0" || resource == "null" {
		sendError(w, "文件尚未生成", 409)
		return
	}
	oid = resource
	fname := url.QueryEscape(r.URL.Query().Get("fileName"))
	resp, _, apiErr := doZhiwenRequest(r.Context(), "GET", fmt.Sprintf("/prod-api/system/lunwen/download/%s?fileName=%s", url.PathEscape(oid), fname), nil, false)
	if apiErr != nil {
		sendUpstreamError(w, apiErr, "请求上游API失败，请稍后重试", 500)
		return
	}
	processZhiwenResponse(w, resp)
}

// ================================
// 任务书/开题报告（复用通用生成逻辑）
// ================================

func paperGenerateTaskHandler(w http.ResponseWriter, r *http.Request) {
	paperGenerateDocHandler(w, r, "/prod-api/system/lunwen/generate-task", "rws", "智文任务书生成",
		func(c *ZhiwenPriceConfig) decimal.Decimal { return c.TaskBook })
}

func paperGenerateProposalHandler(w http.ResponseWriter, r *http.Request) {
	paperGenerateDocHandler(w, r, "/prod-api/system/lunwen/generate-proposal", "ktbg", "智文开题报告生成",
		func(c *ZhiwenPriceConfig) decimal.Decimal { return c.Proposal })
}

// ================================
// SSE 流穿透（带 ctx，支持优雅取消）
// ================================

func proxyZhiwenSSE(ctx context.Context, w http.ResponseWriter, method, path string, body []byte, isRetry bool) error {
	state, _ := ctx.Value(zhiwenStreamContextKey{}).(*zhiwenStreamState)
	token, err := getZhiwenToken(ctx, false)
	if err != nil {
		logUpstreamFailure(ctx, path, err, "")
		if sw, streamErr := NewSSEWriter(w); streamErr == nil {
			sw.Error(upstreamErrorMessage(err, "请求上游API失败，请稍后重试"))
		}
		return err
	}

	hy, err := getZhiwenHuoyuan()
	if err != nil {
		logUpstreamFailure(ctx, path, err, "")
		if sw, streamErr := NewSSEWriter(w); streamErr == nil {
			sw.Error(upstreamErrorMessage(err, "请求上游API失败，请稍后重试"))
		}
		return err
	}

	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(hy.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		logUpstreamFailure(ctx, path, err, "")
		if sw, streamErr := NewSSEWriter(w); streamErr == nil {
			sw.Error(upstreamErrorMessage(err, "请求上游API失败，请稍后重试"))
		}
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")

	if state != nil {
		state.settlementPending = true
	}
	resp, err := DoUpstreamSSEHTTPRequest(req)
	if err != nil {
		logUpstreamFailure(ctx, path, err, "")
		if sw, streamErr := NewSSEWriter(w); streamErr == nil {
			sw.Error(upstreamErrorMessage(err, "请求上游API失败，请稍后重试"))
		}
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == 401 {
		if state != nil {
			state.settlementPending = false
		}
		responseBody, readErr := io.ReadAll(resp.Body)
		responseBody = normalizeZhiwenMessage(responseBody)
		observeUpstreamResponse(ctx, path, resp.StatusCode, string(responseBody))
		if readErr != nil {
			logUpstreamFailure(ctx, path, readErr, string(responseBody))
		}
		if !isRetry {
			_, _ = getZhiwenToken(ctx, true)
			return proxyZhiwenSSE(ctx, w, method, path, body, true)
		}
		responseErr := &upstreamAPIError{Kind: "http", HTTPStatus: resp.StatusCode, Message: "流式接口认证拒绝", Raw: string(responseBody)}
		logUpstreamFailure(ctx, path, responseErr, string(responseBody))
		if sw, streamErr := NewSSEWriter(w); streamErr == nil {
			sw.Error(upstreamMessageFromRaw(string(responseBody), "流式接口认证拒绝"))
		}
		return responseErr
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		respBody, readErr := io.ReadAll(resp.Body)
		respBody = normalizeZhiwenMessage(respBody)
		if state != nil && readErr == nil && gjson.ValidBytes(respBody) && upstreamJSONCode(string(respBody), "code") != invalidUpstreamCode && resp.StatusCode < 500 {
			state.settlementPending = false
		}
		observeZhiwenResponse(ctx, path, resp.StatusCode, respBody)
		if readErr != nil {
			logUpstreamFailure(ctx, path, readErr, string(respBody))
		}
		responseErr := &upstreamAPIError{Kind: "http", HTTPStatus: http.StatusBadGateway, Message: upstreamMessageFromRaw(string(respBody), fmt.Sprintf("智文SSE HTTP状态异常: %d", resp.StatusCode)), Raw: string(respBody)}
		logUpstreamFailure(ctx, path, responseErr, string(respBody))
		if sw, streamErr := NewSSEWriter(w); streamErr == nil {
			sw.Error(upstreamMessageFromRaw(string(respBody), "请求上游API失败，请稍后重试"))
		}
		return responseErr
	}

	var streamErr error
	if state != nil {
		if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
			body, _ := readZhiwenLimitedBody(resp.Body)
			body = normalizeZhiwenMessage(body)
			if code := upstreamJSONCode(string(body), "code"); code != 200 && code != invalidUpstreamCode {
				state.settlementPending = false
			}
			streamErr = &upstreamAPIError{Kind: "business", Message: upstreamMessageFromRaw(string(body), "上游未返回有效流式响应"), Raw: string(body)}
			if sw, err := NewSSEWriter(w); err == nil {
				sw.Error(upstreamErrorMessage(streamErr, "上游处理失败"))
			}
		} else {
			sw, err := NewSSEWriter(w)
			if err != nil {
				return err
			}
			event := ""
			sawData := false
			completed := false
			var businessError error
			streamErr = ProxyReaderToSSE(ctx, sw, resp.Body, SSEProxyOptions{ErrorEvent: "error", TransformLine: func(line []byte) ([]byte, bool, error) {
				text := strings.TrimSpace(string(line))
				if strings.HasPrefix(text, "event:") {
					event = strings.TrimSpace(strings.TrimPrefix(text, "event:"))
				}
				if strings.HasPrefix(text, "data:") {
					raw := string(normalizeZhiwenMessage([]byte(strings.TrimSpace(strings.TrimPrefix(text, "data:")))))
					if event == "complete" || event == "done" || event == "success" || raw == "[DONE]" {
						completed = true
					}
					if raw != "" && raw != "[DONE]" {
						sawData = true
					}
					code := gjson.Get(raw, "code")
					if event == "error" || gjson.Get(raw, "success").Type == gjson.False || gjson.Get(raw, "error").Exists() || (code.Exists() && code.Int() != 200) {
						businessError = errors.New(upstreamMessageFromRaw(raw, "上游流式处理失败"))
						state.settlementPending = gjson.Get(raw, "settlement_pending").Bool() || gjson.Get(raw, "data.settlement_pending").Bool()
					}
					if message := upstreamMessageFromPaths(raw, "message"); message != "" && (event == "done" || event == "complete" || event == "success") {
						state.streamMessage = message
					}
					if businessError == nil && (event == "done" || event == "complete" || event == "success") && state.streamContent.Len() == 0 && !state.streamContentOverflow {
						for _, path := range []string{"reportContent", "content", "data.reportContent", "data.content"} {
							if result := gjson.Get(raw, path); result.Type == gjson.String && result.String() != "" {
								content := result.String()
								if len(content) > 2<<20 {
									state.streamContentOverflow = true
								} else {
									state.streamContent.WriteString(content)
								}
								if err := sw.WriteEvent("chunk", content); err != nil {
									return nil, false, err
								}
								break
							}
						}
					}
					if event == "paper_order" {
						if order, ok := zhiwenRemoteOrderFromResponse(raw); ok {
							state.remoteOrderNo = order.OrderNo
						}
					} else if id := zhiwenFirstJSONString(raw, "orderId", "orderNo", "order_id", "order_no", "lunwenId", "data.orderId", "data.orderNo", "data.order_id", "data.order_no", "data.lunwenId"); id != "" {
						state.remoteOrderNo = id
					} else if event == "done" || event == "complete" || event == "success" {
						if order, ok := zhiwenRemoteOrderFromResponse(raw); ok {
							state.remoteOrderNo = order.OrderNo
						}
					}
					if event == "chunk" || event == "content" || event == "message" || event == "" {
						value := gjson.Parse(raw)
						chunk := ""
						if value.Type == gjson.String {
							chunk = value.String()
						} else if value.IsObject() {
							for _, path := range []string{"content", "text", "data.content", "delta.content"} {
								if part := value.Get(path); part.Type == gjson.String {
									chunk = part.String()
									break
								}
							}
						} else if !gjson.Valid(raw) && raw != "[DONE]" {
							chunk = raw
						}
						if state.streamContentOverflow {
							chunk = ""
						} else if state.streamContent.Len()+len(chunk) > 2<<20 {
							state.streamContentOverflow = true
							state.streamContent.Reset()
							chunk = ""
						}
						if !state.streamContentOverflow {
							state.streamContent.WriteString(chunk)
						}
					}
				}
				// Return the local order receipt and completion after local processing.
				forward := event != "paper_order" && event != "done" && event != "complete" && event != "success" && text != "data: [DONE]"
				if text == "" {
					event = ""
				}
				return line, forward, nil
			}})
			if streamErr == nil {
				streamErr = businessError
			}
			if streamErr == nil && !sawData {
				streamErr = errors.New("上游未返回处理内容，结果待核对")
			}
			if streamErr == nil && !completed {
				streamErr = errors.New("上游未确认处理完成，结果待核对")
			}
		}
	} else {
		streamErr = ProxyHTTPResponseAsSSE(ctx, w, resp.Body)
	}
	if streamErr != nil {
		logUpstreamFailure(ctx, path, streamErr, "")
	}
	return streamErr
}
