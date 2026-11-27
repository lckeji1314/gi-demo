package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goccy/go-json"
	"github.com/jmoiron/sqlx"
	"github.com/robfig/cron/v3"
	"github.com/tidwall/gjson"
)

// =============================================================================
// 鲸鱼订单同步调度器
// 功能：从上游拉取鲸鱼订单列表（批量 agg_order_id），批量比对本地数据，只更新 status_display 和 pause
// 配置来源：lc_study_sync_task 表，task_key = 'jingyu_sports'
// 架构：并发批处理（每批50个）+ SELECT IN 批量查库 + 内存比对 + 热更新引擎
// =============================================================================

// -------------------- 常量 --------------------

const (
	whaleSyncTaskKey     = "jingyu_sports"        // 数据库任务配置 key
	whaleSyncBatchSize   = 50                     // 每批最多查询的 agg_order_id 数量
	whaleSyncConcurrency = 10                     // 并发调用上游 API 的协程数
	whaleSyncBatchSleep  = 100 * time.Millisecond // 每批次间隔（保护上游）
)

// -------------------- 全局变量 --------------------

var (
	whaleSyncStopCh      chan struct{}
	whaleSyncStopOnce    sync.Once
	whaleSyncRunning     atomic.Bool
	whaleSyncTaskID      int64
	whaleSyncTaskEnabled atomic.Bool
	whaleSyncMutex       sync.Mutex

	// Cron 调度器相关
	whaleSyncCron        *cron.Cron
	whaleSyncCronMu      sync.Mutex
	whaleSyncCronID      cron.EntryID
	currentWhaleCronExpr string
)

// -------------------- 数据结构 --------------------

// WhaleSyncRow 本地鲸鱼订单行（用于批量查询）
type WhaleSyncRow struct {
	ID            int64          `db:"id"`
	AggOrderID    string         `db:"agg_order_id"`
	StatusDisplay string         `db:"status_display"`
	Pause         int            `db:"pause"`     // 数据库存 0/1
	SubOrder      sql.NullString `db:"sub_order"` // 子订单 JSON（列可能不存在，按需查询）
}

type whaleSyncAPIOrder struct {
	StatusDisplay string
	Pause         int
	SubOrder      string
	HasSubOrder   bool
}

type whaleSyncUpdateOrder struct {
	ID            int64
	AggOrderID    string
	StatusDisplay string
	Pause         int
	SubOrder      string
	HasSubOrder   bool
}

// -------------------- 启动与停止 --------------------

// StartWhaleSyncScheduler 启动鲸鱼同步调度器
func StartWhaleSyncScheduler() {
	whaleSyncCron = cron.New(cron.WithSeconds())
	whaleSyncStopCh = make(chan struct{})

	// 启动时主动加载一次
	whaleSyncCheck()

	// 启动热更新引擎（每分钟检查配置变更）
	go whaleSyncWatcher()
}

// StopWhaleSyncScheduler 停止鲸鱼同步调度器
func StopWhaleSyncScheduler() {
	whaleSyncStopOnce.Do(func() {
		close(whaleSyncStopCh)
	})
	whaleSyncCronMu.Lock()
	defer whaleSyncCronMu.Unlock()
	if whaleSyncCron != nil {
		_, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		whaleSyncCron.Stop()
	}
}

// -------------------- 热更新引擎 --------------------

// whaleSyncWatcher 热更新轮询引擎
func whaleSyncWatcher() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-whaleSyncStopCh:
			return
		case <-ticker.C:
			whaleSyncCheck()
		}
	}
}

// whaleSyncCheck 检查并热更新配置（支持开关和频率热替换）
func whaleSyncCheck() {
	var task struct {
		ID             int64  `db:"id"`
		IsEnabled      bool   `db:"is_enabled"`
		CronExpression string `db:"cron_expression"`
	}
	err := db.Get(&task, "SELECT id, is_enabled, cron_expression FROM lc_study_sync_task WHERE task_key = ? LIMIT 1", whaleSyncTaskKey)
	if err != nil {
		if err == sql.ErrNoRows {
			return
		}
		SyncLog.With("task_type", "whale_sync").Errorf("查询任务配置失败: %v", err)
		return
	}

	whaleSyncTaskID = task.ID
	whaleSyncTaskEnabled.Store(task.IsEnabled)

	// 任务未启用或无有效频率，清除调度
	if !task.IsEnabled || task.CronExpression == "" {
		whaleSyncCronMu.Lock()
		if whaleSyncCronID > 0 {
			whaleSyncCron.Remove(whaleSyncCronID)
			whaleSyncCronID = 0
			currentWhaleCronExpr = ""
		}
		whaleSyncCronMu.Unlock()
		return
	}

	whaleSyncCronMu.Lock()
	defer whaleSyncCronMu.Unlock()

	// 频率变更检测
	if currentWhaleCronExpr != task.CronExpression {
		// 验证 Cron 表达式合法性
		_, parseErr := parseCronExpr(task.CronExpression)
		if parseErr != nil {
			SyncLog.With("task_type", "whale_sync").Errorf("Cron表达式解析失败: %s, 错误: %v", task.CronExpression, parseErr)
			return
		}

		// 移除旧任务
		if whaleSyncCronID > 0 {
			whaleSyncCron.Remove(whaleSyncCronID)
			whaleSyncCronID = 0
		}

		// 添加新任务
		newID, err := whaleSyncCron.AddFunc(task.CronExpression, runWhaleSyncTask)
		if err != nil {
			SyncLog.With("task_type", "whale_sync").Errorf("注册Cron任务失败: %v", err)
			return
		}

		whaleSyncCronID = newID
		currentWhaleCronExpr = task.CronExpression

		whaleSyncCron.Start()
	}
}

// -------------------- 调度器核心 --------------------

func runWhaleSyncTask() {
	if !whaleSyncTaskEnabled.Load() {
		return
	}

	// TryLock 防重入：上次任务未完成则跳过
	if !whaleSyncMutex.TryLock() {
		SyncLog.With("task_type", "whale_sync").Warnf("上次同步任务尚未完成，跳过本次调度")
		return
	}
	defer whaleSyncMutex.Unlock()

	whaleSyncRunning.Store(true)
	defer whaleSyncRunning.Store(false)

	// Panic 兜底
	defer func() {
		if r := recover(); r != nil {
			SyncLog.With("task_type", "whale_sync").Errorf("鲸鱼同步任务发生Panic: %v", r)
		}
	}()

	// 更新上次执行时间
	if whaleSyncTaskID > 0 {
		db.Exec("UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", whaleSyncTaskID)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)

	defer finishDiagnostics()

	// 获取鲸鱼货源配置
	huoyuan, err := GetHuoyuanCached(ctx, "鲸鱼")
	if err != nil || huoyuan == nil || huoyuan.URL == "" {
		SyncLog.With("task_type", "whale_sync").Errorf("未找到鲸鱼货源配置: %v", err)
		return
	}
	huoyuanURL := strings.TrimSpace(huoyuan.URL)
	huoyuanPass := SafeStr(huoyuan.Pass)

	if huoyuanPass == "" {
		SyncLog.With("task_type", "whale_sync").Errorf("鲸鱼货源配置缺少认证密钥")
		return
	}

	// 解析对接模式（源台/二开）与二开 uid，整个同步任务统一使用
	enabledSource, upstreamUID := whaleUpstreamMode(SafeStr(huoyuan.User))

	// 1. 查询所有待同步订单（状态不是 END 和 REFUND）
	type whaleOrderItem struct {
		ID         int64  `db:"id"`
		AggOrderID string `db:"agg_order_id"`
	}
	var orders []whaleOrderItem
	err = db.Select(&orders, `
		SELECT id, agg_order_id
		FROM lc_study_whale_orders
		WHERE agg_order_id IS NOT NULL
			AND agg_order_id != ''
			AND status_display NOT IN ('END', 'REFUND')
	`)
	if err != nil {
		SyncLog.With("task_type", "whale_sync").Errorf("查询待同步订单失败: %v", err)
		return
	}

	if len(orders) == 0 {
		SyncLog.With("task_type", "whale_sync").Infof("鲸鱼订单同步完成：无需要同步的订单")
		return
	}

	// 2. 提取所有 agg_order_id 并分批
	allIDs := make([]string, len(orders))
	for i, o := range orders {
		allIDs[i] = o.AggOrderID
	}

	batches := splitToBatches(allIDs, whaleSyncBatchSize)

	// 3. 并发处理各批次
	totalUpdated := 0
	totalPulled := 0
	sem := make(chan struct{}, whaleSyncConcurrency)

	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, batch := range batches {
		select {
		case <-whaleSyncStopCh:
			SyncLog.With("task_type", "whale_sync").Warnf("同步任务被中断")
			return
		default:
		}

		wg.Add(1)
		sem <- struct{}{}

		go func(ids []string) {
			defer wg.Done()
			defer func() { <-sem }()

			// 调用上游批量查询接口
			updated, pulled := processWhaleBatch(ctx, huoyuanURL, huoyuanPass, upstreamUID, enabledSource, ids)

			mu.Lock()
			totalUpdated += updated
			totalPulled += pulled
			mu.Unlock()
		}(batch)

		// 控制每批次间隔
		time.Sleep(whaleSyncBatchSleep)
	}

	wg.Wait()

	SyncLog.With("task_type", "whale_sync").Infof("鲸鱼订单同步完成，共拉取 %d 条，更新 %d 条", totalPulled, totalUpdated)
}

// -------------------- 批量处理单批次 --------------------

// processWhaleBatch 处理一批 agg_order_id（最多50个），调用上游 /order/agg_order/view
// 返回值：updated=本次更新的记录数，pulled=本次拉取的记录数
func processWhaleBatch(ctx context.Context, huoyuanURL, huoyuanPass, upstreamUID string, enabledSource bool, ids []string) (updated int, pulled int) {
	if len(ids) == 0 {
		return 0, 0
	}

	// 1. 构建请求 URL（按源台/二开模式分流）：/order/agg_order/view?agg_order_id=A,B,C,D
	rt := whaleUpstreamRuntime{
		BaseURL:       strings.TrimRight(huoyuanURL, "/"),
		Token:         huoyuanPass,
		UID:           upstreamUID,
		EnabledSource: enabledSource,
	}
	values := url.Values{}
	values.Set("agg_order_id", strings.Join(ids, ","))
	queryURL := buildWhaleURL(rt, "/order/agg_order/view", values)
	respBytes, err := callBdlpAPI(ctx, huoyuanPass, queryURL, enabledSource)
	if err != nil {
		logUpstreamError(ctx, "upstream", err, "")
		return 0, 0
	}
	respStr := string(respBytes)

	// callBdlpAPI already validates both legacy code=0 and unified code=200.
	dataList := gjson.Get(respStr, "data.list")
	if !dataList.Exists() || !dataList.IsArray() {
		logUpstreamError(ctx, "upstream", fmt.Errorf("上游接口返回的数据格式错误，data.list 不存在或非数组"), respStr)
		return 0, 0
	}

	rows := dataList.Array()
	pulled = len(rows)

	if pulled == 0 {
		return 0, 0
	}

	// 3. 提取 API 数据，构键为 agg_order_id
	apiData := make(map[string]whaleSyncAPIOrder, len(rows))

	for _, row := range rows {
		aggOrderID := strings.TrimSpace(row.Get("agg_order_id").String())
		if aggOrderID == "" {
			continue
		}

		// status_display 直接取字符串
		statusDisplay := strings.TrimSpace(row.Get("status").String())

		// pause：API 返回 true/false（非字符串），false→1，true→0
		pauseVal := row.Get("pause").Value()
		var pauseInt int
		if v, ok := pauseVal.(bool); ok {
			if v {
				pauseInt = 0 // true → 0
			} else {
				pauseInt = 1 // false → 1
			}
		}

		subOrder := row.Get("sub_order")

		apiData[aggOrderID] = whaleSyncAPIOrder{
			StatusDisplay: statusDisplay,
			Pause:         pauseInt,
			SubOrder:      normalizeWhaleSubOrderJSON(subOrder.Raw),
			HasSubOrder:   subOrder.Raw != "",
		}
	}

	if len(apiData) == 0 {
		return 0, pulled
	}

	// 4. 一次性查询本地数据（SELECT IN，1次查询）
	hasSubOrderColumn := whaleDBColumnExists(ctx, "lc_study_whale_orders", "sub_order")
	selectFields := "id, agg_order_id, status_display, pause"
	if hasSubOrderColumn {
		selectFields += ", sub_order"
	}
	query, args, err := sqlx.In(
		"SELECT "+selectFields+" FROM lc_study_whale_orders WHERE agg_order_id IN (?)",
		ids,
	)
	if err != nil {
		SyncLog.With("task_type", "whale_sync").Errorf("构建批量查询失败: %v", err)
		return 0, pulled
	}
	query = db.Rebind(query)

	var localRows []WhaleSyncRow
	if err := db.SelectContext(ctx, &localRows, query, args...); err != nil {
		SyncLog.With("task_type", "whale_sync").Errorf("批量查询本地数据失败: %v", err)
		return 0, pulled
	}

	// 5. 内存比对，找出 status_display 或 pause 有变化的订单
	var needUpdate []whaleSyncUpdateOrder

	for _, local := range localRows {
		api, exists := apiData[local.AggOrderID]
		if !exists {
			continue
		}

		hasChange := false

		// 状态变化
		if api.StatusDisplay != "" && api.StatusDisplay != local.StatusDisplay {
			hasChange = true
		}

		// pause 变化（0/1 对比）
		if api.Pause != local.Pause {
			hasChange = true
		}

		if hasSubOrderColumn && api.HasSubOrder {
			localSubOrder := ""
			if local.SubOrder.Valid {
				localSubOrder = normalizeWhaleSubOrderJSON(local.SubOrder.String)
			}
			if api.SubOrder != localSubOrder {
				hasChange = true
			}
		}

		if hasChange {
			needUpdate = append(needUpdate, whaleSyncUpdateOrder{
				ID:            local.ID,
				AggOrderID:    local.AggOrderID,
				StatusDisplay: api.StatusDisplay,
				Pause:         api.Pause,
				SubOrder:      api.SubOrder,
				HasSubOrder:   api.HasSubOrder,
			})
		}
	}

	if len(needUpdate) == 0 {
		return 0, pulled
	}

	// 6. 批量更新有变化的订单
	for _, row := range needUpdate {
		if hasSubOrderColumn && row.HasSubOrder {
			_, err = db.ExecContext(ctx,
				"UPDATE lc_study_whale_orders SET status_display = ?, pause = ?, sub_order = ? WHERE id = ?",
				row.StatusDisplay, row.Pause, row.SubOrder, row.ID)
		} else {
			_, err = db.ExecContext(ctx,
				"UPDATE lc_study_whale_orders SET status_display = ?, pause = ? WHERE id = ?",
				row.StatusDisplay, row.Pause, row.ID)
		}
		if err != nil {
			SyncLog.With("task_type", "whale_sync").Errorf("更新订单 %s 失败: %v", row.AggOrderID, err)
		} else {
			updated++
		}
	}

	return updated, pulled
}

// -------------------- 辅助函数 --------------------

// splitToBatches 将字符串切片拆分为每批最多 batchSize 的子切片
func normalizeWhaleSubOrderJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(raw)); err != nil {
		return raw
	}
	return buf.String()
}

func splitToBatches(ids []string, batchSize int) [][]string {
	if batchSize <= 0 {
		batchSize = 50
	}
	var batches [][]string
	for i := 0; i < len(ids); i += batchSize {
		end := i + batchSize
		if end > len(ids) {
			end = len(ids)
		}
		batches = append(batches, ids[i:end])
	}
	return batches
}
