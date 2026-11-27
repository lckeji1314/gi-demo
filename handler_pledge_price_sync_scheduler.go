package main

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/robfig/cron/v3"
	"github.com/shopspring/decimal"
)

// ================================
// 质押价格同步调度器
// ================================

var (
	pledgePriceSyncTaskID          int64         // 任务ID
	pledgePriceSyncEnabled         atomic.Bool   // 是否启用
	pledgePriceSyncCron            *cron.Cron    // Cron 实例
	pledgePriceSyncCronID          cron.EntryID  // Cron 任务ID
	pledgePriceSyncCurrentCronExpr string        // 当前已注册的 Cron 表达式
	pledgePriceSyncCronMu          sync.Mutex    // 保护 Cron 替换
	pledgePriceSyncStopCh          chan struct{} // 停止信号
	pledgePriceSyncLock            sync.Mutex    // 防重入锁
)

// StartPledgePriceSyncScheduler 启动质押价格同步调度器
func StartPledgePriceSyncScheduler() {
	pledgePriceSyncCron = cron.New(cron.WithSeconds())
	pledgePriceSyncStopCh = make(chan struct{})
	go pledgePriceSyncWatcher()
}

// pledgePriceSyncWatcher 配置热更新（每秒检查数据库）
func pledgePriceSyncWatcher() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-pledgePriceSyncStopCh:
			return
		case <-ticker.C:
			pledgePriceSyncCheck()
		}
	}
}

// pledgePriceSyncCheck 检查并更新配置
func pledgePriceSyncCheck() {
	var task struct {
		ID             int64  `db:"id"`
		IsEnabled      bool   `db:"is_enabled"`
		CronExpression string `db:"cron_expression"`
	}
	_ = db.Get(&task, "SELECT id, is_enabled, cron_expression FROM lc_study_sync_task WHERE task_key = 'pledge_price_sync' LIMIT 1")

	pledgePriceSyncTaskID = task.ID

	// 更新启用状态
	if task.IsEnabled {
		pledgePriceSyncEnabled.Store(true)
	} else {
		pledgePriceSyncEnabled.Store(false)
	}

	// 未启用则移除任务
	if !task.IsEnabled || task.CronExpression == "" {
		pledgePriceSyncCronMu.Lock()
		if pledgePriceSyncCronID > 0 {
			pledgePriceSyncCron.Remove(pledgePriceSyncCronID)
			pledgePriceSyncCronID = 0
		}
		pledgePriceSyncCurrentCronExpr = ""
		pledgePriceSyncCronMu.Unlock()
		return
	}

	// 解析并更新 Cron 任务
	cronExpr, parseErr := schedulerCronExpr(task.CronExpression)
	if parseErr != nil {
		SyncLog.With("task_type", "pledge_price_sync").Errorf("质押价格同步 Cron 表达式解析失败: %s, 错误: %v", task.CronExpression, parseErr)
		return
	}

	pledgePriceSyncCronMu.Lock()
	needUpdate := pledgePriceSyncCurrentCronExpr != cronExpr || pledgePriceSyncCronID == 0
	pledgePriceSyncCronMu.Unlock()

	if needUpdate {
		pledgePriceSyncCronMu.Lock()
		if pledgePriceSyncCronID > 0 {
			pledgePriceSyncCron.Remove(pledgePriceSyncCronID)
			pledgePriceSyncCronID = 0
		}
		entryID, err := pledgePriceSyncCron.AddFunc(cronExpr, pledgePriceSyncRun)
		if err != nil {
			pledgePriceSyncCronMu.Unlock()
			SyncLog.With("task_type", "pledge_price_sync").Errorf("质押价格同步 Cron 注册失败: %s, 错误: %v", cronExpr, err)
			return
		}
		pledgePriceSyncCronID = entryID
		pledgePriceSyncCurrentCronExpr = cronExpr
		pledgePriceSyncCron.Start()
		pledgePriceSyncCronMu.Unlock()
	}
}

// pledgePriceSyncRun 执行质押价格同步任务
func pledgePriceSyncRun() {
	if !pledgePriceSyncEnabled.Load() {
		return
	}

	// 防重入（单次执行）
	if !pledgePriceSyncLock.TryLock() {
		return
	}
	defer pledgePriceSyncLock.Unlock()

	// Panic 兜底
	defer func() {
		if r := recover(); r != nil {
			SyncLog.With("task_type", "pledge_price_sync").Errorf("质押价格同步任务发生Panic: %v", r)
		}
	}()

	// 先记录实际触发，避免处理过程报错后看起来从未执行。
	if pledgePriceSyncTaskID > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := db.ExecContext(ctx, "UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", pledgePriceSyncTaskID)
		cancel()
		if err != nil {
			SyncLog.With("task_type", "pledge_price_sync").Warnf("更新质押同步 last_run_time 失败: %v", err)
		}
	}
	processPledgePriceSync()
}

// processPledgePriceSync 处理质押价格同步
func processPledgePriceSync() {
	// 1. 获取价格精度配置
	priceScale := 2
	priceScaleStr, _ := GetConfigFromDB("jg_price_scale")
	if priceScaleStr != "" {
		if ps, pErr := strconv.Atoi(priceScaleStr); pErr == nil && ps > 0 {
			priceScale = ps
		}
	}

	// 2. 查询所有未过期的质押订单及其对应的配置和商品价格
	type pledgeOrderItem struct {
		OrderID         int64  `db:"id"`
		UID             int64  `db:"uid"`
		CID             int64  `db:"cid"`
		ConfigID        int64  `db:"config_id"`
		CurrentPrice    string `db:"current_price"`
		DiscountFormula string `db:"discount_formula"`
		ClassPrice      string `db:"class_price"`
	}

	var pledgeOrders []pledgeOrderItem
	err := db.Select(&pledgeOrders, `
		SELECT 
			po.id,
			po.uid,
			po.cid,
			po.config_id,
			po.price as current_price,
			pc.discount_formula,
			c.price as class_price
		FROM lc_study_pledge_order po
		INNER JOIN lc_study_pledge_config pc ON po.config_id = pc.id AND pc.status = 1
		INNER JOIN lc_study_class c ON po.cid = c.cid AND c.status = 1
		WHERE po.expire_time > NOW() 
			AND po.config_id != 0
			AND pc.fenlei = c.fenlei
	`)
	if err != nil {
		SyncLog.With("task_type", "pledge_price_sync").Errorf("查询质押订单失败: %v", err)
		return
	}

	if len(pledgeOrders) == 0 {
		SyncLog.With("task_type", "pledge_price_sync").Infof("质押价格同步完成：无需要更新的订单")
		return
	}

	// 3. 逐个处理价格更新
	updatedCount := 0
	for _, order := range pledgeOrders {
		// 如果没有价格公式，跳过
		if order.DiscountFormula == "" {
			continue
		}

		// 计算新价格
		newPrice, calcErr := evaluateFormula(order.DiscountFormula, order.ClassPrice, priceScale)
		if calcErr != nil {
			SyncLog.With("task_type", "pledge_price_sync").Errorf(
				"[OrderID:%d] 价格公式计算失败: %v", order.OrderID, calcErr)
			continue
		}

		// 比对价格是否有变化
		currentPrice, _ := decimal.NewFromString(order.CurrentPrice)
		if newPrice.Equal(currentPrice) {
			continue
		}

		// 更新价格
		_, updateErr := db.Exec(
			"UPDATE lc_study_pledge_order SET price = ? WHERE id = ?",
			newPrice.StringFixed(int32(priceScale)), order.OrderID)
		if updateErr != nil {
			SyncLog.With("task_type", "pledge_price_sync").Errorf(
				"[OrderID:%d] 更新价格失败: %v", order.OrderID, updateErr)
			continue
		}

		// 清除用户质押缓存
		InvalidateUserPledgeCache(order.UID)
		updatedCount++
	}

	SyncLog.With("task_type", "pledge_price_sync").Infof(
		"质押价格同步完成：共检查%d条订单，更新%d条", len(pledgeOrders), updatedCount)

	// 4. 处理新上架商品的自动添加（仅添加用户尚未拥有的商品）
	processNewPledgeProducts(priceScale)
}

// processNewPledgeProducts 处理新上架商品的自动添加
func processNewPledgeProducts(priceScale int) {
	// 1. 查询所有未过期质押订单，按 config_id + fenlei 分组获取需要的分类信息
	type configFenlei struct {
		ConfigID int64  `db:"config_id"`
		Fenlei   int64  `db:"fenlei"`
		Formula  string `db:"discount_formula"`
	}

	var configFenleis []configFenlei
	err := db.Select(&configFenleis, `
		SELECT DISTINCT
			pc.id as config_id,
			pc.fenlei,
			pc.discount_formula
		FROM lc_study_pledge_order po
		INNER JOIN lc_study_pledge_config pc ON po.config_id = pc.id AND pc.status = 1
		WHERE po.expire_time > NOW() AND po.config_id != 0
	`)
	if err != nil {
		SyncLog.With("task_type", "pledge_price_sync").Errorf("查询质押配置分类失败: %v", err)
		return
	}

	if len(configFenleis) == 0 {
		return
	}

	totalAdded := 0

	// 2. 按每个 config_id + fenlei 分组处理
	for _, cf := range configFenleis {
		// 2.1 查询该分类下所有上架商品
		var classIDs []int64
		err := db.Select(&classIDs, `
			SELECT cid FROM lc_study_class 
			WHERE fenlei = ? AND status = 1
		`, cf.Fenlei)
		if err != nil || len(classIDs) == 0 {
			continue
		}

		// 2.2 查询有该配置质押且未过期的用户
		var uids []int64
		err = db.Select(&uids, `
			SELECT DISTINCT uid FROM lc_study_pledge_order 
			WHERE config_id = ? AND expire_time > NOW()
		`, cf.ConfigID)
		if err != nil || len(uids) == 0 {
			continue
		}

		// 2.3 查询用户已有的质押商品（避免重复添加）
		type existingPledge struct {
			UID int64 `db:"uid"`
			CID int64 `db:"cid"`
		}
		var existingPledges []existingPledge
		err = db.Select(&existingPledges, `
			SELECT uid, cid FROM lc_study_pledge_order 
			WHERE config_id = ? AND expire_time > NOW()
		`, cf.ConfigID)
		if err != nil {
			continue
		}

		// 构建已有质押的 map：uid -> set(cid)
		existingMap := make(map[int64]map[int64]bool)
		for _, ep := range existingPledges {
			if existingMap[ep.UID] == nil {
				existingMap[ep.UID] = make(map[int64]bool)
			}
			existingMap[ep.UID][ep.CID] = true
		}

		// 2.4 为每个用户处理新上架商品
		now := time.Now()
		startTime := now.Format("2006-01-02 15:04:05")
		createdAt := now.Format("2006-01-02 15:04:05")

		for _, uid := range uids {
			// 新商品继承用户当前配置的实际到期时间，不能按旧 days 列重新起算。
			var entitlement struct {
				ExpireTime time.Time `db:"expire_time"`
				Source     int       `db:"source"`
			}
			if err := db.Get(&entitlement, `
				SELECT MIN(expire_time) AS expire_time, MAX(is_manual) AS source FROM lc_study_pledge_order
				WHERE uid = ? AND config_id = ? AND expire_time > NOW()
			`, uid, cf.ConfigID); err != nil {
				continue
			}
			expireTime := entitlement.ExpireTime.Format("2006-01-02 15:04:05")
			userExisting := existingMap[uid]
			if userExisting == nil {
				userExisting = make(map[int64]bool)
			}

			// 遍历该分类下所有商品
			for _, cid := range classIDs {
				// 跳过用户已有的质押商品
				if userExisting[cid] {
					continue
				}

				// 获取商品价格
				var classPrice string
				err := db.Get(&classPrice, "SELECT price FROM lc_study_class WHERE cid = ?", cid)
				if err != nil {
					continue
				}

				// 计算质押价格
				var pledgePrice decimal.Decimal
				if cf.Formula == "" {
					// 没有公式，使用商品原价
					pledgePrice, _ = decimal.NewFromString(classPrice)
				} else {
					var calcErr error
					pledgePrice, calcErr = evaluateFormula(cf.Formula, classPrice, priceScale)
					if calcErr != nil {
						SyncLog.With("task_type", "pledge_price_sync").Errorf(
							"[UID:%d][CID:%d] 新商品价格公式计算失败: %v", uid, cid, calcErr)
						continue
					}
				}

				// 使用事务插入新质押订单
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
					// 检查是否已有（防止并发重复添加）
					var count int
					if err := tx.GetContext(ctx, &count, `
						SELECT COUNT(*) FROM lc_study_pledge_order po
						LEFT JOIN lc_study_pledge_config pc ON po.config_id = pc.id
						WHERE po.uid = ? AND po.cid = ? AND po.expire_time > NOW()
						  AND (po.config_id = 0 OR pc.status = 1)
					`, uid, cid); err != nil {
						return err
					}
					if count > 0 {
						return fmt.Errorf("订单已存在")
					}

					// 插入新质押订单
					_, insertErr := tx.ExecContext(ctx, `
						INSERT INTO lc_study_pledge_order (uid, cid, config_id, price, start_time, expire_time, is_manual, created_at)
						VALUES (?, ?, ?, ?, ?, ?, ?, ?)
					`, uid, cid, cf.ConfigID, pledgePrice.StringFixed(int32(priceScale)), startTime, expireTime, entitlement.Source, createdAt)
					return insertErr
				})
				cancel()

				if txErr == nil {
					InvalidateUserPledgeCache(uid)
					totalAdded++
				}
			}
		}
	}

	if totalAdded > 0 {
		SyncLog.With("task_type", "pledge_price_sync").Infof(
			"新商品自动添加质押完成：共添加%d条质押订单", totalAdded)
	}
}

// StopPledgePriceSyncScheduler 停止调度器
func StopPledgePriceSyncScheduler() {
	if pledgePriceSyncStopCh != nil {
		close(pledgePriceSyncStopCh)
	}
	pledgePriceSyncCronMu.Lock()
	if pledgePriceSyncCron != nil {
		pledgePriceSyncCron.Stop()
	}
	pledgePriceSyncCronMu.Unlock()
}
