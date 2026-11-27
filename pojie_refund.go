package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	json "github.com/goccy/go-json"
	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// 退款按下单时快照的供应商成本比例换算，供应商余额金额不直接写入本站钱包。
func pjRefundFromReceipt(row pjOrderRow, response gjson.Result, isPack bool) (decimal.Decimal, error) {
	text := firstNonEmpty(response.Get("data.amount").String(), response.Get("amount").String())
	if isPack {
		// PHP can rebase its account balance when the account rate changes.
		// amount retains the original debit unit; money is today's wallet credit.
		text = firstNonEmpty(response.Get("amount").String(), response.Get("data.amount").String(), response.Get("money").String(), response.Get("data.money").String())
	}
	amount, e := decimal.NewFromString(text)
	cap := row.SourceCost.Mul(decimal.NewFromInt(int64(row.RunTimes)))
	if row.SourceAmount.IsPositive() {
		cap = row.SourceAmount
	}
	if e != nil || amount.IsNegative() || !cap.IsPositive() || amount.GreaterThan(cap) {
		return decimal.Zero, fmt.Errorf("上游退款金额或原成本待核对，请联系客服处理")
	}
	scale := max(int32(4), -row.Amount.Exponent())
	credit := row.Amount.Mul(amount).Div(cap).Truncate(scale)
	if credit.GreaterThan(row.Amount) || credit.LessThan(row.RefundAmount) {
		return decimal.Zero, fmt.Errorf("退款结算金额待核对")
	}
	return credit, nil
}
func pjSettleRefund(ctx context.Context, row pjOrderRow, isPack bool) error {
	return RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var locked pjOrderRow
		if e := tx.GetContext(ctx, &locked, pjOrderSelect+" WHERE id=? AND uid=? FOR UPDATE", row.ID, row.UID); e != nil {
			return fmt.Errorf("退款记录读取失败")
		}
		if locked.RefundState == "done" {
			return nil
		}
		if locked.RefundState != "acknowledged" || locked.RefundReceipt == "" {
			return fmt.Errorf("退款回执尚未确认")
		}
		credit, e := pjRefundFromReceipt(locked, gjson.Parse(locked.RefundReceipt), isPack)
		if e != nil {
			return e
		}
		difference := credit.Sub(locked.RefundAmount)
		if difference.IsPositive() {
			if e = xtChangeBalance(ctx, tx, locked.UID, difference, "破界退款", fmt.Sprintf("破界订单 #%d；本次退回：¥%s；累计退款：¥%s", locked.ID, difference.String(), credit.String())); e != nil {
				return e
			}
		}
		_, e = tx.ExecContext(ctx, "UPDATE xl_study_pj_order SET refund_state='done',refund_amount=?,status='已退款',info=? WHERE id=?", credit.String(), "已退回 ¥"+credit.String(), locked.ID)
		return e
	})
}

// The gateway exposes an authoritative refund record even when the write
// response was lost. Its completed state and credited money are both required.
func pjRecoveredRefundReceipt(row pjOrderRow, response gjson.Result) (string, error) {
	d := response.Get("data")
	if d.Get("yid").String() != row.YID || d.Get("user").String() != row.User || d.Get("platform").String() != row.Platform || d.Get("submit_state").String() != "confirmed" || d.Get("refund_state").String() != "done" || d.Get("status").String() != "已退款" {
		return "", fmt.Errorf("退款结果尚未确认，请稍后同步或联系客服核对")
	}
	amount := d.Get("refund_basis")
	if !amount.Exists() {
		amount = d.Get("refund_money")
	}
	if amount.Type != gjson.String && amount.Type != gjson.Number {
		return "", fmt.Errorf("上游退款金额待核对")
	}
	raw, _ := json.Marshal(map[string]string{"amount": amount.String()})
	if _, e := pjRefundFromReceipt(row, gjson.ParseBytes(raw), true); e != nil {
		return "", e
	}
	return string(raw), nil
}
func pjRecoverRefund(ctx context.Context, c *pjClient, row pjOrderRow) (pjOrderRow, error) {
	response, e := c.call(ctx, "detail", map[string]any{"id": row.YID})
	if e != nil {
		return row, e
	}
	receipt, e := pjRecoveredRefundReceipt(row, response)
	if e != nil {
		return row, e
	}
	_, e = db.ExecContext(ctx, "UPDATE xl_study_pj_order SET refund_state='acknowledged',refund_receipt=? WHERE id=? AND refund_state='sending'", receipt, row.ID)
	if e != nil {
		return row, fmt.Errorf("退款回执保存失败，请稍后同步")
	}
	if e = pjSettleRefund(ctx, row, true); e != nil {
		return row, e
	}
	return pjGetOrder(ctx, row.ID, row.UID)
}
func pjRefundHandler(w http.ResponseWriter, r *http.Request) {
	var req pjIDRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 100*time.Second)
	defer cancel()
	row, e := pjOrderForRequest(ctx, r, req.ID)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	unlock, e := xtLock(ctx, fmt.Sprintf("pojie:order:%d", row.ID))
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	defer unlock()
	row, e = pjGetOrder(ctx, row.ID, row.UID)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if row.RefundState == "done" {
		pjSendOrder(w, row)
		return
	}
	c, e := pjNewClient(ctx)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if row.SourceID != c.sourceID {
		sendError(w, "订单货源已变化，请恢复原破界配置", 400)
		return
	}
	if row.State != "confirmed" || row.YID == "" {
		sendError(w, "订单提交结果未确认，暂不能申请退款", 400)
		return
	}
	if !row.SourceAmount.IsPositive() && !row.SourceCost.IsPositive() {
		sendError(w, "该直连订单缺少上游成本凭据，请联系客服核对退款", 400)
		return
	}
	if row.RefundState == "sending" {
		if c.isPack {
			recovered, err := pjRecoverRefund(ctx, c, row)
			if err == nil {
				pjSendOrder(w, recovered)
				return
			}
			sendError(w, err.Error(), 400)
			return
		}
		sendError(w, "退款结果尚未确认，请联系客服核对，勿重复申请", 400)
		return
	}
	if row.RefundState == "idle" {
		result, e := db.ExecContext(ctx, "UPDATE xl_study_pj_order SET refund_state='sending',info='退款处理中，请勿重复申请' WHERE id=? AND refund_state='idle'", row.ID)
		if e != nil {
			sendError(w, "退款请求保存失败", 400)
			return
		}
		n, e := result.RowsAffected()
		if e != nil || n != 1 {
			sendError(w, "退款正在处理，请稍后查看", 400)
			return
		}
		response, callErr := c.call(ctx, "tk", map[string]any{"id": row.YID})
		if callErr != nil {
			var upstream *pjUpstreamError
			if errors.As(callErr, &upstream) && upstream.certain {
				_, e = db.ExecContext(ctx, "UPDATE xl_study_pj_order SET refund_state='idle',info=? WHERE id=? AND refund_state='sending'", callErr.Error(), row.ID)
				if e == nil {
					sendError(w, callErr.Error(), 400)
					return
				}
			}
			sendError(w, "退款结果尚未确认，请联系客服核对，勿重复申请", 400)
			return
		}
		// 只落库结算必需的金额，不保存可能含凭据的完整上游响应。
		safe := map[string]any{"amount": firstNonEmpty(response.Get("data.amount").String(), response.Get("amount").String()), "money": firstNonEmpty(response.Get("money").String(), response.Get("data.money").String())}
		raw, _ := json.Marshal(safe)
		if _, e = db.ExecContext(ctx, "UPDATE xl_study_pj_order SET refund_state='acknowledged',refund_receipt=? WHERE id=? AND refund_state='sending'", string(raw), row.ID); e != nil {
			sendError(w, "退款回执保存待核对，请勿重复申请", 400)
			return
		}
		row.RefundState = "acknowledged"
		row.RefundReceipt = string(raw)
	}
	if e = pjSettleRefund(ctx, row, c.isPack); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	row, e = pjGetOrder(ctx, row.ID, row.UID)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	pjSendOrder(w, row)
}
