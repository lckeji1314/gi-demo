package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const zhiwenResultLimit = 2 << 20

// 3 是本地退款/失败的终态（SSE 失败退款时写入），上游同步不得把它改回 1/2，否则已退款的订单会重新显示为处理中或已完成。
const zhiwenRefundedOrderStatus = 3

// Store only submitted business fields. This is not a source order response:
// its metadata remains available even while the upstream order ID is pending.
func zhiwenSubmissionSnapshot(body []byte) (string, error) {
	if len(body) > zhiwenResultLimit || !gjson.ValidBytes(body) {
		return "", errors.New("下单参数格式不正确")
	}
	data := make(map[string]interface{})
	for _, field := range []string{"title", "studentName", "major", "requires", "tigang", "format"} {
		value := gjson.GetBytes(body, field)
		if !value.Exists() || value.Type == gjson.Null {
			continue
		}
		if value.Type != gjson.String {
			return "", errors.New("下单文本参数格式不正确")
		}
		text := value.String()
		if (field == "tigang" || field == "format") && text != "" {
			if !gjson.Valid(text) || !gjson.Parse(text).IsObject() {
				return "", errors.New("大纲或排版格式不正确")
			}
			if field == "tigang" && !gjson.Get(text, "chapters").IsArray() {
				return "", errors.New("论文大纲缺少章节内容")
			}
		}
		data[field] = text
	}
	for _, field := range []string{"jiangchong", "aigc", "rws", "ktbg"} {
		if value := gjson.GetBytes(body, field); value.Exists() {
			key := field
			if field == "rws" || field == "ktbg" {
				key += "_requested"
			}
			if value.Int() != 0 && value.Int() != 1 {
				return "", errors.New("附加服务参数不正确")
			}
			data[key] = value.Int()
		}
	}
	encoded, err := json.Marshal(map[string]interface{}{"_submitted": data})
	return string(encoded), err
}

// Keep nullable migration columns readable before an old order has been synced.
const zhiwenOrderSelectFields = "id, uid, order_no, shop_code, paper_title, product_name, student_name, order_status, price, create_time, COALESCE(result_content, '') AS result_content, COALESCE(result_snapshot, '') AS result_snapshot, COALESCE(result_complete, 0) AS result_complete, COALESCE(DATE_FORMAT(result_saved_at, '%Y-%m-%d %H:%i:%s'), '') AS result_saved_at, COALESCE(DATE_FORMAT(source_checked_at, '%Y-%m-%d %H:%i:%s'), '') AS source_checked_at"

const zhiwenRetentionSchemaQuery = "SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'lc_study_zw_order' AND COLUMN_NAME IN ('result_content', 'result_snapshot', 'result_complete', 'result_saved_at', 'source_checked_at')"

// This check runs before paid work. It never applies DDL to a production database.
func zhiwenRequireRetention(ctx context.Context) error {
	var count int
	if db == nil || db.GetContext(ctx, &count, zhiwenRetentionSchemaQuery) != nil || count != 5 {
		return errors.New("智文结果留存字段未就绪，请管理员先导入升级SQL")
	}
	return nil
}

func zhiwenSaveTextResult(ctx context.Context, uid, localID int64, content string) error {
	if uid <= 0 || localID <= 0 || strings.TrimSpace(content) == "" || len(content) > zhiwenResultLimit {
		return errors.New("智文生成结果为空或超过保存限制")
	}
	if db == nil {
		return errors.New("保存智文生成结果失败")
	}
	// The first complete result wins, including concurrent list synchronizations.
	result, err := db.ExecContext(ctx, `UPDATE lc_study_zw_order SET
		result_content = CASE WHEN result_complete = 1 AND COALESCE(result_content, '') <> '' THEN result_content ELSE ? END,
		result_complete = 1, order_status = 2, result_saved_at = COALESCE(result_saved_at, NOW())
		WHERE id = ? AND uid = ?`, content, localID, uid)
	if err != nil {
		return errors.New("保存智文生成结果失败")
	}
	if affected, err := result.RowsAffected(); err != nil || affected == 0 {
		// MySQL reports zero for an idempotent save. Verify ownership and completion.
		var saved int
		if err != nil || db.GetContext(ctx, &saved, "SELECT COUNT(*) FROM lc_study_zw_order WHERE id = ? AND uid = ? AND result_complete = 1 AND COALESCE(result_content, '') <> ''", localID, uid) != nil || saved != 1 {
			return errors.New("保存智文生成结果失败")
		}
	}
	return nil
}

// Snapshots contain display metadata and stable resource IDs, never source login
// fields or expiring file download URLs. Result text has its own MEDIUMTEXT column.
var zhiwenSnapshotFields = []string{"id", "title", "shopcode", "shopname", "studentName", "state", "major", "requires", "tigang", "format", "outline", "progress", "url", "rws", "ktbg", "jiangchong", "aigc", "chapters", "createTime"}

func zhiwenSnapshotMap(remote gjson.Result) map[string]interface{} {
	data := make(map[string]interface{})
	for _, field := range zhiwenSnapshotFields {
		value := remote.Get(field)
		if !value.Exists() || value.Type == gjson.Null || (value.Type == gjson.String && strings.TrimSpace(value.String()) == "") {
			continue
		}
		if field == "id" {
			data[field] = zhiwenResultString(value)
			continue
		}
		if field == "url" || field == "rws" || field == "ktbg" {
			resource := zhiwenResultString(value)
			if resource == "0" || resource == "1" || resource == "null" || resource == "true" || resource == "false" || strings.Contains(resource, "://") || strings.ContainsAny(resource, "?&#") {
				continue
			}
			data[field] = resource
			continue
		}
		data[field] = value.Value()
	}
	return data
}

func zhiwenTextOrder(order ZwOrderRow) bool {
	return order.ShopCode == "aigc" || order.ShopCode == "rewrite" || order.ShopCode == "para" || order.ShopCode == "para_edit" || strings.HasPrefix(order.ShopCode, "text_")
}

func zhiwenRemoteResultText(order ZwOrderRow, remote gjson.Result) string {
	fields := []string{"reportContent"}
	if zhiwenTextOrder(order) {
		fields = append(fields, "content")
	}
	for _, field := range fields {
		value := remote.Get(field)
		if value.Type != gjson.String || len(value.String()) > zhiwenResultLimit {
			continue
		}
		content := value.String()
		switch strings.TrimSpace(content) {
		case "", "撰写完成", "生成完成", "生成成功", "处理完成", "处理成功", "已完成", "待处理", "处理中", "生成中", "撰写中", "等待中", "排队中", "生成失败", "处理失败":
			continue
		}
		return content
	}
	return ""
}

func zhiwenSnapshotValid(order ZwOrderRow, snapshot gjson.Result) bool {
	return snapshot.IsObject() && !zhiwenMappingPending(order.OrderNo) && zhiwenResultString(snapshot.Get("id")) == order.OrderNo && zhiwenRemoteMatchesLocal(parseZhiwenRemoteOrder(snapshot.Raw), order)
}

// Merge against a freshly locked row so a stale poll cannot erase a result that
// the SSE handler or another poll has just saved.
func zhiwenCacheRemoteResult(ctx context.Context, order *ZwOrderRow, remote gjson.Result) error {
	if db == nil || order == nil || order.ID <= 0 || order.UID <= 0 || !zhiwenSnapshotValid(*order, remote) {
		return errors.New("源台订单与本地记录不符，未保存结果")
	}
	var saved ZwOrderRow
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		if err := tx.GetContext(ctx, &saved, "SELECT "+zhiwenOrderSelectFields+" FROM lc_study_zw_order WHERE id = ? AND uid = ? FOR UPDATE", order.ID, order.UID); err != nil {
			return err
		}
		if !zhiwenSnapshotValid(saved, remote) {
			return errors.New("源台订单关联已变化")
		}
		retained := zhiwenRetainedResult(saved, remote)
		data := zhiwenSnapshotMap(retained)
		if submitted := gjson.Get(saved.ResultSnapshot, "_submitted"); submitted.IsObject() {
			data["_submitted"] = submitted.Value()
		}
		encoded, err := json.Marshal(data)
		if err != nil || len(encoded) > zhiwenResultLimit {
			return errors.New("智文订单快照超过保存限制")
		}
		remoteState := remote.Get("state")
		remoteCompleted := remoteState.Exists() && remoteState.Int() == 2
		completed := saved.ResultComplete || remoteCompleted
		content := saved.ResultContent
		if content == "" && remoteCompleted {
			content = zhiwenRemoteResultText(saved, remote)
		}
		status := saved.OrderStatus
		if completed {
			status = 2
		} else if remoteState.Exists() {
			status = int(remoteState.Int())
		}
		// 本地已退款/失败的订单是资金终态：即使之后匹配到真实源台订单号，也绝不能被上游 state 改回 1/2。
		if saved.OrderStatus == zhiwenRefundedOrderStatus {
			status = zhiwenRefundedOrderStatus
		}
		_, err = tx.ExecContext(ctx, `UPDATE lc_study_zw_order SET result_content = ?, result_snapshot = ?, result_complete = ?, order_status = ?, result_saved_at = CASE WHEN ? = 1 THEN COALESCE(result_saved_at, NOW()) ELSE result_saved_at END, source_checked_at = NOW() WHERE id = ? AND uid = ?`, content, string(encoded), completed, status, completed, saved.ID, saved.UID)
		if err != nil {
			return err
		}
		saved.ResultContent, saved.ResultSnapshot = content, string(encoded)
		saved.ResultComplete, saved.OrderStatus = completed, status
		saved.SourceCheckedAt = time.Now().Format("2006-01-02 15:04:05")
		if completed && saved.ResultSavedAt == "" {
			saved.ResultSavedAt = saved.SourceCheckedAt
		}
		return nil
	})
	if err != nil {
		return errors.New("保存智文订单结果失败")
	}
	*order = saved
	return nil
}

func zhiwenRetainedResult(local ZwOrderRow, remote gjson.Result) gjson.Result {
	snapshot := gjson.Parse(local.ResultSnapshot)
	data := make(map[string]interface{})
	if zhiwenSnapshotValid(local, snapshot) {
		data = zhiwenSnapshotMap(snapshot)
	}
	if zhiwenSnapshotValid(local, remote) {
		for key, value := range zhiwenSnapshotMap(remote) {
			if local.ResultComplete && (key == "state" || key == "progress") {
				continue
			}
			data[key] = value
		}
		if text := zhiwenRemoteResultText(local, remote); text != "" && remote.Get("state").Int() == 2 {
			data["reportContent"] = text
		}
	}
	if local.ResultComplete {
		data["state"] = 2
		if strings.TrimSpace(local.ResultContent) != "" {
			data["reportContent"], data["content"] = local.ResultContent, local.ResultContent
		}
	}
	name := strings.TrimSpace(local.StudentName)
	// 旧降重订单误把商品名写入姓名；仅清除这个已知错误。
	if zhiwenTextOrder(local) || local.ShopCode == "file_dedup" {
		if name == local.ProductName {
			name = ""
		}
		if data["studentName"] == local.ProductName {
			delete(data, "studentName")
		}
	}
	if name != "" {
		data["studentName"] = local.StudentName
	}
	if submitted := snapshot.Get("_submitted"); submitted.IsObject() {
		for _, field := range []string{"title", "studentName", "major", "requires", "tigang", "format", "jiangchong", "aigc", "rws_requested", "ktbg_requested"} {
			if value := submitted.Get(field); value.Exists() && value.Type != gjson.Null {
				if field != "studentName" && value.Type == gjson.String && value.String() == "" && data[field] != nil {
					continue
				}
				data[field] = value.Value()
			}
		}
	}
	if len(data) == 0 {
		return gjson.Result{}
	}
	encoded, _ := json.Marshal(data)
	return gjson.ParseBytes(encoded)
}

// The official UI queries the saved order outline separately from the list.
// The public endpoint still accepts a local ID and enforces account ownership.
func paperOrderOutlineHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("localId"), 10, 64)
	if err != nil || id <= 0 {
		sendError(w, "本地订单号无效", 400)
		return
	}
	uid := mustGetUID(r)
	order, err := zhiwenFindOrder(r.Context(), uid, strconv.FormatInt(id, 10))
	if err != nil {
		if info, infoErr := queryUserInfoByUID(uid); infoErr == nil && info != nil && hasRole(info["roles"], "role_admin") {
			err = db.GetContext(r.Context(), &order, "SELECT "+zhiwenOrderSelectFields+" FROM lc_study_zw_order WHERE id = ? LIMIT 1", id)
		}
	}
	if err != nil {
		sendError(w, "订单不存在或无权查看", 404)
		return
	}
	switch order.ShopCode {
	case "6000", "8000", "10000", "12000", "15000":
	default:
		sendError(w, "该订单不是论文订单", 400)
		return
	}
	retained := zhiwenRetainedResult(order, gjson.Result{})
	outline := retained.Get("tigang")
	if outline.Type == gjson.String {
		outline = gjson.Parse(outline.String())
	}
	if chapters := outline.Get("chapters"); chapters.IsArray() && len(chapters.Array()) > 0 {
		sendSuccess(w, map[string]interface{}{"chapters": chapters.Value()}, "读取已保存大纲成功")
		return
	}
	if zhiwenMappingPending(order.OrderNo) {
		sendError(w, "源台订单号尚未关联，暂时无法查询大纲", 409)
		return
	}
	if _, parseErr := strconv.ParseUint(order.OrderNo, 10, 63); parseErr != nil {
		sendError(w, "源台论文订单号无效", 409)
		return
	}
	remote, _, err := zhiwenRemoteOrderResult(r.Context(), order)
	if err != nil {
		sendUpstreamError(w, err, "查询订单失败", 502)
		return
	}
	// Native JSON body is the numeric order ID, never an outline task UUID.
	body, _, err := doZhiwenRequest(r.Context(), http.MethodPost, "/prod-api/system/lunwen/get-outline", []byte(order.OrderNo), false)
	if err != nil {
		sendUpstreamError(w, err, "查询订单大纲失败", 502)
		return
	}
	if upstreamJSONCode(string(body), "code") != 200 {
		processZhiwenResponse(w, body)
		return
	}
	chapters := gjson.GetBytes(body, "data.chapters")
	if !chapters.IsArray() {
		sendError(w, "源台尚未返回订单大纲", 409)
		return
	}
	if remote.Exists() {
		tigang, _ := json.Marshal(map[string]interface{}{"chapters": chapters.Value()})
		updated, _ := sjson.Set(remote.Raw, "tigang", string(tigang))
		_ = zhiwenCacheRemoteResult(r.Context(), &order, gjson.Parse(updated))
	}
	sendSuccess(w, map[string]interface{}{"chapters": chapters.Value()}, upstreamMessageFromRaw(string(body), "查询成功"))
}

// zhiwenFindOrder loads a website order while enforcing ownership.
func zhiwenFindOrder(ctx context.Context, uid int64, id string) (ZwOrderRow, error) {
	return zhiwenFindOrderAdmin(ctx, uid, id, false)
}

// zhiwenFindOrderAdmin permits administrators to inspect another user's order
// for the website management screens. The caller must determine the role from
// the authenticated user; request parameters never elevate permissions.
func zhiwenFindOrderAdmin(ctx context.Context, uid int64, id string, isAdmin bool) (ZwOrderRow, error) {
	var order ZwOrderRow
	localID, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64)
	if err != nil || localID <= 0 {
		return order, errors.New("订单不存在")
	}

	query := "SELECT " + zhiwenOrderSelectFields + " FROM lc_study_zw_order WHERE id = ?"
	args := []interface{}{localID}
	if !isAdmin {
		query += " AND uid = ?"
		args = append(args, uid)
	}
	query += " LIMIT 1"
	if err := db.GetContext(ctx, &order, query, args...); err != nil {
		return order, err
	}
	return order, nil
}

// zhiwenRemoteOrderResult reads a source order only after validating its
// association with the local website order, then persists the stable result.
func zhiwenRemoteOrderResult(ctx context.Context, order ZwOrderRow) (gjson.Result, string, error) {
	if order.ResultComplete && order.ResultContent != "" && zhiwenTextOrder(order) {
		return gjson.Result{}, "读取已保存结果成功", nil
	}
	if order.OrderNo == "" || strings.HasPrefix(order.OrderNo, "api-pending:") {
		return gjson.Result{}, "", nil
	}

	rows, message, err := zhiwenRemoteRows(ctx, url.Values{"id": {order.OrderNo}})
	if err != nil {
		return gjson.Result{}, message, err
	}
	for _, row := range rows {
		if zhiwenResultString(row.Get("id")) != order.OrderNo {
			continue
		}
		if !zhiwenRemoteMatchesLocal(parseZhiwenRemoteOrder(row.Raw), order) {
			return gjson.Result{}, "", errors.New("源台订单与本地记录不符，请核对订单关联")
		}
		if err := zhiwenCacheRemoteResult(ctx, &order, row); err != nil {
			return row, message, err
		}
		return row, message, nil
	}
	return gjson.Result{}, message, nil
}

// One bounded pass services old and new orders fairly. A missing source row only
// advances the checked time; it never clears results or marks an order deleted.
func zhiwenRetentionBatch(ctx context.Context) error {
	if err := zhiwenRequireRetention(ctx); err != nil {
		return err
	}
	var orders []ZwOrderRow
	err := db.SelectContext(ctx, &orders, "SELECT "+zhiwenOrderSelectFields+" FROM lc_study_zw_order WHERE shop_code NOT IN ('outline', 'template', 'cover') AND ((order_no <> '' AND order_no NOT LIKE 'api-pending:%') OR (result_complete = 1 AND COALESCE(result_content, '') <> '')) AND NOT (result_complete = 1 AND COALESCE(result_content, '') <> '' AND order_no <> '' AND order_no NOT LIKE 'api-pending:%' AND (shop_code IN ('aigc', 'rewrite', 'para', 'para_edit') OR LEFT(shop_code, 5) = 'text_')) ORDER BY source_checked_at ASC, id ASC LIMIT 20")
	if err != nil || len(orders) == 0 {
		return err
	}
	rows, _, err := zhiwenRemoteRows(ctx, nil)
	if err != nil {
		return err
	}
	byID := make(map[string]gjson.Result, len(rows))
	for _, row := range rows {
		byID[zhiwenResultString(row.Get("id"))] = row
	}
	for i := range orders {
		order := &orders[i]
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Mark even missing/mismatched orders checked, otherwise deleted oldest
		// records would permanently starve every later order of its sync pass.
		if _, err := db.ExecContext(ctx, "UPDATE lc_study_zw_order SET source_checked_at = NOW() WHERE id = ? AND uid = ?", order.ID, order.UID); err != nil {
			return errors.New("更新智文同步时间失败")
		}
		if zhiwenMappingPending(order.OrderNo) && order.ResultComplete && order.ResultContent != "" {
			zhiwenOrderMappingMutex.Lock()
			var knownIDs []string
			knownErr := db.SelectContext(ctx, &knownIDs, "SELECT order_no FROM lc_study_zw_order WHERE order_no <> ''")
			known := make(map[string]struct{}, len(knownIDs))
			for _, id := range knownIDs {
				known[id] = struct{}{}
			}
			matched, found := zhiwenFindStreamOrder(rows, *order, order.ResultContent, zhiwenOrderTime(order.CreateTime), known)
			found = found && knownErr == nil
			if found {
				result, saveErr := db.ExecContext(ctx, "UPDATE lc_study_zw_order SET order_no = ? WHERE id = ? AND uid = ? AND order_no = ?", matched.OrderNo, order.ID, order.UID, order.OrderNo)
				if saveErr == nil {
					if affected, _ := result.RowsAffected(); affected == 1 {
						order.OrderNo = matched.OrderNo
					}
				}
			}
			zhiwenOrderMappingMutex.Unlock()
		}
		remote := byID[order.OrderNo]
		if !zhiwenSnapshotValid(*order, remote) {
			continue
		}
		if err := zhiwenCacheRemoteResult(ctx, order, remote); err != nil {
			continue
		}
	}
	return nil
}

func StartZhiwenRetention(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		passCtx, cancel := context.WithTimeout(ctx, 50*time.Second)
		_ = zhiwenRetentionBatch(passCtx)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
