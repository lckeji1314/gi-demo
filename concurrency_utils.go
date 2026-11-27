package main

import "golang.org/x/sync/singleflight"

// globalSfg 全局 singleflight 组，用于防抖和缓存击穿保护
// Key 格式: "uid:action" 或 "uid:action:paramsHash"
var globalSfg singleflight.Group

// DoWithDebounce 使用 singleflight 进行防抖调用
// key: 防抖 key，建议格式 "uid:action" 或 "uid:action:paramsHash"
// fn: 实际执行的函数
// 返回: result, shared（是否共享了其他请求的结果）, error
func DoWithDebounce(key string, fn func() (interface{}, error)) (interface{}, bool, error) {
	result, err, shared := globalSfg.Do(key, fn)
	return result, shared, err
}
