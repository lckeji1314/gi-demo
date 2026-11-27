package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	json "github.com/json-iterator/go"
)

// =============================================================================
// 批量同步调度器（前端触发，订单进度同步复用 Worker Pool）
// 前端 POST /api/order/list/batch_sync 传入 oids（最多200个）
// 复用 handler_order_sync.go 中完全相同的同步逻辑
// =============================================================================

const (
	batchSyncWorkerCount = 50              // Worker 并发数（复用同步逻辑，复用已有 Worker）
	batchSyncChanBuf     = 10000           // TaskChannel 缓冲
	batchSyncDBBufSize   = 500             // 批量落库阈值
	batchSyncDBInterval  = 1 * time.Second // 批量落库超时
	batchSyncMaxPerCall  = 200             // 每次最多处理200条
)

// -------------------- 全局变量 --------------------

var (
	batchSyncStopCh   chan struct{}
	batchSyncStopOnce sync.Once
	batchSyncRunning  atomic.Bool

	batchSyncTaskChan chan *OrderSyncTask
	batchSyncDBChan   chan *OrderSyncPayload
	batchSyncWg       sync.WaitGroup
	batchSyncBatchBuf []*OrderSyncPayload

	batchSyncMu     sync.Mutex
	batchSyncActive atomic.Bool
)

// -------------------- 启动与停止 --------------------

func StartBatchSyncScheduler() {
	batchSyncStopCh = make(chan struct{})
	batchSyncTaskChan = make(chan *OrderSyncTask, batchSyncChanBuf)
	batchSyncDBChan = make(chan *OrderSyncPayload, batchSyncChanBuf)
	batchSyncBatchBuf = make([]*OrderSyncPayload, 0, batchSyncDBBufSize)

	batchSyncWg.Add(1)
	go batchSyncWorkerPool()
	batchSyncWg.Add(1)
	go batchSyncBatchWriter()

	SyncLog.With("task_type", "batch_sync").Info("批量同步调度器启动成功")
}

func StopBatchSyncScheduler() {
	batchSyncStopOnce.Do(func() {
		close(batchSyncStopCh)
	})
	batchSyncWg.Wait()
	batchSyncFlushBatch()
}

// -------------------- Worker Pool --------------------

func batchSyncWorkerPool() {
	defer batchSyncWg.Done()
	for i := 0; i < batchSyncWorkerCount; i++ {
		batchSyncWg.Add(1)
		go batchSyncWorker(i)
	}
	// 阻塞直到 stopCh 关闭
	<-batchSyncStopCh
}

func batchSyncWorker(id int) {
	defer batchSyncWg.Done()
	for {
		select {
		case <-batchSyncStopCh:
			return
		case task, ok := <-batchSyncTaskChan:
			if !ok {
				return
			}
			// 【核心】完全复用 handler_order_sync.go 的同步逻辑
			batchSyncProcessTask(task)
		}
	}
}

// -------------------- 任务处理（复用 syncProcessTask） --------------------

func batchSyncProcessTask(task *OrderSyncTask) {
	oldPayload, hasOld := getOrderSyncCache(task.OID)

	tplPtr, err := GetTemplateCached(task.Hid, "query_order")
	if err != nil || tplPtr == nil {
		batchSyncPushUnchangedPayload(task, hasOld, oldPayload, "")
		return
	}
	tpl := *tplPtr

	huoyuanRow, err := GetHuoyuanByHidCached(context.Background(), task.Hid)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		batchSyncPushUnchangedPayload(task, hasOld, oldPayload, "")
		return
	}

	var ddremarkMap map[string]interface{}
	if task.Ddremark != "" {
		_ = json.Unmarshal([]byte(task.Ddremark), &ddremarkMap)
	}

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"hid":  task.Hid,
			"url":  huoyuanRow.URL,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		},
		Order: map[string]interface{}{
			"oid":    task.OID,
			"yid":    task.Yid,
			"kcname": task.Kcname,
			"user":   task.User,
			"pass":   task.Pass,
			"noun":   task.Noun,
			"kcid":   task.Kcid,
		},
		Ddremark: ddremarkMap,
	}

	var timeoutDuration time.Duration = 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeoutDuration)
	defer cancel()
	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)
	defer finishDiagnostics()

	result, err := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)
	if err != nil {
		SyncLog.With("task_type", "batch_sync").Errorf("【%s】API请求失败: %v", task.OID, err)
		batchSyncPushUnchangedPayload(task, hasOld, oldPayload, "")
		return
	}

	respStr := ""
	if rawStr, ok := result["raw"].(string); ok {
		respStr = rawStr
	}

	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	_, _, extData := ParseAPIResponse(respStr, respMapCfg, cb)

	respYid := extData["yid"]
	respKcname := extData["kcname"]
	statusText := extData["status_text"]
	remarks := extData["remarks"]
	process := extData["process"]
	ksks := extData["ksks"]
	ksjs := extData["ksjs"]

	// 防洗白拦截
	if statusText == "" && remarks == "" && process == "" {
		batchSyncPushUnchangedPayload(task, hasOld, oldPayload, "")
		return
	}

	cleanRemarks := strings.TrimSpace(remarks)
	cleanProcess := strings.TrimSpace(process)
	if cleanRemarks == "" && cleanProcess != "" {
		remarks = cleanProcess
	} else if cleanRemarks != "" && cleanProcess != "" && cleanRemarks != cleanProcess {
		remarks = cleanProcess + " " + cleanRemarks
	}

	// 安全校验
	if task.Yid != "" {
		if respYid != "" && respYid != task.Yid {
			batchSyncPushUnchangedPayload(task, hasOld, oldPayload, statusText)
			return
		}
	} else {
		if respKcname != "" && respKcname != task.Kcname {
			batchSyncPushUnchangedPayload(task, hasOld, oldPayload, statusText)
			return
		}
	}

	isChanged := false
	isLog := false

	oldYid := ""
	oldStatus := ""
	oldRemarks := ""
	oldProcess := ""
	oldKsks := ""
	oldKsjs := ""

	if hasOld && oldPayload != nil {
		oldYid = oldPayload.Yid
		oldStatus = oldPayload.Status
		oldRemarks = oldPayload.Remarks
		oldProcess = oldPayload.Process
		oldKsks = oldPayload.ExamStart
		oldKsjs = oldPayload.ExamEnd
	}

	if respYid != "" && respYid != oldYid {
		isChanged = true
	}
	if statusText != "" && statusText != oldStatus {
		isChanged = true
	}
	if remarks != "" && remarks != oldRemarks {
		isChanged = true
	}
	if process != "" && process != oldProcess {
		isChanged = true
	}
	if ksks != "" && ksks != oldKsks {
		isChanged = true
	}
	if ksjs != "" && ksjs != oldKsjs {
		isChanged = true
	}

	if remarks != "" && remarks != oldRemarks {
		isLog = true
	}

	finalYid := respYid
	if finalYid == "" {
		finalYid = task.Yid
	}

	payload := &OrderSyncPayload{
		OID:       task.OID,
		UID:       fmt.Sprintf("%d", task.UID),
		Yid:       finalYid,
		Status:    statusText,
		Remarks:   remarks,
		Process:   process,
		ExamStart: ksks,
		ExamEnd:   ksjs,
		IsChanged: isChanged,
		IsLog:     isLog,
	}

	select {
	case batchSyncDBChan <- payload:
	case <-batchSyncStopCh:
	}
}

func batchSyncIsFinalStatus(status string) bool {
	return orderSyncIsFinalStatus(status)
}

func batchSyncPushUnchangedPayload(task *OrderSyncTask, hasOld bool, old *OrderSyncPayload, statusText string) {
	if task == nil {
		return
	}

	yid, status, remarks, process, examStart, examEnd := "", strings.TrimSpace(statusText), "", "", "", ""

	if hasOld && old != nil {
		yid = old.Yid
		if status == "" {
			status = old.Status
		}
		remarks = old.Remarks
		process = old.Process
		examStart = old.ExamStart
		examEnd = old.ExamEnd
	}

	payload := &OrderSyncPayload{
		OID:       task.OID,
		UID:       fmt.Sprintf("%d", task.UID),
		Yid:       yid,
		Status:    status,
		Remarks:   remarks,
		Process:   process,
		ExamStart: examStart,
		ExamEnd:   examEnd,
		IsChanged: false,
		IsLog:     false,
		Task:      task,
	}

	select {
	case batchSyncDBChan <- payload:
	case <-batchSyncStopCh:
	}
}

// -------------------- 批量写聚合器 --------------------

func batchSyncBatchWriter() {
	defer batchSyncWg.Done()
	ticker := time.NewTicker(batchSyncDBInterval)
	defer ticker.Stop()

	for {
		select {
		case <-batchSyncStopCh:
			return
		case payload, ok := <-batchSyncDBChan:
			if !ok {
				return
			}
			batchSyncBatchBuf = append(batchSyncBatchBuf, payload)
			if len(batchSyncBatchBuf) >= batchSyncDBBufSize {
				batchSyncFlushBatch()
			}
		case <-ticker.C:
			if len(batchSyncBatchBuf) > 0 {
				batchSyncFlushBatch()
			}
		}
	}
}

func batchSyncFlushBatch() {
	if len(batchSyncBatchBuf) == 0 {
		return
	}

	buf := batchSyncBatchBuf
	batchSyncBatchBuf = batchSyncBatchBuf[:0]

	orderUpdates := make([]*OrderSyncPayload, 0, len(buf))
	logInserts := make([]*OrderSyncPayload, 0, len(buf))
	removeCache := make([]string, 0, len(buf))

	for _, p := range buf {
		orderUpdates = append(orderUpdates, p)
		if p.IsLog {
			logInserts = append(logInserts, p)
		}
		removeCache = append(removeCache, p.OID)
	}

	if len(orderUpdates) > 0 {
		batchSyncBatchUpdateOrders(orderUpdates)
	}
	if len(logInserts) > 0 {
		batchSyncBatchInsertLogs(logInserts)
	}
	// SSE 推送已在 batchSyncBatchInsertLogs 内部完成：写库成功后使用数据库自增 ID 写入 Redis Stream。

	for _, oid := range removeCache {
		delOrderSyncCache(oid)
	}

	for _, p := range orderUpdates {
		if p.IsChanged {
			if p.IsLog {
				SyncLog.With("task_type", "batch_sync").Infof("【订单:%s】同步成功，状态变为:%s，并记录了新进度", p.OID, p.Status)
			} else {
				SyncLog.With("task_type", "batch_sync").Infof("【订单:%s】同步成功，状态变为:%s", p.OID, p.Status)
			}
		}
	}
}

func batchSyncBatchUpdateOrders(items []*OrderSyncPayload) {
	_ = orderSyncBatchUpdateOrders(items, "batch_sync")
}

func batchSyncBatchInsertLogs(items []*OrderSyncPayload) {
	_ = orderSyncBatchInsertLogs(items, "batch_sync")
}

// -------------------- HTTP Handler --------------------

// batchSyncOrderHandler POST /api/order/list/batch_sync
func batchSyncOrderHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oids []string `json:"oids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendParamError(w, "参数格式错误：请提交 JSON：{\"oids\":[\"订单ID\"]}", "oids")
		return
	}
	if len(payload.Oids) == 0 {
		sendParamError(w, "oids 不能为空，至少传 1 个订单ID", "oids")
		return
	}
	if len(payload.Oids) > batchSyncMaxPerCall {
		sendError(w, fmt.Sprintf("oids 最多一次提交%d个订单", batchSyncMaxPerCall), 400, map[string]interface{}{"field": "oids", "max": batchSyncMaxPerCall})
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
		sendParamError(w, "oids 不能为空，订单ID不能是空字符串", "oids")
		return
	}

	batchSyncMu.Lock()
	if batchSyncActive.Load() {
		batchSyncMu.Unlock()
		sendError(w, "已有批量同步任务正在执行，请稍后再试", 429)
		return
	}
	batchSyncActive.Store(true)
	batchSyncMu.Unlock()

	go func() {
		defer batchSyncActive.Store(false)

		// 1. 查询订单详情（包含同步所需全部字段）
		oidPlaceholders := ""
		queryArgs := make([]interface{}, 0, len(validOids))
		for i, oid := range validOids {
			if i > 0 {
				oidPlaceholders += ", "
			}
			oidPlaceholders += "?"
			queryArgs = append(queryArgs, oid)
		}

		query := fmt.Sprintf(`
			SELECT oid, uid, yid, kcname, user, pass, noun, kcid, hid, ddremark,
			       DATE_FORMAT(addtime, '%%Y-%%m-%%d %%H:%%i:%%s') as addtime,
			       COALESCE(status,'') as status, COALESCE(remarks,'') as remarks,
			       COALESCE(process,'') as process, COALESCE(examStartTime,'') as examStartTime, COALESCE(examEndTime,'') as examEndTime
			FROM lc_study_order
			WHERE oid IN (%s)
			  AND hid != '' AND hid IS NOT NULL
		`, oidPlaceholders)

		var rows []struct {
			OID       string `db:"oid"`
			UID       int64  `db:"uid"`
			Yid       string `db:"yid"`
			Kcname    string `db:"kcname"`
			User      string `db:"user"`
			Pass      string `db:"pass"`
			Noun      string `db:"noun"`
			Kcid      string `db:"kcid"`
			Hid       string `db:"hid"`
			Ddremark  string `db:"ddremark"`
			Addtime   string `db:"addtime"`
			Status    string `db:"status"`
			Remarks   string `db:"remarks"`
			Process   string `db:"process"`
			ExamStart string `db:"examStartTime"`
			ExamEnd   string `db:"examEndTime"`
		}

		err := db.Select(&rows, query, queryArgs...)
		if err != nil {
			SyncLog.With("task_type", "batch_sync").Errorf("批量同步查询订单失败: %v", err)
			return
		}

		if len(rows) == 0 {
			return
		}

		enqueued := 0
		for _, r := range rows {
			if _, found := getOrderSyncCache(r.OID); found {
				continue
			}

			setOrderSyncCache(r.OID, &OrderSyncPayload{
				Yid:       r.Yid,
				Status:    r.Status,
				Remarks:   r.Remarks,
				Process:   r.Process,
				ExamStart: r.ExamStart,
				ExamEnd:   r.ExamEnd,
			})

			task := &OrderSyncTask{
				OID:      r.OID,
				UID:      r.UID,
				Yid:      r.Yid,
				Kcname:   r.Kcname,
				User:     r.User,
				Pass:     r.Pass,
				Noun:     r.Noun,
				Kcid:     r.Kcid,
				Hid:      r.Hid,
				Ddremark: r.Ddremark,
				Addtime:  r.Addtime,
			}

			select {
			case batchSyncTaskChan <- task:
				enqueued++
			case <-batchSyncStopCh:
				delOrderSyncCache(r.OID)
				return
			}
		}

		SyncLog.With("task_type", "batch_sync").Infof("批量同步任务启动，入队:%d个", enqueued)
	}()

	sendSuccess(w, map[string]interface{}{
		"total":     len(validOids),
		"submitted": true,
	}, fmt.Sprintf("已提交%d个同步任务，后台执行中", len(validOids)))
}
