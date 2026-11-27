package main

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
)

func killerRefundNetConsumption(remote *killerRemoteOrder) (decimal.Decimal, error) {
	if remote == nil || remote.Status != 4 || remote.RefundMoney == nil || remote.RefundMoney.IsNegative() {
		return decimal.Zero, fmt.Errorf("上游退款金额未确认")
	}
	actual := remote.RealFees
	if actual == nil {
		// 未录入即全退的订单可能没有实扣金额；部分退款不能据此推算成本。
		if remote.Fees.IsNegative() || !remote.Fees.Equal(*remote.RefundMoney) {
			return decimal.Zero, fmt.Errorf("上游实际费用未确认")
		}
		actual = &remote.Fees
	}
	if actual.IsNegative() || remote.RefundMoney.GreaterThan(*actual) {
		return decimal.Zero, fmt.Errorf("上游退款金额超过实际费用")
	}
	return actual.Sub(*remote.RefundMoney), nil
}

func killerRefundSaleCost(net decimal.Decimal, rate *string, config KillerSportsConfig) (decimal.Decimal, error) {
	if net.IsZero() {
		return decimal.Zero, nil
	}
	if config.PriceMultiplier <= 0 || math.IsNaN(config.PriceMultiplier) || math.IsInf(config.PriceMultiplier, 0) {
		return decimal.Zero, fmt.Errorf("杀手运动结算倍率无效")
	}
	cost := net.Mul(decimal.NewFromFloat(config.PriceMultiplier))
	if rate != nil {
		orderRate, err := decimal.NewFromString(strings.TrimSpace(*rate))
		if err != nil || !orderRate.GreaterThan(decimal.Zero) {
			return decimal.Zero, fmt.Errorf("订单费率无效")
		}
		if config.HighestLevel <= 0 || math.IsNaN(config.HighestLevel) || math.IsInf(config.HighestLevel, 0) {
			return decimal.Zero, fmt.Errorf("本站最高等级无效")
		}
		cost = cost.Mul(orderRate).Div(decimal.NewFromFloat(config.HighestLevel))
	}
	return cost, nil
}

// 未结算订单直接收到退款回执时，同时结算净消耗和预扣款差额。
func processKillerRefundInSync(ctx context.Context, row KillerStatusSyncRow, remote *killerRemoteOrder, remarks string) {
	logger := SyncLog.With("task_type", "killer_status_sync")
	netSource, err := killerRefundNetConsumption(remote)
	if err != nil {
		logger.Errorf("【本地ID=%d】跳过退款结算: %v", row.ID, err)
		return
	}
	var config KillerSportsConfig
	if netSource.GreaterThan(decimal.Zero) {
		value, err := GetConfigFromDB("sports_config_killer_sports")
		if err != nil || value == "" || json.Unmarshal([]byte(value), &config) != nil {
			logger.Errorf("【本地ID=%d】退款结算配置不可用", row.ID)
			return
		}
	}
	scale := int32(GetPriceScale(ctx))
	amountScale := scale
	var walletDelta, balance decimal.Decimal
	var pending bool
	finalRemarks := remarks
	err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var current KillerOrderRow
		if err := tx.GetContext(ctx, &current,
			"SELECT uid, user, run_type, yid, fees, status, addprice FROM lc_study_killer_order WHERE id = ? FOR UPDATE", row.ID); err != nil {
			return err
		}
		if current.Status != 1 || current.UID != row.UID || current.User != remote.User || current.RunType != remote.RunType || strings.TrimPrefix(current.Yid, "S2:") != remote.ID {
			return fmt.Errorf("订单状态或归属已变化，跳过退款结算")
		}
		prepaid, err := decimal.NewFromString(current.Fees)
		if err != nil || !prepaid.GreaterThan(decimal.Zero) {
			return fmt.Errorf("订单预扣金额无效")
		}
		// 历史预扣款不能随当前显示精度降低而丢失尾数。
		if precision := -prepaid.Exponent(); precision > amountScale {
			amountScale = precision
		}
		netCost, err := killerRefundSaleCost(netSource, current.Addprice, config)
		if err != nil {
			return err
		}
		// 先按入账精度舍入，再判断差额，避免补扣/退回 0 元被当作失败。
		netCost = netCost.Round(scale)
		walletDelta = prepaid.Sub(netCost)
		if !walletDelta.IsZero() {
			amount := walletDelta.Abs().StringFixed(amountScale)
			query := "UPDATE lc_study_user SET money = money + ? WHERE uid = ?"
			args := []interface{}{amount, current.UID}
			if walletDelta.IsNegative() {
				query = "UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?"
				args = append(args, amount)
			}
			result, err := tx.ExecContext(ctx, query, args...)
			if err != nil {
				return err
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if affected != 1 {
				if walletDelta.IsPositive() {
					return fmt.Errorf("退款账户不存在或入账失败")
				}
				pending = true
				finalRemarks = fmt.Sprintf("上游已退款，余额不足以补扣，还需要扣除%s元；净应收%s元，预扣%s元", amount, netCost.StringFixed(scale), current.Fees)
			}
			if err := tx.GetContext(ctx, &balance, "SELECT money FROM lc_study_user WHERE uid = ?", current.UID); err != nil {
				return err
			}
		}
		status := 4
		if pending {
			status = 3
		}
		// 对下级仍保持 real_fees - refund_money = 净消费，不能把净消费再减一次退款。
		paid := decimal.Max(prepaid, netCost).StringFixed(amountScale)
		refunded := decimal.Max(walletDelta, decimal.Zero).StringFixed(amountScale)
		result, err := tx.ExecContext(ctx,
			"UPDATE lc_study_killer_order SET status = ?, real_fees = ?, refund_money = ?, is_run = 0, remote_status = '已退单', remarks = ? WHERE id = ? AND status = 1",
			status, paid, refunded, finalRemarks, row.ID)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil || affected != 1 {
			return fmt.Errorf("订单状态已变化，退款结算已回滚")
		}
		return nil
	})
	if err != nil {
		logger.Errorf("【本地ID=%d】退款结算事务失败: %v", row.ID, err)
		return
	}
	if pending {
		logger.Warnf("【本地ID=%d】%s", row.ID, finalRemarks)
		insertLog("杀手运动补扣待处理", finalRemarks, decimal.Zero, balance, row.UID)
		return
	}
	logger.Infof("【本地ID=%d】退款结算完成，余额变动=%s，用户UID=%d", row.ID, walletDelta.StringFixed(amountScale), row.UID)
	if !walletDelta.IsZero() {
		insertLog("杀手运动退款结算",
			fmt.Sprintf("账号：%s，本地订单ID：%d，按上游净消耗结算，余额变动：%s元，原因：%s", row.User, row.ID, walletDelta.StringFixed(amountScale), remarks),
			walletDelta, balance, row.UID)
	}
}
