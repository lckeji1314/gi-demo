package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
)

func registerThunderDockEndpoints(router chi.Router) {
	handler := thunderPHPAuthMiddleware(newThunderPHPHandler())
	router.Get("/api.php", handler.ServeHTTP)
	router.Post("/api.php", handler.ServeHTTP)
}

// Student UID belongs to the order form; dock UID belongs to the envelope.
func thunderPHPAuthMiddleware(next http.Handler) http.Handler {
	auth := apiKeyWebAuthMiddleware(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		input, err := thunderPHPInput(r)
		if err != nil {
			sendError(w, "请求参数格式错误", 400)
			return
		}
		if dockUID := copPHPString(input["login_uid"]); dockUID != "" {
			input["student_uid"], input["uid"] = input["uid"], dockUID
		}
		if key := copPHPString(input["login_key"]); key != "" {
			input["key"] = key
		}
		auth.ServeHTTP(w, thunderPHPRequest(r, input))
	})
}

func thunderPHPInput(r *http.Request) (map[string]interface{}, error) {
	input := make(map[string]interface{})
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			input[key] = values[len(values)-1]
		}
	}
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var body map[string]interface{}
		decoder := json.NewDecoder(r.Body)
		decoder.UseNumber()
		if err := decoder.Decode(&body); err != nil {
			return nil, err
		}
		for key, value := range body {
			input[key] = value
		}
		if text, ok := input["form"].(string); ok {
			var form map[string]interface{}
			if len(text) > 8192 || json.Unmarshal([]byte(text), &form) != nil {
				return nil, errors.New("invalid order form")
			}
			input["form"] = form
		}
		return input, nil
	}
	if strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(64 << 10); err != nil {
			return nil, err
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
	} else if err := r.ParseForm(); err != nil {
		return nil, err
	}
	form := map[string]interface{}{}
	weeks := map[int]string{}
	for key, values := range r.PostForm {
		if len(values) == 0 {
			continue
		}
		switch {
		case key == "form[weeks][]":
			form["weeks"] = values
		case strings.HasPrefix(key, "form[weeks]["):
			index, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(key, "form[weeks]["), "]"))
			if err != nil || index < 0 || index > 6 {
				return nil, errors.New("invalid weekday index")
			}
			weeks[index] = values[len(values)-1]
		case strings.HasPrefix(key, "form[") && strings.HasSuffix(key, "]"):
			form[strings.TrimSuffix(strings.TrimPrefix(key, "form["), "]")] = values[len(values)-1]
		default:
			input[key] = values[len(values)-1]
		}
	}
	if len(weeks) > 0 {
		keys := make([]int, 0, len(weeks))
		for key := range weeks {
			keys = append(keys, key)
		}
		sort.Ints(keys)
		values := []string{}
		for _, key := range keys {
			values = append(values, weeks[key])
		}
		form["weeks"] = values
	}
	if encoded, ok := input["form"].(string); ok && encoded != "" {
		if err := json.Unmarshal([]byte(encoded), &form); err != nil {
			return nil, err
		}
	}
	if len(form) > 0 {
		input["form"] = form
	}
	return input, nil
}

func thunderPHPRequest(r *http.Request, input interface{}) *http.Request {
	body, _ := json.Marshal(input)
	request := r.Clone(r.Context())
	request.Body = io.NopCloser(bytes.NewReader(body))
	request.ContentLength = int64(len(body))
	request.Header.Set("Content-Type", "application/json")
	request.Form, request.PostForm = nil, nil
	return request
}

type thunderPHPAdapter struct {
	find     func(context.Context, int64, int64) (ThunderOrder, error)
	list     func(context.Context, int64, map[string]interface{}) ([]ThunderOrder, int, error)
	upstream func(context.Context, string, map[string]interface{}) (string, error)
	execute  map[string]http.HandlerFunc
}

func newThunderPHPHandler() http.Handler {
	return &thunderPHPAdapter{find: findThunderPHPOrder, list: listThunderPHPOrders,
		upstream: NewThunderPlatformAdapter().DoJSON,
		execute:  map[string]http.HandlerFunc{"add_order": addThunderOrderHandler, "cancel_order": refundThunderOrderHandler},
	}
}

func (a *thunderPHPAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	if uid <= 0 {
		sendError(w, "请先通过 UID/KEY 鉴权", 401)
		return
	}
	input, err := thunderPHPInput(r)
	if err != nil {
		sendError(w, "请求参数格式错误", 400)
		return
	}
	action := firstNonEmpty(r.URL.Query().Get("act"), copPHPString(input["act"]))
	if (action == "add_order" || action == "cancel_order" || action == "edit_run_time" || action == "batch_edit_time") && r.Method != http.MethodPost {
		sendError(w, "该操作仅支持 POST 请求", 405)
		return
	}
	switch action {
	case "get_price":
		app := copPHPString(input["appId"])
		configID, ok := thunderPlatformConfigIDs[app]
		if !ok {
			sendError(w, "平台参数无效", 400)
			return
		}
		raw, err := GetConfigFromDB("sports_config_leidian")
		var config ThunderConfig
		if err != nil || json.Unmarshal([]byte(raw), &config) != nil {
			sendError(w, "未获取到价格配置", 500)
			return
		}
		rate, err := GetUserAddpriceCached(r.Context(), uid)
		if err != nil {
			sendError(w, "获取用户加价失败", 500)
			return
		}
		if rate <= 0 {
			rate = 1
		}
		for _, item := range config.LeidianList {
			if item.ID != configID {
				continue
			}
			price, err := decimal.NewFromString(item.Price)
			if err != nil || !price.IsPositive() {
				break
			}
			price = price.Mul(decimal.NewFromFloat(rate))
			writeJSON(w, 200, map[string]interface{}{"success": true, "code": 200, "message": "查询成功", "data": price.Round(2).StringFixed(2), "unit_price": price.String()})
			return
		}
		sendError(w, "未找到对应的平台配置价格", 400)
	case "get_rule":
		student := copPHPString(input["student_uid"])
		if form, ok := input["form"].(map[string]interface{}); ok {
			student = firstNonEmpty(copPHPString(form["uid"]), student)
		}
		if !thunderPHPStudentUID(student) {
			sendError(w, "学生账号无效", 400)
			return
		}
		a.forward(w, r, action, map[string]interface{}{"uid": student})
	case "order", "orders":
		rows, total, err := a.list(r.Context(), uid, input)
		if err != nil {
			sendError(w, "查询订单失败，请检查查询参数", 400)
			return
		}
		data := make([]map[string]interface{}, 0, len(rows))
		for _, order := range rows {
			data = append(data, thunderPHPOrderData(order))
		}
		page, limit := thunderPHPPagination(input)
		writeJSON(w, 200, map[string]interface{}{"success": true, "code": 200, "message": "查询成功", "data": data, "pagination": map[string]int{"page": page, "limit": limit, "total": total, "last_page": (total + limit - 1) / limit}})
	case "add_order":
		form, ok := input["form"].(map[string]interface{})
		if !ok {
			sendError(w, "订单参数不能为空", 400)
			return
		}
		req, err := thunderPHPAddRequest(form)
		if err != nil {
			sendError(w, err.Error(), 400)
			return
		}
		req.RequestID = copPHPString(input["requestId"])
		if len(req.RequestID) > 120 {
			sendError(w, "请求编号过长", 400)
			return
		}
		a.execute[action](w, thunderPHPRequest(r, req))
	case "get_log", "get_residue_num", "cancel_order", "edit_run_time", "batch_edit_time", "get_auth_link":
		id, err := strconv.ParseInt(copPHPString(input["orderId"]), 10, 64)
		if err != nil || id <= 0 {
			sendError(w, "订单ID无效", 400)
			return
		}
		order, err := a.find(r.Context(), uid, id)
		if err != nil || int64(order.UserID) != uid {
			sendError(w, "您无此订单或订单不存在", 403)
			return
		}
		if action == "cancel_order" {
			a.execute[action](w, thunderPHPRequest(r, map[string]interface{}{"order_id": order.SourceOrderID}))
			return
		}
		payload := map[string]interface{}{"orderId": order.SourceOrderID}
		if action == "edit_run_time" {
			for _, key := range []string{"id", "runTime"} {
				if copPHPString(input[key]) == "" {
					sendError(w, "修改参数不能为空", 400)
					return
				}
				payload[key] = input[key]
			}
			if _, err := time.Parse("2006-01-02 15:04:05", copPHPString(input["runTime"])); err != nil {
				sendError(w, "跑步时间格式错误", 400)
				return
			}
		}
		if action == "batch_edit_time" {
			for _, key := range []string{"startDate", "startTime", "endTime", "weeks"} {
				if copPHPString(input[key]) == "" {
					sendError(w, "修改参数不能为空", 400)
					return
				}
				payload[key] = input[key]
			}
			if _, ok := payload["weeks"].(string); !ok {
				encoded, _ := json.Marshal(payload["weeks"])
				payload["weeks"] = string(encoded)
			}
			if _, err := time.Parse("2006-01-02", copPHPString(input["startDate"])); err != nil {
				sendError(w, "开始日期格式错误", 400)
				return
			}
			start, err := thunderPHPTime(copPHPString(input["startTime"]))
			if err != nil {
				sendError(w, "跑步时间格式错误", 400)
				return
			}
			end, err := thunderPHPTime(copPHPString(input["endTime"]))
			if err != nil || start >= end {
				sendError(w, "结束时间必须晚于开始时间", 400)
				return
			}
			if _, err := thunderPHPWeeks(payload["weeks"]); err != nil {
				sendError(w, err.Error(), 400)
				return
			}
			payload["startTime"], payload["endTime"] = start, end
		}
		a.forward(w, r, action, payload, order)
	default:
		sendError(w, "未知操作", 400)
	}
}

func (a *thunderPHPAdapter) forward(w http.ResponseWriter, r *http.Request, action string, payload map[string]interface{}, orders ...ThunderOrder) {
	raw, err := a.upstream(r.Context(), action, payload)
	if err != nil {
		sendThunderUpstreamError(w, err)
		return
	}
	var result map[string]interface{}
	if json.Unmarshal([]byte(raw), &result) != nil {
		sendError(w, "上游响应异常", 502)
		return
	}
	if action == "batch_edit_time" && len(orders) == 1 {
		weeks, err := thunderPHPWeeks(payload["weeks"])
		if err != nil {
			sendError(w, "上游修改成功，本地跑步周期待同步", 500)
			return
		}
		_, err = db.ExecContext(r.Context(), "UPDATE lx_study_thunder_order SET run_start_date = ?, run_time_period = ?, run_cycle = ? WHERE id = ? AND user_id = ?", copPHPString(payload["startDate"]), copPHPString(payload["startTime"])+" - "+copPHPString(payload["endTime"]), strings.Join(weeks, ","), orders[0].ID, mustGetUID(r))
		if err != nil {
			sendError(w, "上游修改成功，本地订单同步失败", 500)
			return
		}
	}
	delete(result, "msg")
	result["success"], result["code"], result["message"] = true, 200, thunderMessage(raw, "操作成功")
	if action == "get_residue_num" {
		count := NewThunderPlatformAdapter().ParseRefundCountFloat(raw)
		if count < 0 {
			sendError(w, "上游未返回有效剩余次数", 502)
			return
		}
		result["residue_num"] = int(count)
	}
	writeJSON(w, 200, result)
}

func thunderPHPAddRequest(form map[string]interface{}) (ThunderAddOrderRequest, error) {
	req := ThunderAddOrderRequest{UID: copPHPString(form["uid"]), AppID: copPHPString(form["appId"]), ZoneID: copPHPString(form["zoneId"]), ZoneName: copPHPString(form["zoneName"]), StartDate: copPHPString(form["startDate"]), Mile: copPHPString(form["mile"]), RunTime: copPHPString(form["runTime"]), Days: copPHPString(form["days"]), SchoolName: copPHPString(form["schoolName"])}
	req.CustomTime = copPHPString(form["customTime"]) == "1" || copPHPString(form["customTime"]) == "true"
	if !thunderPHPStudentUID(req.UID) {
		return req, errors.New("学生账号格式不正确")
	}
	if _, ok := thunderPlatformConfigIDs[req.AppID]; !ok {
		return req, errors.New("平台参数无效")
	}
	if n, err := strconv.Atoi(req.ZoneID); err != nil || n < 1 || n > 2147483647 {
		return req, errors.New("跑区ID无效")
	}
	if req.ZoneName == "" || len([]rune(req.ZoneName)) > 200 || len([]rune(req.SchoolName)) > 200 {
		return req, errors.New("跑区名称或学校名称无效")
	}
	if n, err := strconv.Atoi(req.Days); err != nil || n < 1 || n > 100 {
		return req, errors.New("下单次数无效")
	}
	if n, err := decimal.NewFromString(req.Mile); err != nil || n.LessThan(decimal.NewFromInt(1)) || n.GreaterThan(decimal.NewFromInt(10)) || !n.Equal(n.Round(1)) {
		return req, errors.New("每日里程需为1至10公里，最多一位小数")
	}
	var err error
	req.Weeks, err = thunderPHPWeeks(form["weeks"])
	if err != nil {
		return req, err
	}
	if _, err := time.Parse("2006-01-02", req.StartDate); err != nil {
		return req, errors.New("开始日期格式错误")
	}
	period := strings.Split(req.RunTime, "-")
	if len(period) != 2 {
		return req, errors.New("跑步时间无效")
	}
	start, err := thunderPHPTime(strings.TrimSpace(period[0]))
	if err != nil {
		return req, err
	}
	end, err := thunderPHPTime(strings.TrimSpace(period[1]))
	if err != nil || start >= end {
		return req, errors.New("结束时间必须晚于开始时间")
	}
	req.RunTime = start + " - " + end
	return req, nil
}

func thunderPHPStudentUID(text string) bool {
	if len(text) == 0 || len(text) > 32 {
		return false
	}
	for _, value := range text {
		if value < '0' || value > '9' {
			return false
		}
	}
	return true
}

func thunderPHPTime(text string) (string, error) {
	layout := "15:04:05"
	if len(text) == 5 {
		layout = "15:04"
	}
	parsed, err := time.Parse(layout, text)
	if err != nil {
		return "", errors.New("跑步时间格式错误")
	}
	return parsed.Format("15:04:05"), nil
}

func thunderPHPWeeks(value interface{}) ([]string, error) {
	encoded, _ := json.Marshal(value)
	if text, ok := value.(string); ok {
		encoded = []byte(text)
	}
	var weeks []interface{}
	if json.Unmarshal(encoded, &weeks) != nil || len(weeks) == 0 || len(weeks) > 7 {
		return nil, errors.New("请选择有效跑步周天")
	}
	result := []string{}
	seen := map[int]bool{}
	for _, value := range weeks {
		n, err := strconv.Atoi(copPHPString(value))
		if err != nil || n < 1 || n > 7 || seen[n] {
			return nil, errors.New("跑步周期无效")
		}
		seen[n] = true
		result = append(result, strconv.Itoa(n))
	}
	return result, nil
}

const thunderPHPColumns = "id, source_order_id, user_uid, user_id, platform_id, run_count, run_distance, zone_name, zone_id, run_start_date, run_time_period, run_cycle, order_status, order_amount, create_time"

func findThunderPHPOrder(ctx context.Context, uid, id int64) (ThunderOrder, error) {
	var order ThunderOrder
	err := db.GetContext(ctx, &order, "SELECT "+thunderPHPColumns+" FROM lx_study_thunder_order WHERE id = ? AND user_id = ? LIMIT 1", id, uid)
	return order, err
}

func thunderPHPPagination(input map[string]interface{}) (int, int) {
	page, _ := strconv.Atoi(copPHPString(input["page"]))
	limit, _ := strconv.Atoi(copPHPString(input["limit"]))
	if page < 1 {
		page = 1
	}
	if page > 100000 {
		page = 100000
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 500 {
		limit = 500
	}
	return page, limit
}

func listThunderPHPOrders(ctx context.Context, uid int64, input map[string]interface{}) ([]ThunderOrder, int, error) {
	where, args := " WHERE user_id = ?", []interface{}{uid}
	if keyword := copPHPString(input["keywords"]); keyword != "" {
		field := map[string]string{"1": "id", "2": "user_uid", "3": "user_id"}[firstNonEmpty(copPHPString(input["type"]), "1")]
		if field == "" {
			return nil, 0, errors.New("invalid search field")
		}
		where += " AND " + field + " = ?"
		args = append(args, keyword)
	}
	page, limit := thunderPHPPagination(input)
	var total int
	if err := db.GetContext(ctx, &total, "SELECT COUNT(*) FROM lx_study_thunder_order"+where, args...); err != nil {
		return nil, 0, err
	}
	rows := []ThunderOrder{}
	err := db.SelectContext(ctx, &rows, "SELECT "+thunderPHPColumns+" FROM lx_study_thunder_order"+where+" ORDER BY id DESC LIMIT ? OFFSET ?", append(args, limit, (page-1)*limit)...)
	return rows, total, err
}

func thunderPHPOrderData(order ThunderOrder) map[string]interface{} {
	weeks := []int{}
	for _, text := range strings.Split(order.RunCycle, ",") {
		if n, err := strconv.Atoi(text); err == nil {
			weeks = append(weeks, n)
		}
	}
	return map[string]interface{}{"id": order.ID, "uid": order.UserUid, "app_id": order.PlatformID, "days": order.RunCount, "mile": order.RunDistance, "zone_name": order.ZoneName, "zone_id": order.ZoneID, "start_date": order.RunStartDate, "run_time": order.RunTimePeriod, "run_week": weeks, "status": order.OrderStatus, "fees": order.OrderAmount, "created_at": order.CreateTime}
}
