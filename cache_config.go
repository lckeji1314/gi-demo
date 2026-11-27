package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// ================================
// 配置缓存（Redis缓存，使用 Redis）
// ================================

// configCache 配置项缓存，使用 Redis 存储
// key: config_key, value: string
var configCache = NewRedisJSONCache[string, string](RedisDBConfigTpl, "cfg", 5*time.Minute)

// getCachedConfig 获取缓存的配置值
// 如果缓存命中，返回缓存值；否则返回空字符串并返回 false
func getCachedConfig(key string) (string, bool) {
	if item := configCache.Get(key); item != nil {
		return item.Value(), true
	}
	return "", false
}

// setCachedConfig 设置配置缓存
func setCachedConfig(key string, value string) {
	configCache.Set(key, value, CacheDefaultTTL)
}

// deleteCachedConfig 删除指定配置缓存（用于配置更新时）
func deleteCachedConfig(key string) {
	configCache.Delete(key)
}

// deleteAllCachedConfig 清空所有配置缓存
func deleteAllCachedConfig() {
	configCache.DeleteAll()
}

// GetConfigFromDB 从数据库获取配置值（带缓存 + Singleflight 防缓存击穿）。
// 当缓存失效瞬间有大量并发请求时，Singleflight 确保只有一个请求查库，其余请求共享结果。
func GetConfigFromDB(key string) (string, error) {
	// 先尝试从缓存获取
	if val, ok := getCachedConfig(key); ok {
		return val, nil
	}

	// 缓存未命中，使用 Singleflight 防止并发击穿
	v, err, _ := globalSfg.Do("config:"+key, func() (interface{}, error) {
		// 双重检查缓存（防等待锁期间其他协程已完成写入）
		if val, ok := getCachedConfig(key); ok {
			return val, nil
		}

		var configValue *string
		err := db.Get(&configValue, "SELECT config_value FROM lc_study_config WHERE config_key = ?", key)
		if err != nil {
			if err == sql.ErrNoRows {
				return "", nil
			}
			return nil, err
		}

		val := ""
		if configValue != nil {
			val = *configValue
		}
		if val != "" {
			setCachedConfig(key, val)
		}
		return val, nil
	})

	if err != nil {
		return "", err
	}
	return v.(string), nil
}

// ================================
// API 模板缓存（Redis缓存，使用 Redis）
// ================================

// tplCache API模板缓存，使用 Redis 存储
// key: "hid_action" (如 "wx_create_order")，value: *ApiTemplate
var tplCache = NewRedisJSONCache[string, *ApiTemplate](RedisDBConfigTpl, "tpl", 10*time.Minute)

// GetTemplateCached 获取模板（带缓存）
// key: hid (渠道ID)，action: 操作类型如 "create_order"
func GetTemplateCached(hid, action string) (*ApiTemplate, error) {
	cacheKey := hid + "_" + action

	// 先尝试从缓存获取
	if item := tplCache.Get(cacheKey); item != nil {
		return item.Value(), nil
	}

	// 缓存未命中，从数据库查询
	// 使用 sqlx 结构体映射，指针自动处理 NULL
	var tpl ApiTemplate
	err := db.Get(&tpl, `
		SELECT id, hid, action, method, path, encode,
		params_json, headers_json, resp_map_json, success_rule,
		timeout_ms, retry, enabled
		FROM lc_study_wk_api_tpl
		WHERE hid = ? AND action = ? AND enabled = 1
		LIMIT 1
	`, hid, action)

	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}

	// 写入缓存（克隆一份避免多线程问题）
	tplCopy := tpl
	tplCache.Set(cacheKey, &tplCopy, CacheDefaultTTL)

	return &tpl, nil
}

// InvalidateTemplateCache 使模板缓存失效
// hid: 渠道ID（可选，为空则清除所有）
// action: 操作类型（可选，为空则清除该hid下所有）
func InvalidateTemplateCache(hid, action string) {
	if hid == "" && action == "" {
		// 清除所有模板缓存
		tplCache.DeleteAll()
		return
	}

	if hid != "" && action == "" {
		// 清除该 hid 下所有缓存
		tplCache.DeleteByPrefix(hid + "_")
		return
	}

	// 清除指定缓存
	cacheKey := hid + "_" + action
	tplCache.Delete(cacheKey)
}

// ================================
// GetTemplateByIDCached 通过模板 ID 直接获取模板（带缓存）。
// key: 模板 ID（直接基于 id 查询并缓存，一步到位，不再先查 pt 再查缓存）
func GetTemplateByIDCached(ctx context.Context, id int64) (*ApiTemplate, error) {
	cacheKey := fmt.Sprintf("id:%d", id)
	if item := tplCache.Get(cacheKey); item != nil {
		return item.Value(), nil
	}

	v, err, _ := globalSfg.Do(fmt.Sprintf("tplbyid:%d", id), func() (interface{}, error) {
		if item := tplCache.Get(cacheKey); item != nil {
			return item.Value(), nil
		}
		var tpl ApiTemplate
		err := db.GetContext(ctx, &tpl, `
			SELECT id, hid, action, method, path, encode,
			params_json, headers_json, resp_map_json, success_rule,
			timeout_ms, retry, remark, enabled
			FROM lc_study_wk_api_tpl
			WHERE id = ? LIMIT 1
		`, id)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil, nil
			}
			return nil, err
		}
		tplCopy := tpl
		tplCache.Set(cacheKey, &tplCopy, CacheDefaultTTL)
		return &tpl, nil
	})
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	result, ok := v.(*ApiTemplate)
	if !ok {
		return nil, fmt.Errorf("template cache returned unexpected type %T", v)
	}
	return result, nil
}
