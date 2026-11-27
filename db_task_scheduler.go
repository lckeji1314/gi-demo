package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robfig/cron/v3"
)

type DBTaskRunner func(taskID int64)

// schedulerCronExpr returns an expression accepted by cron.WithSeconds().
// The UI currently emits six fields, but keep five-field records working by
// treating the omitted seconds field as zero.
func schedulerCronExpr(expr string) (string, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return "", fmt.Errorf("cron expression is empty")
	}
	if strings.HasPrefix(expr, "@") {
		if _, err := parseCronExpr(expr); err != nil {
			return "", err
		}
		return expr, nil
	}
	fields := strings.Fields(expr)
	switch len(fields) {
	case 5:
		// Validate the original standard expression before adapting it.
		if _, err := parseCronExpr(expr); err != nil {
			return "", err
		}
		return "0 " + expr, nil
	case 6:
		if _, err := parseCronExpr(expr); err != nil {
			return "", err
		}
		return expr, nil
	default:
		return "", fmt.Errorf("invalid cron expression %q: got %d fields, want 5 or 6", expr, len(fields))
	}
}

// DBTaskScheduler 统一处理 lc_study_sync_task 中 task_key + cron_expression 的热更新调度。
// 平台同步、清理、质押、退款等任务都可以逐步迁移到这里，避免每个文件重复写 watcher/cron/防重入/启停逻辑。
type DBTaskScheduler struct {
	TaskKey       string
	LogTaskType   string
	Name          string
	CheckInterval time.Duration
	Run           DBTaskRunner

	cron     *cron.Cron
	cronID   cron.EntryID
	cronExpr string
	cronMu   sync.Mutex
	stopCh   chan struct{}
	stopOnce sync.Once
	runLock  sync.Mutex
	enabled  atomic.Bool
	taskID   atomic.Int64
	started  atomic.Bool
	stopped  atomic.Bool
}

func NewDBTaskScheduler(taskKey, name string, checkInterval time.Duration, run DBTaskRunner) *DBTaskScheduler {
	if checkInterval <= 0 {
		checkInterval = time.Second
	}
	return &DBTaskScheduler{
		TaskKey:       taskKey,
		LogTaskType:   taskKey,
		Name:          name,
		CheckInterval: checkInterval,
		Run:           run,
		// The admin UI exposes six-field expressions (including seconds), while
		// some existing records still use the standard five-field form.  The
		// shared scheduler accepts both by normalizing five-field expressions
		// before registration (see schedulerCronExpr).
		cron:   cron.New(cron.WithSeconds()),
		stopCh: make(chan struct{}),
	}
}

func (s *DBTaskScheduler) Start() {
	if s == nil || s.stopped.Load() || s.started.Swap(true) {
		return
	}
	go s.watch()
}

func (s *DBTaskScheduler) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		s.stopped.Store(true)
		s.enabled.Store(false)
		close(s.stopCh)
		s.cronMu.Lock()
		if s.cron != nil {
			s.cron.Stop()
		}
		s.cronMu.Unlock()
	})
}

func (s *DBTaskScheduler) TaskID() int64 {
	if s == nil {
		return 0
	}
	return s.taskID.Load()
}

func (s *DBTaskScheduler) Enabled() bool {
	return s != nil && s.enabled.Load()
}

func (s *DBTaskScheduler) watch() {
	ticker := time.NewTicker(s.CheckInterval)
	defer ticker.Stop()
	s.check()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.check()
		}
	}
}

func (s *DBTaskScheduler) check() {
	if s == nil || s.stopped.Load() || s.TaskKey == "" || s.Run == nil {
		return
	}
	var task struct {
		ID             int64  `db:"id"`
		IsEnabled      bool   `db:"is_enabled"`
		CronExpression string `db:"cron_expression"`
	}
	if err := db.Get(&task, "SELECT id, is_enabled, cron_expression FROM lc_study_sync_task WHERE interface_id = 0 AND task_key = ? LIMIT 1", s.TaskKey); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.enabled.Store(false)
			s.removeCron()
			SyncLog.With("task_type", s.LogTaskType).Warnf("%s 未找到任务配置，调度已暂停", s.Name)
		} else {
			SyncLog.With("task_type", s.LogTaskType).Errorf("%s 读取任务配置失败，保留当前调度: %v", s.Name, err)
		}
		return
	}
	s.taskID.Store(task.ID)
	s.enabled.Store(task.IsEnabled)

	if !task.IsEnabled || task.CronExpression == "" {
		s.removeCron()
		return
	}
	cronExpr, err := schedulerCronExpr(task.CronExpression)
	if err != nil {
		SyncLog.With("task_type", s.LogTaskType).Errorf("%s Cron 表达式解析失败: %s, 错误: %v", s.Name, task.CronExpression, err)
		s.enabled.Store(false)
		s.removeCron()
		return
	}

	s.cronMu.Lock()
	if s.stopped.Load() {
		s.cronMu.Unlock()
		return
	}
	needUpdate := s.cronExpr != cronExpr || s.cronID == 0
	if !needUpdate {
		s.cronMu.Unlock()
		return
	}
	if s.cronID > 0 {
		s.cron.Remove(s.cronID)
		s.cronID = 0
	}
	entryID, err := s.cron.AddFunc(cronExpr, s.runSafely)
	if err != nil {
		s.cronMu.Unlock()
		SyncLog.With("task_type", s.LogTaskType).Errorf("%s Cron 任务注册失败: %s, 错误: %v", s.Name, cronExpr, err)
		return
	}
	s.cronID = entryID
	s.cronExpr = cronExpr
	s.cron.Start()
	s.cronMu.Unlock()
	SyncLog.With("task_type", s.LogTaskType).Infof("%s 调度器已注册，Cron: %s，启用: %v", s.Name, cronExpr, task.IsEnabled)
}

func (s *DBTaskScheduler) removeCron() {
	s.cronMu.Lock()
	if s.cronID > 0 {
		s.cron.Remove(s.cronID)
		s.cronID = 0
	}
	s.cronExpr = ""
	s.cronMu.Unlock()
}

func (s *DBTaskScheduler) runSafely() {
	if s == nil || s.stopped.Load() || !s.enabled.Load() || s.Run == nil {
		return
	}
	if !s.runLock.TryLock() {
		return
	}
	defer s.runLock.Unlock()
	taskID := s.taskID.Load()
	defer func() {
		if recovered := recover(); recovered != nil {
			SyncLog.With("task_type", s.LogTaskType).Errorf("%s 调度器 panic: %v", s.Name, recovered)
		}
		s.markRun(taskID)
	}()
	s.Run(taskID)
}

func (s *DBTaskScheduler) markRun(taskID int64) {
	if taskID <= 0 {
		return
	}
	if _, err := db.Exec("UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", taskID); err != nil {
		SyncLog.With("task_type", s.LogTaskType).Errorf("%s 更新执行时间失败: %v", s.Name, err)
	}
}
