package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func xtDeleteHandler(w http.ResponseWriter, r *http.Request) {
	var req xtIDRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	uid := mustGetUID(r)
	result, err, _ := xtWrites.Do(fmt.Sprintf("delete:%d:%d", uid, req.ID), func() (any, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 100*time.Second)
		defer cancel()
		unlock, err := xtLockOrder(ctx, req.ID)
		if err != nil {
			return nil, err
		}
		defer unlock()
		row, err := xtOrderForRequest(ctx, r, req.ID)
		if err != nil {
			return nil, err
		}
		if row.State != "confirmed" {
			return nil, fmt.Errorf("订单结果待确认，暂不能删除")
		}
		c, err := xtNewClient(ctx)
		if err != nil {
			return nil, err
		}
		if row.SourceID != c.sourceID {
			return nil, fmt.Errorf("订单货源已变化")
		}
		row, err = xtReconcileEdit(ctx, c, row)
		if err != nil {
			return nil, err
		}
		// 先查询权威状态；已删除订单只结算，不重新发送删除请求。
		data, err := c.call(ctx, "order_detail", url.Values{"order_id": {row.YID}})
		if err != nil {
			return nil, err
		}
		if data.Get("order_id").String() != row.YID {
			return nil, fmt.Errorf("订单回执不匹配")
		}
		status, validStatus := xtInteger(data.Get("status"), 8)
		if !validStatus {
			return nil, fmt.Errorf("上游订单状态待核对")
		}
		if status == 7 {
			if row.BillingMethod == 3 {
				return nil, fmt.Errorf("该订单已结束，无剩余可退次数")
			}
			form, e := xtDecodeForm(row)
			if e != nil {
				return nil, e
			}
			count, validCount := xtInteger(data.Get("count"), 100000)
			done, validDone := xtInteger(data.Get("complete_count"), 100000)
			if !validCount || !validDone || count != form.Count || done < row.CompleteCount || done > count {
				return nil, fmt.Errorf("删除结算次数待核对")
			}
			if done == count {
				return nil, fmt.Errorf("该订单已结束，无剩余可退次数")
			}
		}
		if status != 8 {
			data, err = c.call(ctx, "delete", url.Values{"order_id": {row.YID}})
			if err != nil {
				return nil, err
			}
		}
		refund, err := xtSettleDeletion(ctx, row, data)
		if err != nil {
			return nil, fmt.Errorf("上游已删除，退款结算待核对，请再次同步或删除原订单")
		}
		return xtReceipt{row.ID, "confirmed", "订单已删除，退款 ¥" + refund.String()}, nil
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, result, "删除请求已处理")
}

func xtSettleDeletion(ctx context.Context, row xtOrderRow, data gjson.Result) (decimal.Decimal, error) {
	refund := decimal.Zero
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var locked xtOrderRow
		if e := tx.GetContext(ctx, &locked, "SELECT * FROM xl_study_xt_order WHERE id=? AND uid=? FOR UPDATE", row.ID, row.UID); e != nil {
			return fmt.Errorf("订单结算读取失败")
		}
		var e error
		refund, e = xtRefundFromReceipt(locked, data, int32(GetPriceScale(ctx)))
		if e != nil {
			return e
		}
		difference := refund.Sub(locked.RefundAmount)
		if difference.IsPositive() {
			content := fmt.Sprintf("%s；计费：%s；完成：%d / %d 次；本次退款：¥%s；累计退款：¥%s", xtOrderLogInfo(locked), xtBillingNames[locked.BillingMethod], data.Get("complete_count").Int(), data.Get("count").Int(), difference.String(), refund.String())
			if e = xtChangeBalance(ctx, tx, row.UID, difference, "星途删除退款", content); e != nil {
				return e
			}
		}
		_, e = tx.ExecContext(ctx, "UPDATE xl_study_xt_order SET status=8,refund_amount=GREATEST(refund_amount,?),complete_count=GREATEST(complete_count,?),remarks='订单已删除' WHERE id=?", refund.String(), data.Get("complete_count").Int(), row.ID)
		return e
	})
	if err != nil {
		return refund, fmt.Errorf("订单退款结算未完成，请稍后核对原订单")
	}
	return refund, nil
}
