package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// copPHPAdapter keeps the PHP action vocabulary behind the platform's response
// contract. Its private dependencies let request tests enforce tenant isolation.
type copPHPAdapter struct {
	findOrder  func(context.Context, int64, map[string]interface{}) (CopOrder, error)
	listOrders func(context.Context, int64, map[string]interface{}, bool) ([]CopOrder, int, error)
	upstream   func(context.Context, string, map[string]interface{}) ([]byte, error)
	execute    map[string]http.HandlerFunc
}

func newCopPHPHandler() http.HandlerFunc {
	adapter := &copPHPAdapter{
		findOrder:  findCopPHPOrder,
		listOrders: listCopPHPOrders,
		upstream:   callUpstreamRaw,
		execute: map[string]http.HandlerFunc{
			"addOrder":            addCopOrderHandler,
			"editOrder":           editCopOrderHandler,
			"deleteOrder":         deleteCopOrderHandler,
			"nowCheck":            nowCheckCopHandler,
			"xybBindWx":           bindCopWxHandler,
			"buPapers":            buPapersCopHandler,
			"searchPhoneInfo":     getCopPhoneInfoHandler,
			"xxyAddressSearchPoi": searchCopPoiHandler,
			"school":              getCopSchoolListHandler,
			"getNotice":           getCopNoticeHandler,
			"config":              getCopUserConfigHandler,
		},
	}
	return adapter.ServeHTTP
}

func (a *copPHPAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	if uid <= 0 {
		sendError(w, "请先通过 uid/key 鉴权", http.StatusUnauthorized)
		return
	}
	input, err := copPHPInput(r)
	if err != nil {
		sendError(w, "请求参数格式错误", http.StatusBadRequest)
		return
	}
	action := r.URL.Query().Get("act")
	if action == "" {
		if marker := strings.Index(r.URL.Path, ".php/"); marker >= 0 {
			action = strings.Trim(r.URL.Path[marker+5:], "/")
		}
	}
	action = strings.TrimSpace(action)
	aliases := map[string]string{
		"add": "addOrder", "edit": "editOrder", "del": "deleteOrder",
		"querySourceOrder": "selectOrderById", "changeCheckCode": "setCheckCode",
		"changeHolidayCode": "setHolidayCode", "getOrderList": "order",
	}
	if canonical, ok := aliases[action]; ok {
		action = canonical
	}
	for _, field := range []string{"admin", "token", "uid", "key", "ts_version", "act"} {
		delete(input, field)
	}
	if err := normalizeCopPHPNumbers(action, input); err != nil {
		sendError(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	switch action {
	case "order", "yunOrder":
		rows, total, err := a.listOrders(ctx, uid, input, action == "yunOrder")
		if err != nil {
			sendError(w, "查询订单失败", http.StatusInternalServerError)
			return
		}
		list := make([]map[string]interface{}, 0, len(rows))
		for _, order := range rows {
			list = append(list, copPHPOrderData(order, action == "order"))
		}
		if action == "yunOrder" {
			sendSuccess(w, list, "获取成功")
		} else {
			sendSuccess(w, map[string]interface{}{"list": list, "total": total}, "获取成功")
		}
	case "price":
		platform := copPHPString(input["platform"])
		if platform == "" {
			sendError(w, "请选择平台", http.StatusBadRequest)
			return
		}
		price, err := getCopUserPriceDecimal(ctx, uid, platform)
		if err != nil {
			sendError(w, "获取价格失败", http.StatusInternalServerError)
			return
		}
		value, _ := price.Float64()
		sendSuccess(w, value, "获取成功")
	case "get_userrow":
		var user struct {
			Money    string `db:"money" json:"money"`
			Addprice string `db:"addprice" json:"addprice"`
			UID      int64  `db:"uid" json:"uid"`
		}
		if err := db.GetContext(ctx, &user, "SELECT uid, COALESCE(money, 0) AS money, COALESCE(addprice, 1) AS addprice FROM lc_study_user WHERE uid = ?", uid); err != nil {
			sendError(w, "查询账户失败", http.StatusInternalServerError)
			return
		}
		sendSuccess(w, user, "获取成功")
	case "addOrder":
		for _, field := range []string{"day_paper", "week_paper", "month_paper"} {
			if _, exists := input[field]; !exists {
				input[field] = 2
			}
		}
		if _, exists := input["runType"]; !exists {
			input["runType"] = 1
		}
		response := &copPHPBufferedResponse{header: make(http.Header), parent: w}
		a.run(response, r, action, input, true)
		var envelope struct {
			Success bool   `json:"success"`
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(response.body.Bytes(), &envelope) != nil || !envelope.Success || envelope.Code != WebSuccessCode {
			response.copyTo(w)
			return
		}
		order, err := a.findOrder(ctx, uid, map[string]interface{}{"phone": input["phone"], "platform": input["platform"]})
		if err != nil {
			sendError(w, "订单已提交但查询本地订单失败，请勿重复下单", http.StatusInternalServerError)
			return
		}
		sendSuccess(w, copPHPOrderData(order, false), envelope.Message)
	case "editOrder", "deleteOrder", "nowCheck", "xybBindWx", "buPapers", "selectOrderById", "setCheckCode", "setHolidayCode", "getLog", "getAsyncTask", "getWxPush", "wxpush", "useShowDoc":
		order, err := a.findOrder(ctx, uid, input)
		if err != nil {
			sendError(w, "您无此订单或订单不存在", http.StatusForbidden)
			return
		}
		if order.SxdkID <= 0 {
			sendError(w, "上游订单 ID 未同步，请联系管理员", http.StatusBadRequest)
			return
		}
		input["id"] = order.ID
		input["platform"] = order.Platform
		switch action {
		case "editOrder":
			completeCopPHPEdit(input, order)
			a.run(w, r, action, input, true)
		case "deleteOrder", "nowCheck", "xybBindWx":
			a.run(w, r, action, input, false)
		case "buPapers":
			if _, exists := input["levelName"]; !exists {
				input["levelName"] = input["type"]
			}
			a.run(w, r, action, input, false)
		case "selectOrderById":
			a.selectOrder(w, r, order, input)
		case "getLog", "getAsyncTask", "getWxPush":
			a.forward(w, r, action, map[string]interface{}{"phone": order.Phone, "platform": order.Platform})
		case "setCheckCode", "setHolidayCode":
			code, exists := input["code"].(int)
			if !exists || (code != 0 && code != 1 && code != 2) {
				sendError(w, "状态只能为 0、1 或 2", http.StatusBadRequest)
				return
			}
			payload := map[string]interface{}{"id": order.SxdkID, "platform": order.Platform, "code": code}
			raw, upstreamErr := a.upstream(ctx, action, payload)
			if upstreamErr != nil {
				err := upstreamErr
				a.upstreamError(w, err)
				return
			}
			if action == "setCheckCode" {
				if _, err := db.ExecContext(ctx, "UPDATE lc_study_cop_order SET code = ? WHERE id = ? AND uid = ?", code, order.ID, uid); err != nil {
					sendError(w, "上游状态已更新，本地同步失败", http.StatusInternalServerError)
					return
				}
			}
			sendSuccess(w, nil, preferUpstreamMessage(string(raw), "状态更新成功"))
		case "wxpush", "useShowDoc":
			a.setWxpush(w, r, action, order, input)
		}
	case "getCommentList", "addComment":
		trace, err := copPHPCommentUID(uid, copPHPString(input["comment_uid"]))
		if err != nil {
			sendError(w, err.Error(), http.StatusBadRequest)
			return
		}
		payload := map[string]interface{}{"uid": trace}
		if action == "addComment" {
			question := strings.TrimSpace(copPHPString(input["question"]))
			if question == "" {
				sendError(w, "反馈内容不能为空", http.StatusBadRequest)
				return
			}
			payload["question"] = question
		}
		if id, _ := input["id"].(int); id != 0 {
			order, err := a.findOrder(ctx, uid, input)
			if err != nil || order.SxdkID <= 0 {
				sendError(w, "您无此订单或订单不存在", http.StatusForbidden)
				return
			}
			payload["id"], payload["platform"] = order.SxdkID, order.Platform
		}
		a.forward(w, r, action, payload)
	case "xxyGetSchoolList", "xxtGetSchoolList", "hzjGetSchoolList":
		input["type"] = strings.TrimSuffix(action, "GetSchoolList")
		a.run(w, r, "school", input, false)
	case "searchPhoneInfo":
		a.run(w, r, action, input, false)
	case "xxyAddressSearchPoi":
		a.run(w, r, action, input, true)
	case "getNotice", "config":
		a.run(w, r, action, input, false)
	default:
		sendError(w, "不支持的接口", http.StatusNotFound)
	}
}

func copPHPInput(r *http.Request) (map[string]interface{}, error) {
	input := make(map[string]interface{})
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			copPHPSetFormValue(input, key, values[len(values)-1])
		}
	}
	contentType := r.Header.Get("Content-Type")
	if strings.Contains(contentType, "application/x-www-form-urlencoded") || strings.Contains(contentType, "multipart/form-data") || r.PostForm != nil {
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		for key, values := range r.PostForm {
			if len(values) > 0 {
				copPHPSetFormValue(input, key, values[len(values)-1])
			}
		}
	} else if r.Body != nil {
		var body map[string]interface{}
		decoder := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
		decoder.UseNumber()
		if err := decoder.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		for key, value := range body {
			input[key] = value
		}
	}
	if form, ok := input["form"].(map[string]interface{}); ok {
		for key, value := range form {
			input[key] = value
		}
		delete(input, "form")
	}
	return input, nil
}

func copPHPSetFormValue(input map[string]interface{}, key, value string) {
	parts := strings.Split(strings.ReplaceAll(key, "]", ""), "[")
	current := input
	for index, part := range parts {
		if part == "" {
			return
		}
		if index == len(parts)-1 {
			current[part] = value
			return
		}
		nested, ok := current[part].(map[string]interface{})
		if !ok {
			nested = make(map[string]interface{})
			current[part] = nested
		}
		current = nested
	}
}

func normalizeCopPHPNumbers(action string, input map[string]interface{}) error {
	// Queries receive the complete unsubmitted PHP form, including boolean report
	// switches. Only validate fields used by the selected action.
	fields := []string{"id"}
	switch action {
	case "addOrder", "editOrder":
		fields = append(fields, "day_paper", "week_paper", "month_paper", "runType")
	case "setCheckCode", "setHolidayCode":
		fields = append(fields, "code")
	}
	for _, key := range fields {
		value, exists := input[key]
		if !exists {
			continue
		}
		integer, err := strconv.Atoi(copPHPString(value))
		if err != nil {
			return fmt.Errorf("参数 %s 必须为整数", key)
		}
		input[key] = integer
	}
	return nil
}

func copPHPString(value interface{}) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func copPHPCommentUID(uid int64, client string) (string, error) {
	client = strings.TrimSpace(client)
	for _, c := range client {
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_') {
			return "", errors.New("反馈用户标识只能包含字母、数字和下划线")
		}
	}
	base := strconv.FormatInt(uid, 10)
	if client != "" {
		base += "_" + client
	}
	if len(base) > 255 {
		return "", errors.New("反馈用户标识过长")
	}
	return base, nil
}

const copPHPOrderColumns = "id, uid, platform, phone, password, code, wxpush, COALESCE(name, '') AS name, COALESCE(address, '') AS address, COALESCE(up_check_time, '') AS up_check_time, COALESCE(down_check_time, '') AS down_check_time, check_week, end_time, day_paper, week_paper, month_paper, sxdk_id, COALESCE(create_time, '') AS create_time, COALESCE(update_time, '') AS update_time"

func findCopPHPOrder(ctx context.Context, uid int64, input map[string]interface{}) (CopOrder, error) {
	var order CopOrder
	query := "SELECT " + copPHPOrderColumns + " FROM lc_study_cop_order WHERE uid = ?"
	args := []interface{}{uid}
	if id, _ := input["id"].(int); id > 0 {
		query += " AND id = ?"
		args = append(args, id)
	} else if phone, platform := copPHPString(input["phone"]), copPHPString(input["platform"]); phone != "" && platform != "" {
		query += " AND phone = ? AND platform = ?"
		args = append(args, phone, platform)
	} else {
		return order, errors.New("missing local order identity")
	}
	err := db.GetContext(ctx, &order, query+" ORDER BY id DESC LIMIT 1", args...)
	return order, err
}

func listCopPHPOrders(ctx context.Context, uid int64, input map[string]interface{}, all bool) ([]CopOrder, int, error) {
	where, args := " WHERE uid = ?", []interface{}{uid}
	for _, field := range []string{"phone", "password", "platform", "id"} {
		if value := copPHPString(input[field]); value != "" {
			where += " AND " + field + " = ?"
			args = append(args, value)
		}
	}
	if filter, ok := input["cx"].(map[string]interface{}); ok && copPHPString(filter["qq"]) != "" {
		field := copPHPString(filter["search"])
		switch field {
		case "phone", "password", "platform", "name", "id", "uid":
			where += " AND " + field + " LIKE ?"
			args = append(args, "%"+copPHPString(filter["qq"])+"%")
		default:
			return nil, 0, errors.New("invalid search field")
		}
	}
	rows := make([]CopOrder, 0)
	var total int
	if err := db.GetContext(ctx, &total, "SELECT COUNT(*) FROM lc_study_cop_order"+where, args...); err != nil {
		return nil, 0, err
	}
	query := "SELECT " + copPHPOrderColumns + " FROM lc_study_cop_order" + where + " ORDER BY id DESC"
	if !all {
		page, _ := strconv.Atoi(copPHPString(input["page"]))
		size, _ := strconv.Atoi(copPHPString(input["pageSize"]))
		if size <= 0 {
			size, _ = strconv.Atoi(copPHPString(input["size"]))
		}
		if page < 1 {
			page = 1
		}
		if size <= 0 {
			size = 20
		}
		if size > 500 {
			size = 500
		}
		if page > 1000000 {
			page = 1000000
		}
		query += " LIMIT ? OFFSET ?"
		args = append(args, size, (page-1)*size)
	}
	if err := db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func copPHPOrderData(order CopOrder, flattenPush bool) map[string]interface{} {
	encoded, _ := json.Marshal(order)
	var data map[string]interface{}
	_ = json.Unmarshal(encoded, &data)
	delete(data, "sxdk_id")
	if flattenPush {
		data["wxpush"] = ""
		if order.Wxpush != nil {
			data["wxpush"] = *order.Wxpush
			var push map[string]interface{}
			if json.Unmarshal([]byte(*order.Wxpush), &push) == nil {
				if value, ok := push["wxpush"]; ok {
					data["wxpush"] = value
				}
				if value, ok := push["runType"]; ok {
					data["runType"] = value
				}
			}
		}
	}
	return data
}

func completeCopPHPEdit(input map[string]interface{}, order CopOrder) {
	defaults := copPHPOrderData(order, false)
	for _, key := range []string{"password", "name", "address", "up_check_time", "down_check_time", "check_week", "end_time", "day_paper", "week_paper", "month_paper"} {
		if _, exists := input[key]; !exists {
			input[key] = defaults[key]
		}
	}
	input["phone"] = order.Phone
	input["platform"] = order.Platform
	if value := copPHPString(input["check_time"]); value != "" {
		input["up_check_time"] = value
	}
	if _, exists := input["runType"]; !exists {
		input["runType"] = 1
		if order.Wxpush != nil {
			var push map[string]interface{}
			if json.Unmarshal([]byte(*order.Wxpush), &push) == nil {
				if value, exists := push["runType"]; exists {
					input["runType"] = value
				}
			}
		}
	}
}

func (a *copPHPAdapter) run(w http.ResponseWriter, r *http.Request, action string, input map[string]interface{}, form bool) {
	var payload interface{} = input
	if form {
		payload = map[string]interface{}{"form": input}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		sendError(w, "请求参数格式错误", http.StatusBadRequest)
		return
	}
	request := r.Clone(r.Context())
	request.Body = io.NopCloser(bytes.NewReader(encoded))
	request.ContentLength = int64(len(encoded))
	request.Header.Set("Content-Type", "application/json")
	if handler := a.execute[action]; handler != nil {
		handler(w, request)
	} else {
		sendError(w, "不支持的接口", http.StatusNotFound)
	}
}

func (a *copPHPAdapter) upstreamError(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	if errors.Is(err, ErrNetwork) {
		code = http.StatusBadGateway
	}
	sendUpstreamError(w, err, "上游请求失败", code)
}

func (a *copPHPAdapter) forward(w http.ResponseWriter, r *http.Request, action string, input map[string]interface{}) {
	raw, err := a.upstream(r.Context(), action, input)
	if err != nil {
		a.upstreamError(w, err)
		return
	}
	var response struct {
		Data    interface{} `json:"data"`
		Message string      `json:"msg"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		sendError(w, "上游返回格式错误", http.StatusBadGateway)
		return
	}
	if rows, ok := response.Data.([]interface{}); ok && action == "getCommentList" {
		for _, item := range rows {
			if row, ok := item.(map[string]interface{}); ok {
				delete(row, "admin")
				delete(row, "token")
			}
		}
	}
	sendSuccess(w, response.Data, preferUpstreamMessage(string(raw), response.Message))
}

func (a *copPHPAdapter) selectOrder(w http.ResponseWriter, r *http.Request, order CopOrder, input map[string]interface{}) {
	input["id"], input["phone"], input["platform"] = order.SxdkID, order.Phone, order.Platform
	raw, err := a.upstream(r.Context(), "selectOrderById", input)
	if err != nil {
		a.upstreamError(w, err)
		return
	}
	var response struct {
		Data json.RawMessage `json:"data"`
	}
	var data map[string]interface{}
	if json.Unmarshal(raw, &response) == nil {
		if json.Unmarshal(response.Data, &data) != nil {
			var rows []map[string]interface{}
			if json.Unmarshal(response.Data, &rows) == nil && len(rows) == 1 {
				data = rows[0]
			}
		}
	}
	if len(data) == 0 {
		sendError(w, "上游订单不存在或返回格式错误", http.StatusBadGateway)
		return
	}
	for _, key := range []string{"sxdk_id", "sxdkId", "admin", "token", "key"} {
		delete(data, key)
	}
	data["id"], data["uid"], data["platform"] = order.ID, order.Uid, order.Platform
	for old, current := range map[string]string{"createTime": "create_time", "updateTime": "update_time"} {
		if value, exists := data[old]; exists {
			data[current] = value
			delete(data, old)
		}
	}
	sendSuccess(w, data, preferUpstreamMessage(string(raw), "获取成功"))
}

func (a *copPHPAdapter) setWxpush(w http.ResponseWriter, r *http.Request, action string, order CopOrder, input map[string]interface{}) {
	value := copPHPString(input["wxpushUid"])
	if value == "" {
		value = copPHPString(input["wxpush"])
	}
	value = strings.TrimSpace(value)
	if value == "" || (action == "useShowDoc" && (!strings.HasPrefix(value, "https://push.showdoc.com.cn/server/api/push/") || value == "https://push.showdoc.com.cn/server/api/push/")) {
		sendError(w, "推送地址不合规", http.StatusBadRequest)
		return
	}
	input["id"], input["platform"], input["wxpushUid"] = order.SxdkID, order.Platform, value
	raw, upstreamErr := a.upstream(r.Context(), "wxpush", input)
	if upstreamErr != nil {
		err := upstreamErr
		a.upstreamError(w, err)
		return
	}
	push := make(map[string]interface{})
	if order.Wxpush != nil {
		_ = json.Unmarshal([]byte(*order.Wxpush), &push)
	}
	if push == nil {
		push = make(map[string]interface{})
	}
	push["wxpush"] = value
	encoded, _ := json.Marshal(push)
	if _, err := db.ExecContext(r.Context(), "UPDATE lc_study_cop_order SET wxpush = ? WHERE id = ? AND uid = ?", string(encoded), order.ID, mustGetUID(r)); err != nil {
		sendError(w, "推送设置已更新，本地同步失败", http.StatusInternalServerError)
		return
	}
	sendSuccess(w, nil, preferUpstreamMessage(string(raw), "设置成功"))
}

type copPHPBufferedResponse struct {
	parent http.ResponseWriter
	header http.Header
	body   bytes.Buffer
	status int
}

func (w *copPHPBufferedResponse) Unwrap() http.ResponseWriter { return w.parent }

func (w *copPHPBufferedResponse) Header() http.Header { return w.header }
func (w *copPHPBufferedResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *copPHPBufferedResponse) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}
func (w *copPHPBufferedResponse) copyTo(target http.ResponseWriter) {
	for key, values := range w.header {
		target.Header()[key] = append([]string(nil), values...)
	}
	if w.status != 0 {
		target.WriteHeader(w.status)
	}
	_, _ = target.Write(w.body.Bytes())
}
