package main

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

func registerPojieRoutes(r chi.Router) {
	r.Get("/projects", pjProjectsHandler)
	r.Get("/settings", pjSettingsHandler)
	r.Get("/schools", pjSchoolsHandler)
	r.Post("/account/verify", pjVerifyHandler)
	r.Post("/order/quote", pjQuoteHandler)
	r.Post("/order/add", pjAddHandler)
	r.Get("/orders", pjOrdersHandler)
	r.Get("/order/detail", pjDetailHandler)
	r.Post("/order/sync", pjSyncHandler)
	r.Post("/order/refund", pjRefundHandler)
	r.Get("/order/logs", pjLogsHandler)
	r.Post("/order/face-link", pjFaceLinkHandler)
}
func pjDetailHandler(w http.ResponseWriter, r *http.Request) {
	row, e := pjOrderForRequest(r.Context(), r, xtQueryID(r))
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	pjSendOrder(w, row)
}
func pjSyncHandler(w http.ResponseWriter, r *http.Request) {
	var req pjIDRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	row, e := pjOrderForRequest(r.Context(), r, req.ID)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	c, e := pjNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	row, e = pjSync(r.Context(), c, row)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	pjSendOrder(w, row)
}
func pjSchoolsHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("platform") != "yzyun" {
		sendError(w, "该项目不提供学校列表", 400)
		return
	}
	c, e := pjNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	response, e := c.schools(r.Context(), xtLimitText(r.URL.Query().Get("q"), 100))
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	sendSuccess(w, response.Get("data").Value(), "获取成功")
}
func pjVerifyHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Platform string `json:"platform" validate:"required,max=40"`
		User     string `json:"user" validate:"required,max=80"`
		Pass     string `json:"pass" validate:"required,max=200"`
		School   string `json:"school" validate:"max=128"`
		SchoolID string `json:"school_id" validate:"max=64"`
		SchoolNo string `json:"schoolno" validate:"max=32"`
		CampusID string `json:"campus_id" validate:"max=64"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	if _, ok := pjPlatformNames[req.Platform]; !ok {
		sendError(w, "请选择有效运动项目", 400)
		return
	}
	if _, e := pjUnitPrice(r.Context(), mustGetUID(r), req.Platform); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	c, e := pjNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	response, e := c.query(r.Context(), map[string]any{"platform": req.Platform, "user": req.User, "pass": req.Pass, "school": req.School, "school_id": req.SchoolID, "schoolno": req.SchoolNo, "campus_id": req.CampusID})
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	sendSuccess(w, response.Get("data").Value(), "账号查询成功")
}
func pjLogsHandler(w http.ResponseWriter, r *http.Request) {
	row, e := pjOrderForRequest(r.Context(), r, xtQueryID(r))
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	if row.YID == "" {
		sendSuccess(w, []any{}, "暂无日志")
		return
	}
	c, e := pjNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if row.SourceID != c.sourceID {
		sendError(w, "订单货源已变化", 400)
		return
	}
	response, e := c.call(r.Context(), "orderlog", map[string]any{"id": row.YID})
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	data := response.Get("data")
	if data.Get("list").Exists() {
		data = data.Get("list")
	}
	if !data.IsArray() {
		sendError(w, "日志返回格式无效", 400)
		return
	}
	out := []any{}
	for i, item := range data.Array() {
		if i >= 200 {
			break
		}
		if item.IsObject() {
			value := item.Get("content")
			if !value.Exists() {
				value = item.Get("msg")
			}
			out = append(out, map[string]string{"time": c.safeMessage(item.Get("time"), ""), "content": c.safeMessage(value, "记录暂不可显示")})
		} else {
			out = append(out, c.safeMessage(item, "记录暂不可显示"))
		}
	}
	sendSuccess(w, out, "获取成功")
}
func pjFaceLinkHandler(w http.ResponseWriter, r *http.Request) {
	var req pjIDRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	row, e := pjOrderForRequest(r.Context(), r, req.ID)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	if !pjNeedsFace(row.Platform) || row.YID == "" || row.State != "confirmed" {
		sendError(w, "该订单不支持人脸链接", 400)
		return
	}
	c, e := pjNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if row.SourceID != c.sourceID {
		sendError(w, "订单货源已变化", 400)
		return
	}
	phone := row.User
	if c.isPack {
		phone = row.YID
	}
	response, e := c.faceLink(r.Context(), phone)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	link := response.Get("data.url").String()
	if !strings.HasPrefix(link, "https://") {
		sendError(w, "暂未取得有效人脸链接", 400)
		return
	}
	sendSuccess(w, map[string]string{"url": link}, "获取成功")
}
