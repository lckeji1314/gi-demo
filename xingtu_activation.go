package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

type xtActivation struct {
	Required      bool   `json:"required"`
	Activated     bool   `json:"activated"`
	Amount        string `json:"amount"`
	QuoteToken    string `json:"quote_token,omitempty"`
	Pending       bool   `json:"pending,omitempty"`
	ChargedAmount string `json:"charged_amount,omitempty"`
}
type xtActivationRow struct {
	ID     int64           `db:"id"`
	UID    int64           `db:"uid"`
	State  string          `db:"state"`
	Amount decimal.Decimal `db:"amount"`
}

func xtIdentity(form xtForm) url.Values {
	return url.Values{"project_id": {form.ProjectID}, "school": {form.School}, "account": {form.Account}, "password": {form.Password}}
}

func xtCheckPendingActivation(ctx context.Context, c *xtClient, form xtForm) error {
	var row xtActivationRow
	err := db.GetContext(ctx, &row, "SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE source_id=? AND identity_hash=?", c.sourceID, xtDigest(xtIdentity(form)))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return &xtUpstreamError{message: "读取开通记录失败，请稍后核对原记录"}
	}
	if err == nil && row.State == "pending" {
		return &xtUpstreamError{message: "该身份已有开通记录待核对，请联系管理员核对原记录，勿重复支付"}
	}
	return nil
}

func xtCheckActivation(ctx context.Context, c *xtClient, uid int64, form xtForm, p xtProject) (xtActivation, gjson.Result, error) {
	result := xtActivation{Amount: FormatPrice(decimal.Zero, ctx)}
	if p.IsActivation != 1 {
		// 项目关闭开通要求后，合法身份仍不能绕过原有的待核对扣费。
		identity := struct {
			ProjectID string `validate:"required,numeric,max=10"`
			School    string `validate:"required,max=100"`
			Account   string `validate:"required,max=100"`
			Password  string `validate:"required,max=100"`
		}{form.ProjectID, form.School, form.Account, form.Password}
		if validate.Struct(identity) == nil && strings.TrimSpace(form.School) != "" && strings.TrimSpace(form.Account) != "" && strings.TrimSpace(form.Password) != "" {
			if err := xtCheckPendingActivation(ctx, c, form); err != nil {
				return result, gjson.Result{}, err
			}
		}
		return result, gjson.Result{}, nil
	}
	data, err := c.call(ctx, "checkActivation", xtIdentity(form))
	if err != nil {
		return result, data, err
	}
	if (data.Get("required").Type != gjson.True && data.Get("required").Type != gjson.False) || (data.Get("activated").Type != gjson.True && data.Get("activated").Type != gjson.False) {
		return result, data, fmt.Errorf("开通响应格式不正确")
	}
	amount, err := decimal.NewFromString(data.Get("amount").String())
	if err != nil || amount.IsNegative() {
		return result, data, fmt.Errorf("开通报价无效")
	}
	result.Required = data.Get("required").Bool()
	result.Activated = data.Get("activated").Bool()
	if !result.Required && result.Activated || (!result.Required || result.Activated) && !amount.IsZero() {
		return result, data, fmt.Errorf("开通响应格式不正确")
	}
	if err := xtCheckPendingActivation(ctx, c, form); err != nil {
		return result, data, err
	}
	if result.Required && !result.Activated {
		if !amount.IsPositive() || data.Get("quote_token").String() == "" {
			return result, data, fmt.Errorf("开通报价无效")
		}
		local, e := xtUnitPrice(ctx, uid, p.ID, true)
		if e != nil {
			return result, data, e
		}
		if !local.IsPositive() {
			return result, data, fmt.Errorf("开通售价无效")
		}
		result.Amount = FormatPrice(local, ctx)
		result.QuoteToken = c.quote(uid, "activation", form, result.Amount+":"+amount.String())
	}
	return result, data, nil
}
func xtActivationCheckHandler(w http.ResponseWriter, r *http.Request) {
	// 保留完整表单用于原报价签名，但状态查询只校验身份资料。
	var req struct {
		xtForm `validate:"-"`
		OrderID int64 `json:"order_id" validate:"min=0"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	form := req.xtForm
	identity := struct {
		ProjectID string `validate:"required,numeric,max=10"`
		School    string `validate:"max=100"`
		Account   string `validate:"required,max=100"`
		Password  string `validate:"required,max=100"`
	}{form.ProjectID, form.School, form.Account, form.Password}
	if validate.Struct(identity) != nil || strings.TrimSpace(form.Account) == "" || strings.TrimSpace(form.Password) == "" {
		sendError(w, "请填写有效的项目、账号和密码或学号", 400)
		return
	}
	uid, err := xtActivationOwner(r, req.OrderID, form)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	c, err := xtNewClient(r.Context())
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	p, err := xtFindProject(r.Context(), c, form.ProjectID)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	if p.IsActivation == 1 && strings.TrimSpace(form.School) == "" {
		sendError(w, "请选择学校", 400)
		return
	}
	result, _, err := xtCheckActivation(r.Context(), c, uid, form, p)
	if err != nil {
		var upstream *xtUpstreamError
		if errors.As(err, &upstream) && !upstream.certain {
			sendError(w, err.Error(), 409, map[string]any{"pending": true})
			return
		}
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, result, "查询成功")
}
func xtActivationConfirmHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		xtForm
		OrderID    int64  `json:"order_id" validate:"min=0"`
		QuoteToken string `json:"quote_token" validate:"required,max=200"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	uid, err := xtActivationOwner(r, req.OrderID, req.xtForm)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	result, err := xtConfirmActivation(r.Context(), uid, req.xtForm, req.QuoteToken)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, result, "开通请求已处理")
}

// 编辑已有订单时，开通报价与扣费也归原下单用户。
func xtActivationOwner(r *http.Request, orderID int64, form xtForm) (int64, error) {
	if orderID == 0 {
		return mustGetUID(r), nil
	}
	row, err := xtOrderForRequest(r.Context(), r, orderID)
	if err != nil {
		return 0, err
	}
	if row.State != "confirmed" || row.Status == 8 || row.ProjectID != form.ProjectID || row.Account != form.Account || row.School != form.School {
		return 0, fmt.Errorf("开通资料与可编辑订单不匹配")
	}
	return row.UID, nil
}

func xtConfirmActivation(ctx context.Context, uid int64, form xtForm, quoteToken string) (xtActivation, error) {
	performed := false
	result, err, _ := xtWrites.Do(fmt.Sprintf("activation:%d:%s", uid, xtDigest([]any{form, quoteToken})), func() (result any, callError error) {
		performed = true
		reservationStarted := false
		defer func() {
			var upstream *xtUpstreamError
			if callError != nil && !reservationStarted && !errors.As(callError, &upstream) {
				callError = &xtUpstreamError{message: callError.Error(), certain: true}
			}
		}()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 100*time.Second)
		defer cancel()
		c, err := xtNewClient(ctx)
		if err != nil {
			return nil, err
		}
		p, err := xtFindProject(ctx, c, form.ProjectID)
		if err != nil {
			return nil, err
		}
		state, upstream, err := xtCheckActivation(ctx, c, uid, form, p)
		if err != nil {
			return nil, err
		}
		if !state.Required || state.Activated {
			state.ChargedAmount = state.Amount
			return state, nil
		}
		cost, err := decimal.NewFromString(upstream.Get("amount").String())
		if err != nil {
			return nil, fmt.Errorf("开通报价无效")
		}
		if err = c.checkQuote(uid, "activation", form, state.Amount+":"+cost.String(), quoteToken); err != nil {
			return nil, err
		}
		amount := decimal.RequireFromString(state.Amount)
		var id int64
		reservationStarted = true
		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			res, e := tx.ExecContext(ctx, "INSERT INTO xl_study_xt_activation(identity_hash,uid,source_id,amount) VALUES(?,?,?,?)", xtDigest(xtIdentity(form)), uid, c.sourceID, state.Amount)
			if e != nil {
				return fmt.Errorf("该身份已有开通记录，请重新查询")
			}
			id, e = res.LastInsertId()
			if e != nil {
				return fmt.Errorf("开通记录编号读取失败")
			}
			return xtChangeBalance(ctx, tx, uid, amount.Neg(), "星途开通预扣", xtActivationLog(id, p, form, amount, "预扣"))
		})
		if err != nil {
			return nil, err
		}
		values := xtIdentity(form)
		values.Set("expected_amount", cost.String())
		values.Set("confirmed", "1")
		values.Set("quote_token", upstream.Get("quote_token").String())
		data, callErr := c.call(ctx, "activateAccount", values)
		var rejected *xtUpstreamError
		isRejected := errors.As(callErr, &rejected) && rejected.certain
		charged, chargedErr := decimal.NewFromString(data.Get("charged_amount").String())
		receiptAmount, amountErr := decimal.NewFromString(data.Get("amount").String())
		required, activated := data.Get("required"), data.Get("activated")
		disabled := required.Type == gjson.False && activated.Type == gjson.False && charged.IsZero()
		active := required.Type == gjson.True && activated.Type == gjson.True && (charged.IsZero() || charged.Equal(cost))
		valid := callErr == nil && chargedErr == nil && amountErr == nil && receiptAmount.IsZero() && (disabled || active)
		if !valid && !isRejected {
			state.Pending = true
			state.QuoteToken = ""
			return state, nil
		}
		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			var row xtActivationRow
			if e := tx.GetContext(ctx, &row, "SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE id=? FOR UPDATE", id); e != nil {
				return e
			}
			if row.State != "pending" {
				return nil
			}
			if isRejected || charged.IsZero() {
				if e := xtChangeBalance(ctx, tx, uid, row.Amount, "星途开通退回", xtActivationLog(id, p, form, row.Amount, "退回")); e != nil {
					return e
				}
			}
			// 已明确无需开通且已退款的身份可在上游重新启用后再次开通。
			if isRejected || disabled {
				_, e := tx.ExecContext(ctx, "DELETE FROM xl_study_xt_activation WHERE id=?", id)
				return e
			}
			_, e := tx.ExecContext(ctx, "UPDATE xl_study_xt_activation SET state='confirmed' WHERE id=?", id)
			return e
		})
		if err != nil {
			state.Pending = true
			state.QuoteToken = ""
			return state, nil
		}
		if isRejected {
			return nil, callErr
		}
		zero := FormatPrice(decimal.Zero, ctx)
		paid := zero
		if charged.IsPositive() {
			paid = state.Amount
		}
		return xtActivation{Required: required.Bool(), Activated: activated.Bool(), Amount: zero, ChargedAmount: paid}, nil
	})
	if err != nil {
		return xtActivation{}, err
	}
	activation := result.(xtActivation)
	if !performed && !activation.Pending {
		// 共享结果的调用没有再次扣费；执行者保留实际支付金额。
		activation.ChargedAmount = activation.Amount
	}
	return activation, nil
}
