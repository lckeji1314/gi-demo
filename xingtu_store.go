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

const xtOrderSelect = "SELECT o.*, (SELECT COUNT(*) FROM xl_study_xt_ticket t WHERE t.order_id=o.id) AS ticket_count, EXISTS(SELECT 1 FROM xl_study_xt_edit e WHERE e.order_id=o.id AND e.state='pending') AS edit_pending FROM xl_study_xt_order o"

func xtGetOrder(ctx context.Context, id, uid int64) (xtOrderRow, error) {
	var row xtOrderRow
	err := db.GetContext(ctx, &row, xtOrderSelect+" WHERE o.id=? AND o.uid=?", id, uid)
	if err != nil {
		return row, fmt.Errorf("订单不存在或无权访问")
	}
	return row, nil
}

// 后台管理员可处理其他用户订单；对接 API 始终限定调用账户。
func xtOrderForRequest(ctx context.Context, r *http.Request, id int64) (xtOrderRow, error) {
	var row xtOrderRow
	err := db.GetContext(ctx, &row, xtOrderSelect+" WHERE o.id=? AND o.uid=?", id, mustGetUID(r))
	dock, _ := r.Context().Value(apiDockRequestContextKey{}).(bool)
	if errors.Is(err, sql.ErrNoRows) && !dock && xtIsAdmin(r) {
		err = db.GetContext(ctx, &row, xtOrderSelect+" WHERE o.id=?", id)
	}
	if err != nil {
		return row, fmt.Errorf("订单不存在或无权访问")
	}
	return row, nil
}
func xtFindRequest(ctx context.Context, uid int64, requestID string) (xtOrderRow, bool, error) {
	var row xtOrderRow
	err := db.GetContext(ctx, &row, "SELECT * FROM xl_study_xt_order WHERE uid=? AND request_id=?", uid, requestID)
	if errors.Is(err, sql.ErrNoRows) {
		return row, false, nil
	}
	if err != nil {
		return row, false, fmt.Errorf("订单记录读取失败")
	}
	return row, true, nil
}

// 预扣、订单意图与资金流水在同一事务提交，超时保留待核对记录，禁止盲目重放付费请求。
func xtReserveOrder(ctx context.Context, uid int64, c *xtClient, req xtAddRequest, p xtProject, amount decimal.Decimal) (int64, error) {
	body, err := json.Marshal(req.xtForm)
	if err != nil {
		return 0, fmt.Errorf("订单资料无效")
	}
	payload, err := huoyuanEncrypt(string(body))
	if err != nil {
		return 0, fmt.Errorf("订单资料保护失败")
	}
	var id int64
	err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO xl_study_xt_order(uid,source_id,request_id,payload_hash,payload,project_id,project_name,account,school,billing_method,amount) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, uid, c.sourceID, req.RequestID, xtDigest(req.xtForm), payload, p.ID, p.Name, req.Account, req.School, p.BillingMethod, amount.String())
		if err != nil {
			return fmt.Errorf("订单记录创建失败，请使用原请求重试核对")
		}
		id, err = result.LastInsertId()
		if err != nil {
			return err
		}
		row := xtOrderRow{ID: id, ProjectID: p.ID, ProjectName: p.Name, Account: req.Account, School: req.School, BillingMethod: p.BillingMethod}
		return xtChangeBalance(ctx, tx, uid, amount.Neg(), "星途下单预扣", xtPurchaseLog(row, req.xtForm, amount))
	})
	return id, err
}

func xtChangeBalance(ctx context.Context, tx *sqlx.Tx, uid int64, change decimal.Decimal, title, content string) error {
	changeText := change.StringFixed(max(4, -change.Exponent()))
	result, err := tx.ExecContext(ctx, "UPDATE lc_study_user SET money=money+? WHERE uid=? AND money+?>=0", changeText, uid, changeText)
	if err != nil {
		return fmt.Errorf("余额更新失败")
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return fmt.Errorf("余额不足或账户不可用")
	}
	var balance decimal.Decimal
	if err = tx.GetContext(ctx, &balance, "SELECT money FROM lc_study_user WHERE uid=?", uid); err != nil {
		return fmt.Errorf("余额读取失败")
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO lc_study_logs(uid,title,content,consume_amount,remaining_amount,operation_time) VALUES(?,?,?,?,?,NOW())", uid, title, content, changeText, balance.StringFixed(max(4, -balance.Exponent())))
	if err != nil {
		return fmt.Errorf("资金流水保存失败")
	}
	return nil
}

func xtRejectOrder(ctx context.Context, id int64, message string) error {
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var row xtOrderRow
		if err := tx.GetContext(ctx, &row, "SELECT * FROM xl_study_xt_order WHERE id=? FOR UPDATE", id); err != nil {
			return err
		}
		if row.State != "pending" {
			return nil
		}
		if err := xtChangeBalance(ctx, tx, row.UID, row.Amount, "星途下单退回", xtOrderLogInfo(row)+"；下单未受理；退回：¥"+row.Amount.String()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE xl_study_xt_order SET state='rejected',refund_amount=amount,remarks=? WHERE id=?", xtLimitText(message, 1000), id)
		return err
	})
	if err != nil {
		return fmt.Errorf("订单退款保存失败，请核对原订单")
	}
	return nil
}
func xtLimitText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}
func xtPagination(r *http.Request) (int, int) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if page < 1 {
		page = 1
	}
	if page > 100000 {
		page = 100000
	}
	if size < 1 || size > 100 {
		size = 20
	}
	return page, size
}
func xtQueryID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	return id
}
func xtOrdersHandler(w http.ResponseWriter, r *http.Request) {
	page, size := xtPagination(r)
	where := "1=1"
	args := []any{}
	if !xtIsAdmin(r) {
		where = "o.uid=?"
		args = append(args, mustGetUID(r))
	} else if rawUID := strings.TrimSpace(r.URL.Query().Get("uid")); rawUID != "" {
		targetUID, err := strconv.ParseInt(rawUID, 10, 64)
		if err != nil || targetUID <= 0 {
			sendError(w, "用户 UID 无效", http.StatusBadRequest)
			return
		}
		where = "o.uid=?"
		args = append(args, targetUID)
	}
	if keyword := strings.TrimSpace(r.URL.Query().Get("keyword")); keyword != "" {
		where += " AND (CAST(o.id AS CHAR)=? OR o.account LIKE ? OR o.school LIKE ?)"
		args = append(args, keyword, "%"+keyword+"%", "%"+keyword+"%")
	}
	if id := r.URL.Query().Get("project_id"); id != "" {
		where += " AND o.project_id=?"
		args = append(args, id)
	}
	if status := r.URL.Query().Get("status"); status != "" {
		where += " AND o.status=?"
		args = append(args, status)
	}
	var total int
	if err := db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM xl_study_xt_order o WHERE "+where, args...); err != nil {
		sendError(w, "读取订单失败", 500)
		return
	}
	rows := []xtOrderRow{}
	args = append(args, size, (page-1)*size)
	err := db.SelectContext(r.Context(), &rows, xtOrderSelect+" WHERE "+where+" ORDER BY o.id DESC LIMIT ? OFFSET ?", args...)
	if err != nil {
		sendError(w, "读取订单失败", 500)
		return
	}
	views := make([]xtOrderView, 0, len(rows))
	for _, row := range rows {
		view, e := xtView(row)
		if e != nil {
			sendError(w, e.Error(), 500)
			return
		}
		views = append(views, view)
	}
	sendSuccess(w, struct {
		Records []xtOrderView `json:"records"`
		Total   int           `json:"total"`
	}{views, total}, "获取成功")
}
func xtSendOrder(w http.ResponseWriter, row xtOrderRow) {
	view, err := xtView(row)
	if err != nil {
		sendError(w, err.Error(), 500)
		return
	}
	sendSuccess(w, view, "获取成功")
}
