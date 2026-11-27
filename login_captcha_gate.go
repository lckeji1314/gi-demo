package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ================================
// 登录验证码按失败次数触发
// ================================
//
// 默认每次登录都要过验证码，对正常用户是额外摩擦。这里改为：
//   - 配置 captcha_trigger_failures = 0 → 保持旧行为，每次都要求；
//   - 配置 N（1~50）→ 同一来源连续失败 N 次后才要求，成功登录后清零。
//
// 计数同时按 IP 和用户名两个维度，任一维度达到阈值即要求验证码：
// 只按 IP 会被共享出口 NAT 误伤，只按用户名会被换 IP 绕过。
//
// Turnstile 不参与门控：它是无感类型，对正常用户没有额外操作成本。

const (
	loginCaptchaDefaultThreshold = 3
	loginCaptchaFailureTTL       = 30 * time.Minute
	loginCaptchaMaxThreshold     = 50
	loginCaptchaFailurePrefix    = "login:captcha_fail"
)

// loginCaptchaThreshold 读取失败触发阈值。未配置时按默认值，越界值钳制到合法区间。
func loginCaptchaThreshold() int {
	raw, err := GetConfigFromDB("captcha_trigger_failures")
	if err != nil {
		return loginCaptchaDefaultThreshold
	}
	return parseLoginCaptchaThreshold(raw)
}

// parseLoginCaptchaThreshold 解析配置值：空值或非法值回落到默认阈值，
// 0 表示"每次都要求验证码"，超过上限按上限处理。
func parseLoginCaptchaThreshold(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return loginCaptchaDefaultThreshold
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return loginCaptchaDefaultThreshold
	}
	if n < 0 {
		return 0
	}
	if n > loginCaptchaMaxThreshold {
		return loginCaptchaMaxThreshold
	}
	return n
}

func loginCaptchaFailureKey(kind, value string) string {
	sum := sha256.Sum256([]byte(kind + "|" + strings.ToLower(strings.TrimSpace(value))))
	return loginCaptchaFailurePrefix + ":" + kind + ":" + hex.EncodeToString(sum[:16])
}

// loginCaptchaFailureCount 返回 IP 与用户名两个维度中较大的失败次数。
func loginCaptchaFailureCount(ip, username string) int {
	best := int64(0)
	if ip != "" {
		if n, err := redisAtomicFixedWindowValue(LoginCaptchaFailCache, loginCaptchaFailureKey("ip", ip)); err == nil && n > best {
			best = n
		}
	}
	if username != "" {
		if n, err := redisAtomicFixedWindowValue(LoginCaptchaFailCache, loginCaptchaFailureKey("user", username)); err == nil && n > best {
			best = n
		}
	}
	return int(best)
}

// recordLoginCaptchaFailure 记录一次登录失败。Redis 故障时静默放行，
// 不因为计数写不进去而拒绝正常登录。
func recordLoginCaptchaFailure(ip, username string) {
	if ip != "" {
		_, _ = redisAtomicFixedWindowIncr(LoginCaptchaFailCache, loginCaptchaFailureKey("ip", ip), loginCaptchaFailureTTL)
	}
	if username != "" {
		_, _ = redisAtomicFixedWindowIncr(LoginCaptchaFailCache, loginCaptchaFailureKey("user", username), loginCaptchaFailureTTL)
	}
}

// clearLoginCaptchaFailures 登录成功后清零，避免正常用户下次再被要求验证码。
func clearLoginCaptchaFailures(ip, username string) {
	if ip != "" {
		LoginCaptchaFailCache.Delete(loginCaptchaFailureKey("ip", ip))
	}
	if username != "" {
		LoginCaptchaFailCache.Delete(loginCaptchaFailureKey("user", username))
	}
}

// loginCaptchaRequired 判断本次登录是否需要先通过验证码。
// 返回的 failures 供前端展示（不暴露内部 key）。
func loginCaptchaRequired(ip, username string) (required bool, failures int, threshold int) {
	threshold = loginCaptchaThreshold()
	if threshold <= 0 {
		return true, 0, 0
	}
	failures = loginCaptchaFailureCount(ip, username)
	if failures >= threshold {
		return true, failures, threshold
	}
	return false, failures, threshold
}

// shouldGateLoginCaptcha 仅对本地图形验证码生效；turnstile 始终校验。
func shouldGateLoginCaptcha() bool {
	captchaType, err := getConfiguredCaptchaType()
	if err != nil {
		// 配置读不到时按旧行为处理，宁可多要一次验证码也不放行。
		return false
	}
	return captchaType != "turnstile"
}

// loginCaptchaRequiredHandler 公开接口：告诉前端当前是否需要先完成验证码。
// [GET] /api/user/login/captcha-required?username=xxx
func loginCaptchaRequiredHandler(w http.ResponseWriter, r *http.Request) {
	if !shouldGateLoginCaptcha() {
		// Turnstile 随提交自动执行，前端不需要预判。
		sendSuccess(w, map[string]interface{}{
			"required":  false,
			"failures":  0,
			"threshold": 0,
			"automatic": true,
		}, "查询成功")
		return
	}

	username := strings.TrimSpace(r.URL.Query().Get("username"))
	if len(username) > 64 {
		username = username[:64]
	}
	required, failures, threshold := loginCaptchaRequired(getClientIPBestEffort(r), username)
	sendSuccess(w, map[string]interface{}{
		"required":  required,
		"failures":  failures,
		"threshold": threshold,
		"automatic": false,
	}, "查询成功")
}
