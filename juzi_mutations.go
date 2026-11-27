package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

type jzMutationRequest struct {
	ID         int64  `json:"id" validate:"gt=0"`
	RequestID  string `json:"requestId" validate:"required,max=64"`
	AddTimes   int    `json:"addTimes"`
	QuoteToken string `json:"quoteToken"`
}
type jzRenewIntent struct {
	ID       int64 `json:"id"`
	AddTimes int   `json:"addTimes"`
}

func jzRenewQuote(ctx context.Context, c *jzClient, row jzOrderRow, count int) (jzQuote, error) {
	if row.Service != "ttts" || row.State != "confirmed" || row.Status == "已退款" || row.Status == "上游已退款" {
		return jzQuote{}, fmt.Errorf("当前订单不支持续费")
	}
	if count < 1 || count > 800 || row.Quantity+count > 100000 {
		return jzQuote{}, fmt.Errorf("续费次数须为1至800且总次数不超过100000")
	}
	_, rate, e := jzQuoteUnit(ctx, row.UID, row.Service)
	if e != nil {
		return jzQuote{}, e
	}
	if !row.ChargeRate.IsPositive() {
		return jzQuote{}, fmt.Errorf("原订单计费费率需核对")
	}
	unit := row.UnitPrice.Mul(rate).Div(row.ChargeRate)
	amount := unit.Mul(decimal.NewFromInt(int64(count))).Round(jzMoneyScale(ctx))
	if !amount.IsPositive() || amount.GreaterThan(decimal.NewFromInt(99999999)) {
		return jzQuote{}, fmt.Errorf("续费金额超出范围")
	}
	response, e := c.call(ctx, row.Service, "quote", map[string]any{"kind": "renew", "id": row.YID, "addTimes": count})
	if _, e = jzChecked(c, response, e); e != nil {
		return jzQuote{}, e
	}
	if _, e = jzUpstreamQuoteAmount(response); e != nil {
		return jzQuote{}, e
	}
	text := amount.StringFixed(jzMoneyScale(ctx))
	return jzQuote{Amount: text, UnitPrice: unit.String(), ChargeRate: rate, QuoteToken: jzMakeQuote(c.sourceID, row.UID, "renew", []any{jzRenewIntent{row.ID, count}, rate.String()}, text)}, nil
}
func jzRenewQuoteHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       int64 `json:"id" validate:"gt=0"`
		AddTimes int   `json:"addTimes" validate:"min=1,max=800"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	row, e := jzGetOrder(r.Context(), req.ID, mustGetUID(r))
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	if e = jzRequireOwner(row, mustGetUID(r)); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	c, e := jzNewClient(r.Context())
	if e != nil || c.sourceID != row.SourceID {
		sendError(w, "原订单货源不可用", 400)
		return
	}
	q, e := jzRenewQuote(r.Context(), c, row, req.AddTimes)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	sendSuccess(w, q, "报价成功")
}
func jzRenewHandler(w http.ResponseWriter, r *http.Request)  { jzMutateOrderHandler(w, r, "renew") }
func jzRefundHandler(w http.ResponseWriter, r *http.Request) { jzMutateOrderHandler(w, r, "refund") }
func jzMutateOrderHandler(w http.ResponseWriter, r *http.Request, kind string) {
	var req jzMutationRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	if !jzRequestPattern.MatchString(req.RequestID) {
		sendError(w, "请求编号无效，请刷新页面", 400)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 150*time.Second)
	defer cancel()
	uid := mustGetUID(r)
	row, e := jzGetOrder(ctx, req.ID, uid)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	c, e := jzNewClient(ctx)
	if e != nil || c.sourceID != row.SourceID {
		sendError(w, "原订单货源不可用", 400)
		return
	}
	unlock, e := jzAccountLock(ctx, c.sourceID, row.Service, row.School, row.User)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	defer unlock()
	row, e = jzGetOrder(ctx, row.ID, uid)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	intent := jzRenewIntent{row.ID, 0}
	if kind == "renew" {
		intent.AddTimes = req.AddTimes
	}
	hash := jzDigest([]any{kind, intent})
	old, exists, e := jzFindOperation(ctx, uid, req.RequestID)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if exists {
		if old.Kind != kind || old.OrderID != row.ID || old.PayloadHash != hash {
			sendError(w, "请求编号已用于其他内容，请核对原请求", 400)
			return
		}
		if old.State == "prepared" || old.State == "unknown" || old.State == "acknowledged" {
			row, e = jzRunOperation(ctx, c, old)
			if e != nil {
				sendError(w, e.Error(), 400, map[string]any{"operation_state": "unknown", "operation_id": row.ID, "requestId": req.RequestID})
				return
			}
		}
		if rejected, err := jzReadOperation(ctx, old.ID); err != nil {
			sendError(w, err.Error(), 400, map[string]any{"operation_state": "unknown", "operation_id": row.ID, "requestId": req.RequestID})
			return
		} else if rejected.State == "rejected" {
			sendError(w, firstNonEmpty(rejected.Message, "本次请求明确未受理，未扣款或预扣已退回"), 400, map[string]any{"operation_state": "rejected", "operation_id": row.ID, "requestId": req.RequestID})
			return
		}
		jzSendOrder(w, row, uid)
		return
	}
	if e = jzRequireOwner(row, uid); e != nil {
		sendError(w, e.Error(), 400, map[string]string{"operation_state": "not_submitted"})
		return
	}
	if e = jzAccountPending(ctx, c, row.Service, row.School, row.User); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	row, e = jzRefreshProgress(ctx, c, row)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	amount, unit := decimal.Zero, row.UnitPrice
	chargeRate := decimal.Zero
	count := 0
	payload := map[string]any{"id": row.YID}
	if kind == "renew" {
		q, quoteErr := jzRenewQuote(ctx, c, row, req.AddTimes)
		if quoteErr != nil {
			sendError(w, quoteErr.Error(), 400, map[string]string{"operation_state": "not_submitted"})
			return
		}
		if e = jzCheckQuote(c.sourceID, uid, kind, []any{intent, q.ChargeRate.String()}, q.Amount, req.QuoteToken); e != nil {
			sendError(w, e.Error(), 400, map[string]string{"operation_state": "not_submitted"})
			return
		}
		amount, e = decimal.NewFromString(q.Amount)
		if e != nil {
			sendError(w, "报价无效", 400)
			return
		}
		count = req.AddTimes
		unit, e = decimal.NewFromString(q.UnitPrice)
		if e != nil {
			sendError(w, "原订单单价无效", 400)
			return
		}
		chargeRate = q.ChargeRate
		payload["addTimes"] = count
	} else if row.Finished >= row.Quantity || row.TodayStatus == "跑步中" {
		sendError(w, "已完成或跑步中的订单暂不可退款", 400, map[string]string{"operation_state": "not_submitted"})
		return
	}
	encoded, e := jzEncode(payload)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	var opID int64
	readyToCommit := false
	e = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		rate, err := jzLockedRate(ctx, tx, uid)
		if err != nil {
			return err
		}
		if kind == "renew" && !rate.Equal(chargeRate) {
			return fmt.Errorf("用户费率已变化，请重新确认金额")
		}
		row.ChargeRate = rate
		var current jzOrderRow
		if e := tx.GetContext(ctx, &current, jzOrderBaseSelect+" WHERE o.id=? FOR UPDATE", row.ID); e != nil {
			return e
		}
		if current.State != "confirmed" || current.Quantity != row.Quantity || current.Status == "已退款" {
			return fmt.Errorf("订单状态已变化，请刷新")
		}
		opID, e = jzInsertOperation(ctx, tx, row, kind, req.RequestID, hash, encoded, count, amount, unit)
		if e != nil {
			return e
		}
		if amount.IsPositive() {
			if err := xtChangeBalance(ctx, tx, uid, amount.Neg(), "橘子运动续费预扣", fmt.Sprintf("橘子订单 #%d；续费 %d 次；扣除：¥%s", row.ID, count, amount)); err != nil {
				return err
			}
		}
		readyToCommit = true
		return nil
	})
	if e != nil {
		if readyToCommit {
			sendError(w, "请求保存结果待核对，请恢复原请求", 400, map[string]any{"operation_state": "unknown", "operation_id": row.ID, "requestId": req.RequestID})
			return
		}
		sendError(w, e.Error(), 400, map[string]string{"operation_state": "not_submitted"})
		return
	}
	op, e := jzReadOperation(ctx, opID)
	if e != nil {
		sendError(w, "请求已保存，请恢复原请求核对", 400, map[string]any{"operation_state": "unknown", "operation_id": row.ID, "requestId": req.RequestID})
		return
	}
	row, e = jzRunOperation(ctx, c, op)
	if e != nil {
		sendError(w, e.Error(), 400, map[string]any{"operation_state": "unknown", "operation_id": row.ID, "requestId": req.RequestID})
		return
	}
	final, e := jzReadOperation(ctx, op.ID)
	if e != nil {
		sendError(w, e.Error(), 400, map[string]any{"operation_state": "unknown", "operation_id": row.ID, "requestId": req.RequestID})
		return
	}
	if final.State == "rejected" {
		sendError(w, firstNonEmpty(final.Message, "本次请求明确未受理，未扣款或预扣已退回"), 400, map[string]any{"operation_state": "rejected", "operation_id": row.ID, "requestId": req.RequestID})
		return
	}
	jzSendOrder(w, row, uid)
}
func jzPasswordHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   int64  `json:"id" validate:"gt=0"`
		Pass string `json:"pass" validate:"required,max=200"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	if strings.TrimSpace(req.Pass) == "" || strings.ContainsAny(req.Pass, "\x00\r\n") {
		sendError(w, "新密码格式无效", 400)
		return
	}
	jzUpdateSimple(w, r, req.ID, "pass", req.Pass)
}
func jzStatusHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     int64  `json:"id" validate:"gt=0"`
		Status string `json:"status"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	if req.Status != "未登录" && req.Status != "待跑步" {
		sendError(w, "不支持此目标状态", 400)
		return
	}
	jzUpdateSimple(w, r, req.ID, "status", req.Status)
}
func jzUpdateSimple(w http.ResponseWriter, r *http.Request, id int64, kind, value string) {
	ctx := r.Context()
	uid := mustGetUID(r)
	row, e := jzGetOrder(ctx, id, uid)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	c, e := jzNewClient(ctx)
	if e != nil || c.sourceID != row.SourceID {
		sendError(w, "原订单货源不可用", 400)
		return
	}
	unlock, e := jzAccountLock(ctx, c.sourceID, row.Service, row.School, row.User)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	defer unlock()
	row, e = jzGetOrder(ctx, id, uid)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	if e = jzRequireOwner(row, uid); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if e = jzAccountPending(ctx, c, row.Service, row.School, row.User); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if kind == "pass" {
		if row.Service == "ttts" && row.School == "" {
			sendError(w, "学校尚在自动识别，请先刷新订单后再修改密码", 400)
			return
		}
		var count int
		schoolClause := "school=?"
		args := []any{row.SourceID, row.Service, row.School}
		if row.Service == "ttts" {
			schoolClause = "(school=? OR school='' OR ?='')"
			args = append(args, row.School)
		}
		args = append(args, row.User, uid)
		if e = db.GetContext(ctx, &count, "SELECT COUNT(*) FROM xl_study_jz_order WHERE source_id=? AND service=? AND "+schoolClause+" AND user=? AND uid<>? AND state<>'rejected' AND status<>'已退款'", args...); e != nil {
			sendError(w, "关联订单读取失败", 400)
			return
		}
		if count > 0 {
			sendError(w, "该账号存在其他用户订单，请联系客服核对密码", 400)
			return
		}
	}
	response, e := c.call(ctx, row.Service, kind, map[string]any{"id": row.YID, kind: value})
	if _, e = jzChecked(c, response, e); e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if kind == "pass" {
		f, e := jzDecodeForm(row)
		if e != nil {
			sendError(w, e.Error(), 400)
			return
		}
		f.Pass = value
		payload, e := jzEncode(f)
		if e != nil {
			sendError(w, e.Error(), 400)
			return
		}
		if _, e = db.ExecContext(ctx, "UPDATE xl_study_jz_order SET payload=? WHERE id=?", payload, row.ID); e != nil {
			sendError(w, "密码已提交，本地资料更新失败，请刷新核对", 400)
			return
		}
	}
	row, e = jzRefreshProgress(ctx, c, row)
	if e != nil {
		sendError(w, "更新已提交，请稍后同步订单查看", 400)
		return
	}
	jzSendOrder(w, row, uid)
}
