package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	json "github.com/json-iterator/go"
	"github.com/redis/go-redis/v9"
)

// Redis 业务分区：Redis 连接信息只从 .env 读取，具体业务使用哪个 DB 固定写在代码里。
// 0 保留给默认杂项；12 已被订单同步延迟队列使用。
const (
	RedisDBAuthSecurity    = 1  // 登录、验证码、RefreshToken、2FA、防刷
	RedisDBUserRuntime     = 2  // 用户资料、用户活动、对接鉴权、用户加价、IP 归属地
	RedisDBConfigTpl       = 3  // 系统配置、API 模板、货源配置、字典
	RedisDBCatalog         = 4  // 商品 Class、分类、等级、菜单等基础资料
	RedisDBQueryMall       = 5  // 查课结果、商城配置
	RedisDBPledge          = 6  // 质押相关缓存
	RedisDBOrderAPI        = 7  // API 查单短缓存、订单日志/SSE 触发缓存
	RedisDBMiscRuntime     = 8  // COP、统计、聊天、嵌入 JSON 等低频缓存
	RedisDBLogStream       = 9  // SSE 日志流、Redis Stream 持久日志推送
	RedisDBDistributedLock = 10 // 分布式锁、防重入状态
	RedisDBOrderSubmit     = 11 // 自动推单重试状态
)

const (
	CacheDefaultTTL time.Duration = 0
	CacheNoTTL      time.Duration = -1
)

const redisCacheOpTimeout = 800 * time.Millisecond

type RedisCacheItem[K comparable, V any] struct {
	key       K
	value     V
	expiresAt time.Time
}

func (i *RedisCacheItem[K, V]) Key() K {
	return i.key
}

func (i *RedisCacheItem[K, V]) Value() V {
	return i.value
}

func (i *RedisCacheItem[K, V]) ExpiresAt() time.Time {
	return i.expiresAt
}

type RedisJSONCache[K comparable, V any] struct {
	db         int
	prefix     string
	defaultTTL time.Duration
	mu         sync.RWMutex
	onInsert   []func(context.Context, *RedisCacheItem[K, V])
}

func NewRedisJSONCache[K comparable, V any](db int, prefix string, defaultTTL time.Duration) *RedisJSONCache[K, V] {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		panic("redis cache prefix cannot be empty")
	}
	if !strings.HasSuffix(prefix, ":") {
		prefix += ":"
	}
	return &RedisJSONCache[K, V]{
		db:         db,
		prefix:     prefix,
		defaultTTL: defaultTTL,
	}
}

func (c *RedisJSONCache[K, V]) Has(key K) bool {
	return c.Get(key) != nil
}

func (c *RedisJSONCache[K, V]) Get(key K) *RedisCacheItem[K, V] {
	client, err := GetRedisClient(c.db)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisCacheOpTimeout)
	defer cancel()

	raw, err := client.Get(ctx, c.redisKey(key)).Bytes()
	if err != nil {
		return nil
	}
	var value V
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil
	}
	return &RedisCacheItem[K, V]{
		key:   key,
		value: value,
	}
}

// Take 原子地读取并删除 key（Redis GETDEL）。并发消费同一 key 时只有一个调用能拿到值。
func (c *RedisJSONCache[K, V]) Take(key K) *RedisCacheItem[K, V] {
	client, err := GetRedisClient(c.db)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisCacheOpTimeout)
	defer cancel()

	raw, err := client.GetDel(ctx, c.redisKey(key)).Bytes()
	if err != nil {
		return nil
	}
	var value V
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil
	}
	return &RedisCacheItem[K, V]{key: key, value: value}
}

func (c *RedisJSONCache[K, V]) Set(key K, value V, ttl time.Duration) {
	client, err := GetRedisClient(c.db)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisCacheOpTimeout)
	defer cancel()

	raw, err := json.Marshal(value)
	if err != nil {
		return
	}
	redisTTL := c.normalizeTTL(ttl)
	if err := client.Set(ctx, c.redisKey(key), raw, redisTTL).Err(); err != nil {
		return
	}
	c.fireInsertion(ctx, &RedisCacheItem[K, V]{
		key:       key,
		value:     value,
		expiresAt: expiresAtFromTTL(redisTTL),
	})
}

func (c *RedisJSONCache[K, V]) Delete(key K) {
	client, err := GetRedisClient(c.db)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisCacheOpTimeout)
	defer cancel()
	_ = client.Del(ctx, c.redisKey(key)).Err()
}

func (c *RedisJSONCache[K, V]) DeleteAll() {
	client, err := GetRedisClient(c.db)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c.scanKeys(ctx, client, func(keys []string) bool {
		if len(keys) > 0 {
			_ = client.Del(ctx, keys...).Err()
		}
		return true
	})
}

func (c *RedisJSONCache[K, V]) Items() map[K]*RedisCacheItem[K, V] {
	items := make(map[K]*RedisCacheItem[K, V])
	client, err := GetRedisClient(c.db)
	if err != nil {
		return items
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c.scanKeys(ctx, client, func(keys []string) bool {
		values, err := client.MGet(ctx, keys...).Result()
		if err != nil {
			return true
		}
		for i, redisKey := range keys {
			logicalKeyRaw := strings.TrimPrefix(redisKey, c.prefix)
			logicalKey, ok := parseRedisCacheKey[K](logicalKeyRaw)
			if !ok {
				continue
			}
			raw, ok := values[i].(string)
			if !ok {
				continue
			}
			var value V
			if err := json.Unmarshal([]byte(raw), &value); err != nil {
				continue
			}
			items[logicalKey] = &RedisCacheItem[K, V]{
				key:   logicalKey,
				value: value,
			}
		}
		return true
	})
	return items
}

func (c *RedisJSONCache[K, V]) Range(fn func(item *RedisCacheItem[K, V]) bool) {
	if fn == nil {
		return
	}
	client, err := GetRedisClient(c.db)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	keepGoing := true
	c.scanKeys(ctx, client, func(keys []string) bool {
		values, err := client.MGet(ctx, keys...).Result()
		if err != nil {
			return true
		}
		for i, redisKey := range keys {
			logicalKeyRaw := strings.TrimPrefix(redisKey, c.prefix)
			logicalKey, ok := parseRedisCacheKey[K](logicalKeyRaw)
			if !ok {
				continue
			}

			raw, ok := values[i].(string)
			if !ok {
				continue
			}

			var value V
			if err := json.Unmarshal([]byte(raw), &value); err != nil {
				continue
			}

			if !fn(&RedisCacheItem[K, V]{key: logicalKey, value: value}) {
				keepGoing = false
				return false
			}
		}
		return keepGoing
	})
}

func (c *RedisJSONCache[K, V]) OnInsertion(fn func(context.Context, *RedisCacheItem[K, V])) {
	if fn == nil {
		return
	}
	c.mu.Lock()
	c.onInsert = append(c.onInsert, fn)
	c.mu.Unlock()
}

func (c *RedisJSONCache[K, V]) DeleteByPrefix(logicalPrefix string) {
	client, err := GetRedisClient(c.db)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pattern := c.prefix + logicalPrefix + "*"
	var cursor uint64
	for {
		keys, next, err := client.Scan(ctx, cursor, pattern, 500).Result()
		if err != nil {
			return
		}
		if len(keys) > 0 {
			_ = client.Del(ctx, keys...).Err()
		}
		cursor = next
		if cursor == 0 {
			return
		}
	}
}

func (c *RedisJSONCache[K, V]) redisKey(key K) string {
	return c.prefix + fmt.Sprint(key)
}

func (c *RedisJSONCache[K, V]) normalizeTTL(ttl time.Duration) time.Duration {
	if ttl == CacheDefaultTTL {
		ttl = c.defaultTTL
	}
	if ttl == CacheNoTTL || ttl < 0 {
		return 0
	}
	return ttl
}

func (c *RedisJSONCache[K, V]) scanKeys(ctx context.Context, client *redis.Client, fn func(keys []string) bool) {
	var cursor uint64
	for {
		keys, next, err := client.Scan(ctx, cursor, c.prefix+"*", 500).Result()
		if err != nil {
			return
		}
		if len(keys) > 0 && !fn(keys) {
			return
		}
		cursor = next
		if cursor == 0 {
			return
		}
	}
}
func (c *RedisJSONCache[K, V]) expiresAt(ctx context.Context, client *redis.Client, key K) time.Time {
	ttl, err := client.PTTL(ctx, c.redisKey(key)).Result()
	if err != nil || ttl <= 0 {
		return time.Time{}
	}
	return time.Now().Add(ttl)
}

func expiresAtFromTTL(ttl time.Duration) time.Time {
	if ttl <= 0 {
		return time.Time{}
	}
	return time.Now().Add(ttl)
}
func (c *RedisJSONCache[K, V]) fireInsertion(ctx context.Context, item *RedisCacheItem[K, V]) {
	c.mu.RLock()
	callbacks := append([]func(context.Context, *RedisCacheItem[K, V]){}, c.onInsert...)
	c.mu.RUnlock()
	for _, fn := range callbacks {
		fn(ctx, item)
	}
}

func parseRedisCacheKey[K comparable](s string) (K, bool) {
	var zero K
	switch any(zero).(type) {
	case string:
		return any(s).(K), true
	case int:
		v, err := strconv.Atoi(s)
		if err != nil {
			return zero, false
		}
		return any(v).(K), true
	case int64:
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return zero, false
		}
		return any(v).(K), true
	default:
		return zero, false
	}
}

func redisCacheErr(err error) error {
	if err == nil || errors.Is(err, redis.Nil) {
		return nil
	}
	return err
}

func redisAtomicFixedWindowIncr(cache *RedisJSONCache[string, int], key string, ttl time.Duration) (int64, error) {
	if cache == nil {
		return 0, errors.New("redis cache is nil")
	}

	client, err := GetRedisClient(cache.db)
	if err != nil {
		return 0, err
	}

	ttl = cache.normalizeTTL(ttl)
	if ttl <= 0 {
		ttl = time.Minute
	}

	ctx, cancel := context.WithTimeout(context.Background(), redisCacheOpTimeout)
	defer cancel()

	redisKey := cache.redisKey(key)
	script := `
local n = redis.call("INCR", KEYS[1])
if n == 1 then
	redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return n
`

	return client.Eval(ctx, script, []string{redisKey}, int64(ttl/time.Millisecond)).Int64()
}

func redisAtomicFixedWindowAllow(cache *RedisJSONCache[string, int], key string, limit int64, ttl time.Duration) (bool, int64, error) {
	n, err := redisAtomicFixedWindowIncr(cache, key, ttl)
	if err != nil {
		return true, 0, err
	}
	return n <= limit, n, nil
}

func redisAtomicFixedWindowValue(cache *RedisJSONCache[string, int], key string) (int64, error) {
	if cache == nil {
		return 0, errors.New("redis cache is nil")
	}

	client, err := GetRedisClient(cache.db)
	if err != nil {
		return 0, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), redisCacheOpTimeout)
	defer cancel()

	raw, err := client.Get(ctx, cache.redisKey(key)).Result()
	if err != nil {
		return 0, err
	}

	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, err
	}
	return n, nil
}
