package main

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	json "github.com/json-iterator/go"
	"github.com/robfig/cron/v3"
)

// =============================================================================
// 工单同步调度器
// 查询 lc_study_tickets 中 status=0 的工单，通过模板调用上游API获取回复，
// 根据模板 resp_map 中是否配置 status_map 分两种策略更新本地工单记录。
// =============================================================================

// -------------------- 常量与配置 --------------------

const (
	workorderWorkerCount = 5   // Worker 并发数，低频场景不需要高并发
	workorderChanBuffer  = 200 // Channel 缓冲大小
	workorderQueryLimit  = 100 // 每次最多查询工单数，够用即可
)

// -------------------- 全局变量 --------------------

var (
	workorderChan      chan string    // 工单 ID Channel
	workorderStopCh    chan struct{}  // 停止信号
	workorderWg        sync.WaitGroup // Worker 等待组
	isWorkorderSyncing atomic.Bool    // 生产者防重入锁
	workorderTaskID    int64          // 任务记录ID（lc_study_sync_task）
	workorderEnabled   atomic.Bool    // 任务是否启用

	workorderCronScheduler *cron.Cron    // 全局 Cron 调度器实例
	workorderCronEntryID   cron.EntryID  // 当前运行的 Cron 任务 ID
	currentWorkorderCron   string        // 内存中记录的当前 Cron 表达式
	workorderCronMu        sync.Mutex    // 保护 Cron 任务热替换
	workorderConfigStopCh  chan struct{} // 停止配置热更新协程的信号
)

// -------------------- 数据结构 --------------------

// TicketRow 工单行结构体（数据库映射）
type TicketRow struct {
	ID           string `db:"id"`
	UID          int64  `db:"uid"`
	OrderID      string `db:"order_id"`
	Platform     string `db:"platform"`
	SuperOrderID string `db:"super_order_id"`
	SuperGid     string `db:"super_gid"`
	Title        string `db:"title"`
	Content      string `db:"content"`
	Answer       string `db:"answer"`
	Status       int    `db:"status"`
	CreatedAt    string `db:"created_at"`
}

// TicketSyncPayload 工单同步处理结果
type TicketSyncPayload struct {
	ID           string
	UID          int64
	OrderID      string
	Platform     string
	SuperOrderID string
	Answer       string
	RespStatus   string // API 返回的原始 status 字段值
}

// -------------------- 调度器生命周期 --------------------

// StartWorkorderSyncScheduler 启动工单同步调度器
func StartWorkorderSyncScheduler() {
	workorderChan = make(chan string, workorderChanBuffer)
	workorderStopCh = make(chan struct{})
	workorderConfigStopCh = make(chan struct{})

	workorderCronScheduler = cron.New(cron.WithSeconds())
	workorderCronScheduler.Start()

	refreshWorkorderSyncTaskConfig()

	// 启动 Worker
	for i := 0; i < workorderWorkerCount; i++ {
		workorderWg.Add(1)
		go workorderWorker(i)
	}

	// 启动配置热更新监听协程
	go workorderConfigWatcher()
}

// StopWorkorderSyncScheduler 停止调度器（优雅停机）
func StopWorkorderSyncScheduler() {
	select {
	case <-workorderConfigStopCh:
	default:
		close(workorderConfigStopCh)
	}

	if workorderCronScheduler != nil {
		workorderCronScheduler.Stop()
	}

	select {
	case <-workorderStopCh:
	default:
		close(workorderStopCh)
	}

	close(workorderChan)
	workorderWg.Wait()
}

// -------------------- 配置热更新 --------------------

// workorderConfigWatcher 定时监测数据库中的配置变化
func workorderConfigWatcher() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-workorderConfigStopCh:
			return
		case <-ticker.C:
			refreshWorkorderSyncTaskConfig()
		}
	}
}

// refreshWorkorderSyncTaskConfig 动态加载并刷新任务配置
func refreshWorkorderSyncTaskConfig() {
	var task struct {
		ID             int64  `db:"id"`
		IsEnabled      bool   `db:"is_enabled"`
		CronExpression string `db:"cron_expression"`
	}
	err := db.Get(&task, "SELECT id, is_enabled, cron_expression FROM lc_study_sync_task WHERE task_key = 'workorder_sync' LIMIT 1")
	if err != nil {
		if err != sql.ErrNoRows {
			SyncLog.With("task_type", "workorder_sync").Errorf("查询工单同步配置失败: %v", err)
		}
		return
	}

	workorderTaskID = task.ID

	// 热更新启停状态
	oldEnabled := workorderEnabled.Load()
	if oldEnabled != task.IsEnabled {
		workorderEnabled.Store(task.IsEnabled)
	}

	if task.CronExpression == "" {
		return
	}

	// 热更新 Cron 频率
	workorderCronMu.Lock()
	defer workorderCronMu.Unlock()

	if currentWorkorderCron != task.CronExpression {
		_, err := parseCronExpr(task.CronExpression)
		if err != nil {
			SyncLog.With("task_type", "workorder_sync").Errorf("数据库配置的 Cron 表达式无效 (%s): %v", task.CronExpression, err)
			return
		}

		if workorderCronEntryID > 0 {
			workorderCronScheduler.Remove(workorderCronEntryID)
		}

		newID, err := workorderCronScheduler.AddFunc(task.CronExpression, func() {
			checkAndRunWorkorderSyncTask()
		})
		if err != nil {
			SyncLog.With("task_type", "workorder_sync").Errorf("更新 Cron 任务调度失败: %v", err)
			return
		}

		workorderCronEntryID = newID
		currentWorkorderCron = task.CronExpression
	}
}

// -------------------- 生产者入口 --------------------

// checkAndRunWorkorderSyncTask 检查并执行工单同步任务（防重入 + Panic 兜底）
func checkAndRunWorkorderSyncTask() {
	if !workorderEnabled.Load() {
		return
	}
	if !isWorkorderSyncing.CompareAndSwap(false, true) {
		return
	}
	defer isWorkorderSyncing.Store(false)

	defer func() {
		if err := recover(); err != nil {
			SyncLog.With("task_type", "workorder_sync").Errorf("工单同步任务发生 Panic: %v", err)
		}
	}()

	if workorderTaskID > 0 {
		db.Exec("UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", workorderTaskID)
	}

	pollAndEnqueueWorkorders()
}

// pollAndEnqueueWorkorders 查询 status=0 的工单并入队（简单实现，无需复杂防重）
func pollAndEnqueueWorkorders() {
	// 1. 仅查询已配置启用的工单同步模板且 status=0 的工单，按 id ASC 顺序处理
	selectQuery := `SELECT t.id FROM lc_study_tickets t WHERE t.status = 0 AND EXISTS (SELECT 1 FROM lc_study_wk_api_tpl tpl WHERE tpl.hid = t.platform AND tpl.action = 'query_ticket' AND tpl.enabled = 1) ORDER BY t.id ASC LIMIT ?`
	var ticketIDs []string
	if err := db.Select(&ticketIDs, selectQuery, workorderQueryLimit); err != nil {
		SyncLog.With("task_type", "workorder_sync").Errorf("查询待处理工单失败: %v", err)
		return
	}

	if len(ticketIDs) == 0 {
		return
	}

	// 2. 简单入队，无需精准更新 status=9
	enqueued := 0
	for _, tid := range ticketIDs {
		select {
		case workorderChan <- tid:
			enqueued++
		default:
			SyncLog.With("task_type", "workorder_sync").Warnf("Channel 容量已满，%d 个工单未能入队", len(ticketIDs)-enqueued)
			break
		}
	}
}

// -------------------- Worker 消费者 --------------------

// workorderWorker 工单 Worker：监听 Channel，处理工单
func workorderWorker(id int) {
	defer workorderWg.Done()
	for ticketID := range workorderChan {
		processWorkorderByID(ticketID)
	}
}

// -------------------- 核心处理逻辑 --------------------

// processWorkorderByID 处理单个工单
func processWorkorderByID(ticketID string) {
	// 1. 查询工单信息（简单实现，不做状态校验）
	var ticket TicketRow
	err := db.Get(&ticket, "SELECT id, uid, order_id, platform, super_order_id, super_gid, title, content, answer, status FROM lc_study_tickets WHERE id = ? LIMIT 1", ticketID)
	if err != nil {
		if err != sql.ErrNoRows {
			SyncLog.With("task_type", "workorder_sync").Errorf("【工单ID:%s】查询工单失败: %v", ticketID, err)
		}
		return
	}

	// 4. 从缓存获取货源
	huoyuanRow, err := GetHuoyuanByHidCached(context.Background(), ticket.Platform)
	if err != nil || huoyuanRow == nil {
		SyncLog.With("task_type", "workorder_sync").Errorf("【工单ID:%s】未找到有效的货源配置，跳过", ticketID)
		return
	}

	// 5. 从缓存获取工单同步模板
	tplPtr, err := GetTemplateCached(ticket.Platform, "query_ticket")
	if err != nil || tplPtr == nil {
		SyncLog.With("task_type", "workorder_sync").Errorf("【工单ID:%s】未找到工单同步模板，跳过", ticketID)
		return
	}
	tpl := *tplPtr

	// 6. 构建 ContextBundle
	huoyuan := map[string]interface{}{
		"pt":   huoyuanRow.Pt,
		"name": huoyuanRow.Name,
		"user": huoyuanRow.User,
		"pass": huoyuanRow.Pass,
		"hid":  fmt.Sprintf("%d", huoyuanRow.ID),
	}

	baseURL := huoyuanRow.URL

	cb := &ContextBundle{
		Huoyuan:  huoyuan,
		Order:    map[string]interface{}{},
		Input:    map[string]interface{}{},
		Ddremark: map[string]interface{}{},
		// 工单特有字段放入 Orderform
		Orderform: map[string]interface{}{
			"ticket_id":      ticket.ID,
			"order_id":       ticket.OrderID,
			"super_order_id": ticket.SuperOrderID,
			"super_gid":      ticket.SuperGid,
			"title":          ticket.Title,
			"content":        ticket.Content,
		},
	}

	// 7. 执行模板（带2分钟超时）
	timeoutDuration := 2 * time.Minute
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeoutDuration)
	defer cancel()
	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)
	defer finishDiagnostics()

	result, err := ExecTemplate(ctx, &tpl, baseURL, cb)
	if err != nil {
		SyncLog.With("task_type", "workorder_sync").Errorf("【工单ID:%s】模板执行失败: %v，跳过", ticketID, err)
		return
	}

	// 8. 解析模板返回结果
	dataMap, _ := result["data"].(map[string]interface{})

	// 9. 解析 resp_map 配置中的 status_map
	respMapJSON := ""
	if tpl.RespMapJSON != nil {
		respMapJSON = *tpl.RespMapJSON
	}
	statusMap := parseStatusMapConfig(respMapJSON)

	// 10. 提取 answer 和 resp_status
	answerVal := ""
	respStatus := ""

	if dataMap != nil {
		if v, ok := dataMap["answer"]; ok && v != nil {
			answerVal = fmt.Sprintf("%v", v)
		}
		if v, ok := dataMap["status"]; ok && v != nil {
			respStatus = fmt.Sprintf("%v", v)
		}
	}

	// 11. 根据 status_map 配置决定如何处理
	if len(statusMap) > 0 {
		// 【策略A】模板配置了 status_map：根据 resp_status 查映射表得到 answer
		// 同时用 resp_status 查映射表得到目标 status
		mappedAnswer := statusMap[respStatus]
		if mappedAnswer != "" {
			answerVal = mappedAnswer
		}

		// 根据 answer 是否为空决定更新策略
		if answerVal != "" {
			// answer 不为空：UPDATE answer 字段
			// 查找 resp_status 对应的目标 status
			_, hasTargetStatus := getTargetStatus(respStatus, statusMap)
			updateWorkorderAnswer(ticketID, ticket.UID, ticket.Title, answerVal, "1", hasTargetStatus)
		} else {
			// answer 为空：检查 resp_status 是否属于特殊状态组（1/3/4/6）
			if isSpecialStatus(respStatus) {
				targetStatus, hasTargetStatus := getTargetStatus(respStatus, statusMap)
				updateWorkorderStatusOnly(ticketID, targetStatus, hasTargetStatus)
			}
		}
	} else {
		// 【策略B】模板未配置 status_map：直接使用 API 返回的 answer
		if answerVal != "" {
			// answer 不为空：UPDATE answer 字段
			updateWorkorderAnswer(ticketID, ticket.UID, ticket.Title, answerVal, "1", true)
		}
	}

	// 记录日志
	if answerVal != "" || isSpecialStatus(respStatus) {
		SyncLog.With("task_type", "workorder_sync").Infof("【工单ID:%s】同步完成，resp_status=%s, answer=%s", ticketID, respStatus, truncateStr(answerVal, 50))
	}
}

// -------------------- 工具函数 --------------------

// parseStatusMapConfig 从 resp_map_json 中解析 status_map 配置
// status_map 是用户自定义扩展字段，用于将 API 返回的 status 值映射为 answer 文本
// 例如 resp_map_json 中包含:
//
//	{
//	  "map": { "answer": "data.answer", "status": "data.status" },
//	  "status_map": { "1": "已完成", "3": "暂时搁置", "4": "处理中", "6": "已退款" }
//	}
func parseStatusMapConfig(respMapJSON string) map[string]string {
	if respMapJSON == "" {
		return nil
	}

	var raw map[string]interface{}
	if err := json.Unmarshal([]byte(respMapJSON), &raw); err != nil {
		return nil
	}

	sm, ok := raw["status_map"].(map[string]interface{})
	if !ok || len(sm) == 0 {
		return nil
	}

	result := make(map[string]string, len(sm))
	for k, v := range sm {
		if s, ok := v.(string); ok {
			result[k] = s
		}
	}
	return result
}

// getTargetStatus 根据 resp_status 和 status_map 获取目标数据库 status
// 遍历 status_map 的 key，找到 value 等于 respStatus 对应的 answer 的 key，返回该 key 作为目标 status
// 例如 status_map = {"1": "已完成", "3": "暂时搁置"}，respStatus = "已完成" → 返回 "1"
func getTargetStatus(respStatus string, statusMap map[string]string) (string, bool) {
	if respStatus == "" {
		return "", false
	}
	for k, v := range statusMap {
		if v == respStatus {
			return k, true
		}
	}
	return "", false
}

// isSpecialStatus 判断 respStatus 是否属于特殊状态组（1/3/4/6）
func isSpecialStatus(status string) bool {
	switch status {
	case "1", "3", "4", "6":
		return true
	default:
		return false
	}
}

// updateWorkorderAnswer 更新工单的 answer 字段
func updateWorkorderAnswer(ticketID string, uid int64, title string, answer string, targetStatus string, hasTargetStatus bool) {
	if hasTargetStatus {
		_, err := db.Exec(
			"UPDATE lc_study_tickets SET answer = ?, status = ? WHERE id = ?",
			answer, targetStatus, ticketID,
		)
		if err != nil {
			SyncLog.With("task_type", "workorder_sync").Errorf("【工单ID:%s】更新answer+status失败: %v", ticketID, err)
			return
		}
		PushWorkOrderReplyFull(uid, ticketID, title, "已回复", answer)
	} else {
		_, err := db.Exec(
			"UPDATE lc_study_tickets SET answer = ? WHERE id = ?",
			answer, ticketID,
		)
		if err != nil {
			SyncLog.With("task_type", "workorder_sync").Errorf("【工单ID:%s】更新answer失败: %v", ticketID, err)
			return
		}
		// 工单回复推送（使用模板）
		PushWorkOrderReplyFull(uid, ticketID, title, "已回复", answer)
	}
}

// updateWorkorderStatusOnly 仅更新工单的 status 字段（answer 为空的特殊状态处理）
func updateWorkorderStatusOnly(ticketID string, targetStatus string, hasTargetStatus bool) {
	if !hasTargetStatus {
		return
	}
	_, err := db.Exec(
		"UPDATE lc_study_tickets SET status = ? WHERE id = ?",
		targetStatus, ticketID,
	)
	if err != nil {
		SyncLog.With("task_type", "workorder_sync").Errorf("【工单ID:%s】更新status失败: %v", ticketID, err)
	}
}

// truncateStr 截断字符串（用于日志输出）
func truncateStr(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) > maxLen {
		return string(runes[:maxLen]) + "..."
	}
	return s
}
