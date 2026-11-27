package main

import (
	"context"
	"time"
)

// ArchiveOldOrderLogs 归档 90 天前的订单日志到历史表
// 建议每天凌晨 3 点执行一次
func ArchiveOldOrderLogs() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// 1. 创建归档表（如果不存在）
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS lc_study_order_logs_archive LIKE lc_study_order_logs
	`)
	if err != nil {
		SyncLog.With("task_type", "log_archive").Errorf("创建归档表失败: %v", err)
		return err
	}

	// 2. 分批归档 90 天前的数据（每次 5 万条，避免锁表）
	batchSize := 50000
	archivedTotal := 0

	for {
		// 插入到归档表
		result, err := db.ExecContext(ctx, `
			INSERT INTO lc_study_order_logs_archive
			SELECT * FROM lc_study_order_logs
			WHERE created_at < DATE_SUB(NOW(), INTERVAL 90 DAY)
			ORDER BY id ASC
			LIMIT ?
		`, batchSize)

		if err != nil {
			SyncLog.With("task_type", "log_archive").Errorf("归档数据失败: %v", err)
			return err
		}

		affected, _ := result.RowsAffected()
		if affected == 0 {
			break
		}

		// 从主表删除已归档的数据
		_, err = db.ExecContext(ctx, `
			DELETE FROM lc_study_order_logs
			WHERE created_at < DATE_SUB(NOW(), INTERVAL 90 DAY)
			ORDER BY id ASC
			LIMIT ?
		`, batchSize)

		if err != nil {
			SyncLog.With("task_type", "log_archive").Errorf("删除已归档数据失败: %v", err)
			return err
		}

		archivedTotal += int(affected)
		SyncLog.With("task_type", "log_archive").Infof("已归档 %d 条日志记录", archivedTotal)

		// 每批之间暂停 1 秒，避免影响业务
		time.Sleep(time.Second)
	}

	if archivedTotal > 0 {
		SyncLog.With("task_type", "log_archive").Infof("归档完成，总计归档 %d 条记录", archivedTotal)
	}

	return nil
}

// 在定时任务中注册（如果有定时任务框架）
func init() {
	// 每天凌晨 3 点执行归档
	if syncCron != nil {
		_, _ = syncCron.AddFunc("0 0 3 * * *", func() {
			if err := ArchiveOldOrderLogs(); err != nil {
				SyncLog.With("task_type", "log_archive").Errorf("日志归档失败: %v", err)
			}
		})
	}
}
