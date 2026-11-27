package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	stdjson "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

const whaleUpstreamSuccessCode int64 = 0

type whaleAPIErrorKind string

const (
	whaleAPIErrorKindHTTP     whaleAPIErrorKind = "http"
	whaleAPIErrorKindBusiness whaleAPIErrorKind = "business"
	whaleAPIErrorKindNetwork  whaleAPIErrorKind = "network"
	whaleAPIErrorKindInvalid  whaleAPIErrorKind = "invalid_response"
)

type whaleAPIError struct {
	Kind       whaleAPIErrorKind
	HTTPStatus int
	Message    string
	Raw        string
	Diagnostic string
}

func (e *whaleAPIError) Error() string {
	if e == nil || strings.TrimSpace(e.Message) == "" {
		return "上游API调用失败"
	}
	return e.Message
}

// UpstreamMessage keeps API messages separate from internal failure details.
func (e *whaleAPIError) UpstreamMessage() string {
	if e == nil {
		return ""
	}
	return whaleMessageFromRawOptional(e.Raw)
}

func (e *whaleAPIError) UpstreamDiagnostic() string {
	if e == nil {
		return ""
	}
	if e.Diagnostic != "" {
		return e.Diagnostic
	}
	return e.Error()
}

func callWhaleUpstreamAPI(ctx context.Context, method, token, endpoint string, body io.Reader, useXWTK bool) (data []byte, resultErr error) {
	var responseRaw string
	operation := "whale"
	defer func() {
		if resultErr != nil {
			logUpstreamError(ctx, operation, resultErr, responseRaw)
		}
	}()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, &whaleAPIError{Kind: whaleAPIErrorKindInvalid, HTTPStatus: http.StatusBadGateway, Message: "上游请求创建失败: " + err.Error()}
	}
	operation = upstreamOperation(req)
	if useXWTK {
		req.Header.Set("X-WTK", token)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := globalHttpClient.Do(req)
	if err != nil {
		return nil, normalizeWhaleRequestError(err)
	}
	defer resp.Body.Close()

	respBytes, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, &whaleAPIError{Kind: whaleAPIErrorKindNetwork, HTTPStatus: http.StatusBadGateway, Message: "读取上游响应失败: " + readErr.Error()}
	}
	respStr := string(respBytes)
	responseRaw = respStr
	observeUpstreamResponse(ctx, upstreamOperation(req), resp.StatusCode, respStr)

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		msg := whaleMessageFromRaw(respStr, fmt.Sprintf("上游HTTP状态异常: %d", resp.StatusCode))
		return nil, &whaleAPIError{Kind: whaleAPIErrorKindHTTP, HTTPStatus: http.StatusBadGateway, Message: msg, Raw: respStr}
	}

	if err := validateWhaleSuccessResponse(respStr); err != nil {
		return nil, err
	}

	return respBytes, nil
}

func normalizeWhaleRequestError(err error) (result error) {
	defer func() {
		if apiErr, ok := result.(*whaleAPIError); ok && err != nil {
			apiErr.Diagnostic = err.Error()
		}
	}()
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &whaleAPIError{Kind: whaleAPIErrorKindNetwork, HTTPStatus: http.StatusBadGateway, Message: "上游请求超时"}
	}
	if errors.Is(err, context.Canceled) {
		return &whaleAPIError{Kind: whaleAPIErrorKindNetwork, HTTPStatus: http.StatusBadGateway, Message: "上游请求已取消"}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &whaleAPIError{Kind: whaleAPIErrorKindNetwork, HTTPStatus: http.StatusBadGateway, Message: "上游请求超时"}
	}
	// 注意：二开模式下上游凭据（key/uid）是拼在请求 URL 的 query 里的，
	// 而 *url.Error 的 Error() 文本会带上完整 URL。若直接把 err.Error() 回传前端，
	// 网络类错误（DNS 失败/连接被拒等）会把 key 泄露给普通用户。
	// 因此对外只返回脱敏的类型化描述，完整错误仅记服务端日志。
	return &whaleAPIError{Kind: whaleAPIErrorKindNetwork, HTTPStatus: http.StatusBadGateway, Message: "上游网络异常，请稍后重试"}
}

func validateWhaleSuccessResponse(respStr string) error {
	raw := strings.TrimSpace(respStr)
	if raw == "" {
		return &whaleAPIError{Kind: whaleAPIErrorKindInvalid, HTTPStatus: http.StatusBadGateway, Message: "上游返回为空"}
	}
	if !gjson.Valid(raw) {
		return &whaleAPIError{Kind: whaleAPIErrorKindInvalid, HTTPStatus: http.StatusBadGateway, Message: whaleMessageFromRaw(raw, "上游返回非JSON响应"), Raw: raw}
	}

	codeResult := gjson.Get(raw, "code")
	code, ok := parseWhaleCode(codeResult)
	if !ok {
		return &whaleAPIError{Kind: whaleAPIErrorKindInvalid, HTTPStatus: http.StatusBadGateway, Message: whaleMessageFromRaw(raw, "上游响应缺少有效的code字段"), Raw: raw}
	}
	// The current unified contract uses success=true and code=200. Legacy
	// whale sources omit success and use code=0. When success is present it
	// must be authoritative; otherwise a failed response carrying code=200
	// would be accepted as a successful upstream call.
	if success := gjson.Get(raw, "success"); success.Exists() {
		falseLike := success.Type == gjson.False || (success.Type == gjson.String && (strings.EqualFold(strings.TrimSpace(success.String()), "false") || strings.TrimSpace(success.String()) == "0")) || (success.Type == gjson.Number && success.Num == 0)
		trueLike := success.Type == gjson.True || (success.Type == gjson.String && (strings.EqualFold(strings.TrimSpace(success.String()), "true") || strings.TrimSpace(success.String()) == "1")) || (success.Type == gjson.Number && success.Num == 1)
		if falseLike {
			return &whaleAPIError{Kind: whaleAPIErrorKindBusiness, HTTPStatus: http.StatusBadRequest, Message: whaleMessageFromRaw(raw, "上游操作失败"), Raw: raw}
		}
		if !trueLike || code != WebSuccessCode {
			return &whaleAPIError{Kind: whaleAPIErrorKindInvalid, HTTPStatus: http.StatusBadGateway, Message: whaleMessageFromRaw(raw, "上游响应格式错误"), Raw: raw}
		}
		return nil
	}
	if code != whaleUpstreamSuccessCode {
		return &whaleAPIError{Kind: whaleAPIErrorKindBusiness, HTTPStatus: http.StatusBadRequest, Message: whaleMessageFromRaw(raw, "上游操作失败"), Raw: raw}
	}
	return nil
}

func parseWhaleCode(result gjson.Result) (int64, bool) {
	if !result.Exists() || result.Type == gjson.Null {
		return 0, false
	}
	switch result.Type {
	case gjson.Number:
		code, err := strconv.ParseInt(result.Raw, 10, 64)
		return code, err == nil
	case gjson.String:
		s := strings.TrimSpace(result.String())
		if s == "" {
			return 0, false
		}
		code, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0, false
		}
		return code, true
	default:
		return 0, false
	}
}
func getWhalePlatformSourceConfig(platformCode string) (whaleItemDB, error) {
	configValue, err := GetConfigFromDB("sports_config_whale_group")
	if err != nil || strings.TrimSpace(configValue) == "" {
		return whaleItemDB{}, fmt.Errorf("获取平台配置失败")
	}
	var groupConfig WhaleGroupConfig
	if err := stdjson.Unmarshal([]byte(configValue), &groupConfig); err != nil {
		return whaleItemDB{}, fmt.Errorf("平台配置解析失败")
	}
	for _, item := range groupConfig.WhaleList {
		if item.Code != platformCode {
			continue
		}
		if strings.TrimSpace(item.SourceID) == "" {
			return whaleItemDB{}, fmt.Errorf("未找到 %s 平台配置", platformCode)
		}
		return item, nil
	}
	return whaleItemDB{}, fmt.Errorf("未找到 %s 平台配置", platformCode)
}

func getWhalePlatformItemConfig(platformCode string) (whaleItemDB, error) {
	item, err := getWhalePlatformSourceConfig(platformCode)
	if err != nil {
		return whaleItemDB{}, err
	}
	if item.basePriceDecimal().LessThanOrEqual(decimal.Zero) {
		return whaleItemDB{}, fmt.Errorf("未获取到 %s 价格配置", platformCode)
	}
	return item, nil
}

func calcWhaleSportOrderPrice(ctx context.Context, operatorUID int64, item whaleItemDB, distance decimal.Decimal, taskCount int) decimal.Decimal {
	addpriceVal, _ := GetUserAddpriceCached(ctx, operatorUID)
	if addpriceVal <= 0 {
		addpriceVal = 1.0
	}
	unitPriceDec, _ := decimal.NewFromString(FormatPrice(item.priceWithUserAddprice(addpriceVal), ctx))
	disMultiplier := decimal.NewFromInt(1)
	if item.CalcType != "TS" {
		disMultiplier = distance
	}
	totalPrice := unitPriceDec.Mul(decimal.NewFromInt(int64(taskCount))).Mul(disMultiplier)
	return totalPrice
}

func whaleResponseCode(respStr string) int64 {
	code, ok := parseWhaleCode(gjson.Get(strings.TrimSpace(respStr), "code"))
	if !ok {
		return -1 << 62
	}
	return code
}

func whaleMessageFromRawOptional(raw string) string {
	message := upstreamMessageFromPaths(raw, "message", "msg")
	if killerSensitiveMessage.MatchString(message) {
		return ""
	}
	return message
}
func whaleMessageFromRaw(raw, fallback string) string {
	if msg := whaleMessageFromRawOptional(raw); msg != "" {
		return msg
	}
	fallback = strings.TrimSpace(fallback)
	if fallback != "" {
		return fallback
	}
	return "上游API调用失败"
}

func whaleAPIUserMessage(err error, fallback string) string {
	return upstreamErrorMessage(err, fallback)
}

// This presentation wrapper intentionally does not unwrap: the old refund path
// returned a plain error, so HTTP status and errors.As behavior stay unchanged.
type whaleUserError struct {
	cause    error
	fallback string
}

func (e *whaleUserError) Error() string {
	if e.cause != nil {
		return e.cause.Error()
	}
	return e.fallback
}
func (e *whaleUserError) UpstreamMessage() string {
	return upstreamErrorMessage(e.cause, e.fallback)
}
func (e *whaleUserError) UpstreamDiagnostic() string {
	if detail, ok := e.cause.(interface{ UpstreamDiagnostic() string }); ok {
		return detail.UpstreamDiagnostic()
	}
	return e.Error()
}
func whaleAPIUserError(err error, fallback string) error {
	return &whaleUserError{cause: err, fallback: fallback}
}

type whaleResponseMessageError struct{ message, raw string }

func (e *whaleResponseMessageError) Error() string { return e.message }
func (e *whaleResponseMessageError) UpstreamMessage() string {
	return whaleMessageFromRaw(e.raw, upstreamInvalidMessage)
}
func (e *whaleResponseMessageError) UpstreamDiagnostic() string { return e.message }
func whaleResponseError(ctx context.Context, operation, raw, message string) error {
	err := &whaleResponseMessageError{message: message, raw: raw}
	logUpstreamError(ctx, "upstream", err, raw)
	return err
}

func whaleAPIHTTPStatus(err error, fallback int) int {
	if fallback == 0 {
		fallback = http.StatusBadGateway
	}
	var apiErr *whaleAPIError
	if errors.As(err, &apiErr) && apiErr.HTTPStatus != 0 {
		return apiErr.HTTPStatus
	}
	return fallback
}

func whaleDBColumnExists(ctx context.Context, tableName, columnName string) bool {
	var count int
	err := db.GetContext(ctx, &count, `
		SELECT COUNT(*)
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE()
			AND TABLE_NAME = ?
			AND COLUMN_NAME = ?
	`, tableName, columnName)
	return err == nil && count > 0
}

type whaleSportPlatform struct {
	Code                   string
	OrderEndpoint          string
	OrderIDParam           string
	ConfigMissingMessage   string
	RefundLogTitle         string
	RefundLogSuccessPrefix string
	RepairRefundMultiplier float64 // 补跑退款乘数；0=无补跑退款加成（对齐下单：ymty=1.5，xbd=2）
}

func getWhaleSportPlatform(code string) whaleSportPlatform {
	switch code {
	case "gd":
		return whaleSportPlatform{Code: "gd", OrderEndpoint: "gd_order", OrderIDParam: "gd_order_id", ConfigMissingMessage: "missing gd platform config", RefundLogTitle: "鲸鱼咕咚退款", RefundLogSuccessPrefix: "鲸鱼咕咚退款成功"}
	case "keep":
		return whaleSportPlatform{Code: "keep", OrderEndpoint: "keep_order", OrderIDParam: "keep_order_id", ConfigMissingMessage: "未找到 keep 平台配置", RefundLogTitle: "鲸鱼KEEP退款", RefundLogSuccessPrefix: "鲸鱼KEEP退款成功"}
	case "ymty":
		return whaleSportPlatform{Code: "ymty", OrderEndpoint: "ymty_order", OrderIDParam: "ymty_order_id", ConfigMissingMessage: "未找到 ymty 平台配置", RefundLogTitle: "鲸鱼宥马退款", RefundLogSuccessPrefix: "鲸鱼宥马退款成功", RepairRefundMultiplier: 1.5}
	case "yyd":
		return whaleSportPlatform{Code: "yyd", OrderEndpoint: "yyd_order", OrderIDParam: "yyd_order_id", ConfigMissingMessage: "未找到 yyd 平台配置", RefundLogTitle: "鲸鱼云运动退款", RefundLogSuccessPrefix: "鲸鱼云运动退款成功"}
	case "ypsj":
		return whaleSportPlatform{Code: "ypsj", OrderEndpoint: "ypsj_order", OrderIDParam: "ypsj_order_id", ConfigMissingMessage: "未找到 ypsj 平台配置", RefundLogTitle: "鲸鱼悦跑退款", RefundLogSuccessPrefix: "鲸鱼悦跑退款成功"}
	case "xbd":
		return whaleSportPlatform{Code: "xbd", OrderEndpoint: "xbd_order", OrderIDParam: "xbd_order_id", ConfigMissingMessage: "未找到 xbd 平台配置", RefundLogTitle: "鲸鱼小步点退款", RefundLogSuccessPrefix: "鲸鱼小步点退款成功", RepairRefundMultiplier: 2}
	case "sdxy":
		return whaleSportPlatform{Code: "sdxy", OrderEndpoint: "sdxy_order", OrderIDParam: "sdxy_order_id", ConfigMissingMessage: "未找到 sdxy 平台配置", RefundLogTitle: "鲸鱼闪动校园退款", RefundLogSuccessPrefix: "鲸鱼闪动校园退款成功"}
	case "ydsjxy":
		return whaleSportPlatform{Code: "ydsjxy", OrderEndpoint: "ydsjxy_order", OrderIDParam: "ydsjxy_order_id", ConfigMissingMessage: "未找到 ydsjxy 平台配置", RefundLogTitle: "鲸鱼运动世界校园退款", RefundLogSuccessPrefix: "鲸鱼运动世界校园退款成功", RepairRefundMultiplier: 5}
	default:
		return whaleSportPlatform{Code: "bdlp", OrderEndpoint: "bdlp_order", OrderIDParam: "bdlp_order_id", ConfigMissingMessage: "未找到 bdlp 平台配置", RefundLogTitle: "鲸鱼乐跑退款", RefundLogSuccessPrefix: "鲸鱼乐跑退款成功"}
	}
}

type whaleUpstreamRuntime struct {
	BaseURL       string
	Token         string // huoyuan.Pass；源台作 X-WTK token，二开作 key
	UID           string // huoyuan.User；二开作 uid，源台不使用
	EnabledSource bool   // true=源台(type1)，false=二开(type0)
	Item          whaleItemDB
}

func getWhaleUpstreamRuntime(ctx context.Context, platformCode string) (whaleUpstreamRuntime, error) {
	huoyuan, err := GetHuoyuanCached(ctx, "鲸鱼")
	if err != nil || huoyuan == nil || strings.TrimSpace(huoyuan.URL) == "" {
		return whaleUpstreamRuntime{}, fmt.Errorf("货源配置获取失败")
	}
	item, err := getWhalePlatformSourceConfig(platformCode)
	if err != nil {
		return whaleUpstreamRuntime{}, err
	}
	return whaleUpstreamRuntime{
		BaseURL:       strings.TrimRight(huoyuan.URL, "/"),
		Token:         SafeStr(huoyuan.Pass),
		UID:           SafeStr(huoyuan.User),
		EnabledSource: item.EnabledSource,
		Item:          item,
	}, nil
}

// whaleUpstreamMode 返回鲸鱼上游的对接模式与二开 uid。
// 供无平台上下文的泛用调用（pause/resume、后台同步）使用，取一个参考平台项的 EnabledSource
// 作为整个鲸鱼货源的全局开关。err 仅在取不到参考配置时返回。
func whaleUpstreamMode(huoyuanUser string) (enabledSource bool, uid string) {
	item, err := getWhalePlatformSourceConfig("bdlp")
	if err != nil {
		// 参考项取不到时默认走源台，避免误切二开
		return true, huoyuanUser
	}
	return item.EnabledSource, huoyuanUser
}

// formatWhaleAct 对齐官方 formatAct：去掉开头单个 "/"，其余 "/" 全部换成 "-"。
// "/gd/gd_order/add" -> "gd-gd_order-add"；"/order/agg_order/view" -> "order-agg_order-view"
func formatWhaleAct(actPath string) string {
	return strings.ReplaceAll(strings.TrimPrefix(actPath, "/"), "/", "-")
}

// buildWhaleURL 按对接模式拼上游 URL。
// actPath 为带前缀的原始路径（含开头 "/"）；biz 为业务查询参数（POST 场景传 nil，body 不变）。
//   - 源台(type1)：BaseURL + actPath (+ "?"+biz)
//   - 二开(type0)：BaseURL + "?act=<横杠>&key=<Token>&uid=<UID>&<biz...>"
func buildWhaleURL(runtime whaleUpstreamRuntime, actPath string, biz url.Values) string {
	if runtime.EnabledSource {
		u := runtime.BaseURL + actPath
		if len(biz) > 0 {
			u += "?" + biz.Encode()
		}
		return u
	}
	q := url.Values{}
	q.Set("act", formatWhaleAct(actPath))
	q.Set("key", runtime.Token)
	q.Set("uid", runtime.UID)
	for k, vs := range biz {
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	return runtime.BaseURL + "?" + q.Encode()
}

func currentWhaleRequestUser(r *http.Request) (uid int64, isAdmin bool) {
	uid = mustGetUID(r)
	if apiRequest, _ := r.Context().Value(apiDockRequestContextKey{}).(bool); apiRequest {
		return uid, false
	}
	userInfo, _ := queryUserInfoByUID(uid)
	roles := userInfo["roles"]
	return uid, strings.Contains(roles, "role_admin")
}

func ensureWhaleOrderWritable(ctx context.Context, aggOrderID string, uid int64, isAdmin bool) (int, error) {
	exists, refunded, notOwned, errMsg := checkWhaleOrderStatusByPlatformOrderID(ctx, aggOrderID, uid, isAdmin)
	if !exists || refunded {
		return http.StatusBadRequest, fmt.Errorf("%s", errMsg)
	}
	if notOwned {
		return http.StatusForbidden, fmt.Errorf("%s", errMsg)
	}
	return http.StatusOK, nil
}

func sendWhaleDataResponse(w http.ResponseWriter, respBytes []byte) {
	respStr := string(respBytes)
	msg := whaleMessageFromRaw(respStr, "操作成功")
	data := gjson.Get(respStr, "data").Value()
	sendSuccess(w, data, msg)
}

func whalePostJSON(ctx context.Context, token, apiURL string, payload interface{}, useXWTK bool) ([]byte, error) {
	bodyBytes, err := stdjson.Marshal(payload)
	if err != nil {
		return nil, &whaleAPIError{Kind: whaleAPIErrorKindInvalid, HTTPStatus: http.StatusBadRequest, Message: "请求参数序列化失败"}
	}
	return callBdlpAPIPost(ctx, token, apiURL, strings.NewReader(string(bodyBytes)), useXWTK)
}

func whaleTaskDetailQueryValues(runtime whaleUpstreamRuntime, platformCode, aggOrderID, platformOrderID, pageSize, pageNum, page, startTime string) url.Values {
	platform := getWhaleSportPlatform(platformCode)
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	if platformCode == "sdxy" || platformCode == "ydsjxy" || (aggOrderID == "" && platformOrderID != "") {
		values.Set(platform.OrderIDParam, platformOrderID)
	} else {
		values.Set("agg_order_id", aggOrderID)
	}
	values.Set("page_size", pageSize)
	values.Set("page_num", pageNum)
	values.Set("page", page)
	if startTime != "" && (platformCode == "sdxy" || platformCode == "ydsjxy") {
		values.Set("start_time", startTime)
	}
	return values
}

func whaleTaskChangePayload(runtime whaleUpstreamRuntime, platformCode, runTaskID, startTime, status string) map[string]string {
	payload := map[string]string{
		"app_id":      runtime.Item.SourceID,
		"run_task_id": runTaskID,
	}
	if startTime != "" {
		payload["start_time"] = startTime
	}
	if status != "" && (platformCode == "sdxy" || platformCode == "ydsjxy") {
		payload["status"] = status
	}
	return payload
}

func whaleRefundPath(platformCode string, enabledSource bool) string {
	platform := getWhaleSportPlatform(platformCode)
	path := "/" + platformCode + "/" + platform.OrderEndpoint + "/refund"
	if platformCode == "ydsjxy" && enabledSource {
		path += "/all"
	}
	return path
}

func whaleTaskDetailHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	ctx := r.Context()
	platform := getWhaleSportPlatform(platformCode)
	runtime, err := getWhaleUpstreamRuntime(ctx, platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := r.URL.Query()
	platformOrderID := strings.TrimSpace(values.Get("bdlp_order_id"))
	if platformOrderID == "" {
		platformOrderID = strings.TrimSpace(values.Get(platform.OrderIDParam))
	}
	pageSize, pageNum, page := strings.TrimSpace(values.Get("page_size")), strings.TrimSpace(values.Get("page_num")), strings.TrimSpace(values.Get("page"))
	if pageSize == "" {
		pageSize = "20"
	}
	if pageNum == "" {
		pageNum = page
	}
	if page == "" {
		page = pageNum
	}
	query := whaleTaskDetailQueryValues(runtime, platformCode, strings.TrimSpace(values.Get("agg_order_id")), platformOrderID, pageSize, pageNum, page, strings.TrimSpace(values.Get("start_time")))
	for _, key := range []string{"agg_order_id", "bdlp_order_id", platform.OrderIDParam, "start_time"} {
		values.Del(key)
	}
	for key, value := range query {
		values[key] = value
	}
	queryURL := buildWhaleURL(runtime, "/"+platformCode+"/run_task/view", values)
	respBytes, err := callBdlpAPI(ctx, runtime.Token, queryURL, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleEditTaskTimeHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	ctx := r.Context()
	payload, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(ctx, platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	change := whaleTaskChangePayload(runtime, platformCode, whaleStringInMap(payload, "run_task_id"), whaleStringInMap(payload, "start_time"), whaleStringInMap(payload, "status"))
	for _, key := range []string{"agg_order_id", "run_task_id", "start_time", "status"} {
		delete(payload, key)
	}
	for key, value := range change {
		payload[key] = value
	}
	respBytes, err := whalePostJSON(ctx, runtime.Token, buildWhaleURL(runtime, "/"+platformCode+"/run_task/change", nil), payload, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleExtendTaskHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	platform := getWhaleSportPlatform(platformCode)
	ctx := r.Context()
	payload, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(ctx, platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	payload["app_id"] = runtime.Item.SourceID
	delete(payload, "agg_order_id")
	if platform.OrderIDParam != "bdlp_order_id" {
		if _, exists := payload[platform.OrderIDParam]; !exists {
			if legacy, ok := payload["bdlp_order_id"]; ok {
				payload[platform.OrderIDParam] = legacy
			}
		}
		delete(payload, "bdlp_order_id")
	}
	for _, key := range []string{"run_task_id", platform.OrderIDParam} {
		if _, exists := payload[key]; exists {
			payload[key] = whaleStringInMap(payload, key)
		}
	}
	respBytes, err := whalePostJSON(ctx, runtime.Token, buildWhaleURL(runtime, "/"+platformCode+"/run_task/delay", nil), payload, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleOrderCntHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	platform := getWhaleSportPlatform(platformCode)
	ctx := r.Context()
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(ctx, platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	for key, value := range req {
		values.Set(key, copPHPString(value))
	}
	values.Set("app_id", runtime.Item.SourceID)
	values.Del("agg_order_id")
	if platform.OrderIDParam != "bdlp_order_id" {
		if _, exists := values[platform.OrderIDParam]; !exists {
			if legacy, ok := values["bdlp_order_id"]; ok {
				values[platform.OrderIDParam] = legacy
			}
		}
		values.Del("bdlp_order_id")
	}
	queryURL := buildWhaleURL(runtime, "/"+platformCode+"/"+platform.OrderEndpoint+"/refund/cnt", values)
	respBytes, err := callBdlpAPI(ctx, runtime.Token, queryURL, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleFastDelayTaskHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	ctx := r.Context()
	payload, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(ctx, platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	payload["app_id"] = runtime.Item.SourceID
	if _, exists := payload["agg_order_id"]; exists {
		payload["agg_order_id"] = whaleStringInMap(payload, "agg_order_id")
	}
	respBytes, err := whalePostJSON(ctx, runtime.Token, buildWhaleURL(runtime, "/"+platformCode+"/run_task/delay", nil), payload, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

type whaleRefundOrderRow struct {
	ID       int                `db:"id"`
	Price    float64            `db:"price"`
	Num      int                `db:"num"`
	OrderUID int                `db:"uid"`
	SubOrder stdjson.RawMessage `db:"sub_order"`
}

func whaleRefundOrderHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	platform := getWhaleSportPlatform(platformCode)
	uid, isAdmin := currentWhaleRequestUser(r)
	ctx := r.Context()
	safeCtx := context.WithoutCancel(ctx)
	var req struct {
		ID         int64  `json:"id" validate:"required"`
		AggOrderID string `json:"agg_order_id" validate:"required"`
	}
	if err := stdjson.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", http.StatusBadRequest)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendParamError(w, "参数校验失败，请检查必填项", "id", "agg_order_id")
		return
	}
	sfgKey := fmt.Sprintf("whale_%s_refund:%s", platformCode, req.AggOrderID)
	resultData, err, _ := whaleSfg.Do(sfgKey, func() (interface{}, error) {
		if _, err := ensureWhaleOrderWritable(safeCtx, req.AggOrderID, uid, isAdmin); err != nil {
			return nil, err
		}
		var orderRow whaleRefundOrderRow
		if err := db.GetContext(safeCtx, &orderRow, "SELECT id, price, num, uid, COALESCE(NULLIF(sub_order, ''), '{}') AS sub_order FROM lc_study_whale_orders WHERE agg_order_id = ?", req.AggOrderID); err != nil {
			return nil, fmt.Errorf("查询订单信息失败")
		}
		// 距离/补跑从 sub_order 读取（dis、repair 均在 sub_order 顶层），不再依赖已删除的扁平列
		subOrderStr := string(orderRow.SubOrder)
		orderDistance := gjson.Get(subOrderStr, "dis").Float()
		orderRepair := gjson.Get(subOrderStr, "repair")
		isRepairOrder := orderRepair.Type == gjson.True || strings.TrimSpace(orderRepair.String()) == "1"
		runtime, err := getWhaleUpstreamRuntime(safeCtx, platformCode)
		if err != nil {
			return nil, err
		}
		refundPath := whaleRefundPath(platformCode, runtime.EnabledSource)
		respBytes, err := whalePostJSON(safeCtx, runtime.Token, buildWhaleURL(runtime, refundPath, nil), map[string]string{"agg_order_id": req.AggOrderID}, runtime.EnabledSource)
		if err != nil {
			return nil, whaleAPIUserError(err, "请求上游API失败")
		}
		refundCnt := gjson.Get(string(respBytes), "data.cnt").Int()
		if refundCnt <= 0 {
			return nil, whaleResponseError(safeCtx, refundPath, string(respBytes), "无可退次数")
		}
		addpriceVal, _ := GetUserAddpriceCached(safeCtx, int64(orderRow.OrderUID))
		if addpriceVal <= 0 {
			addpriceVal = 1.0
		}
		unitPriceDec, _ := decimal.NewFromString(FormatPrice(runtime.Item.priceWithUserAddprice(addpriceVal), safeCtx))
		if unitPriceDec.LessThanOrEqual(decimal.Zero) {
			return nil, fmt.Errorf("配置单价异常")
		}
		cntDec := decimal.NewFromInt(refundCnt)
		disDec, _ := decimal.NewFromString(strconv.FormatFloat(orderDistance, 'f', -1, 64))
		disMultiplier := decimal.NewFromInt(1)
		if runtime.Item.CalcType != "TS" {
			disMultiplier = disDec
		}
		repairMultiplier := decimal.NewFromFloat(1.0)
		if platform.RepairRefundMultiplier > 0 && isRepairOrder {
			repairMultiplier = decimal.NewFromFloat(platform.RepairRefundMultiplier)
		}
		formula1 := cntDec.Mul(disMultiplier).Mul(unitPriceDec).Mul(repairMultiplier)
		formula2 := decimal.Zero
		if orderRow.Num > 0 && orderRow.Price > 0 {
			paidPriceDec, _ := decimal.NewFromString(strconv.FormatFloat(orderRow.Price, 'f', -1, 64))
			formula2 = paidPriceDec.Div(decimal.NewFromInt(int64(orderRow.Num))).Mul(cntDec)
		}
		refundAmountDec := formula1
		if formula2.LessThan(refundAmountDec) {
			refundAmountDec = formula2
		}
		refundAmountStr := FormatPrice(refundAmountDec, safeCtx)
		var newMoneyDec decimal.Decimal
		if err := RunInTransactionCtx(safeCtx, func(tx *sqlx.Tx) error {
			result, err := tx.ExecContext(safeCtx, "UPDATE lc_study_whale_orders SET status_display = 'REFUND' WHERE agg_order_id = ? AND status_display != 'REFUND'", req.AggOrderID)
			if err != nil {
				return fmt.Errorf("更新订单状态失败")
			}
			rowsAffected, _ := result.RowsAffected()
			if rowsAffected == 0 {
				return fmt.Errorf("订单已退款或状态异常，禁止重复退款")
			}
			result, err = tx.ExecContext(safeCtx, "UPDATE lc_study_user SET money = money + ? WHERE uid = ?", refundAmountStr, orderRow.OrderUID)
			if err != nil {
				return fmt.Errorf("退还余额失败")
			}
			rowsAffected, _ = result.RowsAffected()
			if rowsAffected == 0 {
				return fmt.Errorf("退还余额失败，用户不存在")
			}
			if err := tx.QueryRowContext(safeCtx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", orderRow.OrderUID).Scan(&newMoneyDec); err != nil {
				newMoneyDec = decimal.Zero
			}
			return nil
		}); err != nil {
			return nil, err
		}
		refundLogAmountDec, _ := decimal.NewFromString(refundAmountStr)
		insertRequestLog(safeCtx, platform.RefundLogTitle,
			fmt.Sprintf("%s。订单ID：%d，可退次数：%d，退款金额：+%s%s", platform.RefundLogSuccessPrefix, orderRow.ID, refundCnt, refundAmountStr, GetCurrencyName(safeCtx)),
			refundLogAmountDec, newMoneyDec, int64(orderRow.OrderUID))
		return whaleMessageResult{Data: map[string]interface{}{"cnt": refundCnt}, Message: whaleMessageFromRaw(string(respBytes), "退款成功")}, nil
	})
	if err != nil {
		sendUpstreamError(w, err, "操作失败", http.StatusBadRequest)
		return
	}
	result := resultData.(whaleMessageResult)
	sendSuccess(w, result.Data, result.Message)
}

type whaleAddOrderSpec struct {
	PlatformCode          string
	OrderKeyPrefix        string
	Endpoint              string
	SubOrderIDPath        string
	ResponseOrderIDField  string
	LogTitle              string
	LogSuccessTemplate    string
	RepairPriceMultiplier float64 // 补跑价格乘数；0 表示该平台无补跑加价（ymty=1.5，xbd=2）
}

type whaleAddOrderPrepared struct {
	Spec       whaleAddOrderSpec
	TaskList   interface{}
	TaskCount  int
	StudentID  string
	Account    string
	Password   string
	SchoolName string
	RunType    string
	Distance   decimal.Decimal
	RepairText string
	Payload    map[string]interface{}
}

type whaleAddOrderResult struct {
	Message         string
	AggOrderID      string
	PlatformOrderID string
	Num             int64
	LocalID         int64
	TotalPrice      decimal.Decimal
	NewBalance      decimal.Decimal
	Distance        float64
	TaskCount       int
	Account         string
	LocationName    string
	SubOrder        string // 上游返回的 sub_order 原始 JSON，便于后续对接使用
	Item            whaleItemDB
}

func getWhaleAddOrderSpec(platformCode string) whaleAddOrderSpec {
	switch platformCode {
	case "gd":
		return whaleAddOrderSpec{
			PlatformCode:         "gd",
			OrderKeyPrefix:       "gd_new_order",
			Endpoint:             "/gd/gd_order/add",
			SubOrderIDPath:       "data.sub_order.gd_order_id",
			ResponseOrderIDField: "gd_order_id",
			LogTitle:             "鲸鱼咕咚下单",
			LogSuccessTemplate:   "鲸鱼咕咚下单成功。账号：%s，区域：%s，跑步次数：%d，公里数：%.2f",
		}
	case "keep":
		return whaleAddOrderSpec{
			PlatformCode:         "keep",
			OrderKeyPrefix:       "keep_order",
			Endpoint:             "/keep/keep_order/add",
			SubOrderIDPath:       "data.sub_order.keep_order_id",
			ResponseOrderIDField: "keep_order_id",
			LogTitle:             "鲸鱼KEEP下单",
			LogSuccessTemplate:   "鲸鱼KEEP下单成功。账号：%s，学校：%s，跑步次数：%d，公里数：%.2f",
		}
	case "ymty":
		return whaleAddOrderSpec{
			PlatformCode:          "ymty",
			OrderKeyPrefix:        "ymty_new_order",
			Endpoint:              "/ymty/ymty_order/add",
			SubOrderIDPath:        "data.sub_order.ymty_order_id",
			ResponseOrderIDField:  "ymty_order_id",
			LogTitle:              "鲸鱼宥马下单",
			LogSuccessTemplate:    "ymty下单成功。账号：%s，学校：%s，跑步次数：%d，公里数：%.2f",
			RepairPriceMultiplier: 1.5,
		}
	case "yyd":
		return whaleAddOrderSpec{
			PlatformCode:         "yyd",
			OrderKeyPrefix:       "yyd_new_order",
			Endpoint:             "/yyd/yyd_order/add",
			SubOrderIDPath:       "data.sub_order.yyd_order_id",
			ResponseOrderIDField: "yyd_order_id",
			LogTitle:             "鲸鱼云运动下单",
			LogSuccessTemplate:   "云运动下单成功。账号：%s，区域：%s，跑步次数：%d，公里数：%.2f",
		}
	case "ypsj":
		return whaleAddOrderSpec{
			PlatformCode:         "ypsj",
			OrderKeyPrefix:       "ypsj_new_order",
			Endpoint:             "/ypsj/ypsj_order/add",
			SubOrderIDPath:       "data.sub_order.ypsj_order_id",
			ResponseOrderIDField: "ypsj_order_id",
			LogTitle:             "鲸鱼悦跑下单",
			LogSuccessTemplate:   "悦跑世界下单成功。账号：%s，跑区：%s，跑步次数：%d，公里数：%.2f",
		}
	case "xbd":
		return whaleAddOrderSpec{
			PlatformCode:          "xbd",
			OrderKeyPrefix:        "xbd_new_order",
			Endpoint:              "/xbd/xbd_order/add",
			SubOrderIDPath:        "data.sub_order.xbd_order_id",
			ResponseOrderIDField:  "xbd_order_id",
			LogTitle:              "鲸鱼小步点下单",
			LogSuccessTemplate:    "小步点下单成功。账号：%s，围栏：%s，跑步次数：%d，公里数：%.2f",
			RepairPriceMultiplier: 2, // 小步点补跑为 2 倍（区别于宥马的 1.5 倍）
		}
	case "sdxy":
		return whaleAddOrderSpec{
			PlatformCode:         "sdxy",
			OrderKeyPrefix:       "sdxy_new_order",
			Endpoint:             "/sdxy/sdxy_order/add",
			SubOrderIDPath:       "data.sub_order.sdxy_order_id",
			ResponseOrderIDField: "sdxy_order_id",
			LogTitle:             "鲸鱼闪动校园下单",
			LogSuccessTemplate:   "闪动校园下单成功。账号：%s，跑区：%s，跑步次数：%d，公里数：%.2f",
		}
	case "ydsjxy":
		return whaleAddOrderSpec{
			PlatformCode:          "ydsjxy",
			OrderKeyPrefix:        "ydsjxy_new_order",
			Endpoint:              "/ydsjxy/ydsjxy_order/add",
			SubOrderIDPath:        "data.sub_order.ydsjxy_order_id",
			ResponseOrderIDField:  "ydsjxy_order_id",
			LogTitle:              "鲸鱼运动世界校园下单",
			LogSuccessTemplate:    "运动世界校园下单成功。账号：%s，跑区：%s，跑步次数：%d，公里数：%.2f",
			RepairPriceMultiplier: 5,
		}
	default:
		return whaleAddOrderSpec{
			PlatformCode:         "bdlp",
			OrderKeyPrefix:       "bdlp_new_order",
			Endpoint:             "/bdlp/bdlp_order/add",
			SubOrderIDPath:       "data.sub_order.bdlp_order_id",
			ResponseOrderIDField: "bdlp_order_id",
			LogTitle:             "鲸鱼乐跑下单",
			LogSuccessTemplate:   "bdlp下单成功。账号：%s，学校：%s，跑步次数：%d，公里数：%.2f",
		}
	}
}

func whaleAddOrderHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	operatorUID := mustGetUID(r)
	ctx := r.Context()
	safeCtx := context.WithoutCancel(ctx)
	spec := getWhaleAddOrderSpec(platformCode)

	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	apiRequest, _ := ctx.Value(apiDockRequestContextKey{}).(bool)
	prepared, ok := prepareWhaleAddOrder(w, req, spec, apiRequest)
	if !ok {
		return
	}

	orderKey := spec.OrderKeyPrefix + ":" + strconv.FormatInt(operatorUID, 10) + ":" + firstNonEmpty(prepared.StudentID, prepared.Account)
	resultData, err, _ := whaleSfg.Do(orderKey, func() (interface{}, error) {
		runtime, err := getWhaleUpstreamRuntime(safeCtx, spec.PlatformCode)
		if err != nil {
			return nil, err
		}
		if runtime.Item.basePriceDecimal().LessThanOrEqual(decimal.Zero) {
			return nil, fmt.Errorf("未获取到 %s 价格配置", spec.PlatformCode)
		}

		totalPrice := calcWhaleSportOrderPrice(safeCtx, operatorUID, runtime.Item, prepared.Distance, prepared.TaskCount)
		disFloat, _ := prepared.Distance.Float64()
		if spec.RepairPriceMultiplier > 0 && prepared.RepairText == "1" {
			totalPrice = totalPrice.Mul(decimal.NewFromFloat(spec.RepairPriceMultiplier))
		}

		if err := ensureUserBalanceBeforeUpstream(safeCtx, operatorUID, totalPrice); err != nil {
			return nil, err
		}
		payload := prepared.Payload
		payload["app_id"] = runtime.Item.SourceID
		payload["task_list"] = prepared.TaskList
		if !apiRequest {
			payload["dis"] = disFloat
		}
		if !runtime.EnabledSource {
			// 二开站点下单额外校验顶层 a_account/a_school/a_password（源台不需要，业务字段照旧平铺）
			payload["a_account"] = prepared.Account
			payload["a_school"] = prepared.SchoolName
			payload["a_password"] = prepared.Password
		}

		respBytes, err := whalePostJSON(safeCtx, runtime.Token, buildWhaleURL(runtime, spec.Endpoint, nil), payload, runtime.EnabledSource)
		if err != nil {
			return nil, err
		}
		respStr := string(respBytes)
		aggOrderID := strings.TrimSpace(gjson.Get(respStr, "data.agg_order_id").String())
		platformOrderID := strings.TrimSpace(gjson.Get(respStr, spec.SubOrderIDPath).String())
		upstreamNum := gjson.Get(respStr, "data.num").Int()
		if aggOrderID == "" || platformOrderID == "" {
			return nil, whaleResponseError(safeCtx, spec.Endpoint, respStr, "上游下单成功但返回订单ID为空")
		}
		// 对齐源台 doAddOrder：取上游返回的 sub_order 原始 JSON，下单成功后写入本地
		subOrderJSON := gjson.Get(respStr, "data.sub_order").Raw

		newMoney, localID, err := saveWhaleAddOrderTx(safeCtx, operatorUID, prepared, aggOrderID, upstreamNum, totalPrice, subOrderJSON)
		if err != nil {
			return nil, err
		}
		// Only the singleflight leader performs the charge and writes its log.
		insertRequestLog(safeCtx, spec.LogTitle, fmt.Sprintf(spec.LogSuccessTemplate, prepared.Account, prepared.SchoolName, prepared.TaskCount, disFloat), totalPrice.Neg(), newMoney, operatorUID)
		return whaleAddOrderResult{
			Message:         whaleMessageFromRaw(respStr, "下单成功"),
			AggOrderID:      aggOrderID,
			PlatformOrderID: platformOrderID,
			Num:             upstreamNum,
			LocalID:         localID,
			TotalPrice:      totalPrice,
			NewBalance:      newMoney,
			Distance:        disFloat,
			TaskCount:       prepared.TaskCount,
			Account:         prepared.Account,
			LocationName:    prepared.SchoolName,
			SubOrder:        subOrderJSON,
			Item:            runtime.Item,
		}, nil
	})
	if err != nil {
		sendUpstreamError(w, err, err.Error(), whaleAPIHTTPStatus(err, http.StatusBadRequest))
		return
	}

	result := resultData.(whaleAddOrderResult)
	// The website keeps its existing sub-order response. Dock clients receive
	// the aggregate shape expected by the W package.
	var subOrderData interface{}
	if result.SubOrder != "" {
		subOrderData = gjson.Parse(result.SubOrder).Value()
	} else {
		subOrderData = map[string]interface{}{
			"agg_order_id":            result.AggOrderID,
			spec.ResponseOrderIDField: result.PlatformOrderID,
			"num":                     result.Num,
		}
	}
	if apiRequest, _ := ctx.Value(apiDockRequestContextKey{}).(bool); !apiRequest {
		sendSuccess(w, subOrderData, result.Message)
		return
	}
	var order WhaleOrder
	if err := db.GetContext(safeCtx, &order, "SELECT "+whaleDockColumns+" FROM lc_study_whale_orders WHERE id = ? AND uid = ? LIMIT 1", result.LocalID, operatorUID); err != nil {
		sendError(w, "订单已提交但查询本地订单失败，请勿重复下单", http.StatusInternalServerError)
		return
	}
	sendSuccess(w, whaleDockOrderData(order, result.Item), result.Message)
}

func prepareWhaleAddOrder(w http.ResponseWriter, req map[string]interface{}, spec whaleAddOrderSpec, apiRequest bool) (whaleAddOrderPrepared, bool) {
	form, ok := whaleFormMap(req)
	if !ok {
		sendParamError(w, "请求数据格式错误", "form")
		return whaleAddOrderPrepared{}, false
	}
	accountField := "phone"
	switch spec.PlatformCode {
	case "bdlp":
		accountField = "uid"
	case "yyd":
		accountField = "number"
	case "ydsjxy":
		accountField = "uk"
	}
	account := whaleStringInMap(form, accountField)
	if _, exists := form["a_account"]; exists {
		account = whaleStringInMap(form, "a_account")
	}
	taskList, taskCount := whaleTaskListFromForm(form)
	distanceText := whaleStringInMap(form, "dis")
	distanceFloat, err := strconv.ParseFloat(distanceText, 64)
	if account == "" || taskCount == 0 || err != nil || distanceFloat <= 0 || math.IsNaN(distanceFloat) || math.IsInf(distanceFloat, 0) {
		sendParamError(w, "缺少必填参数，账号、任务列表和正公里数不能为空", "a_account", "task_list", "dis")
		return whaleAddOrderPrepared{}, false
	}
	distance, err := decimal.NewFromString(distanceText)
	if err != nil || !distance.IsPositive() {
		sendParamError(w, "公里数必须大于0", "dis")
		return whaleAddOrderPrepared{}, false
	}
	// Keep the official order payload, including fields added by the upstream.
	payload := make(map[string]interface{}, len(form))
	for key, value := range form {
		payload[key] = value
	}
	password := copPHPString(form["password"])
	if value, exists := form["a_password"]; exists {
		password = copPHPString(value)
	}
	school := firstNonEmpty(whaleStringInMap(form, "a_school"), whaleStringInMap(form, "school_name"), whaleStringInMap(form, "zone_name"))
	repair := "0"
	if whaleBoolInMap(form, "repair") {
		repair = "1"
	}
	prepared := whaleAddOrderPrepared{
		Spec: spec, TaskList: taskList, TaskCount: taskCount,
		StudentID: whaleStringInMap(form, "student_id"), Account: account,
		Password: password, SchoolName: school, RunType: whaleStringInMap(form, "run_type"),
		Distance: distance, RepairText: repair, Payload: payload,
	}
	if apiRequest {
		return prepared, true
	}
	if spec.PlatformCode == "ydsjxy" && prepared.StudentID == "" {
		prepared.StudentID = firstNonEmpty(whaleStringInMap(form, "uid"), whaleStringInMap(form, "uk"))
	}
	zoneID := whaleStringInMap(form, "zone_id")

	switch spec.PlatformCode {
	case "gd":
		prepared.Account = whaleStringInMap(form, "phone")
		prepared.Password = whaleStringInMap(form, "password")
		prepared.SchoolName = whaleStringInMap(form, "school_name")
		if prepared.SchoolName == "" {
			prepared.SchoolName = whaleStringInMap(form, "zone_name")
		}
		prepared.RunType = "1"
		customs := whaleMapInMap(form, "customs")
		gdMaxDuration := whaleStringInMap(customs, "max_duration")
		if gdMaxDuration == "" {
			gdMaxDuration = "0"
		}
		gdMinDuration := whaleStringInMap(customs, "min_duration")
		if gdMinDuration == "" {
			gdMinDuration = "0"
		}
		gdMaxFrequency := whaleStringInMap(customs, "max_frequency")
		if gdMaxFrequency == "" {
			gdMaxFrequency = "200"
		}
		gdMinFrequency := whaleStringInMap(customs, "min_frequency")
		if gdMinFrequency == "" {
			gdMinFrequency = "100"
		}
		gdCalorie := whaleStringInMap(customs, "km_calorie")
		if gdCalorie == "" {
			gdCalorie = "0"
		}
		gdMinMinute := whaleStringInMap(customs, "min_minute")
		if gdMinMinute == "" {
			gdMinMinute = "180"
		}
		gdMaxMinute := whaleStringInMap(customs, "max_minute")
		if gdMaxMinute == "" {
			gdMaxMinute = "480"
		}
		// 源台咕咚 customs 的 climb_height 默认是 undefined（JSON 序列化时丢弃），
		// 传 climb_height:0 会导致源台内部错误。因此仅当前端确实传了爬升值时才加入。
		gdCustoms := map[string]interface{}{
			"min_duration":    gdMinDuration,
			"max_duration":    gdMaxDuration,
			"min_frequency":   gdMinFrequency,
			"max_frequency":   gdMaxFrequency,
			"km_calorie":      gdCalorie,
			"is_fix_start":    whaleBoolInMap(customs, "is_fix_start"),
			"min_minute":      gdMinMinute,
			"max_minute":      gdMaxMinute,
			"is_accuracy_dis": whaleBoolInMap(customs, "is_accuracy_dis"),
		}
		if gdClimbHeight := whaleStringInMap(customs, "climb_height"); gdClimbHeight != "" {
			gdCustoms["climb_height"] = gdClimbHeight
		}
		prepared.Payload = map[string]interface{}{
			"student_id": prepared.StudentID,
			"phone":      prepared.Account,
			"password":   prepared.Password,
			"code":       whaleStringInMap(form, "code"),
			"zone_id":    zoneID,
			"run_type":   "1",
			"customs":    gdCustoms,
		}
	case "keep":
		prepared.Account = whaleStringInMap(form, "phone")
		prepared.Password = whaleStringInMap(form, "password")
		prepared.SchoolName = whaleStringInMap(form, "school_name")
		prepared.RunType = "1"
		customs := whaleMapInMap(form, "customs")
		keepClimbHeight := whaleStringInMap(customs, "climb_height")
		if keepClimbHeight == "" {
			keepClimbHeight = "-1"
		}
		keepMaxDuration := whaleStringInMap(customs, "max_duration")
		if keepMaxDuration == "" {
			keepMaxDuration = "0"
		}
		keepMinDuration := whaleStringInMap(customs, "min_duration")
		if keepMinDuration == "" {
			keepMinDuration = "0"
		}
		keepMaxFrequency := whaleStringInMap(customs, "max_frequency")
		if keepMaxFrequency == "" {
			keepMaxFrequency = "200"
		}
		keepMinFrequency := whaleStringInMap(customs, "min_frequency")
		if keepMinFrequency == "" {
			keepMinFrequency = "100"
		}
		keepCalorie := whaleStringInMap(customs, "km_calorie")
		if keepCalorie == "" {
			keepCalorie = "0"
		}
		prepared.Payload = map[string]interface{}{
			"student_id":      prepared.StudentID,
			"phone":           prepared.Account,
			"password":        prepared.Password,
			"zone_id":         zoneID,
			"school_name":     prepared.SchoolName,
			"run_type":        "1",
			"customs":         map[string]interface{}{"climb_height": keepClimbHeight, "is_fix_start": whaleBoolInMap(customs, "is_fix_start"), "km_calorie": keepCalorie, "max_duration": keepMaxDuration, "max_frequency": keepMaxFrequency, "min_duration": keepMinDuration, "min_frequency": keepMinFrequency},
			"is_accuracy_dis": whaleBoolInMap(form, "is_accuracy_dis"),
			"max_minute":      whaleStringInMap(form, "max_minute"),
			"min_minute":      whaleStringInMap(form, "min_minute"),
		}
	case "ymty":
		repair := whaleBoolInMap(form, "repair")
		prepared.RepairText = "0"
		if repair {
			prepared.RepairText = "1"
		}
		prepared.Account = whaleStringInMap(form, "phone")
		prepared.Password = whaleStringInMap(form, "password")
		prepared.SchoolName = whaleStringInMap(form, "zone_name")
		prepared.RunType = whaleStringInMap(form, "run_type")
		prepared.Payload = map[string]interface{}{
			"student_id": prepared.StudentID,
			"phone":      prepared.Account,
			"password":   prepared.Password,
			"zone_id":    zoneID,
			"run_type":   prepared.RunType,
			"repair":     repair,
		}
	case "yyd":
		prepared.Account = whaleStringInMap(form, "number")
		prepared.Password = whaleStringInMap(form, "password")
		zoneID = whaleStringInMap(form, "run_rule_item_id")
		prepared.SchoolName = whaleStringInMap(form, "zone_name")
		prepared.RunType = whaleStringInMap(form, "run_type")
		if prepared.RunType == "" {
			prepared.RunType = "valid"
		}
		prepared.Payload = map[string]interface{}{
			"student_id":       prepared.StudentID,
			"password":         prepared.Password,
			"school_id":        whaleStringInMap(form, "school_id"),
			"number":           prepared.Account,
			"run_rule_item_id": zoneID,
			"run_type":         prepared.RunType,
		}
	case "xbd":
		// 小步点：提交字段 {phone, password, dis, fence_id, run_type, student_id, repair}。
		// 无 customs / zone_id / school_name。run_type：学分跑1 / 休闲跑4。补跑 repair。
		repair := whaleBoolInMap(form, "repair")
		prepared.RepairText = "0"
		if repair {
			prepared.RepairText = "1"
		}
		prepared.Account = whaleStringInMap(form, "phone")
		prepared.Password = whaleStringInMap(form, "password")
		zoneID = whaleStringInMap(form, "fence_id") // 复用 ZoneID 字段存 fence_id 用于入库/日志
		prepared.SchoolName = whaleStringInMap(form, "school_name")
		prepared.RunType = whaleStringInMap(form, "run_type")
		if prepared.RunType == "" {
			prepared.RunType = "1"
		}
		prepared.Payload = map[string]interface{}{
			"student_id": prepared.StudentID,
			"phone":      prepared.Account,
			"password":   prepared.Password,
			"run_type":   prepared.RunType,
			"repair":     repair,
		}
		// 围栏可选：源台对无围栏的学生(fences 为空)下单时不发 fence_id，仅当有值时才带上
		if zoneID != "" {
			prepared.Payload["fence_id"] = zoneID
		}
	case "ypsj":
		// 悦跑世界：登录方式同 gd（手机号+密码）。run_type：阳光跑1 / 自由跑2。
		// 提交字段含 run_rule_id + zone_id，无 customs/school_name/repair。
		prepared.Account = whaleStringInMap(form, "phone")
		prepared.Password = whaleStringInMap(form, "password")
		prepared.SchoolName = whaleStringInMap(form, "school_name")
		if prepared.SchoolName == "" {
			prepared.SchoolName = whaleStringInMap(form, "zone_name")
		}
		prepared.RunType = whaleStringInMap(form, "run_type")
		if prepared.RunType == "" {
			prepared.RunType = "1"
		}
		prepared.Payload = map[string]interface{}{
			"student_id":  prepared.StudentID,
			"phone":       prepared.Account,
			"password":    prepared.Password,
			"zone_id":     zoneID,
			"run_rule_id": whaleStringInMap(form, "run_rule_id"),
			"run_type":    prepared.RunType,
		}
	case "sdxy":
		prepared.Account = whaleStringInMap(form, "phone")
		prepared.Password = whaleStringInMap(form, "password")
		prepared.SchoolName = whaleStringInMap(form, "school_name")
		if prepared.SchoolName == "" {
			prepared.SchoolName = whaleStringInMap(form, "zone_name")
		}
		prepared.RunType = whaleStringInMap(form, "run_type")
		if prepared.RunType == "" {
			prepared.RunType = "SUN"
		}
		prepared.Payload = map[string]interface{}{
			"student_id":  prepared.StudentID,
			"phone":       prepared.Account,
			"password":    prepared.Password,
			"zone_id":     zoneID,
			"run_rule_id": whaleStringInMap(form, "run_rule_id"),
			"run_type":    prepared.RunType,
		}
	case "ydsjxy":
		repair := whaleBoolInMap(form, "repair")
		prepared.RepairText = "0"
		if repair {
			prepared.RepairText = "1"
		}
		prepared.Account = whaleStringInMap(form, "uk")
		prepared.Password = whaleStringInMap(form, "password")
		prepared.SchoolName = whaleStringInMap(form, "school_name")
		prepared.RunType = whaleStringInMap(form, "run_type")
		if prepared.RunType == "" {
			prepared.RunType = "1"
		}
		prepared.Payload = map[string]interface{}{
			"uk":       prepared.Account,
			"password": prepared.Password,
			"zone_id":  zoneID,
			"run_type": prepared.RunType,
			"repair":   repair,
		}
		if upstreamUID := whaleOptionalValue(form, "uid"); upstreamUID != nil && whaleStringInMap(form, "uid") != "" {
			prepared.Payload["uid"] = upstreamUID
		}
	default:
		prepared.Account = whaleStringInMap(form, "uid")
		prepared.Password = ""
		prepared.SchoolName = whaleStringInMap(form, "school_name")
		prepared.RunType = whaleStringInMap(form, "run_type")
		customs := whaleMapInMap(form, "customs")
		prepared.Payload = map[string]interface{}{
			"student_id":  prepared.StudentID,
			"uid":         prepared.Account,
			"zone_id":     zoneID,
			"school_name": prepared.SchoolName,
			"run_type":    prepared.RunType,
			"customs":     map[string]string{"min_sec": whaleStringInMap(customs, "min_sec"), "max_sec": whaleStringInMap(customs, "max_sec")},
			"upload_type": "SLOW", // bdlp 上游下单固定 SLOW（系统不提供快传选项）
			"is_jrxy":     whaleBoolInMap(form, "is_jrxy"),
		}
	}
	return prepared, true
}

func saveWhaleAddOrderTx(ctx context.Context, operatorUID int64, prepared whaleAddOrderPrepared, aggOrderID string, upstreamNum int64, totalPrice decimal.Decimal, subOrderJSON string) (decimal.Decimal, int64, error) {
	var newMoney decimal.Decimal
	var localOrderID int64
	// sub_order 是 NOT NULL 的 JSON 列，必须随 INSERT 一起写入（上游下单成功的响应必含该字段，空时兜底 '{}'）
	subOrderValue := strings.TrimSpace(subOrderJSON)
	if subOrderValue == "" {
		subOrderValue = "{}"
	}
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		totalPriceStr := FormatPrice(totalPrice, ctx)
		result, err := tx.ExecContext(ctx, "UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?", totalPriceStr, operatorUID, totalPriceStr)
		if err != nil {
			return fmt.Errorf("扣除余额失败")
		}
		rowsAffected, _ := result.RowsAffected()
		if rowsAffected == 0 {
			return fmt.Errorf("余额不足")
		}
		var userMoneyRow UserMoneyRow
		if err := tx.GetContext(ctx, &userMoneyRow, "SELECT money FROM lc_study_user WHERE uid = ?", operatorUID); err != nil {
			newMoney = decimal.Zero
		} else {
			newMoney = userMoneyRow.Money
		}
		createdAt := time.Now().Format("2006-01-02 15:04:05")
		priceStr := FormatPrice(totalPrice, ctx)
		// distance/zone_id/repair/bdlp_order_id 均已收敛到 sub_order，本地不再单独存列
		var insertRes sql.Result
		if prepared.Spec.PlatformCode == "bdlp" {
			// bdlp 用 uid 登录，不存密码
			insertRes, err = tx.ExecContext(ctx, `INSERT INTO lc_study_whale_orders
				(uid, platform, agg_order_id, user, school_name, run_type, num, addtime, price, sub_order, status_display, pause)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'NORMAL', 1)`,
				operatorUID, prepared.Spec.PlatformCode, CleanStr(aggOrderID), CleanStr(prepared.Account), CleanStr(prepared.SchoolName), prepared.RunType, int(upstreamNum), createdAt, priceStr, subOrderValue)
		} else {
			insertRes, err = tx.ExecContext(ctx, `INSERT INTO lc_study_whale_orders
				(uid, platform, agg_order_id, user, pass, school_name, run_type, num, addtime, price, sub_order, status_display, pause)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'NORMAL', 1)`,
				operatorUID, prepared.Spec.PlatformCode, CleanStr(aggOrderID), CleanStr(prepared.Account), CleanStr(prepared.Password), CleanStr(prepared.SchoolName), prepared.RunType, int(upstreamNum), createdAt, priceStr, subOrderValue)
		}
		if err != nil {
			log.Printf("[whale_%s] 订单入库失败: %v", prepared.Spec.PlatformCode, err)
			return fmt.Errorf("订单保存失败")
		}
		localOrderID, _ = insertRes.LastInsertId()
		return nil
	})
	return newMoney, localOrderID, err
}

func whaleFormMap(req map[string]interface{}) (map[string]interface{}, bool) {
	formValue, ok := req["form"]
	if !ok || formValue == nil {
		return nil, false
	}
	form, ok := formValue.(map[string]interface{})
	return form, ok
}

func whaleMapInMap(m map[string]interface{}, key string) map[string]interface{} {
	if m == nil {
		return map[string]interface{}{}
	}
	value, ok := m[key]
	if !ok || value == nil {
		return map[string]interface{}{}
	}
	if child, ok := value.(map[string]interface{}); ok {
		return child
	}
	return map[string]interface{}{}
}

func whaleStringInMap(m map[string]interface{}, key string) string {
	if m == nil {
		return ""
	}
	value, ok := m[key]
	if !ok || value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case fmt.Stringer:
		return strings.TrimSpace(v.String())
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return strings.TrimSpace(fmt.Sprintf("%v", v))
	}
}

func whaleBoolInMap(m map[string]interface{}, key string) bool {
	if m == nil {
		return false
	}
	value, ok := m[key]
	if !ok || value == nil {
		return false
	}
	switch v := value.(type) {
	case bool:
		return v
	case string:
		s := strings.TrimSpace(v)
		if s == "1" {
			return true
		}
		if s == "0" {
			return false
		}
		b, _ := strconv.ParseBool(s)
		return b
	case float64:
		return v != 0
	default:
		return false
	}
}

func whaleTaskListFromForm(form map[string]interface{}) (interface{}, int) {
	value := form["task_list"]
	list, ok := value.([]interface{})
	if !ok {
		return value, 0
	}
	return value, len(list)
}

func decodeWhaleJSONMap(w http.ResponseWriter, r *http.Request) (map[string]interface{}, bool) {
	var req map[string]interface{}
	if err := stdjson.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", http.StatusBadRequest)
		return nil, false
	}
	if req == nil {
		req = map[string]interface{}{}
	}
	return req, true
}

func whaleOptionalValue(req map[string]interface{}, field string) interface{} {
	if req == nil {
		return nil
	}
	return req[field]
}

func requireWhaleJSONFields(w http.ResponseWriter, req map[string]interface{}, fields ...string) bool {
	missing := make([]string, 0, len(fields))
	for _, field := range fields {
		if strings.TrimSpace(whaleStringInMap(req, field)) == "" {
			missing = append(missing, field)
		}
	}
	if len(missing) > 0 {
		sendParamError(w, "参数校验失败，请检查必填项", missing...)
		return false
	}
	return true
}

func whaleSendGETData(w http.ResponseWriter, r *http.Request, platformCode string, runtime whaleUpstreamRuntime, queryURL string) {
	ctx := r.Context()
	respBytes, err := callBdlpAPI(ctx, runtime.Token, queryURL, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleBdlpUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "uid") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "bdlp")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("lp_uid", whaleStringInMap(req, "uid"))
	if whaleBoolInMap(req, "is_jrxy") {
		values.Set("is_jrxy", "true")
	}
	if schoolName := whaleStringInMap(req, "school_name"); schoolName != "" {
		values.Set("school_name", schoolName)
	}
	whaleSendGETData(w, r, "bdlp", runtime, buildWhaleURL(runtime, "/bdlp/student/view/info/uid", values))
}

func whalePasswordUserInfoHandler(w http.ResponseWriter, r *http.Request, platformCode, accountField string) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, accountField) {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("password", whaleStringInMap(req, "password"))
	values.Set(accountField, whaleStringInMap(req, accountField))
	whaleSendGETData(w, r, platformCode, runtime, buildWhaleURL(runtime, "/"+platformCode+"/student/view/info/password", values))
}

func whaleYmtyPasswordUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "phone") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "ymty")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("password", whaleStringInMap(req, "password"))
	values.Set("phone", whaleStringInMap(req, "phone"))
	respBytes, err := callBdlpAPI(r.Context(), runtime.Token, buildWhaleURL(runtime, "/ymty/student/view/info/password", values), runtime.EnabledSource)
	if err != nil {
		var apiErr *whaleAPIError
		if errors.As(err, &apiErr) && whaleResponseCode(apiErr.Raw)&256 != 0 {
			sendSuccess(w, map[string]interface{}{"requireCaptcha": true}, whaleMessageFromRaw(apiErr.Raw, "需要图形验证码登录"))
			return
		}
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleYdsjxyPasswordUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "uk") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "ydsjxy")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("uk", whaleStringInMap(req, "uk"))
	values.Set("password", whaleStringInMap(req, "password"))
	respBytes, err := callBdlpAPI(r.Context(), runtime.Token, buildWhaleURL(runtime, "/ydsjxy/student/view/info/password", values), runtime.EnabledSource)
	if err != nil {
		var apiErr *whaleAPIError
		if errors.As(err, &apiErr) && whaleResponseCode(apiErr.Raw)&256 != 0 {
			sendSuccess(w, map[string]interface{}{"requireCaptcha": true}, whaleMessageFromRaw(apiErr.Raw, "需要完成极验"))
			return
		}
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleSdxyUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "phone") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "sdxy")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("phone", whaleStringInMap(req, "phone"))
	endpoint := "/sdxy/student/view/info/phone"
	if password := whaleStringInMap(req, "password"); password != "" {
		values.Set("password", password)
		endpoint = "/sdxy/student/view/info/password"
	}
	whaleSendGETData(w, r, "sdxy", runtime, buildWhaleURL(runtime, endpoint, values))
}

func whaleYdsjxyGetGTHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "uk") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "ydsjxy")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("uk", whaleStringInMap(req, "uk"))
	whaleSendGETData(w, r, "ydsjxy", runtime, buildWhaleURL(runtime, "/ydsjxy/student/login/gt", values))
}

func whaleYdsjxyGTAsyncPostHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "uk", "valid_uuid") {
		return
	}
	if whaleOptionalValue(req, "gt_params") == nil {
		sendParamError(w, "参数校验失败，请检查必填项", "gt_params")
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "ydsjxy")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	payload := map[string]interface{}{
		"app_id":     runtime.Item.SourceID,
		"uk":         whaleStringInMap(req, "uk"),
		"password":   whaleStringInMap(req, "password"),
		"valid_uuid": whaleStringInMap(req, "valid_uuid"),
		"gt_params":  whaleOptionalValue(req, "gt_params"),
	}
	respBytes, err := whalePostJSON(r.Context(), runtime.Token, buildWhaleURL(runtime, "/ydsjxy/student/view/info/gt/async/post", nil), payload, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "极验提交失败，请重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleYdsjxyGTAsyncResultHandler(w http.ResponseWriter, r *http.Request) {
	tid := strings.TrimSpace(r.URL.Query().Get("tid"))
	if tid == "" {
		sendParamError(w, "参数校验失败，请检查必填项", "tid")
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "ydsjxy")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("tid", tid)
	whaleSendGETData(w, r, "ydsjxy", runtime, buildWhaleURL(runtime, "/ydsjxy/student/view/info/gt/async/res", values))
}

func whaleCaptchaSendHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "phone") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("phone", whaleStringInMap(req, "phone"))
	whaleSendGETData(w, r, platformCode, runtime, buildWhaleURL(runtime, "/"+platformCode+"/student/sq/phone/sms/fetch", values))
}

func whaleKeepCaptchaSendHandler(w http.ResponseWriter, r *http.Request) {
	whaleCaptchaSendHandler(w, r, "keep")
}

func whaleCaptchaUserInfoHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "phone", "code") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("phone", whaleStringInMap(req, "phone"))
	values.Set("code", whaleStringInMap(req, "code"))
	whaleSendGETData(w, r, platformCode, runtime, buildWhaleURL(runtime, "/"+platformCode+"/student/view/info/captcha", values))
}

func whaleKeepCaptchaUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	whaleCaptchaUserInfoHandler(w, r, "keep")
}

func whaleYmtyLoginCaptchaHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "phone", "password") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "ymty")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("phone", whaleStringInMap(req, "phone"))
	values.Set("password", whaleStringInMap(req, "password"))
	whaleSendGETData(w, r, "ymty", runtime, buildWhaleURL(runtime, "/ymty/student/login/captcha", values))
}

func whaleYmtyCaptchaUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "phone", "password", "pic_code", "did") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "ymty")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	payload := map[string]string{
		"app_id":   runtime.Item.SourceID,
		"phone":    whaleStringInMap(req, "phone"),
		"password": whaleStringInMap(req, "password"),
		"pic_code": whaleStringInMap(req, "pic_code"),
		"did":      whaleStringInMap(req, "did"),
	}
	respBytes, err := whalePostJSON(r.Context(), runtime.Token, buildWhaleURL(runtime, "/ymty/student/view/info/captcha", nil), payload, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleYydUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "number") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "yyd")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("password", whaleStringInMap(req, "password"))
	values.Set("number", whaleStringInMap(req, "number"))
	values.Set("school_id", whaleStringInMap(req, "school_id"))
	whaleSendGETData(w, r, "yyd", runtime, buildWhaleURL(runtime, "/yyd/student/view/info/password", values))
}

func whaleBdlpZoneHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "student_id") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "bdlp")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("student_id", whaleStringInMap(req, "student_id"))
	whaleSendGETData(w, r, "bdlp", runtime, buildWhaleURL(runtime, "/bdlp/zone/view", values))
}

func whaleBdlpCheckRecordHandler(w http.ResponseWriter, r *http.Request) {
	whaleCheckRecordHandler(w, r, "bdlp")
}

func whaleYydCheckRecordHandler(w http.ResponseWriter, r *http.Request) {
	whaleCheckRecordHandler(w, r, "yyd")
}

func whaleCheckRecordHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "student_id") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("student_id", whaleStringInMap(req, "student_id"))
	respBytes, err := callBdlpAPI(r.Context(), runtime.Token, buildWhaleURL(runtime, "/"+platformCode+"/student/check", values), runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendSuccess(w, gjson.Get(string(respBytes), "data").Value(), whaleMessageFromRaw(string(respBytes), "提交更新成功，请稍后查看任务列表"))
}

func whaleKeepZoneHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "name") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "keep")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("name", whaleStringInMap(req, "name"))
	values.Set("can_run", strconv.FormatBool(whaleBoolInMap(req, "can_run")))
	whaleSendGETData(w, r, "keep", runtime, buildWhaleURL(runtime, "/keep/zone/view", values))
}

func whaleKeepSearchTipHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "query") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "keep")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("query", whaleStringInMap(req, "query"))
	whaleSendGETData(w, r, "keep", runtime, buildWhaleURL(runtime, "/keep/search_tip", values))
}

func whaleKeepZoneDetailHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "zone_id") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "keep")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("zone_id", whaleStringInMap(req, "zone_id"))
	whaleSendGETData(w, r, "keep", runtime, buildWhaleURL(runtime, "/keep/point/component/custom/view", values))
}

func whaleKeepZoneAddHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "name") {
		return
	}
	if whaleOptionalValue(req, "paths") == nil {
		sendParamError(w, "参数校验失败，请检查必填项", "paths")
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "keep")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	payload := map[string]interface{}{
		"app_id": runtime.Item.SourceID,
		"name":   whaleStringInMap(req, "name"),
		"remark": whaleStringInMap(req, "remark"),
		"paths":  whaleOptionalValue(req, "paths"),
	}
	respBytes, err := whalePostJSON(r.Context(), runtime.Token, buildWhaleURL(runtime, "/keep/zone/add", nil), payload, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleGdZoneHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "name") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("name", whaleStringInMap(req, "name"))
	values.Set("can_run", strconv.FormatBool(whaleBoolInMap(req, "can_run")))
	whaleSendGETData(w, r, platformCode, runtime, buildWhaleURL(runtime, "/"+platformCode+"/zone/view", values))
}

func whaleGdSearchTipHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "query") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("query", whaleStringInMap(req, "query"))
	whaleSendGETData(w, r, platformCode, runtime, buildWhaleURL(runtime, "/"+platformCode+"/search_tip", values))
}

func whaleGdZoneDetailHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "zone_id") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("zone_id", whaleStringInMap(req, "zone_id"))
	whaleSendGETData(w, r, platformCode, runtime, buildWhaleURL(runtime, "/"+platformCode+"/point/component/custom/view", values))
}

func whaleGdZoneAddHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "name") {
		return
	}
	if whaleOptionalValue(req, "paths") == nil {
		sendParamError(w, "invalid params, paths is required", "paths")
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	payload := map[string]interface{}{
		"app_id": runtime.Item.SourceID,
		"name":   whaleStringInMap(req, "name"),
		"remark": whaleStringInMap(req, "remark"),
		"paths":  whaleOptionalValue(req, "paths"),
	}
	respBytes, err := whalePostJSON(r.Context(), runtime.Token, buildWhaleURL(runtime, "/"+platformCode+"/zone/add", nil), payload, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "upstream "+platformCode+" api failed", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

func whaleYydSchoolHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "keyword") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), "yyd")
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("app_id", runtime.Item.SourceID)
	values.Set("name", whaleStringInMap(req, "keyword"))
	whaleSendGETData(w, r, "yyd", runtime, buildWhaleURL(runtime, "/yyd/school/view", values))
}

func whaleUpdateRunRuleHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	req, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	if !requireWhaleJSONFields(w, req, "student_id") {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(r.Context(), platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	respBytes, err := whalePostJSON(r.Context(), runtime.Token, buildWhaleURL(runtime, "/"+platformCode+"/student/update/run_rule", nil), map[string]string{"student_id": whaleStringInMap(req, "student_id"), "app_id": runtime.Item.SourceID}, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	respStr := string(respBytes)
	msg := whaleMessageFromRawOptional(respStr)
	data := gjson.Get(respStr, "data").Value()
	if msg == "" && (platformCode == "ymty" || platformCode == "yyd") {
		msg = "提交更新成功，请稍后重新查询该学生"
	} else if msg == "" {
		msg = "提交成功，稍后重新查询"
	}
	sendSuccess(w, data, msg)
}

func whaleEditOrderHandler(w http.ResponseWriter, r *http.Request, platformCode string) {
	ctx := r.Context()
	payload, ok := decodeWhaleJSONMap(w, r)
	if !ok {
		return
	}
	runtime, err := getWhaleUpstreamRuntime(ctx, platformCode)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	platform := getWhaleSportPlatform(platformCode)
	payload["app_id"] = runtime.Item.SourceID
	delete(payload, "agg_order_id")
	if platform.OrderIDParam != "bdlp_order_id" {
		if _, exists := payload[platform.OrderIDParam]; !exists {
			if legacy, ok := payload["bdlp_order_id"]; ok {
				payload[platform.OrderIDParam] = legacy
			}
		}
		delete(payload, "bdlp_order_id")
	}
	if _, exists := payload[platform.OrderIDParam]; exists {
		payload[platform.OrderIDParam] = whaleStringInMap(payload, platform.OrderIDParam)
	}
	var stringFields []string
	switch platformCode {
	case "keep":
		stringFields = []string{"zone_id", "max_minute", "min_minute"}
		if _, exists := payload["is_accuracy_dis"]; exists {
			payload["is_accuracy_dis"] = whaleBoolInMap(payload, "is_accuracy_dis")
		}
	case "gd", "ymty", "sdxy":
		stringFields = []string{"zone_id"}
	case "yyd":
		stringFields = []string{"run_rule_item_id"}
	case "ypsj":
		stringFields = []string{"zone_id", "run_rule_id"}
	case "xbd":
		stringFields = []string{"fence_id", "run_type"}
	}
	for _, key := range stringFields {
		if _, exists := payload[key]; exists {
			payload[key] = whaleStringInMap(payload, key)
		}
	}
	apiURL := buildWhaleURL(runtime, "/"+platformCode+"/"+platform.OrderEndpoint+"/change", nil)
	respBytes, err := whalePostJSON(ctx, runtime.Token, apiURL, payload, runtime.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, respBytes)
}

type whaleMessageResult struct {
	Data    interface{}
	Message string
}
