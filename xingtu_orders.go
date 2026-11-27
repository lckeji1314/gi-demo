package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"golang.org/x/sync/singleflight"
)

var xtWrites singleflight.Group
var xtOrderIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

type xtAddRequest struct {
	xtForm
	RequestID  string `json:"request_id" validate:"required,uuid"`
	QuoteToken string `json:"quote_token" validate:"required,max=200"`
}
type xtQuote struct {
	Amount        string `json:"amount"`
	UnitPrice     string `json:"unit_price"`
	BillingMethod int    `json:"billing_method"`
	QuoteToken    string `json:"quote_token"`
}

func xtOrderQuote(ctx context.Context, c *xtClient, uid int64, form xtForm) (xtProject, xtQuote, error) {
	p, err := xtFindProject(ctx, c, form.ProjectID)
	if err != nil {
		return p, xtQuote{}, err
	}
	if err = xtValidateForm(form, p); err != nil {
		return p, xtQuote{}, err
	}
	price, err := xtUnitPrice(ctx, uid, p.ID, false)
	if err != nil {
		return p, xtQuote{}, err
	}
	amount, err := xtCalculateFee(price, p.BillingMethod, form.Count, form.Distance, int32(GetPriceScale(ctx)))
	if err != nil {
		return p, xtQuote{}, err
	}
	amountText := FormatPrice(amount, ctx)
	quote := xtQuote{amountText, FormatPrice(price, ctx), p.BillingMethod, c.quote(uid, fmt.Sprintf("order:%d", p.BillingMethod), form, amountText)}
	return p, quote, nil
}
func xtQuoteHandler(w http.ResponseWriter, r *http.Request) {
	var form xtForm
	if sendParseValidateError(w, ParseJSONAndValidate(r, &form)) {
		return
	}
	c, err := xtNewClient(r.Context())
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	_, quote, err := xtOrderQuote(r.Context(), c, mustGetUID(r), form)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, quote, "报价成功")
}
func xtAddHandler(w http.ResponseWriter, r *http.Request) {
	var req xtAddRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	uid := mustGetUID(r)
	result, err, _ := xtWrites.Do(fmt.Sprintf("add:%d:%s:%s", uid, req.RequestID, xtDigest(req.xtForm)), func() (any, error) {
		// 客户端断开不终止已预扣操作的落库；后台请求仍有硬性超时。
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 100*time.Second)
		defer cancel()
		old, exists, err := xtFindRequest(ctx, uid, req.RequestID)
		if err != nil {
			return nil, err
		}
		if exists {
			if old.PayloadHash != xtDigest(req.xtForm) {
				return nil, fmt.Errorf("该请求已有记录，请先核对原订单")
			}
			return xtReceipt{old.ID, old.State, old.Remarks}, nil
		}
		c, err := xtNewClient(ctx)
		if err != nil {
			return nil, err
		}
		p, quote, err := xtOrderQuote(ctx, c, uid, req.xtForm)
		if err != nil {
			return nil, err
		}
		if err = c.checkQuote(uid, fmt.Sprintf("order:%d", p.BillingMethod), req.xtForm, quote.Amount, req.QuoteToken); err != nil {
			return nil, err
		}
		activation, _, err := xtCheckActivation(ctx, c, uid, req.xtForm, p)
		if err != nil {
			return nil, err
		}
		if activation.Required && !activation.Activated {
			return nil, fmt.Errorf("该账号需要先确认并支付开通费")
		}
		if p.APIURL != "" && p.VerificationMethod != 2 {
			if _, err = c.call(ctx, "fetch_account", url.Values{"project_id": {req.ProjectID}, "account": {req.Account}, "password": {req.Password}}); err != nil {
				return nil, err
			}
		}
		id, err := xtReserveOrder(ctx, uid, c, req, p, decimal.RequireFromString(quote.Amount))
		if err != nil {
			return nil, err
		}
		values := xtFormValues(req.xtForm)
		values.Set("billing_method", strconv.Itoa(p.BillingMethod))
		values.Set("expected_billing_method", strconv.Itoa(p.BillingMethod))
		values.Set("project_name", p.Name)
		values.Set("request_id", c.upperRequestID(uid, "add", req.RequestID))
		data, callErr := c.call(ctx, "add", xtNested(values))
		if err = xtSaveParentReceipt(ctx, id, xtReceiptFromData(data)); err != nil {
			return xtReceipt{id, "pending", "下单回执保存待核对"}, nil
		}
		if callErr != nil {
			var upstream *xtUpstreamError
			if errors.As(callErr, &upstream) && upstream.certain {
				if err = xtRejectOrder(ctx, id, callErr.Error()); err == nil {
					return xtReceipt{id, "rejected", callErr.Error()}, nil
				}
			}
			return xtReceipt{id, "pending", "下单结果待核对"}, nil
		}
		yid := firstNonEmpty(data.Get("order_id").String(), data.Get("id").String())
		if !xtOrderIDPattern.MatchString(yid) {
			return xtReceipt{id, "pending", "下单回执待核对"}, nil
		}
		if err = xtBindOrder(ctx, id, c.sourceID, yid, false); err != nil {
			return xtReceipt{id, "pending", "下单回执保存待核对"}, nil
		}
		return xtReceipt{id, "confirmed", "下单成功"}, nil
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, result, "订单请求已处理")
}

func xtSync(ctx context.Context, c *xtClient, row xtOrderRow) (xtOrderRow, error) {
	if row.SourceID != c.sourceID {
		return row, fmt.Errorf("订单货源已变化，请恢复原星途货源后同步")
	}
	if row.State == "rejected" {
		return row, nil
	}
	if row.State == "pending" {
		var err error
		row, err = xtRecoverSubmission(ctx, c, row)
		if err != nil {
			return row, err
		}
		if row.State == "rejected" {
			return row, nil
		}
	}
	row, err := xtReconcileEdit(ctx, c, row)
	if err != nil {
		return row, err
	}
	data, err := c.call(ctx, "order_detail", url.Values{"order_id": {row.YID}})
	if err != nil {
		return row, err
	}
	if data.Get("order_id").String() != row.YID {
		return row, fmt.Errorf("上游订单回执不匹配")
	}
	if data.Get("account").Exists() && data.Get("account").String() != row.Account {
		return row, fmt.Errorf("上游账号回执不匹配")
	}
	if data.Get("project_id").Exists() && data.Get("project_id").String() != row.ProjectID {
		return row, fmt.Errorf("上游项目回执不匹配")
	}
	status, validStatus := xtInteger(data.Get("status"), 8)
	if !validStatus || status < 1 {
		return row, fmt.Errorf("上游订单状态无效")
	}
	count, validCount := xtInteger(data.Get("complete_count"), 100000)
	form, err := xtDecodeForm(row)
	if err != nil {
		return row, err
	}
	if !validCount || count < row.CompleteCount || count > form.Count {
		return row, fmt.Errorf("上游完成次数待核对")
	}
	remarks := xtLimitText(data.Get("remarks").String(), 1000)
	if status == 8 {
		if _, err := xtSettleDeletion(ctx, row, data); err != nil {
			return row, err
		}
		return xtGetOrder(ctx, row.ID, row.UID)
	}
	if row.Status != status || row.CompleteCount != count || row.Remarks != remarks {
		if _, err = db.ExecContext(ctx, "UPDATE xl_study_xt_order SET status=?,complete_count=?,remarks=? WHERE id=? AND status<>8 AND complete_count<=?", status, count, remarks, row.ID, count); err != nil {
			return row, fmt.Errorf("订单同步保存失败")
		}
	}
	return xtGetOrder(ctx, row.ID, row.UID)
}
func xtSyncHandler(w http.ResponseWriter, r *http.Request) {
	var req xtIDRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	row, err := xtOrderForRequest(r.Context(), r, req.ID)
	if err != nil {
		sendError(w, err.Error(), 404)
		return
	}
	c, err := xtNewClient(r.Context())
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	row, err = xtSync(r.Context(), c, row)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	xtSendOrder(w, row)
}

func xtRefundFromReceipt(row xtOrderRow, data gjson.Result, scale int32) (decimal.Decimal, error) {
	if row.BillingMethod == 3 {
		return decimal.Zero, nil
	}
	form, err := xtDecodeForm(row)
	if err != nil {
		return decimal.Zero, err
	}
	count, validCount := xtInteger(data.Get("count"), 100000)
	done, validDone := xtInteger(data.Get("complete_count"), 100000)
	if !validCount || !validDone || count != form.Count || done < row.CompleteCount || done > count {
		return decimal.Zero, fmt.Errorf("删除结算次数待核对")
	}
	// 已付金额可能早于精度配置变更，退款仍保留原扣款精度。
	scale = max(scale, -decimal.RequireFromString(row.Amount.String()).Exponent())
	return row.Amount.Mul(decimal.NewFromInt(int64(count - done))).Div(decimal.NewFromInt(int64(count))).Truncate(scale), nil
}
