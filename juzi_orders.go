package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	json "github.com/goccy/go-json"
	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

var jzRequestPattern = regexp.MustCompile(`^(?:[a-f0-9]{32}|[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12})$`)

func jzQuoteSignature(source string, uid int64, kind string, intent any, amount, expires string) string {
	raw, _ := json.Marshal([]any{source, uid, kind, intent, amount, expires})
	m := hmac.New(sha256.New, huoyuanAesKey)
	_, _ = m.Write(raw)
	return hex.EncodeToString(m.Sum(nil))
}
func jzMakeQuote(source string, uid int64, kind string, intent any, amount string) string {
	expires := strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10)
	return expires + "." + jzQuoteSignature(source, uid, kind, intent, amount, expires)
}
func jzCheckQuote(source string, uid int64, kind string, intent any, amount, token string) error {
	p := strings.Split(token, ".")
	if len(p) != 2 {
		return fmt.Errorf("请重新确认费用")
	}
	expires, e := strconv.ParseInt(p[0], 10, 64)
	if e != nil || expires < time.Now().Unix() || !hmac.Equal([]byte(p[1]), []byte(jzQuoteSignature(source, uid, kind, intent, amount, p[0]))) {
		return fmt.Errorf("报价已变化或过期，请重新确认费用")
	}
	return nil
}
func jzNormalizeForm(f *jzForm) {
	f.School = strings.TrimSpace(f.School)
	f.User = strings.TrimSpace(f.User)
	if f.Service == "ttts" {
		f.RunWeekTimes = 7 - len(f.NorunWeekDay)
		if f.WorkMode == "run" {
			f.DrillPlan = nil
		}
		if f.WorkMode == "homework" {
			f.Distance = decimal.Zero
		}
	}
	for i := range f.DrillPlan {
		if f.DrillPlan[i].Grade == "" {
			f.DrillPlan[i].Grade = "S"
		}
	}
}
func jzSuccess(r gjson.Result) bool { return r.Get("code").String() == "1" }
func jzUpstreamQuoteAmount(r gjson.Result) (decimal.Decimal, error) {
	amount, e := decimal.NewFromString(r.Get("amount").String())
	if e != nil || !amount.IsPositive() || amount.GreaterThan(decimal.NewFromInt(99999999)) || !amount.Equal(amount.Round(4)) {
		return decimal.Zero, fmt.Errorf("上游报价金额无效")
	}
	return amount, nil
}
func jzChecked(c *jzClient, r gjson.Result, e error) (gjson.Result, error) {
	if e != nil {
		return r, e
	}
	if !jzSuccess(r) {
		return r, fmt.Errorf("%s", jzFailureMessage(r, c))
	}
	return r, nil
}
func jzFailureMessage(r gjson.Result, clients ...*jzClient) string {
	client := &jzClient{}
	if len(clients) > 0 && clients[0] != nil {
		client = clients[0]
	}
	message := r.Get("message")
	if message.Type != gjson.String || strings.TrimSpace(message.String()) == "" {
		message = r.Get("msg")
	}
	return client.safeMessage(message, "橘子接口暂未返回有效结果，请稍后核对")
}
func jzOrderQuote(ctx context.Context, c *jzClient, uid int64, f jzForm) (jzQuote, error) {
	today := jzToday()
	if e := jzValidateFormAt(f, today); e != nil {
		return jzQuote{}, e
	}
	unit, rate, e := jzQuoteUnit(ctx, uid, f.Service)
	if e != nil {
		return jzQuote{}, e
	}
	if e = jzValidateSchool(ctx, c, f); e != nil {
		return jzQuote{}, e
	}
	drillPlan, e := jzResolveDrillPlan(ctx, c, f)
	if e != nil {
		return jzQuote{}, e
	}
	payload := jzPayload(f)
	payload["kind"] = "order"
	raw, e := c.call(ctx, f.Service, "quote", payload)
	if _, e = jzChecked(c, raw, e); e != nil {
		return jzQuote{}, e
	}
	if _, e = jzUpstreamQuoteAmount(raw); e != nil {
		return jzQuote{}, e
	}
	amount, e := jzCalculateFeeAt(unit, f, jzMoneyScale(ctx), today)
	if e != nil {
		return jzQuote{}, e
	}
	text := amount.StringFixed(jzMoneyScale(ctx))
	return jzQuote{Amount: text, UnitPrice: unit.StringFixed(jzMoneyScale(ctx)), ChargeRate: rate, BillingDay: today, DrillPlan: drillPlan, QuoteToken: jzMakeQuote(c.sourceID, uid, "order", []any{f, rate.String()}, text), Backfill: f.StartDate < today}, nil
}
func jzQuoteHandler(w http.ResponseWriter, r *http.Request) {
	var f jzForm
	if sendParseValidateError(w, ParseJSONAndValidate(r, &f)) {
		return
	}
	jzNormalizeForm(&f)
	c, e := jzNewClient(r.Context())
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	q, e := jzOrderQuote(r.Context(), c, mustGetUID(r), f)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	sendSuccess(w, q, "报价成功")
}
func jzAccountLockKey(source, service, school, user string) string {
	if service == "ttts" {
		school = ""
	}
	return "juzi:account:" + jzDigest([]string{source, service, school, user})[:48]
}
func jzAccountLock(ctx context.Context, source, service, school, user string) (func(), error) {
	return xtLock(ctx, jzAccountLockKey(source, service, school, user))
}
func jzAddHandler(w http.ResponseWriter, r *http.Request) {
	var req jzAddRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	jzNormalizeForm(&req.jzForm)
	if !jzRequestPattern.MatchString(req.RequestID) {
		sendError(w, "请求编号无效，请刷新页面", 400, map[string]string{"operation_state": "not_submitted"})
		return
	}
	if e := jzValidateForm(req.jzForm); e != nil {
		sendError(w, e.Error(), 400, map[string]string{"operation_state": "not_submitted"})
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 150*time.Second)
	defer cancel()
	uid := mustGetUID(r)
	c, e := jzNewClient(ctx)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	unlock, e := jzAccountLock(ctx, c.sourceID, req.Service, req.School, req.User)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	defer unlock()
	old, exists, e := jzFindOperation(ctx, uid, req.RequestID)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if exists {
		if old.Kind != "order" || old.PayloadHash != jzDigest(req.jzForm) {
			sendError(w, "请求编号已用于其他内容，请查看原订单", 400)
			return
		}
		row, e := jzGetOrder(ctx, old.OrderID, uid)
		if e != nil {
			sendError(w, e.Error(), 400)
			return
		}
		sendSuccess(w, jzReceipt{row.ID, row.State, jzOperationMessage(old)}, "原订单已记录")
		return
	}
	if e = jzAccountPending(ctx, c, req.Service, req.School, req.User); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	var duplicate int64
	e = db.GetContext(ctx, &duplicate, `SELECT o.id FROM xl_study_jz_operation p JOIN xl_study_jz_order o ON o.id=p.order_id WHERE p.uid=? AND p.kind='order' AND p.payload_hash=? AND p.state<>'rejected' AND o.status<>'已退款' AND p.created_at>DATE_SUB(NOW(),INTERVAL 2 MINUTE) ORDER BY p.id DESC LIMIT 1`, uid, jzDigest(req.jzForm))
	if e == nil {
		row, e := jzGetOrder(ctx, duplicate, uid)
		if e != nil {
			sendError(w, e.Error(), 400)
			return
		}
		sendSuccess(w, jzReceipt{row.ID, row.State, "相同订单已提交，请查看原订单"}, "原订单已记录")
		return
	}
	if !isJzNoRows(e) {
		sendError(w, "原订单核对失败", 400)
		return
	}
	q, e := jzOrderQuote(ctx, c, uid, req.jzForm)
	if e != nil {
		sendError(w, e.Error(), 400, map[string]string{"operation_state": "not_submitted"})
		return
	}
	if e = jzCheckQuote(c.sourceID, uid, "order", []any{req.jzForm, q.ChargeRate.String()}, q.Amount, req.QuoteToken); e != nil {
		sendError(w, e.Error(), 400, map[string]string{"operation_state": "not_submitted"})
		return
	}
	op, e := jzReserveOrder(ctx, c, uid, req, q)
	if e != nil {
		if op.OrderID > 0 {
			sendSuccess(w, jzReceipt{op.OrderID, "pending", "请求保存结果待核对，请恢复原请求，勿重复下单"}, "请求已记录")
			return
		}
		sendError(w, e.Error(), 400, map[string]string{"operation_state": "not_submitted"})
		return
	}
	_, runErr := jzRunOperation(ctx, c, op)
	row, e := jzGetOrder(ctx, op.OrderID, uid)
	if e != nil {
		sendSuccess(w, jzReceipt{op.OrderID, "pending", "请求已保存，请恢复原请求核对"}, "请求已记录")
		return
	}
	message := "下单成功"
	if runErr != nil {
		message = runErr.Error()
	} else if row.State == "rejected" {
		message = "下单明确未受理，扣款已退回"
	}
	sendSuccess(w, jzReceipt{row.ID, row.State, message}, "订单请求已处理")
}
func jzOperationMessage(op jzOperation) string {
	switch op.State {
	case "success":
		return "原请求已完成"
	case "rejected":
		return "原请求未受理，扣款已退回"
	default:
		return "原请求待核对，请恢复原请求，勿重复下单"
	}
}

type jzAcceptedReceipt struct {
	OrderID          int64  `json:"orderId"`
	Quantity         int    `json:"quantity"`
	AfterQuantity    int    `json:"afterQuantity"`
	RefundedTimes    int    `json:"refundedTimes"`
	School           string `json:"school,omitempty"`
	VerifiedFinished *int   `json:"verifiedFinished,omitempty"`
}

func jzAcceptReceipt(row jzOrderRow, op jzOperation, r gjson.Result) (jzAcceptedReceipt, error) {
	var ack jzAcceptedReceipt
	if !jzSuccess(r) || r.Get("operationState").String() != "success" || r.Get("requestId").String() != op.SourceRequest || r.Get("operationKind").String() != op.Kind {
		return ack, fmt.Errorf("上游回执身份待核对")
	}
	receipt := r.Get("receipt")
	service := receipt.Get("service").String()
	if service == "" {
		service = "ttts"
	}
	id, ok := jzJSONInteger(receipt.Get("orderId"), 2147483647)
	outer, outerOK := jzJSONInteger(r.Get("id"), 2147483647)
	if !ok || id < 1 || !outerOK || id != outer || service != row.Service {
		return ack, fmt.Errorf("上游订单回执不匹配")
	}
	ack.OrderID = int64(id)
	if op.Kind == "order" {
		qty, ok := jzJSONInteger(receipt.Get("quantity"), 999)
		if !ok || qty != op.Quantity || !jzSchoolMatches(row.Service, row.School, receipt.Get("school")) || receipt.Get("account").String() != row.User {
			return ack, fmt.Errorf("上游下单资料不匹配")
		}
		ack.Quantity = qty
		ack.School = receipt.Get("school").String()
		return ack, nil
	}
	if ack.OrderID != row.YID {
		return ack, fmt.Errorf("上游订单编号不匹配")
	}
	if op.Kind == "renew" {
		qty, ok := jzJSONInteger(receipt.Get("quantity"), 800)
		after, afterOK := jzJSONInteger(receipt.Get("afterQuantity"), 100000)
		if !ok || !afterOK || qty != op.Quantity || after != op.BeforeQuantity+op.Quantity {
			return ack, fmt.Errorf("上游续费次数不匹配")
		}
		ack.Quantity = qty
		ack.AfterQuantity = after
		return ack, nil
	}
	count, ok := jzJSONInteger(receipt.Get("refundedTimes"), op.BeforeQuantity)
	if op.Kind != "refund" || !ok || count > row.Quantity-row.Finished {
		return ack, fmt.Errorf("上游退款次数不匹配")
	}
	ack.RefundedTimes = count
	return ack, nil
}
func jzJSONInteger(value gjson.Result, maximum int) (int, bool) {
	if !value.Exists() || (value.Type != gjson.Number && value.Type != gjson.String) {
		return 0, false
	}
	raw := value.String()
	if raw == "" || strings.Trim(raw, "0123456789") != "" {
		return 0, false
	}
	n, e := strconv.Atoi(raw)
	return n, e == nil && n >= 0 && n <= maximum
}
func jzExplicitRejection(r gjson.Result) bool {
	return r.Get("code").String() == "-1" && (r.Get("operationState").String() == "rejected" || r.Get("operationState").String() == "not_submitted")
}
func jzRunOperation(ctx context.Context, c *jzClient, op jzOperation) (jzOrderRow, error) {
	mayHaveSent := op.State == "unknown"
	row, e := jzGetOrder(ctx, op.OrderID, op.UID)
	if e != nil {
		return row, e
	}
	if row.SourceID != c.sourceID {
		return row, fmt.Errorf("订单货源已变化，请恢复原橘子货源后核对")
	}
	if op.State == "success" || op.State == "rejected" {
		return row, nil
	}
	if op.State == "acknowledged" {
		if e = jzSettleOperation(ctx, op.ID); e != nil {
			return row, e
		}
		return jzGetOrder(ctx, row.ID, row.UID)
	}
	response, e := c.call(ctx, row.Service, "operation", map[string]any{"requestId": op.SourceRequest})
	if e != nil || !jzSuccess(response) || response.Get("requestId").String() != op.SourceRequest {
		return row, fmt.Errorf("原请求回执未确认，请稍后恢复原请求")
	}
	state := response.Get("operationState").String()
	switch state {
	case "success":
	case "rejected":
		if kind := response.Get("operationKind").String(); kind != "" && kind != op.Kind {
			return row, fmt.Errorf("原请求类型不匹配")
		}
		if e = jzRejectOperation(ctx, op.ID, jzFailureMessage(response, c)); e != nil {
			return row, e
		}
		return jzGetOrder(ctx, row.ID, row.UID)
	case "prepared", "unknown", "acknowledged":
		if response.Get("operationKind").String() != op.Kind {
			return row, fmt.Errorf("原请求类型不匹配")
		}
		mayHaveSent = true
		if _, e = db.ExecContext(ctx, "UPDATE xl_study_jz_operation SET state='unknown' WHERE id=? AND state IN ('prepared','unknown')", op.ID); e != nil {
			return row, fmt.Errorf("请求状态保存失败")
		}
		response, e = c.call(ctx, row.Service, "recover", map[string]any{"requestId": op.SourceRequest})
	case "not_found":
		if op.State != "prepared" {
			return row, fmt.Errorf("上游暂未找到原请求，请联系客服核对，勿重复提交")
		}
		payload, decodeErr := jzOperationPayload(op)
		if decodeErr != nil {
			return row, decodeErr
		}
		if day, ok := payload["_billingDay"].(string); ok && op.Kind == "order" {
			date, _ := payload["startDate"].(string)
			if (row.Service == "ttts" || row.Service == "hqt") && (date < day) != (date < jzToday()) {
				if e = jzRejectOperation(ctx, op.ID, "下单日期已跨日，计费规则变化，预扣已退回，请重新确认"); e != nil {
					return row, e
				}
				return jzGetOrder(ctx, row.ID, row.UID)
			}
		}
		delete(payload, "_billingDay")
		payload["requestId"] = op.SourceRequest
		if op.Kind != "refund" {
			quotePayload := map[string]any{}
			for k, v := range payload {
				quotePayload[k] = v
			}
			quotePayload["kind"] = op.Kind
			q, quoteErr := c.call(ctx, row.Service, "quote", quotePayload)
			if quoteErr != nil || !jzSuccess(q) {
				if op.State == "prepared" && quoteErr == nil {
					if e = jzRejectOperation(ctx, op.ID, jzFailureMessage(q, c)); e != nil {
						return row, e
					}
					return jzGetOrder(ctx, row.ID, row.UID)
				}
				return row, fmt.Errorf("原请求报价尚未确认，请稍后恢复")
			}
			amount, amountErr := jzUpstreamQuoteAmount(q)
			if amountErr != nil {
				return row, amountErr
			}
			payload["quotedAmount"] = amount.StringFixed(4)
		}
		if _, e = db.ExecContext(ctx, "UPDATE xl_study_jz_operation SET state='unknown' WHERE id=? AND state IN ('prepared','unknown')", op.ID); e != nil {
			return row, fmt.Errorf("请求状态保存失败")
		}
		response, e = c.call(ctx, row.Service, op.Kind, payload)
	default:
		return row, fmt.Errorf("原请求状态待核对")
	}
	if e != nil {
		return row, fmt.Errorf("提交结果尚未确认，请恢复原请求，勿重复提交")
	}
	if jzExplicitRejection(response) && !(mayHaveSent && response.Get("operationState").String() == "not_submitted") {
		if e = jzRejectOperation(ctx, op.ID, jzFailureMessage(response, c)); e != nil {
			return row, e
		}
		return jzGetOrder(ctx, row.ID, row.UID)
	}
	ack, e := jzAcceptReceipt(row, op, response)
	if e != nil {
		return row, e
	}
	raw, _ := json.Marshal(ack)
	if _, e = db.ExecContext(ctx, "UPDATE xl_study_jz_operation SET state='acknowledged',receipt=? WHERE id=? AND state IN ('prepared','unknown')", string(raw), op.ID); e != nil {
		return row, fmt.Errorf("回执保存待核对，请恢复原请求")
	}
	if e = jzSettleOperation(ctx, op.ID); e != nil {
		return row, e
	}
	return jzGetOrder(ctx, row.ID, row.UID)
}
func jzRejectOperation(ctx context.Context, id int64, message string) error {
	return RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var op jzOperation
		if e := tx.GetContext(ctx, &op, "SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE", id); e != nil {
			return e
		}
		if op.State == "rejected" {
			return nil
		}
		if op.State != "prepared" && op.State != "unknown" {
			return fmt.Errorf("已确认请求不可退回")
		}
		returned := decimal.Zero
		if op.Amount.IsPositive() {
			rate, e := jzLockedRate(ctx, tx, op.UID)
			if e != nil {
				return e
			}
			credit, e := jzRebase(op.Amount, op.ChargeRate, rate)
			if e != nil {
				return e
			}
			returned = credit
			if credit.IsPositive() {
				if e := xtChangeBalance(ctx, tx, op.UID, credit, "橘子运动请求退回", fmt.Sprintf("橘子订单 #%d；上游明确未受理；按当前费率退回：¥%s", op.OrderID, credit)); e != nil {
					return e
				}
			}
		}
		if op.Kind == "order" {
			if _, e := tx.ExecContext(ctx, "UPDATE xl_study_jz_order SET state='rejected',status='提交失败',refund_amount=? WHERE id=? AND state='pending'", returned.String(), op.OrderID); e != nil {
				return e
			}
		}
		_, e := tx.ExecContext(ctx, "UPDATE xl_study_jz_operation SET state='rejected',payload='',message=? WHERE id=?", xtLimitText(message, 1000), id)
		return e
	})
}
func jzRefundAmount(parts []jzOperation, times int, currentRate decimal.Decimal) (decimal.Decimal, error) {
	left := times
	credit := decimal.Zero
	for i := len(parts) - 1; i >= 0 && left > 0; i-- {
		p := parts[i]
		if p.Quantity < 1 || !p.Amount.IsPositive() {
			return decimal.Zero, fmt.Errorf("原扣款记录无效")
		}
		take := min(left, p.Quantity)
		portion := p.Amount.Mul(decimal.NewFromInt(int64(take))).Div(decimal.NewFromInt(int64(p.Quantity)))
		rebased, e := jzRebase(portion, p.ChargeRate, currentRate)
		if e != nil {
			return decimal.Zero, e
		}
		credit = credit.Add(rebased)
		left -= take
	}
	if left != 0 {
		return decimal.Zero, fmt.Errorf("原扣款次数不匹配")
	}
	return credit, nil
}
func jzSettleOperation(ctx context.Context, id int64) error {
	return RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var op jzOperation
		if e := tx.GetContext(ctx, &op, "SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE", id); e != nil {
			return e
		}
		if op.State == "success" {
			return nil
		}
		if op.State != "acknowledged" {
			return fmt.Errorf("上游回执尚未确认")
		}
		var row jzOrderRow
		if e := tx.GetContext(ctx, &row, jzOrderBaseSelect+" WHERE o.id=? FOR UPDATE", op.OrderID); e != nil {
			return e
		}
		var ack jzAcceptedReceipt
		if json.Unmarshal([]byte(op.Receipt), &ack) != nil || ack.OrderID < 1 {
			return fmt.Errorf("已存回执无效")
		}
		switch op.Kind {
		case "order":
			if row.State != "pending" || ack.Quantity != row.Quantity {
				return fmt.Errorf("订单状态或次数已变化")
			}
			if _, e := tx.ExecContext(ctx, "UPDATE xl_study_jz_order SET yid=?,state='confirmed',status='正常',today_status='未登录' WHERE id=?", ack.OrderID, row.ID); e != nil {
				return fmt.Errorf("上游订单绑定失败，请核对原请求")
			}
			if row.Service == "ttts" && row.School == "" && ack.School != "" {
				if !jzValidateText(ack.School, 200) {
					return fmt.Errorf("已存学校识别回执无效")
				}
				if _, e := tx.ExecContext(ctx, "UPDATE xl_study_jz_order SET school=? WHERE id=? AND school=''", ack.School, row.ID); e != nil {
					return fmt.Errorf("学校识别结果保存失败")
				}
			}
		case "renew":
			if row.YID != ack.OrderID || row.Quantity != op.BeforeQuantity || ack.AfterQuantity != row.Quantity+op.Quantity || row.Status == "已退款" {
				return fmt.Errorf("续费订单状态已变化")
			}
			if _, e := tx.ExecContext(ctx, "UPDATE xl_study_jz_order SET quantity=?,amount=amount+? WHERE id=?", ack.AfterQuantity, op.Amount.String(), row.ID); e != nil {
				return e
			}
		case "refund":
			if row.YID != ack.OrderID || row.Status == "已退款" || ack.RefundedTimes < 0 || ack.RefundedTimes > row.Quantity-row.Finished {
				return fmt.Errorf("退款订单状态已变化")
			}
			if ack.VerifiedFinished != nil && (*ack.VerifiedFinished < row.Finished || *ack.VerifiedFinished > row.Quantity || ack.RefundedTimes > row.Quantity-*ack.VerifiedFinished) {
				return fmt.Errorf("退款回执完成次数与订单不符")
			}
			parts := []jzOperation{}
			if e := tx.SelectContext(ctx, &parts, "SELECT * FROM xl_study_jz_operation WHERE order_id=? AND kind IN ('order','renew') AND state='success' ORDER BY id", row.ID); e != nil {
				return e
			}
			count := 0
			for _, p := range parts {
				count += p.Quantity
			}
			if count != row.Quantity {
				return fmt.Errorf("原扣款次数不匹配")
			}
			rate, e := jzLockedRate(ctx, tx, row.UID)
			if e != nil {
				return e
			}
			credit, e := jzRefundAmount(parts, ack.RefundedTimes, rate)
			if e != nil {
				return e
			}
			maximum, e := jzRefundAmount(parts, row.Quantity, rate)
			if e != nil {
				return e
			}
			if credit.GreaterThan(maximum) {
				return fmt.Errorf("退款金额超出原付款")
			}
			if credit.IsPositive() {
				if e = xtChangeBalance(ctx, tx, row.UID, credit, "橘子运动退款", fmt.Sprintf("橘子订单 #%d；退回 %d 次；到账：¥%s", row.ID, ack.RefundedTimes, credit)); e != nil {
					return e
				}
			}
			if _, e = tx.ExecContext(ctx, "UPDATE xl_study_jz_order SET status='已退款',today_status='已退款',refund_amount=refund_amount+? WHERE id=?", credit.String(), row.ID); e != nil {
				return e
			}
			if ack.VerifiedFinished != nil {
				if _, e = tx.ExecContext(ctx, "UPDATE xl_study_jz_order SET finished=? WHERE id=?", *ack.VerifiedFinished, row.ID); e != nil {
					return e
				}
			}
		default:
			return fmt.Errorf("请求类型无效")
		}
		_, e := tx.ExecContext(ctx, "UPDATE xl_study_jz_operation SET state='success',payload='' WHERE id=?", id)
		return e
	})
}
