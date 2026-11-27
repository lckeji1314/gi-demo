package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	json "github.com/json-iterator/go"
)

const (
	secondBrushCID           int64  = 22
	convertSecondBrushAction string = "convert_second_brush"
)

type secondBrushOrder struct {
	OID string `db:"oid"`
	YID string `db:"yid"`
	HID string `db:"hid"`
	UID int64  `db:"uid"`
	CID int64  `db:"cid"`
}

func buildSecondBrushContext(order secondBrushOrder, huoyuan *HuoyuanRow) *ContextBundle {
	return &ContextBundle{
		Huoyuan: map[string]interface{}{
			"url":  huoyuan.URL,
			"user": huoyuan.User,
			"pass": huoyuan.Pass,
		},
		Order: map[string]interface{}{
			"oid": order.OID,
			"yid": order.YID,
		},
		Input:    map[string]interface{}{},
		Ddremark: nil,
	}
}

func executeSecondBrushTemplate(ctx context.Context, tpl *ApiTemplate, huoyuan *HuoyuanRow, order secondBrushOrder) (bool, string, error) {
	cb := buildSecondBrushContext(order, huoyuan)
	result, err := ExecTemplate(ctx, tpl, huoyuan.URL, cb)
	if err != nil {
		return false, "", err
	}

	respStr, ok := result["raw"].(string)
	if !ok {
		return false, "", errors.New("上游接口响应格式错误")
	}

	isSuccess, respMsg, _ := ParseAPIResponse(respStr, parseRespMapConfig(tpl.RespMapJSON), cb)
	return isSuccess, strings.TrimSpace(respMsg), nil
}

func convertSecondBrushHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		OID string `json:"oid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", http.StatusBadRequest)
		return
	}

	oid := strings.TrimSpace(payload.OID)
	if oid == "" {
		sendError(w, "订单ID无效", http.StatusBadRequest)
		return
	}

	requestUID := mustGetUID(r)
	userInfo, err := queryUserInfoByUID(requestUID)
	if err != nil || userInfo == nil {
		sendError(w, "用户不存在", http.StatusUnauthorized)
		return
	}

	var order secondBrushOrder
	if err := db.Get(&order, "SELECT oid, COALESCE(yid, '') AS yid, COALESCE(hid, '') AS hid, uid, cid FROM lc_study_order WHERE oid = ? LIMIT 1", oid); err != nil {
		sendError(w, "订单不存在", http.StatusNotFound)
		return
	}

	isAdmin := hasRole(userInfo["roles"], "role_admin")
	if !isAdmin && order.UID != requestUID {
		sendError(w, "权限不足，无法操作他人的订单", http.StatusForbidden)
		return
	}
	if order.CID != secondBrushCID {
		sendError(w, "该订单不支持转为秒刷", http.StatusBadRequest)
		return
	}
	if order.HID == "" {
		sendError(w, "订单货源配置不存在", http.StatusNotFound)
		return
	}

	huoyuan, err := GetHuoyuanByHidCached(r.Context(), order.HID)
	if err != nil || huoyuan == nil || huoyuan.URL == "" {
		sendError(w, "货源配置不存在", http.StatusNotFound)
		return
	}

	tpl, err := GetTemplateCached(order.HID, convertSecondBrushAction)
	if err != nil || tpl == nil {
		sendError(w, "未找到转为秒刷模板", http.StatusNotFound)
		return
	}

	timeout := 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeout = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	isSuccess, respMsg, err := executeSecondBrushTemplate(ctx, tpl, huoyuan, order)
	if err != nil {
		sendUpstreamError(w, err, "转为秒刷请求失败", http.StatusInternalServerError)
		return
	}
	if respMsg == "" {
		if isSuccess {
			respMsg = "转为秒刷成功"
		} else {
			respMsg = "转为秒刷失败"
		}
	}
	if !isSuccess {
		sendError(w, respMsg, http.StatusInternalServerError)
		return
	}

	insertOrderOpLog(order.UID, order.OID, "用户将该订单转为秒刷")
	sendSuccess(w, nil, respMsg)
}
