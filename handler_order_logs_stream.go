package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	json "github.com/goccy/go-json"
	"github.com/redis/go-redis/v9"
)

// ================================
// 订单日志 SSE：Redis Stream 持久消息流
// ================================

const (
	orderLogStreamAllPrefix = "order_log:stream:all"
	orderLogStreamUIDPrefix = "order_log:stream:uid:"
	orderLogStreamOIDPrefix = "order_log:stream:oid:"
	orderLogSSEPageSize     = 1000
	orderLogInitialTailSize = 5000
	orderLogTailSizeMax     = 3000

	// Redis Stream 最大保留长度。这里是近似裁剪，不会影响数据库全量补齐。
	orderLogStreamAllMaxLen int64 = 300000
	orderLogStreamUIDMaxLen int64 = 30000
	orderLogStreamOIDMaxLen int64 = 3000
)

// PublishOrderLogToSSE 将一条订单日志写入 Redis Stream。
// Stream 使用数据库日志 ID 作为 Redis Stream ID（例如 12345-0），SSE 读取时可按 ID 续传，避免慢客户端丢消息。
func PublishOrderLogToSSE(row OrderLogRow) {
	client, err := GetRedisClient(RedisDBLogStream)
	if err != nil {
		return
	}
	if row.ID <= 0 {
		return
	}
	raw, err := json.Marshal(row)
	if err != nil {
		return
	}

	streamID := fmt.Sprintf("%d-0", row.ID)

	streams := []string{orderLogStreamAllPrefix}
	if row.UID != "" {
		streams = append(streams, orderLogStreamUIDPrefix+row.UID)
	}
	if row.OID != "" {
		streams = append(streams, orderLogStreamOIDPrefix+row.OID)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	for _, stream := range streams {
		err := client.XAdd(ctx, &redis.XAddArgs{
			Stream: stream,
			ID:     streamID,
			MaxLen: orderLogStreamMaxLen(stream),
			Approx: true,
			Values: map[string]interface{}{"data": string(raw)},
		}).Err()

		if err != nil && !strings.Contains(err.Error(), "equal or smaller") {
			SyncLog.With("task_type", "order_sync").Warnf("[OrderLogSSE] 写入 Redis Stream 失败 stream=%s id=%s: %v", stream, streamID, err)
		}
	}
}

func orderLogStreamMaxLen(stream string) int64 {
	if stream == orderLogStreamAllPrefix {
		return orderLogStreamAllMaxLen
	}
	if strings.HasPrefix(stream, orderLogStreamUIDPrefix) {
		return orderLogStreamUIDMaxLen
	}
	if strings.HasPrefix(stream, orderLogStreamOIDPrefix) {
		return orderLogStreamOIDMaxLen
	}
	return orderLogStreamUIDMaxLen
}

// ================================
// 数据模型
// ================================

type OrderLogRow struct {
	ID       int64  `db:"id" json:"id"`
	OID      string `db:"oid" json:"oid"`
	UID      string `db:"uid" json:"uid"`
	Remarks  string `db:"remarks" json:"remarks"`
	CreateAt string `db:"created_at" json:"created_at"`
}

func (r *OrderLogRow) ToOrderLogResp() map[string]any {
	level := "INFO"
	msg := r.Remarks
	if strings.Contains(msg, "错误") ||
		strings.Contains(msg, "异常") ||
		strings.Contains(msg, "失败") ||
		strings.Contains(msg, "未激活") ||
		strings.Contains(msg, "缺失") ||
		strings.Contains(msg, "缺少") {
		level = "ERROR"
	}
	return map[string]any{
		"id":        r.ID,
		"timestamp": r.CreateAt,
		"level":     level,
		"orderId":   r.OID,
		"message":   msg,
	}
}

// ================================
// 辅助查询函数：分批查库，不再固定只取最近 1000 条
// ================================

func fetchLogsByOrderId(uid, orderId string, sinceID int64, limit int) ([]OrderLogRow, error) {
	if limit <= 0 {
		limit = orderLogSSEPageSize
	}
	var rows []OrderLogRow
	err := db.Select(&rows,
		"SELECT id, oid, uid, remarks, created_at FROM lc_study_order_logs "+
			"WHERE oid = ? AND uid = ? AND id > ? ORDER BY id ASC LIMIT ?",
		orderId, uid, sinceID, limit)
	return rows, err
}

// fetchLogsByOrderIdAdmin 管理员查看指定订单的所有日志，不限制 uid
func fetchLogsByOrderIdAdmin(orderId string, sinceID int64, limit int) ([]OrderLogRow, error) {
	if limit <= 0 {
		limit = orderLogSSEPageSize
	}
	var rows []OrderLogRow
	err := db.Select(&rows,
		"SELECT id, oid, uid, remarks, created_at FROM lc_study_order_logs "+
			"WHERE oid = ? AND id > ? ORDER BY id ASC LIMIT ?",
		orderId, sinceID, limit)
	return rows, err
}

func fetchLogsByUID(uid string, sinceID int64, limit int) ([]OrderLogRow, error) {
	if limit <= 0 {
		limit = orderLogSSEPageSize
	}
	var rows []OrderLogRow
	err := db.Select(&rows,
		"SELECT id, oid, uid, remarks, created_at FROM lc_study_order_logs "+
			"WHERE uid = ? AND id > ? ORDER BY id ASC LIMIT ?",
		uid, sinceID, limit)
	return rows, err
}

func fetchLogsForSSE(uidStr, orderId string, isAdmin bool, sinceID int64, limit int) ([]OrderLogRow, error) {
	if orderId != "" {
		if isAdmin {
			return fetchLogsByOrderIdAdmin(orderId, sinceID, limit)
		}
		return fetchLogsByOrderId(uidStr, orderId, sinceID, limit)
	}
	if isAdmin {
		var rows []OrderLogRow
		err := db.Select(&rows,
			"SELECT id, oid, uid, remarks, created_at FROM lc_study_order_logs WHERE id > ? ORDER BY id ASC LIMIT ?",
			sinceID, limit)
		return rows, err
	}
	return fetchLogsByUID(uidStr, sinceID, limit)
}

func fetchRecentLogsForSSE(uidStr, orderId string, isAdmin bool, limit int) ([]OrderLogRow, error) {
	if limit <= 0 {
		return nil, nil
	}

	var rows []OrderLogRow
	var err error
	if orderId != "" {
		if isAdmin {
			err = db.Select(&rows,
				"SELECT id, oid, uid, remarks, created_at FROM lc_study_order_logs "+
					"WHERE oid = ? ORDER BY id DESC LIMIT ?",
				orderId, limit)
		} else {
			err = db.Select(&rows,
				"SELECT id, oid, uid, remarks, created_at FROM lc_study_order_logs "+
					"WHERE oid = ? AND uid = ? ORDER BY id DESC LIMIT ?",
				orderId, uidStr, limit)
		}
	} else if isAdmin {
		err = db.Select(&rows,
			"SELECT id, oid, uid, remarks, created_at FROM lc_study_order_logs ORDER BY id DESC LIMIT ?",
			limit)
	} else {
		err = db.Select(&rows,
			"SELECT id, oid, uid, remarks, created_at FROM lc_study_order_logs "+
				"WHERE uid = ? ORDER BY id DESC LIMIT ?",
			uidStr, limit)
	}
	if err != nil {
		return nil, err
	}

	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, nil
}

func orderLogHistoryLimit(r *http.Request) int {
	limit := orderLogInitialTailSize
	if raw := strings.TrimSpace(r.URL.Query().Get("history_limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	if limit < 0 {
		return 0
	}
	if limit > orderLogTailSizeMax {
		return orderLogTailSizeMax
	}
	return limit
}

func sendOrderLogRowsSSE(sw *SSEWriter, rows []OrderLogRow) int64 {
	if len(rows) == 0 {
		return 0
	}

	entries := make([]map[string]any, 0, len(rows))
	lastID := int64(0)
	for _, row := range rows {
		entries = append(entries, row.ToOrderLogResp())
		if row.ID > lastID {
			lastID = row.ID
		}
	}
	sw.EventWithID(strconv.FormatInt(lastID, 10), "message", map[string]any{
		"entries": entries,
	})
	return lastID
}

func sendOrderLogRowsFromDB(sw *SSEWriter, uidStr, orderId string, isAdmin bool, lastSentID int64) (int64, error) {
	for {
		rows, err := fetchLogsForSSE(uidStr, orderId, isAdmin, lastSentID, orderLogSSEPageSize)
		if err != nil {
			return lastSentID, err
		}
		if len(rows) == 0 {
			return lastSentID, nil
		}
		pushRows := make([]OrderLogRow, 0, len(rows))
		for _, row := range rows {
			if !canPushOrderLogRow(row, uidStr, orderId, isAdmin) {
				continue
			}
			pushRows = append(pushRows, row)
		}
		if id := sendOrderLogRowsSSE(sw, pushRows); id > lastSentID {
			lastSentID = id
		}
		if len(rows) < orderLogSSEPageSize {
			return lastSentID, nil
		}
	}
}

func canPushOrderLogRow(row OrderLogRow, uidStr, orderId string, isAdmin bool) bool {
	if orderId != "" && row.OID != orderId {
		return false
	}
	if isAdmin {
		return true
	}
	return row.UID == uidStr
}

func orderLogStreamKey(uidStr, orderId string, isAdmin bool) string {
	if isAdmin && orderId == "" {
		return orderLogStreamAllPrefix
	}
	if orderId != "" {
		return orderLogStreamOIDPrefix + orderId
	}
	return orderLogStreamUIDPrefix + uidStr
}

func readOrderLogStream(ctx context.Context, stream string, lastSentID int64) ([]OrderLogRow, int64, error) {
	client, err := GetRedisClient(RedisDBLogStream)
	if err != nil {
		return nil, lastSentID, err
	}
	streamID := fmt.Sprintf("%d-0", lastSentID)
	streams, err := client.XRead(ctx, &redis.XReadArgs{
		Streams: []string{stream, streamID},
		Count:   orderLogSSEPageSize,
		Block:   2 * time.Second,
	}).Result()
	if errors.Is(err, redis.Nil) {
		return nil, lastSentID, nil
	}
	if err != nil {
		return nil, lastSentID, err
	}

	var rows []OrderLogRow
	newLastID := lastSentID
	for _, st := range streams {
		for _, msg := range st.Messages {
			raw, _ := msg.Values["data"].(string)
			if raw == "" {
				continue
			}
			var row OrderLogRow
			if err := json.Unmarshal([]byte(raw), &row); err != nil {
				continue
			}
			if row.ID <= lastSentID {
				continue
			}
			rows = append(rows, row)
			if row.ID > newLastID {
				newLastID = row.ID
			}
		}
	}
	return rows, newLastID, nil
}

// ================================
// SSE Handler：DB 最近历史 + Redis Stream 实时续传
// ================================

func orderLogsStreamHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	uidStr := fmt.Sprintf("%d", uid)
	orderId := strings.TrimSpace(r.URL.Query().Get("orderId"))

	userInfo, _ := queryUserInfoByUID(uid)
	isAdmin := hasRole(userInfo["roles"], "role_admin")
	streamOrderLogs(w, r, uidStr, orderId, isAdmin)
}

func streamOrderLogs(w http.ResponseWriter, r *http.Request, uidStr, orderId string, isAdmin bool) {
	sw, err := NewSSEWriter(w)
	if err != nil {
		http.Error(w, "SSE not supported", http.StatusInternalServerError)
		return
	}

	lastSentID := int64(0)
	if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			lastSentID = n
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("since_id")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			lastSentID = n
		}
	}

	sw.Event("connected", map[string]interface{}{
		"connected": true,
		"last_id":   lastSentID,
	})

	if lastSentID > 0 {
		// Reconnects with a cursor still backfill missed rows.
		lastSentID, err = sendOrderLogRowsFromDB(sw, uidStr, orderId, isAdmin, lastSentID)
		if err != nil {
			sw.Error(err.Error())
		}
	} else if orderId != "" {
		// A specific order lookup should show every persisted DB log for that order.
		lastSentID, err = sendOrderLogRowsFromDB(sw, uidStr, orderId, isAdmin, 0)
		if err != nil {
			sw.Error(err.Error())
		}
	} else {
		// First open shows only the latest tail, then continues from the newest ID.
		rows, dbErr := fetchRecentLogsForSSE(uidStr, orderId, isAdmin, orderLogHistoryLimit(r))
		if dbErr != nil {
			sw.Error(dbErr.Error())
		} else if id := sendOrderLogRowsSSE(sw, rows); id > 0 {
			lastSentID = id
		}
	}

	stream := orderLogStreamKey(uidStr, orderId, isAdmin)
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		rows, newLastID, streamErr := readOrderLogStream(readCtx, stream, lastSentID)
		cancel()
		if streamErr != nil && !errors.Is(streamErr, context.Canceled) && !errors.Is(streamErr, context.DeadlineExceeded) {
			sw.Error(streamErr.Error())
			time.Sleep(time.Second)
		}
		pushRows := make([]OrderLogRow, 0, len(rows))
		for _, row := range rows {
			if !canPushOrderLogRow(row, uidStr, orderId, isAdmin) {
				continue
			}
			pushRows = append(pushRows, row)
		}
		if id := sendOrderLogRowsSSE(sw, pushRows); id > lastSentID {
			lastSentID = id
		}
		if newLastID > lastSentID {
			lastSentID = newLastID
		}

		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			// 心跳时再查一次数据库 id > lastSentID，兜底 Redis 瞬时失败或旧代码未写 Stream 的情况。
			if nextID, dbErr := sendOrderLogRowsFromDB(sw, uidStr, orderId, isAdmin, lastSentID); dbErr == nil {
				lastSentID = nextID
			}
			sw.KeepAlive()
		default:
		}
	}
}
