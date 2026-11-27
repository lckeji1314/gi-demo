package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	json "github.com/goccy/go-json"
	"github.com/tidwall/gjson"
)

func isJzNoRows(e error) bool { return errors.Is(e, sql.ErrNoRows) }
func jzSafeDetail(c *jzClient, d gjson.Result) map[string]any {
	out := map[string]any{}
	for _, key := range []string{"startDate", "addtime", "todayStartTime", "todayOverTime", "todaySpeed", "todayDistance", "remark", "distance", "workMode", "fence"} {
		v := d.Get(key)
		if v.Type == gjson.String || v.Type == gjson.Number {
			if v.Type == gjson.Number {
				out[key] = v.String()
			} else {
				out[key] = c.safeMessage(v, "")
			}
		}
	}
	records := d.Get("records")
	if records.Type == gjson.String {
		safe := []string{}
		if len(records.String()) <= 100000 {
			for i, line := range strings.Split(records.String(), "\n") {
				if i >= 1000 {
					break
				}
				raw, _ := json.Marshal(strings.TrimSpace(line))
				if text := c.safeMessage(gjson.ParseBytes(raw), ""); text != "" {
					safe = append(safe, text)
				}
			}
		}
		out["records"] = safe
	} else if records.IsArray() {
		safe := []string{}
		for i, item := range records.Array() {
			if i >= 1000 {
				break
			}
			if item.Type == gjson.String {
				for _, line := range strings.Split(item.String(), "\n") {
					if len(safe) >= 1000 {
						break
					}
					raw, _ := json.Marshal(strings.TrimSpace(line))
					if text := c.safeMessage(gjson.ParseBytes(raw), ""); text != "" {
						safe = append(safe, text)
					}
				}
			}
		}
		out["records"] = safe
	} else {
		out["records"] = []string{}
	}
	return out
}
func jzParseProgress(c *jzClient, row jzOrderRow, response gjson.Result) (int, string, string, string, error) {
	d := response.Get("data")
	service := d.Get("service").String()
	if service == "" {
		service = "ttts"
	}
	id, idOK := jzJSONInteger(d.Get("id"), 2147483647)
	if !d.IsObject() || !idOK || int64(id) != row.YID || service != row.Service || !jzSchoolMatches(row.Service, row.School, d.Get("school")) || d.Get("account").String() != row.User {
		return 0, "", "", "", fmt.Errorf("上游订单身份不匹配")
	}
	quantity, qOK := jzJSONInteger(d.Get("quantity"), 100000)
	finished, fOK := jzJSONInteger(d.Get("finished"), quantity)
	if !qOK || !fOK || quantity != row.Quantity || finished < row.Finished {
		return 0, "", "", "", fmt.Errorf("上游次数已变化，请核对续费或原请求回执")
	}
	status := d.Get("status").String()
	if status != "正常" && status != "已退款" {
		return 0, "", "", "", fmt.Errorf("上游订单状态无效")
	}
	if row.Status == "已退款" && status != "已退款" {
		return 0, "", "", "", fmt.Errorf("上游退款状态异常")
	}
	if status == "已退款" && row.Status != "已退款" {
		status = "上游已退款"
	}
	today := d.Get("todayStatus")
	if today.Type != gjson.String || strings.TrimSpace(today.String()) == "" || len([]rune(today.String())) > 120 {
		return 0, "", "", "", fmt.Errorf("上游执行状态无效")
	}
	detail, _ := json.Marshal(jzSafeDetail(c, d.Get("detail")))
	return finished, status, c.safeMessage(today, "待核对"), string(detail), nil
}
func jzRefreshProgress(ctx context.Context, c *jzClient, row jzOrderRow) (jzOrderRow, error) {
	if row.State != "confirmed" || row.YID < 1 || row.Status == "已退款" {
		return row, nil
	}
	response, e := c.call(ctx, row.Service, "sync", map[string]any{"id": row.YID})
	if _, e = jzChecked(c, response, e); e != nil {
		return row, e
	}
	finished, status, today, detail, e := jzParseProgress(c, row, response)
	if e != nil {
		return row, e
	}
	if row.Service == "ttts" && row.School == "" && response.Get("data.school").String() != "" {
		school := response.Get("data.school").String()
		if _, e = db.ExecContext(ctx, "UPDATE xl_study_jz_order SET school=? WHERE id=? AND uid=? AND source_id=? AND school=''", school, row.ID, row.UID, row.SourceID); e != nil {
			return row, fmt.Errorf("学校识别结果保存失败")
		}
		row.School = school
	}
	if _, e = db.ExecContext(ctx, "UPDATE xl_study_jz_order SET finished=?,status=?,today_status=?,detail=? WHERE id=? AND finished<=? AND status<>'已退款'", finished, status, today, detail, row.ID, finished); e != nil {
		return row, fmt.Errorf("进度保存失败")
	}
	if status == "上游已退款" {
		row.Finished, row.Status, row.TodayStatus, row.Detail = finished, status, today, detail
		return jzSyncSettledRefund(ctx, c, row, finished)
	}
	return jzGetOrder(ctx, row.ID, row.UID)
}
func jzRecoverPending(ctx context.Context, c *jzClient, row jzOrderRow) (jzOrderRow, error) {
	var op jzOperation
	e := db.GetContext(ctx, &op, "SELECT * FROM xl_study_jz_operation WHERE order_id=? AND state IN ('prepared','unknown','acknowledged') ORDER BY id LIMIT 1", row.ID)
	if isJzNoRows(e) {
		return row, nil
	}
	if e != nil {
		return row, fmt.Errorf("原请求读取失败")
	}
	return jzRunOperation(ctx, c, op)
}
func jzSync(ctx context.Context, c *jzClient, row jzOrderRow) (jzOrderRow, error) {
	unlock, e := jzAccountLock(ctx, c.sourceID, row.Service, row.School, row.User)
	if e != nil {
		return row, e
	}
	defer unlock()
	row, e = jzGetOrder(ctx, row.ID, row.UID)
	if e != nil {
		return row, e
	}
	if row.SourceID != c.sourceID {
		return row, fmt.Errorf("订单货源已变化，请恢复原橘子货源后同步")
	}
	// An independently settled platform refund may resolve an unknown local
	// refund even when its original upstream request lookup is unavailable.
	if row.PendingKind == "refund" && row.PendingState != "acknowledged" {
		row, e = jzRefreshProgress(ctx, c, row)
		if e != nil || row.Status == "已退款" {
			return row, e
		}
	}
	row, e = jzRecoverPending(ctx, c, row)
	if e != nil {
		return row, e
	}
	return jzRefreshProgress(ctx, c, row)
}

// Administrators may inspect another buyer's progress, but only the owner or
// the scheduled reconciler may resume a previously authorized paid operation.
func jzSyncProgressOnly(ctx context.Context, c *jzClient, row jzOrderRow) (jzOrderRow, error) {
	unlock, e := jzAccountLock(ctx, c.sourceID, row.Service, row.School, row.User)
	if e != nil {
		return row, e
	}
	defer unlock()
	row, e = jzGetOrder(ctx, row.ID, row.UID)
	if e != nil {
		return row, e
	}
	if row.SourceID != c.sourceID {
		return row, fmt.Errorf("订单货源已变化，请恢复原橘子货源后同步")
	}
	if row.PendingKind != "" && row.PendingKind != "refund" {
		return row, fmt.Errorf("该订单有待确认请求，请由原下单用户恢复原请求")
	}
	return jzRefreshProgress(ctx, c, row)
}

var juziScheduler *DBTaskScheduler
var juziSyncCancel context.CancelFunc
var juziSyncLock sync.Mutex
var juziSyncCursor int64

func startJuziSyncScheduler() {
	ctx, cancel := context.WithCancel(context.Background())
	juziSyncCancel = cancel
	juziScheduler = NewDBTaskScheduler("juzi_sync", "橘子运动同步", time.Minute, func(int64) { runJuziSync(ctx) })
	juziScheduler.Start()
}
func stopJuziSyncScheduler() {
	if juziSyncCancel != nil {
		juziSyncCancel()
	}
	if juziScheduler != nil {
		juziScheduler.Stop()
	}
}
func runJuziSync(parent context.Context) {
	if !juziSyncLock.TryLock() {
		return
	}
	defer juziSyncLock.Unlock()
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	c, e := jzNewClient(ctx)
	if e != nil {
		return
	}
	rows := []jzOrderRow{}
	e = db.SelectContext(ctx, &rows, jzOrderSelect+` WHERE o.source_id=? AND o.id>? AND o.state<>'rejected' AND o.status<>'已退款' AND (o.finished<o.quantity OR o.status='上游已退款' OR EXISTS(SELECT 1 FROM xl_study_jz_operation p WHERE p.order_id=o.id AND p.state IN ('prepared','unknown','acknowledged'))) ORDER BY o.id LIMIT 40`, c.sourceID, juziSyncCursor)
	if e != nil {
		SyncLog.With("task_type", "juzi_sync").Error("橘子同步读取订单失败")
		return
	}
	if len(rows) == 0 {
		juziSyncCursor = 0
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		juziSyncCursor = row.ID
		if _, e = jzSync(ctx, c, row); e != nil {
			SyncLog.With("task_type", "juzi_sync").Warnf("橘子订单 #%d 同步待核对", row.ID)
		}
	}
	if len(rows) < 40 {
		juziSyncCursor = 0
	}
}
