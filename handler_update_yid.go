package main

import (
	"context"
	"database/sql"
	json "github.com/json-iterator/go"
	"net/http"
	"strings"
	"time"
)

// updateYidAndSuccessHandler 补录 yid 并设置订单为成功
func updateYidAndSuccessHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	// 检查管理员权限
	userInfo, err := queryUserInfoByUID(uid)
	if err != nil {
		sendError(w, "查询用户信息失败", 500)
		return
	}
	roles := userInfo["roles"]
	if !hasRole(roles, "role_admin") {
		sendError(w, "无权限操作", 403)
		return
	}

	var payload struct {
		Oid string `json:"oid"`
		Yid string `json:"yid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	oid := strings.TrimSpace(payload.Oid)
	yid := strings.TrimSpace(payload.Yid)

	if oid == "" {
		sendError(w, "订单号不能为空", 400)
		return
	}
	if yid == "" {
		sendError(w, "YID不能为空", 400)
		return
	}

	// 查询订单是否存在
	var order struct {
		OID        string         `db:"oid"`
		Dockstatus string         `db:"dockstatus"`
		Yid        sql.NullString `db:"yid"`
		UID        int64          `db:"uid"`
	}
	if err := db.Get(&order, "SELECT oid, dockstatus, yid, uid FROM lc_study_order WHERE oid = ? LIMIT 1", oid); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "订单不存在", 404)
		} else {
			sendError(w, "查询订单失败", 500)
		}
		return
	}

	// 只允许处理失败（dockstatus=2）的订单
	if order.Dockstatus != "2" {
		sendError(w, "只能补录处理失败的订单", 400)
		return
	}

	// 更新订单：写入 yid，设置 dockstatus=1（处理成功）
	result, err := db.Exec(
		"UPDATE lc_study_order SET yid = ?, dockstatus = '1' WHERE oid = ?",
		yid, oid,
	)
	if err != nil {
		sendError(w, "更新订单失败", 500)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		sendError(w, "订单更新失败，未影响任何记录", 500)
		return
	}

	// 更新 Redis 传送带中的 yid，避免队列中的订单继续用空 yid 请求上游
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := syncUpdateOrderYidInRedis(ctx, oid, yid); err != nil {
		SyncLog.With("task_type", "update_yid").Warnf("更新 Redis 快照失败，订单:%s，错误:%v", oid, err)
		// 不中断补录流程，Redis 更新失败不影响数据库已成功
	}

	// 记录操作日志
	insertOrderOpLog(order.UID, oid, "管理员手动补录YID并标记为成功")

	sendSuccess(w, nil, "补录成功，订单已标记为处理成功")
}
