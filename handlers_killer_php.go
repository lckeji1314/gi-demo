package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/tidwall/gjson"
)

// The PHP endpoint uses the existing dock account, IP policy and billing handlers.
func registerKillerDockEndpoints(router chi.Router) {
	handler := killerPHPAuthMiddleware(newKillerPHPHandler())
	router.Get("/api.php", handler.ServeHTTP)
	router.Post("/api.php", handler.ServeHTTP)
}

func killerPHPAuthMiddleware(next http.Handler) http.Handler {
	auth := apiKeyWebAuthMiddleware(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		input, err := killerPHPInput(r)
		if err != nil {
			sendError(w, "请求参数格式错误", 400)
			return
		}
		for _, pair := range [][2]string{{"uid", "login_uid"}, {"key", "login_key"}} {
			if value := copPHPString(input[pair[1]]); value != "" {
				input[pair[0]] = value
			}
		}
		body, _ := json.Marshal(input)
		request := r.Clone(r.Context())
		request.Body = io.NopCloser(bytes.NewReader(body))
		request.ContentLength = int64(len(body))
		request.Header.Set("Content-Type", "application/json")
		request.Form, request.PostForm = nil, nil
		auth.ServeHTTP(w, request)
	})
}

func killerPHPInput(r *http.Request) (map[string]interface{}, error) {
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
	} else {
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
		for key, values := range r.PostForm {
			if len(values) == 0 {
				continue
			}
			field := strings.TrimPrefix(key, "form[")
			field = strings.TrimSuffix(field, "]")
			if strings.HasPrefix(key, "form[") && (field == "uid" || field == "key" || field == "login_uid" || field == "login_key") {
				continue
			}
			if key == "ids[]" || (strings.HasPrefix(key, "ids[") && strings.HasSuffix(key, "]")) {
				ids, _ := input["ids"].([]string)
				input["ids"] = append(ids, values...)
			} else if key == "run_week[]" || key == "form[run_week][]" {
				input["run_week"] = values
			} else if strings.HasPrefix(key, "form[run_week][") || strings.HasPrefix(key, "run_week[") {
				prefix := "run_week["
				if strings.HasPrefix(key, "form[") {
					prefix = "form[run_week]["
				}
				index, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(key, prefix), "]"))
				if err != nil || index < 0 || index > 6 {
					return nil, errors.New("invalid weekday index")
				}
				indexed, _ := input["__week"].(map[int]string)
				if indexed == nil {
					indexed = map[int]string{}
				}
				indexed[index] = values[len(values)-1]
				input["__week"] = indexed
			} else {
				input[field] = values[len(values)-1]
			}
		}
		if indexed, ok := input["__week"].(map[int]string); ok {
			keys := make([]int, 0, len(indexed))
			for key := range indexed {
				keys = append(keys, key)
			}
			sort.Ints(keys)
			week := make([]string, 0, len(keys))
			for _, key := range keys {
				week = append(week, indexed[key])
			}
			input["run_week"] = week
			delete(input, "__week")
		}
	}
	if form, ok := input["form"].(map[string]interface{}); ok {
		for key, value := range form {
			// Credentials always belong to the envelope, never to an order form.
			if key != "uid" && key != "key" && key != "login_uid" && key != "login_key" {
				input[key] = value
			}
		}
		delete(input, "form")
	}
	return input, nil
}

type killerPHPAdapter struct {
	find    func(context.Context, int64, int64) (KillerOrderRow, error)
	list    func(context.Context, int64, map[string]interface{}) ([]KillerOrderRow, int, error)
	execute map[string]http.HandlerFunc
}

func newKillerPHPHandler() http.Handler {
	return &killerPHPAdapter{find: findKillerPHPOrder, list: listKillerPHPOrders, execute: map[string]http.HandlerFunc{
		"get_school": getKillerSportsConfigHandler, "add": addKillerOrderHandler,
		"edit": editKillerOrderHandler, "refund": refundYdsjOrderHandler, "sync_order": killerSyncOrderHandler,
		"check_order":  getKillerOrderDetailHandler,
		"order_status": killerBatchStatusHandler,
	}}
}

func (a *killerPHPAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	if uid <= 0 {
		sendError(w, "请先通过 UID/KEY 鉴权", 401)
		return
	}
	input, err := killerPHPInput(r)
	if err != nil {
		sendError(w, "请求参数格式错误", 400)
		return
	}
	action := r.URL.Query().Get("act")
	if action == "" {
		action = copPHPString(input["act"])
	}
	if killerIsWriteAction(action) && r.Method != http.MethodPost {
		sendError(w, "该操作仅支持 POST 请求", 405)
		return
	}
	for _, key := range []string{"uid", "key", "login_uid", "login_key", "admin", "token", "act"} {
		delete(input, key)
	}
	switch action {
	case "order_status":
		ids, err := killerParseIDs(input["ids"])
		if err != nil {
			sendError(w, err.Error(), 400)
			return
		}
		input["ids"] = ids
	case "orders":
		rows, total, err := a.list(r.Context(), uid, input)
		if err != nil {
			sendError(w, "查询订单失败，请检查查询参数", 400)
			return
		}
		data := make([]map[string]interface{}, 0, len(rows))
		for _, order := range rows {
			data = append(data, killerPHPOrderData(order))
		}
		writeJSON(w, 200, map[string]interface{}{"success": true, "code": 200, "message": "获取成功", "data": data, "count": total})
		return
	case "edit", "refund", "sync_order", "check_order":
		id, err := strconv.ParseInt(copPHPString(input["id"]), 10, 64)
		if err != nil || id <= 0 {
			sendError(w, "订单ID无效", 400)
			return
		}
		order, err := a.find(r.Context(), uid, id)
		if err != nil || order.UID != uid {
			sendError(w, "您无此订单或订单不存在", 403)
			return
		}
		if action == "check_order" {
			data := killerPHPOrderData(order)
			request := r.Clone(r.Context())
			query := request.URL.Query()
			query.Set("id", strconv.FormatInt(order.ID, 10))
			request.URL.RawQuery = query.Encode()
			response := &copPHPBufferedResponse{header: make(http.Header), parent: w}
			a.execute["check_order"](response, request)
			var detail struct {
				Message string
				Success bool
				Data    map[string]interface{}
			}
			message := "获取成功"
			if json.Unmarshal(response.body.Bytes(), &detail) == nil && detail.Success {
				message = killerSuccessMessage(detail.Message, message)
				for _, field := range []string{"info", "tmp_info", "is_run", "is_run_text", "run_week", "remote_status", "status_text", "status_content", "upstream_order_status", "fresh", "receipt_source", "status_updated_at", "progress_fresh", "progress_order_id", "progress_info", "cached_progress_info", "progress_source", "progress_updated_at", "detail_format"} {
					if value, exists := detail.Data[field]; exists {
						data[field] = value
					}
				}
			}
			sendSuccess(w, data, message)
			return
		}
		input["id"] = order.ID
		if action == "sync_order" {
			input["order_id"] = order.ID
		}
		if action == "edit" {
			// Account and type identify the paid order and cannot be changed by a child site.
			if user := copPHPString(input["user"]); user != "" && user != order.User {
				sendError(w, "不支持修改订单账号", 400)
				return
			}
			if rt := copPHPString(input["run_type"]); rt != "" && rt != strconv.Itoa(order.RunType) {
				sendError(w, "不支持修改跑步类型", 400)
				return
			}
			if copPHPString(input["pass"]) == "" {
				input["pass"] = order.Pass
			}
			if _, ok := input["run_week"]; !ok {
				input["run_week"] = parseKillerRunWeek(order.RunWeekRaw)
			}
		}
	case "add", "get_school":
	default:
		sendError(w, "未知操作", 400)
		return
	}
	if action == "add" || action == "edit" {
		for _, key := range []string{"run_type", "is_run"} {
			if value, exists := input[key]; exists {
				n, err := strconv.Atoi(copPHPString(value))
				max := 3
				if key == "is_run" {
					max = 1
				}
				if err != nil || n < 0 || n > max {
					sendError(w, "跑步类型或运行状态无效", 400)
					return
				}
				input[key] = n
			}
		}
		if value, exists := input["run_week"]; exists {
			encoded, _ := json.Marshal(value)
			week, err := killerParseRemoteWeek(gjson.Parse(string(encoded)))
			if err != nil || len(week) == 0 {
				sendError(w, "请选择有效跑步周天", 400)
				return
			}
			input["run_week"] = week
		}
		for _, key := range []string{"user", "pass", "school", "distance", "start_hour", "start_minute", "end_hour", "end_minute", "remarks"} {
			if value, exists := input[key]; exists {
				input[key] = copPHPString(value)
			}
		}
	}
	body, _ := json.Marshal(input)
	request := r.Clone(r.Context())
	request.Body = io.NopCloser(bytes.NewReader(body))
	request.ContentLength = int64(len(body))
	request.Header.Set("Content-Type", "application/json")
	response := &copPHPBufferedResponse{header: make(http.Header), parent: w}
	a.execute[action](response, request)
	var envelope APIResponse
	if json.Unmarshal(response.body.Bytes(), &envelope) != nil {
		sendError(w, "操作失败", 500)
		return
	}
	if !envelope.Success {
		message := strings.TrimSpace(envelope.Message)
		if message == "" || killerSensitiveMessage.MatchString(message) {
			message = "操作失败，请稍后重试"
		}
		if gjson.GetBytes(response.body.Bytes(), "uncertain").Bool() {
			writeJSON(w, 400, map[string]interface{}{"success": false, "code": 400, "message": message, "uncertain": true})
			return
		}
		sendError(w, message, envelope.Code)
		return
	}
	sendSuccess(w, envelope.Data, envelope.Message)
}

const killerPHPColumns = "id, uid, COALESCE(yid, '') AS yid, school, user, pass, distance, is_run, run_type, start_hour, start_minute, end_hour, end_minute, run_week, status, COALESCE(remarks, '') AS remarks, fees, COALESCE(real_fees, '') AS real_fees, COALESCE(refund_money, '') AS refund_money, addtime, COALESCE(info, '') AS info, COALESCE(tmp_info, '') AS tmp_info, addprice, COALESCE(remote_status,'') AS remote_status, COALESCE(DATE_FORMAT(progress_updated_at,'%Y-%m-%d %H:%i:%s'),'') AS progress_updated_at, COALESCE(upstream_order_status,'') AS upstream_order_status, COALESCE(status_content,'') AS status_content, COALESCE(DATE_FORMAT(status_updated_at,'%Y-%m-%d %H:%i:%s'),'') AS status_updated_at"

func findKillerPHPOrder(ctx context.Context, uid, id int64) (KillerOrderRow, error) {
	var order KillerOrderRow
	err := db.GetContext(ctx, &order, "SELECT "+killerPHPColumns+" FROM lc_study_killer_order WHERE id = ? AND uid = ? LIMIT 1", id, uid)
	return order, err
}

func listKillerPHPOrders(ctx context.Context, uid int64, input map[string]interface{}) ([]KillerOrderRow, int, error) {
	where, args := " WHERE uid = ?", []interface{}{uid}
	if keyword := copPHPString(input["keywords"]); keyword != "" {
		column := map[string]string{"1": "id", "2": "user", "3": "pass", "4": "uid"}[copPHPString(input["type"])]
		if column == "" {
			return nil, 0, errors.New("invalid search field")
		}
		where += " AND " + column + " = ?"
		args = append(args, keyword)
	}
	for _, field := range []string{"id", "run_type", "status"} {
		if value := copPHPString(input[field]); value != "" {
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return nil, 0, errors.New("invalid numeric filter")
			}
			where += " AND " + field + " = ?"
			args = append(args, n)
		}
	}
	page, _ := strconv.Atoi(copPHPString(input["page"]))
	limit, _ := strconv.Atoi(copPHPString(input["limit"]))
	if page < 1 {
		page = 1
	}
	if page > 1000000 {
		page = 1000000
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 500 {
		limit = 500
	}
	var count int
	if err := db.GetContext(ctx, &count, "SELECT COUNT(*) FROM lc_study_killer_order"+where, args...); err != nil {
		return nil, 0, err
	}
	rows := make([]KillerOrderRow, 0)
	err := db.SelectContext(ctx, &rows, "SELECT "+killerPHPColumns+" FROM lc_study_killer_order"+where+" ORDER BY id DESC LIMIT ? OFFSET ?", append(args, limit, (page-1)*limit)...)
	return rows, count, err
}

func killerPHPOrderData(order KillerOrderRow) map[string]interface{} {
	encoded, _ := json.Marshal(order)
	var data map[string]interface{}
	_ = json.Unmarshal(encoded, &data)
	delete(data, "yid")
	delete(data, "uid")
	data["id"] = order.ID
	data["pass"] = ""
	week := parseKillerRunWeek(order.RunWeekRaw)
	if week == nil {
		week = []int{}
	}
	data["run_week"] = week
	view := killerLocalView(order)
	encoded, _ = json.Marshal(view)
	var fields map[string]interface{}
	_ = json.Unmarshal(encoded, &fields)
	for key, value := range fields {
		data[key] = value
	}
	// Older refund workers recorded the credited amount only in this exact receipt.
	if order.Status == 4 && strings.TrimSpace(order.RefundMoney) == "" {
		if match := killerPHPRefundReceipt.FindStringSubmatch(strings.TrimSpace(order.Remarks)); len(match) == 2 {
			data["refund_money"] = match[1]
		}
	}
	return data
}

var killerPHPRefundReceipt = regexp.MustCompile(`^退款金额: ([0-9]+(?:\.[0-9]+)?)元$`)
