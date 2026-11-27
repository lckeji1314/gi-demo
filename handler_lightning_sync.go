package main

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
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
// 闪电订单同步调度器
// 功能：从上游拉取闪电订单列表，批量比对本地数据，只更新有变化的字段
// 配置来源：lc_study_sync_task 表，task_key = 'shandian_sync'
// 架构：单线程 + SELECT IN 批量查库 + 内存比对 + 200ms 护速 + 热更新引擎
// =============================================================================

// -------------------- 常量 --------------------

const (
	lightningSyncTaskKey   = "shandian_sync"        // 数据库任务配置 key
	lightningSyncPageLimit = 50                     // 每页拉取条数
	lightningSyncPageSleep = 200 * time.Millisecond // 每页间隔（保护上游）
)

// -------------------- 全局变量 --------------------

var (
	lightningSyncStopCh      chan struct{}
	lightningSyncStopOnce    sync.Once
	lightningSyncRunning     atomic.Bool
	lightningSyncTaskID      int64
	lightningSyncTaskEnabled atomic.Bool
	lightningSyncMutex       sync.Mutex

	// Cron 调度器相关
	lightningSyncCron        *cron.Cron
	lightningSyncCronMu      sync.Mutex
	lightningSyncCronID      cron.EntryID
	currentLightningCronExpr string
)

// -------------------- 数据结构 --------------------

// LightningSyncRow 本地闪电订单行（用于批量查询）
type LightningSyncRow struct {
	ID         int64  `db:"id"`
	AggOrderID string `db:"agg_order_id"`
	Status     string `db:"status"`
}

// -------------------- 启动与停止 --------------------

// StartLightningSyncScheduler 启动闪电同步调度器
func StartLightningSyncScheduler() {
	lightningSyncCron = cron.New(cron.WithSeconds())
	lightningSyncStopCh = make(chan struct{})

	// 启动时主动加载一次
	lightningSyncCheck()

	// 启动热更新引擎（每分钟检查配置变更）
	go lightningSyncWatcher()

}

// StopLightningSyncScheduler 停止闪电同步调度器
func StopLightningSyncScheduler() {
	lightningSyncStopOnce.Do(func() {
		close(lightningSyncStopCh)
	})
	lightningSyncCronMu.Lock()
	defer lightningSyncCronMu.Unlock()
	if lightningSyncCron != nil {
		_, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		lightningSyncCron.Stop()
	}
}

// -------------------- 热更新引擎 --------------------

// lightningSyncWatcher 热更新轮询引擎
func lightningSyncWatcher() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-lightningSyncStopCh:
			return
		case <-ticker.C:
			lightningSyncCheck()
		}
	}
}

// lightningSyncCheck 检查并热更新配置（支持开关和频率热替换）
func lightningSyncCheck() {
	var task struct {
		ID             int64  `db:"id"`
		IsEnabled      bool   `db:"is_enabled"`
		CronExpression string `db:"cron_expression"`
	}
	err := db.Get(&task, "SELECT id, is_enabled, cron_expression FROM lc_study_sync_task WHERE task_key = ? LIMIT 1", lightningSyncTaskKey)
	if err != nil {
		if err == sql.ErrNoRows {
			return
		}
		SyncLog.With("task_type", "lightning_sync").Errorf("查询任务配置失败: %v", err)
		return
	}

	lightningSyncTaskID = task.ID
	lightningSyncTaskEnabled.Store(task.IsEnabled)

	// 任务未启用或无有效频率，清除调度
	if !task.IsEnabled || task.CronExpression == "" {
		lightningSyncCronMu.Lock()
		if lightningSyncCronID > 0 {
			lightningSyncCron.Remove(lightningSyncCronID)
			lightningSyncCronID = 0
			currentLightningCronExpr = ""
		}
		lightningSyncCronMu.Unlock()
		return
	}

	lightningSyncCronMu.Lock()
	defer lightningSyncCronMu.Unlock()

	// 频率变更检测
	if currentLightningCronExpr != task.CronExpression {
		// 验证 Cron 表达式合法性
		_, parseErr := parseCronExpr(task.CronExpression)
		if parseErr != nil {
			SyncLog.With("task_type", "lightning_sync").Errorf("Cron表达式解析失败: %s, 错误: %v", task.CronExpression, parseErr)
			return
		}

		// 移除旧任务
		if lightningSyncCronID > 0 {
			lightningSyncCron.Remove(lightningSyncCronID)
			lightningSyncCronID = 0
		}

		// 添加新任务
		newID, err := lightningSyncCron.AddFunc(task.CronExpression, runLightningSyncTask)
		if err != nil {
			SyncLog.With("task_type", "lightning_sync").Errorf("注册Cron任务失败: %v", err)
			return
		}

		lightningSyncCronID = newID
		currentLightningCronExpr = task.CronExpression

		// 确保 Cron 已在运行
		lightningSyncCron.Start()

	}
}

// -------------------- 调度器核心 --------------------

func runLightningSyncTask() {
	if !lightningSyncTaskEnabled.Load() {
		return
	}

	// TryLock 防重入：上次任务未完成则跳过
	if !lightningSyncMutex.TryLock() {
		SyncLog.With("task_type", "lightning_sync").Warnf("上次同步任务尚未完成，跳过本次调度")
		return
	}
	defer lightningSyncMutex.Unlock()

	lightningSyncRunning.Store(true)
	defer lightningSyncRunning.Store(false)

	// 更新上次执行时间
	if lightningSyncTaskID > 0 {
		db.Exec("UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", lightningSyncTaskID)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)

	defer finishDiagnostics()

	// 获取闪电货源配置
	huoyuan, err := GetHuoyuanCached(ctx, "闪电")
	if err != nil || huoyuan == nil || huoyuan.URL == "" {
		SyncLog.With("task_type", "lightning_sync").Errorf("未找到闪电货源配置: %v", err)
		return
	}
	// 获取认证信息
	huoyuanUser := SafeStr(huoyuan.User)
	huoyuanPass := SafeStr(huoyuan.Pass)
	// 分页拉取
	page := 1
	totalPulled := 0
	totalUpdated := 0

	for {
		select {
		case <-lightningSyncStopCh:
			SyncLog.With("task_type", "lightning_sync").Warnf("同步任务被中断，当前页: %d", page)
			return
		default:
		}

		// 构建请求参数
		params := url.Values{}
		params.Set("page", strconv.Itoa(page))
		params.Set("limit", strconv.Itoa(lightningSyncPageLimit))
		params.Set("type", "0")
		params.Set("keywords", "")
		params.Set("login_uid", huoyuanUser)
		params.Set("login_key", huoyuanPass)
		// 发送 POST 请求
		respBytes, err := CallExternalAPIRaw(ctx, http.MethodPost,
			huoyuan.URL+"/flash/api.php?act=orders",
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
			strings.NewReader(params.Encode()))
		if err != nil {
			logUpstreamFailure(ctx, "lightning.sync.orders", err, string(respBytes))
			break
		}

		respStr := string(respBytes)

		// 检查响应状态。缺失 code、非数字 code、非 JSON 都按失败处理，避免错误页被误判成功。
		code := upstreamJSONCode(respStr, "code")
		if code != 0 {
			msg := upstreamMessageFromRaw(respStr, "上游返回异常")
			logUpstreamFailure(ctx, "lightning.sync.orders", &upstreamAPIError{Kind: "business", Message: msg, Raw: respStr}, respStr)
			break
		}

		// 解析 data 数组
		dataList := gjson.Get(respStr, "data").Array()
		if len(dataList) == 0 {
			break
		}

		totalPulled += len(dataList)

		// 处理本页数据
		updated := processLightningPage(ctx, dataList)
		totalUpdated += updated

		// 如果返回的数据少于一页，说明是最后一页
		if len(dataList) < lightningSyncPageLimit {
			break
		}

		// 每页间隔 200ms（保护上游 API）
		time.Sleep(lightningSyncPageSleep)
		page++
	}

	SyncLog.With("task_type", "lightning_sync").Infof("闪电同步任务完成，共拉取 %d 条，更新 %d 条", totalPulled, totalUpdated)
}

// -------------------- 批量处理单页数据 --------------------

// processLightningPage 处理一页数据（批量 SELECT IN + 内存比对）
func processLightningPage(ctx context.Context, dataList []gjson.Result) int {
	if len(dataList) == 0 {
		return 0
	}

	// 1. 提取所有 agg_order_id
	aggOrderIDs := make([]string, 0, len(dataList))
	apiData := make(map[string]map[string]string, len(dataList))

	for _, item := range dataList {
		aggOrderID := strings.TrimSpace(item.Get("agg_order_id").String())
		if aggOrderID == "" {
			continue
		}

		status := strings.TrimSpace(item.Get("status").String())

		aggOrderIDs = append(aggOrderIDs, aggOrderID)
		apiData[aggOrderID] = map[string]string{
			"status": status,
		}
	}

	if len(aggOrderIDs) == 0 {
		return 0
	}

	// 2. 一次性查询本地数据（SELECT IN，1次查询）
	query, args, err := sqlx.In(
		"SELECT id, agg_order_id, status FROM lc_study_sdorder WHERE agg_order_id IN (?)",
		aggOrderIDs,
	)
	if err != nil {
		SyncLog.With("task_type", "lightning_sync").Errorf("构建批量查询失败: %v", err)
		return 0
	}
	query = db.Rebind(query)

	var localRows []LightningSyncRow
	if err := db.SelectContext(ctx, &localRows, query, args...); err != nil {
		SyncLog.With("task_type", "lightning_sync").Errorf("批量查询本地数据失败: %v", err)
		return 0
	}

	// 构建本地数据 Map
	localMap := make(map[string]*LightningSyncRow, len(localRows))
	for i := range localRows {
		localMap[localRows[i].AggOrderID] = &localRows[i]
	}

	// 3. 内存比对，找出有变化的订单（带空值 Fallback 防止洗白）
	var needUpdate []struct {
		ID         int64
		AggOrderID string
		Status     string
	}

	for aggOrderID, apiFields := range apiData {
		local, exists := localMap[aggOrderID]
		if !exists {
			continue // 本地没有此订单，跳过
		}

		// 【修复补丁1】：如果 API 没返回这个字段，就用本地原本的值兜底，防止被洗白
		apiStatus := apiFields["status"]
		if apiStatus == "" {
			apiStatus = local.Status
		}

		hasChange := false

		// 比对逻辑
		if apiStatus != local.Status {
			hasChange = true
		}

		if hasChange {
			needUpdate = append(needUpdate, struct {
				ID         int64
				AggOrderID string
				Status     string
			}{
				ID:         local.ID,
				AggOrderID: aggOrderID,
				Status:     apiStatus,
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
			"UPDATE lc_study_sdorder SET status=? WHERE id=?",
			row.Status, row.ID)
		if err != nil {
			SyncLog.With("task_type", "lightning_sync").Errorf("更新订单 %s 失败: %v", row.AggOrderID, err)
		} else {
			updatedCount++
		}
	}

	return updatedCount
}

// -------------------- 辅助函数 --------------------

// truncateString 截断字符串（用于日志）
func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
