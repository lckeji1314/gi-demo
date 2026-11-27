package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// =============================================================================
// 杀手运动订单同步调度器
// 功能：查询本地 yid 为空的订单，逐个向上游查询并回填 yid
// 架构：DBTaskScheduler + 分页顺序处理 + 200ms 护速
// =============================================================================

// -------------------- 常量 --------------------

const (
	killerYdsjSyncBatchSize = 50 // 每批查询条数
	killerYdsjSyncPageSleep = 200 * time.Millisecond
)

// -------------------- 全局变量 --------------------

var (
	killerYdsjTaskScheduler *DBTaskScheduler
)

// -------------------- 数据结构 --------------------

// KillerYdsjSyncRow 待同步订单行（yid 为空）
type KillerYdsjSyncRow struct {
	ID      int64 `db:"id"`
	User    string
	RunType int `db:"run_type"`
}

// -------------------- 启动与停止 --------------------

// StartKillerYdsjSyncScheduler 启动杀手运动同步调度器
func StartKillerYdsjSyncScheduler() {
	killerYdsjTaskScheduler = NewDBTaskScheduler("killer_ydsj_sync", "杀手订单号同步", time.Minute, func(int64) {
		runKillerYdsjSyncTask()
	})
	killerYdsjTaskScheduler.Start()
	SyncLog.With("task_type", "killer_ydsj_sync").Info("杀手订单号同步调度器已启动")
}

// StopKillerYdsjSyncScheduler 停止杀手运动同步调度器
func StopKillerYdsjSyncScheduler() {
	if killerYdsjTaskScheduler != nil {
		killerYdsjTaskScheduler.Stop()
	}
}

// -------------------- 同步核心 --------------------

func runKillerYdsjSyncTask() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)
	defer finishDiagnostics()

	// 获取杀手货源配置
	huoyuan, err := GetHuoyuanCached(ctx, "杀手")
	if err != nil || huoyuan.URL == "" {
		SyncLog.With("task_type", "killer_ydsj_sync").Errorf("未找到杀手货源配置: %v", err)
		return
	}
	huoyuanUser := SafeStr(huoyuan.User)
	huoyuanPass := SafeStr(huoyuan.Pass)

	totalProcessed := 0
	totalSynced := 0
	var lastID int64 = 0

	for {
		var rows []KillerYdsjSyncRow
		err := db.SelectContext(ctx, &rows,
			"SELECT id, user, run_type FROM lc_study_killer_order WHERE (yid IS NULL OR yid = '') AND id > ? ORDER BY id ASC LIMIT ?",
			lastID, killerYdsjSyncBatchSize)
		if err != nil {
			SyncLog.With("task_type", "killer_ydsj_sync").Errorf("查询待同步订单失败: %v", err)
			break
		}

		if len(rows) == 0 {
			break
		}

		lastID = rows[len(rows)-1].ID
		totalProcessed += len(rows)

		synced := processKillerYdsjBatch(ctx, rows, huoyuan.URL, huoyuanUser, huoyuanPass)
		totalSynced += synced

		if len(rows) < killerYdsjSyncBatchSize {
			break
		}

		time.Sleep(killerYdsjSyncPageSleep)
	}

	SyncLog.With("task_type", "killer_ydsj_sync").Infof("杀手运动订单号同步完成，共查询 %d 条，命中并回填 %d 条", totalProcessed, totalSynced)
}

// -------------------- 批量处理 --------------------

func processKillerYdsjBatch(ctx context.Context, rows []KillerYdsjSyncRow, huoyuanURL, huoyuanUser, huoyuanPass string) int {
	if len(rows) == 0 {
		return 0
	}

	syncedCount := 0

	for _, row := range rows {
		formData := url.Values{}
		formData.Set("login_uid", huoyuanUser)
		formData.Set("login_key", huoyuanPass)
		formData.Set("type", "2")
		formData.Set("keywords", row.User)
		formData.Set("run_type", strconv.Itoa(row.RunType))

		respBytes, err := CallExternalAPIRaw(ctx, http.MethodPost,
			killerAPIURL(huoyuanURL, "orders"),
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
			strings.NewReader(formData.Encode()))
		if err != nil {
			logUpstreamError(ctx, "upstream", err, "")
			continue
		}

		respStr := string(respBytes)

		if !killerUpstreamSucceeded(respStr) {
			logUpstreamError(ctx, "upstream", fmt.Errorf("%s", killerResultMessage(gjson.Parse(respStr))), respStr)
			continue
		}

		dataList := gjson.Get(respStr, "data").Array()
		if len(dataList) == 0 {
			continue
		}

		// Without a saved source ID, only an unambiguous account/type match is safe.
		var matching []gjson.Result
		for _, item := range dataList {
			if item.Get("user").String() == row.User && int(item.Get("run_type").Int()) == row.RunType {
				matching = append(matching, item)
			}
		}
		if len(matching) != 1 {
			continue
		}
		firstItem := matching[0]
		yid := strings.TrimSpace(firstItem.Get("id").String())
		if yid != "" {
			yid = "S2:" + yid
		} else {
			yid = strings.TrimSpace(firstItem.Get("yid").String())
		}
		if yid == "" {
			continue
		}

		_, err = db.ExecContext(ctx,
			"UPDATE lc_study_killer_order SET yid = ? WHERE id = ? AND (yid IS NULL OR yid = '')",
			yid, row.ID)
		if err != nil {
			SyncLog.With("task_type", "killer_ydsj_sync").Errorf("【本地ID=%d】更新 yid=%s 失败: %v", row.ID, yid, err)
			continue
		}

		syncedCount++
	}

	return syncedCount
}

// =============================================================================
// 杀手运动状态同步调度器（查询已提交订单的最新状态并执行财务结算）
// 功能：查询本地 status=1 的订单，向上游查询最新状态
//  - status=4（退款/异常）：全额退还预扣金额
//  - status=2（成功）：执行多退少补（real_cost * PriceMultiplier vs 预扣 fees）
// 架构：DBTaskScheduler + 分页顺序处理 + 200ms 护速 + 强事务
// =============================================================================

// -------------------- 常量 --------------------

const (
	killerStatusSyncBatchSize = 30 // 每批查询条数
	killerStatusSyncPageSleep = 200 * time.Millisecond
)

// -------------------- 全局变量 --------------------

var (
	killerStatusTaskScheduler *DBTaskScheduler
)

// -------------------- 数据结构 --------------------

// KillerStatusSyncRow 待同步状态订单行
type KillerStatusSyncRow struct {
	ID       int64   `db:"id"`
	UID      int64   `db:"uid"`
	User     string  `db:"user"`
	Fees     string  `db:"fees"`
	Remarks  string  `db:"remarks"`
	RunType  int     `db:"run_type"`
	Yid      string  `db:"yid"`
	Addprice *string `db:"addprice"`
}

// -------------------- 启动与停止 --------------------

// StartKillerStatusSyncScheduler 启动杀手运动状态同步调度器
func StartKillerStatusSyncScheduler() {
	killerStatusTaskScheduler = NewDBTaskScheduler("killer_status_sync", "杀手状态同步", time.Minute, func(int64) {
		runKillerStatusSyncTask()
		runKillerProgressSyncTask()
	})
	killerStatusTaskScheduler.Start()
	SyncLog.With("task_type", "killer_status_sync").Info("杀手状态同步调度器已启动")
}

// StopKillerStatusSyncScheduler 停止杀手运动状态同步调度器
func StopKillerStatusSyncScheduler() {
	if killerStatusTaskScheduler != nil {
		killerStatusTaskScheduler.Stop()
	}
}

// -------------------- 同步核心 --------------------

func runKillerStatusSyncTask() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)
	defer finishDiagnostics()

	huoyuan, err := GetHuoyuanCached(ctx, "杀手")
	if err != nil || huoyuan.URL == "" {
		SyncLog.With("task_type", "killer_status_sync").Errorf("未找到杀手货源配置: %v", err)
		return
	}
	client, err := newKillerAPIClient(ctx)
	if err != nil {
		SyncLog.With("task_type", "killer_status_sync").Errorf("初始化杀手订单查询客户端失败: %v", err)
		return
	}

	totalProcessed := 0
	var lastID int64 = 0

	for {
		var rows []KillerStatusSyncRow
		err := db.SelectContext(ctx, &rows,
			"SELECT id, uid, user, fees, remarks, run_type, yid, addprice FROM lc_study_killer_order WHERE status = 1 AND (yid IS NOT NULL AND yid != '') AND id > ? ORDER BY id ASC LIMIT ?",
			lastID, killerStatusSyncBatchSize)
		if err != nil {
			SyncLog.With("task_type", "killer_status_sync").Errorf("查询运行中订单失败: %v", err)
			break
		}

		if len(rows) == 0 {
			break
		}

		lastID = rows[len(rows)-1].ID
		totalProcessed += len(rows)

		for _, row := range rows {
			processKillerStatusSyncOrder(ctx, row, client)
		}

		if len(rows) < killerStatusSyncBatchSize {
			break
		}

		time.Sleep(killerStatusSyncPageSleep)
	}

	SyncLog.With("task_type", "killer_status_sync").Infof("杀手运动状态同步完成，共查询 %d 条", totalProcessed)
}

// -------------------- 单订单处理 --------------------

func processKillerStatusSyncOrder(ctx context.Context, row KillerStatusSyncRow, client *killerAPIClient) {
	remoteID := strings.TrimPrefix(strings.TrimSpace(row.Yid), "S2:")
	remote, err := client.Order(ctx, remoteID, row.User, row.RunType)
	if err != nil {
		logUpstreamError(ctx, "upstream", err, "")
		return
	}

	status := int64(remote.Status)
	remarks := remote.Remarks
	if strings.TrimSpace(remarks) == "" {
		remarks = remote.Info
	}
	if strings.TrimSpace(remarks) == "" {
		remarks = row.Remarks
	}
	realCost := float64(0)
	if remote.RealFees != nil {
		realCost = remote.RealFees.InexactFloat64()
	}

	// List data is a cache, not a fresh account-progress response.
	if _, err := db.ExecContext(ctx,
		"UPDATE lc_study_killer_order SET is_run = ? WHERE id = ? AND status = 1",
		killerRunState(remote.RemoteStatus, remote.IsRun), row.ID); err != nil {
		SyncLog.With("task_type", "killer_status_sync").Errorf("【本地ID=%d】更新上游运行状态失败: %v", row.ID, err)
	}

	// 场景 A：订单被退款/异常终止 (status == 4)
	if status == 4 {
		processKillerRefundInSync(ctx, row, remote, remarks)
		return
	}

	// 场景 B：订单成功完成 (status == 2) -> 执行多退少补
	if status == 2 {
		if remote.RealFees == nil {
			SyncLog.With("task_type", "killer_status_sync").Errorf("【本地ID=%d】上游未返回实际费用，跳过结算", row.ID)
			return
		}
		processKillerSettlementInSync(ctx, row, realCost, remarks)
		return
	}

	// 其他状态只同步上游状态和备注。
	db.ExecContext(ctx,
		"UPDATE lc_study_killer_order SET status = ?, remarks = ? WHERE id = ? AND status = 1",
		status, remarks, row.ID)
}

// -------------------- 财务结算处理 --------------------

func processKillerSettlementInSync(ctx context.Context, row KillerStatusSyncRow, realCost float64, remarks string) {
	// 获取 PriceMultiplier 配置
	configValue, err := GetConfigFromDB("sports_config_killer_sports")
	if err != nil || configValue == "" {
		SyncLog.With("task_type", "killer_status_sync").Errorf(
			"【本地ID=%d】获取系统配置失败: %v", row.ID, err)
		return
	}
	var killerConfig KillerSportsConfig
	if err := json.Unmarshal([]byte(configValue), &killerConfig); err != nil {
		SyncLog.With("task_type", "killer_status_sync").Errorf(
			"【本地ID=%d】解析系统配置失败: %v", row.ID, err)
		return
	}

	// PriceMultiplier 兜底：配置 JSON 缺失该字段时 float64 零值为 0，会算出
	// 实际成本=0 → 差额=负全额 → 把已完成订单全额误退。此处视 <=0 为配置异常，
	// 跳过本单结算（保持 status=1 等下轮或人工处理），并告警，绝不拿 0 去退款。
	if killerConfig.PriceMultiplier <= 0 {
		SyncLog.With("task_type", "killer_status_sync").Errorf(
			"【本地ID=%d】PriceMultiplier 配置为 %v（<=0），疑似配置缺失，跳过本次结算以避免全额误退",
			row.ID, killerConfig.PriceMultiplier)
		return
	}

	// 计算实际应收成本：上游实际扣费 * PriceMultiplier
	realCostDec := decimal.NewFromFloat(realCost)
	priceMultiplierDec := decimal.NewFromFloat(killerConfig.PriceMultiplier)
	actualCostDec := realCostDec.Mul(priceMultiplierDec)
	if row.Addprice != nil {
		if rate, rateErr := decimal.NewFromString(strings.TrimSpace(*row.Addprice)); rateErr == nil && rate.GreaterThan(decimal.Zero) {
			if killerConfig.HighestLevel <= 0 {
				SyncLog.With("task_type", "killer_status_sync").Errorf("【本地ID=%d】请配置大于0的本站最高等级，跳过结算", row.ID)
				return
			}
			actualCostDec = actualCostDec.Mul(rate).Div(decimal.NewFromFloat(killerConfig.HighestLevel))
		}
	}
	actualCostStr := FormatPrice(actualCostDec, ctx)

	// 计算差额
	feeDec, _ := DecimalFromString(row.Fees)
	diffDec := actualCostDec.Sub(feeDec)

	err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		if diffDec.IsZero() {
			// 无差额，直接标记完成。
			result, err := tx.Exec("UPDATE lc_study_killer_order SET status = 2, real_fees = ?, remarks = ? WHERE id = ? AND status = 1",
				actualCostStr, remarks, row.ID)
			if err != nil {
				return err
			}
			affected, _ := result.RowsAffected()
			if affected == 0 {
				return fmt.Errorf("订单状态已变化，跳过结算")
			}
			return nil
		}

		var userMoneyRow UserMoneyRow
		if diffDec.GreaterThan(decimal.Zero) {
			// 预扣少了，需要补扣差额
			diffStr := FormatPrice(diffDec, ctx)
			result, err := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
				diffStr, row.UID, diffStr)
			if err != nil {
				return fmt.Errorf("补扣差额失败: %w", err)
			}
			affected, _ := result.RowsAffected()
			if affected == 0 {
				if err := tx.Get(&userMoneyRow, "SELECT money FROM lc_study_user WHERE uid = ?", row.UID); err != nil {
					userMoneyRow.Money = decimal.Zero
				}
				pendingRemark := fmt.Sprintf("上游已完成，余额不足以补扣，还需要扣除%s元；实际应收%s元，预扣%s元",
					diffStr, actualCostStr, row.Fees)
				result, err = tx.Exec("UPDATE lc_study_killer_order SET status = 3, real_fees = ?, remarks = ? WHERE id = ? AND status = 1",
					actualCostStr, pendingRemark, row.ID)
				if err != nil {
					return fmt.Errorf("记录待补扣状态失败: %w", err)
				}
				affected, _ = result.RowsAffected()
				if affected == 0 {
					return fmt.Errorf("订单状态已变化，跳过待补扣记录")
				}

				SyncLog.With("task_type", "killer_status_sync").Warnf(
					"【本地ID=%d】上游订单已完成，但用户余额不足，待补扣=%s，当前余额=%s，用户UID=%d",
					row.ID, diffStr, userMoneyRow.Money.String(), row.UID)

				insertLog("杀手运动补扣待处理",
					fmt.Sprintf("杀手运动订单上游已完成，但余额不足以补扣。账号：%s，本地订单ID：%d，实际应收：%s元，预扣：%s元，还需要扣除：%s元",
						row.User, row.ID, actualCostStr, row.Fees, diffStr),
					decimal.Zero, userMoneyRow.Money, row.UID)

				return nil
			}

			if err := tx.Get(&userMoneyRow, "SELECT money FROM lc_study_user WHERE uid = ?", row.UID); err != nil {
				return fmt.Errorf("查询余额失败: %w", err)
			}

			// 记录 SyncLog
			SyncLog.With("task_type", "killer_status_sync").Infof(
				"【本地ID=%d】订单完成，补扣差额完成，应收=%s，预扣=%s，差额=+%s，用户UID=%d",
				row.ID, actualCostStr, row.Fees, diffStr, row.UID)

			// 记录资金日志
			insertLog("杀手运动下单",
				fmt.Sprintf("杀手运动订单完成补扣差额。账号：%s，本地订单ID：%d，实际应收：%s元，预扣：%s元，补扣：+%s元",
					row.User, row.ID, actualCostStr, row.Fees, diffStr),
				diffDec, userMoneyRow.Money, row.UID)

		} else {
			// 预扣多了，需要退回差额（diffDec 为负）
			refundDec := diffDec.Abs()
			refundStr := FormatPrice(refundDec, ctx)
			_, err := tx.Exec("UPDATE lc_study_user SET money = money + ? WHERE uid = ?",
				refundStr, row.UID)
			if err != nil {
				return fmt.Errorf("退回差额失败: %w", err)
			}

			if err := tx.Get(&userMoneyRow, "SELECT money FROM lc_study_user WHERE uid = ?", row.UID); err != nil {
				return fmt.Errorf("查询余额失败: %w", err)
			}

			// 记录 SyncLog
			SyncLog.With("task_type", "killer_status_sync").Infof(
				"【本地ID=%d】订单完成，退回差额完成，应收=%s，预扣=%s，退款=-%s，用户UID=%d",
				row.ID, actualCostStr, row.Fees, refundStr, row.UID)

			// 记录资金日志
			insertLog("杀手运动下单",
				fmt.Sprintf("杀手运动订单完成退回差额。账号：%s，本地订单ID：%d，实际应收：%s元，预扣：%s元，退款：-%s元",
					row.User, row.ID, actualCostStr, row.Fees, refundStr),
				refundDec.Neg(), userMoneyRow.Money, row.UID)
		}

		// 更新订单 real_fees
		result, err := tx.Exec("UPDATE lc_study_killer_order SET status = 2, real_fees = ?, remarks = ? WHERE id = ? AND status = 1",
			actualCostStr, remarks, row.ID)
		if err != nil {
			return err
		}
		affected, _ := result.RowsAffected()
		if affected == 0 {
			return fmt.Errorf("订单状态已变化，跳过结算")
		}
		return nil
	})

	if err != nil {
		SyncLog.With("task_type", "killer_status_sync").Errorf(
			"【本地ID=%d】财务结算事务失败: %v", row.ID, err)
	}
}

// =============================================================================
// 杀手运动退款核对调度器（核对退款中订单，上游确认后退款到用户余额）
// 功能：查询本地 status=5 的订单，向上游查询最新状态
//  - 上游 status=4（已退款）：全额退还预扣金额 + 记录日志
// 架构：DBTaskScheduler + 分页顺序处理；执行频率由管理页 Cron 控制
// =============================================================================

// -------------------- 常量 --------------------

const (
	killerRefundSyncBatchSize = 30 // 每批查询条数
	killerRefundSyncPageSleep = 200 * time.Millisecond
)

// -------------------- 全局变量 --------------------

var (
	killerRefundTaskScheduler *DBTaskScheduler
)

// -------------------- 数据结构 --------------------

// KillerRefundSyncRow 待核对退款订单行
type KillerRefundSyncRow struct {
	ID       int64   `db:"id"`
	UID      int64   `db:"uid"`
	User     string  `db:"user"`
	Pass     string  `db:"pass"`
	Yid      string  `db:"yid"`
	Fees     string  `db:"fees"`
	RunType  int     `db:"run_type"`
	Status   int     `db:"status"`
	Addprice *string `db:"addprice"`
}

// -------------------- 启动与停止 --------------------

// StartKillerRefundSyncScheduler 启动杀手运动退款核对调度器
func StartKillerRefundSyncScheduler() {
	killerRefundTaskScheduler = NewDBTaskScheduler("killer_refund_sync", "杀手退款核对", time.Minute, func(int64) {
		runKillerRefundSyncTask()
	})
	killerRefundTaskScheduler.Start()
	SyncLog.With("task_type", "killer_refund_sync").Info("杀手退款核对调度器已启动")
}

// StopKillerRefundSyncScheduler 停止杀手运动退款核对调度器
func StopKillerRefundSyncScheduler() {
	if killerRefundTaskScheduler != nil {
		killerRefundTaskScheduler.Stop()
	}
}

func refreshKillerTaskScheduler(taskKey string) {
	switch taskKey {
	case "killer_ydsj_sync":
		if killerYdsjTaskScheduler != nil {
			killerYdsjTaskScheduler.check()
		}
	case "killer_status_sync":
		if killerStatusTaskScheduler != nil {
			killerStatusTaskScheduler.check()
		}
	case "killer_refund_sync":
		if killerRefundTaskScheduler != nil {
			killerRefundTaskScheduler.check()
		}
	}
}

// -------------------- 核对核心 --------------------

func runKillerRefundSyncTask() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)
	defer finishDiagnostics()

	// 获取杀手货源配置
	huoyuan, err := GetHuoyuanCached(ctx, "杀手")
	if err != nil || huoyuan.URL == "" {
		SyncLog.With("task_type", "killer_refund_sync").Errorf("未找到杀手货源配置: %v", err)
		return
	}
	huoyuanUser := SafeStr(huoyuan.User)
	huoyuanPass := SafeStr(huoyuan.Pass)

	// 获取系统加价倍数
	var killerConfig KillerSportsConfig
	configValue, err := GetConfigFromDB("sports_config_killer_sports")
	if err != nil || json.Unmarshal([]byte(configValue), &killerConfig) != nil || killerConfig.PriceMultiplier <= 0 {
		SyncLog.With("task_type", "killer_refund_sync").Error("杀手运动价格配置无效，跳过退款核对")
		return
	}

	totalProcessed := 0
	totalRefunded := 0
	var lastID int64 = 0

	for {
		var rows []KillerRefundSyncRow
		err := db.SelectContext(ctx, &rows,
			"SELECT id, uid, user, pass, yid, fees, run_type, status, addprice FROM lc_study_killer_order WHERE status = 5 AND id > ? ORDER BY id ASC LIMIT ?",
			lastID, killerRefundSyncBatchSize)
		if err != nil {
			SyncLog.With("task_type", "killer_refund_sync").Errorf("查询待核对退款订单失败: %v", err)
			break
		}

		if len(rows) == 0 {
			break
		}

		lastID = rows[len(rows)-1].ID
		totalProcessed += len(rows)

		refunded := processKillerRefundBatch(ctx, rows, huoyuan.URL, huoyuanUser, huoyuanPass, killerConfig)
		totalRefunded += refunded

		if len(rows) < killerRefundSyncBatchSize {
			break
		}

		time.Sleep(killerRefundSyncPageSleep)
	}

	SyncLog.With("task_type", "killer_refund_sync").Infof("杀手运动退款核对完成，共查询 %d 条，成功退款 %d 条", totalProcessed, totalRefunded)
}

// -------------------- 批量处理 --------------------

func processKillerRefundBatch(ctx context.Context, rows []KillerRefundSyncRow, huoyuanURL, huoyuanUser, huoyuanPass string, config KillerSportsConfig) int {
	if len(rows) == 0 {
		return 0
	}

	refundedCount := 0
	priceMultiplierDec := decimal.NewFromFloat(config.PriceMultiplier)

	for _, row := range rows {
		// 跳过 yid 为空的订单
		if strings.TrimSpace(row.Yid) == "" {
			continue
		}

		release, lockErr := killerAccountLock(ctx, db.DB, row.User, row.RunType)
		if lockErr != nil {
			continue
		}
		refunded := func() bool {
			defer release()
			// 向上游发起订单查询请求
			formData := killerOrderQuery(row.Yid, row.User, row.RunType)
			formData.Set("login_uid", huoyuanUser)
			formData.Set("login_key", huoyuanPass)

			respBytes, err := CallExternalAPIRaw(ctx, http.MethodPost,
				killerAPIURL(huoyuanURL, "orders"),
				map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
				strings.NewReader(formData.Encode()))
			if err != nil {
				logUpstreamError(ctx, "upstream", err, "")
				return false
			}

			respStr := string(respBytes)

			if !killerUpstreamSucceeded(respStr) {
				logUpstreamError(ctx, "upstream", fmt.Errorf("%s", killerResultMessage(gjson.Parse(respStr))), respStr)
				return false
			}

			dataList := gjson.Get(respStr, "data").Array()
			if len(dataList) == 0 {
				return false
			}

			// 遍历上游返回的列表，精准匹配当前的 yid
			var matched gjson.Result
			for _, item := range dataList {
				if killerUpstreamOrderMatches(row.Yid, item) && item.Get("user").String() == row.User && item.Get("run_type").String() == strconv.Itoa(row.RunType) {
					matched = item
					break
				}
			}

			if !matched.Exists() {
				return false
			}

			// 解析上游返回的数据
			refundMoneyDec, confirmedRefund := killerConfirmedRefund(matched)
			refundMoney := refundMoneyDec.InexactFloat64()

			// 计算本地应退金额 = 上游退款金额 * 系统加价倍数
			actualRefundDec := refundMoneyDec.Mul(priceMultiplierDec)
			if row.Addprice != nil {
				if rate, rateErr := decimal.NewFromString(strings.TrimSpace(*row.Addprice)); rateErr == nil && rate.GreaterThan(decimal.Zero) {
					if config.HighestLevel <= 0 {
						SyncLog.With("task_type", "killer_refund_sync").Errorf("【本地ID=%d】请配置大于0的本站最高等级，跳过退款", row.ID)
						return false
					}
					actualRefundDec = actualRefundDec.Mul(rate).Div(decimal.NewFromFloat(config.HighestLevel))
				}
			}
			actualRefundStr := FormatPrice(actualRefundDec, ctx)

			// 明确确认的零元退款也结束流程；缺失或无效金额继续等待。
			if !confirmedRefund || actualRefundDec.IsNegative() || (refundMoneyDec.GreaterThan(decimal.Zero) && !priceMultiplierDec.GreaterThan(decimal.Zero)) {
				// Unconfirmed receipts must not replace the last verified progress snapshot.
				return false
			}

			// 只有仍处于退款核对状态的订单才允许入账，避免重复执行造成重复退款。
			err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
				var claim int64
				result, err := tx.Exec("UPDATE lc_study_killer_order SET status = 6 WHERE id = ? AND status = 5", row.ID)
				if err != nil {
					return fmt.Errorf("锁定退款订单失败: %w", err)
				}
				claim, _ = result.RowsAffected()
				if claim != 1 {
					return fmt.Errorf("订单已处理，跳过重复退款")
				}

				// 零元退款不更新钱包；MySQL 的零变化 affected=0 不是失败。
				if actualRefundDec.GreaterThan(decimal.Zero) {
					result, err = tx.Exec("UPDATE lc_study_user SET money = money + ? WHERE uid = ?",
						actualRefundStr, row.UID)
					if err != nil {
						return fmt.Errorf("退还余额失败: %w", err)
					}
					affected, _ := result.RowsAffected()
					if affected == 0 {
						return fmt.Errorf("用户不存在或退还失败")
					}
				}

				// 查询退款后余额
				var userMoneyRow UserMoneyRow
				if err := tx.Get(&userMoneyRow, "SELECT money FROM lc_study_user WHERE uid = ?", row.UID); err != nil {
					return fmt.Errorf("查询余额失败: %w", err)
				}

				// 更新订单：状态改为 4，停止运行，更新备注
				result, err = tx.Exec(
					"UPDATE lc_study_killer_order SET status = 4, refund_money = ?, is_run = 0, remote_status = '已退单', remarks = ? WHERE id = ? AND status = 6",
					actualRefundStr, fmt.Sprintf("退款金额: %s元", actualRefundStr), row.ID)
				if err != nil {
					return fmt.Errorf("更新订单状态失败: %w", err)
				}
				if affected, _ := result.RowsAffected(); affected != 1 {
					return fmt.Errorf("订单状态更新失败，跳过重复退款")
				}

				// 记录 SyncLog
				SyncLog.With("task_type", "killer_refund_sync").Infof(
					"【本地ID=%d】退款成功，上游退款=%f，本地应退=%s，用户UID=%d",
					row.ID, refundMoney, actualRefundStr, row.UID)

				// 记录资金日志
				insertLog("杀手运动退款",
					fmt.Sprintf("杀手运动退款成功。账号：%s，本地订单ID：%d，本地应退：%s元",
						row.User, row.ID, actualRefundStr),
					actualRefundDec, userMoneyRow.Money, row.UID)

				return nil
			})

			if err != nil {
				SyncLog.With("task_type", "killer_refund_sync").Errorf(
					"【本地ID=%d】退款事务失败: %v", row.ID, err)
				return false
			}

			return true
		}()
		if !refunded {
			continue
		}

		refundedCount++
	}

	return refundedCount
}
