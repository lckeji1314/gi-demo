package main

import (
	"net/http"

	json "github.com/json-iterator/go"
)

// ================================
// HTTP 响应与 CORS 辅助函数 (修复编译报错)
// ================================

const (
	// WebSuccessCode 是后台/前端接口统一成功业务码。不要和 HTTP 状态码混用。
	WebSuccessCode      = 200
	WebDefaultErrorCode = 400
)

// sendJSONResponse 发送基础 JSON 响应。
// 说明：这里的 statusCode 是 HTTP 状态码；业务 code 放在 response.Code。
func sendJSONResponse(w http.ResponseWriter, statusCode int, response APIResponse) {
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(response)
}

// 说明：此处原有一个 writeCORSHeaders，会把请求的 Origin 原样反射到
// Access-Control-Allow-Origin 并附带 Access-Control-Allow-Credentials: true。
// 这个组合允许任意站点携带用户 Cookie 读取本服务的响应，等同于全站 CSRF/信息泄露。
// 全仓无任何调用点，已删除，避免日后被误接上。
// 确有跨域需求时，必须改用固定的 Origin 白名单，不可反射任意 Origin。

// sendSuccess 统一后台/前端成功响应。
// 固定格式：{"success":true,"data":...,"message":"...","code":200}
func sendSuccess(w http.ResponseWriter, data interface{}, msg string) {
	if msg == "" {
		msg = "success"
	}
	sendJSONResponse(w, http.StatusOK, APIResponse{
		Success: true,
		Data:    data,
		Message: msg,
		Code:    WebSuccessCode,
	})
}

// sendError 统一后台/前端错误响应。
// 固定格式：{"success":false,"message":"...","code":非200,"data":可选}
// 为了不破坏现有前端拦截逻辑，HTTP 状态仍按传入 code 输出；业务是否成功只看 JSON code/success。
func sendError(w http.ResponseWriter, msg string, code int, data ...interface{}) {
	if code == 0 {
		code = WebDefaultErrorCode
	}
	if code == WebSuccessCode {
		// 防止误把错误响应写成成功业务码。
		code = WebDefaultErrorCode
	}
	var dataVal interface{}
	if len(data) > 0 {
		dataVal = data[0]
	}
	if code >= 500 {
		recordResponseError(w, "SYSTEM ERROR", diagnosticCaller(2), msg)
	}
	httpStatus := http.StatusOK
	if code >= 400 && code <= 599 {
		httpStatus = code
	}
	sendJSONResponse(w, httpStatus, APIResponse{
		Success: false,
		Message: msg,
		Code:    code,
		Data:    dataVal,
	})
}

// sendParamError 返回明确的前端参数错误，data.required 用于提示前端哪些字段必填。
func sendParamError(w http.ResponseWriter, msg string, requiredFields ...string) {
	data := map[string]interface{}{}
	if len(requiredFields) > 0 {
		data["required"] = requiredFields
	}
	sendError(w, msg, http.StatusBadRequest, data)
}

// mustGetUID 必须获取UID
// 前置条件：必须经过 AuthMiddleware
func mustGetUID(r *http.Request) int64 {
	// 统一获取 "userID"
	if v := r.Context().Value("userID"); v != nil {
		if id, ok := v.(int64); ok {
			return id
		}
		// 仅在必要时处理 float64（如从某些 JSON 解析库注入的情况）
		if id, ok := v.(float64); ok {
			return int64(id)
		}
	}
	// 理论上不可能到达这里，除非中间件漏了
	return 0
}
