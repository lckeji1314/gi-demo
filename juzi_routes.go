package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func registerJuziRoutes(r chi.Router) {
	r.Get("/projects", jzProjectsHandler)
	r.Get("/settings", jzSettingsHandler)
	r.Get("/info", jzInfoHandler)
	r.Get("/schools", jzSchoolsHandler)
	r.Get("/drill", jzDrillHandler)
	r.Post("/order/quote", jzQuoteHandler)
	r.Post("/order/add", jzAddHandler)
	r.Get("/orders", jzOrdersHandler)
	r.Get("/order/detail", jzDetailHandler)
	r.Post("/order/sync", jzSyncHandler)
	r.Post("/order/recover", jzRecoverHandler)
	r.Post("/order/refund", jzRefundHandler)
	r.Post("/order/renew/quote", jzRenewQuoteHandler)
	r.Post("/order/renew", jzRenewHandler)
	r.Post("/order/password", jzPasswordHandler)
	r.Post("/order/status", jzStatusHandler)
	r.Get("/order/facerecord", jzFaceRecordHandler)
	r.Get("/order/logs", jzLogsHandler)
}
func jzQueryService(r *http.Request) (string, error) {
	s := r.URL.Query().Get("service")
	if s == "" {
		s = "ttts"
	}
	if jzServiceName(s) == "" {
		return "", fmt.Errorf("请选择支持的运动项目")
	}
	return s, nil
}
func jzServiceSpec(service string) map[string]any {
	week := "rest"
	billing := "times"
	if service == "tsn" || service == "tsn2" {
		week = "run"
		billing = "km"
	}
	return map[string]any{"id": service, "code": service, "name": jzServiceName(service), "billing": billing, "weekMode": week, "distance": service != "yyd", "fence": service == "tsn2" || service == "hqt", "renew": service == "ttts"}
}
func jzProjectsHandler(w http.ResponseWriter, r *http.Request) {
	list := []map[string]any{}
	for _, service := range []string{"ttts", "tsn", "tsn2", "yyd", "hqt"} {
		p := jzServiceSpec(service)
		p["price"] = "0"
		p["enabled"] = false
		p["announcement"] = jzNotice(r.Context(), service)
		if unit, e := jzUnitPrice(r.Context(), mustGetUID(r), service); e == nil {
			p["price"] = FormatPrice(unit, r.Context())
			p["enabled"] = true
		}
		list = append(list, p)
	}
	sendSuccess(w, list, "获取成功")
}
func jzSettingsHandler(w http.ResponseWriter, r *http.Request) {
	service, e := jzQueryService(r)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	unit, e := jzUnitPrice(r.Context(), mustGetUID(r), service)
	sendSuccess(w, map[string]any{"service": service, "unitPrice": FormatPrice(unit, r.Context()), "notice": jzNotice(r.Context(), service), "enabled": e == nil}, "获取成功")
}
func jzReadInfo(ctx context.Context, c *jzClient, service string) (gjson.Result, error) {
	response, e := c.call(ctx, service, "info", map[string]any{})
	if _, e = jzChecked(c, response, e); e != nil {
		return response, e
	}
	returned := response.Get("service").String()
	if returned == "" {
		returned = "ttts"
	}
	if returned != service || !response.Get("schools").IsArray() || len(response.Get("schools").Array()) > 10000 {
		return response, fmt.Errorf("学校配置返回异常")
	}
	return response, nil
}
func jzInfoHandler(w http.ResponseWriter, r *http.Request) {
	service, e := jzQueryService(r)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	c, e := jzNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	response, e := jzReadInfo(r.Context(), c, service)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	unit, priceErr := jzUnitPrice(r.Context(), mustGetUID(r), service)
	schools := []string{}
	for _, v := range response.Get("schools").Array() {
		if v.Type != gjson.String || v.String() == "" || len(v.String()) > 200 {
			sendError(w, "学校列表返回异常", 400)
			return
		}
		schools = append(schools, v.String())
	}
	options := []map[string]any{}
	for _, item := range response.Get("schoolOptions").Array() {
		if !item.IsObject() || item.Get("name").Type != gjson.String {
			sendError(w, "学校选项返回异常", 400)
			return
		}
		distances := []string{}
		fences := []string{}
		for _, d := range item.Get("distances").Array() {
			n, e := decimal.NewFromString(d.String())
			if e != nil || !n.IsPositive() || n.GreaterThan(decimal.NewFromInt(1000)) {
				sendError(w, "学校距离返回异常", 400)
				return
			}
			distances = append(distances, n.String())
		}
		for _, f := range item.Get("fences").Array() {
			if f.Type != gjson.String || len(f.String()) > 200 {
				sendError(w, "学校跑区返回异常", 400)
				return
			}
			fences = append(fences, f.String())
		}
		options = append(options, map[string]any{"name": item.Get("name").String(), "distances": distances, "fences": fences})
	}
	sendSuccess(w, map[string]any{"service": service, "schools": schools, "schoolOptions": options, "schoolSearch": response.Get("schoolSearch").Bool(), "canOrder": priceErr == nil && response.Get("canOrder").Bool(), "today": firstNonEmpty(response.Get("today").String(), jzToday()), "unitPrice": FormatPrice(unit, r.Context()), "notice": jzNotice(r.Context(), service)}, "获取成功")
}
func jzSchoolsHandler(w http.ResponseWriter, r *http.Request) {
	service, e := jzQueryService(r)
	if e != nil || service != "ttts" {
		sendError(w, "当前项目请使用学校列表选择", 400)
		return
	}
	c, e := jzNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	response, e := c.call(r.Context(), service, "schools", map[string]any{"query": xtLimitText(r.URL.Query().Get("query"), 200), "region": xtLimitText(r.URL.Query().Get("region"), 100)})
	if _, e = jzChecked(c, response, e); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	list := []map[string]string{}
	if !response.Get("schools").IsArray() || len(response.Get("schools").Array()) > 25 {
		sendError(w, "学校搜索返回异常", 400)
		return
	}
	for _, item := range response.Get("schools").Array() {
		row := map[string]string{}
		for _, field := range []string{"id", "name", "value", "province", "city", "district"} {
			row[field] = xtLimitText(item.Get(field).String(), 200)
		}
		if row["name"] == "" || row["value"] == "" {
			sendError(w, "学校搜索返回异常", 400)
			return
		}
		list = append(list, row)
	}
	sendSuccess(w, map[string]any{"schools": list, "hasMore": response.Get("hasMore").Bool()}, "获取成功")
}
func jzValidateSchool(ctx context.Context, c *jzClient, f jzForm) error {
	response, e := jzReadInfo(ctx, c, f.Service)
	if e != nil {
		return e
	}
	if !response.Get("canOrder").Bool() {
		return fmt.Errorf("上游项目暂未开放新单")
	}
	if f.Service == "ttts" && f.School == "" {
		return nil
	}
	found := false
	for _, name := range response.Get("schools").Array() {
		if name.Type == gjson.String && name.String() == f.School {
			found = true
		}
	}
	for _, option := range response.Get("schoolOptions").Array() {
		if option.Get("name").String() != f.School {
			continue
		}
		found = true
		if f.Service != "ttts" && f.Service != "yyd" && len(option.Get("distances").Array()) > 0 {
			matches := false
			for _, value := range option.Get("distances").Array() {
				d, e := decimal.NewFromString(value.String())
				if e == nil && d.Equal(f.Distance) {
					matches = true
				}
			}
			if !matches {
				return fmt.Errorf("请选择学校支持的公里数")
			}
		}
		if (f.Service == "tsn2" || f.Service == "hqt") && len(option.Get("fences").Array()) > 0 {
			matches := false
			for _, value := range option.Get("fences").Array() {
				if value.String() == f.Fence {
					matches = true
				}
			}
			if !matches {
				return fmt.Errorf("请选择学校支持的校区或跑区")
			}
		}
	}
	if !found && f.Service == "ttts" && response.Get("schoolSearch").Bool() {
		matches, e := c.call(ctx, f.Service, "schools", map[string]any{"query": f.School, "region": ""})
		if e != nil || !jzSuccess(matches) {
			return fmt.Errorf("学校查询失败，请重新搜索")
		}
		for _, s := range matches.Get("schools").Array() {
			if s.Get("name").String() == f.School && s.Get("value").String() == f.School {
				found = true
			}
		}
	}
	if !found {
		return fmt.Errorf("学校不在支持名单，请重新选择完整学校名称")
	}
	return nil
}
func jzDetailHandler(w http.ResponseWriter, r *http.Request) {
	row, e := jzOrderForRequest(r.Context(), r, xtQueryID(r))
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	jzSendOrder(w, row, mustGetUID(r))
}
func jzSyncHandler(w http.ResponseWriter, r *http.Request) {
	var req jzIDRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	row, e := jzOrderForRequest(r.Context(), r, req.ID)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	c, e := jzNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if row.UID != mustGetUID(r) {
		row, e = jzSyncProgressOnly(r.Context(), c, row)
	} else {
		row, e = jzSync(r.Context(), c, row)
	}
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	jzSendOrder(w, row, mustGetUID(r))
}
func jzRecoverHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        int64  `json:"id" validate:"gt=0"`
		RequestID string `json:"requestId"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	row, e := jzGetOrder(r.Context(), req.ID, mustGetUID(r))
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	pendingRequest := row.PendingRequest
	if req.RequestID != "" {
		if !jzRequestPattern.MatchString(req.RequestID) {
			sendError(w, "请求编号无效", 400)
			return
		}
		op, exists, err := jzFindOperation(r.Context(), row.UID, req.RequestID)
		if err != nil || !exists || op.OrderID != row.ID {
			sendError(w, "原请求不存在或不属于当前订单", 404)
			return
		}
		pendingRequest = req.RequestID
	}
	c, e := jzNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400, map[string]any{"operation_state": "unknown", "operation_id": row.ID, "requestId": pendingRequest})
		return
	}
	row, e = jzSync(r.Context(), c, row)
	if e != nil {
		sendError(w, e.Error(), 400, map[string]any{"operation_state": "unknown", "operation_id": row.ID, "requestId": pendingRequest})
		return
	}
	{
		var op jzOperation
		var exists bool
		var err error
		if pendingRequest != "" {
			op, exists, err = jzFindOperation(r.Context(), row.UID, pendingRequest)
		} else {
			err = db.GetContext(r.Context(), &op, "SELECT * FROM xl_study_jz_operation WHERE order_id=? AND uid=? ORDER BY id DESC LIMIT 1", row.ID, row.UID)
			exists = err == nil
			if isJzNoRows(err) {
				err = nil
			}
		}
		if err != nil {
			sendError(w, err.Error(), 400, map[string]any{"operation_state": "unknown", "operation_id": row.ID, "requestId": pendingRequest})
			return
		}
		if exists && op.State == "rejected" {
			sendError(w, firstNonEmpty(op.Message, "原请求明确未受理，预扣已退回"), 400, map[string]any{"operation_state": "rejected", "operation_id": row.ID, "requestId": op.RequestID})
			return
		}
	}
	jzSendOrder(w, row, mustGetUID(r))
}
func jzLogsHandler(w http.ResponseWriter, r *http.Request) {
	row, e := jzOrderForRequest(r.Context(), r, xtQueryID(r))
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	v, e := jzView(row, mustGetUID(r))
	if e != nil {
		sendError(w, e.Error(), 500)
		return
	}
	records := v.Detail["records"]
	if records == nil {
		records = []string{}
	}
	sendSuccess(w, records, "获取成功")
}
func jzFaceRecordHandler(w http.ResponseWriter, r *http.Request) {
	row, e := jzOrderForRequest(r.Context(), r, xtQueryID(r))
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	if row.Service != "hqt" || row.School != "西南林业大学" || row.YID < 1 {
		sendError(w, "当前订单不支持刷脸记录查询", 400)
		return
	}
	c, e := jzNewClient(r.Context())
	if e != nil || c.sourceID != row.SourceID {
		sendError(w, "原订单货源不可用", 400)
		return
	}
	response, e := c.call(r.Context(), row.Service, "facerecord", map[string]any{"id": row.YID})
	if _, e = jzChecked(c, response, e); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if !response.Get("data").IsArray() {
		sendError(w, "刷脸记录返回异常", 400)
		return
	}
	list := []map[string]string{}
	for i, item := range response.Get("data").Array() {
		if i >= 1000 {
			break
		}
		list = append(list, map[string]string{"atttime": c.safeMessage(item.Get("atttime"), ""), "machinesn": c.safeMessage(item.Get("machinesn"), "")})
	}
	sendSuccess(w, list, "获取成功")
}
func jzRequireOwner(row jzOrderRow, uid int64) error {
	if row.UID != uid {
		return fmt.Errorf("仅原下单用户可以进行此操作")
	}
	if row.State != "confirmed" || row.YID < 1 || row.Status == "已退款" {
		return fmt.Errorf("该订单当前状态不支持此操作")
	}
	if strings.TrimSpace(row.PendingKind) != "" {
		return fmt.Errorf("该订单有待确认请求，请先恢复原请求")
	}
	return nil
}
