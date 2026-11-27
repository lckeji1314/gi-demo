package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func registerXingtuDockEndpoints(router chi.Router) {
	handler := xtPHPAuthMiddleware(http.HandlerFunc(xtPHPHandler))
	router.Get("/api.php", handler.ServeHTTP)
	router.Post("/api.php", handler.ServeHTTP)
}

func xtPHPWrite(w http.ResponseWriter, success bool, code int, message string, data any, extra map[string]any) {
	response := map[string]any{"success": success, "code": code, "message": message}
	if data != nil {
		response["data"] = data
	}
	for key, value := range extra {
		response[key] = value
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, response)
}

func xtPHPError(w http.ResponseWriter, message string, code int) {
	xtPHPWrite(w, false, code, message, nil, nil)
}

func xtPHPInput(r *http.Request) (map[string]any, error) {
	input, err := thunderPHPInput(r)
	if err != nil {
		return nil, err
	}
	if form, ok := input["form"].(map[string]any); ok {
		for key, value := range form {
			switch key {
			case "uid", "key", "login_uid", "login_key", "act", "configuration":
				continue
			}
			input[key] = value
		}
		delete(input, "form")
	}
	return input, nil
}

func xtPHPRequest(r *http.Request, input any) *http.Request { return thunderPHPRequest(r, input) }

func xtPHPAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		input, err := xtPHPInput(r)
		if err != nil {
			xtPHPError(w, "请求参数格式错误", 400)
			return
		}
		for _, pair := range [][2]string{{"uid", "login_uid"}, {"key", "login_key"}} {
			if value := copPHPString(input[pair[1]]); value != "" {
				input[pair[0]] = value
			}
		}
		action := firstNonEmpty(r.URL.Query().Get("act"), copPHPString(input["act"]))
		auth := apiKeyAuthMiddlewareWithError(next, func(w http.ResponseWriter, message string, code int) {
			extra := map[string]any{}
			if action == "add" {
				extra["order_submitted"] = false
			}
			if action == "activateAccount" {
				extra["activation_submitted"] = false
			}
			xtPHPWrite(w, false, code, message, nil, extra)
		})
		auth.ServeHTTP(w, xtPHPRequest(r, input))
	})
}

func xtPHPCall(r *http.Request, handler http.HandlerFunc, input any) gjson.Result {
	buffer := &copPHPBufferedResponse{header: make(http.Header)}
	handler(buffer, xtPHPRequest(r, input))
	return gjson.ParseBytes(buffer.body.Bytes())
}

func xtPHPRelay(w http.ResponseWriter, result gjson.Result) {
	if !result.Get("success").Bool() {
		xtPHPError(w, firstNonEmpty(result.Get("message").String(), "操作失败"), max(400, int(result.Get("code").Int())))
		return
	}
	var data any
	if result.Get("data").Exists() {
		data = json.RawMessage(result.Get("data").Raw)
	}
	xtPHPWrite(w, true, 200, firstNonEmpty(result.Get("message").String(), "操作成功"), data, nil)
}

func xtPHPForm(input map[string]any) (xtForm, error) {
	formValues := map[string]any{}
	for key, value := range input {
		formValues[key] = value
	}
	for _, field := range []string{"project_id", "account", "password", "school", "template_id", "template_name", "plan_name", "identity_info", "device_info", "start_date", "run_time_slot"} {
		formValues[field] = copPHPString(input[field])
	}
	for _, field := range []string{"count", "cadence", "heart_rate"} {
		text := copPHPString(input[field])
		if text == "" && field != "count" {
			text = "0"
		}
		value, err := strconv.Atoi(text)
		if err != nil {
			return xtForm{}, fmt.Errorf("次数和运动数据格式不正确")
		}
		formValues[field] = value
	}
	for _, field := range []string{"distance", "pace", "calories", "elevation_gain"} {
		if copPHPString(input[field]) == "" {
			formValues[field] = "0"
		}
	}
	if value, ok := input["run_days"].(string); ok {
		days := []int{}
		for _, part := range strings.Split(value, ",") {
			day, err := strconv.Atoi(part)
			if err != nil {
				return xtForm{}, fmt.Errorf("跑步周期不正确")
			}
			days = append(days, day)
		}
		formValues["run_days"] = days
	}
	body, err := json.Marshal(formValues)
	if err != nil {
		return xtForm{}, fmt.Errorf("订单资料不正确")
	}
	var form xtForm
	if json.Unmarshal(body, &form) != nil {
		return form, fmt.Errorf("订单资料不正确")
	}
	return form, nil
}

func xtPHPRequestID(input map[string]any) (string, error) {
	id := copPHPString(input["request_id"])
	if id == "" {
		return uuid.NewString(), nil
	}
	if _, err := uuid.Parse(id); err != nil {
		return "", fmt.Errorf("请求编号格式不正确")
	}
	return id, nil
}

func xtPHPOrderID(input map[string]any) (int64, error) {
	id, err := strconv.ParseInt(firstNonEmpty(copPHPString(input["order_id"]), copPHPString(input["id"]), copPHPString(input["local_id"])), 10, 64)
	if err != nil || id == 0 || id == -1<<63 {
		return 0, fmt.Errorf("订单编号不正确")
	}
	if id < 0 {
		id = -id
	}
	if local := copPHPString(input["local_id"]); local != "" && local != strconv.FormatInt(id, 10) {
		return 0, fmt.Errorf("订单回执不匹配")
	}
	return id, nil
}

// Only this account's local identifiers leave the site, never source identifiers.
func xtPHPOrderData(row xtOrderRow) (map[string]any, error) {
	form, err := xtDecodeForm(row)
	if err != nil {
		return nil, err
	}
	body, _ := json.Marshal(form)
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	data := map[string]any{}
	_ = decoder.Decode(&data)
	id := strconv.FormatInt(row.ID, 10)
	data["id"], data["local_id"], data["order_id"] = id, id, id
	data["run_days"] = xtDays(form.RunDays)
	data["project_name"], data["billing_method"] = row.ProjectName, row.BillingMethod
	data["count"], data["complete_count"], data["status"] = form.Count, row.CompleteCount, row.Status
	data["amount"], data["refund_amount"] = row.Amount.String(), row.RefundAmount.String()
	data["remarks"], data["created_at"], data["updated_at"] = row.Remarks, row.CreatedAt, row.UpdatedAt
	data["pending"], data["submission_state"] = 0, "confirmed"
	if row.State == "pending" {
		data["order_id"], data["pending"], data["submission_state"] = "-"+id, 1, "pending"
	}
	if row.State == "rejected" {
		data["order_id"], data["status"], data["complete_count"], data["submission_state"] = "-"+id, 8, 0, "failed_refunded"
	}
	if row.EditPending {
		data["edit_pending"] = true
		data["pending"] = 1
		data["operation_state"] = "pending"
	}
	return data, nil
}

func xtPHPPagination(input map[string]any) (int, int) {
	page, _ := strconv.Atoi(copPHPString(input["page"]))
	limit, _ := strconv.Atoi(firstNonEmpty(copPHPString(input["limit"]), copPHPString(input["pagesize"])))
	return min(100000, max(1, page)), min(100, max(1, func() int {
		if limit == 0 {
			return 50
		}
		return limit
	}()))
}

func xtPHPHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	if uid <= 0 {
		xtPHPError(w, "请先通过 UID/KEY 鉴权", 401)
		return
	}
	input, err := xtPHPInput(r)
	if err != nil {
		xtPHPError(w, "请求参数格式错误", 400)
		return
	}
	action := firstNonEmpty(r.URL.Query().Get("act"), copPHPString(input["act"]))
	for _, field := range []string{"uid", "key", "login_uid", "login_key", "configuration", "admin", "token"} {
		delete(input, field)
	}
	switch action {
	case "add", "edit", "delete", "activateAccount", "submit_ticket", "ticket_reply", "ticket_close":
		if r.Method != http.MethodPost {
			xtPHPError(w, "该操作仅支持 POST 请求", 405)
			return
		}
	}
	if xtPHPTicketAction(w, r, action, input) {
		return
	}
	switch action {
	case "projects", "schools", "fetch_account", "running_pick":
		request := r.Clone(r.Context())
		copiedURL := *r.URL
		request.URL = &copiedURL
		query := url.Values{}
		for _, key := range []string{"project_id", "keyword"} {
			query.Set(key, copPHPString(input[key]))
		}
		request.URL.RawQuery = query.Encode()
		handlers := map[string]http.HandlerFunc{"projects": xtProjectsHandler, "schools": xtSchoolsHandler, "fetch_account": xtVerifyHandler, "running_pick": xtTracksHandler}
		result := xtPHPCall(request, handlers[action], input)
		if action == "running_pick" && result.Get("success").Bool() {
			xtPHPWrite(w, true, 200, "获取成功", map[string]any{"history": []any{}, "templates": json.RawMessage(result.Get("data").Raw)}, nil)
			return
		}
		xtPHPRelay(w, result)
	case "checkActivation", "activateAccount":
		xtPHPActivation(w, r, action, input)
	case "add":
		form, err := xtPHPForm(input)
		if err != nil {
			xtPHPWrite(w, false, 400, err.Error(), nil, map[string]any{"order_submitted": false})
			return
		}
		requestID, err := xtPHPRequestID(input)
		if err != nil {
			xtPHPWrite(w, false, 400, err.Error(), nil, map[string]any{"order_submitted": false})
			return
		}
		old, exists, err := xtFindRequest(r.Context(), uid, requestID)
		if err != nil {
			xtPHPError(w, err.Error(), 400)
			return
		}
		if exists {
			if old.PayloadHash != xtDigest(form) {
				xtPHPError(w, "该请求已有不同资料的订单，请核对原记录", 409)
				return
			}
			xtPHPReturnOrder(w, old)
			return
		}
		client, err := xtNewClient(r.Context())
		if err != nil {
			xtPHPWrite(w, false, 400, err.Error(), nil, map[string]any{"order_submitted": false})
			return
		}
		p, quote, err := xtOrderQuote(r.Context(), client, uid, form)
		if err == nil && copPHPString(input["expected_billing_method"]) != "" && copPHPString(input["expected_billing_method"]) != strconv.Itoa(p.BillingMethod) {
			err = fmt.Errorf("项目计费方式已变化，请重新确认")
		}
		if err != nil {
			xtPHPWrite(w, false, 400, err.Error(), nil, map[string]any{"order_submitted": false})
			return
		}
		result := xtPHPCall(r, xtAddHandler, xtAddRequest{xtForm: form, RequestID: requestID, QuoteToken: quote.QuoteToken})
		if !result.Get("success").Bool() {
			xtPHPRelay(w, result)
			return
		}
		row, err := xtGetOrder(r.Context(), result.Get("data.id").Int(), uid)
		if err != nil {
			xtPHPError(w, "订单已处理，回执待核对", 409)
			return
		}
		xtPHPReturnOrder(w, row)
	case "orders":
		page, limit := xtPHPPagination(input)
		var total int
		if db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM xl_study_xt_order WHERE uid=?", uid) != nil {
			xtPHPError(w, "读取订单失败", 500)
			return
		}
		rows := []xtOrderRow{}
		if db.SelectContext(r.Context(), &rows, xtOrderSelect+" WHERE o.uid=? ORDER BY o.id DESC LIMIT ? OFFSET ?", uid, limit, (page-1)*limit) != nil {
			xtPHPError(w, "读取订单失败", 500)
			return
		}
		list := []map[string]any{}
		for _, row := range rows {
			data, err := xtPHPOrderData(row)
			if err != nil {
				xtPHPError(w, err.Error(), 500)
				return
			}
			delete(data, "password")
			list = append(list, data)
		}
		xtPHPWrite(w, true, 200, "获取成功", map[string]any{"list": list, "pagination": map[string]int{"page": page, "limit": limit, "total": total, "last_page": max(1, (total+limit-1)/limit)}}, nil)
	case "order_detail", "operation_result", "edit", "delete":
		id, err := xtPHPOrderID(input)
		if err != nil {
			xtPHPError(w, err.Error(), 400)
			return
		}
		row, err := xtGetOrder(r.Context(), id, uid)
		if err != nil {
			xtPHPError(w, err.Error(), 404)
			return
		}
		if action == "edit" {
			xtPHPEdit(w, r, input, row)
			return
		}
		if action == "delete" {
			result := xtPHPCall(r, xtDeleteHandler, xtIDRequest{ID: id})
			if !result.Get("success").Bool() {
				xtPHPRelay(w, result)
				return
			}
			row, err = xtGetOrder(r.Context(), id, uid)
		} else if row.State != "rejected" {
			client, e := xtNewClient(r.Context())
			if e == nil {
				row, e = xtSync(r.Context(), client, row)
			}
			if e != nil && row.State != "pending" {
				xtPHPError(w, e.Error(), 400)
				return
			}
		}
		if err != nil {
			xtPHPError(w, "订单结果待核对", 409)
			return
		}
		data, err := xtPHPOrderData(row)
		if err != nil {
			xtPHPError(w, err.Error(), 500)
			return
		}
		xtPHPWrite(w, true, 200, "获取成功", data, nil)
	case "submission_lookup":
		xtPHPLookup(w, r, input)
	default:
		xtPHPError(w, "不支持的操作类型", 400)
	}
}

func xtPHPReturnOrder(w http.ResponseWriter, row xtOrderRow) {
	data, err := xtPHPOrderData(row)
	if err != nil {
		xtPHPError(w, err.Error(), 500)
		return
	}
	if row.State == "rejected" {
		xtPHPWrite(w, false, 400, firstNonEmpty(row.Remarks, "下单未受理，预扣已退回"), data, map[string]any{"order_submitted": false})
		return
	}
	xtPHPWrite(w, true, 200, func() string {
		if row.State == "pending" {
			return "订单已记录，结果待核对"
		}
		return "下单成功"
	}(), data, nil)
}

func xtPHPActivation(w http.ResponseWriter, r *http.Request, action string, input map[string]any) {
	form := xtForm{ProjectID: copPHPString(input["project_id"]), School: copPHPString(input["school"]), Account: copPHPString(input["account"]), Password: copPHPString(input["password"])}
	check := xtPHPCall(r, xtActivationCheckHandler, form)
	if !check.Get("success").Bool() {
		if check.Get("data.pending").Bool() {
			xtPHPWrite(w, false, 409, check.Get("message").String(), map[string]any{"pending": true}, map[string]any{"error_code": "XT_ACTIVATION_PENDING"})
		} else {
			xtPHPWrite(w, false, 400, check.Get("message").String(), nil, map[string]any{"activation_submitted": false})
		}
		return
	}
	if action == "checkActivation" {
		xtPHPRelay(w, check)
		return
	}
	if value := copPHPString(input["confirmed"]); value != "1" && value != "true" {
		xtPHPWrite(w, false, 400, "请先确认开通费用", nil, map[string]any{"activation_submitted": false})
		return
	}
	if check.Get("data.required").Bool() && !check.Get("data.activated").Bool() {
		expected, e := decimal.NewFromString(copPHPString(input["expected_amount"]))
		current, cerr := decimal.NewFromString(check.Get("data.amount").String())
		if e != nil || cerr != nil || !expected.Equal(current) {
			xtPHPWrite(w, false, 400, "开通费用已变化，请重新确认", nil, map[string]any{"activation_submitted": false})
			return
		}
	}
	result, err := xtConfirmActivation(r.Context(), mustGetUID(r), form, copPHPString(input["quote_token"]))
	if err != nil {
		extra := map[string]any{}
		var upstream *xtUpstreamError
		if errors.As(err, &upstream) && upstream.certain {
			extra["activation_submitted"] = false
		}
		xtPHPWrite(w, false, 400, err.Error(), nil, extra)
		return
	}
	if result.Pending {
		xtPHPWrite(w, false, 409, "开通结果待核对，勿重复支付", result, nil)
		return
	}
	xtPHPWrite(w, true, 200, "开通处理完成", result, nil)
}

func xtPHPEdit(w http.ResponseWriter, r *http.Request, input map[string]any, row xtOrderRow) {
	form, err := xtDecodeForm(row)
	if err != nil {
		xtPHPError(w, err.Error(), 500)
		return
	}
	count := form.Count
	if copPHPString(input["count"]) != "" {
		count, err = strconv.Atoi(copPHPString(input["count"]))
	}
	if err != nil {
		xtPHPError(w, "次数格式不正确", 400)
		return
	}
	edit := xtEditForm{ID: row.ID, Count: count, Password: copPHPString(input["password"]), RunDays: form.RunDays}
	if days := copPHPString(input["run_days"]); days != "" {
		edit.RunDays = nil
		for _, s := range strings.Split(days, ",") {
			n, e := strconv.Atoi(s)
			if e != nil {
				xtPHPError(w, "周期格式不正确", 400)
				return
			}
			edit.RunDays = append(edit.RunDays, n)
		}
	}
	if value, ok := input["identity_info"]; ok {
		s := copPHPString(value)
		edit.IdentityInfo = &s
	}
	if value, ok := input["device_info"]; ok {
		s := copPHPString(value)
		edit.DeviceInfo = &s
	}
	requestID, err := xtPHPRequestID(input)
	if err != nil {
		xtPHPError(w, err.Error(), 400)
		return
	}
	old, exists, err := xtFindEditRequest(r.Context(), mustGetUID(r), requestID)
	if err != nil {
		xtPHPError(w, err.Error(), 409)
		return
	}
	if exists {
		if old.OrderID != row.ID || old.PayloadHash != xtDigest(edit) {
			xtPHPError(w, "该请求已有不同资料的编辑记录", 409)
			return
		}
		if old.State == "confirmed" {
			data, e := xtPHPOrderData(row)
			if e != nil {
				xtPHPError(w, e.Error(), 500)
				return
			}
			xtPHPWrite(w, true, 200, "编辑已完成", data, nil)
			return
		}
		extra := map[string]any{"operation_state": old.State}
		if old.State == "rejected" {
			extra["edit_submitted"] = false
		}
		xtPHPWrite(w, false, 409, firstNonEmpty(old.Message, "编辑结果待核对"), map[string]any{"pending": old.State == "pending"}, extra)
		return
	}
	quote := xtPHPCall(r, xtEditQuoteHandler, edit)
	if !quote.Get("success").Bool() {
		xtPHPWrite(w, false, 400, quote.Get("message").String(), nil, nil)
		return
	}
	if value := copPHPString(input["expected_extra_fee"]); value != "" {
		amount, e := decimal.NewFromString(value)
		cost, cerr := decimal.NewFromString(quote.Get("data.extra_fee").String())
		if e != nil || cerr != nil || !amount.Equal(cost) {
			xtPHPWrite(w, false, 400, "追加费用已变化，请重新确认", nil, map[string]any{"edit_submitted": false})
			return
		}
	}
	result := xtPHPCall(r, xtEditHandler, xtEditRequest{xtEditForm: edit, RequestID: requestID, QuoteToken: quote.Get("data.quote_token").String()})
	if !result.Get("success").Bool() {
		xtPHPWrite(w, false, 409, firstNonEmpty(result.Get("message").String(), "编辑结果待核对"), map[string]any{"pending": 1}, map[string]any{"operation_state": "pending"})
		return
	}
	state := result.Get("data.state").String()
	if state != "confirmed" {
		extra := map[string]any{"operation_state": state}
		if state == "rejected" {
			extra["edit_submitted"] = false
		}
		xtPHPWrite(w, false, 409, result.Get("data.message").String(), map[string]any{"order_id": strconv.FormatInt(row.ID, 10), "pending": state == "pending"}, extra)
		return
	}
	updated, err := xtGetOrder(r.Context(), row.ID, mustGetUID(r))
	if err != nil {
		xtPHPError(w, "编辑结果待核对", 409)
		return
	}
	data, err := xtPHPOrderData(updated)
	if err != nil {
		xtPHPError(w, err.Error(), 500)
		return
	}
	xtPHPWrite(w, true, 200, "编辑成功", data, nil)
}

func xtPHPLookup(w http.ResponseWriter, r *http.Request, input map[string]any) {
	form, err := xtPHPForm(input)
	if err != nil {
		xtPHPError(w, err.Error(), 400)
		return
	}
	created, err := strconv.ParseInt(copPHPString(input["created_at"]), 10, 64)
	if err != nil || created < 1577836800 || created > time.Now().Unix()+3600 {
		xtPHPError(w, "查询时间不正确", 400)
		return
	}
	rows := []xtOrderRow{}
	if db.SelectContext(r.Context(), &rows, "SELECT * FROM xl_study_xt_order WHERE uid=? AND project_id=? AND account=? AND created_at BETWEEN ? AND ? ORDER BY id LIMIT 101", mustGetUID(r), form.ProjectID, form.Account, time.Unix(created-900, 0).Format("2006-01-02 15:04:05"), time.Unix(created+900, 0).Format("2006-01-02 15:04:05")) != nil {
		xtPHPError(w, "查询订单失败", 500)
		return
	}
	matches := []xtOrderRow{}
	for _, row := range rows {
		stored, e := xtDecodeForm(row)
		if e != nil {
			xtPHPError(w, e.Error(), 500)
			return
		}
		stored.TemplateName = ""
		form.TemplateName = ""
		if xtDigest(stored) == xtDigest(form) && copPHPString(input["billing_method"]) == strconv.Itoa(row.BillingMethod) {
			matches = append(matches, row)
		}
	}
	state := "missing"
	var data any
	if len(rows) > 100 || len(matches) > 1 {
		state = "ambiguous"
	} else if len(matches) == 1 {
		state = "matched"
		data, err = xtPHPOrderData(matches[0])
		if err != nil {
			xtPHPError(w, err.Error(), 500)
			return
		}
	}
	result := map[string]any{"state": state}
	if data != nil {
		result["order"] = data
	}
	xtPHPWrite(w, true, 200, "查询成功", result, nil)
}
