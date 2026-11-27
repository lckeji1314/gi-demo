package main

import (
	"fmt"
	"time"
)

// ================================

// generateQueryCacheKey 生成查课缓存 key（可读版本，用于前缀匹配）
// 返回格式：uid_cid_userinfo
func generateQueryCacheKey(uid int64, cid, userinfo string) string {
	return fmt.Sprintf("%d_%s_%s", uid, cid, userinfo)
}

// QueryCourseCache 查课结果缓存
// key: "cid_userinfo" 格式，value: 查课结果 ([]map[string]interface{})
var QueryCourseCache = NewRedisJSONCache[string, []map[string]interface{}](RedisDBQueryMall, "query_course", 5*time.Minute)

// getQueryCourseCache 获取查课缓存
// 返回缓存值、是否存在以及错误
func getQueryCourseCache(key string) ([]map[string]interface{}, bool) {
	if item := QueryCourseCache.Get(key); item != nil {
		return item.Value(), true
	}
	return nil, false
}

// setQueryCourseCache 设置查课缓存
// ttl 参数为空时使用默认 TTL（5分钟）
func setQueryCourseCache(key string, data []map[string]interface{}, ttl time.Duration) {
	if ttl <= 0 {
		ttl = CacheDefaultTTL
	}
	QueryCourseCache.Set(key, data, ttl)
}

// InvalidateUserQueryCourseCache 清除指定用户的所有查课缓存
// 使用前缀匹配：key 格式为 uid_cid_userinfo
func InvalidateUserQueryCourseCache(uid int64) {
	QueryCourseCache.DeleteByPrefix(fmt.Sprintf("%d_", uid))
}
