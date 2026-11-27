package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/tidwall/gjson"
)

// MySQL named locks belong to a connection, so acquire and release on the same
// pinned connection. Add, edit and refund share this account/type lock.
func killerAccountLock(ctx context.Context, database *sqlx.DB, user string, runType int) (func(), error) {
	conn, err := database.Connx(ctx)
	if err != nil {
		return nil, errors.New("订单处理暂不可用")
	}
	key := fmt.Sprintf("killer:%x", sha256.Sum256([]byte(fmt.Sprintf("%s|%d", user, runType))))[:63]
	var locked sql.NullInt64
	if err := conn.GetContext(ctx, &locked, "SELECT GET_LOCK(?, 0)", key); err != nil || !locked.Valid || locked.Int64 != 1 {
		if err != nil {
			_ = conn.Conn.Raw(func(interface{}) error { return driver.ErrBadConn })
		}
		conn.Close()
		return nil, errors.New("该账号正在处理请求，请稍后查看订单")
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var released sql.NullInt64
		if err := conn.GetContext(releaseCtx, &released, "SELECT RELEASE_LOCK(?)", key); err != nil || !released.Valid || released.Int64 != 1 {
			_ = conn.Conn.Raw(func(interface{}) error { return driver.ErrBadConn })
		}
		_ = conn.Close()
	}, nil
}

type killerCaller interface {
	Call(context.Context, string, url.Values) (gjson.Result, error)
}

func killerValidateRefundGroup(orders []KillerOrderRow, target KillerOrderRow, uid int64) error {
	if len(orders) == 0 || len(orders) > 100 {
		return errors.New("该账号的订单需管理员核验后退单")
	}
	found := false
	remoteIDs := map[string]bool{}
	for _, order := range orders {
		remoteID := strings.TrimPrefix(order.Yid, "S2:")
		if order.UID != uid || order.User != target.User || order.RunType != target.RunType {
			return errors.New("该账号存在其他用户的关联订单，请联系管理员核验")
		}
		if order.Status != 2 || !killerCanonicalID.MatchString(remoteID) || remoteIDs[remoteID] {
			return errors.New("该账号有待确认、待补扣或退款中的订单，请等待处理结果")
		}
		remoteIDs[remoteID] = true
		if order.ID == target.ID {
			found = true
		}
	}
	if !found {
		return errors.New("订单状态已变化，请刷新后重试")
	}
	return nil
}

// Mark the whole group before making the one account-level upstream request.
// An uncertain response keeps the group pending; a definite rejection restores
// only this batch. The existing worker then credits each confirmed order once.
func killerRequestGroupRefund(ctx context.Context, database *sqlx.DB, target KillerOrderRow, uid int64, client killerCaller) (killerMessageResult, error) {
	release, err := killerAccountLock(ctx, database, target.User, target.RunType)
	if err != nil {
		return killerMessageResult{}, err
	}
	defer release()
	tx, err := database.BeginTxx(ctx, nil)
	if err != nil {
		return killerMessageResult{}, errors.New("退款申请暂未保存")
	}
	defer tx.Rollback()
	orders := []KillerOrderRow{}
	err = tx.SelectContext(ctx, &orders, "SELECT "+killerPHPColumns+" FROM lc_study_killer_order WHERE user=? AND run_type=? AND status IN (1,2,3,5) ORDER BY id ASC LIMIT 101 FOR UPDATE", target.User, target.RunType)
	if err != nil {
		return killerMessageResult{}, errors.New("关联订单查询失败")
	}
	if err := killerValidateRefundGroup(orders, target, uid); err != nil {
		return killerMessageResult{}, err
	}
	batch := uuid.NewString()
	ids := make([]int64, 0, len(orders))
	for _, order := range orders {
		result, err := tx.ExecContext(ctx, "UPDATE lc_study_killer_order SET status=5,refund_batch=? WHERE id=? AND uid=? AND status=2", batch, order.ID, uid)
		if err != nil {
			return killerMessageResult{}, errors.New("整组退款申请保存失败")
		}
		n, err := result.RowsAffected()
		if err != nil || n != 1 {
			return killerMessageResult{}, errors.New("订单状态已变化，请刷新后重试")
		}
		ids = append(ids, order.ID)
		if order.ID == target.ID {
			target = order
		}
	}
	if err := tx.Commit(); err != nil {
		return killerMessageResult{}, errors.New("退款申请保存未确认，请刷新订单后核验")
	}
	result, callErr := client.Call(ctx, "refund", url.Values{"id": {strings.TrimPrefix(target.Yid, "S2:")}})
	message := "整组退款申请已提交，回执确认后逐单返还费用"
	pending := false
	if callErr != nil {
		var requestErr *killerRequestError
		if errors.As(callErr, &requestErr) && !requestErr.Uncertain {
			// The request context may have expired. Restoration is a bounded local
			// operation and must not leave a definitely rejected group stuck.
			restoreCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := database.ExecContext(restoreCtx, "UPDATE lc_study_killer_order SET status=2,refund_batch='' WHERE uid=? AND user=? AND run_type=? AND status=5 AND refund_batch=?", uid, target.User, target.RunType, batch)
			if err != nil {
				return killerMessageResult{}, errors.New("上游未受理，整组状态恢复待核验，请联系管理员")
			}
			return killerMessageResult{}, callErr
		}
		pending, message = true, "整组退款结果待确认，请勿重复申请；回执确认后逐单返还费用"
	} else if upstream := killerMessageFromRaw(result.Raw, ""); upstream != "" {
		message = "整组退款申请已记录：" + upstream + "；以逐单入账回执为准"
	}
	return killerMessageResult{Message: message, Data: map[string]interface{}{"order_ids": ids, "count": len(ids), "pending": pending}}, nil
}
