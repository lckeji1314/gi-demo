package main

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/robfig/cron/v3"
	"github.com/tidwall/gjson"
)

// =============================================================================
// 雷电订单同步调度器
// 功能：从上游拉取雷电订单列表，批量比对本地数据，只更新 status
// 对接：API 的本层 id → 本地 source_order_id（旧协议兼容 yid）
// 配置来源：lc_study_sync_task 表，task_key = 'leidian_sports'
// 架构：单线程 + SELECT IN 批量查库 + 内存比对 + 200ms 护速 + 热更新引擎
// =============================================================================

// -------------------- 常量 --------------------

const (
	thunderSyncTaskKey   = "leidian_sports"       // 数据库任务配置 key
	thunderSyncPageLimit = 100                    // 每页拉取条数
	thunderSyncPageSleep = 200 * time.Millisecond // 每页间隔（保护上游）
)

// -------------------- 全局变量 --------------------

var (
	thunderSyncStopCh      chan struct{}
	thunderSyncStopOnce    sync.Once
	thunderSyncRunning     atomic.Bool
	thunderSyncTaskID      int64
	thunderSyncTaskEnabled atomic.Bool
	thunderSyncMutex       sync.Mutex

	// Cron 调度器相关
	thunderSyncCron        *cron.Cron
	thunderSyncCronMu      sync.Mutex
	thunderSyncCronID      cron.EntryID
	currentThunderCronExpr string
)

// -------------------- 数据结构 --------------------

// ThunderSyncRow 本地雷电订单行（用于批量查询）
type ThunderSyncRow struct {
	ID            int64  `db:"id"`
	SourceOrderID string `db:"source_order_id"`
	OrderStatus   int    `db:"order_status"`
}

// -------------------- 启动与停止 --------------------

// StartThunderSyncScheduler 启动雷电同步调度器
func StartThunderSyncScheduler() {
	thunderSyncCron = cron.New(cron.WithSeconds())
	thunderSyncStopCh = make(chan struct{})

	// 启动时主动加载一次
	thunderSyncCheck()

	// 启动热更新引擎（每分钟检查配置变更）
	go thunderSyncWatcher()

}

// StopThunderSyncScheduler 停止雷电同步调度器
func StopThunderSyncScheduler() {
	thunderSyncStopOnce.Do(func() {
		close(thunderSyncStopCh)
	})
	thunderSyncCronMu.Lock()
	defer thunderSyncCronMu.Unlock()
	if thunderSyncCron != nil {
		_, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		thunderSyncCron.Stop()
	}
}

// -------------------- 热更新引擎 --------------------

// thunderSyncWatcher 热更新轮询引擎
func thunderSyncWatcher() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-thunderSyncStopCh:
			return
		case <-ticker.C:
			thunderSyncCheck()
		}
	}
}

// thunderSyncCheck 检查并热更新配置（支持开关和频率热替换）
func thunderSyncCheck() {
	var task struct {
		ID             int64  `db:"id"`
		IsEnabled      bool   `db:"is_enabled"`
		CronExpression string `db:"cron_expression"`
	}
	err := db.Get(&task, "SELECT id, is_enabled, cron_expression FROM lc_study_sync_task WHERE task_key = ? LIMIT 1", thunderSyncTaskKey)
	if err != nil {
		if err == sql.ErrNoRows {
			return
		}
		SyncLog.With("task_type", "thunder_sync").Errorf("查询任务配置失败: %v", err)
		return
	}

	thunderSyncTaskID = task.ID
	thunderSyncTaskEnabled.Store(task.IsEnabled)

	// 任务未启用或无有效频率，清除调度
	if !task.IsEnabled || task.CronExpression == "" {
		thunderSyncCronMu.Lock()
		if thunderSyncCronID > 0 {
			thunderSyncCron.Remove(thunderSyncCronID)
			thunderSyncCronID = 0
			currentThunderCronExpr = ""
		}
		thunderSyncCronMu.Unlock()
		return
	}

	thunderSyncCronMu.Lock()
	defer thunderSyncCronMu.Unlock()

	// 频率变更检测
	if currentThunderCronExpr != task.CronExpression {
		// 验证 Cron 表达式合法性
		_, parseErr := parseCronExpr(task.CronExpression)
		if parseErr != nil {
			SyncLog.With("task_type", "thunder_sync").Errorf("Cron表达式解析失败: %s, 错误: %v", task.CronExpression, parseErr)
			return
		}

		// 移除旧任务
		if thunderSyncCronID > 0 {
			thunderSyncCron.Remove(thunderSyncCronID)
			thunderSyncCronID = 0
		}

		// 添加新任务
		newID, err := thunderSyncCron.AddFunc(task.CronExpression, runThunderSyncTask)
		if err != nil {
			SyncLog.With("task_type", "thunder_sync").Errorf("注册Cron任务失败: %v", err)
			return
		}

		thunderSyncCronID = newID
		currentThunderCronExpr = task.CronExpression

		thunderSyncCron.Start()

	}
}

// -------------------- 调度器核心 --------------------

func runThunderSyncTask() {
	if !thunderSyncTaskEnabled.Load() {
		return
	}

	// TryLock 防重入：上次任务未完成则跳过
	if !thunderSyncMutex.TryLock() {
		SyncLog.With("task_type", "thunder_sync").Warnf("上次同步任务尚未完成，跳过本次调度")
		return
	}
	defer thunderSyncMutex.Unlock()

	thunderSyncRunning.Store(true)
	defer thunderSyncRunning.Store(false)

	// 更新上次执行时间
	if thunderSyncTaskID > 0 {
		db.Exec("UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", thunderSyncTaskID)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)

	defer finishDiagnostics()

	adapter := NewThunderPlatformAdapter()
	// 从第一页开始拉取，通过 pagination.last_page 确定总页数
	page := 1
	totalPages := 1 // 默认拉取第一页后动态获取
	totalPulled := 0
	totalUpdated := 0

	for page <= totalPages {
		select {
		case <-thunderSyncStopCh:
			SyncLog.With("task_type", "thunder_sync").Warnf("同步任务被中断，当前页: %d", page)
			return
		default:
		}

		respStr, err := adapter.DoJSON(ctx, "orders", map[string]interface{}{
			"page": page, "limit": thunderSyncPageLimit,
		})
		if err != nil {
			logUpstreamFailure(ctx, "thunder.sync.orders", err, respStr)
			break
		}

		// 解析 data 数组
		dataList := gjson.Get(respStr, "data").Array()
		if len(dataList) == 0 {
			break
		}

		// 首次请求时从 pagination.last_page 获取总页数
		if page == 1 {
			totalPages = int(gjson.Get(respStr, "pagination.last_page").Int())
			if totalPages <= 0 {
				totalPages = 1
			}
		}

		totalPulled += len(dataList)

		// 处理本页数据
		updated := processThunderPage(ctx, dataList, gjson.Get(respStr, "success").Type == gjson.True)
		totalUpdated += updated

		// 如果返回的数据少于一页，说明已经是最后一页
		if len(dataList) < thunderSyncPageLimit {
			break
		}

		// 每页间隔 200ms（保护上游 API）
		time.Sleep(thunderSyncPageSleep)
		page++
	}

	SyncLog.With("task_type", "thunder_sync").Infof("雷电同步任务完成，共拉取 %d 条，更新 %d 条", totalPulled, totalUpdated)
}

// -------------------- 批量处理单页数据 --------------------

// processThunderPage 处理一页数据（批量 SELECT IN + 内存比对，仅更新 status）
func processThunderPage(ctx context.Context, dataList []gjson.Result, unified bool) int {
	if len(dataList) == 0 {
		return 0
	}

	// 1. 提取所有 yid（作为 source_order_id）
	yids := make([]string, 0, len(dataList))
	apiData := make(map[string]int, len(dataList)) // key: yid, value: 上游 status

	for _, item := range dataList {
		yid := strings.TrimSpace(item.Get("yid").String())
		if unified {
			yid = strings.TrimSpace(item.Get("id").String())
		}
		if yid == "" {
			continue
		}

		// 上游 status 可能为字符串 "1"/"2" 或数字
		// 统一转为 int：取字符串再 ParseInt
		upstreamStatus := int(item.Get("status").Int())
		if upstreamStatus == 0 {
			// int 为 0 说明上游可能是字符串格式，尝试直接解析
			statusStr := strings.TrimSpace(item.Get("status").String())
			if statusStr != "" {
				if v, err := strconv.Atoi(statusStr); err == nil {
					upstreamStatus = v
				}
			}
		}

		yids = append(yids, yid)
		apiData[yid] = upstreamStatus
	}

	if len(yids) == 0 {
		return 0
	}

	// 2. 一次性查询本地数据（SELECT IN，1次查询）
	query, args, err := sqlx.In(
		"SELECT id, source_order_id, order_status FROM lx_study_thunder_order WHERE source_order_id IN (?)",
		yids,
	)
	if err != nil {
		SyncLog.With("task_type", "thunder_sync").Errorf("构建批量查询失败: %v", err)
		return 0
	}
	query = db.Rebind(query)

	var localRows []ThunderSyncRow
	if err := db.SelectContext(ctx, &localRows, query, args...); err != nil {
		SyncLog.With("task_type", "thunder_sync").Errorf("批量查询本地数据失败: %v", err)
		return 0
	}

	// 构建本地数据 Map
	localMap := make(map[string]*ThunderSyncRow, len(localRows))
	for i := range localRows {
		localMap[localRows[i].SourceOrderID] = &localRows[i]
	}

	// 3. 内存比对，找出 status 有变化的订单
	var needUpdate []struct {
		ID            int64
		SourceOrderID string
		OrderStatus   int
	}

	for yid, apiStatus := range apiData {
		local, exists := localMap[yid]
		if !exists {
			continue // 本地没有此订单，跳过
		}

		// 比对 status
		if apiStatus != local.OrderStatus {
			needUpdate = append(needUpdate, struct {
				ID            int64
				SourceOrderID string
				OrderStatus   int
			}{
				ID:            local.ID,
				SourceOrderID: yid,
				OrderStatus:   apiStatus,
			})
		}
	}

	if len(needUpdate) == 0 {
		return 0
	}

	// 4. 批量更新有变化的订单
	updatedCount := 0
	for _, row := range needUpdate {
		_, err := db.ExecContext(ctx,
			"UPDATE lx_study_thunder_order SET order_status = ? WHERE id = ?",
			row.OrderStatus, row.ID)
		if err != nil {
			SyncLog.With("task_type", "thunder_sync").Errorf("更新订单 %s 失败: %v", row.SourceOrderID, err)
		} else {
			updatedCount++
		}
	}

	return updatedCount
}
