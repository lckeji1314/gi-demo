package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/tidwall/gjson"
)

// Receipt freshness and account progress freshness are independent. Neither may
// change the financial order status; only the settlement workers do that.
type killerOrderView struct {
	ID                  int64  `json:"id"`
	User                string `json:"user"`
	RunType             int    `json:"run_type"`
	Status              int    `json:"status"`
	StatusText          string `json:"status_text"`
	StatusContent       string `json:"status_content"`
	UpstreamOrderStatus string `json:"upstream_order_status"`
	Fresh               bool   `json:"fresh"`
	ReceiptSource       string `json:"receipt_source"`
	StatusUpdatedAt     string `json:"status_updated_at"`
	IsRun               int    `json:"is_run"`
	IsRunText           string `json:"is_run_text"`
	RemoteStatus        string `json:"remote_status"`
	RunWeek             []int  `json:"run_week"`
	ProgressFresh       bool   `json:"progress_fresh"`
	ProgressOrderID     int64  `json:"progress_order_id"`
	ProgressInfo        string `json:"progress_info"`
	CachedProgressInfo  string `json:"cached_progress_info"`
	ProgressSource      string `json:"progress_source"`
	ProgressUpdatedAt   string `json:"progress_updated_at"`
	Info                string `json:"info"`
	TmpInfo             string `json:"tmp_info"`
	DetailFormat        string `json:"detail_format"`
}

var killerHTMLBreak = regexp.MustCompile(`(?i)<br\s*/?>|</(?:p|div|tr|li|h[1-6])\s*>`)
var killerHTMLHidden = regexp.MustCompile(`(?is)<(?:script|style)\b[^>]*>.*?</(?:script|style)\s*>`)
var killerHTMLTag = regexp.MustCompile(`<[^>]*>`)
var killerPrivateText = regexp.MustCompile(`(?i)(?:api.?key|token|password|cookie|密码|密钥|操作人|orderUserId)\s*[:=：]|https?://|/www/`)
var killerReceiptAmounts = regexp.MustCompile(`(?:预扣费已退还|预扣款已退回|退还预扣费[^，,；;\n]*|(?:预扣费|实扣费|成本|余额|金额|退币)[：:\s]*[0-9]+(?:\.[0-9]+)?\s*元?)`)

func killerPlainText(value string, limit int) string {
	value = killerHTMLHidden.ReplaceAllString(value, "")
	value = killerHTMLBreak.ReplaceAllString(value, "\n")
	value = html.UnescapeString(killerHTMLTag.ReplaceAllString(value, ""))
	lines := strings.Split(value, "\n")
	for i, line := range lines {
		if killerSensitiveMessage.MatchString(line) || killerPrivateText.MatchString(line) {
			lines[i] = "部分敏感信息已隐藏"
		}
	}
	value = strings.TrimSpace(strings.Join(lines, "\n"))
	runes := []rune(value)
	if len(runes) > limit {
		value = string(runes[:limit])
	}
	return value
}

func killerRunState(status string, fallback int) int {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "完成", "已完成", "已退单", "关闭", "停用", "暂停", "已暂停", "0", "false", "close", "closed", "off":
		return 0
	case "开启", "启用", "正常", "1", "true", "open", "on":
		return 1
	}
	if fallback == 1 {
		return 1
	}
	return 0
}

func killerRunText(value int) string {
	if value == 1 {
		return "开启"
	}
	return "关闭"
}

func killerReceiptStatus(value string) bool {
	switch value {
	case "等待录入", "正在录入", "下单成功", "下单失败":
		return true
	}
	return false
}

func killerViewReceipt(view *killerOrderView, order KillerOrderRow, upstream, reason string) {
	view.UpstreamOrderStatus = upstream
	labels := map[int]string{0: "处理失败", 1: "等待处理", 2: "下单成功", 3: "待补扣", 4: "已退款", 5: "退款处理中"}
	view.StatusText = labels[order.Status]
	if view.StatusText == "" {
		view.StatusText = "状态待核验"
	}
	reason = strings.TrimSpace(killerReceiptAmounts.ReplaceAllString(killerPlainText(reason, 1000), ""))
	failed := upstream == "下单失败" || strings.Contains(order.Remarks, "下单失败") || strings.Contains(order.Remarks, "录入失败")
	switch order.Status {
	case 4:
		view.StatusText = "已退款"
		if failed {
			view.StatusText = "下单失败（已退款）"
		}
		view.StatusContent = "本站退款已完成"
		if failed && reason != "" {
			view.StatusContent += "；" + reason
		}
	case 5:
		view.StatusContent = "本站退款处理中，等待回执确认"
	case 3:
		view.StatusContent = killerPlainText(order.Remarks, 1000)
	default:
		view.StatusContent = reason
		if failed {
			view.StatusText = "下单失败（费用待核验）"
		}
		if order.Status == 1 && (upstream == "等待录入" || upstream == "正在录入") {
			view.StatusText = upstream
		}
	}
}

func killerLocalView(order KillerOrderRow) killerOrderView {
	view := killerOrderView{
		ID: order.ID, User: order.User, RunType: order.RunType, Status: order.Status,
		ReceiptSource: "local", StatusUpdatedAt: order.StatusUpdatedAt,
		IsRun: killerRunState(order.RemoteStatus, order.IsRun), RemoteStatus: order.RemoteStatus,
		RunWeek: parseKillerRunWeek(order.RunWeekRaw), ProgressOrderID: order.ID,
		ProgressSource: "unavailable", ProgressUpdatedAt: order.ProgressUpdatedAt,
		CachedProgressInfo: killerPlainText(order.Info, 4000), TmpInfo: killerPlainText(order.TmpInfo, 4000), DetailFormat: "text",
	}
	if view.RunWeek == nil {
		view.RunWeek = []int{}
	}
	if order.Status == 4 {
		view.IsRun = 0
	}
	view.IsRunText = killerRunText(view.IsRun)
	if order.StatusUpdatedAt != "" {
		view.ReceiptSource = "cache"
	}
	reason := order.StatusContent
	if reason == "" {
		reason = order.Remarks
	}
	killerViewReceipt(&view, order, order.UpstreamOrderStatus, reason)
	if order.Status != 2 && order.Status != 5 {
		view.ProgressSource = "history"
	} else if view.CachedProgressInfo != "" || view.TmpInfo != "" || view.ProgressUpdatedAt != "" {
		view.ProgressSource = "cache"
	}
	killerComposeDetail(&view)
	return view
}

func killerComposeDetail(view *killerOrderView) {
	view.Info = "本笔订单：" + view.StatusText + "\n状态说明：" + view.StatusContent
	if view.UpstreamOrderStatus != "" {
		label := "订单处理结果："
		if view.Status == 4 || view.Status == 5 {
			label = "原下单回执（不代表当前退款状态）："
		}
		view.Info += "\n" + label + view.UpstreamOrderStatus
	}
	if view.ProgressFresh {
		view.Info += "\n\n账号跑步进度（同账号有效订单共用）：\n" + view.ProgressInfo
	} else if view.CachedProgressInfo != "" {
		view.Info += "\n\n最近保存的进度（非实时）：\n" + view.CachedProgressInfo
	}
}

func (c *killerAPIClient) Statuses(ctx context.Context, orders []KillerOrderRow) (map[int64]gjson.Result, error) {
	if len(orders) > 100 {
		return nil, errors.New("一次最多刷新100笔订单")
	}
	form := url.Values{}
	wanted := make(map[string]KillerOrderRow)
	for _, order := range orders {
		id := strings.TrimPrefix(order.Yid, "S2:")
		if killerCanonicalID.MatchString(id) {
			wanted[id] = order
			form.Add("ids[]", id)
		}
	}
	result := map[int64]gjson.Result{}
	if len(wanted) == 0 {
		return result, nil
	}
	response, err := c.Call(ctx, "order_status", form)
	if err != nil {
		return nil, err
	}
	rows := response.Get("data")
	if !rows.IsArray() || len(rows.Array()) > 100 {
		return nil, errors.New("订单回执格式无效")
	}
	seen := map[string]bool{}
	for _, row := range rows.Array() {
		id := row.Get("id").String()
		order, exists := wanted[id]
		runType, validType := killerJSONCode(row.Get("run_type"))
		if !exists || seen[id] || !validType || int(runType) != order.RunType || row.Get("user").String() != order.User || row.Get("fresh").Type != gjson.True || !killerReceiptStatus(row.Get("upstream_order_status").String()) || row.Get("status_content").Type != gjson.String {
			continue
		}
		seen[id] = true
		result[order.ID] = row
	}
	return result, nil
}

func killerApplyProgress(view *killerOrderView, order KillerOrderRow, result gjson.Result) bool {
	if order.Status != 2 && order.Status != 5 {
		return false
	}
	id := strings.TrimPrefix(order.Yid, "S2:")
	if !killerCanonicalID.MatchString(id) || result.Get("progress_fresh").Type != gjson.True || result.Get("progress_order_id").String() != id {
		return false
	}
	info, operations := result.Get("progress_info"), result.Get("tmp_info")
	if info.Type != gjson.String || operations.Type != gjson.String || len(info.String()) > 16000 || len(operations.String()) > 16000 {
		return false
	}
	week, err := killerParseRemoteWeek(result.Get("run_week"))
	if err != nil {
		return false
	}
	isRun, validRun := killerJSONCode(result.Get("is_run"))
	if !validRun || (isRun != 0 && isRun != 1) {
		return false
	}
	view.RemoteStatus = killerPlainText(result.Get("remote_status").String(), 100)
	view.IsRun = killerRunState(view.RemoteStatus, int(isRun))
	view.IsRunText = killerRunText(view.IsRun)
	if len(week) > 0 {
		view.RunWeek = week
	}
	view.ProgressFresh, view.ProgressSource = true, "realtime"
	view.ProgressInfo, view.TmpInfo = killerPlainText(info.String(), 4000), killerPlainText(operations.String(), 4000)
	view.CachedProgressInfo = ""
	view.ProgressUpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	killerComposeDetail(view)
	return true
}

func killerPersistProgress(ctx context.Context, order KillerOrderRow, view killerOrderView) error {
	if !view.ProgressFresh {
		return nil
	}
	week, _ := json.Marshal(view.RunWeek)
	_, err := db.ExecContext(ctx, `UPDATE lc_study_killer_order SET is_run=?,remote_status=?,info=?,tmp_info=?,run_week=?,progress_updated_at=? WHERE id=? AND uid=? AND yid=? AND status=?`, view.IsRun, view.RemoteStatus, view.ProgressInfo, view.TmpInfo, string(week), view.ProgressUpdatedAt, order.ID, order.UID, order.Yid, order.Status)
	return err
}

func killerRefreshReceipts(ctx context.Context, orders []KillerOrderRow, client *killerAPIClient) []killerOrderView {
	views := make([]killerOrderView, len(orders))
	for i, order := range orders {
		views[i] = killerLocalView(order)
	}
	if client == nil {
		return views
	}
	rows, err := client.Statuses(ctx, orders)
	if err != nil {
		return views
	}
	for i, order := range orders {
		row, ok := rows[order.ID]
		if !ok {
			continue
		}
		upstream, reason := row.Get("upstream_order_status").String(), killerPlainText(row.Get("status_content").String(), 1000)
		killerViewReceipt(&views[i], order, upstream, reason)
		views[i].Fresh, views[i].ReceiptSource = true, "realtime"
		views[i].StatusUpdatedAt = time.Now().Format("2006-01-02 15:04:05")
		if db != nil {
			_, _ = db.ExecContext(ctx, `UPDATE lc_study_killer_order SET upstream_order_status=?,status_content=?,status_updated_at=? WHERE id=? AND uid=? AND yid=? AND status=?`, upstream, reason, views[i].StatusUpdatedAt, order.ID, order.UID, order.Yid, order.Status)
		}
		killerComposeDetail(&views[i])
	}
	return views
}

func killerLoadDetail(ctx context.Context, order KillerOrderRow, client *killerAPIClient) killerOrderView {
	view := killerRefreshReceipts(ctx, []KillerOrderRow{order}, client)[0]
	killerRefreshProgress(ctx, order, &view, client)
	return view
}

func killerRefreshProgress(ctx context.Context, order KillerOrderRow, view *killerOrderView, client *killerAPIClient) {
	if client != nil && (order.Status == 2 || order.Status == 5) {
		if db != nil {
			_, _ = db.ExecContext(ctx, "UPDATE lc_study_killer_order SET progress_checked_at=NOW() WHERE id=? AND uid=?", order.ID, order.UID)
		}
		result, err := client.Detail(ctx, strings.TrimPrefix(order.Yid, "S2:"))
		if err == nil && killerApplyProgress(view, order, result.Get("data")) && db != nil {
			_ = killerPersistProgress(ctx, order, *view)
		}
	}
}

func killerRefreshProgressBatch(ctx context.Context, orders []KillerOrderRow, views []killerOrderView, client *killerAPIClient) {
	jobs := make(chan int)
	var workers sync.WaitGroup
	for i := 0; i < 4; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range jobs {
				if ctx.Err() != nil {
					continue
				}
				itemCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				killerRefreshProgress(itemCtx, orders[index], &views[index], client)
				cancel()
			}
		}()
	}
	for i := range orders {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
}

func runKillerProgressSyncTask() {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	client, err := newKillerAPIClient(ctx)
	if err != nil {
		return
	}
	orders := []KillerOrderRow{}
	if err := db.SelectContext(ctx, &orders, "SELECT "+killerPHPColumns+" FROM lc_study_killer_order WHERE status IN (2,5) AND (progress_checked_at IS NULL OR progress_checked_at < DATE_SUB(NOW(), INTERVAL 3 MINUTE)) ORDER BY COALESCE(progress_checked_at,addtime),id LIMIT 50"); err != nil {
		return
	}
	views := make([]killerOrderView, len(orders))
	for i, order := range orders {
		views[i] = killerLocalView(order)
	}
	killerRefreshProgressBatch(ctx, orders, views, client)
}

func killerDetailMessage(view killerOrderView) string {
	if view.ProgressSource == "history" {
		return "已显示本笔订单回执及历史记录"
	}
	if !view.ProgressFresh {
		return "实时进度暂未获取成功，已显示最近保存的记录"
	}
	if !view.Fresh {
		return "跑步进度已更新，订单回执暂未实时确认"
	}
	return "获取成功"
}

func killerCanReadAll(r *http.Request) bool {
	if dock, _ := r.Context().Value(apiDockRequestContextKey{}).(bool); dock {
		return false
	}
	user, _ := queryUserInfoByUID(mustGetUID(r))
	return hasRole(user["roles"], "role_admin")
}

func killerReadOrder(r *http.Request, id int64) (KillerOrderRow, error) {
	var order KillerOrderRow
	query := "SELECT " + killerPHPColumns + " FROM lc_study_killer_order WHERE id=?"
	args := []interface{}{id}
	if !killerCanReadAll(r) {
		query += " AND uid=?"
		args = append(args, mustGetUID(r))
	}
	err := db.GetContext(r.Context(), &order, query, args...)
	return order, err
}

func killerBatchStatusHandler(w http.ResponseWriter, r *http.Request) {
	var request struct {
		IDs             []int64 `json:"ids"`
		IncludeProgress bool    `json:"include_progress"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&request); err != nil || len(request.IDs) == 0 || len(request.IDs) > 100 {
		sendError(w, "请提供1至100个有效订单ID", 400)
		return
	}
	ids := make([]int64, 0, len(request.IDs))
	seen := map[int64]bool{}
	for _, id := range request.IDs {
		if id <= 0 {
			sendError(w, "订单ID无效", 400)
			return
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	query, args, err := sqlx.In("SELECT "+killerPHPColumns+" FROM lc_study_killer_order WHERE id IN (?)", ids)
	if err != nil {
		sendError(w, "订单参数错误", 400)
		return
	}
	if !killerCanReadAll(r) {
		query += " AND uid=?"
		args = append(args, mustGetUID(r))
	}
	var orders []KillerOrderRow
	if err := db.SelectContext(r.Context(), &orders, query, args...); err != nil {
		sendError(w, "订单查询失败", 500)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	client, _ := newKillerAPIClient(ctx)
	views := killerRefreshReceipts(ctx, orders, client)
	if request.IncludeProgress {
		killerRefreshProgressBatch(ctx, orders, views, client)
	}
	sendSuccess(w, views, "状态查询完成")
}

func killerParseIDs(value interface{}) ([]int64, error) {
	encoded, _ := json.Marshal(value)
	rows := gjson.ParseBytes(encoded)
	if !rows.IsArray() || len(rows.Array()) == 0 || len(rows.Array()) > 100 {
		return nil, fmt.Errorf("订单参数错误")
	}
	ids := make([]int64, 0, len(rows.Array()))
	for _, row := range rows.Array() {
		id, err := strconv.ParseInt(row.String(), 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("订单ID无效")
		}
		ids = append(ids, id)
	}
	return ids, nil
}
