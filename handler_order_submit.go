package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	json "github.com/json-iterator/go"
)

// ================================
// 订单下单 Dock 调度器
//
// 目标：
// 1. 根据 lc_study_sync_task 中 task_key='order_submit' 的配置判断是否开启。
// 2. 持续扫描 lc_study_order.dockstatus='0' 的待下发订单。
// 3. 每批 LIMIT dock_batch_size。
// 4. 每批内部使用 worker pool 并发下单，最大 dock_concurrency。
// 5. 成功：dockstatus=1，并写入 yid，订单 status 保持原逻辑：处理中。
// 6. 永久失败：dockstatus=2，不再重试。
// 7. 临时失败：dockstatus 回到 0，按 oid 在 Redis 中计数并退避重试；重试次数来自 API 模板表 lc_study_wk_api_tpl.retry。
// 8. 有积压：处理完当前批次后立即继续下一批，不主动休眠。
// 9. 无积压：sleep dock_interval_sec。
//
// 注意：不新增数据库字段。已重试次数与退避时间保存在 Redis DB 11，服务重启后不会丢失。
// retry 配置不再读取 lc_study_sync_task.config_json，也不从任务配置降级；只读取 create_order 模板的 retry 字段。
// ================================

const (
	orderSubmitTaskKey = "order_submit"

	defaultDockBatchSize   = 50
	defaultDockConcurrency = 10
	defaultDockIntervalSec = 60

	// retry=0 表示不重试；retry=3 表示失败后最多再重试 3 次。
	// 重试次数只允许来自 lc_study_wk_api_tpl.retry，不再读取 lc_study_sync_task。
	maxTemplateRetry = 100

	maxDockBatchSize   = 500
	maxDockConcurrency = 10

	// 配置热更新频率：只查 lc_study_sync_task，不查订单表，压力很小。
	orderSubmitConfigRefreshInterval = 10 * time.Second

	// 订单在重试退避期内时，没有可领取订单的短暂休眠。
	orderSubmitBackoffSleep = 800 * time.Millisecond

	// last_run_time 写库节流，避免秒级循环时频繁 UPDATE 配置表。
	orderSubmitLastRunUpdateInterval = 30 * time.Second
)

type orderSubmitRuntimeConfig struct {
	TaskID          int64
	Enabled         bool
	DockBatchSize   int
	DockConcurrency int
	DockIntervalSec int
}

type orderSubmitDockConfig struct {
	DockBatchSize   int `json:"dock_batch_size"`
	DockConcurrency int `json:"dock_concurrency"`
	DockIntervalSec int `json:"dock_interval_sec"`
}

type orderSubmitTaskRow struct {
	ID         int64  `db:"id"`
	IsEnabled  bool   `db:"is_enabled"`
	ConfigJSON string `db:"config_json"`
}

type orderSubmitResult struct {
	Success   bool
	Permanent bool
	Reason    string
	YID       string
	// MaxRetry 表示模板允许的“重试次数”，来源：lc_study_wk_api_tpl.retry。
	// 例如 retry=3，表示首次失败后最多再重试 3 次。
	MaxRetry int
}

type orderSubmitRetryInfo struct {
	Count      int
	NextAt     time.Time
	LastReason string
}

var (
	orderSubmitStarted atomic.Bool
	orderSubmitRunning atomic.Bool

	orderSubmitCtx    context.Context
	orderSubmitCancel context.CancelFunc
	orderSubmitDoneCh chan struct{}

	orderSubmitConfigValue atomic.Value // stores orderSubmitRuntimeConfig
	orderSubmitLastRunUnix atomic.Int64
)

func defaultOrderSubmitConfig() orderSubmitRuntimeConfig {
	return orderSubmitRuntimeConfig{
		Enabled:         false,
		DockBatchSize:   defaultDockBatchSize,
		DockConcurrency: defaultDockConcurrency,
		DockIntervalSec: defaultDockIntervalSec,
	}
}

func normalizeOrderSubmitConfig(cfg orderSubmitRuntimeConfig) orderSubmitRuntimeConfig {
	if cfg.DockBatchSize <= 0 {
		cfg.DockBatchSize = defaultDockBatchSize
	}
	if cfg.DockBatchSize > maxDockBatchSize {
		cfg.DockBatchSize = maxDockBatchSize
	}

	if cfg.DockConcurrency <= 0 {
		cfg.DockConcurrency = defaultDockConcurrency
	}
	if cfg.DockConcurrency > maxDockConcurrency {
		cfg.DockConcurrency = maxDockConcurrency
	}
	if cfg.DockConcurrency > cfg.DockBatchSize {
		cfg.DockConcurrency = cfg.DockBatchSize
	}

	if cfg.DockIntervalSec <= 0 {
		cfg.DockIntervalSec = defaultDockIntervalSec
	}
	if cfg.DockIntervalSec > 3600 {
		cfg.DockIntervalSec = 3600
	}

	return cfg
}

func currentOrderSubmitConfig() orderSubmitRuntimeConfig {
	v := orderSubmitConfigValue.Load()
	if cfg, ok := v.(orderSubmitRuntimeConfig); ok {
		return normalizeOrderSubmitConfig(cfg)
	}
	return defaultOrderSubmitConfig()
}

// StartOrderSubmitScheduler 启动自动下单循环。
// 保留原函数名，避免 main.go 或其他初始化代码需要改。
func StartOrderSubmitScheduler() {
	if !orderSubmitStarted.CompareAndSwap(false, true) {
		return
	}

	// 启动时回收僵尸订单：dockstatus='3'（处理中）是领取但未完成下发的中间态，
	// 正常会在处理结束时改为 '1'（成功）或回滚为 '0'。若上次进程在处理途中崩溃/
	// 被 kill，rollbackClaimedOrders 来不及执行，这些订单会永久卡在 '3'——用户已
	// 扣款却既不下发也不退款。调度器在 main 启动早期调用、此刻无任何 in-flight 请求，
	// 因此把残留的 '3' 全量回滚为 '0' 重新排队下发是安全的。
	recoverStuckSubmittingOrders()

	orderSubmitConfigValue.Store(defaultOrderSubmitConfig())
	orderSubmitCtx, orderSubmitCancel = context.WithCancel(context.Background())
	orderSubmitDoneCh = make(chan struct{})

	// 启动时先加载一次数据库配置，后续热更新。
	refreshOrderSubmitTaskConfig()

	go orderSubmitConfigWatcher(orderSubmitCtx)
	go orderSubmitMainLoop(orderSubmitCtx)

	SyncLog.With("task_type", orderSubmitTaskKey).Info("自动下单 Dock 调度器已启动")
}

// StopOrderSubmitScheduler 优雅停止自动下单循环。
func StopOrderSubmitScheduler() {
	if !orderSubmitStarted.CompareAndSwap(true, false) {
		return
	}

	if orderSubmitCancel != nil {
		orderSubmitCancel()
	}

	if orderSubmitDoneCh != nil {
		<-orderSubmitDoneCh
	}

	SyncLog.With("task_type", orderSubmitTaskKey).Info("自动下单 Dock 调度器已停止")
}

func orderSubmitConfigWatcher(ctx context.Context) {
	ticker := time.NewTicker(orderSubmitConfigRefreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refreshOrderSubmitTaskConfig()
		}
	}
}

// refreshOrderSubmitTaskConfig 从数据库热加载 order_submit 的启停状态和 dock_config。
func refreshOrderSubmitTaskConfig() {
	cfg := defaultOrderSubmitConfig()

	var row orderSubmitTaskRow
	err := db.Get(&row, `
		SELECT id, is_enabled, COALESCE(config_json, '') AS config_json
		FROM lc_study_sync_task
		WHERE interface_id = 0 AND task_key = ?
		LIMIT 1
	`, orderSubmitTaskKey)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			orderSubmitConfigValue.Store(cfg)
			return
		}
		SyncLog.With("task_type", orderSubmitTaskKey).Errorf("读取自动下单配置失败: %v", err)
		return
	}

	cfg.TaskID = row.ID
	cfg.Enabled = row.IsEnabled

	if strings.TrimSpace(row.ConfigJSON) != "" && strings.TrimSpace(row.ConfigJSON) != "{}" {
		var dockCfg orderSubmitDockConfig
		if err := json.Unmarshal([]byte(row.ConfigJSON), &dockCfg); err != nil {
			SyncLog.With("task_type", orderSubmitTaskKey).Errorf("解析自动下单 dock_config 失败，将使用默认配置: %v", err)
		} else {
			cfg.DockBatchSize = dockCfg.DockBatchSize
			cfg.DockConcurrency = dockCfg.DockConcurrency
			cfg.DockIntervalSec = dockCfg.DockIntervalSec
		}
	}

	cfg = normalizeOrderSubmitConfig(cfg)
	old := currentOrderSubmitConfig()
	orderSubmitConfigValue.Store(cfg)

	if old != cfg {
		SyncLog.With("task_type", orderSubmitTaskKey).Infof(
			"自动下单配置已更新：enabled=%v batch=%d concurrency=%d interval=%ds，重试次数读取 lc_study_wk_api_tpl.retry",
			cfg.Enabled,
			cfg.DockBatchSize,
			cfg.DockConcurrency,
			cfg.DockIntervalSec,
		)
	}
}

func orderSubmitMainLoop(ctx context.Context) {
	defer close(orderSubmitDoneCh)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		cfg := currentOrderSubmitConfig()
		if !cfg.Enabled {
			orderSubmitRunning.Store(false)
			if !sleepWithContext(ctx, 2*time.Second) {
				return
			}
			continue
		}

		// 单循环防重入。虽然当前只有一个 mainLoop，这里保留保护，防止以后手动触发复用。
		if !orderSubmitRunning.CompareAndSwap(false, true) {
			continue
		}

		claimedOids, hadPending, err := claimPendingOrderOids(ctx, cfg)
		// 实际扫描过就记录执行时间；无待处理订单也属于一次执行，保留原有写库节流。
		touchOrderSubmitLastRun(ctx, cfg, false)

		if err != nil {
			orderSubmitRunning.Store(false)
			SyncLog.With("task_type", orderSubmitTaskKey).Errorf("扫描待下发订单失败: %v", err)
			if !sleepWithContext(ctx, time.Duration(cfg.DockIntervalSec)*time.Second) {
				return
			}
			continue
		}

		if len(claimedOids) == 0 {
			orderSubmitRunning.Store(false)
			if hadPending {
				// 查到了待处理订单，但因为重试退避或并发领取竞争没有拿到可处理订单。
				if !sleepWithContext(ctx, orderSubmitBackoffSleep) {
					return
				}
			} else {
				if !sleepWithContext(ctx, time.Duration(cfg.DockIntervalSec)*time.Second) {
					return
				}
			}
			continue
		}

		processClaimedOrderBatch(ctx, cfg, claimedOids)
		orderSubmitRunning.Store(false)

		// 有积压时不休眠，处理完当前批次后立刻继续扫描下一批。
		continue
	}
}

// claimPendingOrderOids 先 SELECT 少量 oid，再逐个使用条件 UPDATE 抢占。
// 条件 UPDATE：WHERE oid=? AND dockstatus='0'，可以避免重复处理和“抢单”。
func claimPendingOrderOids(ctx context.Context, cfg orderSubmitRuntimeConfig) ([]string, bool, error) {
	batchSize := cfg.DockBatchSize
	fetchLimit := batchSize * 5
	if fetchLimit < 100 {
		fetchLimit = 100
	}
	if fetchLimit > 2500 {
		fetchLimit = 2500
	}

	var oids []string
	err := db.SelectContext(ctx, &oids, `
		SELECT oid
		FROM lc_study_order
		WHERE dockstatus = '0'
		ORDER BY oid ASC
		LIMIT ?
	`, fetchLimit)
	if err != nil {
		return nil, false, err
	}
	if len(oids) == 0 {
		return nil, false, nil
	}

	claimed := make([]string, 0, batchSize)
	for _, oid := range oids {
		if len(claimed) >= batchSize {
			break
		}
		if !isOrderRetryReady(oid) {
			continue
		}

		res, err := db.ExecContext(ctx, `
			UPDATE lc_study_order
			SET dockstatus = '3'
			WHERE oid = ? AND dockstatus = '0'
		`, oid)
		if err != nil {
			SyncLog.With("task_type", orderSubmitTaskKey).Errorf("领取订单失败 oid=%s: %v", oid, err)
			continue
		}

		rowsAffected, _ := res.RowsAffected()
		if rowsAffected == 1 {
			claimed = append(claimed, oid)
		}
	}

	if len(claimed) > 0 {
		SyncLog.With("task_type", orderSubmitTaskKey).Infof(
			"领取待下发订单 %d 条，batch=%d concurrency=%d",
			len(claimed), cfg.DockBatchSize, cfg.DockConcurrency,
		)
	}

	return claimed, true, nil
}

func processClaimedOrderBatch(ctx context.Context, cfg orderSubmitRuntimeConfig, oids []string) {
	if len(oids) == 0 {
		return
	}

	sem := make(chan struct{}, cfg.DockConcurrency)
	var wg sync.WaitGroup

	for idx, oid := range oids {
		select {
		case <-ctx.Done():
			// 只回滚还没启动处理的订单，已经启动的 goroutine 会自行收尾，避免重复下单。
			rollbackClaimedOrders(oids[idx:])
			wg.Wait()
			return
		case sem <- struct{}{}:
		}

		wg.Add(1)

		go func(orderOID string) {
			defer wg.Done()
			defer func() { <-sem }()

			defer func() {
				if r := recover(); r != nil {
					reason := fmt.Sprintf("下单任务 panic: %v", r)
					handleOrderSubmitResult(orderOID, cfg, orderSubmitResult{Permanent: false, Reason: reason})
				}
			}()

			result := submitOrderByOid(ctx, orderOID)
			handleOrderSubmitResult(orderOID, cfg, result)
		}(oid)
	}

	wg.Wait()
}

// submitOrderByOid 保留你原来的 API 下单逻辑，只把“直接写库失败/成功”改成返回结果，由外层统一处理重试。
func submitOrderByOid(ctx context.Context, oid string) orderSubmitResult {
	// 1. 查询订单信息
	var order OrderRow
	err := db.GetContext(ctx, &order, "SELECT cid, uid, user, pass, school, kcname, noun, kcid, ddremark FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return permanentOrderSubmitFailure("订单不存在")
		}
		return temporaryOrderSubmitFailure(fmt.Sprintf("查询订单失败: %v", err), 0)
	}

	// 2. 查询商品配置（从缓存）
	classInfo, ok := GetClassByCid(order.CID)
	if !ok || classInfo.Docking == "" {
		return permanentOrderSubmitFailure("未找到商品的下单渠道配置")
	}

	// 3. 查询模板（从缓存）
	tplPtr, err := GetTemplateCached(classInfo.Docking, "create_order")
	if err != nil || tplPtr == nil {
		return permanentOrderSubmitFailure(fmt.Sprintf("查询模板失败: %v", err))
	}
	tpl := *tplPtr
	templateRetry := getTemplateRetryLimit(tpl)

	// 4. 查询货源（从缓存）
	huoyuanRow, err := GetHuoyuanByHidCached(ctx, classInfo.Docking)
	if err != nil || huoyuanRow == nil {
		return permanentOrderSubmitFailure(fmt.Sprintf("未找到有效的货源配置: %v", err))
	}

	huoyuan := map[string]interface{}{
		"pt":   huoyuanRow.Pt,
		"name": huoyuanRow.Name,
		"user": huoyuanRow.User,
		"pass": huoyuanRow.Pass,
		"hid":  fmt.Sprintf("%d", huoyuanRow.ID),
	}

	baseURL := huoyuanRow.URL

	// 5. 构建 ContextBundle
	var ddremarkMap map[string]interface{}
	if order.Ddremark != "" {
		_ = json.Unmarshal([]byte(order.Ddremark), &ddremarkMap)
	}
	if ddremarkMap == nil {
		ddremarkMap = make(map[string]interface{})
	}

	// 解决空备注时，占位符原样泄漏发给上游 API 的问题。
	tplBytes, _ := json.Marshal(tpl)
	re := regexp.MustCompile(`@Ddremark\.([a-zA-Z0-9_.,]+)`)
	matches := re.FindAllStringSubmatch(string(tplBytes), -1)
	for _, match := range matches {
		if len(match) > 1 {
			fullKey := match[1]
			if strings.HasPrefix(fullKey, "json.") {
				continue
			}
			if _, exists := ddremarkMap[fullKey]; !exists {
				ddremarkMap[fullKey] = ""
			}
		}
	}

	cb := &ContextBundle{
		Huoyuan: huoyuan,
		Order: map[string]interface{}{
			"oid":    oid,
			"noun":   order.Noun,
			"user":   order.User,
			"pass":   order.Pass,
			"school": order.School,
			"kcname": order.KCname,
			"kcid":   order.KCID,
		},
		Input:    map[string]interface{}{},
		Ddremark: ddremarkMap,
	}

	// 6. 执行模板：沿用模板 timeout。
	timeoutDuration := 2 * time.Minute
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeoutDuration)
	defer cancel()

	result, err := ExecTemplate(reqCtx, &tpl, baseURL, cb)
	if err != nil {
		reason := fmt.Sprintf("下单执行失败: %v", err)

		// 只有请求层面的临时异常才重试：超时、网络错误、连接失败、限流/拉黑等。
		// 如果 ExecTemplate 返回的是明确业务失败，例如密码错误、课程不匹配、参数错误等，直接失败，不再重试。
		if isTemporaryFailureError(err) || isTemporaryFailureMessage(reason) {
			return temporaryOrderSubmitFailure(upstreamErrorMessage(err, "下单执行失败"), templateRetry)
		}
		return permanentOrderSubmitFailure(upstreamErrorMessage(err, "下单执行失败"))
	}

	respStr := ""
	if rawStr, ok := result["raw"].(string); ok {
		respStr = rawStr
	}

	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	isSuccess, msg, extData := ParseAPIResponse(respStr, respMapCfg, cb)

	yidStr := fmt.Sprintf("%v", extData["yid"])
	if yidStr == "<nil>" {
		yidStr = ""
	}

	if isSuccess {
		return orderSubmitResult{Success: true, YID: yidStr}
	}

	failReason := strings.TrimSpace(msg)
	if failReason == "" {
		failReason = "API返回失败"
	}

	// 只要上游 API 已经正常返回了明确失败，就视为业务失败，不再重试。
	// 例如：密码错误、课程不匹配、账号不存在、参数错误、余额不足，或者其它被 ParseAPIResponse 判定为失败的响应。
	return permanentOrderSubmitFailure(failReason)
}

func handleOrderSubmitResult(oid string, cfg orderSubmitRuntimeConfig, result orderSubmitResult) {
	if result.Success {
		if err := markOrderSubmitSuccess(oid, result.YID); err != nil {
			SyncLog.With("task_type", orderSubmitTaskKey).Errorf("【订单ID:%s】下单成功但更新状态失败，为避免重复下单，保留 dockstatus=3，请人工检查: %v", oid, err)
			return
		}
		clearOrderRetryState(oid)
		SyncLog.With("task_type", orderSubmitTaskKey).Infof("【订单ID:%s】下单成功", oid)
		return
	}

	reason := strings.TrimSpace(result.Reason)
	if reason == "" {
		reason = "未知错误"
	}

	if result.Permanent {
		if err := markOrderFailed(oid, reason); err != nil {
			SyncLog.With("task_type", orderSubmitTaskKey).Errorf("【订单ID:%s】永久失败但更新状态失败: %v，原因：%s", oid, err, reason)
			return
		}
		clearOrderRetryState(oid)
		SyncLog.With("task_type", orderSubmitTaskKey).Errorf("【订单ID:%s】永久失败，已跳过，原因：%s", oid, reason)
		return
	}

	retryLimit := normalizeTemplateRetry(result.MaxRetry)
	count, nextAt, reachMax := registerTemporaryOrderFailure(oid, retryLimit, reason)
	if reachMax {
		finalReason := fmt.Sprintf("临时失败重试超过模板上限(%d次)，最后原因：%s", retryLimit, reason)
		if err := markOrderFailed(oid, finalReason); err != nil {
			SyncLog.With("task_type", orderSubmitTaskKey).Errorf("【订单ID:%s】超过重试上限但更新失败: %v，原因：%s", oid, err, finalReason)
			return
		}
		clearOrderRetryState(oid)
		SyncLog.With("task_type", orderSubmitTaskKey).Errorf("【订单ID:%s】%s", oid, finalReason)
		return
	}

	if err := resetOrderForRetry(oid); err != nil {
		SyncLog.With("task_type", orderSubmitTaskKey).Errorf("【订单ID:%s】临时失败但回滚待重试状态失败: %v，原因：%s", oid, err, reason)
		return
	}

	SyncLog.With("task_type", orderSubmitTaskKey).Warnf(
		"【订单ID:%s】临时失败，第 %d/%d 次，%s 后重试，原因：%s",
		oid,
		count,
		retryLimit,
		time.Until(nextAt).Round(time.Second),
		reason,
	)
}

func permanentOrderSubmitFailure(reason string) orderSubmitResult {
	return orderSubmitResult{Success: false, Permanent: true, Reason: reason}
}

func temporaryOrderSubmitFailure(reason string, maxRetry int) orderSubmitResult {
	return orderSubmitResult{
		Success:   false,
		Permanent: false,
		Reason:    reason,
		MaxRetry:  normalizeTemplateRetry(maxRetry),
	}
}

func markOrderSubmitSuccess(oid string, yid string) error {
	res, err := execWithRetry(context.Background(), 3, 120*time.Millisecond, `
		UPDATE lc_study_order
		SET dockstatus = '1', status = '待处理', yid = ?
		WHERE oid = ? AND dockstatus = '3'
	`, yid, oid)
	if err != nil {
		return err
	}
	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("订单状态已变化，不再是处理中")
	}
	return nil
}

// markOrderFailed 保留原函数名：dockstatus 3 -> 2。
func markOrderFailed(oid string, reason string) error {
	res, err := execWithRetry(context.Background(), 3, 120*time.Millisecond, `
		UPDATE lc_study_order
		SET dockstatus = '2'
		WHERE oid = ? AND dockstatus = '3'
	`, oid)
	if err != nil {
		return err
	}
	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("订单状态已变化，不再是处理中")
	}
	return nil
}

func resetOrderForRetry(oid string) error {
	res, err := execWithRetry(context.Background(), 3, 120*time.Millisecond, `
		UPDATE lc_study_order
		SET dockstatus = '0'
		WHERE oid = ? AND dockstatus = '3'
	`, oid)
	if err != nil {
		return err
	}
	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("订单状态已变化，不再是处理中")
	}
	return nil
}

func rollbackClaimedOrders(oids []string) {
	for _, oid := range oids {
		_, _ = db.Exec("UPDATE lc_study_order SET dockstatus = '0' WHERE oid = ? AND dockstatus = '3'", oid)
	}
}

// recoverStuckSubmittingOrders 启动时把上次进程遗留、卡在 dockstatus='3'（处理中）
// 的订单批量回滚为 '0'，使其重新进入下发队列。仅在调度器启动时调用（此刻无 in-flight
// 请求），避免已扣款订单永久卡死。
func recoverStuckSubmittingOrders() {
	res, err := db.Exec("UPDATE lc_study_order SET dockstatus = '0' WHERE dockstatus = '3'")
	if err != nil {
		SyncLog.With("task_type", orderSubmitTaskKey).Errorf("回收僵尸下发订单失败: %v", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		SyncLog.With("task_type", orderSubmitTaskKey).Infof("启动回收：已将 %d 条卡在处理中的订单重置为待下发", n)
	}
}

func execWithRetry(ctx context.Context, maxTry int, sleep time.Duration, query string, args ...interface{}) (sql.Result, error) {
	if maxTry <= 0 {
		maxTry = 1
	}

	var lastErr error
	for i := 0; i < maxTry; i++ {
		res, err := db.ExecContext(ctx, query, args...)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if i < maxTry-1 {
			if !sleepWithContext(ctx, sleep) {
				break
			}
		}
	}
	return nil, lastErr
}

func touchOrderSubmitLastRun(ctx context.Context, cfg orderSubmitRuntimeConfig, force bool) {
	if cfg.TaskID <= 0 {
		return
	}

	now := time.Now().Unix()
	last := orderSubmitLastRunUnix.Load()
	if !force && now-last < int64(orderSubmitLastRunUpdateInterval/time.Second) {
		return
	}
	if !orderSubmitLastRunUnix.CompareAndSwap(last, now) {
		return
	}

	_, err := db.ExecContext(ctx, "UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", cfg.TaskID)
	if err != nil {
		SyncLog.With("task_type", orderSubmitTaskKey).Warnf("更新自动下单 last_run_time 失败: %v", err)
	}
}

func normalizeTemplateRetry(retry int) int {
	if retry < 0 {
		return 0
	}
	if retry > maxTemplateRetry {
		return maxTemplateRetry
	}
	return retry
}

// getTemplateRetryLimit 读取 create_order 模板的 retry；未配置时按 retry=0 处理（临时失败也不重试）。
func getTemplateRetryLimit(tpl ApiTemplate) int {
	if tpl.Retry == nil {
		SyncLog.With("task_type", orderSubmitTaskKey).Warn("create_order 模板未配置 retry，本次按 retry=0 处理")
		return 0
	}
	return normalizeTemplateRetry(*tpl.Retry)
}

func isOrderRetryReady(oid string) bool {
	info, ok := getOrderSubmitRetryInfo(oid)
	if !ok || info.NextAt.IsZero() {
		return true
	}
	return !time.Now().Before(info.NextAt)
}

func registerTemporaryOrderFailure(oid string, retryLimit int, reason string) (count int, nextAt time.Time, reachMax bool) {
	retryLimit = normalizeTemplateRetry(retryLimit)

	info, _ := getOrderSubmitRetryInfo(oid)
	info.Count++
	info.LastReason = reason

	// retryLimit 表示“允许重试多少次”，不是“允许失败多少次”。
	// 例如 retry=3：首次失败后还会安排 3 次重试；第 4 次失败时才算超过上限。
	if retryLimit <= 0 || info.Count > retryLimit {
		_ = saveOrderSubmitRetryInfo(oid, info)
		return info.Count, time.Now(), true
	}

	backoff := retryBackoffDuration(info.Count)
	info.NextAt = time.Now().Add(backoff)
	_ = saveOrderSubmitRetryInfo(oid, info)

	return info.Count, info.NextAt, false
}

func clearOrderRetryState(oid string) {
	client, err := GetRedisClient(RedisDBOrderSubmit)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisCacheOpTimeout)
	defer cancel()
	_ = client.Del(ctx, orderSubmitRetryRedisKey(oid)).Err()
}

func orderSubmitRetryRedisKey(oid string) string {
	return "order_submit:retry:" + strings.TrimSpace(oid)
}

func getOrderSubmitRetryInfo(oid string) (orderSubmitRetryInfo, bool) {
	var info orderSubmitRetryInfo
	client, err := GetRedisClient(RedisDBOrderSubmit)
	if err != nil {
		return info, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisCacheOpTimeout)
	defer cancel()
	raw, err := client.Get(ctx, orderSubmitRetryRedisKey(oid)).Bytes()
	if err != nil {
		return info, false
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return orderSubmitRetryInfo{}, false
	}
	return info, true
}

func saveOrderSubmitRetryInfo(oid string, info orderSubmitRetryInfo) error {
	client, err := GetRedisClient(RedisDBOrderSubmit)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(info)
	if err != nil {
		return err
	}
	ttl := 30 * 24 * time.Hour
	if !info.NextAt.IsZero() {
		until := time.Until(info.NextAt)
		if until > 0 && until+24*time.Hour > ttl {
			ttl = until + 24*time.Hour
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisCacheOpTimeout)
	defer cancel()
	return client.Set(ctx, orderSubmitRetryRedisKey(oid), raw, ttl).Err()
}

func retryBackoffDuration(count int) time.Duration {
	if count <= 0 {
		return time.Second
	}
	seconds := count * 2
	if seconds < 1 {
		seconds = 1
	}
	if seconds > 60 {
		seconds = 60
	}
	return time.Duration(seconds) * time.Second
}

func isPermanentFailureMessage(msg string) bool {
	m := strings.ToLower(strings.TrimSpace(msg))
	if m == "" {
		return false
	}

	permanentKeywords := []string{
		"密码错误", "密码不正确", "密码有误", "账号密码错误",
		"账号不存在", "用户不存在", "账号无效", "登录失败",
		"课程不匹配", "课程不存在", "未找到课程", "找不到课程", "课程已结束", "课程已关闭", "课程已下架",
		"商品不存在", "商品下架", "商品已下架", "项目不存在", "接口不存在",
		"参数错误", "参数缺失", "参数不完整", "必填", "格式错误",
		"学校不存在", "学校不匹配", "uid错误", "不支持该课程",
		"余额不足", "余额不够", "额度不足",
		"invalid password", "wrong password", "account not found", "course not found", "invalid parameter", "bad request",
	}

	for _, keyword := range permanentKeywords {
		if strings.Contains(m, strings.ToLower(keyword)) {
			return true
		}
	}
	return false
}

func isTemporaryFailureError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return isTemporaryFailureMessage(err.Error())
}

func isTemporaryFailureMessage(msg string) bool {
	m := strings.ToLower(strings.TrimSpace(msg))
	if m == "" {
		return false
	}

	temporaryKeywords := []string{
		"timeout", "deadline exceeded", "context canceled", "超时", "连接失败", "连接超时",
		"connection refused", "connection reset", "connection timeout", "eof",
		"服务器繁忙", "系统繁忙", "服务繁忙", "稍后", "重试", "临时",
		"限流", "频繁", "rate limit", "too many", "429",
		"拉黑", "黑名单", "blacklist", "blocked", "forbidden", "403",
		"500", "502", "503", "504", "bad gateway", "service unavailable", "gateway timeout", "网关", "服务不可用",
	}
	for _, keyword := range temporaryKeywords {
		if strings.Contains(m, strings.ToLower(keyword)) {
			return true
		}
	}
	return false
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// ================================
// 兼容旧入口
// ================================

// checkAndRunOrderSubmitTask 保留旧函数名：手动触发一批，不再依赖 Cron。
func checkAndRunOrderSubmitTask() {
	cfg := currentOrderSubmitConfig()
	if !cfg.Enabled {
		return
	}
	claimedOids, _, err := claimPendingOrderOids(context.Background(), cfg)
	if err != nil {
		SyncLog.With("task_type", orderSubmitTaskKey).Errorf("手动触发自动下单失败: %v", err)
		return
	}
	if len(claimedOids) == 0 {
		return
	}
	touchOrderSubmitLastRun(context.Background(), cfg, true)
	processClaimedOrderBatch(context.Background(), cfg, claimedOids)
}

// pollAndEnqueueOrders 保留旧函数名：不再入队，改为直接领取并处理一批。
func pollAndEnqueueOrders() {
	checkAndRunOrderSubmitTask()
}

// processOrderByOid 保留旧函数名：直接处理已处于 dockstatus=3 的订单。
// 新调度器正常不会直接调用这个函数。
func processOrderByOid(oid string) {
	result := submitOrderByOid(context.Background(), oid)
	handleOrderSubmitResult(oid, currentOrderSubmitConfig(), result)
}

// 当前策略：只有 ExecTemplate 阶段发生的请求层异常才进入临时失败重试；
// 只要 API 已经返回并被 ParseAPIResponse 判定为失败，就直接记为失败，不再重试。
