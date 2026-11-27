package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/redis/go-redis/v9"
	"github.com/robfig/cron/v3"
)

// =============================================================================
// 订单进度同步调度器 - Redis 传送带版
//
// 目标：
// 1. 所有进行中订单进入 Redis List，worker 按圆环顺序无差别循环处理。
// 2. 特殊状态只加 Redis TTL 冷却罩，不再依赖 last_sync_time/next_sync_time。
// 3. DB 只负责把 sync_queued=0 的新订单轻量补入队列，避免全表反复扫描。
// 4. processing 暂存区 + lease 回收保证 worker 崩溃后订单不丢。
// 5. 订单更新字段逻辑不变：yid/status/remarks/process/examStartTime/examEndTime。
// 6. SSE 只在日志成功写入后推送一次，避免重复推送。
// =============================================================================

// -------------------- 常量与配置 --------------------

const (
	// 最大同步 worker 数。真实生效并发由后台 order_sync_config.sync_concurrency 动态控制。
	// 这里启动固定数量的 goroutine，避免前端调大并发后还要重启。
	syncMaxWorkerCount = 200

	// 默认同步并发数。前端未配置或配置非法时使用该值。
	syncDefaultWorkerCount = 100

	// DB 写队列。
	syncDBChanBuffer = 20000

	// 批量落库。
	syncBatchSize     = 500
	syncBatchInterval = 1 * time.Second

	// DB 回填扫描间隔。每次最多补 syncEnqueueBatchSize 个未入队订单。
	syncDBBackfillInterval = 1 * time.Second

	syncEnqueueBatchSize      = 1000
	syncWorkerPopTimeout      = 2 * time.Second
	syncProcessingLeaseTTL    = 10 * time.Minute
	syncProcessingReclaimTick = 30 * time.Second
	syncDoneRefreshInterval   = 1 * time.Hour

	// 进行中订单的单订单最小轮询间隔。上游请求速率由它和活跃订单数决定
	// （约等于 活跃订单数 / 该值），与 worker 并发数无关，
	// 避免传送带空转把同一个订单反复打到上游触发风控。
	// 生效值来自定时任务配置 active_cooldown_sec，这里是缺省与上下限。
	orderSyncDefaultActiveCooldownSec = 120
	orderSyncMinActiveCooldownSec     = 30 // 再低就接近原来的空转状态了
	orderSyncMaxActiveCooldownSec     = 3600

	// 默认上游请求超时。生效值来自定时任务配置 request_timeout_sec。
	orderSyncDefaultRequestTimeoutSec = 20
	orderSyncMinRequestTimeoutSec     = 5
	orderSyncMaxRequestTimeoutSec     = 120

	// 命中冷却罩后的让步等待。冷却订单会被原样退回队列，
	// 没有这个等待时 worker 会高速空转刷 Redis。
	syncCooldownSpinPause = 200 * time.Millisecond

	syncConfigRefreshInterval = 10 * time.Second
)

const (
	RedisDBDefault   = 0
	RedisDBOrderSync = 12
)

const (
	syncRedisLoopKey           = "order_sync:loop"
	syncRedisProcessingKey     = "order_sync:processing"
	syncRedisCooldownKeyPrefix = "order_sync:cooldown:"
	syncRedisLeaseKeyPrefix    = "order_sync:lease:"
	syncRedisItemKeyPrefix     = "order_sync:item:"
	syncRedisDoneCursorKey     = "order_sync:done_refresh_cursor"
	syncRedisRepairCursorKey   = "order_sync:repair_cursor"
)

// -------------------- 全局变量 --------------------

var (
	syncStopCh   chan struct{}
	syncStopOnce sync.Once

	syncCron           *cron.Cron
	syncCronMu         sync.Mutex
	syncCronEntryID    cron.EntryID
	syncCronExpression string

	syncRunning     atomic.Bool
	syncTaskID      int64
	syncTaskEnabled atomic.Bool

	// syncRuntimeConcurrency 是前端配置的实时同步并发数。
	// worker 会根据自己的 id 和该值判断是否参与处理，因此修改配置无需重启。
	syncRuntimeConcurrency atomic.Int64

	// syncRuntimeActiveCooldownSec / syncRuntimeRequestTimeoutSec 同样是前端
	// 配置的实时值，由配置 watcher 每 10 秒刷新，无需重启即生效。
	syncRuntimeActiveCooldownSec atomic.Int64
	syncRuntimeRequestTimeoutSec atomic.Int64
	syncRuntimeExclusions        atomic.Pointer[orderSyncExclusionRules]

	syncDBChan chan *OrderSyncPayload

	// syncWg 管 worker 和 DB writer。
	syncWg sync.WaitGroup

	// syncPollWg 管正在运行的长轮询调度器。
	syncPollWg sync.WaitGroup

	syncBatchBuf []*OrderSyncPayload

	syncRedis *redis.Client

	redisClientsMu sync.Mutex
	redisClients   = make(map[int]*redis.Client)
)

var syncEnsureEnqueuedScript = redis.NewScript(`
redis.call("SET", KEYS[1], ARGV[1])
redis.call("LREM", KEYS[2], 0, ARGV[2])
redis.call("LPUSH", KEYS[2], ARGV[2])
return 1
`)

// -------------------- 数据结构 --------------------

type OrderSyncTask struct {
	OID             string
	UID             int64
	Yid             string
	Kcname          string
	Status          string `json:"status,omitempty"`
	FinishedRefresh bool   `json:"finished_refresh,omitempty"`

	User string
	Pass string
	Noun string
	Kcid string

	Hid             string
	Ddremark        string
	Addtime         string
	ExcludedKeyword string `json:"excluded_keyword,omitempty"`
}

type OrderSyncPayload struct {
	OID       string
	UID       string
	Yid       string
	Status    string
	Remarks   string
	Process   string
	ExamStart string
	ExamEnd   string
	CreatedAt string
	IsChanged bool
	IsLog     bool
	Requeue   bool

	// OldStatus 用于自动同步的条件更新，避免覆盖查询期间发生的补刷；旧值不写入 Redis。
	OldStatus  string `json:"-"`
	OldRemarks string `json:"-"`

	// Task 仅用于 Redis 重新入队，不参与订单字段更新。
	Task *OrderSyncTask
}

type OrderSyncRedisItem struct {
	Task *OrderSyncTask    `json:"task"`
	Old  *OrderSyncPayload `json:"old"`
}

// -------------------- Redis 初始化 --------------------

// GetRedisClient 统一从系统环境变量读取 Redis 连接信息，并按 dbNum 返回单例 Redis 客户端。
//
// 使用方式：
//
//	rdb, err := GetRedisClient(RedisDBOrderSync)
//	if err != nil { ... }
//	rdb.Set(ctx, "key", "value", time.Minute)
//
// 设计原则：
// 1. .env 只放 Redis 服务器连接信息，不放具体业务使用哪个 DB。
// 2. 不同业务使用哪个 Redis DB，由代码里的常量决定，避免所有缓存都堆到 redis0。
// 3. go-redis 的 Client 本身是并发安全的；同一个 DB 只创建一个连接池，全局复用。
func GetRedisClient(dbNum int) (*redis.Client, error) {
	if dbNum < 0 || dbNum > 15 {
		return nil, fmt.Errorf("Redis DB 编号不合法: %d，Redis 默认 DB 范围是 0-15", dbNum)
	}

	redisClientsMu.Lock()
	if client, ok := redisClients[dbNum]; ok && client != nil {
		redisClientsMu.Unlock()
		return client, nil
	}
	redisClientsMu.Unlock()

	addr := strings.TrimSpace(os.Getenv("REDIS_ADDR"))
	if addr == "" {
		host := strings.TrimSpace(os.Getenv("REDIS_HOST"))
		if host == "" {
			host = "127.0.0.1"
		}

		port := strings.TrimSpace(os.Getenv("REDIS_PORT"))
		if port == "" {
			port = "6379"
		}

		addr = host + ":" + port
	}

	password := os.Getenv("REDIS_PASSWORD")
	username := os.Getenv("REDIS_USERNAME")

	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		Username:     username,
		Password:     password,
		DB:           dbNum,
		PoolSize:     100,
		MinIdleConns: 10,
		DialTimeout:  5 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("Redis 连接失败 addr=%s db=%d: %w", addr, dbNum, err)
	}

	redisClientsMu.Lock()
	if old, ok := redisClients[dbNum]; ok && old != nil {
		redisClientsMu.Unlock()
		_ = client.Close()
		return old, nil
	}
	redisClients[dbNum] = client
	redisClientsMu.Unlock()

	return client, nil
}

type orderSyncRuntimeConfig struct {
	SyncConcurrency int `json:"sync_concurrency"`

	// ActiveCooldownSec 进行中订单的最小轮询间隔（秒）。
	// 这是控制上游请求速率的主旋钮：稳态速率约等于 活跃订单数 / 该值，
	// 与并发数无关。被上游风控时优先调大它。
	ActiveCooldownSec int `json:"active_cooldown_sec"`

	// RequestTimeoutSec 单次上游查询超时（秒）。模板里的 TimeoutMs 优先于它。
	RequestTimeoutSec        int      `json:"request_timeout_sec"`
	ExcludedHIDs             []string `json:"excluded_hids"`
	MaxAgeDays               int      `json:"max_age_days"`
	ExcludedResponseKeywords []string `json:"excluded_response_keywords"`
	FinalStatusKeywords      []string `json:"final_status_keywords"`
	HourlyStatusKeywords     []string `json:"hourly_status_keywords"`
}

func normalizeActiveCooldownSec(n int) int {
	if n < orderSyncMinActiveCooldownSec {
		return orderSyncDefaultActiveCooldownSec
	}
	if n > orderSyncMaxActiveCooldownSec {
		return orderSyncMaxActiveCooldownSec
	}
	return n
}

func normalizeRequestTimeoutSec(n int) int {
	if n < orderSyncMinRequestTimeoutSec {
		return orderSyncDefaultRequestTimeoutSec
	}
	if n > orderSyncMaxRequestTimeoutSec {
		return orderSyncMaxRequestTimeoutSec
	}
	return n
}

// getOrderSyncActiveCooldown 返回当前生效的进行中订单冷却时长。
func getOrderSyncActiveCooldown() time.Duration {
	return time.Duration(getOrderSyncActiveCooldownSec()) * time.Second
}

func getOrderSyncActiveCooldownSec() int {
	return normalizeActiveCooldownSec(int(syncRuntimeActiveCooldownSec.Load()))
}

// getOrderSyncRequestTimeout 返回当前生效的默认上游请求超时。
func getOrderSyncRequestTimeout() time.Duration {
	return time.Duration(getOrderSyncRequestTimeoutSec()) * time.Second
}

func getOrderSyncRequestTimeoutSec() int {
	return normalizeRequestTimeoutSec(int(syncRuntimeRequestTimeoutSec.Load()))
}

func normalizeOrderSyncConcurrency(n int) int {
	if n <= 0 {
		return syncDefaultWorkerCount
	}
	if n > syncMaxWorkerCount {
		return syncMaxWorkerCount
	}
	return n
}

func getOrderSyncConcurrency() int {
	n := int(syncRuntimeConcurrency.Load())
	return normalizeOrderSyncConcurrency(n)
}

func GetDefaultRedisClient() (*redis.Client, error) {
	return GetRedisClient(RedisDBDefault)
}

func GetOrderSyncRedisClient() (*redis.Client, error) {
	return GetRedisClient(RedisDBOrderSync)
}

func ensureOrderSyncQueuedSchema() error {
	for _, columnName := range []string{"last_sync_time", "next_sync_time"} {
		exists, err := orderSyncColumnExists(columnName)
		if err != nil {
			return err
		}
		if exists {
			if _, err := db.Exec(fmt.Sprintf("ALTER TABLE lc_study_order DROP COLUMN %s", columnName)); err != nil {
				return err
			}
		}
	}

	var columnCount int
	if err := db.Get(&columnCount, `
		SELECT COUNT(1)
		FROM information_schema.columns
		WHERE table_schema = DATABASE()
		  AND table_name = 'lc_study_order'
		  AND column_name = 'sync_queued'
	`); err != nil {
		return err
	}
	if columnCount == 0 {
		if _, err := db.Exec(`ALTER TABLE lc_study_order ADD COLUMN sync_queued TINYINT(1) NOT NULL DEFAULT 0 COMMENT '订单同步是否已入Redis传送带:0否1是'`); err != nil {
			return err
		}
	}

	exists, err := orderSyncColumnExists("sync_excluded_keyword")
	if err != nil {
		return err
	}
	if !exists {
		if _, err := db.Exec(`ALTER TABLE lc_study_order ADD COLUMN sync_excluded_keyword VARCHAR(255) NOT NULL DEFAULT '' COMMENT '自动同步命中的排除关键词'`); err != nil {
			return err
		}
	}

	var indexCount int
	if err := db.Get(&indexCount, `
		SELECT COUNT(1)
		FROM information_schema.statistics
		WHERE table_schema = DATABASE()
		  AND table_name = 'lc_study_order'
		  AND index_name = 'idx_order_sync_queue'
	`); err != nil {
		return err
	}
	if indexCount == 0 {
		if _, err := db.Exec(`ALTER TABLE lc_study_order ADD INDEX idx_order_sync_queue (sync_queued, dockstatus, status, oid)`); err != nil {
			return err
		}
	}
	return nil
}

func orderSyncColumnExists(columnName string) (bool, error) {
	var columnCount int
	if err := db.Get(&columnCount, `
		SELECT COUNT(1)
		FROM information_schema.columns
		WHERE table_schema = DATABASE()
		  AND table_name = 'lc_study_order'
		  AND column_name = ?
	`, columnName); err != nil {
		return false, err
	}
	return columnCount > 0, nil
}

func CloseRedisClients() {
	redisClientsMu.Lock()
	clients := redisClients
	redisClients = make(map[int]*redis.Client)
	redisClientsMu.Unlock()

	for _, client := range clients {
		if client != nil {
			_ = client.Close()
		}
	}
}

func CloseRedisClient() {
	CloseRedisClients()
}

// -------------------- 启动与停止 --------------------

func StartOrderSyncScheduler() {
	rdb, err := GetOrderSyncRedisClient()
	if err != nil {
		SyncLog.With("task_type", "order_sync").Errorf("订单同步调度器启动失败，Redis不可用: %v", err)
		return
	}
	syncRedis = rdb

	syncStopCh = make(chan struct{})
	syncStopOnce = sync.Once{}
	syncRunning.Store(false)

	syncDBChan = make(chan *OrderSyncPayload, syncDBChanBuffer)
	syncBatchBuf = make([]*OrderSyncPayload, 0, syncBatchSize)

	if err := ensureOrderSyncQueuedSchema(); err != nil {
		SyncLog.With("task_type", "order_sync").Errorf("订单同步 sync_queued 字段初始化失败: %v", err)
	}

	loadOrderSyncTaskConfig()

	syncWg.Add(1)
	go syncConfigWatcher()

	for i := 0; i < syncMaxWorkerCount; i++ {
		syncWg.Add(1)
		go syncWorker(i)
	}

	syncWg.Add(1)
	go syncBatchWriter()

	maybeStartOrderSyncEngine()
}

func StopOrderSyncScheduler() {
	syncStopOnce.Do(func() {
		syncCronMu.Lock()
		if syncCron != nil {
			_ = syncCron.Stop()
			syncCron = nil
		}
		syncCronEntryID = 0
		syncCronExpression = ""
		syncCronMu.Unlock()

		if syncStopCh != nil {
			close(syncStopCh)
		}

		syncPollWg.Wait()

		syncWg.Wait()

		// writer 停止后，尽量把 DB channel 里剩余内容捞出来再刷盘。
		syncDrainDBChan()
		syncFlushBatch()

		CloseRedisClient()
	})
}

// -------------------- 任务配置加载 --------------------

type orderSyncTaskConfigRow struct {
	ID             int64  `db:"id"`
	IsEnabled      bool   `db:"is_enabled"`
	CronExpression string `db:"cron_expression"`
	ConfigJSON     string `db:"config_json"`
}

func loadOrderSyncTaskConfig() {
	task, err := getOrderSyncTaskConfigRow()
	if err != nil {
		if err != sql.ErrNoRows {
			SyncLog.With("task_type", "order_sync").Errorf("加载订单同步任务配置失败: %v", err)
		}
		syncRuntimeConcurrency.Store(int64(syncDefaultWorkerCount))
		return
	}

	applyOrderSyncTaskConfig(task)

	if !task.IsEnabled || strings.TrimSpace(task.CronExpression) == "" {
		return
	}

	if _, err := parseCronExpr(task.CronExpression); err != nil {
		SyncLog.With("task_type", "order_sync").Errorf("订单同步 Cron 表达式不合法: %s, err=%v", task.CronExpression, err)
		return
	}

	syncCron = cron.New(cron.WithSeconds())
	if _, err := syncCron.AddFunc(task.CronExpression, func() {
		runOrderSyncTask()
	}); err != nil {
		SyncLog.With("task_type", "order_sync").Errorf("注册订单同步 Cron 失败: %v", err)
		return
	}
	syncCron.Start()

	SyncLog.With("task_type", "order_sync").Infof(
		"订单同步调度器启动成功！当前开关:%v, Cron:%s, 并发:%d",
		task.IsEnabled,
		task.CronExpression,
		getOrderSyncConcurrency(),
	)
}

func getOrderSyncTaskConfigRow() (*orderSyncTaskConfigRow, error) {
	var task orderSyncTaskConfigRow
	err := db.Get(&task, `
		SELECT id, is_enabled, cron_expression, COALESCE(config_json, '{}') AS config_json
		FROM lc_study_sync_task
		WHERE interface_id = 0 AND task_key = 'order_sync'
		LIMIT 1
	`)
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func applyOrderSyncTaskConfig(task *orderSyncTaskConfigRow) {
	if task == nil {
		syncTaskEnabled.Store(false)
		syncRuntimeConcurrency.Store(int64(syncDefaultWorkerCount))
		syncRuntimeActiveCooldownSec.Store(int64(orderSyncDefaultActiveCooldownSec))
		syncRuntimeRequestTimeoutSec.Store(int64(orderSyncDefaultRequestTimeoutSec))
		setOrderSyncRules(nil, 0, nil, nil, nil)
		return
	}

	var cfg orderSyncRuntimeConfig
	if strings.TrimSpace(task.ConfigJSON) != "" && strings.TrimSpace(task.ConfigJSON) != "null" {
		if err := json.Unmarshal([]byte(task.ConfigJSON), &cfg); err != nil {
			SyncLog.With("task_type", "order_sync").Errorf("解析订单同步配置失败，使用默认值: %v", err)
		}
	}

	concurrency := normalizeOrderSyncConcurrency(cfg.SyncConcurrency)
	activeCooldownSec := normalizeActiveCooldownSec(cfg.ActiveCooldownSec)
	requestTimeoutSec := normalizeRequestTimeoutSec(cfg.RequestTimeoutSec)
	finalStatusKeywords := cfg.FinalStatusKeywords
	if finalStatusKeywords == nil {
		finalStatusKeywords = defaultOrderSyncFinalStatusKeywords
	}
	hourlyStatusKeywords := cfg.HourlyStatusKeywords
	if hourlyStatusKeywords == nil {
		hourlyStatusKeywords = defaultOrderSyncHourlyStatusKeywords
	}

	oldConcurrency := getOrderSyncConcurrency()
	oldActiveCooldownSec := getOrderSyncActiveCooldownSec()
	oldRequestTimeoutSec := getOrderSyncRequestTimeoutSec()

	syncTaskID = task.ID
	syncTaskEnabled.Store(task.IsEnabled)
	syncRuntimeConcurrency.Store(int64(concurrency))
	syncRuntimeActiveCooldownSec.Store(int64(activeCooldownSec))
	syncRuntimeRequestTimeoutSec.Store(int64(requestTimeoutSec))
	setOrderSyncRules(cfg.ExcludedHIDs, cfg.MaxAgeDays, cfg.ExcludedResponseKeywords, finalStatusKeywords, hourlyStatusKeywords)

	if oldConcurrency != concurrency {
		SyncLog.With("task_type", "order_sync").Infof("订单同步并发已更新: %d -> %d", oldConcurrency, concurrency)
	}
	if oldActiveCooldownSec != activeCooldownSec {
		SyncLog.With("task_type", "order_sync").Infof("订单同步轮询间隔已更新: %d 秒 -> %d 秒", oldActiveCooldownSec, activeCooldownSec)
	}
	if oldRequestTimeoutSec != requestTimeoutSec {
		SyncLog.With("task_type", "order_sync").Infof("订单同步请求超时已更新: %d 秒 -> %d 秒", oldRequestTimeoutSec, requestTimeoutSec)
	}
}

func reloadOrderSyncRuntimeConfig() {
	task, err := getOrderSyncTaskConfigRow()
	if err != nil {
		if err != sql.ErrNoRows {
			SyncLog.With("task_type", "order_sync").Errorf("刷新订单同步任务配置失败: %v", err)
		}
		return
	}
	applyOrderSyncTaskConfig(task)
}

// -------------------- 调度器核心 --------------------

func RefreshOrderSyncTaskConfig() {
	reloadOrderSyncRuntimeConfig()
}

func syncConfigWatcher() {
	defer syncWg.Done()

	ticker := time.NewTicker(syncConfigRefreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-syncStopCh:
			return
		case <-ticker.C:
			RefreshOrderSyncTaskConfig()
			maybeStartOrderSyncEngine()
		}
	}
}

func maybeStartOrderSyncEngine() {
	if syncTaskEnabled.Load() {
		go runOrderSyncTask()
	}
}

func runOrderSyncTask() {
	if !syncTaskEnabled.Load() {
		return
	}
	if !syncRunning.CompareAndSwap(false, true) {
		return
	}

	syncPollWg.Add(1)
	defer func() {
		syncRunning.Store(false)
		syncPollWg.Done()
	}()

	markOrderSyncLastRun()

	syncEngineLoop()
}

// 常驻同步引擎的执行时间记录实际启动和循环心跳，不依赖本轮是否有订单变化。
func markOrderSyncLastRun() {
	if syncTaskID <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, "UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", syncTaskID); err != nil {
		SyncLog.With("task_type", "order_sync").Warnf("更新订单同步 last_run_time 失败: %v", err)
	}
}

func syncEngineLoop() {
	SyncLog.With("task_type", "order_sync").Infof("订单同步 Redis 传送带引擎已被 Cron 唤醒，开始工作...")

	backfillTicker := time.NewTicker(syncDBBackfillInterval)
	defer backfillTicker.Stop()

	reclaimTicker := time.NewTicker(syncProcessingReclaimTick)
	defer reclaimTicker.Stop()
	doneRefreshTicker := time.NewTicker(syncDoneRefreshInterval)
	defer doneRefreshTicker.Stop()

	configTicker := time.NewTicker(1 * time.Minute)
	defer configTicker.Stop()

	repairTicker := time.NewTicker(1 * time.Minute)
	defer repairTicker.Stop()

	for {
		select {
		case <-syncStopCh:
			return

		case <-configTicker.C:
			reloadOrderSyncRuntimeConfig()
			if syncTaskEnabled.Load() {
				markOrderSyncLastRun()
			}

		case <-backfillTicker.C:
			if syncTaskEnabled.Load() {
				syncEnqueuePendingOrdersFromDB()
			}

		case <-reclaimTicker.C:
			if syncTaskEnabled.Load() {
				syncReclaimExpiredProcessing()
			}

		case <-repairTicker.C:
			if syncTaskEnabled.Load() {
				syncRepairMissingQueuedOrders()
			}

		case <-doneRefreshTicker.C:
			if syncTaskEnabled.Load() {
				syncEnqueueFinishedOrdersForRefresh()
			}
		}
	}
}

// -------------------- Redis 传送带 --------------------

func syncEnsureEnqueuedItem(ctx context.Context, item *OrderSyncRedisItem) (bool, error) {
	if syncRedis == nil || item == nil || item.Task == nil || item.Task.OID == "" {
		return false, fmt.Errorf("invalid redis sync item")
	}
	if isOrderSyncTaskExcluded(item.Task) {
		return false, syncReleaseExcludedOrder(ctx, item.Task.OID)
	}

	raw, err := json.Marshal(item)
	if err != nil {
		return false, err
	}

	oid := item.Task.OID
	n, err := syncEnsureEnqueuedScript.Run(ctx, syncRedis, []string{syncRedisItemKey(oid), syncRedisLoopKey}, raw, oid).Int()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func syncRequeueProcessingItem(ctx context.Context, item *OrderSyncRedisItem) error {
	if syncRedis == nil || item == nil || item.Task == nil || item.Task.OID == "" {
		return fmt.Errorf("invalid redis sync item")
	}
	if isOrderSyncTaskExcluded(item.Task) {
		return syncReleaseExcludedOrder(ctx, item.Task.OID)
	}

	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}

	oid := strings.TrimSpace(item.Task.OID)
	pipe := syncRedis.TxPipeline()
	pipe.Set(ctx, syncRedisItemKey(oid), raw, 0)
	pipe.LRem(ctx, syncRedisProcessingKey, 1, oid)
	// Worker 从右侧取，处理完成放左侧，保证列表按圆环顺序公平转动。
	pipe.LRem(ctx, syncRedisLoopKey, 0, oid)
	pipe.LPush(ctx, syncRedisLoopKey, oid)
	pipe.Del(ctx, syncLeaseKey(oid))
	_, err = pipe.Exec(ctx)
	return err
}

func syncLoadItem(ctx context.Context, oid string) (*OrderSyncRedisItem, error) {
	if syncRedis == nil || oid == "" {
		return nil, fmt.Errorf("invalid redis or oid")
	}

	raw, err := syncRedis.Get(ctx, syncRedisItemKey(oid)).Bytes()
	if err != nil {
		return nil, err
	}

	var item OrderSyncRedisItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	if item.Task == nil || item.Task.OID == "" {
		return nil, fmt.Errorf("invalid redis item payload")
	}
	return &item, nil
}

// EnqueueOrderSyncByOID 可在下单成功、手动补单、后台改状态后调用。
// 这样新订单可以直接进入 Redis 传送带，不必等待 DB 回填扫描。
func EnqueueOrderSyncByOID(ctx context.Context, oid string, delay time.Duration) error {
	if strings.TrimSpace(oid) == "" {
		return fmt.Errorf("empty oid")
	}

	row, err := syncGetOrderRowByOID(oid)
	if err != nil {
		return err
	}
	item := syncBuildRedisItemFromRow(row)
	if isOrderSyncTaskExcluded(item.Task) {
		return nil
	}
	_, err = db.ExecContext(ctx, "UPDATE lc_study_order SET sync_queued = 1 WHERE oid = ? AND sync_queued = 0", oid)
	if err != nil {
		return err
	}
	if _, err := syncEnsureEnqueuedItem(ctx, item); err != nil {
		_, _ = db.ExecContext(ctx, "UPDATE lc_study_order SET sync_queued = 0 WHERE oid = ?", oid)
		return err
	}
	return nil
}

// -------------------- DB 新单补入队列 --------------------

type syncOrderDBRow struct {
	OID             string `db:"oid"`
	UID             int64  `db:"uid"`
	Yid             string `db:"yid"`
	Kcname          string `db:"kcname"`
	User            string `db:"user"`
	Pass            string `db:"pass"`
	Noun            string `db:"noun"`
	Kcid            string `db:"kcid"`
	Hid             string `db:"hid"`
	Ddremark        string `db:"ddremark"`
	Addtime         string `db:"addtime"`
	ExcludedKeyword string `db:"sync_excluded_keyword"`
	Status          string `db:"status"`
	Remarks         string `db:"remarks"`
	Process         string `db:"process"`
	ExamStart       string `db:"examStartTime"`
	ExamEnd         string `db:"examEndTime"`
}

func syncGetOrderRowByOID(oid string) (*syncOrderDBRow, error) {
	var row syncOrderDBRow
	err := db.Get(&row, `
		SELECT oid, uid, yid, kcname, user, pass, noun, kcid, hid, ddremark,
		       DATE_FORMAT(addtime, '%Y-%m-%d %H:%i:%s') as addtime, sync_excluded_keyword,
		       COALESCE(status,'') as status,
		       COALESCE(remarks,'') as remarks,
		       COALESCE(process,'') as process,
		       COALESCE(examStartTime,'') as examStartTime,
		       COALESCE(examEndTime,'') as examEndTime
		FROM lc_study_order
		WHERE oid = ?
		LIMIT 1
	`, oid)
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func syncEnqueuePendingOrdersFromDB() int {
	excludedSQL, args := orderSyncExclusionFilter()
	statusFilter, statusArgs := orderSyncFinalStatusSQLFilter("status", orderSyncFinalStatusKeywords())
	excludedSQL += statusFilter
	args = append(args, statusArgs...)
	query := `
		SELECT oid, uid, yid, kcname, user, pass, noun, kcid, hid, ddremark,
		       DATE_FORMAT(addtime, '%Y-%m-%d %H:%i:%s') as addtime, sync_excluded_keyword,
		       COALESCE(status,'') as status,
		       COALESCE(remarks,'') as remarks,
		       COALESCE(process,'') as process,
		       COALESCE(examStartTime,'') as examStartTime,
		       COALESCE(examEndTime,'') as examEndTime
		FROM lc_study_order
		WHERE sync_queued = 0
		  AND dockstatus = '1'
		  AND hid != '' AND hid IS NOT NULL
	` + excludedSQL + ` ORDER BY oid ASC
		LIMIT ?
	`

	var rows []syncOrderDBRow
	if err := db.Select(&rows, query, append(args, syncEnqueueBatchSize)...); err != nil {
		SyncLog.With("task_type", "order_sync").Errorf("查询待入队订单失败: %v", err)
		return 0
	}
	if len(rows) == 0 {
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for i := range rows {
		row := rows[i]
		item := syncBuildRedisItemFromRow(&row)

		res, err := db.ExecContext(ctx, "UPDATE lc_study_order SET sync_queued = 1 WHERE oid = ? AND sync_queued = 0", row.OID)
		if err != nil {
			SyncLog.With("task_type", "order_sync").Errorf("订单 sync_queued 标记失败，订单:%s，错误:%v", row.OID, err)
			continue
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			continue
		}
		if _, err := syncEnsureEnqueuedItem(ctx, item); err != nil {
			SyncLog.With("task_type", "order_sync").Errorf("Redis 传送带入队失败，订单:%s，错误:%v", row.OID, err)
			_, _ = db.ExecContext(ctx, "UPDATE lc_study_order SET sync_queued = 0 WHERE oid = ?", row.OID)
			continue
		}
	}

	return len(rows)
}

func syncEnqueueFinishedOrdersForRefresh() int {
	rules := syncRuntimeExclusions.Load()
	if rules == nil || len(rules.hourlyStatusKeywords) == 0 {
		return 0
	}
	cursor := ""
	if syncRedis != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		cursor, _ = syncRedis.Get(ctx, syncRedisDoneCursorKey).Result()
		cancel()
	}

	excludedSQL, excludedArgs := orderSyncExclusionFilter()
	conditions := make([]string, 0, len(rules.hourlyStatusKeywords))
	for _, keyword := range rules.hourlyStatusKeywords {
		conditions = append(conditions, "LOCATE(?, LOWER(status)) > 0")
		excludedArgs = append(excludedArgs, strings.ToLower(keyword))
	}
	query := `
		SELECT oid, uid, yid, kcname, user, pass, noun, kcid, hid, ddremark,
		       DATE_FORMAT(addtime, '%Y-%m-%d %H:%i:%s') as addtime, sync_excluded_keyword,
		       COALESCE(status,'') as status,
		       COALESCE(remarks,'') as remarks,
		       COALESCE(process,'') as process,
		       COALESCE(examStartTime,'') as examStartTime,
		       COALESCE(examEndTime,'') as examEndTime
		FROM lc_study_order
		WHERE dockstatus = '1'
		  AND hid != '' AND hid IS NOT NULL
		  AND oid > ?
	` + excludedSQL + " AND (" + strings.Join(conditions, " OR ") + `) ORDER BY oid ASC
		LIMIT ?
	`

	var rows []syncOrderDBRow
	args := append([]interface{}{cursor}, excludedArgs...)
	args = append(args, syncEnqueueBatchSize)
	if err := db.Select(&rows, query, args...); err != nil {
		SyncLog.With("task_type", "order_sync").Errorf("查询已完成复查订单失败: %v", err)
		return 0
	}
	if len(rows) == 0 && cursor != "" {
		args[0] = ""
		if err := db.Select(&rows, query, args...); err != nil {
			SyncLog.With("task_type", "order_sync").Errorf("查询已完成复查订单失败: %v", err)
			return 0
		}
	}
	if len(rows) == 0 {
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	enqueued := 0
	for i := range rows {
		row := rows[i]
		res, err := db.ExecContext(ctx, "UPDATE lc_study_order SET sync_queued = 1 WHERE oid = ? AND sync_queued = 0", row.OID)
		if err != nil {
			SyncLog.With("task_type", "order_sync").Errorf("已完成订单复查 sync_queued 标记失败，订单:%s，错误:%v", row.OID, err)
			continue
		}
		if affected, _ := res.RowsAffected(); affected == 0 {
			continue
		}
		item := syncBuildRedisItemFromRow(&row)
		item.Task.FinishedRefresh = true
		if _, err := syncEnsureEnqueuedItem(ctx, item); err != nil {
			SyncLog.With("task_type", "order_sync").Errorf("已完成订单复查入队失败，订单:%s，错误:%v", row.OID, err)
			_, _ = db.ExecContext(ctx, "UPDATE lc_study_order SET sync_queued = 0 WHERE oid = ?", row.OID)
			continue
		}
		enqueued++
	}
	if syncRedis != nil {
		_ = syncRedis.Set(ctx, syncRedisDoneCursorKey, rows[len(rows)-1].OID, 0).Err()
	}
	return enqueued
}

func syncRepairMissingQueuedOrders() int {
	cursor := ""
	if syncRedis != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		cursor, _ = syncRedis.Get(ctx, syncRedisRepairCursorKey).Result()
		cancel()
	}

	query := `
		SELECT oid
		FROM lc_study_order
		WHERE sync_queued = 1
		  AND dockstatus = '1'
		  AND hid != '' AND hid IS NOT NULL
		  AND oid > ?
		ORDER BY oid ASC
		LIMIT ?
	`

	var rows []struct {
		OID string `db:"oid"`
	}
	args := []interface{}{cursor, syncEnqueueBatchSize}
	if err := db.Select(&rows, query, args...); err != nil {
		SyncLog.With("task_type", "order_sync").Errorf("查询待修复入队标记失败: %v", err)
		return 0
	}
	if len(rows) == 0 && cursor != "" {
		cursor = ""
		args[0] = cursor
		if err := db.Select(&rows, query, args...); err != nil {
			SyncLog.With("task_type", "order_sync").Errorf("查询待修复入队标记失败: %v", err)
			return 0
		}
	}
	if len(rows) == 0 || syncRedis == nil {
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	repaired := 0
	for _, row := range rows {
		oid := strings.TrimSpace(row.OID)
		if oid == "" {
			continue
		}
		n, err := syncRedis.Exists(ctx, syncRedisItemKey(oid)).Result()
		if err != nil || n > 0 {
			continue
		}
		if _, err := db.ExecContext(ctx, "UPDATE lc_study_order SET sync_queued = 0 WHERE oid = ? AND sync_queued = 1", oid); err != nil {
			SyncLog.With("task_type", "order_sync").Errorf("修复入队标记失败，订单:%s，错误:%v", oid, err)
			continue
		}
		repaired++
	}
	_ = syncRedis.Set(ctx, syncRedisRepairCursorKey, rows[len(rows)-1].OID, 0).Err()
	return repaired
}

func syncBuildRedisItemFromRow(r *syncOrderDBRow) *OrderSyncRedisItem {
	if r == nil {
		return nil
	}

	task := &OrderSyncTask{
		OID:             r.OID,
		UID:             r.UID,
		Yid:             r.Yid,
		Kcname:          r.Kcname,
		User:            r.User,
		Pass:            r.Pass,
		Noun:            r.Noun,
		Kcid:            r.Kcid,
		Hid:             r.Hid,
		Ddremark:        r.Ddremark,
		Addtime:         r.Addtime,
		ExcludedKeyword: r.ExcludedKeyword,
		Status:          r.Status,
	}

	old := &OrderSyncPayload{
		OID:       r.OID,
		UID:       fmt.Sprintf("%d", r.UID),
		Yid:       r.Yid,
		Status:    r.Status,
		Remarks:   r.Remarks,
		Process:   r.Process,
		ExamStart: r.ExamStart,
		ExamEnd:   r.ExamEnd,
	}

	return &OrderSyncRedisItem{Task: task, Old: old}
}

func syncCooldownKey(oid string) string {
	return syncRedisCooldownKeyPrefix + strings.TrimSpace(oid)
}

func syncLeaseKey(oid string) string {
	return syncRedisLeaseKeyPrefix + strings.TrimSpace(oid)
}

func syncAcquireProcessingLease(ctx context.Context, oid string) bool {
	if syncRedis == nil || strings.TrimSpace(oid) == "" {
		return false
	}
	ok, err := syncRedis.SetNX(ctx, syncLeaseKey(oid), "1", syncProcessingLeaseTTL).Result()
	if err != nil {
		SyncLog.With("task_type", "order_sync").Errorf("Redis 订单处理租约获取失败，订单:%s，错误:%v", oid, err)
		return false
	}
	return ok
}

func syncHasCooldown(ctx context.Context, oid string) bool {
	if syncRedis == nil || oid == "" {
		return false
	}
	n, err := syncRedis.Exists(ctx, syncCooldownKey(oid)).Result()
	return err == nil && n > 0
}

func syncSetCooldown(ctx context.Context, oid string, status string) {
	if syncRedis == nil || oid == "" {
		return
	}
	d := syncCooldownDuration(status)
	if d <= 0 {
		_ = syncRedis.Del(ctx, syncCooldownKey(oid)).Err()
		return
	}
	_ = syncRedis.Set(ctx, syncCooldownKey(oid), "1", d).Err()
}

func syncCooldownDuration(status string) time.Duration {
	switch syncOrderStatusGroup(status) {
	case "exam":
		return 30 * time.Minute
	default:
		// 进行中订单也要有冷却罩。否则传送带会以 worker 的最快速度空转，
		// 少量活跃订单就能把同一个订单每秒重复打到上游，触发对方风控。
		return getOrderSyncActiveCooldown()
	}
}

func syncMoveProcessingBackToLoop(ctx context.Context, oid string) {
	if syncRedis == nil || strings.TrimSpace(oid) == "" {
		return
	}
	pipe := syncRedis.Pipeline()
	pipe.LRem(ctx, syncRedisProcessingKey, 1, oid)
	pipe.LPush(ctx, syncRedisLoopKey, oid)
	pipe.Del(ctx, syncLeaseKey(oid))
	_, _ = pipe.Exec(ctx)
}

func syncAckProcessing(ctx context.Context, oid string) {
	if syncRedis == nil || strings.TrimSpace(oid) == "" {
		return
	}
	pipe := syncRedis.Pipeline()
	pipe.LRem(ctx, syncRedisProcessingKey, 1, oid)
	pipe.Del(ctx, syncLeaseKey(oid))
	_, _ = pipe.Exec(ctx)
}

func syncReclaimExpiredProcessing() {
	if syncRedis == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	oids, err := syncRedis.LRange(ctx, syncRedisProcessingKey, 0, -1).Result()
	if err != nil || len(oids) == 0 {
		return
	}

	for _, oid := range oids {
		if strings.TrimSpace(oid) == "" {
			continue
		}
		n, err := syncRedis.Exists(ctx, syncLeaseKey(oid)).Result()
		if err == nil && n == 0 {
			syncMoveProcessingBackToLoop(ctx, oid)
		}
	}
}

// -------------------- Worker Pool --------------------

func syncWorker(id int) {
	defer syncWg.Done()

	for {
		if !syncTaskEnabled.Load() {
			select {
			case <-syncStopCh:
				return
			case <-time.After(time.Second):
				continue
			}
		}
		if id >= getOrderSyncConcurrency() {
			select {
			case <-syncStopCh:
				return
			case <-time.After(time.Second):
				continue
			}
		}

		ctx, cancel := context.WithTimeout(context.Background(), syncWorkerPopTimeout+time.Second)
		oid, err := syncRedis.BLMove(ctx, syncRedisLoopKey, syncRedisProcessingKey, "RIGHT", "LEFT", syncWorkerPopTimeout).Result()
		cancel()

		select {
		case <-syncStopCh:
			return
		default:
		}
		if err != nil {
			continue
		}
		oid = strings.TrimSpace(oid)
		if oid == "" {
			continue
		}

		workCtx, workCancel := context.WithTimeout(context.Background(), 5*time.Second)
		item, loadErr := syncLoadItem(workCtx, oid)
		if loadErr != nil {
			syncAckProcessing(workCtx, oid)
			workCancel()
			continue
		}
		if isOrderSyncTaskExcluded(item.Task) {
			if err := syncReleaseExcludedOrder(workCtx, oid); err != nil {
				syncLogOrderFailure(oid, "order_sync", fmt.Sprintf("移除已排除订单失败: %v", err))
				syncMoveProcessingBackToLoop(workCtx, oid)
			}
			workCancel()
			continue
		}
		if syncHasCooldown(workCtx, oid) {
			syncMoveProcessingBackToLoop(workCtx, oid)
			workCancel()
			// 整圈订单都在冷却期时，避免高速空转反复刷 Redis。
			select {
			case <-syncStopCh:
				return
			case <-time.After(syncCooldownSpinPause):
			}
			continue
		}
		if ok := syncAcquireProcessingLease(workCtx, oid); !ok {
			syncAckProcessing(workCtx, oid)
			workCancel()
			continue
		}
		workCancel()

		syncProcessTask(item)
	}
}

func syncProcessTask(item *OrderSyncRedisItem) {
	if item == nil || item.Task == nil || item.Task.OID == "" {
		return
	}

	task := item.Task
	if isOrderSyncTaskExcluded(task) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := syncReleaseExcludedOrder(ctx, task.OID); err != nil {
			syncLogOrderFailure(task.OID, "order_sync", fmt.Sprintf("移除已排除订单失败: %v", err))
			syncMoveProcessingBackToLoop(ctx, task.OID)
		}
		return
	}
	oldPayload := item.Old
	hasOld := oldPayload != nil

	tplPtr, err := GetTemplateCached(task.Hid, "query_order")
	if err != nil || tplPtr == nil {
		syncLogOrderFailure(task.OID, "order_sync", fmt.Sprintf("货源[%s]未找到可用的 query_order 模板", task.Hid))
		syncPushUnchangedLoopPayload(task, hasOld, oldPayload)
		return
	}
	tpl := *tplPtr

	huoyuanRow, err := GetHuoyuanByHidCached(context.Background(), task.Hid)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		syncLogOrderFailure(task.OID, "order_sync", fmt.Sprintf("货源[%s]配置缺失或未配置接口地址", task.Hid))
		syncPushUnchangedLoopPayload(task, hasOld, oldPayload)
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

	timeoutDuration := getOrderSyncRequestTimeout()
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	if timeoutDuration <= 0 {
		timeoutDuration = getOrderSyncRequestTimeout()
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeoutDuration)
	defer cancel()
	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)
	defer finishDiagnostics()

	result, err := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)
	if err != nil {
		syncLogOrderFailure(task.OID, "order_sync", fmt.Sprintf("上游请求失败: %v", err))
		syncPushUnchangedLoopPayload(task, hasOld, oldPayload)
		return
	}

	respStr := ""
	if rawStr, ok := result["raw"].(string); ok {
		respStr = rawStr
	}
	if keyword := orderSyncResponseExcludedKeyword(respStr); keyword != "" {
		// 先持久化命中结果，避免移出队列后又被数据库扫描重新加入。
		_, err := db.ExecContext(ctx, "UPDATE lc_study_order SET sync_excluded_keyword = ? WHERE oid = ?", keyword, task.OID)
		if err == nil {
			err = syncReleaseExcludedOrder(ctx, task.OID)
		}
		if err != nil {
			syncLogOrderFailure(task.OID, "order_sync", fmt.Sprintf("保存同步排除结果失败: %v", err))
			syncPushUnchangedLoopPayload(task, hasOld, oldPayload)
		} else {
			SyncLog.With("task_type", "order_sync").Infof("%s 已停止自动同步，响应命中排除关键词: %s", task.OID, keyword)
		}
		return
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

	// 核心字段全部为空时，极大概率是 HTML、人机验证、非标准 JSON 或上游异常。
	// 不覆盖旧数据，保持当前传送带位置，等待下一轮。
	if strings.TrimSpace(statusText) == "" && strings.TrimSpace(remarks) == "" && strings.TrimSpace(process) == "" {
		syncLogOrderFailure(task.OID, "order_sync", fmt.Sprintf(
			"上游未返回有效状态，疑似人机验证或接口异常，响应片段: %s", syncTruncateForLog(respStr, 200)))
		syncPushUnchangedLoopPayload(task, hasOld, oldPayload)
		return
	}

	// 智能合并 Remarks 与 Process。
	cleanRemarks := strings.TrimSpace(remarks)
	cleanProcess := strings.TrimSpace(process)
	if cleanRemarks == "" && cleanProcess != "" {
		remarks = cleanProcess
	} else if cleanRemarks != "" && cleanProcess != "" && cleanRemarks != cleanProcess {
		remarks = cleanProcess + " " + cleanRemarks
	}

	// 安全校验：匹配过滤。更新字段逻辑不变。
	if task.Yid != "" {
		if respYid != "" && respYid != task.Yid {
			syncLogOrderFailure(task.OID, "order_sync", fmt.Sprintf(
				"上游返回的订单号不匹配，已丢弃防止串单，本地:%s 上游:%s", task.Yid, respYid))
			syncPushUnchangedLoopPayload(task, hasOld, oldPayload)
			return
		}
	} else {
		if respKcname != "" && respKcname != task.Kcname {
			syncLogOrderFailure(task.OID, "order_sync", fmt.Sprintf(
				"上游返回的课程名不匹配，已丢弃防止串单，本地:%s 上游:%s", task.Kcname, respKcname))
			syncPushUnchangedLoopPayload(task, hasOld, oldPayload)
			return
		}
	}

	isChanged := false
	isLog := false

	oldYid := ""
	oldStatus := task.Status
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

	// 复制 task，避免修改当前处理中对象导致并发引用问题。
	nextTask := *task
	nextTask.Yid = finalYid
	nextTask.Status = statusText
	if nextTask.Status == "" {
		nextTask.Status = oldStatus
	}

	pushSyncDBPayload(&OrderSyncPayload{
		OID:        task.OID,
		UID:        fmt.Sprintf("%d", task.UID),
		Yid:        finalYid,
		Status:     statusText,
		Remarks:    remarks,
		Process:    process,
		ExamStart:  ksks,
		ExamEnd:    ksjs,
		CreatedAt:  time.Now().Format("2006-01-02 15:04:05"),
		IsChanged:  isChanged,
		IsLog:      isLog,
		Requeue:    true,
		Task:       &nextTask,
		OldStatus:  oldStatus,
		OldRemarks: oldRemarks,
	})
}

// -------------------- 状态分组与冷却 --------------------

var syncActiveStatusKeywords = []string{
	"待处理", "上号中", "待上号", "已提取", "已提交", "登录中", "补刷中", "进行中",
}

var syncExamStatusKeywords = []string{
	"考试中", "待考试", "平时分", "等待下周", "平时分中", "已暂停",
}

func orderSyncIsFinalStatus(status string) bool {
	return orderSyncHasFinalStatusKeyword(status)
}

func syncOrderStatusGroup(status string) string {
	status = strings.TrimSpace(status)
	if status == "" {
		return "other"
	}
	for _, kw := range syncExamStatusKeywords {
		if strings.Contains(status, kw) {
			return "exam"
		}
	}
	for _, kw := range syncActiveStatusKeywords {
		if strings.Contains(status, kw) {
			return "active"
		}
	}
	return "other"
}

func syncPushUnchangedLoopPayload(task *OrderSyncTask, hasOld bool, old *OrderSyncPayload) {
	if task == nil || task.OID == "" {
		return
	}

	yid, status, remarks, process, examStart, examEnd := "", task.Status, "", "", "", ""

	if hasOld && old != nil {
		yid = old.Yid
		status = old.Status
		remarks = old.Remarks
		process = old.Process
		examStart = old.ExamStart
		examEnd = old.ExamEnd
	}

	nextTask := *task
	nextTask.Status = status
	pushSyncDBPayload(&OrderSyncPayload{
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
		Requeue:   true,
		Task:      &nextTask,
	})
}

// -------------------- DB 队列推送 --------------------

func pushSyncDBPayload(p *OrderSyncPayload) bool {
	if p == nil {
		return false
	}

	select {
	case syncDBChan <- p:
		return true
	case <-syncStopCh:
		return false
	}
}

// -------------------- 批量写聚合器 --------------------

func syncBatchWriter() {
	defer syncWg.Done()
	ticker := time.NewTicker(syncBatchInterval)
	defer ticker.Stop()

	for {
		select {
		case <-syncStopCh:
			return

		case payload, ok := <-syncDBChan:
			if !ok {
				return
			}
			syncBatchBuf = append(syncBatchBuf, payload)
			if len(syncBatchBuf) >= syncBatchSize {
				syncFlushBatch()
			}

		case <-ticker.C:
			if len(syncBatchBuf) > 0 {
				syncFlushBatch()
			}
		}
	}
}

func syncDrainDBChan() {
	for {
		select {
		case p := <-syncDBChan:
			if p != nil {
				syncBatchBuf = append(syncBatchBuf, p)
			}
		default:
			return
		}
	}
}

func syncFlushBatch() {
	if len(syncBatchBuf) == 0 {
		return
	}

	buf := syncBatchBuf
	syncBatchBuf = make([]*OrderSyncPayload, 0, syncBatchSize)

	orderUpdates := make([]*OrderSyncPayload, 0, len(buf))
	logInserts := make([]*OrderSyncPayload, 0, len(buf))
	for _, p := range buf {
		if p == nil || p.OID == "" {
			continue
		}

		if p.IsChanged {
			orderUpdates = append(orderUpdates, p)
		}
		if p.IsLog {
			logInserts = append(logInserts, p)
		}
	}

	orderOK := true
	if len(orderUpdates) > 0 {
		orderOK = syncBatchUpdateOrders(orderUpdates)
	}
	if !orderOK {
		// DB 更新失败时不要推 SSE；重新回到传送带，避免任务丢失。
		for _, p := range orderUpdates {
			syncLogOrderFailure(p.OID, "order_sync", "写入数据库失败，已退回队列重试")
		}
		for _, p := range buf {
			syncMoveProcessingBackToLoop(context.Background(), p.OID)
		}
		return
	}

	logsOK := true
	if len(logInserts) > 0 {
		logsOK = syncBatchInsertLogs(logInserts)
	}

	// SSE 推送已在 syncBatchInsertLogs 内部完成：只有日志成功写库并拿到自增 ID 后才写入 Redis Stream。
	for _, p := range buf {
		syncFinishLoopPayload(p)
	}

	syncLogOrderDetails(orderUpdates, "order_sync", logsOK)
}

// syncTruncateForLog 按字符（非字节）截断，避免把中文截成乱码半个字。
func syncTruncateForLog(s string, maxRunes int) string {
	s = syncDecodeEscapedUnicode(s)
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "...(截断)"
}

// syncDecodeEscapedUnicode 把日志里的 \uXXXX 转义还原成原字符。
// 上游返回的 JSON 体被原样截取时，中文会以 同步... 的形式落库，
// 排查日志时既看不出内容也搜不到关键词，所以落库前先还原成文本。
// 只处理转义本身，其他字符（含 \n \" \\）保持原样，避免破坏响应结构。
func syncDecodeEscapedUnicode(s string) string {
	if !strings.Contains(s, `\u`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		// 只认 \u + 4 位十六进制，其余一律原样输出。
		if s[i] != '\\' || i+5 >= len(s) || s[i+1] != 'u' {
			b.WriteByte(s[i])
			i++
			continue
		}
		v, err := strconv.ParseUint(s[i+2:i+6], 16, 32)
		if err != nil {
			b.WriteByte(s[i])
			i++
			continue
		}
		r := rune(v)
		i += 6
		// 代理对（emoji 等增补平面字符）由两个 \uXXXX 组成，需合并成一个码点。
		if r >= 0xD800 && r <= 0xDBFF && i+5 < len(s) && s[i] == '\\' && s[i+1] == 'u' {
			if lo, err := strconv.ParseUint(s[i+2:i+6], 16, 32); err == nil {
				if lo >= 0xDC00 && lo <= 0xDFFF {
					r = ((r - 0xD800) << 10) | (rune(lo) - 0xDC00) + 0x10000
					i += 6
				}
			}
		}
		if r >= 0xD800 && r <= 0xDFFF {
			// 落单的代理码点不是合法字符，替换掉而不是输出乱码。
			r = unicode.ReplacementChar
		}
		b.WriteRune(r)
	}
	return b.String()
}

// syncFormatLogValue 归一化日志里的字段值：空值显示为「无」，换行压平。
// 上游 remarks 常带换行，不压平会把一条订单日志拆成多行，破坏按行检索。
func syncFormatLogValue(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "无"
	}
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return s
}

// syncLogOrderSuccess 单订单更新成功日志：
//
//	2508301234 更新成功 待处理->上号中 无->正在登陆
func syncLogOrderSuccess(p *OrderSyncPayload, taskType string) {
	if p == nil || strings.TrimSpace(p.OID) == "" {
		return
	}
	if taskType == "" {
		taskType = "order_sync"
	}

	SyncLog.With("task_type", taskType).Infof(
		"%s 更新成功 %s->%s %s->%s",
		strings.TrimSpace(p.OID),
		syncFormatLogValue(p.OldStatus),
		syncFormatLogValue(p.Status),
		syncFormatLogValue(p.OldRemarks),
		syncFormatLogValue(p.Remarks),
	)
}

// syncLogOrderFailure 单订单更新失败日志：
//
//	2508301234 更新失败 上游请求失败: context deadline exceeded
func syncLogOrderFailure(oid string, taskType string, reason string) {
	oid = strings.TrimSpace(oid)
	if oid == "" {
		return
	}
	if taskType == "" {
		taskType = "order_sync"
	}

	SyncLog.With("task_type", taskType).Warnf("%s 更新失败 %s", oid, syncFormatLogValue(reason))
}

// syncLogOrderDetails 落库后逐条输出变更详情。
// 只记 IsChanged 的订单：未变更订单每轮轮询都会产生 payload，
// 全记会让日志量等于轮询频率而不是真实状态流转数。
func syncLogOrderDetails(items []*OrderSyncPayload, taskType string, logsOK bool) {
	for _, p := range items {
		if p == nil || !p.IsChanged {
			continue
		}
		syncLogOrderSuccess(p, taskType)
		if p.IsLog && !logsOK {
			syncLogOrderFailure(p.OID, taskType, "进度日志写库失败")
		}
	}
}

func syncPayloadToOldPayload(p *OrderSyncPayload) *OrderSyncPayload {
	if p == nil {
		return nil
	}
	return &OrderSyncPayload{
		OID:       p.OID,
		UID:       p.UID,
		Yid:       p.Yid,
		Status:    p.Status,
		Remarks:   p.Remarks,
		Process:   p.Process,
		ExamStart: p.ExamStart,
		ExamEnd:   p.ExamEnd,
	}
}

func syncFinishLoopPayload(p *OrderSyncPayload) {
	if p == nil || strings.TrimSpace(p.OID) == "" {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	oid := strings.TrimSpace(p.OID)
	if orderSyncIsFinalStatus(p.Status) || p.Status != p.OldStatus {
		stopped := false
		err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			var currentStatus string
			if err := tx.GetContext(ctx, &currentStatus, "SELECT COALESCE(status,'') FROM lc_study_order WHERE oid = ? FOR UPDATE", oid); err != nil {
				return err
			}
			p.Status = currentStatus
			if p.Task != nil {
				p.Task.Status = currentStatus
			}
			if !orderSyncIsFinalStatus(currentStatus) {
				return nil
			}
			// 锁住订单直到旧队列清理完成，补刷成功后的新队列才不会被旧响应删除。
			if err := syncRemoveOrderFromRedis(ctx, oid); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, "UPDATE lc_study_order SET sync_queued = 0 WHERE oid = ?", oid)
			stopped = err == nil
			return err
		})
		if err != nil {
			SyncLog.With("task_type", "order_sync").Warnf("核对订单状态并结束同步失败，订单:%s，错误:%v", oid, err)
			syncMoveProcessingBackToLoop(ctx, oid)
			return
		}
		if stopped {
			return
		}
	}

	syncSetCooldown(ctx, oid, p.Status)

	if p.Requeue && p.Task != nil {
		p.Task.FinishedRefresh = false
		old := syncPayloadToOldPayload(p)
		if err := syncRequeueProcessingItem(ctx, &OrderSyncRedisItem{Task: p.Task, Old: old}); err != nil {
			SyncLog.With("task_type", "order_sync").Errorf("订单重新回到 Redis 传送带失败，订单:%s，错误:%v", oid, err)
		}
		return
	}

	syncAckProcessing(ctx, oid)
}

func orderSyncBatchUpdateOrders(items []*OrderSyncPayload, taskType string) bool {
	if len(items) == 0 {
		return true
	}
	if taskType == "" {
		taskType = "order_sync"
	}

	const columns = "(oid, yid, status, remarks, process, examStartTime, examEndTime) VALUES "
	var valBuf bytes.Buffer
	args := make([]interface{}, 0, len(items)*7)

	for i, p := range items {
		if p == nil || strings.TrimSpace(p.OID) == "" {
			continue
		}
		if valBuf.Len() > 0 || i > 0 && len(args) > 0 {
			valBuf.WriteString(", ")
		}
		valBuf.WriteString("(?, ?, ?, ?, ?, ?, ?)")
		args = append(args,
			p.OID,
			p.Yid,
			p.Status,
			p.Remarks,
			p.Process,
			p.ExamStart,
			p.ExamEnd,
		)
	}
	if len(args) == 0 {
		return true
	}

	statusUpdate := "VALUES(status)"
	if taskType == "order_sync" {
		var guard strings.Builder
		guard.WriteString("CASE")
		for _, p := range items {
			if p == nil || strings.TrimSpace(p.OID) == "" {
				continue
			}
			guard.WriteString(" WHEN oid = ? AND COALESCE(status,'') = ? THEN VALUES(status)")
			args = append(args, p.OID, p.OldStatus)
		}
		guard.WriteString(" ELSE status END")
		statusUpdate = guard.String()
	}

	onDup := " ON DUPLICATE KEY UPDATE " +
		"yid=VALUES(yid), status=" + statusUpdate + ", remarks=VALUES(remarks), " +
		"process=VALUES(process), examStartTime=VALUES(examStartTime), " +
		"examEndTime=VALUES(examEndTime)"

	query := "INSERT INTO lc_study_order " + columns + valBuf.String() + onDup

	_, err := db.Exec(query, args...)
	if err != nil {
		SyncLog.With("task_type", taskType).Errorf("批量更新订单失败: %v", err)
		return false
	}
	return true
}

func syncBatchUpdateOrders(items []*OrderSyncPayload) bool {
	return orderSyncBatchUpdateOrders(items, "order_sync")
}

func orderSyncBatchInsertLogs(items []*OrderSyncPayload, taskType string) bool {
	if len(items) == 0 {
		return true
	}
	if taskType == "" {
		taskType = "order_sync"
	}

	const columns = "(oid, uid, remarks, created_at) VALUES "
	var valBuf bytes.Buffer
	args := make([]interface{}, 0, len(items)*4)
	createdAtFallback := time.Now().Format("2006-01-02 15:04:05")
	validItems := make([]*OrderSyncPayload, 0, len(items))

	for _, p := range items {
		if p == nil || strings.TrimSpace(p.OID) == "" {
			continue
		}
		createdAt := strings.TrimSpace(p.CreatedAt)
		if createdAt == "" {
			createdAt = createdAtFallback
			p.CreatedAt = createdAt
		}
		if valBuf.Len() > 0 {
			valBuf.WriteString(", ")
		}
		valBuf.WriteString("(?, ?, ?, ?)")
		args = append(args, p.OID, p.UID, p.Remarks, createdAt)
		validItems = append(validItems, p)
	}
	if len(validItems) == 0 {
		return true
	}

	query := "INSERT INTO lc_study_order_logs " + columns + valBuf.String()

	res, err := db.Exec(query, args...)
	if err != nil {
		SyncLog.With("task_type", taskType).Errorf("批量写入日志失败: %v", err)
		return false
	}
	firstID, _ := res.LastInsertId()
	for i, p := range validItems {
		logID := int64(0)
		if firstID > 0 {
			logID = firstID + int64(i)
		}
		PublishOrderLogToSSE(OrderLogRow{
			ID:       logID,
			OID:      p.OID,
			UID:      p.UID,
			Remarks:  p.Remarks,
			CreateAt: p.CreatedAt,
		})
	}
	return true
}

func syncBatchInsertLogs(items []*OrderSyncPayload) bool {
	return orderSyncBatchInsertLogs(items, "order_sync")
}
