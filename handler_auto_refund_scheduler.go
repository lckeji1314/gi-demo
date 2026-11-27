package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// ================================
// 自动退款调度器
// ================================

var autoRefundScheduler *DBTaskScheduler

// StartAutoRefundScheduler 启动自动退款调度器
func StartAutoRefundScheduler() {
	autoRefundScheduler = NewDBTaskScheduler("order_refund", "自动退款", time.Second, autoRefundRun)
	autoRefundScheduler.LogTaskType = "auto_refund"
	autoRefundScheduler.Start()
}

// autoRefundRun 执行退款任务
func autoRefundRun(taskID int64) {
	// 记录调度器实际触发时间，即使当前没有符合条件的订单；否则页面会
	// 一直显示 1970-01-01，无法区分“未执行”和“执行但无待退款订单”。
	if taskID > 0 {
		if _, err := db.Exec("UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?", taskID); err != nil {
			SyncLog.With("task_type", "auto_refund").Warnf("更新自动退款 last_run_time 失败: %v", err)
		}
	}

	// 查询待退款订单
	var orders []struct {
		OID string `db:"oid"`
	}
	err := db.Select(&orders, "SELECT oid FROM lc_study_order WHERE status = '已退款' AND dockstatus = '1' ORDER BY addtime ASC LIMIT 100")
	if err != nil {
		SyncLog.With("task_type", "auto_refund").Errorf("查询待退款订单失败: %v", err)
		return
	}

	if len(orders) == 0 {
		return
	}

	successCount := 0
	for _, order := range orders {
		if autoRefundOne(order.OID) {
			successCount++
		}
	}

	// 只在有成功退款时记录日志
	if successCount > 0 {
		SyncLog.With("task_type", "auto_refund").Infof("退款完成：成功%d/%d个", successCount, len(orders))
	}
}

// autoRefundOne 处理单个订单退款
func autoRefundOne(oid string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var uid int64
	var costStr string
	var costDec decimal.Decimal
	var newMoney decimal.Decimal
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var order struct {
			UID  int64  `db:"uid"`
			Cost string `db:"cost"`
		}
		if err := tx.GetContext(ctx, &order, "SELECT uid, cost FROM lc_study_order WHERE oid = ? AND status = '已退款' AND dockstatus = '1' FOR UPDATE", oid); err != nil {
			return err
		}
		uid = order.UID
		costStr = order.Cost
		var err error
		costDec, err = decimal.NewFromString(costStr)
		if err != nil || costDec.LessThanOrEqual(decimal.Zero) {
			return fmt.Errorf("invalid refund amount")
		}

		claim, err := tx.ExecContext(ctx, "UPDATE lc_study_order SET dockstatus = '4' WHERE oid = ? AND status = '已退款' AND dockstatus = '1'", oid)
		if err != nil {
			return err
		}
		if affected, _ := claim.RowsAffected(); affected != 1 {
			return fmt.Errorf("refund already claimed")
		}

		result, e := tx.Exec("UPDATE lc_study_user SET money = money + ? WHERE uid = ?", costStr, uid)
		if e != nil {
			return e
		}
		affected, _ := result.RowsAffected()
		if affected == 0 {
			return fmt.Errorf("user not found")
		}

		var moneyStr string
		if err := tx.Get(&moneyStr, "SELECT money FROM lc_study_user WHERE uid = ?", uid); err != nil {
			return err
		}
		newMoney, e = decimal.NewFromString(moneyStr)
		if e != nil {
			return e
		}

		logContent := fmt.Sprintf("自动退款：订单ID: %s，退款金额: %s", oid, costStr)
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO lc_study_logs (title, content, operation_time, consume_amount, remaining_amount, uid) VALUES (?, ?, NOW(), ?, ?, ?)",
			"订单退款", logContent, FormatPrice(costDec, ctx), FormatPrice(newMoney, ctx), uid); err != nil {
			return err
		}
		return nil
	})

	if err != nil {
		SyncLog.With("task_type", "auto_refund").Errorf("订单 %s 自动退款未完成: %v", oid, err)
		return false
	}

	// 异步推送退款到账通知
	PushRefundFull(uid, oid, costStr, "退回余额")

	return true
}

// StopAutoRefundScheduler 停止调度器
func StopAutoRefundScheduler() {
	if autoRefundScheduler != nil {
		autoRefundScheduler.Stop()
	}
}
