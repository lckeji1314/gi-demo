package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
)

const (
	youyouBatchSize = 40
	youyouWorkers   = 4
)

type youyouPendingOrder struct {
	ID      int64  `db:"id"`
	UID     int64  `db:"uid"`
	TaskID  string `db:"task_id"`
	Service string `db:"service_type"`
}

// 新服务必须先定义状态协议，才允许进入后台扫描。同步文本订单不走任务查询。
var youyouAsyncServices = func() []string {
	names := []string{youyouGraduationService}
	for service := range youyouStatusSpecs {
		names = append(names, service)
	}
	slices.Sort(names)
	return names
}()

func syncYouyouOrder(ctx context.Context, order youyouPendingOrder) error {
	if order.Service != youyouGraduationService {
		_, err := syncYouyouTask(ctx, order.Service, order.TaskID)
		return err
	}
	// 毕业设计的 task_id 是本地草稿 ID。复用原有的上游对账、论文合成和退款流程，绝不重提订单。
	draft, err := graduationOwnedDraft(ctx, order.UID, order.TaskID)
	if err != nil {
		return err
	}
	if draft.OrderID != order.ID {
		return errors.New("毕业设计订单与草稿不匹配")
	}
	_, err = graduationSyncStatus(ctx, draft)
	return err
}

// 按 id 翻页，不修改业务 update_time（下载过期时间可能依赖它）。每轮即使遇到
// 长期无响应的历史订单也会继续前进，游标到底后从最新订单重新开始。
func syncYouyouBatch(ctx context.Context, before int64, syncOrder func(context.Context, youyouPendingOrder) error) (int64, error) {
	query := `SELECT id, uid, task_id, service_type FROM lc_study_yy_order
		WHERE status NOT IN ('completed','failed') AND refunded = 0 AND task_id <> '' AND service_type IN (?)`
	args := []any{youyouAsyncServices}
	if before > 0 {
		query += " AND id < ?"
		args = append(args, before)
	}
	query, args, err := sqlx.In(query+" ORDER BY id DESC LIMIT ?", append(args, youyouBatchSize+1)...)
	if err != nil {
		return before, err
	}
	var orders []youyouPendingOrder
	if err := db.SelectContext(ctx, &orders, query, args...); err != nil {
		return before, err
	}
	if len(orders) == 0 {
		return 0, nil
	}

	jobs := make(chan youyouPendingOrder)
	var wg sync.WaitGroup
	for range min(youyouWorkers, len(orders)) {
		wg.Go(func() {
			for order := range jobs {
				itemCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				err := syncOrder(itemCtx, order)
				cancel()
				if err != nil && ctx.Err() == nil {
					SyncLog.With("task_type", "youyou_sync").Warnf("优优订单 #%d (%s) 暂未同步，将重试", order.ID, order.Service)
				}
			}
		})
	}
	defer wg.Wait()
	defer close(jobs)
	for _, order := range orders[:min(youyouBatchSize, len(orders))] {
		if ctx.Err() != nil {
			return before, ctx.Err()
		}
		select {
		case <-ctx.Done():
			return before, ctx.Err()
		case jobs <- order:
			before = order.ID
		}
	}
	if len(orders) <= youyouBatchSize {
		return 0, nil
	}
	return before, nil
}

// 启动立即补查，之后每 30 秒运行一轮。单循环等待上一轮结束，不并发叠加批次。
func StartYouyouSync(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	var before int64
	for ctx.Err() == nil {
		pass, cancel := context.WithTimeout(ctx, 25*time.Second)
		next, err := syncYouyouBatch(pass, before, syncYouyouOrder)
		cancel()
		before = next
		if err != nil && ctx.Err() == nil {
			SyncLog.With("task_type", "youyou_sync").Warnf("优优同步批次未完成: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
