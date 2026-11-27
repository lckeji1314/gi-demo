package main

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/robfig/cron/v3"
	"github.com/shopspring/decimal"
)

// Keep the legacy task key so existing deployments retain their saved cron configuration.
const pledgeAutoExtensionWindow = 24 * time.Hour

var (
	pledgeExpireTaskID          int64
	pledgeExpireEnabled         atomic.Bool
	pledgeExpireCron            *cron.Cron
	pledgeExpireCronID          cron.EntryID
	pledgeExpireCurrentCronExpr string
	pledgeExpireCronMu          sync.Mutex
	pledgeExpireStopCh          chan struct{}
	pledgeExpireLock            sync.Mutex
)

// StartPledgeExpireScheduler starts the automatic eligibility recheck scheduler.
func StartPledgeExpireScheduler() {
	pledgeExpireCron = cron.New(cron.WithSeconds())
	pledgeExpireStopCh = make(chan struct{})
	go pledgeExpireWatcher()
}

func pledgeExpireWatcher() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-pledgeExpireStopCh:
			return
		case <-ticker.C:
			pledgeExpireCheck()
		}
	}
}

func pledgeExpireCheck() {
	var task struct {
		ID             int64  `db:"id"`
		IsEnabled      bool   `db:"is_enabled"`
		CronExpression string `db:"cron_expression"`
	}
	_ = db.Get(&task, "SELECT id, is_enabled, cron_expression FROM lc_study_sync_task WHERE task_key = 'pledge_expire_return' LIMIT 1")

	pledgeExpireTaskID = task.ID
	pledgeExpireEnabled.Store(task.IsEnabled)

	if !task.IsEnabled || task.CronExpression == "" {
		pledgeExpireCronMu.Lock()
		if pledgeExpireCronID > 0 {
			pledgeExpireCron.Remove(pledgeExpireCronID)
			pledgeExpireCronID = 0
		}
		pledgeExpireCurrentCronExpr = ""
		pledgeExpireCronMu.Unlock()
		return
	}

	cronExpr, err := schedulerCronExpr(task.CronExpression)
	if err != nil {
		SyncLog.With("task_type", "pledge_expiry_check").Errorf("密价到期检查 Cron 表达式解析失败: %s, 错误: %v", task.CronExpression, err)
		return
	}

	pledgeExpireCronMu.Lock()
	defer pledgeExpireCronMu.Unlock()
	if pledgeExpireCurrentCronExpr == cronExpr && pledgeExpireCronID > 0 {
		return
	}
	if pledgeExpireCronID > 0 {
		pledgeExpireCron.Remove(pledgeExpireCronID)
		pledgeExpireCronID = 0
	}
	entryID, err := pledgeExpireCron.AddFunc(cronExpr, pledgeExpireRun)
	if err != nil {
		SyncLog.With("task_type", "pledge_expiry_check").Errorf("密价到期检查 Cron 注册失败: %s, 错误: %v", cronExpr, err)
		return
	}
	pledgeExpireCronID = entryID
	pledgeExpireCurrentCronExpr = cronExpr
	pledgeExpireCron.Start()
}

func pledgeExpireRun() {
	if !pledgeExpireEnabled.Load() || !pledgeExpireLock.TryLock() {
		return
	}
	defer pledgeExpireLock.Unlock()
	defer func() {
		if recovered := recover(); recovered != nil {
			SyncLog.With("task_type", "pledge_expiry_check").Errorf("密价到期检查发生 Panic: %v", recovered)
		}
	}()

	// 记录实际触发，查询失败或上下文超时也不应表现为从未执行。
	if pledgeExpireTaskID > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := db.ExecContext(ctx, "UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", pledgeExpireTaskID)
		cancel()
		if err != nil {
			SyncLog.With("task_type", "pledge_expiry_check").Warnf("更新密价到期检查 last_run_time 失败: %v", err)
		}
	}
	processPledgeExpiryCheck()
}

type pledgeExpiryCandidate struct {
	UID        int64     `db:"uid"`
	ConfigID   int64     `db:"config_id"`
	ExpireTime time.Time `db:"expire_time"`
	RulesJSON  string    `db:"rules"`
}

func choosePledgeAutoExtensionDays(rules []PledgeRule, eligible func(PledgeRule) bool) int {
	bestDays := 0
	for _, rule := range rules {
		if rule.GrantDays > bestDays && eligible(rule) {
			bestDays = rule.GrantDays
		}
	}
	return bestDays
}

func processPledgeExpiryCheck() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	now := time.Now()
	deadline := now.Add(pledgeAutoExtensionWindow)
	var candidates []pledgeExpiryCandidate
	err := db.SelectContext(ctx, &candidates, `
		SELECT po.uid, po.config_id, MIN(po.expire_time) AS expire_time,
		       COALESCE(pc.rules, '[]') AS rules
		FROM lc_study_pledge_order po
		INNER JOIN lc_study_pledge_config pc ON po.config_id = pc.id AND pc.status = 1
		WHERE po.is_manual = 0
		  AND po.config_id != 0
		  AND po.expire_time > ?
		  AND po.expire_time <= ?
		GROUP BY po.uid, po.config_id, pc.rules
	`, now, deadline)
	if err != nil {
		SyncLog.With("task_type", "pledge_expiry_check").Errorf("查询待复核密价失败: %v", err)
		return
	}

	extendedCount := 0
	terminatedCount := 0
	for _, candidate := range candidates {
		var rules []PledgeRule
		if err := json.Unmarshal([]byte(candidate.RulesJSON), &rules); err != nil || len(rules) == 0 {
			if terminatePledgeEntitlement(ctx, candidate) {
				terminatedCount++
			}
			continue
		}

		if err := requireUserPledgeLevel(ctx, candidate.UID); err != nil {
			if terminatePledgeEntitlement(ctx, candidate) {
				terminatedCount++
			}
			continue
		}
		extensionDays := choosePledgeAutoExtensionDays(rules, func(rule PledgeRule) bool {
			return checkPledgeRuleEligible(ctx, candidate.UID, rule)
		})
		if extensionDays <= 0 {
			if terminatePledgeEntitlement(ctx, candidate) {
				terminatedCount++
			}
			continue
		}

		newExpireTime, extended, err := extendPledgeEntitlement(ctx, candidate, extensionDays, deadline)
		if err != nil {
			SyncLog.With("task_type", "pledge_expiry_check").Errorf(
				"[UID:%d][ConfigID:%d] 自动延期失败: %v", candidate.UID, candidate.ConfigID, err)
			continue
		}
		if !extended {
			continue
		}

		InvalidateUserPledgeCache(candidate.UID)
		extendedCount++
		logPledgeAutoExtension(candidate.UID, candidate.ConfigID, extensionDays, newExpireTime)
	}

	deletedRows, terminatedUsers, cleanupErr := cleanupExpiredAutomaticPledges(ctx, now)
	if cleanupErr != nil {
		SyncLog.With("task_type", "pledge_expiry_check").Errorf("清理已终止密价失败: %v", cleanupErr)
	}

	SyncLog.With("task_type", "pledge_expiry_check").Infof(
		"密价到期检查完成：待复核%d组，自动延期%d组，立即终止%d组，清理用户%d个过期订单%d条",
		len(candidates), extendedCount, terminatedCount, terminatedUsers, deletedRows)
}

func terminatePledgeEntitlement(ctx context.Context, candidate pledgeExpiryCandidate) bool {
	var deleted bool
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		result, err := tx.ExecContext(ctx, `
			DELETE FROM lc_study_pledge_order
			WHERE uid = ? AND config_id = ? AND is_manual = 0 AND expire_time > NOW()
		`, candidate.UID, candidate.ConfigID)
		if err != nil {
			return err
		}
		rows, _ := result.RowsAffected()
		deleted = rows > 0
		return nil
	})
	if err != nil {
		SyncLog.With("task_type", "pledge_expiry_check").Errorf(
			"[UID:%d][ConfigID:%d] 终止密价失败: %v", candidate.UID, candidate.ConfigID, err)
		return false
	}
	if deleted {
		InvalidateUserPledgeCache(candidate.UID)
		logPledgeAutoTermination(candidate.UID, candidate.ConfigID)
	}
	return deleted
}

func extendPledgeEntitlement(
	ctx context.Context,
	candidate pledgeExpiryCandidate,
	extensionDays int,
	deadline time.Time,
) (time.Time, bool, error) {
	var newExpireTime time.Time
	extended := false
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		type lockedOrder struct {
			ExpireTime time.Time `db:"expire_time"`
		}
		var orders []lockedOrder
		now := time.Now()
		if err := tx.SelectContext(ctx, &orders, `
			SELECT po.expire_time
			FROM lc_study_pledge_order po
			INNER JOIN lc_study_pledge_config pc ON po.config_id = pc.id AND pc.status = 1
			WHERE po.uid = ? AND po.config_id = ? AND po.is_manual = 0 AND po.expire_time > ?
			FOR UPDATE
		`, candidate.UID, candidate.ConfigID, now); err != nil {
			return err
		}
		if len(orders) == 0 {
			return nil
		}

		minExpire := orders[0].ExpireTime
		maxExpire := orders[0].ExpireTime
		for _, order := range orders[1:] {
			if order.ExpireTime.Before(minExpire) {
				minExpire = order.ExpireTime
			}
			if order.ExpireTime.After(maxExpire) {
				maxExpire = order.ExpireTime
			}
		}
		// Another application instance may already have extended this entitlement.
		if minExpire.After(deadline) {
			return nil
		}

		newExpireTime = minExpire.AddDate(0, 0, extensionDays)
		if maxExpire.After(newExpireTime) {
			newExpireTime = maxExpire
		}
		_, err := tx.ExecContext(ctx, `
			UPDATE lc_study_pledge_order
			SET expire_time = ?
			WHERE uid = ? AND config_id = ? AND is_manual = 0 AND expire_time > ?
		`, newExpireTime, candidate.UID, candidate.ConfigID, now)
		if err != nil {
			return err
		}
		extended = true
		return nil
	})
	return newExpireTime, extended, err
}

func cleanupExpiredAutomaticPledges(ctx context.Context, now time.Time) (int64, int, error) {
	var uids []int64
	if err := db.SelectContext(ctx, &uids, `
		SELECT DISTINCT uid
		FROM lc_study_pledge_order
		WHERE is_manual = 0 AND expire_time <= ?
	`, now); err != nil {
		return 0, 0, err
	}
	if len(uids) == 0 {
		return 0, 0, nil
	}
	result, err := db.ExecContext(ctx, `
		DELETE FROM lc_study_pledge_order
		WHERE is_manual = 0 AND expire_time <= ?
	`, now)
	if err != nil {
		return 0, 0, err
	}
	rows, _ := result.RowsAffected()
	invalidatePledgeUserCaches(uids)
	return rows, len(uids), nil
}

func logPledgeAutoExtension(uid, configID int64, extensionDays int, expireTime time.Time) {
	var money string
	moneyDec := decimal.Zero
	if err := db.Get(&money, "SELECT COALESCE(money, '0') FROM lc_study_user WHERE uid = ?", uid); err == nil {
		moneyDec, _ = decimal.NewFromString(money)
	}
	content := fmt.Sprintf("密价配置[%d]自动复核通过，延期%d天，新到期时间：%s",
		configID, extensionDays, expireTime.Format("2006-01-02 15:04:05"))
	_ = insertLog("密价自动延期", content, decimal.Zero, moneyDec, uid)
}

func logPledgeAutoTermination(uid, configID int64) {
	var money string
	moneyDec := decimal.Zero
	if err := db.Get(&money, "SELECT COALESCE(money, '0') FROM lc_study_user WHERE uid = ?", uid); err == nil {
		moneyDec, _ = decimal.NewFromString(money)
	}
	content := fmt.Sprintf("密价配置[%d]到期前复核未通过，已终止密价权益", configID)
	_ = insertLog("密价自动终止", content, decimal.Zero, moneyDec, uid)
}

func StopPledgeExpireScheduler() {
	if pledgeExpireStopCh != nil {
		close(pledgeExpireStopCh)
	}
	pledgeExpireCronMu.Lock()
	if pledgeExpireCron != nil {
		pledgeExpireCron.Stop()
	}
	pledgeExpireCronMu.Unlock()
}
