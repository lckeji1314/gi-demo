package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

type jzPHPContextKey struct{}

func registerJuziDockEndpoints(router chi.Router) {
	handler := jzRequestDeadline(jzPHPAuthMiddleware(http.HandlerFunc(jzPHPHandler)))
	router.Post("/api.php", handler.ServeHTTP)
}

// Only this adapter uses the official four-decimal confirmation contract.
func jzMoneyScale(ctx context.Context) int32 {
	if enabled, _ := ctx.Value(jzPHPContextKey{}).(bool); enabled {
		return 4
	}
	return int32(GetPriceScale(ctx))
}

func jzPHPWrite(w http.ResponseWriter, success bool, code int, message string, data any) {
	w.Header().Set("Cache-Control", "no-store")
	message = (&jzClient{}).safeMessage(gjson.Parse(strconv.Quote(message)), "操作暂未完成，请核对原请求")
	response := map[string]any{"success": success, "code": code, "message": message}
	if data != nil {
		response["data"] = data
	}
	writeJSON(w, http.StatusOK, response)
}

func jzPHPError(w http.ResponseWriter, message string, code int) {
	jzPHPWrite(w, false, code, message, nil)
}

func jzPHPInput(r *http.Request) (map[string]any, map[string]any, error) {
	envelope, err := thunderPHPInput(r)
	if err != nil {
		return nil, nil, fmt.Errorf("请求参数格式错误")
	}
	payload := map[string]any{}
	var raw []byte
	switch value := envelope["payload"].(type) {
	case nil:
		raw = []byte("{}")
	case string:
		raw = []byte(value)
	case map[string]any:
		raw, err = json.Marshal(value)
	default:
		err = fmt.Errorf("请求内容须为JSON对象")
	}
	if err != nil || len(raw) > 12000 {
		return nil, nil, fmt.Errorf("请求内容格式错误或超出范围")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&payload) != nil || payload == nil {
		return nil, nil, fmt.Errorf("请求内容须为JSON对象")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return nil, nil, fmt.Errorf("请求内容格式错误")
	}
	// Authentication and dispatch are always taken from the outer envelope.
	for _, key := range []string{"uid", "key", "login_uid", "login_key", "act", "admin", "token", "quoteToken"} {
		delete(payload, key)
	}
	envelope["payload"] = payload
	return envelope, payload, nil
}

func jzPHPAuthMiddleware(next http.Handler) http.Handler {
	auth := apiKeyAuthMiddlewareWithError(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var active int
		if err := db.GetContext(r.Context(), &active, "SELECT COALESCE(active,1) FROM lc_study_user WHERE uid=?", mustGetUID(r)); err != nil {
			jzPHPError(w, "账号状态读取失败", 503)
			return
		}
		if active != 1 {
			jzPHPError(w, "账号已停用", 403)
			return
		}
		next.ServeHTTP(w, r)
	}), jzPHPError)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jzPHPError(w, "该操作仅支持POST请求", 405)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		input, _, err := jzPHPInput(r)
		if err != nil {
			jzPHPError(w, err.Error(), 400)
			return
		}
		input["uid"], input["key"] = copPHPString(input["login_uid"]), copPHPString(input["login_key"])
		auth.ServeHTTP(w, thunderPHPRequest(r, input))
	})
}

func jzPHPCall(r *http.Request, handler http.HandlerFunc, input any, query url.Values) gjson.Result {
	request := thunderPHPRequest(r, input)
	copiedURL := *r.URL
	request.URL = &copiedURL
	request.URL.RawQuery = query.Encode()
	buffer := &copPHPBufferedResponse{header: make(http.Header)}
	handler(buffer, request)
	return gjson.ParseBytes(buffer.body.Bytes())
}

func jzPHPRelay(w http.ResponseWriter, result gjson.Result) {
	if !result.Get("success").Bool() {
		jzPHPError(w, firstNonEmpty(result.Get("message").String(), "操作失败"), max(400, int(result.Get("code").Int())))
		return
	}
	var data any = map[string]any{}
	if result.Get("data").Exists() {
		data = json.RawMessage(result.Get("data").Raw)
	}
	jzPHPWrite(w, true, 200, firstNonEmpty(result.Get("message").String(), "操作成功"), data)
}

var jzPHPRequestPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
var jzPHPAmountPattern = regexp.MustCompile(`^[0-9]{1,8}(?:\.[0-9]{1,4})?$`)

func jzPHPRequestID(input map[string]any) (string, error) {
	id := copPHPString(input["requestId"])
	if !jzPHPRequestPattern.MatchString(id) {
		return "", fmt.Errorf("请求编号须为32位小写十六进制字符")
	}
	return id, nil
}

func jzPHPConfirmAmount(input map[string]any, amount string) error {
	text := copPHPString(input["quotedAmount"])
	confirmed, err := decimal.NewFromString(text)
	current, currentErr := decimal.NewFromString(amount)
	if !jzPHPAmountPattern.MatchString(text) || err != nil || currentErr != nil || !confirmed.IsPositive() || !current.Equal(current.Round(4)) || !confirmed.Equal(current) {
		return fmt.Errorf("价格已变化，请重新确认金额")
	}
	return nil
}

func jzPHPInteger(value any, maximum int64) (int64, error) {
	text := copPHPString(value)
	if text == "" || strings.Trim(text, "0123456789") != "" {
		return 0, fmt.Errorf("编号或次数格式不正确")
	}
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || number < 1 || number > maximum {
		return 0, fmt.Errorf("编号或次数超出范围")
	}
	return number, nil
}

func jzPHPForm(input map[string]any) (jzForm, error) {
	values := make(map[string]any, len(input))
	for key, value := range input {
		values[key] = value
	}
	for _, key := range []string{"sportNum", "runWeekTimes"} {
		if _, exists := values[key]; !exists {
			continue
		}
		text := copPHPString(values[key])
		number, err := strconv.Atoi(text)
		if err != nil || strings.Trim(text, "0123456789") != "" {
			return jzForm{}, fmt.Errorf("次数格式不正确")
		}
		values[key] = number
	}
	for _, key := range []string{"norunWeekDay", "runWeekDay"} {
		if list, ok := values[key].([]any); ok {
			days := make([]string, len(list))
			for i, value := range list {
				days[i] = copPHPString(value)
			}
			values[key] = days
		}
	}
	if list, ok := values["speedRange"].([]any); ok {
		speeds := make([]int, len(list))
		for i, value := range list {
			number, err := jzPHPInteger(value, 20)
			if err != nil {
				return jzForm{}, fmt.Errorf("配速范围不正确")
			}
			speeds[i] = int(number)
		}
		values["speedRange"] = speeds
	}
	body, err := json.Marshal(values)
	var form jzForm
	if err != nil || json.Unmarshal(body, &form) != nil {
		return form, fmt.Errorf("订单资料格式不正确")
	}
	jzNormalizeForm(&form)
	return form, nil
}

func jzPHPGetOrder(ctx context.Context, uid int64, input map[string]any) (jzOrderRow, error) {
	id, err := jzPHPInteger(input["id"], 2147483647)
	if err != nil {
		return jzOrderRow{}, err
	}
	row, err := jzGetOrder(ctx, id, uid)
	if err == nil && row.Service != copPHPString(input["service"]) {
		err = fmt.Errorf("订单不存在或无权访问")
	}
	return row, err
}

func jzPHPOrderData(row jzOrderRow) (map[string]any, error) {
	detail := gjson.Parse(row.Detail)
	if !detail.IsObject() {
		return nil, fmt.Errorf("订单详情读取失败")
	}
	status := row.Status
	todayStatus := row.TodayStatus
	if status == "上游已退款" {
		status = "已退款"
		todayStatus = "上游已退款，本站结算待核对"
	}
	data := map[string]any{"id": row.ID, "service": row.Service, "school": row.School, "account": row.User, "quantity": row.Quantity, "finished": row.Finished, "status": status, "todayStatus": todayStatus, "detail": jzSafeDetail(&jzClient{}, detail)}
	if status == "已退款" {
		data["refundSettled"] = row.Status == "已退款"
		if row.Status == "上游已退款" {
			data["refundWarning"] = "上游已退款，本站尚未完成余额结算，请稍后刷新核对"
		}
	}
	return data, nil
}

func jzPHPHandler(w http.ResponseWriter, r *http.Request) {
	if dock, _ := r.Context().Value(apiDockRequestContextKey{}).(bool); !dock || mustGetUID(r) < 1 {
		jzPHPError(w, "请先通过UID/KEY对接鉴权", 401)
		return
	}
	if r.Method != http.MethodPost {
		jzPHPError(w, "该操作仅支持POST请求", 405)
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), jzPHPContextKey{}, true))
	envelope, input, err := jzPHPInput(r)
	if err != nil {
		jzPHPError(w, err.Error(), 400)
		return
	}
	service := firstNonEmpty(copPHPString(input["service"]), "ttts")
	if jzServiceName(service) == "" {
		jzPHPError(w, "请选择支持的橘子运动项目", 400)
		return
	}
	input["service"] = service
	action := copPHPString(envelope["act"])
	switch action {
	case "info", "schools":
		query := url.Values{"service": {service}, "query": {copPHPString(input["query"])}, "region": {copPHPString(input["region"])}}
		handler := jzInfoHandler
		if action == "schools" {
			handler = jzSchoolsHandler
		}
		result := jzPHPCall(r, handler, input, query)
		if action == "info" && result.Get("success").Bool() {
			var data map[string]any
			if json.Unmarshal([]byte(result.Get("data").Raw), &data) != nil {
				jzPHPError(w, "项目配置返回异常", 500)
				return
			}
			unit, _, err := jzQuoteUnit(r.Context(), mustGetUID(r), service)
			if err != nil {
				data["unitPrice"], data["canOrder"] = nil, false
			} else {
				data["unitPrice"] = unit.StringFixed(4)
			}
			jzPHPWrite(w, true, 200, "获取成功", data)
			return
		}
		jzPHPRelay(w, result)
	case "drill":
		result := jzPHPCall(r, jzDrillHandler, input, url.Values{"service": {service}})
		if !result.Get("success").Bool() {
			jzPHPRelay(w, result)
			return
		}
		if !result.Get("data").IsArray() {
			jzPHPError(w, "作业清单返回异常", 502)
			return
		}
		jzPHPWrite(w, true, 200, "获取成功", map[string]any{"data": json.RawMessage(result.Get("data").Raw)})
	case "refund_receipt":
		jzPHPRefundReceipt(w, r, input)
	case "quote":
		jzPHPQuote(w, r, input)
	case "order", "renew", "refund":
		jzPHPMutate(w, r, action, input)
	case "operation", "recover":
		jzPHPOperation(w, r, action, input)
	case "sync", "pass", "status", "facerecord":
		jzPHPExisting(w, r, action, input)
	case "sync_many":
		jzPHPSyncMany(w, r, input)
	case "list":
		jzPHPList(w, r, input)
	default:
		jzPHPError(w, "不支持的操作类型", 400)
	}
}

func jzPHPQuote(w http.ResponseWriter, r *http.Request, input map[string]any) {
	uid := mustGetUID(r)
	kind := firstNonEmpty(copPHPString(input["kind"]), "order")
	var row jzOrderRow
	var form jzForm
	var count int64
	var err error
	if kind == "renew" {
		row, err = jzPHPGetOrder(r.Context(), uid, input)
		if err == nil {
			err = jzRequireOwner(row, uid)
		}
		if err == nil {
			count, err = jzPHPInteger(input["addTimes"], 800)
		}
	} else if kind == "order" {
		form, err = jzPHPForm(input)
		if err == nil {
			err = jzValidateForm(form)
		}
	} else {
		err = fmt.Errorf("不支持的报价类型")
	}
	if err != nil {
		jzPHPError(w, err.Error(), 400)
		return
	}
	c, err := jzNewClient(r.Context())
	if err != nil {
		jzPHPError(w, err.Error(), 400)
		return
	}
	var quote jzQuote
	if kind == "renew" {
		if row.SourceID != c.sourceID {
			jzPHPError(w, "原订单货源不可用", 400)
			return
		}
		quote, err = jzRenewQuote(r.Context(), c, row, int(count))
	} else {
		quote, err = jzOrderQuote(r.Context(), c, uid, form)
	}
	if err != nil {
		jzPHPError(w, err.Error(), 400)
		return
	}
	jzPHPWrite(w, true, 200, "报价成功", map[string]any{"amount": quote.Amount, "backfill": quote.Backfill})
}

func jzPHPOperationData(op jzOperation, row jzOrderRow) (map[string]any, error) {
	data := map[string]any{"id": row.ID, "requestId": op.RequestID, "operationState": op.State, "operationKind": op.Kind}
	if op.State != "success" {
		return data, nil
	}
	var receipt jzAcceptedReceipt
	if json.Unmarshal([]byte(op.Receipt), &receipt) != nil || receipt.OrderID != row.YID || row.UID != op.UID || row.ID != op.OrderID {
		return nil, fmt.Errorf("原请求回执待核对")
	}
	public := map[string]any{"id": row.ID, "orderId": row.ID, "service": row.Service, "school": row.School, "account": row.User, "quantity": op.Quantity}
	switch op.Kind {
	case "order":
		if receipt.Quantity != op.Quantity {
			return nil, fmt.Errorf("原下单次数待核对")
		}
	case "renew":
		if receipt.Quantity != op.Quantity || receipt.AfterQuantity != op.BeforeQuantity+op.Quantity {
			return nil, fmt.Errorf("原续费次数待核对")
		}
		public["afterQuantity"] = receipt.AfterQuantity
	case "refund":
		if row.Quantity < 1 || row.Quantity > 100000 || row.Finished < 0 || row.Finished > row.Quantity || op.BeforeQuantity != row.Quantity || receipt.RefundedTimes < 0 || receipt.RefundedTimes > row.Quantity-row.Finished || row.Status != "已退款" || row.RefundAmount.IsNegative() {
			return nil, fmt.Errorf("原退款回执待核对")
		}
		public["quantity"] = op.BeforeQuantity
		public["totalQuantity"], public["finished"] = row.Quantity, row.Finished
		public["refundedTimes"], public["refundedAmount"] = receipt.RefundedTimes, row.RefundAmount.String()
	default:
		return nil, fmt.Errorf("原请求类型无效")
	}
	data["receipt"] = public
	return data, nil
}

// This endpoint exposes a durable local settlement only. It does not contact
// the supplier or resume any pending mutation, even when a refund is known there.
func jzPHPRefundReceipt(w http.ResponseWriter, r *http.Request, input map[string]any) {
	row, err := jzPHPGetOrder(r.Context(), mustGetUID(r), input)
	if err != nil {
		jzPHPError(w, err.Error(), 404)
		return
	}
	unconfirmed := func(message string) {
		jzPHPWrite(w, false, 409, message, map[string]any{"id": row.ID, "operationState": "unknown", "operationKind": "refund"})
	}
	if row.State != "confirmed" || row.Status != "已退款" {
		unconfirmed("本站退款尚未结算，请稍后刷新核对；不会重复申请退款")
		return
	}
	var operations []jzOperation
	if err = db.SelectContext(r.Context(), &operations, "SELECT * FROM xl_study_jz_operation WHERE order_id=? AND uid=? AND kind='refund' AND state='success' ORDER BY id DESC LIMIT 2", row.ID, row.UID); err != nil {
		unconfirmed("退款结算回执暂时无法读取，请稍后重试")
		return
	}
	if len(operations) != 1 {
		unconfirmed("退款结算回执需核对，请稍后重试")
		return
	}
	op := operations[0]
	data, err := jzPHPOperationData(op, row)
	if err != nil || op.Kind != "refund" || op.State != "success" {
		unconfirmed("退款结算回执需核对，请稍后重试")
		return
	}
	// Browser requests may use UUIDs; the PHP contract requires a stable 32-hex ID.
	if !jzPHPRequestPattern.MatchString(op.RequestID) {
		data["requestId"] = jzDigest([]any{"refund-receipt", row.UID, row.ID, op.ID, op.RequestID})[:32]
	}
	jzPHPWrite(w, true, 200, "退款已结算", data)
}

func jzPHPReturnOperation(w http.ResponseWriter, op jzOperation, row jzOrderRow, lookup bool) {
	data, err := jzPHPOperationData(op, row)
	if err != nil {
		jzPHPWrite(w, false, 409, err.Error(), map[string]any{"id": row.ID, "requestId": op.RequestID, "operationState": "unknown", "operationKind": op.Kind})
		return
	}
	message := jzOperationMessage(op)
	if op.State == "rejected" {
		message = firstNonEmpty(op.Message, message)
	}
	success := lookup || op.State == "success"
	code := 200
	if !success {
		code = 409
	}
	jzPHPWrite(w, success, code, message, data)
}

func jzPHPOperation(w http.ResponseWriter, r *http.Request, action string, input map[string]any) {
	requestID, err := jzPHPRequestID(input)
	if err != nil {
		jzPHPError(w, err.Error(), 400)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 150*time.Second)
	defer cancel()
	op, found, err := jzFindOperation(ctx, mustGetUID(r), requestID)
	if err != nil {
		jzPHPError(w, err.Error(), 500)
		return
	}
	if !found {
		data := map[string]any{"requestId": requestID, "operationState": "not_found", "operationKind": nil}
		if action == "operation" {
			jzPHPWrite(w, true, 200, "原请求不存在", data)
		} else {
			jzPHPWrite(w, false, 404, "原请求不存在", data)
		}
		return
	}
	row, err := jzGetOrder(ctx, op.OrderID, mustGetUID(r))
	if err != nil || row.Service != copPHPString(input["service"]) {
		jzPHPError(w, "原请求不存在或无权访问", 404)
		return
	}
	if action == "recover" && op.State != "success" && op.State != "rejected" {
		c, e := jzNewClient(ctx)
		if e != nil || c.sourceID != row.SourceID {
			jzPHPWrite(w, false, 409, "原订单货源不可用，请恢复原货源后核对", map[string]any{"id": row.ID, "requestId": requestID, "operationState": op.State, "operationKind": op.Kind})
			return
		}
		unlock, e := jzAccountLock(ctx, c.sourceID, row.Service, row.School, row.User)
		if e != nil {
			jzPHPWrite(w, false, 409, e.Error(), map[string]any{"id": row.ID, "requestId": requestID, "operationState": op.State, "operationKind": op.Kind})
			return
		}
		defer unlock()
		// Read under the account lock: another recover may already have settled.
		op, err = jzReadOperation(ctx, op.ID)
		if err == nil {
			row, err = jzRunOperation(ctx, c, op)
		}
		if err != nil {
			jzPHPWrite(w, false, 409, err.Error(), map[string]any{"id": row.ID, "requestId": requestID, "operationState": "unknown", "operationKind": op.Kind})
			return
		}
		op, err = jzReadOperation(ctx, op.ID)
		if err != nil {
			jzPHPWrite(w, false, 409, "请求回执待核对", map[string]any{"id": row.ID, "requestId": requestID, "operationState": "unknown"})
			return
		}
	}
	jzPHPReturnOperation(w, op, row, action == "operation")
}

func jzPHPMutate(w http.ResponseWriter, r *http.Request, kind string, input map[string]any) {
	requestID, err := jzPHPRequestID(input)
	if err != nil {
		jzPHPError(w, err.Error(), 400)
		return
	}
	uid := mustGetUID(r)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 150*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	unlock, err := xtLock(ctx, "juzi:dock:"+jzDigest([]any{uid, requestID})[:48])
	if err != nil {
		jzPHPWrite(w, false, 409, "原请求处理中，请稍后核对原请求", map[string]any{"requestId": requestID, "operationState": "unknown", "operationKind": kind})
		return
	}
	defer unlock()
	var form jzForm
	var row jzOrderRow
	var count int64
	var hash string
	if kind == "order" {
		form, err = jzPHPForm(input)
		hash = jzDigest(form)
	} else {
		row, err = jzPHPGetOrder(r.Context(), uid, input)
		if err == nil && kind == "renew" {
			count, err = jzPHPInteger(input["addTimes"], 800)
		}
		hash = jzDigest([]any{kind, jzRenewIntent{row.ID, int(count)}})
	}
	if err != nil {
		jzPHPWrite(w, false, 400, err.Error(), map[string]any{"requestId": requestID, "operationState": "unknown", "operationKind": kind})
		return
	}
	old, exists, err := jzFindOperation(r.Context(), uid, requestID)
	if err != nil {
		jzPHPWrite(w, false, 409, err.Error(), map[string]any{"requestId": requestID, "operationState": "unknown", "operationKind": kind})
		return
	}
	if exists {
		if old.Kind != kind || old.PayloadHash != hash || kind != "order" && old.OrderID != row.ID {
			jzPHPWrite(w, false, 409, "请求编号已用于其他内容，请核对原请求", map[string]any{"requestId": requestID, "operationState": "unknown", "operationKind": old.Kind})
			return
		}
		if kind == "order" {
			row, err = jzGetOrder(r.Context(), old.OrderID, uid)
		}
		if err != nil {
			jzPHPWrite(w, false, 409, "原订单回执待核对", map[string]any{"requestId": requestID, "operationState": "unknown", "operationKind": kind})
			return
		}
		jzPHPReturnOperation(w, old, row, false)
		return
	}
	if kind == "order" {
		err = jzValidateForm(form)
	} else {
		err = jzRequireOwner(row, uid)
	}
	if err != nil {
		jzPHPWrite(w, false, 400, err.Error(), map[string]any{"requestId": requestID, "operationState": "not_submitted", "operationKind": kind})
		return
	}
	c, err := jzNewClient(r.Context())
	if err != nil || kind != "order" && c.sourceID != row.SourceID {
		jzPHPWrite(w, false, 400, "原订单货源不可用或橘子接口未配置", map[string]any{"requestId": requestID, "operationState": "not_submitted", "operationKind": kind})
		return
	}
	var quote jzQuote
	if kind == "order" {
		quote, err = jzOrderQuote(r.Context(), c, uid, form)
	} else if kind == "renew" {
		quote, err = jzRenewQuote(r.Context(), c, row, int(count))
	}
	if err == nil && kind != "refund" {
		err = jzPHPConfirmAmount(input, quote.Amount)
	}
	if err != nil {
		jzPHPWrite(w, false, 400, err.Error(), map[string]any{"requestId": requestID, "operationState": "not_submitted", "operationKind": kind})
		return
	}
	var result gjson.Result
	if kind == "order" {
		result = jzPHPCall(r, jzAddHandler, jzAddRequest{jzForm: form, RequestID: requestID, QuoteToken: quote.QuoteToken}, nil)
	} else {
		handler := jzRefundHandler
		if kind == "renew" {
			handler = jzRenewHandler
		}
		result = jzPHPCall(r, handler, jzMutationRequest{ID: row.ID, RequestID: requestID, AddTimes: int(count), QuoteToken: quote.QuoteToken}, nil)
	}
	readCtx, readCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer readCancel()
	op, exists, err := jzFindOperation(readCtx, uid, requestID)
	if err == nil && exists {
		row, err = jzGetOrder(readCtx, op.OrderID, uid)
		if err == nil {
			jzPHPReturnOperation(w, op, row, false)
			return
		}
	}
	state := "unknown"
	if err == nil && !exists && result.Get("data.operation_state").String() == "not_submitted" {
		state = "not_submitted"
	}
	if err == nil && !exists && result.Get("success").Bool() && result.Get("message").String() == "原订单已记录" && result.Get("data.message").String() == "相同订单已提交，请查看原订单" {
		// The browser's recent-identical-order guard did not create this request.
		jzPHPWrite(w, false, 409, "相同订单近期已提交，请核对原订单后再操作", map[string]any{"requestId": requestID, "operationState": "not_submitted", "operationKind": kind})
		return
	}
	jzPHPWrite(w, false, 409, firstNonEmpty(result.Get("message").String(), "请求回执待核对，请恢复原请求"), map[string]any{"requestId": requestID, "operationState": state, "operationKind": kind})
}

func jzPHPExisting(w http.ResponseWriter, r *http.Request, action string, input map[string]any) {
	row, err := jzPHPGetOrder(r.Context(), mustGetUID(r), input)
	if err != nil {
		jzPHPError(w, err.Error(), 404)
		return
	}
	if action == "pass" || action == "status" {
		handler := jzPasswordHandler
		value := map[string]any{"id": row.ID, "pass": input["pass"]}
		if action == "status" {
			handler = jzStatusHandler
			value = map[string]any{"id": row.ID, "status": input["status"]}
		}
		result := jzPHPCall(r, handler, value, nil)
		if !result.Get("success").Bool() {
			jzPHPRelay(w, result)
		} else {
			jzPHPWrite(w, true, 200, "更新成功，请刷新查看", map[string]any{})
		}
		return
	}
	c, err := jzNewClient(r.Context())
	if err != nil || row.SourceID != c.sourceID {
		jzPHPError(w, "原订单货源不可用", 400)
		return
	}
	if action == "facerecord" {
		if row.Service != "hqt" || row.School != "西南林业大学" || row.YID < 1 {
			jzPHPError(w, "当前订单不支持刷脸记录查询", 400)
			return
		}
		response, err := c.call(r.Context(), row.Service, action, map[string]any{"id": row.YID})
		if _, err = jzChecked(c, response, err); err != nil {
			jzPHPError(w, err.Error(), 400)
			return
		}
		if !response.Get("data").IsArray() {
			jzPHPError(w, "刷脸记录返回异常", 400)
			return
		}
		list := []map[string]string{}
		for i, item := range response.Get("data").Array() {
			if i >= 1000 {
				break
			}
			list = append(list, map[string]string{"atttime": c.safeMessage(item.Get("atttime"), ""), "machinesn": c.safeMessage(item.Get("machinesn"), "")})
		}
		jzPHPWrite(w, true, 200, "获取成功", map[string]any{"data": list})
		return
	}
	row, err = jzSync(r.Context(), c, row)
	if err != nil {
		jzPHPError(w, err.Error(), 409)
		return
	}
	if row.State != "confirmed" {
		jzPHPError(w, "原下单请求尚未成功，请先核对原请求", 409)
		return
	}
	data, err := jzPHPOrderData(row)
	if err != nil {
		jzPHPError(w, err.Error(), 500)
		return
	}
	jzPHPWrite(w, true, 200, "同步成功", map[string]any{"data": data})
}

func jzPHPSyncMany(w http.ResponseWriter, r *http.Request, input map[string]any) {
	ids, ok := input["ids"].([]any)
	if !ok || len(ids) < 1 || len(ids) > 40 {
		jzPHPError(w, "每次同步须提供1至40个订单编号", 400)
		return
	}
	rows := make([]jzOrderRow, 0, len(ids))
	seen := map[int64]bool{}
	for _, value := range ids {
		row, err := jzPHPGetOrder(r.Context(), mustGetUID(r), map[string]any{"service": input["service"], "id": value})
		if err != nil || seen[row.ID] {
			jzPHPError(w, "订单不存在、重复或无权访问", 404)
			return
		}
		seen[row.ID] = true
		rows = append(rows, row)
	}
	c, err := jzNewClient(r.Context())
	if err != nil {
		jzPHPError(w, err.Error(), 400)
		return
	}
	for _, row := range rows {
		if row.SourceID != c.sourceID || row.State != "confirmed" {
			jzPHPError(w, "部分订单货源或原下单请求待核对", 409)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 150*time.Second)
	defer cancel()
	data := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		updated, err := jzSync(ctx, c, row)
		if err != nil {
			jzPHPError(w, err.Error(), 409)
			return
		}
		item, err := jzPHPOrderData(updated)
		if err != nil {
			jzPHPError(w, err.Error(), 500)
			return
		}
		data = append(data, item)
	}
	jzPHPWrite(w, true, 200, "同步成功", map[string]any{"data": data})
}

func jzPHPList(w http.ResponseWriter, r *http.Request, input map[string]any) {
	page := int64(1)
	var err error
	if input["page"] != nil {
		page, err = jzPHPInteger(input["page"], 100000)
	}
	if err != nil {
		jzPHPError(w, "页码不正确", 400)
		return
	}
	rows := []jzOrderRow{}
	if err = db.SelectContext(r.Context(), &rows, jzOrderSelect+" WHERE o.uid=? AND o.service=? ORDER BY o.id DESC LIMIT 20 OFFSET ?", mustGetUID(r), input["service"], (page-1)*20); err != nil {
		jzPHPError(w, "订单列表读取失败", 500)
		return
	}
	var warning any
	if refresh, _ := input["refresh"].(bool); refresh && len(rows) > 0 {
		c, err := jzNewClient(r.Context())
		if err == nil {
			for i, row := range rows {
				if row.SourceID != c.sourceID {
					err = fmt.Errorf("原货源已变化")
					break
				}
				var updated jzOrderRow
				updated, err = jzSync(r.Context(), c, row)
				if err != nil {
					break
				}
				rows[i] = updated
			}
		}
		if err != nil {
			warning = "最新进度暂未获取，已显示最近记录，请稍后刷新"
		}
	}
	data := []map[string]any{}
	pending := []map[string]any{}
	for _, row := range rows {
		item, err := jzPHPOrderData(row)
		if err != nil {
			jzPHPError(w, err.Error(), 500)
			return
		}
		item["canManage"], item["canRenew"], item["serviceName"] = true, row.Service == "ttts", jzServiceName(row.Service)
		item["createdAt"], item["updatedAt"] = row.CreatedAt, row.UpdatedAt
		data = append(data, item)
		if row.PendingKind != "" {
			pending = append(pending, map[string]any{"id": row.PendingRequest, "requestId": row.PendingRequest, "orderId": row.ID, "kind": row.PendingKind, "state": row.PendingState, "school": row.School, "account": row.User, "canRecover": true})
		}
	}
	jzPHPWrite(w, true, 200, "获取成功", map[string]any{"data": data, "pending": pending, "scope": "own", "page": page, "warning": warning})
}
