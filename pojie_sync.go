package main

import (
	"context"
	"sync"
	"time"
)

var pjScheduler *DBTaskScheduler
var pjSyncCancel context.CancelFunc
var pjSyncLock sync.Mutex
var pjSyncCursor int64

func startPojieSyncScheduler() {
	ctx, cancel := context.WithCancel(context.Background())
	pjSyncCancel = cancel
	pjScheduler = NewDBTaskScheduler("pojie_sync", "破界运动同步", time.Minute, func(int64) { runPojieSync(ctx) })
	pjScheduler.Start()
}
func stopPojieSyncScheduler() {
	if pjSyncCancel != nil {
		pjSyncCancel()
	}
	if pjScheduler != nil {
		pjScheduler.Stop()
	}
}
func runPojieSync(parent context.Context) {
	if !pjSyncLock.TryLock() {
		return
	}
	defer pjSyncLock.Unlock()
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	c, e := pjNewClient(ctx)
	if e != nil {
		return
	}
	logger := SyncLog.With("task_type", "pojie_sync")
	rows := []pjOrderRow{}
	e = db.SelectContext(ctx, &rows, pjOrderSelect+" WHERE source_id=? AND id>? AND state<>'rejected' AND refund_state<>'done' AND (state='pending' OR status<>'已完成' OR refund_state IN ('sending','acknowledged')) ORDER BY id LIMIT 40", c.sourceID, pjSyncCursor)
	if e != nil {
		logger.Error("破界同步读取订单失败")
		return
	}
	if len(rows) == 0 {
		pjSyncCursor = 0
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		pjSyncCursor = row.ID
		if _, e = pjSync(ctx, c, row); e != nil {
			logger.Warnf("破界订单 #%d 同步待核对", row.ID)
		}
	}
	if len(rows) < 40 {
		pjSyncCursor = 0
	}
}
