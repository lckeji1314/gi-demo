package main

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
)

// ================================
// 数据模型
// ================================

// ================================
// 配置处理器
// ================================

// getConfigListHandler 获取系统所有配置列表 [GET] /api/system/config/getList
func getConfigListHandler(w http.ResponseWriter, r *http.Request) {
	var configs []ConfigRow

	ctx := r.Context()
	err := db.SelectContext(ctx, &configs, "SELECT config_key, config_value FROM lc_study_config")
	if err != nil {
		select {
		case <-ctx.Done():
			sendError(w, "请求已超时", 408)
		default:
			sendError(w, "查询配置失败", 500)
		}
		return
	}

	if configs == nil {
		configs = []ConfigRow{}
	}
	for i := range configs {
		// 密钥类配置只回显"是否已配置"，绝不把明文发回前端。
		if configs[i].ConfigKey == "turnstile_secret_key" || configs[i].ConfigKey == s3ConfigKeySecretKey {
			configs[i].Configured = strings.TrimSpace(configs[i].ConfigValue) != ""
			configs[i].ConfigValue = ""
		}
	}

	sendSuccess(w, configs, "查询成功")
}

// getPublicCustomAssetsHandler 返回前端运行所需的自定义 CSS/JS。
// 仅暴露明确的 custom_* 配置，避免将后台敏感配置发送给未登录用户。
func getPublicCustomAssetsHandler(w http.ResponseWriter, r *http.Request) {
	var configs []ConfigRow
	err := db.SelectContext(r.Context(), &configs,
		"SELECT config_key, config_value FROM lc_study_config WHERE config_key IN ('custom_css', 'custom_js')")
	if err != nil {
		sendError(w, "读取自定义资源失败", 500)
		return
	}
	if configs == nil {
		configs = []ConfigRow{}
	}
	sendSuccess(w, configs, "查询成功")
}

// updateConfigBatchHandler 批量更新系统配置 [POST] /api/system/config/updateBatch
func updateConfigBatchHandler(w http.ResponseWriter, r *http.Request) {
	var items []ConfigRow

	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&items); err != nil {
		sendError(w, "请求体解析失败", 400)
		return
	}

	if len(items) == 0 {
		sendError(w, "没有要更新的配置项", 400)
		return
	}

	ctx := r.Context()
	ipLocationConfigChanged := false
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var err error
		items, err = prepareTurnstileConfigUpdate(ctx, tx, items)
		if err != nil {
			return err
		}
		items, err = prepareS3ConfigUpdate(ctx, tx, items)
		if err != nil {
			return err
		}
		stmt, err := tx.PrepareContext(ctx,
			"INSERT INTO lc_study_config (config_key, config_value) VALUES (?, ?) ON DUPLICATE KEY UPDATE config_value = ?")
		if err != nil {
			return fmt.Errorf("准备SQL语句失败: %v", err)
		}
		defer stmt.Close()

		for _, it := range items {
			key := CleanStr(it.ConfigKey)
			val := CleanStr(it.ConfigValue)

			if key == "" {
				return fmt.Errorf("配置键名不能为空")
			}
			if key == "captcha_type" && val != "slide" && val != "click" && val != "rotate" && val != "turnstile" {
				return fmt.Errorf("验证码类型仅支持 slide、click、rotate、turnstile")
			}
			if key == "captcha_trigger_failures" {
				n, parseErr := strconv.Atoi(strings.TrimSpace(val))
				if parseErr != nil || n < 0 || n > loginCaptchaMaxThreshold {
					return fmt.Errorf("验证码触发次数必须是 0 到 %d 之间的整数", loginCaptchaMaxThreshold)
				}
			}
			if key == "usdt_rate" {
				rate, parseErr := strconv.ParseFloat(strings.TrimSpace(val), 64)
				if parseErr != nil || math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 {
					return fmt.Errorf("USDT汇率必须是大于0的数字")
				}
			}
			if (key == "custom_css" || key == "custom_js") && len(val) > 256*1024 {
				return fmt.Errorf("%s 内容不能超过 256KB", key)
			}
			if err := validateIPLocationConfigValue(key, val); err != nil {
				return err
			}

			if _, err := stmt.ExecContext(ctx, key, val, val); err != nil {
				return fmt.Errorf("保存配置[%s]失败: %v", key, err)
			}

			if isIPLocationConfigKey(key) {
				ipLocationConfigChanged = true
			}
		}
		return nil
	})

	if err != nil {
		if strings.Contains(err.Error(), "Turnstile") || strings.Contains(err.Error(), "S3") || strings.Contains(err.Error(), "存储桶") || strings.Contains(err.Error(), "为空") || strings.Contains(err.Error(), "验证码类型仅支持") || strings.Contains(err.Error(), "验证码触发次数") || strings.Contains(err.Error(), "IP归属地") || strings.Contains(err.Error(), "USDT汇率") || strings.Contains(err.Error(), "不能超过 256KB") {
			sendClientSafeError(w, err, "操作失败", 400)
		} else {
			sendError(w, "保存配置失败，请稍后重试", 500)
		}
		return
	}
	// Invalidate after commit so readers cannot refill the cache with old settings.
	for _, item := range items {
		deleteCachedConfig(CleanStr(item.ConfigKey))
	}

	if ipLocationConfigChanged {
		ipLocationCache.DeleteAll()
	}
	// 只有本次提交确实包含 S3 配置项时才需要丢弃缓存，避免无关配置保存
	// 也把进程内快照清空、下一次上传少读 9 个配置项。
	for _, item := range items {
		if strings.HasPrefix(CleanStr(item.ConfigKey), "s3_") {
			invalidateS3Client()
			break
		}
	}
	InvalidateDictDataCache()
	sendSuccess(w, nil, "保存成功")
}
