package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

// ================================
// 货源敏感字段 AES-GCM 加解密
// 密文格式: Base64(Nonce[12字节] + 实际密文)
// 不依赖数据库现有 iv 字段，每次加密随机生成 Nonce
// ================================

// huoyuanAesKey 货源加密专用密钥（32字节，对应 AES-256）
// 启动时从环境变量 HUOYUAN_AES_KEY 加载
var huoyuanAesKey []byte

// InitHuoyuanAesKey 初始化货源 AES 密钥（启动时由 main.go 调用一次）
// 支持两种格式:
//   - 32字符明文字符串（直接作为密钥）
//   - 任意长度字符串（内部用 SHA256 派生为 32 字节）
func InitHuoyuanAesKey(key string) error {
	if key == "" {
		return errors.New("货源 AES 密钥未配置，请设置 HUOYUAN_AES_KEY 环境变量")
	}
	if len(key) == 32 {
		huoyuanAesKey = []byte(key)
	} else {
		hash := sha256.Sum256([]byte(key))
		huoyuanAesKey = hash[:]
	}
	return nil
}

// huoyuanEncrypt 对单个敏感字段执行 AES-GCM 加密，返回 Base64(Nonce + Ciphertext)
// plaintext 为空时返回空字符串（方便业务判断跳过加密）
func huoyuanEncrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if huoyuanAesKey == nil {
		return "", errors.New("货源 AES 密钥未初始化，请先调用 InitHuoyuanAesKey")
	}

	block, err := aes.NewCipher(huoyuanAesKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, gcm.NonceSize()) // 12 字节
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// huoyuanDecrypt 解密 AES-GCM 加密的字段
// ciphertext 为空时返回空字符串（兼容解密前的老数据或空字段）
func huoyuanDecrypt(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if huoyuanAesKey == nil {
		return "", errors.New("货源 AES 密钥未初始化，请先调用 InitHuoyuanAesKey")
	}

	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("base64 解码失败: %w", err)
	}

	block, err := aes.NewCipher(huoyuanAesKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", errors.New("密文长度非法（少于 Nonce 长度）")
	}

	nonce, cipherData := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, cipherData, nil)
	if err != nil {
		return "", fmt.Errorf("AES-GCM 解密失败，可能是密钥不匹配: %w", err)
	}
	return string(plaintext), nil
}

// EncryptHuoyuanFields 批量加密货源敏感字段（url, user, pass）
// 返回加密后的新 HuoyuanRow，原始字段被替换为密文
// 业务在 Insert/Update 前调用此方法
func EncryptHuoyuanFields(row *HuoyuanRow) error {
	var err error
	if row.URL != "" {
		row.URL, err = huoyuanEncrypt(row.URL)
		if err != nil {
			return fmt.Errorf("加密 url 字段失败: %w", err)
		}
	}
	if row.User != "" {
		row.User, err = huoyuanEncrypt(row.User)
		if err != nil {
			return fmt.Errorf("加密 user 字段失败: %w", err)
		}
	}
	if row.Pass != "" {
		row.Pass, err = huoyuanEncrypt(row.Pass)
		if err != nil {
			return fmt.Errorf("加密 pass 字段失败: %w", err)
		}
	}
	return nil
}

// DecryptHuoyuanFields 批量解密货源敏感字段（url, user, pass）
// 返回解密后的新 HuoyuanRow，原始密文字段被替换为明文
// 业务在 Select/查库后调用此方法
func DecryptHuoyuanFields(row *HuoyuanRow) error {
	var err error
	if row.URL != "" {
		row.URL, err = huoyuanDecrypt(row.URL)
		if err != nil {
			return fmt.Errorf("解密 url 字段失败: %w", err)
		}
	}
	if row.User != "" {
		row.User, err = huoyuanDecrypt(row.User)
		if err != nil {
			return fmt.Errorf("解密 user 字段失败: %w", err)
		}
	}
	if row.Pass != "" {
		row.Pass, err = huoyuanDecrypt(row.Pass)
		if err != nil {
			return fmt.Errorf("解密 pass 字段失败: %w", err)
		}
	}
	return nil
}
