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

type jzOrderRow struct {
	ID             int64           `db:"id"`
	UID            int64           `db:"uid"`
	YID            int64           `db:"yid"`
	SourceID       string          `db:"source_id"`
	Service        string          `db:"service"`
	School         string          `db:"school"`
	User           string          `db:"user"`
	Payload        string          `db:"payload"`
	Quantity       int             `db:"quantity"`
	Finished       int             `db:"finished"`
	Amount         decimal.Decimal `db:"amount"`
	UnitPrice      decimal.Decimal `db:"unit_price"`
	ChargeRate     decimal.Decimal `db:"charge_rate"`
	RefundAmount   decimal.Decimal `db:"refund_amount"`
	State          string          `db:"state"`
	Status         string          `db:"status"`
	TodayStatus    string          `db:"today_status"`
	Detail         string          `db:"detail"`
	CreatedAt      string          `db:"created_at"`
	UpdatedAt      string          `db:"updated_at"`
	PendingKind    string          `db:"pending_kind"`
	PendingState   string          `db:"pending_state"`
	PendingRequest string          `db:"pending_request"`
}
type jzOperation struct {
	ID             int64           `db:"id"`
	UID            int64           `db:"uid"`
	OrderID        int64           `db:"order_id"`
	RequestID      string          `db:"request_id"`
	SourceRequest  string          `db:"source_request"`
	Kind           string          `db:"kind"`
	State          string          `db:"state"`
	PayloadHash    string          `db:"payload_hash"`
	Payload        string          `db:"payload"`
	Amount         decimal.Decimal `db:"amount"`
	UnitPrice      decimal.Decimal `db:"unit_price"`
	ChargeRate     decimal.Decimal `db:"charge_rate"`
	Quantity       int             `db:"quantity"`
	BeforeQuantity int             `db:"before_quantity"`
	Receipt        string          `db:"receipt"`
	Message        string          `db:"message"`
	CreatedAt      string          `db:"created_at"`
	UpdatedAt      string          `db:"updated_at"`
}
type jzOrderView struct {
	jzForm
	ID               int64          `json:"id"`
	UID              int64          `json:"uid"`
	YID              int64          `json:"yid"`
	ServiceName      string         `json:"service_name"`
	Quantity         int            `json:"quantity"`
	Finished         int            `json:"finished"`
	Amount           string         `json:"amount"`
	UnitPrice        string         `json:"unit_price"`
	RefundAmount     string         `json:"refund_amount"`
	State            string         `json:"state"`
	Status           string         `json:"status"`
	TodayStatus      string         `json:"today_status"`
	Detail           map[string]any `json:"detail"`
	CreatedAt        string         `json:"created_at"`
	UpdatedAt        string         `json:"updated_at"`
	PendingOperation *jzPendingView `json:"pending_operation"`
	CanManage        bool           `json:"can_manage"`
	CanRenew         bool           `json:"can_renew"`
}
type jzPendingView struct {
	Kind      string `json:"kind"`
	State     string `json:"state"`
	RequestID string `json:"requestId"`
}
type jzIDRequest struct {
	ID int64 `json:"id" validate:"gt=0"`
}
type jzReceipt struct {
	ID      int64  `json:"id"`
	State   string `json:"state"`
	Message string `json:"message"`
}
type jzQuote struct {
	Amount     string          `json:"amount"`
	UnitPrice  string          `json:"unitPrice"`
	QuoteToken string          `json:"quoteToken"`
	Backfill   bool            `json:"backfill"`
	ChargeRate decimal.Decimal `json:"-"`
	BillingDay string          `json:"-"`
	DrillPlan  jzDrillPlan     `json:"-"`
}
type jzAddRequest struct {
	jzForm
	RequestID  string `json:"requestId" validate:"required,max=64"`
	QuoteToken string `json:"quoteToken" validate:"required,max=200"`
}

const jzOrderBaseSelect = `SELECT o.id,o.uid,COALESCE(o.yid,0) yid,o.source_id,o.service,o.school,o.user,o.payload,o.quantity,o.finished,o.amount,o.unit_price,o.charge_rate,o.refund_amount,o.state,o.status,o.today_status,o.detail,o.created_at,o.updated_at FROM xl_study_jz_order o`
const jzOrderSelect = `SELECT o.id,o.uid,COALESCE(o.yid,0) yid,o.source_id,o.service,o.school,o.user,o.payload,o.quantity,o.finished,o.amount,o.unit_price,o.charge_rate,o.refund_amount,o.state,o.status,o.today_status,o.detail,o.created_at,o.updated_at,COALESCE((SELECT kind FROM xl_study_jz_operation p WHERE p.order_id=o.id AND p.state IN ('prepared','unknown','acknowledged') ORDER BY p.id LIMIT 1),'') pending_kind,COALESCE((SELECT state FROM xl_study_jz_operation p WHERE p.order_id=o.id AND p.state IN ('prepared','unknown','acknowledged') ORDER BY p.id LIMIT 1),'') pending_state,COALESCE((SELECT request_id FROM xl_study_jz_operation p WHERE p.order_id=o.id AND p.state IN ('prepared','unknown','acknowledged') ORDER BY p.id LIMIT 1),'') pending_request FROM xl_study_jz_order o`

func ensureJuziSchema(ctx context.Context) error {
	for _, statement := range []string{
		`CREATE TABLE IF NOT EXISTS xl_study_jz_order (
 id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,uid BIGINT NOT NULL,yid BIGINT NULL,source_id CHAR(64) NOT NULL,
 service VARCHAR(8) NOT NULL,school VARCHAR(200) NOT NULL,user VARCHAR(120) NOT NULL,payload MEDIUMTEXT NOT NULL,
 quantity INT NOT NULL,finished INT NOT NULL DEFAULT 0,amount DECIMAL(18,6) NOT NULL,unit_price DECIMAL(18,8) NOT NULL,charge_rate DECIMAL(18,8) NOT NULL,refund_amount DECIMAL(18,6) NOT NULL DEFAULT 0,
 state VARCHAR(20) NOT NULL DEFAULT 'pending',status VARCHAR(96) NOT NULL DEFAULT '提交中',today_status VARCHAR(120) NOT NULL DEFAULT '',detail MEDIUMTEXT NOT NULL,
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
 UNIQUE KEY jz_upstream(source_id,service,yid),KEY jz_owner(uid,id),KEY jz_sync(source_id,state,id),KEY jz_account(source_id,service,school,user)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS xl_study_jz_operation (
 id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,uid BIGINT NOT NULL,order_id BIGINT NOT NULL,request_id VARCHAR(64) NOT NULL,source_request CHAR(32) NOT NULL,
 kind VARCHAR(12) NOT NULL,state VARCHAR(20) NOT NULL DEFAULT 'prepared',payload_hash CHAR(64) NOT NULL,payload MEDIUMTEXT NOT NULL,
 amount DECIMAL(18,6) NOT NULL,unit_price DECIMAL(18,8) NOT NULL,charge_rate DECIMAL(18,8) NOT NULL,quantity INT NOT NULL,before_quantity INT NOT NULL,receipt MEDIUMTEXT NOT NULL,message VARCHAR(1000) NOT NULL DEFAULT '',
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
 UNIQUE KEY jz_request(uid,request_id),UNIQUE KEY jz_source_request(source_request),KEY jz_op_order(order_id,state,id),KEY jz_op_owner(uid,state,id)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	} {
		if _, e := db.ExecContext(ctx, statement); e != nil {
			return e
		}
	}
	return nil
}
func jzGetOrder(ctx context.Context, id, uid int64) (jzOrderRow, error) {
	var row jzOrderRow
	e := db.GetContext(ctx, &row, jzOrderSelect+" WHERE o.id=? AND o.uid=?", id, uid)
	if e != nil {
		return row, fmt.Errorf("订单不存在或无权访问")
	}
	return row, nil
}
func jzOrderForRequest(ctx context.Context, r *http.Request, id int64) (jzOrderRow, error) {
	if !xtIsAdmin(r) {
		return jzGetOrder(ctx, id, mustGetUID(r))
	}
	var row jzOrderRow
	e := db.GetContext(ctx, &row, jzOrderSelect+" WHERE o.id=?", id)
	if e != nil {
		return row, fmt.Errorf("订单不存在或无权访问")
	}
	return row, nil
}
func jzFindOperation(ctx context.Context, uid int64, requestID string) (jzOperation, bool, error) {
	var op jzOperation
	e := db.GetContext(ctx, &op, "SELECT * FROM xl_study_jz_operation WHERE uid=? AND request_id=?", uid, requestID)
	if errors.Is(e, sql.ErrNoRows) {
		return op, false, nil
	}
	if e != nil {
		return op, false, fmt.Errorf("原请求读取失败")
	}
	return op, true, nil
}
func jzReadOperation(ctx context.Context, id int64) (jzOperation, error) {
	var op jzOperation
	e := db.GetContext(ctx, &op, "SELECT * FROM xl_study_jz_operation WHERE id=?", id)
	if e != nil {
		return op, fmt.Errorf("原请求读取失败")
	}
	return op, nil
}
func jzDecodeForm(row jzOrderRow) (jzForm, error) {
	var f jzForm
	raw, e := huoyuanDecrypt(row.Payload)
	if e != nil {
		return f, fmt.Errorf("订单资料读取失败")
	}
	if json.Unmarshal([]byte(raw), &f) != nil {
		return f, fmt.Errorf("订单资料读取失败")
	}
	return f, nil
}
func jzView(row jzOrderRow, viewer int64) (jzOrderView, error) {
	f, e := jzDecodeForm(row)
	if e != nil {
		return jzOrderView{}, e
	}
	f.Pass = ""
	f.SportNum = row.Quantity
	f.School = row.School
	detail := map[string]any{}
	if row.Detail != "" {
		if json.Unmarshal([]byte(row.Detail), &detail) != nil {
			return jzOrderView{}, fmt.Errorf("订单详情读取失败")
		}
	}
	var pending *jzPendingView
	if row.PendingKind != "" {
		pending = &jzPendingView{row.PendingKind, row.PendingState, row.PendingRequest}
	}
	return jzOrderView{jzForm: f, ID: row.ID, UID: row.UID, YID: row.YID, ServiceName: jzServiceName(row.Service), Quantity: row.Quantity, Finished: row.Finished, Amount: row.Amount.String(), UnitPrice: row.UnitPrice.String(), RefundAmount: row.RefundAmount.String(), State: row.State, Status: row.Status, TodayStatus: row.TodayStatus, Detail: detail, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, PendingOperation: pending, CanManage: row.UID == viewer, CanRenew: row.Service == "ttts"}, nil
}
func jzSendOrder(w http.ResponseWriter, row jzOrderRow, viewer int64) {
	v, e := jzView(row, viewer)
	if e != nil {
		sendError(w, e.Error(), 500)
		return
	}
	sendSuccess(w, v, "获取成功")
}
func jzOrdersHandler(w http.ResponseWriter, r *http.Request) {
	page, size := xtPagination(r)
	where := "1=1"
	args := []any{}
	if !xtIsAdmin(r) {
		where = "o.uid=?"
		args = append(args, mustGetUID(r))
	} else if value := strings.TrimSpace(r.URL.Query().Get("uid")); value != "" {
		uid, e := strconv.ParseInt(value, 10, 64)
		if e != nil || uid < 1 {
			sendError(w, "用户UID无效", 400)
			return
		}
		where = "o.uid=?"
		args = append(args, uid)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("keyword")); q != "" {
		where += " AND (CAST(o.id AS CHAR)=? OR o.user LIKE ? OR o.school LIKE ?)"
		args = append(args, q, "%"+q+"%", "%"+q+"%")
	}
	for _, field := range []string{"service", "status"} {
		if value := r.URL.Query().Get(field); value != "" {
			if field == "status" {
				where += " AND (o.status=? OR o.today_status=?)"
				args = append(args, value, value)
				continue
			}
			where += " AND o." + field + "=?"
			args = append(args, value)
		}
	}
	var total int
	if e := db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM xl_study_jz_order o WHERE "+where, args...); e != nil {
		sendError(w, "订单读取失败", 500)
		return
	}
	rows := []jzOrderRow{}
	args = append(args, size, (page-1)*size)
	if e := db.SelectContext(r.Context(), &rows, jzOrderSelect+" WHERE "+where+" ORDER BY o.id DESC LIMIT ? OFFSET ?", args...); e != nil {
		sendError(w, "订单读取失败", 500)
		return
	}
	views := make([]jzOrderView, 0, len(rows))
	for _, row := range rows {
		v, e := jzView(row, mustGetUID(r))
		if e != nil {
			sendError(w, e.Error(), 500)
			return
		}
		views = append(views, v)
	}
	sendSuccess(w, struct {
		Records []jzOrderView `json:"records"`
		Total   int           `json:"total"`
	}{views, total}, "获取成功")
}
func jzEncode(value any) (string, error) {
	raw, e := json.Marshal(value)
	if e != nil {
		return "", fmt.Errorf("请求资料无效")
	}
	v, e := huoyuanEncrypt(string(raw))
	if e != nil {
		return "", fmt.Errorf("请求资料保护失败")
	}
	return v, nil
}
func jzOperationPayload(op jzOperation) (map[string]any, error) {
	raw, e := huoyuanDecrypt(op.Payload)
	if e != nil {
		return nil, fmt.Errorf("原请求资料读取失败")
	}
	var p map[string]any
	if json.Unmarshal([]byte(raw), &p) != nil {
		return nil, fmt.Errorf("原请求资料读取失败")
	}
	return p, nil
}
func jzAccountPending(ctx context.Context, c *jzClient, service, school, user string) error {
	var count int
	schoolClause := "o.school=?"
	args := []any{c.sourceID, service, school}
	if service == "ttts" {
		schoolClause = "(o.school=? OR o.school='' OR ?='')"
		args = append(args, school)
	}
	args = append(args, user)
	e := db.GetContext(ctx, &count, `SELECT COUNT(*) FROM xl_study_jz_operation p JOIN xl_study_jz_order o ON o.id=p.order_id WHERE o.source_id=? AND o.service=? AND `+schoolClause+` AND o.user=? AND p.state IN ('prepared','unknown','acknowledged')`, args...)
	if e != nil {
		return fmt.Errorf("请求状态读取失败")
	}
	if count > 0 {
		return fmt.Errorf("该账号有待确认请求，请先恢复原请求")
	}
	return nil
}
func jzInsertOperation(ctx context.Context, tx *sqlx.Tx, row jzOrderRow, kind, requestID, hash, payload string, quantity int, amount, unit decimal.Decimal) (int64, error) {
	sourceRequest := jzDigest([]any{row.SourceID, row.UID, kind, requestID})[:32]
	result, e := tx.ExecContext(ctx, `INSERT INTO xl_study_jz_operation(uid,order_id,request_id,source_request,kind,payload_hash,payload,amount,unit_price,charge_rate,quantity,before_quantity,receipt) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,'')`, row.UID, row.ID, requestID, sourceRequest, kind, hash, payload, amount.String(), unit.String(), row.ChargeRate.String(), quantity, row.Quantity)
	if e != nil {
		return 0, fmt.Errorf("请求记录创建失败，请核对原请求")
	}
	id, e := result.LastInsertId()
	return id, e
}
func jzReserveOrder(ctx context.Context, c *jzClient, uid int64, req jzAddRequest, q jzQuote) (jzOperation, error) {
	displayForm := req.jzForm
	if len(q.DrillPlan) != len(req.DrillPlan) {
		return jzOperation{}, fmt.Errorf("作业组合报价已变化，请重新确认")
	}
	for i, item := range q.DrillPlan {
		if item.Key != req.DrillPlan[i].Key || item.Grade != req.DrillPlan[i].Grade || !jzValidateText(item.Name, 200) {
			return jzOperation{}, fmt.Errorf("作业组合报价已变化，请重新确认")
		}
	}
	displayForm.DrillPlan = append(jzDrillPlan(nil), q.DrillPlan...)
	payload, e := jzEncode(displayForm)
	if e != nil {
		return jzOperation{}, e
	}
	intent := jzPayload(req.jzForm)
	intent["_billingDay"] = q.BillingDay
	upstream, e := jzEncode(intent)
	if e != nil {
		return jzOperation{}, e
	}
	var opID, orderID int64
	readyToCommit := false
	amount, e := decimal.NewFromString(q.Amount)
	if e != nil {
		return jzOperation{}, e
	}
	unit, e := decimal.NewFromString(q.UnitPrice)
	if e != nil {
		return jzOperation{}, e
	}
	if (req.Service == "ttts" || req.Service == "hqt") && q.Backfill {
		unit = unit.Mul(decimal.RequireFromString("1.5"))
	}
	if req.Service == "tsn" || req.Service == "tsn2" {
		unit = unit.Mul(req.Distance)
	}
	e = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		rate, err := jzLockedRate(ctx, tx, uid)
		if err != nil {
			return err
		}
		if !q.ChargeRate.IsPositive() || !rate.Equal(q.ChargeRate) {
			return fmt.Errorf("用户费率已变化，请重新确认金额")
		}
		result, e := tx.ExecContext(ctx, `INSERT INTO xl_study_jz_order(uid,source_id,service,school,user,payload,quantity,amount,unit_price,charge_rate,detail) VALUES(?,?,?,?,?,?,?,?,?,?,'{}')`, uid, c.sourceID, req.Service, req.School, req.User, payload, req.SportNum, amount.String(), unit.String(), q.ChargeRate.String())
		if e != nil {
			return fmt.Errorf("订单记录创建失败")
		}
		id, e := result.LastInsertId()
		if e != nil {
			return e
		}
		orderID = id
		row := jzOrderRow{ID: id, UID: uid, SourceID: c.sourceID, Quantity: 0, ChargeRate: q.ChargeRate}
		opID, e = jzInsertOperation(ctx, tx, row, "order", req.RequestID, jzDigest(req.jzForm), upstream, req.SportNum, amount, unit)
		if e != nil {
			return e
		}
		if e = xtChangeBalance(ctx, tx, uid, amount.Neg(), "橘子运动下单预扣", fmt.Sprintf("橘子订单 #%d；%s；账号：%s；次数：%d；扣除：¥%s", id, jzServiceName(req.Service), req.User, req.SportNum, q.Amount)); e != nil {
			return e
		}
		readyToCommit = true
		return nil
	})
	if e != nil {
		if readyToCommit {
			return jzOperation{ID: opID, OrderID: orderID, UID: uid, State: "prepared"}, fmt.Errorf("请求保存结果待核对，请保留原请求编号")
		}
		return jzOperation{}, e
	}
	op, e := jzReadOperation(ctx, opID)
	if e != nil {
		return jzOperation{ID: opID, OrderID: orderID, UID: uid, State: "prepared"}, e
	}
	return op, nil
}
