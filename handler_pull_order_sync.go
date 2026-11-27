package main

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	json "github.com/json-iterator/go"
)

// =============================================================================
// 批量拉单同步调度器（对接上游「批量查单」接口，一次拉回多条订单进度回写本地）
//
// 与 order_sync 的区别：order_sync 从本地订单出发逐单查询；本任务从上游出发，
// 按时间水位分页拉取上游变更列表，再反查本地订单匹配回写，对应 PHP 侧常见的
// 「批量同步」脚本（plchadan / pljd 一类接口）。
//
// 配置来源：
//   - 请求与字段映射：lc_study_wk_api_tpl，action = 'query_order_batch'，按 hid 各一份
//   - 频率与开关：lc_study_sync_task，task_key = 'pull_order_sync'
//   - 分页水位：同一行 config_json 的保留键 _state，按 hid 分别记录
//
// 货源仍只填写 url / user / pass 三项，分页参数由模板用 @Input.* 占位符声明。
// =============================================================================

const (
	pullOrderSyncTaskKey   = "pull_order_sync"
	pullOrderSyncLogType   = "pull_order_sync"
	pullOrderSyncTplAction = "query_order_batch"

	// 反查本地订单时每批携带的行数，避免单条 SQL 过长。
	pullOrderSyncMatchChunk = 200
)

// pullOrderSyncConfig 任务级配置，存放于 config_json（不含运行时水位）。
type pullOrderSyncConfig struct {
	PageSize          int    `json:"page_size"`
	MaxPagesPerRun    int    `json:"max_pages_per_run"`
	MaxRunSeconds     int    `json:"max_run_seconds"`
	OverlapSeconds    int    `json:"overlap_seconds"`
	FirstBackfillDays int    `json:"first_backfill_days"`
	Hids              string `json:"hids"`
	InitialTimestamp  int64  `json:"initial_timestamp"`
	TimeUnit          string `json:"time_unit"`
}

// pullOrderSyncState 单个货源的分页水位，存放于 config_json 的 _state[hid]。
type pullOrderSyncState struct {
	Timestamp    int64  `json:"timestamp"`
	Offset       int64  `json:"offset"`
	Page         int64  `json:"page"`
	Cursor       string `json:"cursor"`
	Fingerprint  string `json:"fingerprint"`
	EndTimestamp int64  `json:"end_timestamp"`
	BackfillDone bool   `json:"backfill_done"`
	UpdatedAt    int64  `json:"updated_at"`
}

// pullOrderSyncRespMap 解析模板 resp_map_json 中本任务专用的映射配置。
// 与共享的 RespMapConfig 分开解析，避免影响既有单订单查询链路。
//
// 字段含义：
//   - array_path：上游列表在响应中的 gjson 路径，留空时自动尝试根数组或 data
//   - next_offset_path / has_more_path：上游自带的翻页游标，留空则按返回条数推进
//   - row_map：本地订单字段 -> 上游行内 gjson 路径
//   - match_keys：有序匹配策略，前一组没命中的行才交给后一组
type pullOrderSyncRespMap struct {
	SuccessPath  string      `json:"success_path"`
	SuccessValue interface{} `json:"success_value"`

	ArrayPath      string `json:"array_path"`
	NextOffsetPath string `json:"next_offset_path"`
	HasMorePath    string `json:"has_more_path"`
	PaginationMode string `json:"pagination_mode"`
	NextCursorPath string `json:"next_cursor_path"`
	OffsetStart    int64  `json:"offset_start"`
	OffsetStep     int64  `json:"offset_step"`
	PageStart      *int64 `json:"page_start"`
	InitialCursor  string `json:"initial_cursor"`

	RowMap    map[string]string `json:"row_map"`
	MatchKeys [][]string        `json:"match_keys"`
}

// pullOrderSyncUpdatableFields 允许回写的本地订单列白名单。
var pullOrderSyncUpdatableFields = map[string]bool{
	"yid":           true,
	"status":        true,
	"remarks":       true,
	"process":       true,
	"examStartTime": true,
	"examEndTime":   true,
}

// pullOrderSyncMatchableFields 允许参与本地订单反查的列白名单。
// 用户可控的列名必须走白名单，不能仅靠值占位符绑定。
var pullOrderSyncMatchableFields = map[string]bool{
	"yid":    true,
	"user":   true,
	"pass":   true,
	"kcname": true,
	"noun":   true,
	"kcid":   true,
	"school": true,
	"ptname": true,
}

var pullOrderSyncScheduler *DBTaskScheduler
var pullOrderSyncContext = context.Background()
var pullOrderSyncCancel context.CancelFunc

// StartPullOrderSyncScheduler 启动批量拉单同步调度器
func StartPullOrderSyncScheduler() {
	pullOrderSyncContext, pullOrderSyncCancel = context.WithCancel(context.Background())
	pullOrderSyncScheduler = NewDBTaskScheduler(pullOrderSyncTaskKey, "批量拉单同步", time.Minute, pullOrderSyncRun)
	pullOrderSyncScheduler.Start()
}

// StopPullOrderSyncScheduler 停止批量拉单同步调度器
func StopPullOrderSyncScheduler() {
	if pullOrderSyncCancel != nil {
		pullOrderSyncCancel()
	}
	if pullOrderSyncScheduler != nil {
		pullOrderSyncScheduler.Stop()
	}
}

// -------------------- 配置与水位读写 --------------------

// pullOrderSyncNormalizeConfig 补齐缺省值并夹紧到安全范围。
func pullOrderSyncNormalizeConfig(cfg *pullOrderSyncConfig) {
	if cfg.InitialTimestamp < 0 || cfg.InitialTimestamp > 4102444800 {
		cfg.InitialTimestamp = 0
	}
	if cfg.TimeUnit != "milliseconds" {
		cfg.TimeUnit = "seconds"
	}
	if cfg.PageSize <= 0 {
		cfg.PageSize = 500
	}
	if cfg.PageSize > 2000 {
		cfg.PageSize = 2000
	}
	if cfg.MaxPagesPerRun <= 0 {
		cfg.MaxPagesPerRun = 4
	}
	if cfg.MaxPagesPerRun > 200 {
		cfg.MaxPagesPerRun = 200
	}
	if cfg.MaxRunSeconds <= 0 {
		cfg.MaxRunSeconds = 45
	}
	if cfg.MaxRunSeconds > 900 {
		cfg.MaxRunSeconds = 900
	}
	if cfg.OverlapSeconds < 0 {
		cfg.OverlapSeconds = 0
	}
	if cfg.OverlapSeconds > 86400 {
		cfg.OverlapSeconds = 86400
	}
	if cfg.FirstBackfillDays <= 0 {
		cfg.FirstBackfillDays = 180
	}
	if cfg.FirstBackfillDays > 3650 {
		cfg.FirstBackfillDays = 3650
	}
}

// pullOrderSyncLoadConfig 读取任务配置与全部货源水位。
func pullOrderSyncLoadConfig() (pullOrderSyncConfig, map[string]pullOrderSyncState, error) {
	cfg := pullOrderSyncConfig{OverlapSeconds: 300}
	states := map[string]pullOrderSyncState{}

	var raw string
	err := db.Get(&raw,
		"SELECT COALESCE(config_json, '') FROM lc_study_sync_task WHERE interface_id = 0 AND task_key = ? ORDER BY id ASC LIMIT 1",
		pullOrderSyncTaskKey)
	if err != nil {
		return cfg, states, err
	}

	raw = strings.TrimSpace(raw)
	if raw != "" && raw != "{}" && raw != "null" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return cfg, states, fmt.Errorf("invalid pull sync config: %w", err)
		}

		var holder struct {
			State map[string]pullOrderSyncState `json:"_state"`
		}
		if err := json.Unmarshal([]byte(raw), &holder); err != nil {
			return cfg, states, fmt.Errorf("invalid pull sync state: %w", err)
		}
		if holder.State != nil {
			states = holder.State
		}
	}

	pullOrderSyncNormalizeConfig(&cfg)
	return cfg, states, nil
}

// pullOrderSyncMutateConfig serializes state/config writes using a row lock.
// Both the cron form and worker use this lock so neither overwrites the other.
func pullOrderSyncMutateConfig(ctx context.Context, mutate func(map[string]interface{}) error) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var row struct {
		ID         int64  `db:"id"`
		ConfigJSON string `db:"config_json"`
	}
	if err := tx.GetContext(ctx, &row, "SELECT id, COALESCE(config_json, '') AS config_json FROM lc_study_sync_task WHERE interface_id = 0 AND task_key = ? ORDER BY id ASC LIMIT 1 FOR UPDATE", pullOrderSyncTaskKey); err != nil {
		return err
	}
	values, err := pullOrderSyncConfigObject(row.ConfigJSON)
	if err != nil {
		return err
	}
	if err := mutate(values); err != nil {
		return err
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE lc_study_sync_task SET config_json = ? WHERE id = ?", string(encoded), row.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func pullOrderSyncConfigObject(raw string) (map[string]interface{}, error) {
	values := map[string]interface{}{}
	if strings.TrimSpace(raw) != "" && strings.TrimSpace(raw) != "null" {
		if err := json.Unmarshal([]byte(raw), &values); err != nil {
			return nil, err
		}
	}
	if values == nil {
		values = map[string]interface{}{}
	}
	return values, nil
}

// A successful page is checkpointed before requesting the next one. A failed
// checkpoint aborts the run; the already committed page can safely be replayed.
func pullOrderSyncSaveState(hid string, state pullOrderSyncState) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return pullOrderSyncMutateConfig(ctx, func(values map[string]interface{}) error {
		states := map[string]pullOrderSyncState{}
		if existing, ok := values["_state"]; ok {
			encoded, err := json.Marshal(existing)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(encoded, &states); err != nil {
				return err
			}
		}
		if states == nil {
			states = map[string]pullOrderSyncState{}
		}
		state.UpdatedAt = time.Now().Unix()
		states[hid] = state
		values["_state"] = states
		return nil
	})
}

// -------------------- 调度入口 --------------------

func pullOrderSyncRun(taskID int64) {
	logger := SyncLog.With("task_type", pullOrderSyncLogType)
	// Read the checkpoint after taking the distributed lock, otherwise a waiting
	// instance could resume an older snapshot after the previous run completes.
	lockCtx, lockCancel := context.WithTimeout(pullOrderSyncContext, 5*time.Second)
	release, locked := acquireRedisLock(lockCtx, "cron:pull_order_sync", 16*time.Minute)
	lockCancel()
	if !locked {
		logger.Warnf("批量拉单锁不可用或已有实例执行，本次跳过")
		return
	}
	defer release()
	cfg, states, err := pullOrderSyncLoadConfig()
	if err != nil {
		logger.Errorf("读取任务配置失败: %v", err)
		return
	}
	hids, err := pullOrderSyncTargetHids(cfg)
	if err != nil {
		logger.Errorf("读取货源列表失败: %v", err)
		return
	}
	if len(hids) == 0 {
		logger.Warnf("没有配置 %s 模板的启用货源，本次跳过", pullOrderSyncTplAction)
		return
	}
	// Older checkpoints go first so a slow first source cannot starve others.
	sort.SliceStable(hids, func(i, j int) bool { return states[hids[i]].UpdatedAt < states[hids[j]].UpdatedAt })
	ctx, cancel := context.WithTimeout(pullOrderSyncContext, time.Duration(cfg.MaxRunSeconds)*time.Second)
	defer cancel()
	for _, hid := range hids {
		if ctx.Err() != nil {
			logger.Warnf("本次运行已到时间上限或服务停止，剩余货源下次继续")
			return
		}
		pullOrderSyncForHuoyuan(ctx, hid, cfg, states[hid])
	}
}

// pullOrderSyncTargetHids 返回本次要拉取的货源：配置了启用模板且货源本身启用。
func pullOrderSyncTargetHids(cfg pullOrderSyncConfig) ([]string, error) {
	var where strings.Builder
	where.WriteString("h.status = 1 AND h.url <> ''")
	args := []interface{}{pullOrderSyncTplAction}

	if allow := pullOrderSyncParseHids(cfg.Hids); len(allow) > 0 {
		placeholders := make([]string, 0, len(allow))
		for _, hid := range allow {
			placeholders = append(placeholders, "?")
			args = append(args, hid)
		}
		where.WriteString(" AND h.hid IN (" + strings.Join(placeholders, ", ") + ")")
	}

	query := `
		SELECT DISTINCT h.hid
		FROM lc_study_huoyuan h
		JOIN lc_study_wk_api_tpl t ON t.hid = h.hid AND t.action = ? AND t.enabled = 1
		WHERE ` + where.String() + `
		ORDER BY h.hid ASC`

	var hids []string
	if err := db.Select(&hids, query, args...); err != nil {
		return nil, err
	}
	return hids, nil
}

// pullOrderSyncParseHids 解析用户填写的货源白名单，支持中英文逗号与空白分隔。
func pullOrderSyncParseHids(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ' ' || r == '\n' || r == '\t' || r == '\r'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// pullOrderSyncPublicConfigJSON 返回给前端的配置，剥掉内部水位键 _state。
// 水位属于运行时状态，不参与表单编辑。
func pullOrderSyncPublicConfigJSON(raw string) json.RawMessage {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return json.RawMessage("{}")
	}

	values := map[string]interface{}{}
	if err := json.Unmarshal([]byte(trimmed), &values); err != nil {
		return json.RawMessage("{}")
	}
	delete(values, "_state")

	encoded, err := json.Marshal(values)
	if err != nil {
		return json.RawMessage("{}")
	}
	return json.RawMessage(encoded)
}

// pullOrderSyncMergedSaveConfig 把表单配置写进 map，同时保留原有的 _state 水位。
// 若不保留，管理员每次保存频率都会丢失分页进度并触发一次全量回补。
func pullOrderSyncMergedSaveConfig(cfg *pullOrderSyncConfig, merged map[string]interface{}) {
	pullOrderSyncNormalizeConfig(cfg)

	merged["page_size"] = cfg.PageSize
	merged["max_pages_per_run"] = cfg.MaxPagesPerRun
	merged["max_run_seconds"] = cfg.MaxRunSeconds
	merged["overlap_seconds"] = cfg.OverlapSeconds
	merged["first_backfill_days"] = cfg.FirstBackfillDays
	merged["hids"] = strings.TrimSpace(cfg.Hids)

	merged["initial_timestamp"] = cfg.InitialTimestamp
	merged["time_unit"] = cfg.TimeUnit
}

// The public config is merged while holding the same row lock used to save
// checkpoints. No stale _state is read into the form's config JSON.
func pullOrderSyncPersistConfig(ctx context.Context, payload saveCronTaskPayload, cronExpression, configJSON string, hasNewConfig bool) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var row struct {
		ID         int64  `db:"id"`
		ConfigJSON string `db:"config_json"`
	}
	err = tx.GetContext(ctx, &row, "SELECT id, COALESCE(config_json, '') AS config_json FROM lc_study_sync_task WHERE interface_id = 0 AND task_key = ? ORDER BY id ASC LIMIT 1 FOR UPDATE", pullOrderSyncTaskKey)
	if err == sql.ErrNoRows {
		if _, err := tx.ExecContext(ctx, "INSERT INTO lc_study_sync_task (interface_id, task_key, is_enabled, cron_expression, config_json) VALUES (0, ?, ?, ?, ?)", payload.TaskKey, payload.IsEnabled, cronExpression, configJSON); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	assignments := []string{"is_enabled = ?"}
	args := []interface{}{payload.IsEnabled}
	if payload.CronExpression != nil {
		assignments = append(assignments, "cron_expression = ?")
		args = append(args, cronExpression)
	}
	if hasNewConfig {
		values, err := pullOrderSyncConfigObject(row.ConfigJSON)
		if err != nil {
			return err
		}
		incoming, err := pullOrderSyncConfigObject(configJSON)
		if err != nil {
			return err
		}
		for key, value := range incoming {
			if key != "_state" {
				values[key] = value
			}
		}
		encoded, err := json.Marshal(values)
		if err != nil {
			return err
		}
		assignments = append(assignments, "config_json = ?")
		args = append(args, string(encoded))
	}
	args = append(args, row.ID)
	if _, err := tx.ExecContext(ctx, "UPDATE lc_study_sync_task SET "+strings.Join(assignments, ", ")+" WHERE id = ?", args...); err != nil {
		return err
	}
	return tx.Commit()
}

// pullOrderSyncResetState 清空全部货源水位，下次运行重新按回补起点拉取。
func pullOrderSyncResetState() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return pullOrderSyncMutateConfig(ctx, func(values map[string]interface{}) error {
		delete(values, "_state")
		return nil
	})
}
