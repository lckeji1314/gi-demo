package main

import (
	"context"
	"sync"
	"time"
)

var xtScheduler *DBTaskScheduler
var xtSyncLock sync.Mutex
var xtSyncCancel context.CancelFunc
var xtSyncCursor int64

func startXingtuScheduler() {
	ctx, cancel := context.WithCancel(context.Background())
	xtSyncCancel = cancel
	xtScheduler = NewDBTaskScheduler("xingtu_sync", "星途运动同步", time.Minute, func(int64) { runXingtuSync(ctx) })
	xtScheduler.Start()
}
func stopXingtuScheduler() {
	if xtSyncCancel != nil {
		xtSyncCancel()
	}
	if xtScheduler != nil {
		xtScheduler.Stop()
	}
}
func runXingtuSync(parent context.Context) {
	logger := SyncLog.With("task_type", "xingtu_sync")
	if !xtSyncLock.TryLock() {
		logger.Warn("星途运动同步跳过：上一轮仍在执行")
		return
	}
	defer xtSyncLock.Unlock()
	started := time.Now()
	logger.Infof("星途运动同步开始，游标: %d", xtSyncCursor)
	ctx, cancel := context.WithTimeout(parent, 8*time.Minute)
	defer cancel()
	c, err := xtNewClient(ctx)
	if err != nil {
		logger.Errorf("星途运动同步失败：初始化货源失败，%v", err)
		return
	}
	// 游标轮转，避免没有状态变化的前100笔订单阻塞后面的订单。
	rows := []xtOrderRow{}
	if err = db.SelectContext(ctx, &rows, "SELECT * FROM xl_study_xt_order o WHERE source_id=? AND id>? AND state<>'rejected' AND (state='pending' OR status NOT IN (7,8) OR EXISTS(SELECT 1 FROM xl_study_xt_edit e WHERE e.order_id=o.id AND e.state='pending')) ORDER BY id LIMIT 100", c.sourceID, xtSyncCursor); err != nil {
		// SQL errors are recorded by loggedDB; keep task logs free of raw database details.
		logger.Error("星途运动同步失败：查询待同步订单失败，请查看后端数据库错误日志")
		return
	}
	if len(rows) == 0 {
		logger.Infof("星途运动同步完成：当前货源本轮游标范围内无待同步订单，游标重置，耗时: %s", time.Since(started).Round(time.Millisecond))
		xtSyncCursor = 0
		return
	}
	processed, failed := 0, 0
	for _, row := range rows {
		if ctx.Err() != nil {
			logger.Warnf("星途运动同步中断：%v，本轮选取: %d，已处理: %d，未确认: %d，耗时: %s", ctx.Err(), len(rows), processed, failed, time.Since(started).Round(time.Millisecond))
			return
		}
		xtSyncCursor = row.ID
		if _, err = xtSync(ctx, c, row); err != nil {
			failed++
			logger.Warnf("星途订单 #%d 同步暂未确认", row.ID)
		}
		processed++
	}
	if ctx.Err() != nil {
		logger.Warnf("星途运动同步中断：%v，本轮选取: %d，已处理: %d，未确认: %d，耗时: %s", ctx.Err(), len(rows), processed, failed, time.Since(started).Round(time.Millisecond))
		return
	}
	if len(rows) < 100 {
		xtSyncCursor = 0
	}
	logger.Infof("星途运动同步完成，本轮选取: %d，已处理: %d，未确认: %d，下轮游标: %d，耗时: %s", len(rows), processed, failed, xtSyncCursor, time.Since(started).Round(time.Millisecond))
}
