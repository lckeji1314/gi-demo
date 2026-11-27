package main

import "time"

// ================================

// listCache 列表缓存（category/grade 等小表，TTL 5分钟，容量100）
var listCache = NewRedisJSONCache[string, []map[string]interface{}](RedisDBCatalog, "list", 5*time.Minute)

// getCachedList 获取列表缓存
func getCachedList(key string) ([]map[string]interface{}, bool) {
	if item := listCache.Get(key); item != nil {
		return item.Value(), true
	}
	return nil, false
}

// setCachedList 设置列表缓存
func setCachedList(key string, data []map[string]interface{}) {
	listCache.Set(key, data, CacheDefaultTTL)
}

// InvalidateListCache 使列表缓存失效
func InvalidateListCache(key string) {
	listCache.Delete(key)
}
