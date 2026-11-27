package main

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"time"

	json "github.com/goccy/go-json"
	"github.com/jmoiron/sqlx"
	"github.com/tidwall/gjson"
)

type xtParentReceipt struct {
	ID      string `json:"id"`
	LocalID string `json:"local_id,omitempty"`
}

var xtParentIDPattern = regexp.MustCompile(`^-?[1-9][0-9]{0,18}$`)

func xtReceiptFromData(data gjson.Result) xtParentReceipt {
	id := firstNonEmpty(data.Get("order_id").String(), data.Get("id").String())
	if !xtParentIDPattern.MatchString(id) {
		return xtParentReceipt{}
	}
	local := data.Get("local_id").String()
	if !xtOrderIDPattern.MatchString(local) {
		local = ""
	}
	return xtParentReceipt{id, local}
}
func xtSaveParentReceipt(ctx context.Context, id int64, receipt xtParentReceipt) error {
	if receipt.ID == "" {
		return nil
	}
	raw, _ := json.Marshal(receipt)
	_, err := db.ExecContext(ctx, "UPDATE xl_study_xt_order SET receipt=? WHERE id=? AND state='pending'", string(raw), id)
	if err != nil {
		return fmt.Errorf("提交回执保存失败")
	}
	return nil
}
func xtBindOrder(ctx context.Context, id int64, sourceID, yid string, recovered bool) error {
	return RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		// 同一货源的映射操作串行，禁止把同一上游订单绑定给不同的本地订单。
		var hid string
		if err := tx.GetContext(ctx, &hid, "SELECT hid FROM lc_study_huoyuan WHERE name='星途' AND status=1 LIMIT 1 FOR UPDATE"); err != nil {
			return fmt.Errorf("订单货源待核对")
		}
		var row xtOrderRow
		if err := tx.GetContext(ctx, &row, "SELECT * FROM xl_study_xt_order WHERE id=? FOR UPDATE", id); err != nil {
			return fmt.Errorf("订单记录待核对")
		}
		if row.SourceID != sourceID || row.State == "rejected" || (row.YID != "" && row.YID != yid) {
			return fmt.Errorf("订单映射已变化")
		}
		var count int
		if err := tx.GetContext(ctx, &count, "SELECT COUNT(*) FROM xl_study_xt_order WHERE source_id=? AND yid=? AND id<>?", sourceID, yid, id); err != nil {
			return fmt.Errorf("订单映射读取失败")
		}
		if count > 0 {
			return fmt.Errorf("该上游订单已关联其他记录，请联系管理员核对")
		}
		if recovered && row.Receipt == "" {
			if err := tx.GetContext(ctx, &count, "SELECT COUNT(*) FROM xl_study_xt_order WHERE source_id=? AND payload_hash=? AND state='pending' AND id<>? AND created_at BETWEEN DATE_SUB(?,INTERVAL 30 MINUTE) AND DATE_ADD(?,INTERVAL 30 MINUTE)", sourceID, row.PayloadHash, id, row.CreatedAt, row.CreatedAt); err != nil {
				return fmt.Errorf("待确认订单读取失败")
			}
			if count > 0 {
				return fmt.Errorf("存在多笔相同资料的待确认订单，不能自动关联")
			}
		}
		_, err := tx.ExecContext(ctx, "UPDATE xl_study_xt_order SET yid=?,state='confirmed',remarks='' WHERE id=?", yid, id)
		if err != nil {
			return fmt.Errorf("订单映射保存失败")
		}
		return nil
	})
}

func xtRecoverSubmission(ctx context.Context, c *xtClient, row xtOrderRow) (xtOrderRow, error) {
	form, err := xtDecodeForm(row)
	if err != nil {
		return row, err
	}
	var receipt xtParentReceipt
	if row.Receipt != "" {
		if err = json.Unmarshal([]byte(row.Receipt), &receipt); err != nil {
			return row, fmt.Errorf("已存回执格式待核对")
		}
	}
	var result gjson.Result
	if receipt.ID != "" {
		values := url.Values{"order_id": {receipt.ID}}
		if receipt.LocalID != "" {
			values.Set("local_id", receipt.LocalID)
		}
		result, err = c.call(ctx, "operation_result", values)
		if err != nil {
			return row, err
		}
		if receipt.LocalID != "" && result.Get("id").String() != receipt.LocalID {
			return row, fmt.Errorf("回执本地编号不匹配")
		}
		if receipt.LocalID == "" && result.Get("order_id").String() != receipt.ID {
			return row, fmt.Errorf("回执订单编号不匹配")
		}
	} else {
		values := xtFormValues(form)
		values.Set("billing_method", strconv.Itoa(row.BillingMethod))
		created, e := time.ParseInLocation("2006-01-02 15:04:05", row.CreatedAt, time.Local)
		if e != nil {
			return row, fmt.Errorf("订单时间待核对")
		}
		values.Set("created_at", strconv.FormatInt(created.Unix(), 10))
		lookup, e := c.call(ctx, "submission_lookup", xtNested(values))
		if e != nil {
			return row, e
		}
		if lookup.Get("state").String() != "matched" {
			return row, fmt.Errorf("订单结果尚未唯一匹配，请稍后核对，勿重复下单")
		}
		result = lookup.Get("order")
	}
	if result.Get("account").String() != row.Account || result.Get("project_id").String() != row.ProjectID || result.Get("school").String() != row.School || result.Get("count").Int() != int64(form.Count) || (form.PlanName != "" && result.Get("plan_name").String() != form.PlanName) {
		return row, fmt.Errorf("上游订单资料未对应，仍需核对")
	}
	yid := result.Get("order_id").String()
	if !xtParentIDPattern.MatchString(yid) {
		return row, fmt.Errorf("上游订单编号待核对")
	}
	if result.Get("submission_state").String() == "failed_refunded" {
		if receipt.ID == "" || receipt.LocalID == "" || receipt.ID != yid || yid[0] != '-' || result.Get("status").Int() != 8 || result.Get("complete_count").String() != "0" || result.Get("pending").String() != "0" {
			return row, fmt.Errorf("未受理退款回执待核对")
		}
		if err = xtRejectOrder(ctx, row.ID, "下单未受理，预扣已退回"); err != nil {
			return row, err
		}
		return xtGetOrder(ctx, row.ID, row.UID)
	}
	if xtFlag(result.Get("pending")) == 1 || yid[0] == '-' {
		return row, fmt.Errorf("上游仍在确认下单结果，请稍后同步")
	}
	if err = xtBindOrder(ctx, row.ID, row.SourceID, yid, true); err != nil {
		return row, err
	}
	return xtGetOrder(ctx, row.ID, row.UID)
}
