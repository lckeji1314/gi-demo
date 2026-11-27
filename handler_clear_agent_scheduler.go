package main

import (
	"context"
	"time"

	"github.com/jmoiron/sqlx"
)

// ================================
// 清除未消费代理调度器
// ================================

var clearAgentScheduler *DBTaskScheduler

// StartClearZeroAgentScheduler 启动清除未消费代理调度器
func StartClearZeroAgentScheduler() {
	clearAgentScheduler = NewDBTaskScheduler("clear_zero_agent", "清除未消费代理", time.Second, clearAgentRun)
	clearAgentScheduler.Start()
}

// clearAgentRun 执行清除任务
func clearAgentRun(taskID int64) {

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	successCount := 0
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		result, e := tx.Exec(`
			DELETE u FROM lc_study_user u
			LEFT JOIN (
				SELECT uid FROM lc_study_logs
				WHERE consume_amount != 0
				GROUP BY uid
			) l ON u.uid = l.uid
			WHERE l.uid IS NULL
			AND u.money = 0
			AND u.money2 = 0
		`)
		if e != nil {
			return e
		}
		affected, _ := result.RowsAffected()
		successCount = int(affected)
		return nil
	})

	if err == nil && successCount > 0 {
		SyncLog.With("task_type", "clear_zero_agent").Infof("清除未消费代理：成功删除%d个", successCount)
	}

	if taskID > 0 {
		db.Exec("UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", taskID)
	}
}

// StopClearZeroAgentScheduler 停止调度器
func StopClearZeroAgentScheduler() {
	if clearAgentScheduler != nil {
		clearAgentScheduler.Stop()
	}
}
