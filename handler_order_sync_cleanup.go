package main

import (
	"context"
	"encoding/json"
	"strings"
)

// syncRemoveOrderFromRedis 从 Redis 传送带中彻底移除订单
// 应在删除订单时调用，避免产生孤儿条目
func syncRemoveOrderFromRedis(ctx context.Context, oid string) error {
	oid = strings.TrimSpace(oid)
	if oid == "" || syncRedis == nil {
		return nil
	}

	pipe := syncRedis.Pipeline()
	// 1. 删除订单快照
	pipe.Del(ctx, syncRedisItemKey(oid))
	// 2. 从循环队列中移除
	pipe.LRem(ctx, syncRedisLoopKey, 0, oid)
	// 3. 从处理中队列移除（如果正在被处理）
	pipe.LRem(ctx, syncRedisProcessingKey, 0, oid)
	// 4. 删除冷却罩
	pipe.Del(ctx, syncCooldownKey(oid))
	// 5. 删除租约（如果存在）
	pipe.Del(ctx, syncLeaseKey(oid))

	_, err := pipe.Exec(ctx)
	return err
}

// syncBatchRemoveOrdersFromRedis 批量移除订单
func syncBatchRemoveOrdersFromRedis(ctx context.Context, oids []string) error {
	if len(oids) == 0 || syncRedis == nil {
		return nil
	}

	pipe := syncRedis.Pipeline()
	for _, oid := range oids {
		oid = strings.TrimSpace(oid)
		if oid == "" {
			continue
		}
		pipe.Del(ctx, syncRedisItemKey(oid))
		pipe.LRem(ctx, syncRedisLoopKey, 0, oid)
		pipe.LRem(ctx, syncRedisProcessingKey, 0, oid)
		pipe.Del(ctx, syncCooldownKey(oid))
		pipe.Del(ctx, syncLeaseKey(oid))
	}

	_, err := pipe.Exec(ctx)
	return err
}

// syncUpdateOrderYidInRedis 更新 Redis 快照中的 yid
// 应在补录 yid 时调用，避免传送带中的订单继续用空 yid 请求上游
func syncUpdateOrderYidInRedis(ctx context.Context, oid string, newYid string) error {
	oid = strings.TrimSpace(oid)
	newYid = strings.TrimSpace(newYid)
	if oid == "" || syncRedis == nil {
		return nil
	}

	// 检查快照是否存在
	itemKey := syncRedisItemKey(oid)
	exists, err := syncRedis.Exists(ctx, itemKey).Result()
	if err != nil || exists == 0 {
		// 快照不存在，无需更新（可能订单未入队，或已经出队）
		return err
	}

	// 加载现有快照
	itemJSON, err := syncRedis.Get(ctx, itemKey).Result()
	if err != nil {
		return err
	}

	var item OrderSyncRedisItem
	if err := json.Unmarshal([]byte(itemJSON), &item); err != nil {
		return err
	}

	// 更新 yid
	if item.Task != nil {
		item.Task.Yid = newYid
	}
	if item.Old != nil {
		item.Old.Yid = newYid
	}

	// 写回 Redis（保持原有 TTL，如果有的话）
	ttl, _ := syncRedis.TTL(ctx, itemKey).Result()
	updatedJSON, err := json.Marshal(&item)
	if err != nil {
		return err
	}

	if ttl > 0 {
		return syncRedis.Set(ctx, itemKey, updatedJSON, ttl).Err()
	}
	return syncRedis.Set(ctx, itemKey, updatedJSON, 0).Err()
}
