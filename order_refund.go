package main

import (
	"fmt"
	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"net/http"
	"strings"
	"time"
)

func batchRefundOrderHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oids []string `json:"oids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Oids) == 0 {
		sendError(w, "参数错误", 400)
		return
	}

	type refundDetail struct {
		OID     string `json:"oid"`
		Success bool   `json:"success"`
		Message string `json:"message"`
	}

	type refundRow struct {
		OID        string  `db:"oid"`
		UID        int64   `db:"uid"`
		Cost       float64 `db:"cost"`
		DockStatus string  `db:"dockstatus"`
	}

	successCount := 0
	failCount := 0
	details := make([]refundDetail, 0, len(payload.Oids))

	for _, oid := range payload.Oids {
		oid = strings.TrimSpace(oid)
		if oid == "" {
			continue
		}

		var row refundRow
		costStr := ""

		txErr := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
			if err := tx.Get(&row, "SELECT oid, uid, cost, dockstatus FROM lc_study_order WHERE oid = ? LIMIT 1 FOR UPDATE", oid); err != nil {
				return fmt.Errorf("订单不存在")
			}
			// status 可由上游同步为“已退款”；本地入账完成以 dockstatus=4 为准。
			if row.DockStatus == "4" {
				return fmt.Errorf("订单已退款，请勿重复操作")
			}
			if row.Cost <= 0 {
				return fmt.Errorf("订单金额为0，无需退款")
			}

			costStr = fmt.Sprintf("%.2f", row.Cost)
			costDec, _ := decimal.NewFromString(costStr)

			statusResult, err := tx.Exec("UPDATE lc_study_order SET status = '已退款', dockstatus = '4' WHERE oid = ? AND dockstatus <> '4'", oid)
			if err != nil {
				return fmt.Errorf("更新订单状态失败")
			}
			if affected, _ := statusResult.RowsAffected(); affected != 1 {
				return fmt.Errorf("订单已退款，请勿重复操作")
			}

			// 3.1 退还余额（decimal 精确）
			result, execErr := tx.Exec("UPDATE lc_study_user SET money = money + ? WHERE uid = ?", costStr, row.UID)
			if execErr != nil {
				return fmt.Errorf("退还余额失败")
			}
			affected, _ := result.RowsAffected()
			if affected == 0 {
				return fmt.Errorf("用户不存在或退还失败")
			}

			// 3.2 查询退款后余额
			var newMoneyStr string
			if scanErr := tx.Get(&newMoneyStr, "SELECT money FROM lc_study_user WHERE uid = ?", row.UID); scanErr != nil {
				return fmt.Errorf("查询余额失败")
			}

			// 3.3 资金日志与退款共用同一事务
			logContent := fmt.Sprintf("管理员退款，订单号 %s，退款 %.2f 元，余额：%s", oid, row.Cost, newMoneyStr)
			newMoneyDec, _ := decimal.NewFromString(newMoneyStr)
			_, logErr := tx.Exec("INSERT INTO lc_study_logs (title, content, operation_time, consume_amount, remaining_amount, uid) VALUES (?, ?, ?, ?, ?, ?)",
				"订单退款", logContent, time.Now().Format("2006-01-02 15:04:05"),
				FormatPrice(costDec.Neg(), r.Context()), FormatPrice(newMoneyDec, r.Context()), row.UID)
			if logErr != nil {
				return fmt.Errorf("写入资金日志失败")
			}
			return nil
		})

		if txErr != nil {
			details = append(details, refundDetail{OID: oid, Success: false, Message: txErr.Error()})
			failCount++
		} else {
			details = append(details, refundDetail{OID: oid, Success: true, Message: "退款成功"})
			successCount++

			// 异步推送退款到账通知
			PushRefundFull(row.UID, oid, costStr, "已原路退回")
		}
	}

	sendSuccess(w, map[string]interface{}{
		"total":         len(payload.Oids),
		"success_count": successCount,
		"fail_count":    failCount,
		"details":       details,
	}, "批量退款完成")
}
