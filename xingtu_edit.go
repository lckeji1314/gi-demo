package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type xtEditForm struct {
	ID           int64   `json:"id" validate:"gt=0"`
	Count        int     `json:"count" validate:"min=1,max=100000"`
	Password     string  `json:"password" validate:"max=100"`
	RunDays      []int   `json:"run_days" validate:"required,min=1,max=7,unique,dive,min=1,max=7"`
	IdentityInfo *string `json:"identity_info,omitempty" validate:"omitempty,max=18"`
	DeviceInfo   *string `json:"device_info,omitempty" validate:"omitempty,max=255"`
}

type xtEditRequest struct {
	xtEditForm
	RequestID  string `json:"request_id" validate:"required,uuid"`
	QuoteToken string `json:"quote_token" validate:"required,max=200"`
}

type xtEditQuote struct {
	ID         int64  `json:"id"`
	Count      int    `json:"count"`
	ExtraFee   string `json:"extra_fee"`
	QuoteToken string `json:"quote_token"`
}

func xtPrepareEdit(row xtOrderRow, p xtProject, req xtEditForm, scale int32) (xtForm, decimal.Decimal, error) {
	form, err := xtDecodeForm(row)
	if err != nil {
		return form, decimal.Zero, err
	}
	if row.State != "confirmed" || row.Status == 8 {
		return form, decimal.Zero, fmt.Errorf("当前订单不能修改")
	}
	if err = validate.Struct(req); err != nil {
		return form, decimal.Zero, fmt.Errorf("请检查次数、密码和跑步周期")
	}
	fee, err := xtEditFee(row, form.Count, req.Count, scale)
	if err != nil {
		return form, fee, err
	}
	password := strings.TrimSpace(req.Password)
	if row.BillingMethod == 3 {
		if password != "" && p.VerificationMethod != 2 || req.IdentityInfo != nil && strings.TrimSpace(*req.IdentityInfo) != form.IdentityInfo || req.DeviceInfo != nil && strings.TrimSpace(*req.DeviceInfo) != form.DeviceInfo {
			return form, fee, fmt.Errorf("学期订单仅支持修改学号和跑步周期")
		}
	} else {
		if req.IdentityInfo != nil {
			form.IdentityInfo = strings.TrimSpace(*req.IdentityInfo)
		}
		if req.DeviceInfo != nil {
			form.DeviceInfo = strings.TrimSpace(*req.DeviceInfo)
		}
		if form.IdentityInfo != "" && !xtIdentityPattern.MatchString(form.IdentityInfo) || p.IsIdentity == 1 && form.IdentityInfo == "" {
			return form, fee, fmt.Errorf("请填写有效身份号码")
		}
		if p.IsDevice == 1 && form.DeviceInfo == "" {
			return form, fee, fmt.Errorf("请填写设备信息")
		}
	}
	if password != "" {
		form.Password = password
	}
	form.Count = req.Count
	form.RunDays = append([]int(nil), req.RunDays...)
	return form, fee, nil
}

// 追加次数沿用原订单实际单价，不把当前后台价格套到已购订单上。
func xtEditFee(row xtOrderRow, oldCount, count int, scale int32) (decimal.Decimal, error) {
	if oldCount < 1 || count < oldCount || count > 100000 || row.BillingMethod < 1 || row.BillingMethod > 3 {
		return decimal.Zero, fmt.Errorf("次数不可下调，请刷新订单后重试")
	}
	if row.BillingMethod == 3 && count != oldCount {
		return decimal.Zero, fmt.Errorf("学期订单次数固定，不支持追加")
	}
	if count == oldCount {
		return decimal.Zero, nil
	}
	fee := row.Amount.Mul(decimal.NewFromInt(int64(count - oldCount))).Div(decimal.NewFromInt(int64(oldCount))).Round(scale)
	if !fee.IsPositive() || row.Amount.Add(fee).GreaterThan(decimal.RequireFromString("99999999.99")) {
		return decimal.Zero, fmt.Errorf("追加金额超出范围")
	}
	return fee, nil
}

func xtEditQuoteHandler(w http.ResponseWriter, r *http.Request) {
	var req xtEditForm
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	uid := mustGetUID(r)
	row, err := xtOrderForRequest(r.Context(), r, req.ID)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	c, err := xtNewClient(r.Context())
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	if row.SourceID != c.sourceID {
		sendError(w, "订单货源已变化", 400)
		return
	}
	if _, pending, e := xtPendingEdit(r.Context(), row.ID); e != nil || pending {
		message := "上次编辑结果待核对，请先同步订单"
		if e != nil {
			message = e.Error()
		}
		sendError(w, message, 400)
		return
	}
	p, err := xtFindProject(r.Context(), c, row.ProjectID)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	form, fee, err := xtPrepareEdit(row, p, req, int32(GetPriceScale(r.Context())))
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	feeText := FormatPrice(fee, r.Context())
	token := c.quote(uid, xtEditQuoteKind(row), form, feeText)
	sendSuccess(w, xtEditQuote{row.ID, form.Count, feeText, token}, "报价成功")
}

func xtEditQuoteKind(row xtOrderRow) string {
	return fmt.Sprintf("edit:%d:%s:%s", row.ID, xtDigest(row.Payload), row.Amount.String())
}

func xtEditHandler(w http.ResponseWriter, r *http.Request) {
	var req xtEditRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	uid := mustGetUID(r)
	result, err, _ := xtWrites.Do(fmt.Sprintf("edit:%d:%s:%s", uid, req.RequestID, xtDigest(req.xtEditForm)), func() (any, error) {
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
		old, exists, err := xtFindEditRequest(ctx, row.UID, req.RequestID)
		if err != nil {
			return nil, err
		}
		if exists {
			if old.OrderID != row.ID || old.PayloadHash != xtDigest(req.xtEditForm) {
				return nil, fmt.Errorf("该请求已有编辑记录，请先核对原订单")
			}
			return xtEditReceipt(old), nil
		}
		c, err := xtNewClient(ctx)
		if err != nil {
			return nil, err
		}
		if row.SourceID != c.sourceID {
			return nil, fmt.Errorf("订单货源已变化")
		}
		p, err := xtFindProject(ctx, c, row.ProjectID)
		if err != nil {
			return nil, err
		}
		form, fee, err := xtPrepareEdit(row, p, req.xtEditForm, int32(GetPriceScale(ctx)))
		if err != nil {
			return nil, err
		}
		if err = c.checkQuote(uid, xtEditQuoteKind(row), form, FormatPrice(fee, ctx), req.QuoteToken); err != nil {
			return nil, err
		}
		previous, err := xtDecodeForm(row)
		if err != nil {
			return nil, err
		}
		if form.Password != previous.Password {
			if p.APIURL != "" {
				if _, err = c.call(ctx, "fetch_account", xtIdentity(form)); err != nil {
					return nil, err
				}
			}
			activation, _, e := xtCheckActivation(ctx, c, row.UID, form, p)
			if e != nil {
				return nil, e
			}
			if activation.Required && !activation.Activated {
				return nil, fmt.Errorf("新学号需要先确认并支付开通费")
			}
		}
		op, err := xtReserveEdit(ctx, row, req, form, fee)
		if err != nil {
			return nil, err
		}
		values := url.Values{"order_id": {row.YID}, "count": {strconv.Itoa(form.Count)}, "run_days": {xtDays(form.RunDays)}}
		if form.Password != previous.Password {
			values.Set("password", form.Password)
		}
		if row.BillingMethod != 3 {
			if req.IdentityInfo != nil {
				values.Set("identity_info", form.IdentityInfo)
			}
			if req.DeviceInfo != nil {
				values.Set("device_info", form.DeviceInfo)
			}
		}
		values.Set("request_id", c.upperRequestID(row.UID, "edit", req.RequestID))
		_, callErr := c.call(ctx, "edit", values)
		var rejected *xtUpstreamError
		certain := errors.As(callErr, &rejected) && rejected.certain
		if callErr != nil && !certain {
			return xtEditReceipt(op), nil
		}
		outcome, message := "accepted", "订单修改成功"
		if certain {
			outcome, message = "rejected", callErr.Error()
		}
		if _, err = db.ExecContext(ctx, "UPDATE xl_study_xt_edit SET outcome=?,message=? WHERE id=? AND state='pending' AND outcome=''", outcome, xtLimitText(message, 1000), op.ID); err != nil {
			return xtEditReceipt(op), nil
		}
		op.Outcome, op.Message = outcome, message
		if err = xtFinishEdit(ctx, op); err != nil {
			return xtEditReceipt(op), nil
		}
		op, _, err = xtFindEditRequest(ctx, row.UID, req.RequestID)
		if err != nil {
			return xtReceipt{row.ID, "pending", "编辑结果保存待核对，请同步原订单"}, nil
		}
		return xtEditReceipt(op), nil
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, result, "编辑请求已处理")
}
