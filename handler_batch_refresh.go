package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	json "github.com/json-iterator/go"
)

// ================================
// 批量补刷消费者
// 前端 POST /api/order/batch_refresh 传入 oids（最多200个）
// N 个 Worker Goroutine 并发执行补刷，逻辑复用 doRefreshOrder
// ================================

const (
	refreshWorkerCount = 10
	refreshChanBufSize = 2000
	maxBatchRefresh    = 200
)

type RefreshTask struct {
	OID  string
	Wg   *sync.WaitGroup
	Succ *atomic.Int64
	Fail *atomic.Int64
}

var (
	refreshChan   chan RefreshTask
	refreshStopCh chan struct{}
	refreshWg     sync.WaitGroup
	isRefreshing  atomic.Bool
	refreshMu     sync.Mutex
)

func StartRefreshWorkerPool() {
	refreshChan = make(chan RefreshTask, refreshChanBufSize)
	refreshStopCh = make(chan struct{})
	for i := 0; i < refreshWorkerCount; i++ {
		refreshWg.Add(1)
		go refreshWorker(i)
	}
}

func StopRefreshWorkerPool() {
	select {
	case <-refreshStopCh:
	default:
		close(refreshStopCh)
	}
	close(refreshChan)
	refreshWg.Wait()
}

// batchRefreshOrderHandler POST /api/order/batch_refresh
func batchRefreshOrderHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oids []string `json:"oids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	if len(payload.Oids) == 0 {
		sendError(w, "订单ID列表为空", 400)
		return
	}
	if len(payload.Oids) > maxBatchRefresh {
		sendError(w, fmt.Sprintf("最多一次提交%d个订单", maxBatchRefresh), 400)
		return
	}

	// 去重 + 过滤空值
	seen := make(map[string]struct{}, len(payload.Oids))
	validOids := make([]string, 0, len(payload.Oids))
	for _, oid := range payload.Oids {
		s := strings.TrimSpace(oid)
		if s != "" {
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				validOids = append(validOids, s)
			}
		}
	}
	if len(validOids) == 0 {
		sendError(w, "没有有效的订单ID", 400)
		return
	}

	refreshMu.Lock()
	if isRefreshing.Load() {
		refreshMu.Unlock()
		sendError(w, "已有批量补刷任务正在执行，请稍后再试", 429)
		return
	}
	isRefreshing.Store(true)
	refreshMu.Unlock()

	// 【重构】启动一个大管家协程，真正管理这一批次任务的生命周期
	go func() {
		defer isRefreshing.Store(false) // 只有当这批任务真干完了，才释放锁放行下一批

		var batchWg sync.WaitGroup
		batchWg.Add(len(validOids))

		// 批次内局部统计
		var succCount atomic.Int64
		var failCount atomic.Int64

		// 1. 入队
		for _, oid := range validOids {
			select {
			case refreshChan <- RefreshTask{
				OID:  oid,
				Wg:   &batchWg,
				Succ: &succCount,
				Fail: &failCount,
			}:
			case <-refreshStopCh:
				return
			}
		}

		// 2. 阻塞等待所有 Worker 把这批任务干完
		batchWg.Wait()

		// 3. 打印本次批处理的最终统计结果
		SyncLog.With("task_type", "batch_refresh").Infof("【批量补刷结束】本次共提交%d个, 成功:%d, 失败:%d",
			len(validOids), succCount.Load(), failCount.Load())
	}()

	sendSuccess(w, map[string]interface{}{
		"total":     len(validOids),
		"submitted": true,
	}, fmt.Sprintf("已提交%d个补刷任务，后台防并发执行中", len(validOids)))
}

func refreshWorker(id int) {
	defer refreshWg.Done()
	for {
		select {
		case <-refreshStopCh:
			return
		case task, ok := <-refreshChan:
			if !ok {
				return
			}

			// 执行具体业务逻辑
			success, _ := doRefreshOrder(task.OID)

			// 更新当前批次的统计数据
			if success && task.Succ != nil {
				task.Succ.Add(1)
			} else if !success && task.Fail != nil {
				task.Fail.Add(1)
			}

			// 通知大管家：这个任务我做完了
			if task.Wg != nil {
				task.Wg.Done()
			}
		}
	}
}
