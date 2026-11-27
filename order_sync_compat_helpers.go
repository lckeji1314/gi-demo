package main

import (
	"context"
	"strings"
	"time"

	json "github.com/json-iterator/go"
)

const orderSyncCacheTTL = 30 * time.Minute

func getOrderSyncCache(oid string) (*OrderSyncPayload, bool) {
	oid = strings.TrimSpace(oid)
	if oid == "" {
		return nil, false
	}

	client, err := GetOrderSyncRedisClient()
	if err != nil || client == nil {
		return nil, false
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	raw, err := client.Get(ctx, orderSyncCacheKey(oid)).Bytes()
	if err != nil {
		return nil, false
	}

	var payload OrderSyncPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, false
	}

	return &payload, true
}

func setOrderSyncCache(oid string, payload *OrderSyncPayload) {
	oid = strings.TrimSpace(oid)
	if oid == "" || payload == nil {
		return
	}

	client, err := GetOrderSyncRedisClient()
	if err != nil || client == nil {
		return
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_ = client.Set(ctx, orderSyncCacheKey(oid), raw, orderSyncCacheTTL).Err()
}

func delOrderSyncCache(oid string) {
	oid = strings.TrimSpace(oid)
	if oid == "" {
		return
	}

	client, err := GetOrderSyncRedisClient()
	if err != nil || client == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_ = client.Del(ctx, orderSyncCacheKey(oid)).Err()
}

func orderSyncCacheKey(oid string) string {
	return "order_sync:batch_cache:" + oid
}
func syncRedisItemKey(oid string) string {
	return syncRedisItemKeyPrefix + strings.TrimSpace(oid)
}
