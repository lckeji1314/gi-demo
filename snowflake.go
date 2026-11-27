package main

import (
	"fmt"
	"sync"
	"time"
)

// SnowflakeGenerator 雪花算法ID生成器
type SnowflakeGenerator struct {
	mu       sync.Mutex
	epoch    int64
	nodeID   int64
	sequence int64
	lastTime int64
}

var globalSnowflake *SnowflakeGenerator

func init() {
	globalSnowflake = &SnowflakeGenerator{
		epoch:  1640995200000, // 2022-01-01
		nodeID: 1,
	}
}

func (s *SnowflakeGenerator) Generate() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UnixMilli()

	if now < s.lastTime {
		time.Sleep(time.Duration(s.lastTime-now) * time.Millisecond)
		now = time.Now().UnixMilli()
	}

	if now == s.lastTime {
		s.sequence = (s.sequence + 1) & 4095
		if s.sequence == 0 {
			for now <= s.lastTime {
				now = time.Now().UnixMilli()
			}
		}
	} else {
		s.sequence = 0
	}

	s.lastTime = now
	id := ((now - s.epoch) << 22) | (s.nodeID << 12) | s.sequence
	return fmt.Sprintf("%d", id)
}

// GenerateOrderID 生成唯一订单号
func GenerateOrderID() string {
	return globalSnowflake.Generate()
}
