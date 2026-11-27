package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
)

// ================================
// 数据库连接与初始化
// ================================

// 全局数据库连接（sqlx 扩展版）
var db *loggedDB

// getDatabaseConfig 从环境变量获取数据库配置
func getDatabaseConfig() DatabaseConfig {
	config := DatabaseConfig{
		Host:     getEnv("DB_HOST", ""),
		Username: getEnv("DB_USER", ""),
		Password: getEnv("DB_PASSWORD", ""),
		Database: getEnv("DB_NAME", ""),
	}

	// 解析端口（强制要求配置）
	portStr := getEnv("DB_PORT", "")
	if portStr == "" {
		log.Fatal("错误: 必须设置环境变量 DB_PORT")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		log.Fatal("错误: DB_PORT 必须是有效的数字")
	}
	config.Port = port

	// 检查所有必需的数据库配置
	if config.Host == "" {
		log.Fatal("错误: 必须设置环境变量 DB_HOST")
	}
	if config.Username == "" {
		log.Fatal("错误: 必须设置环境变量 DB_USER")
	}
	if config.Database == "" {
		log.Fatal("错误: 必须设置环境变量 DB_NAME")
	}

	return config
}

// getEnv 获取环境变量，如果不存在返回默认值
func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// sanitizeDSN 脱敏 DSN，密码部分替换为 "***"，防止日志/错误泄露敏感信息
func sanitizeDSN(dsn string) string {
	re := regexp.MustCompile(`:[^@]+@`)
	return re.ReplaceAllString(dsn, ":***@")
}

// maskDSNError 用脱敏后的 DSN 替换错误消息中可能残留的明文 DSN
func maskDSNError(dsn, errMsg string) string {
	if dsn == "" {
		return errMsg
	}
	return strings.ReplaceAll(errMsg, dsn, sanitizeDSN(dsn))
}

// initDatabase 初始化数据库连接
func initDatabase() error {
	config := getDatabaseConfig()

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=utf8mb4&parseTime=True&loc=Local&timeout=10s&readTimeout=30s&writeTimeout=30s",
		config.Username,
		config.Password,
		config.Host,
		config.Port,
		config.Database)

	rawDB, err := sqlx.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("failed to open database: %v", maskDSNError(dsn, err.Error()))
	}
	db = &loggedDB{DB: rawDB}

	// 设置连接池
	// MaxOpenConns 提高到 200，满足高并发需求
	// MaxIdleConns 设置为 MaxOpenConns 的 50%，平衡连接复用与资源占用
	// ConnMaxLifetime 1 小时，定期刷新连接，防止长连接问题
	// ConnMaxIdleTime 5 分钟，释放长时间空闲的连接，减少资源浪费
	db.SetMaxOpenConns(200)
	db.SetMaxIdleConns(100)
	db.SetConnMaxLifetime(time.Hour)
	db.SetConnMaxIdleTime(5 * time.Minute)

	// 测试连接
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("failed to ping database: %v", maskDSNError(dsn, err.Error()))
	}

	log.Println("数据库连接初始化完成 (sqlx)")
	return nil
}
