package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// =============================================================================
// 批量拉单同步 - 上游行与本地订单的匹配、回写
//
// 匹配按模板 match_keys 声明的顺序逐组进行：前一组没命中的行才交给后一组，
// 对应「优先用上游订单号对上本地 yid，对不上再用账号+密码+课程名兜底」。
// 参与匹配与回写的列都走白名单，用户可控的列名不进 SQL 拼接。
// =============================================================================

// pullOrderSyncMatched 一条上游行与其命中的本地订单。
type pullOrderSyncMatched struct {
	OIDs   []string
	Update map[string]string
}

// pullOrderSyncApplyRows 反查本地订单并回写，返回实际更新的订单数。
// 任一反查或回写失败都会返回错误；调用方不得推进同步水位。
func pullOrderSyncApplyRows(ctx context.Context, hid string, rows []pullOrderSyncRow, matchGroups [][]string) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(hid) == "" {
		return 0, fmt.Errorf("empty hid")
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if len(matchGroups) == 0 {
		return 0, fmt.Errorf("no match groups configured")
	}
	for _, group := range matchGroups {
		if err := pullOrderSyncValidateMatchGroup(group); err != nil {
			return 0, err
		}
	}
	logger := SyncLog.With("task_type", pullOrderSyncLogType)

	// 过滤掉没有任何可回写内容的行，避免把本地进度洗白。
	pending := make([]pullOrderSyncRow, 0, len(rows))
	for _, row := range rows {
		if pullOrderSyncHasPayload(row) {
			pending = append(pending, row)
		}
	}
	if len(pending) == 0 {
		return 0, nil
	}

	matched := make([]pullOrderSyncMatched, 0, len(pending))

	for _, group := range matchGroups {
		if len(pending) == 0 {
			break
		}
		remaining := make([]pullOrderSyncRow, 0, len(pending))
		// 本组无法参与匹配（缺字段值）的行直接留给下一组。
		usable := make([]pullOrderSyncRow, 0, len(pending))
		for _, row := range pending {
			if pullOrderSyncRowHasGroup(row, group) {
				usable = append(usable, row)
			} else {
				remaining = append(remaining, row)
			}
		}

		for start := 0; start < len(usable); start += pullOrderSyncMatchChunk {
			end := start + pullOrderSyncMatchChunk
			if end > len(usable) {
				end = len(usable)
			}
			chunk := usable[start:end]

			found, err := pullOrderSyncLookupOrders(ctx, hid, group, chunk)
			if err != nil {
				logger.Errorf("【货源:%s】按 %s 反查本地订单失败: %v", hid, strings.Join(group, "+"), err)
				// 反查失败不是“未命中”：继续弱匹配可能把订单写回到错误记录。
				return 0, err
			}

			for _, row := range chunk {
				key := pullOrderSyncRowKey(row, group)
				if oids, ok := found[key]; ok && len(oids) > 0 {
					matched = append(matched, pullOrderSyncMatched{OIDs: oids, Update: row.Update})
					continue
				}
				remaining = append(remaining, row)
			}
		}

		pending = remaining
	}

	if len(pending) > 0 {
		logger.Infof("【货源:%s】%d 条上游订单未匹配到本地记录", hid, len(pending))
	}
	if len(matched) == 0 {
		return 0, nil
	}
	return pullOrderSyncWriteBack(ctx, hid, matched)
}

// pullOrderSyncHasPayload 判断该行是否有非空的可回写字段。
func pullOrderSyncHasPayload(row pullOrderSyncRow) bool {
	for field, value := range row.Update {
		if pullOrderSyncUpdatableFields[field] && strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

// pullOrderSyncRowHasGroup 判断该行是否具备本组全部匹配字段的非空值。
func pullOrderSyncRowHasGroup(row pullOrderSyncRow, group []string) bool {
	if len(group) == 0 {
		return false
	}
	for _, field := range group {
		if strings.TrimSpace(row.Match[field]) == "" {
			return false
		}
	}
	return true
}

// pullOrderSyncRowKey 按本组字段编码匹配键。
// 长度前缀保留字段边界和原始字节，避免值中包含任意分隔符导致键碰撞。
func pullOrderSyncRowKey(row pullOrderSyncRow, group []string) string {
	var key strings.Builder
	for _, field := range group {
		value := row.Match[field]
		key.WriteString(strconv.Itoa(len(value)))
		key.WriteByte(':')
		key.WriteString(value)
	}
	return key.String()
}

// pullOrderSyncLookupOrders 按本组字段批量反查本地订单，返回匹配键到 oid 列表的映射。
// 列名来自白名单，值一律用占位符绑定。
func pullOrderSyncLookupOrders(ctx context.Context, hid string, group []string, rows []pullOrderSyncRow) (map[string][]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(hid) == "" {
		return nil, fmt.Errorf("empty hid")
	}
	if err := pullOrderSyncValidateMatchGroup(group); err != nil {
		return nil, err
	}
	selects := make([]string, 0, len(group)+1)
	selects = append(selects, "oid")
	for _, field := range group {
		selects = append(selects, "`"+field+"` AS `"+field+"`")
	}

	conditions := make([]string, 0, len(rows))
	args := make([]interface{}, 0, len(rows)*len(group)+1)
	args = append(args, hid)

	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if !pullOrderSyncRowHasGroup(row, group) {
			continue
		}
		key := pullOrderSyncRowKey(row, group)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}

		terms := make([]string, 0, len(group))
		for _, field := range group {
			terms = append(terms, "`"+field+"` = ?")
			// 只用空白判断缺字段；匹配值本身保留原样（尤其是密码）。
			args = append(args, row.Match[field])
		}
		conditions = append(conditions, "("+strings.Join(terms, " AND ")+")")
	}
	if len(conditions) == 0 {
		return map[string][]string{}, nil
	}

	query := "SELECT " + strings.Join(selects, ", ") +
		" FROM lc_study_order WHERE hid = ? AND (" + strings.Join(conditions, " OR ") + ")"

	dbRows, err := db.QueryxContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer dbRows.Close()

	result := make(map[string][]string, len(conditions))
	for dbRows.Next() {
		values := make(map[string]interface{})
		if err := dbRows.MapScan(values); err != nil {
			return nil, err
		}

		oid := strings.TrimSpace(pullOrderSyncScanString(values["oid"]))
		if oid == "" {
			continue
		}
		row := pullOrderSyncRow{Match: make(map[string]string, len(group))}
		for _, field := range group {
			row.Match[field] = pullOrderSyncScanString(values[field])
		}
		key := pullOrderSyncRowKey(row, group)
		result[key] = append(result[key], oid)
	}
	if err := dbRows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// pullOrderSyncValidateMatchGroup 验证匹配列，拒绝未知、重复或空字段。
// 静默丢弃非法列会改变匹配语义并造成错误的弱匹配，因此配置错误必须使本批失败。
func pullOrderSyncValidateMatchGroup(group []string) error {
	if len(group) == 0 {
		return fmt.Errorf("empty match group")
	}
	seen := make(map[string]struct{}, len(group))
	for _, field := range group {
		if field == "" || !pullOrderSyncMatchableFields[field] {
			return fmt.Errorf("invalid match field %q", field)
		}
		if _, ok := seen[field]; ok {
			return fmt.Errorf("duplicate match field %q", field)
		}
		seen[field] = struct{}{}
	}
	return nil
}

// pullOrderSyncScanString 把 MapScan 出来的值统一转成字符串。
func pullOrderSyncScanString(value interface{}) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return GetStringSafe(v)
	}
}

// pullOrderSyncWriteBack 在事务内按模板实际映射的列回写订单，返回受影响的订单数。
// 只更新模板映射过的列，未映射的列保持原值，不会被空值覆盖。
func pullOrderSyncWriteBack(ctx context.Context, hid string, matched []pullOrderSyncMatched) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(hid) == "" {
		return 0, fmt.Errorf("empty hid")
	}
	if len(matched) == 0 {
		return 0, ctx.Err()
	}
	logger := SyncLog.With("task_type", pullOrderSyncLogType)

	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		logger.Errorf("【货源:%s】开启事务失败: %v", hid, err)
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	updated := 0
	for _, item := range matched {
		fields := make([]string, 0, len(item.Update))
		for field, value := range item.Update {
			// 空值不参与回写，避免上游缺字段时清空本地已有进度。
			if !pullOrderSyncUpdatableFields[field] || strings.TrimSpace(value) == "" {
				continue
			}
			fields = append(fields, field)
		}
		if len(fields) == 0 {
			continue
		}
		sort.Strings(fields)

		assignments := make([]string, 0, len(fields))
		args := make([]interface{}, 0, len(fields)+len(item.OIDs))
		for _, field := range fields {
			assignments = append(assignments, "`"+field+"` = ?")
			args = append(args, item.Update[field])
		}

		placeholders := make([]string, 0, len(item.OIDs))
		oidArgs := make([]interface{}, 0, len(item.OIDs))
		for _, oid := range item.OIDs {
			if strings.TrimSpace(oid) == "" {
				continue
			}
			placeholders = append(placeholders, "?")
			oidArgs = append(oidArgs, oid)
		}
		if len(placeholders) == 0 {
			continue
		}

		query := "UPDATE lc_study_order SET " + strings.Join(assignments, ", ") +
			" WHERE hid = ? AND oid IN (" + strings.Join(placeholders, ", ") + ")"
		// hid 必须进入 WHERE，防止跨货源 oid 误更新；参数顺序与 SQL 保持一致。
		args = append(args, hid)
		args = append(args, oidArgs...)

		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			logger.Errorf("【货源:%s】回写订单失败: %v", hid, err)
			return 0, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("read affected order count: %w", err)
		}
		if affected > 0 {
			updated += int(affected)
		}
	}

	if err := tx.Commit(); err != nil {
		logger.Errorf("【货源:%s】提交事务失败: %v", hid, err)
		return 0, err
	}
	committed = true

	// 回写后批量清理同步缓存；共用两秒超时，避免逐条等待导致调度长时间占锁。
	cacheKeys := make([]string, 0, len(matched))
	seenOIDs := make(map[string]struct{})
	for _, item := range matched {
		for _, oid := range item.OIDs {
			oid = strings.TrimSpace(oid)
			if _, seen := seenOIDs[oid]; oid == "" || seen {
				continue
			}
			seenOIDs[oid] = struct{}{}
			cacheKeys = append(cacheKeys, orderSyncCacheKey(oid))
		}
	}
	if len(cacheKeys) > 0 {
		if client, err := GetOrderSyncRedisClient(); err == nil && client != nil {
			cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			if err := client.Del(cacheCtx, cacheKeys...).Err(); err != nil {
				logger.Warnf("【货源:%s】订单已回写，但清理同步缓存失败: %v", hid, err)
			}
			cancel()
		}
	}
	return updated, nil
}
