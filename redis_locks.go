package main

import (
	"context"
	"fmt"
	"os"
	"time"
)

const redisLockReleaseScript = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("DEL", KEYS[1])
end
return 0
`

const redisLockRenewScript = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("PEXPIRE", KEYS[1], ARGV[2])
end
return 0
`

// acquireRedisLock 使用 Redis SET NX PX 实现进程/多实例都可用的防重入锁。
// 返回的 release 必须调用；内部会定时续期，避免长任务运行时锁过期后被重复执行。
func acquireRedisLock(ctx context.Context, key string, ttl time.Duration) (release func(), ok bool) {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}

	client, err := GetRedisClient(RedisDBDistributedLock)
	if err != nil {
		SyncLog.Warnf("[RedisLock] Redis不可用，无法获取锁 key=%s: %v", key, err)
		return nil, false
	}

	token := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	locked, err := client.SetNX(ctx, key, token, ttl).Result()
	if err != nil {
		SyncLog.Warnf("[RedisLock] 获取锁失败 key=%s: %v", key, err)
		return nil, false
	}
	if !locked {
		return nil, false
	}

	stopRenew := make(chan struct{})
	doneRenew := make(chan struct{})
	go func() {
		defer close(doneRenew)
		interval := ttl / 3
		if interval < 10*time.Second {
			interval = 10 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopRenew:
				return
			case <-ticker.C:
				renewCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = client.Eval(renewCtx, redisLockRenewScript, []string{key}, token, int64(ttl/time.Millisecond)).Err()
				cancel()
			}
		}
	}()

	released := false
	return func() {
		if released {
			return
		}
		released = true
		close(stopRenew)
		<-doneRenew
		releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = client.Eval(releaseCtx, redisLockReleaseScript, []string{key}, token).Err()
	}, true
}
