package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"
	"time"

	json "github.com/json-iterator/go"
	"github.com/tidwall/gjson"
)

// =============================================================================
// 批量拉单同步 - 分页循环、行映射与本地订单匹配回写
// 详见 handler_pull_order_sync.go 顶部说明。
// =============================================================================

// pullOrderSyncParseRespMap 解析模板 resp_map_json 中本任务专用的映射配置。
func pullOrderSyncParseRespMap(respMapJSON *string) *pullOrderSyncRespMap {
	if respMapJSON == nil || strings.TrimSpace(*respMapJSON) == "" {
		return nil
	}
	var cfg pullOrderSyncRespMap
	if err := json.Unmarshal([]byte(*respMapJSON), &cfg); err != nil {
		return nil
	}
	return &cfg
}

// Invalid matching fields reject the entire configuration, never weaken a group.
func pullOrderSyncMatchGroups(cfg *pullOrderSyncRespMap) [][]string {
	if len(cfg.MatchKeys) > 0 {
		return cfg.MatchKeys
	}
	groups := [][]string{}
	for _, group := range [][]string{{"yid"}, {"user", "pass", "kcname"}} {
		usable := true
		for _, field := range group {
			if cfg.RowMap[field] == "" {
				usable = false
			}
		}
		if usable {
			groups = append(groups, group)
		}
	}
	return groups
}

func pullOrderSyncValidateRespMap(cfg *pullOrderSyncRespMap) error {
	if cfg == nil || len(cfg.RowMap) == 0 {
		return fmt.Errorf("必须配置 row_map 字段映射")
	}
	if strings.TrimSpace(cfg.SuccessPath) != "" && cfg.SuccessValue == nil {
		return fmt.Errorf("配置 success_path 时必须同时填写 success_value")
	}
	if cfg.PaginationMode == "" {
		cfg.PaginationMode = "offset"
	}
	switch cfg.PaginationMode {
	case "offset", "page", "cursor", "none":
	default:
		return fmt.Errorf("无效的分页模式")
	}
	if cfg.OffsetStart < 0 || cfg.OffsetStep < 0 || (cfg.PageStart != nil && *cfg.PageStart < 0) {
		return fmt.Errorf("分页起点和步长不能为负数")
	}
	if cfg.PaginationMode == "cursor" && strings.TrimSpace(cfg.NextCursorPath) == "" {
		return fmt.Errorf("游标分页必须配置 next_cursor_path")
	}
	updates := 0
	for field, path := range cfg.RowMap {
		if (!pullOrderSyncMatchableFields[field] && !pullOrderSyncUpdatableFields[field]) || strings.TrimSpace(path) == "" {
			return fmt.Errorf("无效的字段映射: %s", field)
		}
		if pullOrderSyncUpdatableFields[field] {
			updates++
		}
	}
	if updates == 0 {
		return fmt.Errorf("至少映射一个可回写字段")
	}
	groups := pullOrderSyncMatchGroups(cfg)
	if len(groups) == 0 {
		return fmt.Errorf("必须配置至少一组可用的匹配键")
	}
	for _, group := range groups {
		if len(group) == 0 {
			return fmt.Errorf("匹配键分组不能为空")
		}
		seen := map[string]bool{}
		for _, field := range group {
			if !pullOrderSyncMatchableFields[field] || seen[field] || cfg.RowMap[field] == "" {
				return fmt.Errorf("匹配字段无效、重复或未映射: %s", field)
			}
			seen[field] = true
		}
	}
	return nil
}

type pullOrderSyncRow struct {
	Match  map[string]string
	Update map[string]string
}

// Missing/null values are omitted, and original account/password whitespace is
// retained. Invalid list shapes fail the page instead of finishing the window.
func pullOrderSyncMapRows(respStr string, cfg *pullOrderSyncRespMap) ([]pullOrderSyncRow, int, error) {
	if !gjson.Valid(respStr) {
		return nil, 0, fmt.Errorf("上游响应不是有效 JSON")
	}
	root := gjson.Parse(respStr)
	arr := root
	if path := strings.TrimSpace(cfg.ArrayPath); path != "" {
		arr = root.Get(path)
	} else if !root.IsArray() {
		arr = root.Get("data")
	}
	if !arr.IsArray() {
		return nil, 0, fmt.Errorf("数组路径未指向有效数组")
	}
	items := arr.Array()
	rows := make([]pullOrderSyncRow, 0, len(items))
	usableRows := 0
	for _, item := range items {
		if !item.IsObject() {
			return nil, 0, fmt.Errorf("订单数组包含非对象元素")
		}
		row := pullOrderSyncRow{Match: map[string]string{}, Update: map[string]string{}}
		for field, path := range cfg.RowMap {
			result := item.Get(strings.TrimSpace(path))
			if !result.Exists() || result.Type == gjson.Null {
				continue
			}
			if result.IsObject() || result.IsArray() {
				return nil, 0, fmt.Errorf("映射字段 %s 不是标量", field)
			}
			value := result.String()
			if pullOrderSyncMatchableFields[field] {
				row.Match[field] = value
			}
			if pullOrderSyncUpdatableFields[field] {
				row.Update[field] = value
			}
		}
		if pullOrderSyncHasPayload(row) {
			for _, group := range pullOrderSyncMatchGroups(cfg) {
				if pullOrderSyncRowHasGroup(row, group) {
					usableRows++
					break
				}
			}
		}
		rows = append(rows, row)
	}
	if len(items) > 0 && usableRows == 0 {
		return nil, 0, fmt.Errorf("本页没有同时具备匹配键和回写值的订单，请检查字段映射")
	}
	return rows, len(items), nil
}

func pullOrderSyncFirstPage(cfg *pullOrderSyncRespMap) int64 {
	if cfg.PageStart != nil {
		return *cfg.PageStart
	}
	return 1
}

// Page/cursor advancement is independent of mapping/matching counts.
func pullOrderSyncNextState(raw string, cfg *pullOrderSyncRespMap, pageSize, rowCount int, state pullOrderSyncState) (pullOrderSyncState, bool, error) {
	more := rowCount >= pageSize
	explicitMore := strings.TrimSpace(cfg.HasMorePath) != ""
	if explicitMore {
		result := gjson.Get(raw, cfg.HasMorePath)
		if !result.Exists() || result.Type == gjson.Null {
			return state, false, fmt.Errorf("缺少 has_more 字段")
		}
		switch strings.ToLower(strings.TrimSpace(result.String())) {
		case "0", "false", "no", "":
			more = false
		case "1", "true", "yes":
			more = true
		default:
			return state, false, fmt.Errorf("has_more 必须为布尔值或 0/1")
		}
	}
	if cfg.PaginationMode == "none" {
		more = false
	}
	next := state
	if cfg.PaginationMode == "cursor" {
		cursor := gjson.Get(raw, cfg.NextCursorPath)
		if cursor.IsObject() || cursor.IsArray() {
			return state, false, fmt.Errorf("下一页游标不是标量")
		}
		next.Cursor = cursor.String()
		if !explicitMore {
			more = cursor.Exists() && cursor.Type != gjson.Null && next.Cursor != ""
		}
		if more && (next.Cursor == "" || next.Cursor == state.Cursor) {
			return state, false, fmt.Errorf("上游游标未推进")
		}
	} else if cfg.PaginationMode == "offset" || cfg.PaginationMode == "" {
		step := int64(rowCount)
		if cfg.OffsetStep > 0 {
			step = cfg.OffsetStep
		}
		next.Offset = state.Offset + step
		if cfg.NextOffsetPath != "" && more {
			value := gjson.Get(raw, cfg.NextOffsetPath)
			parsed, err := strconv.ParseInt(value.String(), 10, 64)
			if err != nil || parsed < 0 {
				return state, false, fmt.Errorf("下一页偏移量无效")
			}
			next.Offset = parsed
		}
		if more && next.Offset <= state.Offset {
			return state, false, fmt.Errorf("上游偏移量未推进")
		}
	}
	if more {
		if rowCount == 0 {
			return state, false, fmt.Errorf("上游返回空页但声明还有下一页")
		}
		next.Page = state.Page + 1
		if next.Page <= state.Page {
			return state, false, fmt.Errorf("页码超出范围")
		}
		return next, false, nil
	}
	next.Timestamp, next.EndTimestamp = state.EndTimestamp, 0
	next.Offset, next.Page, next.Cursor = 0, 0, ""
	next.BackfillDone = true
	return next, true, nil
}

// -------------------- 单货源分页拉取 --------------------

// pullOrderSyncForHuoyuan 按水位分页拉取单个货源的订单变更并回写本地。
func pullOrderSyncForHuoyuan(ctx context.Context, hid string, cfg pullOrderSyncConfig, state pullOrderSyncState) {
	logger := SyncLog.With("task_type", pullOrderSyncLogType)
	huoyuanRow, err := GetHuoyuanByHidCached(ctx, hid)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		logger.Errorf("【货源:%s】货源配置异常或已禁用", hid)
		return
	}
	tpl, err := GetTemplateCached(hid, pullOrderSyncTplAction)
	if err != nil || tpl == nil {
		logger.Errorf("【货源:%s】没有可用的批量查单模板", hid)
		return
	}
	respMap := pullOrderSyncParseRespMap(tpl.RespMapJSON)
	if err := pullOrderSyncValidateRespMap(respMap); err != nil {
		logger.Errorf("【货源:%s】模板配置错误: %v", hid, err)
		return
	}
	// If pagination settings change while a window is unfinished, replay that
	// window from its start instead of applying a cursor from another protocol.
	signature, _ := json.Marshal([]interface{}{tpl.Path, tpl.Method, tpl.Encode, tpl.ParamsJSON, tpl.RespMapJSON, cfg.PageSize, cfg.TimeUnit})
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(signature))
	if state.EndTimestamp == 0 {
		state.EndTimestamp = time.Now().Unix()
		if state.BackfillDone {
			state.Timestamp -= int64(cfg.OverlapSeconds)
		} else {
			state.Timestamp, err = pullOrderSyncBackfillStart(ctx, hid, cfg, state.EndTimestamp)
			if err != nil {
				logger.Errorf("【货源:%s】读取首次回补起点失败: %v", hid, err)
				return
			}
		}
		if state.Timestamp < 0 {
			state.Timestamp = 0
		}
		state.Offset, state.Page, state.Cursor = respMap.OffsetStart, pullOrderSyncFirstPage(respMap), respMap.InitialCursor
	} else if state.Fingerprint != fingerprint {
		state.Offset, state.Page, state.Cursor = respMap.OffsetStart, pullOrderSyncFirstPage(respMap), respMap.InitialCursor
	}
	if state.Timestamp > state.EndTimestamp {
		logger.Warnf("【货源:%s】起始水位晚于当前时间，本次跳过", hid)
		return
	}
	state.Fingerprint = fingerprint
	if err := pullOrderSyncSaveState(hid, state); err != nil {
		logger.Errorf("【货源:%s】无法保存拉取窗口: %v", hid, err)
		return
	}
	_, _, err = pullOrderSyncRunPages(ctx, hid, cfg, respMap, state,
		func(ctx context.Context, position pullOrderSyncState) (string, error) {
			return pullOrderSyncFetchPage(ctx, tpl, huoyuanRow, hid, cfg, position)
		},
		func(ctx context.Context, rows []pullOrderSyncRow) (int, error) {
			return pullOrderSyncApplyRows(ctx, hid, rows, pullOrderSyncMatchGroups(respMap))
		},
		func(position pullOrderSyncState) error { return pullOrderSyncSaveState(hid, position) })
	if err != nil {
		logger.Errorf("【货源:%s】同步中断，保留未完成页下次重试: %v", hid, err)
	}
}

// The checkpoint is written only after the entire page commits successfully.
func pullOrderSyncRunPages(ctx context.Context, hid string, cfg pullOrderSyncConfig, respMap *pullOrderSyncRespMap, state pullOrderSyncState,
	fetch func(context.Context, pullOrderSyncState) (string, error), apply func(context.Context, []pullOrderSyncRow) (int, error), save func(pullOrderSyncState) error) (pullOrderSyncState, bool, error) {
	logger := SyncLog.With("task_type", pullOrderSyncLogType)
	totalRows, totalUpdated := 0, 0
	for page := 0; page < cfg.MaxPagesPerRun; page++ {
		if err := ctx.Err(); err != nil {
			return state, false, err
		}
		raw, err := fetch(ctx, state)
		if err != nil {
			return state, false, err
		}
		rows, count, err := pullOrderSyncMapRows(raw, respMap)
		if err != nil {
			return state, false, err
		}
		next, done, err := pullOrderSyncNextState(raw, respMap, cfg.PageSize, count, state)
		if err != nil {
			return state, false, err
		}
		updated, err := apply(ctx, rows)
		if err != nil {
			return state, false, err
		}
		if err := save(next); err != nil {
			return state, false, fmt.Errorf("保存水位失败: %w", err)
		}
		totalRows, totalUpdated = totalRows+count, totalUpdated+updated
		logger.Infof("【货源:%s】第%d页拉取%d条，更新%d条，offset=%d", hid, state.Page, count, updated, state.Offset)
		state = next
		if done {
			logger.Infof("【货源:%s】窗口同步完成，拉取%d条，更新%d条", hid, totalRows, totalUpdated)
			return state, true, nil
		}
	}
	logger.Infof("【货源:%s】达到单次分页上限，拉取%d条，更新%d条，下次继续", hid, totalRows, totalUpdated)
	return state, false, nil
}

// pullOrderSyncBackfillStart 首次运行时的回拉起点：本地最早订单时间，没有则按配置天数兜底。
func pullOrderSyncBackfillStart(ctx context.Context, hid string, cfg pullOrderSyncConfig, syncStart int64) (int64, error) {
	if cfg.InitialTimestamp > 0 {
		return cfg.InitialTimestamp, nil
	}
	fallback := syncStart - int64(cfg.FirstBackfillDays)*86400

	var earliest string
	err := db.GetContext(ctx, &earliest,
		"SELECT COALESCE(MIN(addtime), '') FROM lc_study_order WHERE hid = ? AND addtime IS NOT NULL",
		hid)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(earliest) == "" {
		return fallback, nil
	}

	parsed, err := time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(earliest), time.Local)
	if err != nil {
		return 0, fmt.Errorf("最早订单时间无效: %w", err)
	}
	start := parsed.Unix() - int64(cfg.OverlapSeconds)
	if start <= 0 {
		return 0, nil
	}
	return start, nil
}

// pullOrderSyncFetchPage 调用一次上游批量查单接口，返回原始响应。
// 分页参数通过 ContextBundle.Input 暴露，模板里用 @Input.offset 等占位符引用。
func pullOrderSyncFetchPage(parent context.Context, tpl *ApiTemplate, source *HuoyuanRow, hid string, cfg pullOrderSyncConfig, state pullOrderSyncState) (string, error) {
	if tpl.Path == nil || tpl.Method == nil || tpl.Encode == nil {
		return "", fmt.Errorf("模板缺少请求地址、方法或编码")
	}
	start, end := state.Timestamp, state.EndTimestamp
	if cfg.TimeUnit == "milliseconds" {
		start, end = start*1000, end*1000
	}
	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{"hid": hid, "url": source.URL, "user": source.User, "pass": source.Pass, "pt": source.Pt, "name": source.Name},
		Input:   map[string]interface{}{"offset": strconv.FormatInt(state.Offset, 10), "page": strconv.FormatInt(state.Page, 10), "cursor": state.Cursor, "timestamp": strconv.FormatInt(start, 10), "end_timestamp": strconv.FormatInt(end, 10), "limit": strconv.Itoa(cfg.PageSize)},
	}
	timeout := 30 * time.Second
	if tpl.TimeoutMs != nil && *tpl.TimeoutMs > 0 {
		timeout = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	attempts := 1
	if tpl.Retry != nil && *tpl.Retry > 0 {
		attempts = *tpl.Retry + 1
		if attempts > 4 {
			attempts = 4
		}
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if err := parent.Err(); err != nil {
			return "", err
		}
		if attempt > 0 {
			timer := time.NewTimer(time.Duration(attempt) * 300 * time.Millisecond)
			select {
			case <-parent.Done():
				timer.Stop()
				return "", parent.Err()
			case <-timer.C:
			}
		}
		ctx, cancel := context.WithTimeout(parent, timeout)
		ctx, finish := withUpstreamDiagnostics(ctx)
		result, err := ExecTemplate(ctx, tpl, source.URL, cb)
		finish()
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		raw, _ := result["raw"].(string)
		success, _ := result["success"].(bool)
		status, _ := result["status_code"].(int)
		if status < 200 || status >= 300 || !success || !gjson.Valid(raw) {
			lastErr = fmt.Errorf("上游 HTTP %d 或成功条件/JSON 校验失败", status)
			continue
		}
		return raw, nil
	}
	return "", fmt.Errorf("第%d页请求失败（尝试%d次）: %w", state.Page, attempts, lastErr)
}
