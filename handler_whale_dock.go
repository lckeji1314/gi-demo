package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/tidwall/gjson"
)

// W keeps its action vocabulary; billing, refunds and upstream calls use the
// same handlers as the website. API credentials never grant administrator access.
func registerWhaleDockEndpoints(router chi.Router) {
	handler := whaleDockAuthMiddleware(http.HandlerFunc(whaleDockHandler))
	router.Get("/w_api.php", handler.ServeHTTP)
	router.Post("/w_api.php", handler.ServeHTTP)
}

type whaleDockInputKey struct{}
type whaleDockProjectKey struct{}

// Keep the forwarding contract of the original W PHP package. In particular,
// task changes identify a task directly and do not require an order ID.
var whaleDockForwardAction = regexp.MustCompile(`^\w+/((\w+_order/change)|(\w+_order/refund/cnt)|(run_task/(view|change|delay))|(student/view/info/)|(student/update/run_rule)|(agg_order/change)|(zone/)|(school/view)|(search_tip)|(point/component/custom/view)|(student/sq/phone/sms/fetch)|(student/check))`)

type whaleDockInputData struct {
	action   string
	values   map[string]interface{}
	uid, key string
}

func whaleDockAuthMiddleware(next http.Handler) http.Handler {
	auth := apiKeyWebAuthMiddleware(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		input, err := whaleDockInput(r)
		if err != nil {
			sendError(w, "请求参数格式错误", 400)
			return
		}
		ctx := context.WithValue(r.Context(), whaleDockInputKey{}, input)
		// The shared middleware sees only credentials. A student's business uid
		// stays in input.values even when the request has uid/key in the URL.
		request := r.Clone(ctx)
		body, _ := json.Marshal(map[string]string{"uid": input.uid, "key": input.key})
		request.Body = io.NopCloser(bytes.NewReader(body))
		request.ContentLength = int64(len(body))
		request.Header.Set("Content-Type", "application/json")
		auth.ServeHTTP(w, request)
	})
}

func whaleDockInput(r *http.Request) (whaleDockInputData, error) {
	query := r.URL.Query()
	body := map[string]interface{}{}
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		decoder := json.NewDecoder(r.Body)
		decoder.UseNumber()
		if err := decoder.Decode(&body); (err != nil && err != io.EOF) || body == nil {
			return whaleDockInputData{}, errors.New("invalid JSON object")
		}
		var extra interface{}
		if err := decoder.Decode(&extra); err != io.EOF {
			return whaleDockInputData{}, errors.New("unexpected JSON suffix")
		}
	} else {
		if strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
			if err := r.ParseMultipartForm(64 << 10); err != nil {
				return whaleDockInputData{}, err
			}
			if r.MultipartForm != nil {
				defer r.MultipartForm.RemoveAll()
			}
		} else if err := r.ParseForm(); err != nil {
			return whaleDockInputData{}, err
		}
		for key, values := range r.PostForm {
			if len(values) > 0 {
				body[key] = values[len(values)-1]
			}
		}
	}
	input := whaleDockInputData{values: map[string]interface{}{}}
	for key, values := range query {
		if len(values) > 0 {
			input.values[key] = values[len(values)-1]
		}
	}
	for key, value := range body {
		input.values[key] = value
	}
	input.action = strings.Trim(strings.ReplaceAll(firstNonEmpty(query.Get("act"), copPHPString(body["act"])), "-", "/"), "/")
	if input.action == "" {
		return input, errors.New("invalid action")
	}

	// Explicit login_* fields also support a flat business uid in GET/form.
	explicit := copPHPString(input.values["login_uid"]) != "" || copPHPString(input.values["login_key"]) != ""
	queryAuth := query.Has("uid") || query.Has("key")
	if explicit {
		input.uid, input.key = copPHPString(input.values["login_uid"]), copPHPString(input.values["login_key"])
	} else if queryAuth {
		input.uid, input.key = query.Get("uid"), query.Get("key")
		if _, exists := body["uid"]; !exists {
			delete(input.values, "uid")
		}
	} else {
		input.uid, input.key = copPHPString(body["uid"]), copPHPString(body["key"])
		delete(input.values, "uid")
	}
	for _, key := range []string{"act", "key", "login_uid", "login_key", "admin", "token"} {
		delete(input.values, key)
	}
	if value := firstNonEmpty(copPHPString(input.values["lp_uid"]), copPHPString(input.values["student_uid"])); value != "" && !whaleDockForwardAction.MatchString(input.action) {
		input.values["uid"] = value
	}
	for _, key := range []string{"form", "task_list", "customs", "paths", "gt_params"} {
		if whaleDockForwardAction.MatchString(input.action) {
			break
		}
		if raw, ok := input.values[key].(string); ok {
			var decoded interface{}
			decoder := json.NewDecoder(strings.NewReader(raw))
			decoder.UseNumber()
			if decoder.Decode(&decoded) == nil {
				input.values[key] = decoded
			}
		}
	}
	return input, nil
}

type whaleDockAdapter struct {
	config  func() (WhaleGroupConfig, error)
	find    func(context.Context, int64, string, map[string]interface{}) (WhaleOrder, error)
	list    func(context.Context, int64, map[string]interface{}, WhaleGroupConfig) ([]WhaleOrder, int, error)
	update  func(context.Context, WhaleOrder) error
	execute func(http.ResponseWriter, *http.Request, string, map[string]interface{})
}

func whaleDockHandler(w http.ResponseWriter, r *http.Request) {
	a := whaleDockAdapter{config: whaleDockConfig, find: findWhaleDockOrder, list: listWhaleDockOrders, update: updateWhaleDockOrder, execute: whaleDockExecute}
	a.ServeHTTP(w, r)
}

func (a *whaleDockAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	input, ok := r.Context().Value(whaleDockInputKey{}).(whaleDockInputData)
	if !ok || mustGetUID(r) <= 0 {
		sendError(w, "请先通过 UID/KEY 鉴权", 401)
		return
	}
	action, values := input.action, input.values
	if action == "myauth/choice/const" {
		whaleChoiceConstHandler(w, r)
		return
	}
	platform, suffix, supported := whaleDockPlatformAction(action)
	orderAction := strings.HasPrefix(action, "order/agg_order/")
	if action == "order/agg_order/resume" {
		sendError(w, "Go 订单没有待重提状态，请先查单确认结果，勿重复下单", 409)
		return
	}
	forward := whaleDockForwardAction.MatchString(action) || action == "myauth/notice_read/view"
	if !forward && !supported && !orderAction && action != "myauth/user/info" {
		sendError(w, "不支持的鲸鱼接口", 404)
		return
	}
	config, err := a.config()
	if err != nil {
		sendError(w, "鲸鱼配置获取失败", 500)
		return
	}
	if action == "myauth/user/info" {
		addprice, err := GetUserAddpriceCached(r.Context(), mustGetUID(r))
		if err != nil {
			sendError(w, "用户价格获取失败", 500)
			return
		}
		if addprice <= 0 {
			addprice = 1
		}
		prices := []interface{}{}
		for _, item := range config.WhaleList {
			if !item.Enabled || item.SourceID == "" {
				continue
			}
			price, _ := item.priceWithUserAddprice(addprice).Float64()
			prices = append(prices, map[string]interface{}{"app": whaleDockAppData(item), "cac_type": item.CalcType, "price": price})
		}
		sendSuccess(w, map[string]interface{}{"user_id": mustGetUID(r), "nickname": mustGetUID(r), "prices": prices, "groups": []string{"Place"}}, "获取成功")
		return
	}
	if action == "order/agg_order/view" {
		rows, total, err := a.list(r.Context(), mustGetUID(r), values, config)
		if err != nil {
			if errors.Is(err, errWhaleDockInput) {
				sendError(w, "查询参数无效", 400)
			} else {
				sendError(w, "查询订单失败", 500)
			}
			return
		}
		list := make([]interface{}, 0, len(rows))
		for _, row := range rows {
			list = append(list, whaleDockOrderData(row, whaleDockItem(config, row.Platform, "")))
		}
		sendSuccess(w, map[string]interface{}{"list": list, "total": total}, "获取成功")
		return
	}
	if forward {
		appID := copPHPString(values["app_id"])
		var item whaleItemDB
		if appID != "" && appID != "0" {
			item = whaleDockItem(config, "", appID)
		} else {
			if action == "myauth/notice_read/view" || copPHPString(values["agg_order_id"]) == "" {
				sendError(w, "缺少app_id参数", 400)
				return
			}
			order, err := a.find(r.Context(), mustGetUID(r), "", map[string]interface{}{"agg_order_id": values["agg_order_id"]})
			if err != nil || int64(order.UID) != mustGetUID(r) {
				sendError(w, "订单不存在", 400)
				return
			}
			item = whaleDockItem(config, order.Platform, "")
		}
		if item.Code == "" {
			sendError(w, "项目不存在", 400)
			return
		}
		values["app_id"] = item.SourceID
		request := r.WithContext(context.WithValue(r.Context(), whaleDockProjectKey{}, item))
		buffer := &copPHPBufferedResponse{parent: w, header: make(http.Header)}
		a.execute(buffer, request, action, values)
		result := gjson.ParseBytes(buffer.body.Bytes())
		remote := result.Get("data")
		if aggregate := remote.Get("agg_order"); aggregate.IsObject() {
			remote = aggregate
		}
		if aggregateID := remote.Get("agg_order_id").String(); result.Get("success").Bool() && aggregateID != "" && a.find != nil && a.update != nil {
			// The original package refreshes an existing local order when the
			// source returns a complete aggregate. This never gates forwarding.
			order, lookupErr := a.find(r.Context(), mustGetUID(r), "", map[string]interface{}{"agg_order_id": aggregateID})
			if lookupErr == nil && int64(order.UID) == mustGetUID(r) {
				if sub := remote.Get("sub_order"); sub.IsObject() {
					order.SubOrder = []byte(sub.Raw)
				}
				if status := remote.Get("status"); status.Exists() {
					order.StatusDisplay = status.String()
				}
				if pause := remote.Get("pause"); pause.Exists() {
					order.Pause = 1
					if pause.Bool() {
						order.Pause = 0
					}
				}
				if updateErr := a.update(r.Context(), order); updateErr != nil {
					log.Printf("W API local order refresh failed for order %d: %v", order.ID, updateErr)
				}
			}
		}
		buffer.copyTo(w)
		return
	}
	needsOrder := orderAction || suffix == platform+"_order/refund"
	var order WhaleOrder
	if needsOrder {
		order, err = a.find(r.Context(), mustGetUID(r), platform, values)
		if err != nil || int64(order.UID) != mustGetUID(r) || (platform != "" && order.Platform != platform) {
			sendError(w, "您无此订单或订单不存在", 403)
			return
		}
		platform = order.Platform
		field := getWhaleSportPlatform(platform).OrderIDParam
		childID := gjson.GetBytes(order.SubOrder, field).String()
		values["agg_order_id"], values["id"], values["bdlp_order_id"], values[field] = order.AggOrderID, order.ID, childID, childID
	}
	item := whaleDockItem(config, platform, copPHPString(values["app_id"]))
	if (platform != "" && item.Code == "") || (!needsOrder && platform != "" && (!item.Enabled || item.SourceID == "")) {
		sendError(w, "项目不存在、未启用或项目编号不匹配", 400)
		return
	}
	if suffix == platform+"_order/add" {
		form := values
		if v, exists := values["form"]; exists {
			var valid bool
			form, valid = v.(map[string]interface{})
			if !valid {
				sendError(w, "订单参数格式错误", 400)
				return
			}
		}
		if appID := copPHPString(values["app_id"]); appID == "" || appID == "0" || strings.TrimSpace(copPHPString(form["a_account"])) == "" {
			sendParamError(w, "缺少必填参数", "app_id", "a_account")
			return
		}
		form = whaleDockNormalizeAddForm(platform, form)
		values = map[string]interface{}{"form": form}
	}
	buffer := &copPHPBufferedResponse{parent: w, header: make(http.Header)}
	a.execute(buffer, r, action, values)
	var response struct {
		Success bool
		Code    int
		Message string
		Data    json.RawMessage
	}
	if json.Unmarshal(buffer.body.Bytes(), &response) != nil {
		sendError(w, "接口返回格式错误", 502)
		return
	}
	if !response.Success || response.Code != 200 {
		buffer.copyTo(w)
		return
	}
	// Only aggregate responses are adapted. Task/student payloads keep the
	// upstream business shape, including captcha flags and task pagination.
	if needsOrder && (action == "order/agg_order/sync" || suffix == platform+"_order/refund") {
		updated, err := a.find(r.Context(), mustGetUID(r), platform, map[string]interface{}{"agg_order_id": order.AggOrderID})
		if err != nil {
			sendError(w, "上游操作已完成，本地订单查询失败，请勿重复操作", 500)
			return
		}
		data := whaleDockOrderData(updated, item)
		if suffix == platform+"_order/refund" {
			var result map[string]interface{}
			if json.Unmarshal(response.Data, &result) != nil || result == nil {
				result = map[string]interface{}{}
			}
			result["agg_order"] = data
			sendSuccess(w, result, response.Message)
		} else {
			sendSuccess(w, data, response.Message)
		}
		return
	}
	buffer.copyTo(w)
}

func whaleDockPlatformAction(action string) (string, string, bool) {
	parts := strings.SplitN(action, "/", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	switch parts[0] {
	case "bdlp", "keep", "ymty", "yyd", "gd", "ypsj", "xbd", "sdxy", "ydsjxy":
		return parts[0], parts[1], true
	}
	return "", "", false
}

func whaleDockNormalizeAddForm(platform string, form map[string]interface{}) map[string]interface{} {
	result := make(map[string]interface{}, len(form))
	for key, value := range form {
		result[key] = value
	}
	aliases := map[string]string{"school_name": "a_school", "password": "a_password"}
	switch platform {
	case "bdlp":
		aliases["uid"] = "a_account"
	case "yyd":
		aliases["number"] = "a_account"
	case "ydsjxy":
		aliases["uk"] = "a_account"
	default:
		aliases["phone"] = "a_account"
	}
	for target, source := range aliases {
		if copPHPString(result[target]) == "" && copPHPString(result[source]) != "" {
			result[target] = result[source]
		}
	}
	if platform == "ymty" || platform == "yyd" {
		if copPHPString(result["zone_name"]) == "" {
			result["zone_name"] = result["school_name"]
		}
	}
	return result
}

func whaleDockExecute(w http.ResponseWriter, r *http.Request, action string, values map[string]interface{}) {
	if whaleDockForwardAction.MatchString(action) || action == "myauth/notice_read/view" {
		item, ok := r.Context().Value(whaleDockProjectKey{}).(whaleItemDB)
		if !ok {
			sendError(w, "项目不存在", 400)
			return
		}
		runtime, err := getWhaleUpstreamRuntime(r.Context(), item.Code)
		if err != nil {
			sendError(w, "货源配置获取失败", 500)
			return
		}
		runtime.Item = item
		runtime.EnabledSource = item.EnabledSource
		if action == "myauth/notice_read/view" && runtime.EnabledSource {
			delete(values, "app_id")
		}
		var raw []byte
		if r.Method == http.MethodGet {
			params := url.Values{}
			for key, value := range values {
				params.Set(key, copPHPString(value))
			}
			raw, err = callBdlpAPI(r.Context(), runtime.Token, buildWhaleURL(runtime, "/"+action, params), runtime.EnabledSource)
		} else {
			raw, err = whalePostJSON(r.Context(), runtime.Token, buildWhaleURL(runtime, "/"+action, nil), values, runtime.EnabledSource)
		}
		if err != nil {
			status := whaleAPIHTTPStatus(err, http.StatusBadGateway)
			var apiErr *whaleAPIError
			if errors.As(err, &apiErr) {
				result := gjson.Parse(apiErr.Raw)
				if code, valid := parseWhaleCode(result.Get("code")); valid {
					if !result.Get("success").Exists() && code > 0 && code&256 != 0 &&
						(strings.HasPrefix(action, "ymty/student/") || strings.HasPrefix(action, "ydsjxy/student/")) {
						data, ok := result.Get("data").Value().(map[string]interface{})
						if !ok {
							data = map[string]interface{}{}
						}
						data["requireCaptcha"] = true
						sendSuccess(w, data, whaleMessageFromRaw(apiErr.Raw, "请完成验证码验证"))
						return
					}
					if code >= 400 && code <= 599 {
						status = int(code)
					}
				}
				if data := result.Get("data"); data.Exists() {
					once := &upstreamErrorResponseWriter{ResponseWriter: w}
					recordUpstreamResponseError(once, err)
					sendError(once, upstreamErrorMessage(err, "操作失败"), status, data.Value())
					return
				}
			}
			sendUpstreamError(w, err, "操作失败", status)
			return
		}
		sendWhaleDataResponse(w, raw)
		return
	}
	platform, suffix, _ := whaleDockPlatformAction(action)
	var handler http.HandlerFunc
	switch action {
	case "order/agg_order/sync":
		handler = syncWhaleOrderHandler
	}
	if handler == nil {
		switch suffix {
		case platform + "_order/add":
			handler = func(w http.ResponseWriter, r *http.Request) { whaleAddOrderHandler(w, r, platform) }
		case platform + "_order/refund":
			handler = func(w http.ResponseWriter, r *http.Request) { whaleRefundOrderHandler(w, r, platform) }
		case "student/login/captcha":
			if platform == "ymty" {
				handler = whaleYmtyLoginCaptchaHandler
			}
		case "student/login/gt":
			if platform == "ydsjxy" {
				handler = whaleYdsjxyGetGTHandler
			}
		}
	}
	if handler == nil {
		sendError(w, "不支持的鲸鱼接口", 404)
		return
	}
	payload := make(map[string]interface{}, len(values))
	for key, value := range values {
		payload[key] = value
	}
	// Existing task handlers use string IDs even when W sends JSON numbers.
	for _, key := range []string{"agg_order_id", "bdlp_order_id", "run_task_id", "start_time", "status"} {
		if value, ok := payload[key]; ok {
			payload[key] = copPHPString(value)
		}
	}
	if _, ok := payload["form"]; !ok {
		delete(payload, "app_id")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		sendError(w, "请求参数格式错误", 400)
		return
	}
	request := r.Clone(r.Context())
	request.Method = http.MethodPost
	request.Body = io.NopCloser(bytes.NewReader(body))
	request.ContentLength = int64(len(body))
	request.Header.Set("Content-Type", "application/json")
	request.Form, request.PostForm = nil, nil
	request.URL.RawQuery = ""
	handler(w, request)
}

func whaleDockConfig() (WhaleGroupConfig, error) {
	var config WhaleGroupConfig
	raw, err := GetConfigFromDB("sports_config_whale_group")
	if err != nil {
		return config, err
	}
	err = json.Unmarshal([]byte(raw), &config)
	return config, err
}

func updateWhaleDockOrder(ctx context.Context, order WhaleOrder) error {
	_, err := db.ExecContext(ctx, "UPDATE lc_study_whale_orders SET sub_order = ?, status_display = ?, pause = ? WHERE id = ? AND uid = ?", string(order.SubOrder), order.StatusDisplay, order.Pause, order.ID, order.UID)
	return err
}

func whaleDockItem(config WhaleGroupConfig, platform, appID string) whaleItemDB {
	// Prefer this Go site's app ID. A source ID is accepted only as an
	// unambiguous legacy alias; two layers may reuse numeric identifiers.
	for _, item := range config.WhaleList {
		if platform != "" && item.Code != platform {
			continue
		}
		if appID != "" && appID != item.ID && appID != item.Code {
			continue
		}
		if platform == "" && appID == "" {
			continue
		}
		return item
	}
	var match whaleItemDB
	if appID != "" {
		for _, item := range config.WhaleList {
			if (platform == "" || item.Code == platform) && item.SourceID == appID {
				if match.Code != "" {
					return whaleItemDB{}
				}
				match = item
			}
		}
	}
	return match
}

func whaleDockAppData(item whaleItemDB) map[string]interface{} {
	id := firstNonEmpty(item.ID, item.Code)
	return map[string]interface{}{"app_id": id, "org_app_id": id, "code": item.Code + "_" + item.Name, "name": item.Name, "description": item.Announcement}
}

func whaleDockOrderData(order WhaleOrder, item whaleItemDB) map[string]interface{} {
	var sub interface{}
	if json.Unmarshal(order.SubOrder, &sub) != nil {
		sub = map[string]interface{}{}
	}
	return map[string]interface{}{
		"w_order_id": order.ID, "agg_order_id": order.AggOrderID,
		"user": map[string]interface{}{"nickname": order.UID}, "school": order.SchoolName,
		"account": order.User, "password": order.Pass, "app": whaleDockAppData(item),
		"status": order.StatusDisplay, "num": order.Num, "cost": order.Price,
		"pause": order.Pause == 0, "sub_order": sub, "deleted": false, "created": order.AddTime, "updated": order.AddTime,
	}
}

const whaleDockColumns = "id, uid, platform, agg_order_id, user, COALESCE(pass, '') AS pass, COALESCE(school_name, '') AS school_name, run_type, num, price, status_display, pause, addtime, COALESCE(NULLIF(sub_order, ''), '{}') AS sub_order"

var errWhaleDockInput = errors.New("invalid whale dock input")

func findWhaleDockOrder(ctx context.Context, uid int64, platform string, input map[string]interface{}) (WhaleOrder, error) {
	var order WhaleOrder
	where, args := "uid = ?", []interface{}{uid}
	if platform != "" {
		if _, _, ok := whaleDockPlatformAction(platform + "/order"); !ok {
			return order, errWhaleDockInput
		}
		where += " AND platform = ?"
		args = append(args, platform)
	}
	if agg := copPHPString(input["agg_order_id"]); agg != "" {
		where += " AND agg_order_id = ?"
		args = append(args, agg)
	} else if id := copPHPString(input["w_order_id"]); id != "" {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 {
			return order, errWhaleDockInput
		}
		where += " AND id = ?"
		args = append(args, n)
	} else if platform != "" {
		field := getWhaleSportPlatform(platform).OrderIDParam
		id := firstNonEmpty(copPHPString(input[field]), copPHPString(input["bdlp_order_id"]))
		if id == "" {
			return order, errWhaleDockInput
		}
		where += " AND JSON_UNQUOTE(JSON_EXTRACT(sub_order, ?)) = ?"
		args = append(args, "$."+field, id)
	} else {
		return order, errWhaleDockInput
	}
	var rows []WhaleOrder
	if err := db.SelectContext(ctx, &rows, "SELECT "+whaleDockColumns+" FROM lc_study_whale_orders WHERE "+where+" LIMIT 2", args...); err != nil {
		return order, err
	}
	if len(rows) != 1 {
		return order, sql.ErrNoRows
	}
	return rows[0], nil
}

func listWhaleDockOrders(ctx context.Context, uid int64, input map[string]interface{}, config WhaleGroupConfig) ([]WhaleOrder, int, error) {
	page, limit := 1, 20
	for key, target := range map[string]*int{"page_num": &page, "page_size": &limit} {
		value := copPHPString(input[key])
		if value == "" {
			if key == "page_num" {
				value = copPHPString(input["page"])
			} else {
				value = copPHPString(input["pageSize"])
			}
		}
		if value != "" {
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 {
				n = 1
			}
			*target = n
		}
	}
	where, args := "uid = ?", []interface{}{uid}
	if appID := copPHPString(input["app_id"]); appID != "" {
		item := whaleDockItem(config, "", appID)
		if item.Code == "" {
			return nil, 0, errWhaleDockInput
		}
		where += " AND platform = ?"
		args = append(args, item.Code)
	}
	for field, column := range map[string]string{"uk": "user", "school": "school_name", "status": "status_display", "platform": "platform"} {
		if value := copPHPString(input[field]); value != "" {
			where += " AND " + column + " = ?"
			args = append(args, value)
		}
	}
	if text := copPHPString(input["agg_order_id"]); text != "" {
		ids := strings.Split(text, ",")
		placeholders := make([]string, 0, len(ids))
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			placeholders = append(placeholders, "?")
			args = append(args, id)
		}
		if len(placeholders) > 50 {
			return nil, 0, errWhaleDockInput
		}
		if len(placeholders) == 0 {
			return []WhaleOrder{}, 0, nil
		}
		where += " AND agg_order_id IN (" + strings.Join(placeholders, ",") + ")"
		page, limit = 1, len(placeholders)
	}
	var total int
	if err := db.GetContext(ctx, &total, "SELECT COUNT(*) FROM lc_study_whale_orders WHERE "+where, args...); err != nil {
		return nil, 0, err
	}
	rows := []WhaleOrder{}
	args = append(args, limit, (page-1)*limit)
	err := db.SelectContext(ctx, &rows, "SELECT "+whaleDockColumns+" FROM lc_study_whale_orders WHERE "+where+" ORDER BY id DESC LIMIT ? OFFSET ?", args...)
	return rows, total, err
}
