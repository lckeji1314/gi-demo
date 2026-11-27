package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"
)

// ================================
// 全局预编译正则（避免每次调用时重复编译，造成 CPU 占用峰值）
// ================================

var spaceRe = regexp.MustCompile(`\s+`)
var passwordUpperRe = regexp.MustCompile(`[A-Z]`)
var passwordLowerRe = regexp.MustCompile(`[a-z]`)
var passwordNumberRe = regexp.MustCompile(`[0-9]`)
var passwordSpecialRe = regexp.MustCompile(`[!@#$%^&*()_+\-=\[\]{};':"\\|,.<>\/?]`)

// bcryptCost 全局统一的 bcrypt 计算成本。
// 12 在安全性与登录/改密耗时之间取得平衡（约 250ms/次），
// 既高于库默认值 10，又远低于 14（14 单次约 0.8~1.5s，易被当作 DoS 放大点）。
// 注意：cost 存储在哈希值本身，旧哈希仍按其原始 cost 校验，
// 修改此常量不影响已存在的密码，仅作用于新生成的哈希（注册/改密/重置）。
const bcryptCost = 12
// ================================

// generateRandomString 生成指定长度的随机字符串
// 只包含数字、大写字母、小写字母，不包含特殊符号
func generateRandomString(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	const charsetLen = len(charset)

	// 使用 crypto/rand 生成，如果失败直接 panic，绝不降级为不安全的伪随机
	randomBytes := make([]byte, length)
	if _, err := rand.Read(randomBytes); err != nil {
		// 系统熵池耗尽是严重系统级故障，必须停止服务而不是生成可预测密钥
		panic(fmt.Errorf("crypto/rand failed: %w", err))
	}
	b := make([]byte, length)
	for i := range b {
		b[i] = charset[int(randomBytes[i])%charsetLen]
	}
	return string(b)
}

// generateDockKey 生成32位对接密钥
func generateDockKey() string {
	return generateRandomString(32)
}

// generateDockUid 生成16位对接UID
func generateDockUid() string {
	return generateRandomString(16)
}

// hashSHA256 将字符串进行 SHA-256 哈希，返回小写十六进制字符串
func hashSHA256(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// constantTimeEqual 使用 subtle.ConstantTimeCompare 防止时序攻击的字符串比较
func constantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// validatePasswordStrength 验证密码强度
// 要求：长度>6，包含大小写字母、数字、特殊符号
func validatePasswordStrength(password string) (bool, string) {
	if len(password) < 6 {
		return false, "密码长度不能少于6位"
	}

	hasUpper := passwordUpperRe.MatchString(password)
	hasLower := passwordLowerRe.MatchString(password)
	hasNumber := passwordNumberRe.MatchString(password)
	hasSpecial := passwordSpecialRe.MatchString(password)

	if !hasUpper {
		return false, "密码必须包含大写字母"
	}
	if !hasLower {
		return false, "密码必须包含小写字母"
	}
	if !hasNumber {
		return false, "密码必须包含数字"
	}
	if !hasSpecial {
		return false, "密码必须包含特殊符号 (!@#$%^&*等)"
	}

	return true, ""
}

// getUserByUsername 根据用户名获取用户
func getUserByUsername(username string) (*UserRowDB, error) {
	var u UserRowDB
	err := db.Get(&u, "SELECT uid, user, pass, `dock_key`, google2fa_secret FROM lc_study_user WHERE `user` = ? LIMIT 1", username)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &u, nil
}

// updateUserPassword 更新用户密码
func updateUserPassword(uid int64, hashed []byte) error {
	_, err := db.Exec("UPDATE lc_study_user SET pass = ? WHERE uid = ?", string(hashed), uid)
	return err
}

// updateEndtime 更新用户结束时间
func updateEndtime(uid int64) error {
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	_, err := db.Exec("UPDATE lc_study_user SET endtime = ? WHERE uid = ?", nowStr, uid)
	return err
}
