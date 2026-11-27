package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	json "github.com/goccy/go-json"
	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

const pjOrderSelect = "SELECT id,uid,COALESCE(yid,'') AS yid,source_id,station_ref,request_id,payload_hash,payload,receipt,platform,project_name,user,school,run_times,done_times,amount,unit_price,source_cost,source_amount,refund_amount,refund_state,refund_receipt,state,status,info,created_at,updated_at FROM xl_study_pj_order"

func ensurePojieSchema(ctx context.Context) error {
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS xl_study_pj_order (
 id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,uid BIGINT NOT NULL,yid VARCHAR(80) NULL,
 source_id CHAR(64) NOT NULL,station_ref VARCHAR(80) NOT NULL,request_id VARCHAR(64) NOT NULL,payload_hash CHAR(64) NOT NULL,
 payload MEDIUMTEXT NOT NULL,receipt MEDIUMTEXT NOT NULL,platform VARCHAR(40) NOT NULL,project_name VARCHAR(100) NOT NULL,
 user VARCHAR(80) NOT NULL,school VARCHAR(128) NOT NULL DEFAULT '',run_times INT NOT NULL,done_times INT NOT NULL DEFAULT 0,
 amount DECIMAL(18,6) NOT NULL,unit_price DECIMAL(18,6) NOT NULL,source_cost DECIMAL(18,8) NOT NULL DEFAULT 0,source_amount DECIMAL(18,8) NOT NULL DEFAULT 0,
 refund_amount DECIMAL(18,6) NOT NULL DEFAULT 0,refund_state VARCHAR(20) NOT NULL DEFAULT 'idle',refund_receipt MEDIUMTEXT NOT NULL,
 state VARCHAR(20) NOT NULL DEFAULT 'pending',status VARCHAR(96) NOT NULL DEFAULT '提交中',info VARCHAR(1000) NOT NULL DEFAULT '',
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
 UNIQUE KEY pj_request(uid,request_id),UNIQUE KEY pj_station(station_ref),UNIQUE KEY pj_upstream(source_id,yid),
 KEY pj_owner(uid,id),KEY pj_sync(source_id,state,id),KEY pj_duplicate(uid,payload_hash,created_at)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
	return err
}
func pjGetOrder(ctx context.Context, id, uid int64) (pjOrderRow, error) {
	var row pjOrderRow
	e := db.GetContext(ctx, &row, pjOrderSelect+" WHERE id=? AND uid=?", id, uid)
	if e != nil {
		return row, fmt.Errorf("订单不存在或无权访问")
	}
	return row, nil
}
func pjOrderForRequest(ctx context.Context, r *http.Request, id int64) (pjOrderRow, error) {
	if !xtIsAdmin(r) {
		return pjGetOrder(ctx, id, mustGetUID(r))
	}
	var row pjOrderRow
	e := db.GetContext(ctx, &row, pjOrderSelect+" WHERE id=?", id)
	if e != nil {
		return row, fmt.Errorf("订单不存在或无权访问")
	}
	return row, nil
}
func pjFindRequest(ctx context.Context, uid int64, request string) (pjOrderRow, bool, error) {
	var row pjOrderRow
	e := db.GetContext(ctx, &row, pjOrderSelect+" WHERE uid=? AND request_id=?", uid, request)
	if errors.Is(e, sql.ErrNoRows) {
		return row, false, nil
	}
	if e != nil {
		return row, false, fmt.Errorf("订单读取失败")
	}
	return row, true, nil
}
func pjFindDuplicate(ctx context.Context, uid int64, hash string) (pjOrderRow, bool, error) {
	var row pjOrderRow
	e := db.GetContext(ctx, &row, pjOrderSelect+" WHERE uid=? AND payload_hash=? AND state<>'rejected' AND (state='pending' OR created_at>DATE_SUB(NOW(),INTERVAL 2 MINUTE)) ORDER BY id DESC LIMIT 1", uid, hash)
	if errors.Is(e, sql.ErrNoRows) {
		return row, false, nil
	}
	if e != nil {
		return row, false, fmt.Errorf("订单读取失败")
	}
	return row, true, nil
}
func pjReserveOrder(ctx context.Context, uid int64, c *pjClient, req pjAddRequest, quote pjQuote, cost decimal.Decimal) (int64, error) {
	body, e := json.Marshal(req.pjForm)
	if e != nil {
		return 0, fmt.Errorf("订单资料无效")
	}
	payload, e := huoyuanEncrypt(string(body))
	if e != nil {
		return 0, fmt.Errorf("订单资料保护失败")
	}
	stationRef := "pj-" + pjDigest([]any{c.sourceID, uid, req.RequestID})[:40]
	var id int64
	e = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		r, e := tx.ExecContext(ctx, `INSERT INTO xl_study_pj_order(uid,source_id,station_ref,request_id,payload_hash,payload,receipt,platform,project_name,user,school,run_times,amount,unit_price,source_cost,source_amount,refund_receipt) VALUES(?,?,?,?,?,?,'',?,?,?,?,?,?,?,?,?,'')`, uid, c.sourceID, stationRef, req.RequestID, pjDigest(req.pjForm), payload, req.Platform, pjPlatformNames[req.Platform], req.User, req.School, req.RunTimes, quote.Amount, quote.UnitPrice, cost.String(), cost.Mul(decimal.NewFromInt(int64(req.RunTimes))).String())
		if e != nil {
			return fmt.Errorf("订单创建未完成，请使用原请求重试核对")
		}
		id, e = r.LastInsertId()
		if e != nil {
			return e
		}
		return xtChangeBalance(ctx, tx, uid, decimal.RequireFromString(quote.Amount).Neg(), "破界下单预扣", fmt.Sprintf("破界订单 #%d；%s；账号：%s；次数：%d；扣除：¥%s", id, pjPlatformNames[req.Platform], req.User, req.RunTimes, quote.Amount))
	})
	return id, e
}
func pjRejectOrder(ctx context.Context, id int64, message string) error {
	return RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var row pjOrderRow
		if e := tx.GetContext(ctx, &row, pjOrderSelect+" WHERE id=? FOR UPDATE", id); e != nil {
			return e
		}
		if row.State != "pending" {
			return nil
		}
		if e := xtChangeBalance(ctx, tx, row.UID, row.Amount, "破界下单退回", fmt.Sprintf("破界订单 #%d；上游未受理；退回：¥%s", id, row.Amount.String())); e != nil {
			return e
		}
		_, e := tx.ExecContext(ctx, "UPDATE xl_study_pj_order SET state='rejected',status='提交失败',refund_amount=amount,info=? WHERE id=?", xtLimitText(message, 1000), id)
		return e
	})
}
func pjBindOrder(ctx context.Context, row pjOrderRow, yid string) error {
	if !pjValidUpstreamID(yid) {
		return fmt.Errorf("上游订单编号待核对")
	}
	result, e := db.ExecContext(ctx, "UPDATE xl_study_pj_order SET yid=?,state='confirmed',status='已提交',info='' WHERE id=? AND source_id=? AND state='pending' AND (yid IS NULL OR yid=?)", yid, row.ID, row.SourceID, yid)
	if e != nil {
		return fmt.Errorf("订单回执保存待核对")
	}
	n, e := result.RowsAffected()
	if e != nil {
		return fmt.Errorf("订单回执保存待核对")
	}
	if n != 1 {
		current, err := pjGetOrder(ctx, row.ID, row.UID)
		if err != nil || current.State != "confirmed" || current.YID != yid {
			return fmt.Errorf("订单状态已变化，请核对原订单")
		}
	}
	return nil
}
func pjSendOrder(w http.ResponseWriter, row pjOrderRow) {
	view, e := pjView(row)
	if e != nil {
		sendError(w, e.Error(), 500)
		return
	}
	sendSuccess(w, view, "获取成功")
}
func pjOrdersHandler(w http.ResponseWriter, r *http.Request) {
	page, size := xtPagination(r)
	where := "1=1"
	args := []any{}
	if !xtIsAdmin(r) {
		where = "uid=?"
		args = append(args, mustGetUID(r))
	} else if raw := r.URL.Query().Get("uid"); raw != "" {
		uid, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || uid < 1 {
			sendError(w, "用户UID无效", 400)
			return
		}
		where = "uid=?"
		args = append(args, uid)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("keyword")); q != "" {
		where += " AND (CAST(id AS CHAR)=? OR user LIKE ? OR school LIKE ?)"
		args = append(args, q, "%"+q+"%", "%"+q+"%")
	}
	for _, field := range []string{"platform", "status"} {
		if value := r.URL.Query().Get(field); value != "" {
			where += " AND " + field + "=?"
			args = append(args, value)
		}
	}
	var total int
	if e := db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM xl_study_pj_order WHERE "+where, args...); e != nil {
		sendError(w, "订单读取失败", 500)
		return
	}
	rows := []pjOrderRow{}
	args = append(args, size, (page-1)*size)
	if e := db.SelectContext(r.Context(), &rows, pjOrderSelect+" WHERE "+where+" ORDER BY id DESC LIMIT ? OFFSET ?", args...); e != nil {
		sendError(w, "订单读取失败", 500)
		return
	}
	views := make([]pjOrderView, 0, len(rows))
	for _, row := range rows {
		v, e := pjView(row)
		if e != nil {
			sendError(w, e.Error(), 500)
			return
		}
		views = append(views, v)
	}
	sendSuccess(w, struct {
		Records []pjOrderView `json:"records"`
		Total   int           `json:"total"`
	}{views, total}, "获取成功")
}
