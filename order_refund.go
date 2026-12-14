package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
)

// MySQL 默认返回实际改变的行数。相同回复可能更新 0 行，必须区分已达到目标状态和来源不匹配。
func markRefundTicketAnswered(ctx context.Context, tx *sqlx.Tx, ticketID, oid string, uid int64) error {
	const answer = "管理员已退款"
	const match = ` WHERE id = ? AND order_id = ? AND uid = ? AND platform > 0
        AND platform = (SELECT hid FROM lc_study_order WHERE oid = lc_study_tickets.order_id)`
	reply, err := tx.ExecContext(ctx, "UPDATE lc_study_tickets SET answer = ?, status = 1"+match, answer, ticketID, oid, uid)
	if err != nil {
		return fmt.Errorf("回复工单失败，退款已回滚")
	}
	affected, err := reply.RowsAffected()
	if err == nil && affected == 1 {
		return nil
	}
	if err == nil && affected == 0 {
		var id string
		err = tx.GetContext(ctx, &id, "SELECT id FROM lc_study_tickets"+match+" AND status = 1 AND answer = ? LIMIT 1 FOR UPDATE", ticketID, oid, uid, answer)
		if err == nil {
			return nil
		}
	}
	return fmt.Errorf("关联工单未更新，退款已回滚，请核对订单来源和工单状态")
}

// 价格显示精度可能比实际订单精度低，写资金流水时保留未舍入的金额。
func refundLedgerAmount(ctx context.Context, value decimal.Decimal) string {
	scale := int32(GetPriceScale(ctx))
	if !value.Equal(value.Truncate(scale)) {
		return value.String()
	}
	return value.StringFixed(scale)
}

func batchRefundOrderHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oids     []string `json:"oids"`
		TicketID *string  `json:"ticket_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Oids) == 0 {
		sendError(w, "参数错误", 400)
		return
	}

	// 从工单发起的退款只允许绑定一笔订单。普通批量退款保持原请求格式。
	var ticketID string
	if payload.TicketID != nil {
		ticketID = strings.TrimSpace(*payload.TicketID)
		if ticketID == "" || len(payload.Oids) != 1 || strings.TrimSpace(payload.Oids[0]) == "" {
			sendError(w, "工单退款需要有效的工单号和唯一的订单号", http.StatusBadRequest)
			return
		}
	}

	type refundDetail struct {
		OID     string `json:"oid"`
		Success bool   `json:"success"`
		Message string `json:"message"`
	}

	type refundRow struct {
		OID        string          `db:"oid"`
		UID        int64           `db:"uid"`
		Cost       decimal.Decimal `db:"cost"`
		DockStatus string          `db:"dockstatus"`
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
			if err := tx.GetContext(r.Context(), &row, "SELECT oid, uid, cost, dockstatus FROM lc_study_order WHERE oid = ? LIMIT 1 FOR UPDATE", oid); err != nil {
				return fmt.Errorf("订单不存在")
			}
			// 上游进度不决定本地退款资格。已退款与手动取消均为处理终态 4。
			if row.DockStatus == "4" {
				if ticketID != "" {
					return fmt.Errorf("本地已退款或已取消，请核对资金流水")
				}
				return fmt.Errorf("订单已退款，请勿重复操作")
			}
			if !row.Cost.IsPositive() {
				return fmt.Errorf("订单金额为0，无需退款")
			}

			if ticketID != "" {
				var lockedTicket string
				err := tx.GetContext(r.Context(), &lockedTicket,
					"SELECT id FROM lc_study_tickets WHERE id = ? AND order_id = ? AND uid = ? LIMIT 1 FOR UPDATE",
					ticketID, oid, row.UID)
				if err == sql.ErrNoRows {
					return fmt.Errorf("工单不存在或与订单、用户不匹配")
				}
				if err != nil {
					return fmt.Errorf("校验关联工单失败")
				}
			}
			costStr = row.Cost.StringFixed(2)
			if !row.Cost.Equal(row.Cost.Truncate(2)) {
				costStr = row.Cost.String()
			}

			statusResult, err := tx.ExecContext(r.Context(), "UPDATE lc_study_order SET status = '已退款', dockstatus = '4' WHERE oid = ? AND dockstatus <> '4'", oid)
			if err != nil {
				return fmt.Errorf("更新订单状态失败")
			}
			if affected, _ := statusResult.RowsAffected(); affected != 1 {
				return fmt.Errorf("订单已退款，请勿重复操作")
			}

			// 3.1 退还余额（decimal 精确）
			result, execErr := tx.ExecContext(r.Context(), "UPDATE lc_study_user SET money = money + ? WHERE uid = ?", costStr, row.UID)
			if execErr != nil {
				return fmt.Errorf("退还余额失败")
			}
			affected, _ := result.RowsAffected()
			if affected == 0 {
				return fmt.Errorf("用户不存在或退还失败")
			}

			// 3.2 查询退款后余额
			var newMoneyStr string
			if scanErr := tx.GetContext(r.Context(), &newMoneyStr, "SELECT money FROM lc_study_user WHERE uid = ?", row.UID); scanErr != nil {
				return fmt.Errorf("查询余额失败")
			}

			// 3.3 资金日志与退款共用同一事务
			logContent := fmt.Sprintf("管理员退款，订单号 %s，退款 %s 元，余额：%s", oid, costStr, newMoneyStr)
			newMoneyDec, err := decimal.NewFromString(newMoneyStr)
			if err != nil {
				return fmt.Errorf("退款后余额格式异常")
			}
			_, logErr := tx.ExecContext(r.Context(), "INSERT INTO lc_study_logs (title, content, operation_time, consume_amount, remaining_amount, uid) VALUES (?, ?, ?, ?, ?, ?)",
				"订单退款", logContent, time.Now().Format("2006-01-02 15:04:05"),
				refundLedgerAmount(r.Context(), row.Cost.Neg()), refundLedgerAmount(r.Context(), newMoneyDec), row.UID)
			if logErr != nil {
				return fmt.Errorf("写入资金日志失败")
			}
			// 与列表关联条件一致，货源不匹配或回复失败时连同余额、流水一起回滚。
			if ticketID != "" {
				return markRefundTicketAnswered(r.Context(), tx, ticketID, oid, row.UID)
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
