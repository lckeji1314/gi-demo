package main

import (
	"context"
	"database/sql"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robfig/cron/v3"
)

// =============================================================================
// 实习打卡（泰山源台）订单同步调度器
// 功能：定时调用源台 yunOrder 接口拉取订单最新状态，回写本地 lc_study_cop_order
//       复用前端「拉取进度」同一套逻辑 syncCopOrdersFromUpstream，
//       含官方 sxdkId=0 历史订单修复
// 配置来源：lc_study_sync_task 表，task_key = 'cop_sxdk_sync'
// 官方对接文档（五、添加计划任务同步订单信息）建议频率：2-5 分钟一次
// 架构：单任务顺序执行 + 热更新引擎
// =============================================================================

// -------------------- 常量 --------------------

const copSyncTaskKey = "cop_sxdk_sync" // 数据库任务配置 key

// -------------------- 全局变量 --------------------

var (
	copSyncStopCh      chan struct{}
	copSyncStopOnce    sync.Once
	copSyncTaskID      int64
	copSyncTaskEnabled atomic.Bool
	copSyncMutex       sync.Mutex

	copSyncCron        *cron.Cron
	copSyncCronMu      sync.Mutex
	copSyncCronID      cron.EntryID
	currentCopCronExpr string
)

// -------------------- 启动与停止 --------------------

// StartCopSyncScheduler 启动实习打卡同步调度器
func StartCopSyncScheduler() {
	copSyncCron = cron.New(cron.WithSeconds())
	copSyncStopCh = make(chan struct{})

	copSyncCheck()

	go copSyncWatcher()
}

// StopCopSyncScheduler 停止实习打卡同步调度器
func StopCopSyncScheduler() {
	copSyncStopOnce.Do(func() {
		close(copSyncStopCh)
	})
	copSyncCronMu.Lock()
	defer copSyncCronMu.Unlock()
	if copSyncCron != nil {
		copSyncCron.Stop()
	}
}

// -------------------- 热更新引擎 --------------------

// copSyncWatcher 热更新轮询引擎（每分钟检查配置变更）
func copSyncWatcher() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-copSyncStopCh:
			return
		case <-ticker.C:
			copSyncCheck()
		}
	}
}

// copSyncCheck 检查并热更新配置（支持开关和频率热替换）
func copSyncCheck() {
	var task struct {
		ID             int64  `db:"id"`
		IsEnabled      bool   `db:"is_enabled"`
		CronExpression string `db:"cron_expression"`
	}
	err := db.Get(&task, "SELECT id, is_enabled, cron_expression FROM lc_study_sync_task WHERE task_key = ? LIMIT 1", copSyncTaskKey)
	if err != nil {
		if err == sql.ErrNoRows {
			return
		}
		SyncLog.With("task_type", "cop_sync").Errorf("查询任务配置失败: %v", err)
		return
	}

	copSyncTaskID = task.ID
	copSyncTaskEnabled.Store(task.IsEnabled)

	if !task.IsEnabled || task.CronExpression == "" {
		copSyncCronMu.Lock()
		if copSyncCronID > 0 {
			copSyncCron.Remove(copSyncCronID)
			copSyncCronID = 0
			currentCopCronExpr = ""
		}
		copSyncCronMu.Unlock()
		return
	}

	copSyncCronMu.Lock()
	defer copSyncCronMu.Unlock()

	if currentCopCronExpr != task.CronExpression {
		_, parseErr := parseCronExpr(task.CronExpression)
		if parseErr != nil {
			SyncLog.With("task_type", "cop_sync").Errorf("Cron表达式解析失败: %s, 错误: %v", task.CronExpression, parseErr)
			return
		}

		if copSyncCronID > 0 {
			copSyncCron.Remove(copSyncCronID)
			copSyncCronID = 0
		}

		newID, err := copSyncCron.AddFunc(task.CronExpression, runCopSyncTask)
		if err != nil {
			// 旧任务已在上面被摘除。此处必须清空 currentCopCronExpr，否则管理员把表达式
			// 改回原值时会被上面的相等判断短路，导致永远不再重新注册（静默停止同步）。
			currentCopCronExpr = ""
			SyncLog.With("task_type", "cop_sync").Errorf("注册Cron任务失败: %s, 错误: %v", task.CronExpression, err)
			return
		}

		copSyncCronID = newID
		currentCopCronExpr = task.CronExpression

		copSyncCron.Start()
	}
}

// -------------------- 调度器核心 --------------------

func runCopSyncTask() {
	if !copSyncTaskEnabled.Load() {
		return
	}

	// TryLock 防重入：上次任务未完成则跳过
	if !copSyncMutex.TryLock() {
		SyncLog.With("task_type", "cop_sync").Warnf("上次同步任务尚未完成，跳过本次调度")
		return
	}
	defer copSyncMutex.Unlock()

	defer func() {
		if r := recover(); r != nil {
			SyncLog.With("task_type", "cop_sync").Errorf("实习打卡同步任务发生Panic: %v", r)
		}
	}()

	if copSyncTaskID > 0 {
		db.Exec("UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", copSyncTaskID)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)

	defer finishDiagnostics()

	result, err := syncCopOrdersFromUpstream(ctx)
	if err != nil {
		logUpstreamFailure(ctx, "cop.sync", err, "")
		return
	}

	SyncLog.With("task_type", "cop_sync").Infof(
		"拉取完成！同步：'%d'条成功，更新 %d 条，修复订单：'%d'条",
		result.Count, result.UpdateCount, result.FixCount)
}
