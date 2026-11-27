package main

import (
	"context"
	"fmt"
	"regexp"

	json "github.com/goccy/go-json"
	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

var jzSettledRequestPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
var jzReceiptMoneyPattern = regexp.MustCompile(`^[0-9]{1,12}(?:\.[0-9]{1,6})?$`)

// A status alone never authorizes credit. Match the durable settlement receipt
// against the independently checked order progress before creating a local ack.
func jzAcceptSettledRefund(row jzOrderRow, finished int, wire gjson.Result) (jzAcceptedReceipt, error) {
	rid := wire.Get("requestId").String()
	if !jzSettledRequestPattern.MatchString(rid) {
		return jzAcceptedReceipt{}, fmt.Errorf("退款结算回执编号无效")
	}
	op := jzOperation{Kind: "refund", SourceRequest: rid, BeforeQuantity: row.Quantity}
	ack, err := jzAcceptReceipt(row, op, wire)
	if err != nil {
		return ack, err
	}
	r := wire.Get("receipt")
	total, totalOK := jzJSONInteger(r.Get("totalQuantity"), 100000)
	actualFinished, finishedOK := jzJSONInteger(r.Get("finished"), row.Quantity)
	amount := r.Get("refundedAmount")
	if !jzSchoolMatches(row.Service, row.School, r.Get("school")) || r.Get("account").Type != gjson.String || r.Get("account").String() != row.User ||
		!totalOK || total != row.Quantity || !finishedOK || actualFinished != finished || finished < row.Finished ||
		ack.RefundedTimes > row.Quantity-finished || (amount.Type != gjson.String && amount.Type != gjson.Number) || !jzReceiptMoneyPattern.MatchString(amount.String()) {
		return ack, fmt.Errorf("退款结算回执与订单不符，请核对")
	}
	ack.VerifiedFinished = &actualFinished
	return ack, nil
}

// Callers hold the account lock. This path only reads refund_receipt and settles
// the local wallet; it must never send refund, recover, or a new paid request.
func jzSyncSettledRefund(ctx context.Context, c *jzClient, row jzOrderRow, finished int) (jzOrderRow, error) {
	wire, err := c.call(ctx, row.Service, "refund_receipt", map[string]any{"id": row.YID})
	if err != nil || !jzSuccess(wire) || wire.Get("operationState").String() != "success" {
		return row, fmt.Errorf("上游已退款，结算回执暂未确认，请稍后刷新；不会重复申请退款")
	}
	ack, err := jzAcceptSettledRefund(row, finished, wire)
	if err != nil {
		return row, err
	}
	opID, err := jzRecordSettledRefund(ctx, row, ack, wire.Get("requestId").String())
	if err != nil {
		return row, fmt.Errorf("上游已退款，本站结算需核对原请求及扣款记录，请稍后刷新")
	}
	if err = jzSettleOperation(ctx, opID); err != nil {
		return row, fmt.Errorf("退款回执已保存，本站入账尚未完成，请稍后刷新或恢复原请求")
	}
	return jzGetOrder(ctx, row.ID, row.UID)
}

func jzRecordSettledRefund(ctx context.Context, expected jzOrderRow, ack jzAcceptedReceipt, sourceRequest string) (int64, error) {
	var opID int64
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		// Match the settlement lock order: operation before order. A pending
		// refund is completed in place so its original request remains reusable.
		ops := []jzOperation{}
		if err := tx.SelectContext(ctx, &ops, `SELECT * FROM xl_study_jz_operation WHERE order_id=? AND uid=? AND (state IN ('prepared','unknown','acknowledged') OR (kind='refund' AND state='success')) ORDER BY id FOR UPDATE`, expected.ID, expected.UID); err != nil {
			return err
		}
		var row jzOrderRow
		if err := tx.GetContext(ctx, &row, jzOrderBaseSelect+" WHERE o.id=? FOR UPDATE", expected.ID); err != nil {
			return err
		}
		if row.UID != expected.UID || row.SourceID != expected.SourceID || row.Service != expected.Service || row.User != expected.User ||
			row.YID != ack.OrderID || row.Quantity != expected.Quantity || row.State != "confirmed" || ack.VerifiedFinished == nil ||
			row.Finished > *ack.VerifiedFinished || *ack.VerifiedFinished > row.Quantity || ack.RefundedTimes < 0 || ack.RefundedTimes > row.Quantity-*ack.VerifiedFinished {
			return fmt.Errorf("退款订单状态已变化")
		}
		for _, op := range ops {
			if op.Kind == "refund" && op.State == "success" {
				if row.Status != "已退款" || row.RefundAmount.IsNegative() {
					return fmt.Errorf("已结算退款记录不一致")
				}
				opID = op.ID
				return nil
			}
		}
		if row.Status == "已退款" || !row.RefundAmount.IsZero() || len(ops) > 1 || (len(ops) == 1 && ops[0].Kind != "refund") {
			return fmt.Errorf("原退款或待确认请求需核对")
		}
		raw, err := json.Marshal(struct {
			jzAcceptedReceipt
			SourceReceiptID string `json:"sourceReceiptId"`
		}{ack, sourceRequest})
		if err != nil {
			return err
		}
		if len(ops) == 1 {
			op := ops[0]
			if op.BeforeQuantity != row.Quantity {
				return fmt.Errorf("原退款请求次数不符")
			}
			if op.State == "acknowledged" {
				var prior jzAcceptedReceipt
				if json.Unmarshal([]byte(op.Receipt), &prior) != nil || prior.OrderID != ack.OrderID || prior.RefundedTimes != ack.RefundedTimes || (prior.VerifiedFinished != nil && *prior.VerifiedFinished != *ack.VerifiedFinished) {
					return fmt.Errorf("原退款回执冲突")
				}
			}
			if _, err = tx.ExecContext(ctx, "UPDATE xl_study_jz_operation SET state='acknowledged',receipt=? WHERE id=? AND state IN ('prepared','unknown','acknowledged')", string(raw), op.ID); err != nil {
				return err
			}
			opID = op.ID
			return nil
		}
		requestID := jzDigest([]any{"refund-sync", row.SourceID, row.UID, row.ID, sourceRequest})[:32]
		localSource := jzDigest([]any{"refund-sync-source", row.SourceID, row.UID, row.ID, sourceRequest})[:32]
		result, err := tx.ExecContext(ctx, `INSERT INTO xl_study_jz_operation(uid,order_id,request_id,source_request,kind,state,payload_hash,payload,amount,unit_price,charge_rate,quantity,before_quantity,receipt,message) VALUES(?,?,?,?,'refund','acknowledged',?,'',?,?,?,0,?,?,'上游已结算退款同步')`, row.UID, row.ID, requestID, localSource, jzDigest([]any{"refund-sync", row.ID, sourceRequest}), decimal.Zero.String(), row.UnitPrice.String(), row.ChargeRate.String(), row.Quantity, string(raw))
		if err != nil {
			return err
		}
		opID, err = result.LastInsertId()
		return err
	})
	return opID, err
}
