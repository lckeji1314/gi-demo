package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	json "github.com/json-iterator/go"
)

// ================================
// 系统内置定时任务定义（不可删除）
// ================================

type cronTaskDef struct {
	TaskKey     string `json:"task_key"`
	TaskName    string `json:"task_name"`
	Description string `json:"description"`
	Manual      bool   `json:"manual"`
}

var systemCronTasks = []cronTaskDef{
	{TaskKey: "juzi_sync", TaskName: "橘子运动同步", Description: "核对橘子待确认订单、续费和退款，更新运动进度，默认每5分钟执行"},
	{TaskKey: "pojie_sync", TaskName: "破界运动同步", Description: "核对破界待确认订单、同步跑步进度和退款，默认每5分钟执行"},
	{TaskKey: "xingtu_sync", TaskName: "星途运动同步", Description: "核对星途待确认订单并同步跑步进度，默认每10分钟执行"},
	{TaskKey: "order_submit", TaskName: "订单下单", Description: "自动处理待提交订单的定时任务"},
	{TaskKey: "order_sync", TaskName: "订单同步", Description: "同步订单进度的任务(秒级执行，时间随便配置)"},
	{TaskKey: "pull_order_sync", TaskName: "批量拉单同步", Description: "从上游批量查单接口分页拉取订单进度并回写本地，建议1-5分钟一次"},
	{TaskKey: "batch_rewrite", TaskName: "批量补刷", Description: "通过订单页面手动提交的批量补刷任务", Manual: true},
	{TaskKey: "batch_sync", TaskName: "批量同步", Description: "通过订单页面手动提交的批量同步任务", Manual: true},
	{TaskKey: "workorder_sync", TaskName: "工单同步", Description: "同步工单进度的定时任务"},
	{TaskKey: "order_refund", TaskName: "订单退款", Description: "处理已退款的的订单的定时任务"},
	{TaskKey: "clear_zero_agent", TaskName: "定时清除0充代理", Description: "清理0充值的代理账号"},
	{TaskKey: "leidian_sports", TaskName: "雷电运动同步", Description: "同步雷电运动进度的定时任务"},
	{TaskKey: "jingyu_sports", TaskName: "鲸鱼运动同步", Description: "同步鲸鱼运动进度的定时任务"},
	{TaskKey: "shandian_sync", TaskName: "闪电同步", Description: "同步闪电平台订单的定时任务"},
	{TaskKey: "pledge_price_sync", TaskName: "质押同步", Description: "同步质押用户价格和上新"},
	{TaskKey: "pledge_expire_return", TaskName: "密价到期检查", Description: "到期前复核资格，满足条件自动延期，否则立即终止"},
	{TaskKey: "cop_sxdk_sync", TaskName: "实习打卡同步", Description: "同步泰山源台实习打卡订单状态的定时任务（官方建议 2-5 分钟一次）"},
	{TaskKey: "killer_ydsj_sync", TaskName: "杀手订单号同步", Description: "为已提交但缺少上游订单号的杀手运动订单补齐订单标识"},
	{TaskKey: "killer_status_sync", TaskName: "杀手状态同步", Description: "同步杀手运动订单状态并执行完成结算或退款"},
	{TaskKey: "killer_refund_sync", TaskName: "杀手退款核对", Description: "核对杀手运动退款回执并完成余额入账"},
}

// ensureKillerSyncTaskConfigs creates the three scheduler rows that back the
// killer workers. The workers historically ran unconditionally; enabling the
// rows on first install preserves that behavior while making them manageable
// from the cron task page.
func ensureKillerSyncTaskConfigs(ctx context.Context) error {
	defaults := []struct {
		key  string
		cron string
	}{
		{key: "killer_ydsj_sync", cron: "*/30 * * * * *"},
		{key: "killer_status_sync", cron: "0 */10 * * * *"},
		{key: "killer_refund_sync", cron: "0 */3 * * * *"},
	}
	for _, item := range defaults {
		var taskID int64
		err := db.GetContext(ctx, &taskID, "SELECT id FROM lc_study_sync_task WHERE interface_id = 0 AND task_key = ? ORDER BY id ASC LIMIT 1", item.key)
		if err == nil {
			continue
		}
		if err != sql.ErrNoRows {
			return fmt.Errorf("check killer task %s: %w", item.key, err)
		}
		if _, err := db.ExecContext(ctx, `
			INSERT INTO lc_study_sync_task (interface_id, task_key, is_enabled, cron_expression, config_json)
			VALUES (0, ?, 1, ?, '{}')`, item.key, item.cron); err != nil {
			return fmt.Errorf("create killer task %s: %w", item.key, err)
		}
	}
	// Remove duplicate rows left by older installations when the table did not
	// yet have a task_key uniqueness constraint; keep the oldest configuration.
	for _, item := range defaults {
		if _, err := db.ExecContext(ctx, `
			DELETE t1 FROM lc_study_sync_task t1
			JOIN lc_study_sync_task t2
			  ON t1.interface_id = 0 AND t2.interface_id = 0
			 AND t1.task_key = t2.task_key AND t1.id > t2.id
			WHERE t1.task_key = ?`, item.key); err != nil {
			return fmt.Errorf("deduplicate killer task %s: %w", item.key, err)
		}
	}
	return nil
}

// ================================
// 现有商品同步任务 Handler（不变）
// ================================

type syncTaskRow struct {
	ID             int64   `db:"id"`
	InterfaceID    int64   `db:"interface_id"`
	InterfaceName  *string `db:"interface_name"` // LEFT JOIN 可能返回 NULL，改用指针
	ConfigJSON     string  `db:"config_json"`
	IsEnabled      bool    `db:"is_enabled"`
	CronExpression string  `db:"cron_expression"`
	LastRunTime    *string `db:"last_run_time"`
}

func GetSyncTaskListHandler(w http.ResponseWriter, r *http.Request) {
	query := `
		SELECT t.id, t.interface_id, t.config_json, t.is_enabled, t.cron_expression, t.last_run_time, h.name as interface_name
		FROM lc_study_sync_task t
		LEFT JOIN lc_study_wk_api_tpl tpl ON t.interface_id = tpl.id
		LEFT JOIN lc_study_huoyuan h ON tpl.hid = h.hid
		WHERE t.interface_id > 0
		ORDER BY t.id DESC
	`
	var tasks []syncTaskRow
	if err := db.Select(&tasks, query); err != nil {
		sendError(w, "查询配置列表失败，请稍后重试", 500)
		return
	}

	results := make([]map[string]interface{}, 0, len(tasks))
	for _, task := range tasks {
		configObj := json.RawMessage(task.ConfigJSON)
		if len(configObj) == 0 {
			configObj = json.RawMessage("{}")
		}
		results = append(results, map[string]interface{}{
			"id":              task.ID,
			"interface_id":    task.InterfaceID,
			"interface_name":  interfaceNameVal(task.InterfaceName),
			"is_enabled":      task.IsEnabled,
			"cron_expression": task.CronExpression,
			"last_run_time":   task.LastRunTime,
			"config":          configObj,
		})
	}
	sendSuccess(w, results, "获取成功")
}

type saveSyncTaskPayload struct {
	ID             int64           `json:"id"`
	InterfaceID    int64           `json:"interface_id" validate:"required,gt=0"`
	IsEnabled      bool            `json:"is_enabled"`
	CronExpression string          `json:"cron_expression"`
	Config         json.RawMessage `json:"config" validate:"required"`
}

func SaveSyncTaskHandler(w http.ResponseWriter, r *http.Request) {
	var payload saveSyncTaskPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&payload); err != nil {
		sendError(w, "请选择关联接口", 400)
		return
	}

	configStr := string(payload.Config)
	if configStr == "" || configStr == "null" {
		configStr = "{}"
	}

	query := `
		INSERT INTO lc_study_sync_task (interface_id, config_json, is_enabled, cron_expression)
		VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE config_json = VALUES(config_json), is_enabled = VALUES(is_enabled), cron_expression = VALUES(cron_expression)
	`
	_, err := db.Exec(query, payload.InterfaceID, configStr, payload.IsEnabled, payload.CronExpression)
	if err != nil {
		log.Println("保存同步任务失败：", err)
		sendError(w, "保存配置失败，请稍后重试", 500)
		return
	}

	sendSuccess(w, nil, "保存成功")
}

type deleteSyncTaskPayload struct {
	ID int64 `json:"id" validate:"required,gt=0"`
}

func DeleteSyncTaskHandler(w http.ResponseWriter, r *http.Request) {
	var payload deleteSyncTaskPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	_, err := db.Exec("DELETE FROM lc_study_sync_task WHERE id = ? AND interface_id > 0", payload.ID)
	if err != nil {
		sendError(w, "删除失败，请稍后重试", 500)
		return
	}

	sendSuccess(w, nil, "删除成功")
}

// ================================
// 定时任务 Handler（复用 lc_study_sync_task）
// interface_id = 0 表示纯定时任务，不关联货源接口
// ================================

type cronTaskRow struct {
	ID             int64   `db:"id"`
	TaskKey        string  `db:"task_key"`
	IsEnabled      bool    `db:"is_enabled"`
	CronExpression string  `db:"cron_expression"`
	LastRunTime    *string `db:"last_run_time"`
	ConfigJSON     string  `db:"config_json"`
}

type saveCronTaskPayload struct {
	TaskKey   string `json:"task_key" validate:"required"`
	IsEnabled bool   `json:"is_enabled"`
	// 用指针区分“前端没传 cron_expression”和“前端传了空字符串”。
	// 开关切换只传 is_enabled 时，不应清空原 cron_expression。
	CronExpression *string `json:"cron_expression"`
	// 为 nil 时表示本次只更新开关/cron，不覆盖原 config_json。
	DockConfig      *dockConfig          `json:"dock_config"`
	OrderSyncConfig *orderSyncConfig     `json:"order_sync_config"`
	PullSyncConfig  *pullOrderSyncConfig `json:"pull_order_sync_config"`
}

type dockConfig struct {
	DockBatchSize   int `json:"dock_batch_size"`
	DockConcurrency int `json:"dock_concurrency"`
	DockIntervalSec int `json:"dock_interval_sec"`
}

type orderSyncConfig struct {
	SyncConcurrency int `json:"sync_concurrency"`
	// 进行中订单的最小轮询间隔（秒）。调大 = 上游压力更小、进度刷新更慢。
	ActiveCooldownSec int `json:"active_cooldown_sec"`
	// 单次上游查询超时（秒）。模板里配了 TimeoutMs 时以模板为准。
	RequestTimeoutSec        int      `json:"request_timeout_sec"`
	ExcludedHIDs             []string `json:"excluded_hids"`
	MaxAgeDays               int      `json:"max_age_days"`
	ExcludedResponseKeywords []string `json:"excluded_response_keywords"`
	FinalStatusKeywords      []string `json:"final_status_keywords"`
	HourlyStatusKeywords     []string `json:"hourly_status_keywords"`
}

// GetCronTaskListHandler 获取定时任务配置列表
// 查询 interface_id = 0 的行，与系统内置定义合并返回
func GetCronTaskListHandler(w http.ResponseWriter, r *http.Request) {
	var rows []cronTaskRow
	if err := db.Select(&rows,
		"SELECT id, task_key, is_enabled, cron_expression, last_run_time, COALESCE(config_json, '') as config_json FROM lc_study_sync_task WHERE interface_id = 0 AND task_key != '' ORDER BY id ASC",
	); err != nil {
		sendError(w, "查询失败，请稍后重试", 500)
		return
	}

	savedMap := make(map[string]cronTaskRow, len(rows))
	for _, row := range rows {
		if _, exists := savedMap[row.TaskKey]; !exists {
			savedMap[row.TaskKey] = row
		}
	}

	results := make([]map[string]interface{}, 0, len(systemCronTasks))
	for _, def := range systemCronTasks {
		saved, exists := savedMap[def.TaskKey]
		item := map[string]interface{}{
			"id":                int64(0),
			"task_key":          def.TaskKey,
			"task_name":         def.TaskName,
			"description":       def.Description,
			"manual":            def.Manual,
			"is_enabled":        false,
			"cron_expression":   "",
			"last_run_time":     nil,
			"dock_config":       nil,
			"order_sync_config": nil,
		}
		if exists {
			item["id"] = saved.ID
			item["is_enabled"] = saved.IsEnabled
			item["cron_expression"] = saved.CronExpression
			item["last_run_time"] = saved.LastRunTime
			if saved.ConfigJSON != "" && saved.ConfigJSON != "{}" {
				switch def.TaskKey {
				case "order_submit":
					item["dock_config"] = json.RawMessage(saved.ConfigJSON)
				case "order_sync":
					raw := json.RawMessage(saved.ConfigJSON)
					item["order_sync_config"] = raw
				case "pull_order_sync":
					item["pull_order_sync_config"] = pullOrderSyncPublicConfigJSON(saved.ConfigJSON)
				}
			}
		}
		results = append(results, item)
	}

	sendSuccess(w, results, "获取成功")
}

// SaveCronTaskHandler 保存或更新定时任务配置
// 使用 task_key 作为唯一键，interface_id = 0
func SaveCronTaskHandler(w http.ResponseWriter, r *http.Request) {
	var payload saveCronTaskPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&payload); err != nil {
		sendError(w, "task_key 为必填项", 400)
		return
	}

	validKey := false
	for _, def := range systemCronTasks {
		if def.TaskKey == payload.TaskKey {
			validKey = true
			break
		}
	}
	if !validKey {
		sendError(w, "无效的任务标识", 400)
		return
	}
	for _, def := range systemCronTasks {
		if def.TaskKey == payload.TaskKey && def.Manual {
			sendError(w, "该任务仅支持手动触发，不能配置 Cron", 400)
			return
		}
	}

	// 任务类型过滤：每个任务只允许自己的配置字段，避免污染 config_json。
	switch payload.TaskKey {
	case "order_submit":
		payload.OrderSyncConfig = nil
		payload.PullSyncConfig = nil
	case "order_sync":
		payload.DockConfig = nil
		payload.PullSyncConfig = nil
	case "pull_order_sync":
		payload.DockConfig = nil
		payload.OrderSyncConfig = nil
	default:
		payload.DockConfig = nil
		payload.OrderSyncConfig = nil
		payload.PullSyncConfig = nil
	}

	cronExpression := ""
	if payload.CronExpression != nil {
		cronExpression = strings.TrimSpace(*payload.CronExpression)
		if cronExpression != "" {
			if _, err := schedulerCronExpr(cronExpression); err != nil {
				sendError(w, "Cron 表达式格式错误，请使用 5 位或 6 位格式", 400)
				return
			}
		}
	}

	// 无论是新建还是更新，都必须保证 config_json 有值。
	// 合并策略：只覆盖本次传入的配置字段，未传字段保留原值（防止开关切换清空配置）。
	mergedConfig := make(map[string]interface{})

	// 如果传了 Dock 配置，覆盖 mergedConfig。
	if payload.DockConfig != nil {
		cfg := payload.DockConfig
		if cfg.DockBatchSize <= 0 {
			cfg.DockBatchSize = 50
		}
		if cfg.DockBatchSize > 500 {
			cfg.DockBatchSize = 500
		}
		if cfg.DockConcurrency <= 0 {
			cfg.DockConcurrency = 10
		}
		if cfg.DockConcurrency > 10 {
			cfg.DockConcurrency = 10
		}
		if cfg.DockConcurrency > cfg.DockBatchSize {
			cfg.DockConcurrency = cfg.DockBatchSize
		}
		if cfg.DockIntervalSec <= 0 {
			cfg.DockIntervalSec = 60
		}
		if cfg.DockIntervalSec > 3600 {
			cfg.DockIntervalSec = 3600
		}
		mergedConfig["dock_batch_size"] = cfg.DockBatchSize
		mergedConfig["dock_concurrency"] = cfg.DockConcurrency
		mergedConfig["dock_interval_sec"] = cfg.DockIntervalSec
	}

	if payload.OrderSyncConfig != nil {
		cfg := payload.OrderSyncConfig
		if cfg.MaxAgeDays < 0 || cfg.MaxAgeDays > 36500 {
			sendError(w, "订单同步天数须在 0 到 36500 之间", 400)
			return
		}
		cfg.ExcludedResponseKeywords = normalizeOrderSyncExclusionValues(cfg.ExcludedResponseKeywords)
		for _, keyword := range cfg.ExcludedResponseKeywords {
			if len([]rune(keyword)) > 255 {
				sendError(w, "排除关键词不能超过 255 个字符", 400)
				return
			}
		}
		if cfg.FinalStatusKeywords == nil {
			cfg.FinalStatusKeywords = append([]string(nil), defaultOrderSyncFinalStatusKeywords...)
		}
		cfg.FinalStatusKeywords = normalizeOrderSyncExclusionValues(cfg.FinalStatusKeywords)
		if cfg.HourlyStatusKeywords == nil {
			cfg.HourlyStatusKeywords = defaultOrderSyncHourlyStatusKeywords
		}
		cfg.HourlyStatusKeywords = normalizeOrderSyncExclusionValues(cfg.HourlyStatusKeywords)
		for _, keyword := range append(append([]string{}, cfg.FinalStatusKeywords...), cfg.HourlyStatusKeywords...) {
			if len([]rune(keyword)) > 255 {
				sendError(w, "状态关键词不能超过 255 个字符", 400)
				return
			}
		}
		cfg.SyncConcurrency = normalizeOrderSyncConcurrency(cfg.SyncConcurrency)
		cfg.ActiveCooldownSec = normalizeActiveCooldownSec(cfg.ActiveCooldownSec)
		cfg.RequestTimeoutSec = normalizeRequestTimeoutSec(cfg.RequestTimeoutSec)
		mergedConfig["sync_concurrency"] = cfg.SyncConcurrency
		mergedConfig["active_cooldown_sec"] = cfg.ActiveCooldownSec
		mergedConfig["request_timeout_sec"] = cfg.RequestTimeoutSec
		mergedConfig["excluded_hids"] = normalizeOrderSyncExclusionValues(cfg.ExcludedHIDs)
		mergedConfig["max_age_days"] = cfg.MaxAgeDays
		mergedConfig["excluded_response_keywords"] = cfg.ExcludedResponseKeywords
		mergedConfig["final_status_keywords"] = cfg.FinalStatusKeywords
		mergedConfig["hourly_status_keywords"] = cfg.HourlyStatusKeywords
	}

	if payload.PullSyncConfig != nil {
		pullOrderSyncMergedSaveConfig(payload.PullSyncConfig, mergedConfig)
	}

	// 如果本次没有传任何配置，但任务是已存在的，需要先读取原 config_json 合并。
	// 实际上，前端打开抽屉保存时一定会带配置；这里只处理"只切换开关"的情况。
	// 当 both nil 时，保持 config_json 不更新（通过 updateSQL 控制）。
	hasNewConfig := payload.DockConfig != nil || payload.OrderSyncConfig != nil || payload.PullSyncConfig != nil

	// 如果有配置要保存，则序列化为 JSON；否则用 "{}" 作为默认值（新建记录时需要）。
	configJSON := "{}"
	if hasNewConfig {
		cfgBytes, err := json.Marshal(mergedConfig)
		if err != nil {
			sendError(w, "配置序列化失败", 500)
			return
		}
		configJSON = string(cfgBytes)
	}

	var persistErr error
	if payload.TaskKey == pullOrderSyncTaskKey {
		persistErr = pullOrderSyncPersistConfig(r.Context(), payload, cronExpression, configJSON, hasNewConfig)
	} else {
		persistErr = persistCronTaskConfig(r.Context(), payload, cronExpression, configJSON, hasNewConfig)
	}
	if persistErr != nil {
		sendError(w, "保存失败，请稍后重试", 500)
		return
	}

	if payload.TaskKey == "order_sync" {
		RefreshOrderSyncTaskConfig()
	}
	if payload.TaskKey == "order_submit" {
		refreshOrderSubmitTaskConfig()
	}
	refreshKillerTaskScheduler(payload.TaskKey)
	if payload.TaskKey == "xingtu_sync" && xtScheduler != nil {
		xtScheduler.check()
	}
	if payload.TaskKey == "pojie_sync" && pjScheduler != nil {
		pjScheduler.check()
	}
	if payload.TaskKey == "juzi_sync" && juziScheduler != nil {
		juziScheduler.check()
	}
	if payload.TaskKey == pullOrderSyncTaskKey && pullOrderSyncScheduler != nil {
		pullOrderSyncScheduler.check()
	}

	sendSuccess(w, nil, "保存成功")
}

// persistCronTaskConfig updates the existing row by id instead of relying on
// a database unique index that may be absent in older installations.
func persistCronTaskConfig(ctx context.Context, payload saveCronTaskPayload, cronExpression, configJSON string, hasNewConfig bool) error {
	var taskID int64
	err := db.GetContext(ctx, &taskID, "SELECT id FROM lc_study_sync_task WHERE interface_id = 0 AND task_key = ? ORDER BY id ASC LIMIT 1", payload.TaskKey)
	if err == sql.ErrNoRows {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO lc_study_sync_task (interface_id, task_key, is_enabled, cron_expression, config_json)
			VALUES (0, ?, ?, ?, ?)`, payload.TaskKey, payload.IsEnabled, cronExpression, configJSON); err != nil {
			return err
		}
		if err := db.GetContext(ctx, &taskID, "SELECT id FROM lc_study_sync_task WHERE interface_id = 0 AND task_key = ? ORDER BY id ASC LIMIT 1", payload.TaskKey); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		assignments := []string{"is_enabled = ?"}
		args := []interface{}{payload.IsEnabled}
		if payload.CronExpression != nil {
			assignments = append(assignments, "cron_expression = ?")
			args = append(args, *payload.CronExpression)
		}
		if hasNewConfig {
			assignments = append(assignments, "config_json = ?")
			args = append(args, configJSON)
		}
		args = append(args, taskID)
		if _, err := db.ExecContext(ctx, "UPDATE lc_study_sync_task SET "+strings.Join(assignments, ", ")+" WHERE id = ?", args...); err != nil {
			return err
		}
	}

	_, err = db.ExecContext(ctx, "DELETE FROM lc_study_sync_task WHERE interface_id = 0 AND task_key = ? AND id <> ?", payload.TaskKey, taskID)
	return err
}

// ResetCronTaskStateHandler 清空定时任务的运行时状态。
// 目前只有批量拉单同步使用：清掉 config_json 里的 _state 水位，
// 下次运行会重新按回补起点拉取，用于修正上游补数据导致的漏单。
func ResetCronTaskStateHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		TaskKey string `json:"task_key" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&payload); err != nil {
		sendError(w, "task_key 为必填项", 400)
		return
	}

	switch payload.TaskKey {
	case pullOrderSyncTaskKey:
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		release, locked := acquireRedisLock(ctx, "cron:pull_order_sync", time.Minute)
		cancel()
		if !locked {
			sendError(w, "同步正在运行或锁服务不可用，请稍后重试", 409)
			return
		}
		defer release()
		if err := pullOrderSyncResetState(); err != nil {
			sendError(w, "清空同步水位失败", 500)
			return
		}
	default:
		sendError(w, "该任务没有可清空的运行时状态", 400)
		return
	}

	sendSuccess(w, nil, "已清空同步水位，下次运行将从回补起点重新拉取")
}

// interfaceNameVal 安全返回 interface_name，指针为 nil 时返回空字符串
func interfaceNameVal(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
