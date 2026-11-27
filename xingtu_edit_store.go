package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"time"

	json "github.com/goccy/go-json"
	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

type xtEditRow struct {
	ID          int64           `db:"id"`
	OrderID     int64           `db:"order_id"`
	UID         int64           `db:"uid"`
	RequestID   string          `db:"request_id"`
	PayloadHash string          `db:"payload_hash"`
	Payload     string          `db:"payload"`
	BeforeHash  string          `db:"before_hash"`
	BeforeCount int             `db:"before_count"`
	TargetCount int             `db:"target_count"`
	Amount      decimal.Decimal `db:"amount"`
	State       string          `db:"state"`
	Outcome     string          `db:"outcome"`
	Message     string          `db:"message"`
	CreatedAt   string          `db:"created_at"`
	UpdatedAt   string          `db:"updated_at"`
}

// 同一订单的编辑和删除互斥；使用同一个连接释放 MySQL 锁。
func xtLockOrder(ctx context.Context, id int64) (func(), error) {
	return xtLock(ctx, fmt.Sprintf("xingtu:order:%d", id))
}

func xtLock(ctx context.Context, key string) (func(), error) {
	conn, err := db.Connx(ctx)
	if err != nil {
		return nil, fmt.Errorf("订单操作暂不可用")
	}
	var locked sql.NullInt64
	if err = conn.GetContext(ctx, &locked, "SELECT GET_LOCK(?,0)", key); err != nil || !locked.Valid || locked.Int64 != 1 {
		if err != nil || !locked.Valid {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
		_ = conn.Close()
		return nil, fmt.Errorf("订单正在处理中，请稍后刷新查看")
	}
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var released sql.NullInt64
		if err := conn.GetContext(ctx, &released, "SELECT RELEASE_LOCK(?)", key); err != nil || !released.Valid || released.Int64 != 1 {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
		_ = conn.Close()
	}, nil
}

func xtFindEditRequest(ctx context.Context, uid int64, requestID string) (xtEditRow, bool, error) {
	var row xtEditRow
	err := db.GetContext(ctx, &row, "SELECT * FROM xl_study_xt_edit WHERE uid=? AND request_id=?", uid, requestID)
	if errors.Is(err, sql.ErrNoRows) {
		return row, false, nil
	}
	if err != nil {
		return row, false, fmt.Errorf("编辑记录读取失败")
	}
	return row, true, nil
}

func xtPendingEdit(ctx context.Context, orderID int64) (xtEditRow, bool, error) {
	var row xtEditRow
	err := db.GetContext(ctx, &row, "SELECT * FROM xl_study_xt_edit WHERE order_id=? AND state='pending' ORDER BY id LIMIT 1", orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return row, false, nil
	}
	if err != nil {
		return row, false, fmt.Errorf("编辑记录读取失败")
	}
	return row, true, nil
}

func xtReserveEdit(ctx context.Context, row xtOrderRow, req xtEditRequest, form xtForm, amount decimal.Decimal) (xtEditRow, error) {
	op := xtEditRow{OrderID: row.ID, UID: row.UID, RequestID: req.RequestID, PayloadHash: xtDigest(req.xtEditForm), BeforeHash: xtDigest(row.Payload), TargetCount: form.Count, Amount: amount, State: "pending"}
	previous, err := xtDecodeForm(row)
	if err != nil {
		return op, err
	}
	op.BeforeCount = previous.Count
	body, err := json.Marshal(form)
	if err != nil {
		return op, fmt.Errorf("编辑资料无效")
	}
	op.Payload, err = huoyuanEncrypt(string(body))
	if err != nil {
		return op, fmt.Errorf("编辑资料保护失败")
	}
	err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var locked xtOrderRow
		if e := tx.GetContext(ctx, &locked, "SELECT * FROM xl_study_xt_order WHERE id=? AND uid=? FOR UPDATE", row.ID, row.UID); e != nil {
			return fmt.Errorf("订单不存在或无权操作")
		}
		if locked.State != "confirmed" || locked.Status == 8 || locked.Payload != row.Payload || !locked.Amount.Equal(row.Amount) || locked.SourceID != row.SourceID || locked.YID != row.YID {
			return fmt.Errorf("订单已变化，请重新确认费用")
		}
		var count int
		if e := tx.GetContext(ctx, &count, "SELECT COUNT(*) FROM xl_study_xt_edit WHERE order_id=? AND state='pending'", row.ID); e != nil {
			return fmt.Errorf("编辑记录读取失败")
		}
		if count != 0 {
			return fmt.Errorf("上次编辑结果待核对，请先同步订单")
		}
		result, e := tx.ExecContext(ctx, "INSERT INTO xl_study_xt_edit(order_id,uid,request_id,payload_hash,payload,before_hash,before_count,target_count,amount) VALUES(?,?,?,?,?,?,?,?,?)", op.OrderID, op.UID, op.RequestID, op.PayloadHash, op.Payload, op.BeforeHash, op.BeforeCount, op.TargetCount, op.Amount.String())
		if e != nil {
			return fmt.Errorf("编辑记录保存失败，请核对原请求")
		}
		op.ID, e = result.LastInsertId()
		if e != nil {
			return fmt.Errorf("编辑记录保存失败")
		}
		if amount.IsPositive() {
			if e = xtChangeBalance(ctx, tx, row.UID, amount.Neg(), "星途追加预扣", xtAppendLog(row, op.BeforeCount, op.TargetCount, amount, "预扣")); e != nil {
				return e
			}
		}
		_, e = tx.ExecContext(ctx, "UPDATE xl_study_xt_order SET remarks='编辑结果待核对' WHERE id=? AND uid=?", row.ID, row.UID)
		return e
	})
	return op, err
}

func xtFinishEdit(ctx context.Context, op xtEditRow) error {
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var order xtOrderRow
		if e := tx.GetContext(ctx, &order, "SELECT * FROM xl_study_xt_order WHERE id=? AND uid=? FOR UPDATE", op.OrderID, op.UID); e != nil {
			return fmt.Errorf("订单读取失败")
		}
		var locked xtEditRow
		if e := tx.GetContext(ctx, &locked, "SELECT * FROM xl_study_xt_edit WHERE id=? AND order_id=? AND uid=? FOR UPDATE", op.ID, op.OrderID, op.UID); e != nil {
			return fmt.Errorf("编辑记录读取失败")
		}
		if locked.State != "pending" {
			return nil
		}
		if (locked.Outcome != "accepted" && locked.Outcome != "rejected") || xtDigest(order.Payload) != locked.BeforeHash || order.State != "confirmed" || order.Status == 8 {
			return fmt.Errorf("编辑结果待核对")
		}
		state := "confirmed"
		if locked.Outcome == "accepted" {
			if _, e := tx.ExecContext(ctx, "UPDATE xl_study_xt_order SET payload=?,amount=amount+?,remarks='' WHERE id=? AND uid=?", locked.Payload, locked.Amount.String(), op.OrderID, op.UID); e != nil {
				return e
			}
		} else {
			state = "rejected"
			if locked.Amount.IsPositive() {
				if e := xtChangeBalance(ctx, tx, op.UID, locked.Amount, "星途追加退回", xtAppendLog(order, locked.BeforeCount, locked.TargetCount, locked.Amount, "未受理退回")); e != nil {
					return e
				}
			}
			if _, e := tx.ExecContext(ctx, "UPDATE xl_study_xt_order SET remarks=? WHERE id=? AND uid=?", xtLimitText(locked.Message, 1000), op.OrderID, op.UID); e != nil {
				return e
			}
		}
		_, e := tx.ExecContext(ctx, "UPDATE xl_study_xt_edit SET state=? WHERE id=? AND state='pending'", state, locked.ID)
		return e
	})
	if err != nil {
		return fmt.Errorf("编辑结果保存待核对，请同步原订单")
	}
	return nil
}

func xtEditReceipt(op xtEditRow) xtReceipt {
	if op.State == "pending" {
		return xtReceipt{op.OrderID, op.State, "编辑结果待核对，请同步原订单，勿重复提交"}
	}
	message := op.Message
	if op.State == "rejected" && op.Amount.IsPositive() {
		message += "，追加预扣已退回"
	}
	if op.State == "confirmed" && op.Amount.IsPositive() {
		message += "，追加扣费 ¥" + op.Amount.String()
	}
	return xtReceipt{op.OrderID, op.State, message}
}

func xtReconcileEdit(ctx context.Context, c *xtClient, row xtOrderRow) (xtOrderRow, error) {
	op, exists, err := xtPendingEdit(ctx, row.ID)
	if err != nil || !exists {
		return row, err
	}
	if op.UID != row.UID || row.SourceID != c.sourceID {
		return row, fmt.Errorf("编辑记录归属待核对")
	}
	if op.Outcome == "" {
		data, e := c.call(ctx, "order_detail", url.Values{"order_id": {row.YID}})
		if e != nil {
			return row, e
		}
		if !xtEditResultMatches(row, op, data) {
			return row, fmt.Errorf("上次编辑结果待核对，本次未重复扣费或提交")
		}
		if _, e = db.ExecContext(ctx, "UPDATE xl_study_xt_edit SET outcome='accepted',message='订单修改成功' WHERE id=? AND state='pending' AND outcome=''", op.ID); e != nil {
			return row, fmt.Errorf("编辑回执保存待核对")
		}
	}
	if err = xtFinishEdit(ctx, op); err != nil {
		return row, err
	}
	return xtGetOrder(ctx, row.ID, row.UID)
}

func xtEditResultMatches(row xtOrderRow, op xtEditRow, data gjson.Result) bool {
	count, valid := xtInteger(data.Get("count"), 100000)
	if !valid || count != op.TargetCount || data.Get("order_id").String() != row.YID || data.Get("account").String() != row.Account || data.Get("project_id").String() != row.ProjectID || data.Get("school").String() != row.School || xtFlag(data.Get("pending")) == 1 || data.Get("status").Int() == 8 {
		return false
	}
	// 增次数的权威回执可以确认整个原子编辑；仅改资料必须逐项有明确回执。
	if op.TargetCount > op.BeforeCount {
		return true
	}
	previous, err := xtDecodeForm(row)
	if err != nil {
		return false
	}
	updated, err := xtDecodeForm(xtOrderRow{Payload: op.Payload})
	if err != nil {
		return false
	}
	for key, pair := range map[string][2]string{"password": {previous.Password, updated.Password}, "identity_info": {previous.IdentityInfo, updated.IdentityInfo}, "device_info": {previous.DeviceInfo, updated.DeviceInfo}, "run_days": {xtDays(previous.RunDays), xtDays(updated.RunDays)}} {
		if pair[0] != pair[1] && (!data.Get(key).Exists() || data.Get(key).String() != pair[1]) {
			return false
		}
	}
	return true
}
