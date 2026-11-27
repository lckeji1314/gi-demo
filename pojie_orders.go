package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func pjOrderQuote(ctx context.Context, c *pjClient, uid int64, form pjForm) (pjQuote, error) {
	if e := pjValidateForm(form); e != nil {
		return pjQuote{}, e
	}
	unit, e := pjUnitPrice(ctx, uid, form.Platform)
	if e != nil {
		return pjQuote{}, e
	}
	amount, e := pjCalculateFee(unit, form.RunTimes, int32(GetPriceScale(ctx)))
	if e != nil {
		return pjQuote{}, e
	}
	text := FormatPrice(amount, ctx)
	return pjQuote{Amount: text, UnitPrice: FormatPrice(unit, ctx), QuoteToken: pjMakeQuote(c.sourceID, uid, form, text)}, nil
}
func pjQuoteHandler(w http.ResponseWriter, r *http.Request) {
	var f pjForm
	if sendParseValidateError(w, ParseJSONAndValidate(r, &f)) {
		return
	}
	c, e := pjNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	q, e := pjOrderQuote(r.Context(), c, mustGetUID(r), f)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	sendSuccess(w, q, "报价成功")
}
func pjSourceCost(ctx context.Context, c *pjClient, platform string) (decimal.Decimal, error) {
	// 官方直连接口没有提供成本目录；不能把本站售价误认为供应商成本。
	if !c.isPack {
		return decimal.Zero, nil
	}
	r, e := c.call(ctx, "quote", map[string]any{"platform": platform, "run_times": 1})
	if e != nil {
		return decimal.Zero, e
	}
	cost, e := decimal.NewFromString(firstNonEmpty(r.Get("unit").String(), r.Get("data.unit").String()))
	if e != nil || !cost.IsPositive() || cost.GreaterThan(decimal.NewFromInt(99999999)) {
		return decimal.Zero, fmt.Errorf("上游单次价格不可用，请稍后重试")
	}
	return cost, nil
}
func pjAddHandler(w http.ResponseWriter, r *http.Request) {
	var req pjAddRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	if e := pjValidateForm(req.pjForm); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	uid := mustGetUID(r)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 150*time.Second)
	defer cancel()
	// 同一账号的请求在所有进程间串行，阻止不同请求编号的双击重复扣款。
	unlock, e := xtLock(ctx, "pojie:add:"+pjDigest([]any{uid, req.Platform, req.User})[:48])
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	defer unlock()
	old, exists, e := pjFindRequest(ctx, uid, req.RequestID)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if exists {
		if old.PayloadHash != pjDigest(req.pjForm) {
			sendError(w, "请求内容已变化，请查看原订单", 400)
			return
		}
		sendSuccess(w, pjReceipt{old.ID, old.State, pjSubmissionMessage(old)}, "原订单已记录")
		return
	}
	old, exists, e = pjFindDuplicate(ctx, uid, pjDigest(req.pjForm))
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if exists {
		sendSuccess(w, pjReceipt{old.ID, old.State, "相同订单已提交，请查看原订单"}, "原订单已记录")
		return
	}
	c, e := pjNewClient(ctx)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	quote, e := pjOrderQuote(ctx, c, uid, req.pjForm)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if e = pjCheckQuote(c.sourceID, uid, req.pjForm, quote.Amount, req.QuoteToken); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if _, e = c.query(ctx, pjPayload(req.pjForm, "")); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	cost, e := pjSourceCost(ctx, c, req.Platform)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	id, e := pjReserveOrder(ctx, uid, c, req, quote, cost)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	row, e := pjGetOrder(ctx, id, uid)
	if e != nil {
		sendSuccess(w, pjReceipt{id, "pending", "订单已记录，提交结果待核对"}, "订单请求已处理")
		return
	}
	response, callErr := c.call(ctx, "add", pjPayload(req.pjForm, row.StationRef))
	// Even a pending gateway response can carry its durable order number.
	// Preserve it before interpreting success so recovery never replays a purchase.
	if receiptID := pjResponseID(c, response); pjValidUpstreamID(receiptID) {
		_, _ = db.ExecContext(ctx, "UPDATE xl_study_pj_order SET receipt=? WHERE id=? AND state='pending'", receiptID, id)
	}
	if callErr != nil {
		var upstream *pjUpstreamError
		if errors.As(callErr, &upstream) && upstream.certain {
			if e = pjRejectOrder(ctx, id, callErr.Error()); e == nil {
				sendSuccess(w, pjReceipt{id, "rejected", callErr.Error() + "；已退回扣款"}, "订单请求已处理")
				return
			}
		}
		_, _ = db.ExecContext(ctx, "UPDATE xl_study_pj_order SET status='提交结果未确认',info='请同步原订单核对，勿重复下单' WHERE id=? AND state='pending'", id)
		sendSuccess(w, pjReceipt{id, "pending", "提交结果待核对，请同步原订单，勿重复下单"}, "订单请求已处理")
		return
	}
	yid := pjResponseID(c, response)
	if yid != "" {
		if _, e = db.ExecContext(ctx, "UPDATE xl_study_pj_order SET receipt=? WHERE id=? AND state='pending'", yid, id); e == nil {
			if c.isPack {
				e = pjSaveSourceAmount(ctx, row.ID, firstNonEmpty(response.Get("money").String(), response.Get("data.money").String()))
			}
			if e == nil {
				e = pjBindOrder(ctx, row, yid)
			}
		}
	} else {
		e = fmt.Errorf("下单回执缺少订单编号")
	}
	if e != nil {
		sendSuccess(w, pjReceipt{id, "pending", "下单回执待核对，请同步原订单"}, "订单请求已处理")
		return
	}
	sendSuccess(w, pjReceipt{id, "confirmed", "下单成功"}, "订单请求已处理")
}
func pjResponseID(c *pjClient, r gjson.Result) string {
	if c.isPack {
		return firstNonEmpty(r.Get("yid").String(), r.Get("data.yid").String())
	}
	return firstNonEmpty(r.Get("id").String(), r.Get("data.id").String())
}
func pjSubmissionMessage(row pjOrderRow) string {
	if row.State == "confirmed" {
		return "订单已提交"
	}
	if row.State == "rejected" {
		return "订单提交失败，扣款已退回"
	}
	return "订单提交结果待核对，请同步原订单"
}
func pjRecoverSubmission(ctx context.Context, c *pjClient, row pjOrderRow) (pjOrderRow, error) {
	if row.Receipt != "" {
		if c.isPack {
			// Gateway sync resolves its original pending submission by lookup;
			// unlike repeating order, this never sends another purchase.
			r, e := c.call(ctx, "jdtb", map[string]any{"id": row.Receipt})
			if e != nil {
				return row, e
			}
			d := r.Get("data")
			if d.Get("yid").String() != row.Receipt || d.Get("user").String() != row.User || d.Get("platform").String() != row.Platform {
				return row, fmt.Errorf("原订单回执不匹配")
			}
			if d.Get("submit_state").String() == "rejected" {
				if e = pjRejectOrder(ctx, row.ID, "上游提交失败，已退回扣款"); e != nil {
					return row, e
				}
				return pjGetOrder(ctx, row.ID, row.UID)
			}
			if d.Get("submit_state").String() != "confirmed" {
				return row, fmt.Errorf("上游订单仍在确认中，请稍后同步")
			}
			if e = pjSaveSourceAmount(ctx, row.ID, d.Get("money").String()); e != nil {
				return row, e
			}
		} else {
			r, e := c.call(ctx, "jdtb", map[string]any{"id": row.Receipt})
			if e != nil {
				return row, e
			}
			candidate := row
			candidate.YID = row.Receipt
			if _, _, _, e = pjParseProgress(c, candidate, r); e != nil {
				return row, e
			}
		}
		if e := pjBindOrder(ctx, row, row.Receipt); e != nil {
			return row, e
		}
		return pjGetOrder(ctx, row.ID, row.UID)
	}
	r, e := c.call(ctx, "jdtb", map[string]any{"keyword": row.StationRef, "limit": 50})
	if e != nil {
		return row, e
	}
	for _, item := range pjResponseRows(r) {
		ref := firstNonEmpty(item.Get("station_ref").String(), item.Get("request_id").String())
		if ref != row.StationRef || item.Get("user").String() != row.User || item.Get("platform").String() != row.Platform {
			continue
		}
		yid := item.Get("id").String()
		if c.isPack {
			yid = item.Get("yid").String()
			if !pjValidUpstreamID(yid) {
				continue
			}
			if item.Get("submit_state").String() == "rejected" {
				if e = pjRejectOrder(ctx, row.ID, "上游提交失败，已退回扣款"); e != nil {
					return row, e
				}
				return pjGetOrder(ctx, row.ID, row.UID)
			}
			if item.Get("submit_state").String() != "confirmed" {
				if _, e = db.ExecContext(ctx, "UPDATE xl_study_pj_order SET receipt=? WHERE id=? AND state='pending'", yid, row.ID); e != nil {
					return row, fmt.Errorf("原订单回执保存失败")
				}
				row.Receipt = yid
				return pjRecoverSubmission(ctx, c, row)
			}
			if e = pjSaveSourceAmount(ctx, row.ID, item.Get("money").String()); e != nil {
				return row, e
			}
		}
		if e = pjBindOrder(ctx, row, yid); e != nil {
			return row, e
		}
		return pjGetOrder(ctx, row.ID, row.UID)
	}
	return row, fmt.Errorf("原订单提交结果尚未确认，请稍后同步或联系客服核对，勿重复下单")
}
func pjResponseRows(r gjson.Result) []gjson.Result {
	d := r.Get("data")
	if !d.Exists() {
		d = r
	}
	if d.Get("data").Exists() {
		d = d.Get("data")
	}
	if d.Get("list").Exists() {
		d = d.Get("list")
	}
	if d.IsArray() {
		return d.Array()
	}
	if d.IsObject() {
		return []gjson.Result{d}
	}
	return nil
}
func pjParseProgress(c *pjClient, row pjOrderRow, response gjson.Result) (string, int, string, error) {
	for _, d := range pjResponseRows(response) {
		id := d.Get("id").String()
		if c.isPack {
			id = d.Get("yid").String()
		}
		if id != row.YID {
			continue
		}
		if u := d.Get("user"); u.Exists() && u.String() != row.User {
			return "", 0, "", fmt.Errorf("上游账号回执不匹配")
		}
		if p := d.Get("platform"); p.Exists() && p.String() != row.Platform {
			return "", 0, "", fmt.Errorf("上游项目回执不匹配")
		}
		status := strings.TrimSpace(d.Get("status").String())
		if d.Get("status").Type != gjson.String || status == "" || len([]rune(status)) > 32 {
			return "", 0, "", fmt.Errorf("上游状态回执无效")
		}
		value := d.Get("done_times")
		if !value.Exists() {
			value = d.Get("finish_num")
		}
		if !value.Exists() {
			parts := strings.Split(d.Get("process").String(), "/")
			if len(parts) == 2 {
				value = gjson.Parse(strings.TrimSpace(parts[0]))
			}
		}
		done, ok := xtInteger(value, 200)
		if !ok || done < row.DoneTimes || done > row.RunTimes {
			return "", 0, "", fmt.Errorf("上游进度不完整，请稍后核对")
		}
		if status == "已退款" {
			status = "上游已退款"
		}
		infoValue := d.Get("remarks")
		if !infoValue.Exists() {
			infoValue = d.Get("info")
		}
		if !infoValue.Exists() {
			infoValue = d.Get("msg")
		}
		info := c.safeMessage(infoValue, "")
		return c.safeMessage(gjson.Parse(fmt.Sprintf("%q", status)), row.Status), done, info, nil
	}
	return "", 0, "", fmt.Errorf("未取得匹配的上游订单进度")
}
func pjSafeText(value, fallback string) string {
	if value == "" {
		return fallback
	}
	body := fmt.Sprintf(`{"msg":%q}`, value)
	return (&pjClient{}).safeMessage(gjson.Get(body, "msg"), fallback)
}

func pjValidUpstreamID(id string) bool {
	return id != "" && len(id) <= 80 && strings.Trim(id, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.:-") == ""
}
func pjSaveSourceAmount(ctx context.Context, id int64, value string) error {
	amount, e := decimal.NewFromString(value)
	if e != nil || !amount.IsPositive() || amount.GreaterThan(decimal.NewFromInt(99999999)) || !amount.Equal(amount.Round(8)) {
		return fmt.Errorf("上游扣款金额待核对")
	}
	_, e = db.ExecContext(ctx, "UPDATE xl_study_pj_order SET source_amount=? WHERE id=? AND refund_state='idle'", amount.String(), id)
	if e != nil {
		return fmt.Errorf("上游扣款记录保存失败")
	}
	return nil
}
func pjSync(ctx context.Context, c *pjClient, row pjOrderRow) (pjOrderRow, error) {
	unlock, e := xtLock(ctx, fmt.Sprintf("pojie:order:%d", row.ID))
	if e != nil {
		return row, e
	}
	defer unlock()
	row, e = pjGetOrder(ctx, row.ID, row.UID)
	if e != nil {
		return row, e
	}
	if row.SourceID != c.sourceID {
		return row, fmt.Errorf("订单货源已变化，请恢复原破界配置后同步")
	}
	if row.State == "rejected" || row.RefundState == "done" {
		return row, nil
	}
	if row.State == "pending" {
		row, e = pjRecoverSubmission(ctx, c, row)
		if e != nil {
			return row, e
		}
		if row.State == "rejected" {
			return row, nil
		}
	}
	if c.isPack && row.RefundState == "sending" {
		return pjRecoverRefund(ctx, c, row)
	}
	if row.RefundState == "acknowledged" && row.RefundReceipt != "" {
		if e = pjSettleRefund(ctx, row, c.isPack); e != nil {
			return row, e
		}
		return pjGetOrder(ctx, row.ID, row.UID)
	}
	r, e := c.call(ctx, "jdtb", map[string]any{"id": row.YID})
	if e != nil {
		return row, e
	}
	status, done, info, e := pjParseProgress(c, row, r)
	if e != nil {
		return row, e
	}
	_, e = db.ExecContext(ctx, "UPDATE xl_study_pj_order SET status=?,done_times=?,info=? WHERE id=? AND refund_state<>'done' AND done_times<=?", status, done, info, row.ID, done)
	if e != nil {
		return row, fmt.Errorf("订单同步保存失败")
	}
	return pjGetOrder(ctx, row.ID, row.UID)
}
