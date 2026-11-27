package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type rechargeOrderRecord struct {
	OutTradeNo string          `db:"out_trade_no" json:"out_trade_no"`
	Money      decimal.Decimal `db:"money" json:"money"`
	Type       string          `db:"type" json:"type"`
	Status     int             `db:"status" json:"status"`
	CreatedAt  string          `db:"created_at" json:"created_at"`
	PaidAt     string          `db:"paid_at" json:"paid_at"`
	CanRepair  bool            `json:"can_repair"`
}

func epayPaymentType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "alipay":
		return "alipay"
	case "wechat", "wxpay":
		return "wxpay"
	case "qq", "qqpay":
		return "qqpay"
	default:
		return ""
	}
}

func rechargeOrdersHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	pageNumber, pageSize, _ := getPageParams(r)
	if pageSize > 100 {
		pageSize = 100
	}
	if pageNumber > 1000000 {
		sendError(w, "页码超出范围", http.StatusBadRequest)
		return
	}
	var total int
	if err := db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM lc_study_recharge WHERE uid = ?", uid); err != nil {
		sendError(w, "查询订单记录失败", http.StatusInternalServerError)
		return
	}
	orders := make([]rechargeOrderRecord, 0)
	err := db.SelectContext(r.Context(), &orders, `SELECT out_trade_no, money, type, status,
		DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s') AS created_at,
		COALESCE(DATE_FORMAT(paid_at, '%Y-%m-%d %H:%i:%s'), '') AS paid_at
		FROM lc_study_recharge WHERE uid = ? ORDER BY id DESC LIMIT ? OFFSET ?`, uid, pageSize, (pageNumber-1)*pageSize)
	if err != nil {
		sendError(w, "查询订单记录失败", http.StatusInternalServerError)
		return
	}
	for i := range orders {
		order := &orders[i]
		if order.Status == 0 && strings.EqualFold(order.Type, "usdt") && isBuiltinUSDTOrderExpired(order.CreatedAt, time.Now()) {
			order.Status = 2
		}
		order.CanRepair = order.Status == 0 && order.PaidAt == "" && epayPaymentType(order.Type) != ""
	}
	w.Header().Set("Cache-Control", "no-store")
	sendSuccess(w, map[string]interface{}{"records": orders, "total": total}, "查询成功")
}

type epayOrderResult struct {
	Code       json.Number     `json:"code"`
	Msg        string          `json:"msg"`
	Status     json.Number     `json:"status"`
	PID        json.Number     `json:"pid"`
	OutTradeNo string          `json:"out_trade_no"`
	TradeNo    string          `json:"trade_no"`
	Type       string          `json:"type"`
	Money      decimal.Decimal `json:"money"`
	EndTime    string          `json:"endtime"`
}

var (
	errEpayQueryFailed   = errors.New("支付平台查单失败，请稍后重试")
	errEpayOrderNotFound = errors.New("支付平台未找到该订单，请确认已发起支付，或联系管理员核对支付配置")
	errEpayOrderUnpaid   = errors.New("支付平台尚未确认付款，请支付成功后再补单")
	errEpayOrderMismatch = errors.New("支付平台订单信息校验失败，请联系管理员")
	errEpayHTTPSRequired = errors.New("易支付查单地址必须配置为有效的 HTTPS 地址")
	epayOrderQueryClient = &http.Client{
		// The query URL contains the merchant secret. Do not use request logging or redirects.
		Transport: globalHTTPTransport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
)

// Log only metadata: the request URL and upstream body may contain the merchant key.
func logEpayQueryFailure(ctx context.Context, stage, outTradeNo string, startedAt time.Time, resp *http.Response, cause error) {
	status, contentType := 0, ""
	if resp != nil {
		status = resp.StatusCode
		contentType = resp.Header.Get("Content-Type")
	}
	var urlErr *url.Error
	if errors.As(cause, &urlErr) {
		cause = urlErr.Err
	}
	var networkErr net.Error
	timedOut := errors.As(cause, &networkErr) && networkErr.Timeout()
	detail := fmt.Sprintf("stage=%s out_trade_no=%q upstream_status=%d content_type=%q duration=%s error_type=%T timeout=%t",
		stage, outTradeNo, status, contentType, time.Since(startedAt), cause, timedOut)
	logUpstreamFailure(ctx, "epay.query", errors.New(detail), "")
}

func queryEpayOrder(ctx context.Context, cfg *EpayConfig, outTradeNo string) (*epayOrderResult, error) {
	startedAt := time.Now()
	u, err := url.Parse(strings.TrimSpace(cfg.API))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		logEpayQueryFailure(ctx, "config", outTradeNo, startedAt, nil, err)
		return nil, errEpayHTTPSRequired
	}
	u.Path = strings.TrimRight(u.Path, "/")
	switch strings.ToLower(path.Base(u.Path)) {
	case "submit.php", "mapi.php", "api.php":
		u.Path = path.Dir(u.Path)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api.php"
	u.RawPath = ""
	u.RawQuery = url.Values{
		"act":          {"order"},
		"pid":          {cfg.PID},
		"key":          {cfg.Key},
		"out_trade_no": {outTradeNo},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		logEpayQueryFailure(ctx, "request", outTradeNo, startedAt, nil, err)
		return nil, errEpayQueryFailed
	}
	resp, err := epayOrderQueryClient.Do(req)
	if err != nil {
		logEpayQueryFailure(ctx, "transport", outTradeNo, startedAt, resp, err)
		return nil, &upstreamMessageError{cause: errEpayQueryFailed, diagnostic: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		observeUpstreamResponse(ctx, "epay.query", resp.StatusCode, string(body))
		failure := &upstreamMessageError{cause: errEpayQueryFailed, raw: string(body), diagnostic: readErr}
		logEpayQueryFailure(ctx, "http_status", outTradeNo, startedAt, resp, readErr)
		return nil, failure
	}
	const maxResponseBytes = 64 << 10
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		logEpayQueryFailure(ctx, "read_body", outTradeNo, startedAt, resp, err)
		return nil, errEpayQueryFailed
	}
	if len(body) > maxResponseBytes {
		logEpayQueryFailure(ctx, "body_size", outTradeNo, startedAt, resp, nil)
		return nil, errEpayQueryFailed
	}
	observeUpstreamResponse(ctx, "epay.query", resp.StatusCode, string(body))
	var result epayOrderResult
	if err := json.Unmarshal(body, &result); err != nil {
		logEpayQueryFailure(ctx, "decode", outTradeNo, startedAt, resp, err)
		return nil, errEpayQueryFailed
	}
	return &result, nil
}

func validateEpayOrder(result *epayOrderResult, cfg *EpayConfig, order rechargePayment) (time.Time, error) {
	code, codeErr := result.Code.Int64()
	if codeErr != nil || code != 1 {
		if codeErr == nil && code == -1 && strings.TrimSpace(result.Msg) == "订单号不存在" {
			return time.Time{}, errEpayOrderNotFound
		}
		return time.Time{}, errEpayQueryFailed
	}
	pid, pidErr := result.PID.Int64()
	expectedPID, expectedPIDErr := strconv.ParseInt(cfg.PID, 10, 64)
	if pidErr != nil || expectedPIDErr != nil || pid <= 0 || pid != expectedPID ||
		result.OutTradeNo != order.OutTradeNo || epayPaymentType(order.Type) == "" ||
		result.Type != epayPaymentType(order.Type) || strings.TrimSpace(result.TradeNo) == "" ||
		result.Money.LessThanOrEqual(decimal.Zero) || !result.Money.Equal(order.Money) {
		return time.Time{}, errEpayOrderMismatch
	}
	status, statusErr := result.Status.Int64()
	if statusErr != nil || (status != 0 && status != 1) {
		return time.Time{}, errEpayOrderMismatch
	}
	if status == 0 {
		return time.Time{}, errEpayOrderUnpaid
	}
	paidAt, err := time.ParseInLocation("2006-01-02 15:04:05", result.EndTime, time.Local)
	if err != nil || paidAt.IsZero() || paidAt.After(time.Now().Add(5*time.Minute)) {
		return time.Time{}, errEpayOrderMismatch
	}
	return paidAt, nil
}

func rechargeRepairHandler(w http.ResponseWriter, r *http.Request) {
	var req ManualRechargeReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		sendError(w, "参数错误", http.StatusBadRequest)
		return
	}
	req.OutTradeNo = strings.TrimSpace(req.OutTradeNo)
	if err := validate.Struct(&req); err != nil {
		sendError(w, "请输入有效的订单号", http.StatusBadRequest)
		return
	}
	uid := mustGetUID(r)
	var order struct {
		Money  decimal.Decimal `db:"money"`
		Type   string          `db:"type"`
		Status int             `db:"status"`
		PaidAt sql.NullString  `db:"paid_at"`
	}
	err := db.GetContext(r.Context(), &order, "SELECT money, type, status, paid_at FROM lc_study_recharge WHERE out_trade_no = ? AND uid = ? LIMIT 1", req.OutTradeNo, uid)
	if errors.Is(err, sql.ErrNoRows) {
		sendError(w, "订单不存在", http.StatusNotFound)
		return
	}
	if err != nil {
		sendError(w, "查询订单失败", http.StatusInternalServerError)
		return
	}
	if epayPaymentType(order.Type) == "" {
		sendError(w, "该支付类型不支持补单，USDT 订单不能补单", http.StatusBadRequest)
		return
	}
	if order.Status == 1 {
		sendSuccess(w, map[string]bool{"paid": true}, "订单已到账，无需重复补单")
		return
	}
	if order.Status != 0 || (order.PaidAt.Valid && order.PaidAt.String != "") {
		sendError(w, "当前订单状态不支持补单", http.StatusConflict)
		return
	}
	cfg, err := loadEffectiveRechargeConfig(r.Context(), uid)
	if err != nil {
		sendError(w, "获取支付配置失败", http.StatusInternalServerError)
		return
	}
	epayCfg, err := cfg.epayConfig()
	if err != nil {
		sendError(w, "易支付未正确配置，请联系管理员", http.StatusInternalServerError)
		return
	}
	// Query the gateway before acquiring database locks; the transaction rechecks the order.
	result, err := queryEpayOrder(r.Context(), epayCfg, req.OutTradeNo)
	if err != nil {
		sendUpstreamError(w, err, "支付平台查单失败，请稍后重试", http.StatusBadGateway)
		return
	}
	payment := rechargePayment{OutTradeNo: req.OutTradeNo, UID: uid, Type: order.Type, Money: order.Money}
	payment.PaidAt, err = validateEpayOrder(result, epayCfg, payment)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errEpayOrderUnpaid) || errors.Is(err, errEpayOrderNotFound) {
			status = http.StatusConflict
		}
		displayErr := err
		if code, codeErr := result.Code.Int64(); codeErr != nil || code != 1 {
			displayErr = &upstreamMessageError{cause: err, raw: epayMessageRaw(result.Msg)}
		}
		sendUpstreamError(w, displayErr, "支付平台查单失败，请稍后重试", status)
		return
	}
	payment.TradeNo = result.TradeNo
	if _, err := settleRechargePaid(r.Context(), payment); err != nil {
		if errors.Is(err, errAgentRechargeParentBalanceInsufficient) {
			sendError(w, "上级余额不足，充值暂未到账，请联系上级后重试", http.StatusPaymentRequired)
			return
		}
		sendError(w, "补单暂未完成，请刷新订单状态后重试", http.StatusInternalServerError)
		return
	}
	sendSuccess(w, map[string]bool{"paid": true}, firstNonEmpty(result.Msg, "支付已确认，订单已到账"))
}

func epayMessageRaw(message string) string {
	raw, _ := json.Marshal(map[string]string{"msg": message})
	return string(raw)
}
