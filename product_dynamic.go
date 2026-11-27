package main

import (
	"context"
	"strings"
	"time"

	"go.uber.org/zap"
)

// 商品动态：商品同步时把 上新/涨价/降价/改名/说明更新/下架 异步写入 lc_study_product_dynamics，
// 供用户端"项目动态"页展示。仿 order_log 的削峰队列 + 批量 Worker。
// 刻意不含 interface_id / docking 等敏感信息。

// ProductDynamicEntry 单条商品动态
type ProductDynamicEntry struct {
	CID        int64
	Name       string
	ChangeType string // new/price_up/price_down/rename/content/offline
	OldVal     string
	NewVal     string
	Fenlei     int64
	CreatedAt  time.Time
}

// productDynamicQueue 商品动态队列（非阻塞异步写入）
var productDynamicQueue = make(chan ProductDynamicEntry, 2000)

// insertProductDynamic 非阻塞入队；队列满则 50ms 重试，仍满则丢弃（动态非关键数据，不降级同步写以免拖慢同步）
func insertProductDynamic(e ProductDynamicEntry) {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}

	select {
	case productDynamicQueue <- e:
		return
	default:
	}

	timer := time.NewTimer(50 * time.Millisecond)
	defer timer.Stop()

	select {
	case productDynamicQueue <- e:
		return
	case <-timer.C:
		if SyncLog != nil {
			SyncLog.With("task_type", "product_sync").Warnf("商品动态队列已满，丢弃动态 cid=%d type=%s", e.CID, e.ChangeType)
		}
		return
	}
}

// startProductDynamicWorker 后台守护：批量写入 lc_study_product_dynamics + 定时 flush + 降级单条
func startProductDynamicWorker(ctx context.Context, batchSize int, flushInterval time.Duration) {
	if batchSize <= 0 {
		batchSize = 50
	}
	if flushInterval <= 0 {
		flushInterval = 2 * time.Second
	}

	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()

	batch := make([]ProductDynamicEntry, 0, batchSize)

	insertOne := func(e ProductDynamicEntry) {
		_, err := db.Exec(
			"INSERT INTO lc_study_product_dynamics (cid, product_name, change_type, old_value, new_value, fenlei, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			e.CID, e.Name, e.ChangeType, e.OldVal, e.NewVal, e.Fenlei, e.CreatedAt.Format("2006-01-02 15:04:05"),
		)
		if err != nil {
			zap.L().Error("单条写入商品动态失败", zap.Error(err), zap.Int64("cid", e.CID))
		}
	}

	flush := func() {
		if len(batch) == 0 {
			return
		}
		items := batch
		batch = make([]ProductDynamicEntry, 0, batchSize)

		valBuf := strings.Builder{}
		args := make([]interface{}, 0, len(items)*7)
		for i, e := range items {
			if i > 0 {
				valBuf.WriteString(", ")
			}
			valBuf.WriteString("(?, ?, ?, ?, ?, ?, ?)")
			args = append(args, e.CID, e.Name, e.ChangeType, e.OldVal, e.NewVal, e.Fenlei, e.CreatedAt.Format("2006-01-02 15:04:05"))
		}

		query := "INSERT INTO lc_study_product_dynamics (cid, product_name, change_type, old_value, new_value, fenlei, created_at) VALUES " + valBuf.String()
		if _, err := db.Exec(query, args...); err != nil {
			zap.L().Error("批量写入商品动态失败，降级单条写入", zap.Error(err))
			for _, item := range items {
				insertOne(item)
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			flush()
			return
		case e := <-productDynamicQueue:
			batch = append(batch, e)
			if len(batch) >= batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}
