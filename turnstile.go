package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
)

const turnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

var turnstileHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
	// Never forward the secret to a redirect destination.
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
}

var turnstileKeyPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,256}$`)
var turnstileHostnamePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)

type turnstileConfig struct {
	SiteKey   string
	SecretKey string
	Hostnames []string
}

func parseTurnstileHostnames(value string) ([]string, error) {
	if len(value) > 4096 {
		return nil, fmt.Errorf("Turnstile 允许域名内容过长")
	}
	var hosts []string
	seen := make(map[string]bool)
	for _, host := range strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
		return r == ',' || r == '，' || r == '\n' || r == '\r' || r == '\t' || r == ' '
	}) {
		if len(host) > 253 || !turnstileHostnamePattern.MatchString(host) {
			return nil, fmt.Errorf("Turnstile 允许域名只能填写完整主机名，不含协议、端口、路径或通配符")
		}
		if !seen[host] {
			hosts = append(hosts, host)
			seen[host] = true
		}
	}
	return hosts, nil
}

func loadTurnstileConfig() (turnstileConfig, error) {
	var cfg turnstileConfig
	values := make([]string, 3)
	for i, key := range []string{"turnstile_site_key", "turnstile_secret_key", "turnstile_hostnames"} {
		value, err := GetConfigFromDB(key)
		if err != nil {
			return cfg, fmt.Errorf("Turnstile 配置暂不可用")
		}
		values[i] = strings.TrimSpace(value)
	}
	cfg.SiteKey, cfg.SecretKey = values[0], values[1]
	var err error
	cfg.Hostnames, err = parseTurnstileHostnames(values[2])
	if err != nil || !turnstileKeyPattern.MatchString(cfg.SiteKey) || !turnstileKeyPattern.MatchString(cfg.SecretKey) || len(cfg.Hostnames) == 0 {
		return turnstileConfig{}, fmt.Errorf("Turnstile 尚未配置完成，请联系管理员")
	}
	return cfg, nil
}

// Validate the effective configuration in the same transaction as the update.
// An empty secret means "keep the saved secret", including older admin clients.
func prepareTurnstileConfigUpdate(ctx context.Context, tx *sqlx.Tx, items []ConfigRow) ([]ConfigRow, error) {
	keys := map[string]bool{"captcha_type": true, "turnstile_site_key": true, "turnstile_secret_key": true, "turnstile_hostnames": true}
	changed := false
	for _, item := range items {
		changed = changed || keys[CleanStr(item.ConfigKey)]
	}
	if !changed {
		return items, nil
	}
	var saved []ConfigRow
	if err := tx.SelectContext(ctx, &saved, "SELECT config_key, config_value FROM lc_study_config WHERE config_key IN ('captcha_type', 'turnstile_site_key', 'turnstile_secret_key', 'turnstile_hostnames') FOR UPDATE"); err != nil {
		return nil, fmt.Errorf("读取验证码配置失败")
	}
	values := map[string]string{"captcha_type": "slide"}
	for _, item := range saved {
		values[item.ConfigKey] = item.ConfigValue
	}
	updated := make([]ConfigRow, 0, len(items))
	seen := make(map[string]bool)
	for _, item := range items {
		key, value := CleanStr(item.ConfigKey), CleanStr(item.ConfigValue)
		if !keys[key] {
			updated = append(updated, item)
			continue
		}
		if seen[key] {
			return nil, fmt.Errorf("Turnstile 验证码配置项重复")
		}
		seen[key] = true
		if key == "turnstile_secret_key" && value == "" {
			continue
		}
		if (key == "turnstile_site_key" || key == "turnstile_secret_key") && value != "" && !turnstileKeyPattern.MatchString(value) {
			return nil, fmt.Errorf("Turnstile 密钥格式不正确")
		}
		if key == "turnstile_hostnames" {
			hosts, err := parseTurnstileHostnames(value)
			if err != nil {
				return nil, err
			}
			value = strings.Join(hosts, ",")
		}
		values[key] = value
		updated = append(updated, ConfigRow{ConfigKey: key, ConfigValue: value})
	}
	if values["captcha_type"] == "turnstile" && (values["turnstile_site_key"] == "" || values["turnstile_secret_key"] == "" || values["turnstile_hostnames"] == "") {
		return nil, fmt.Errorf("启用 Turnstile 前请填写 Site Key、Secret Key 和允许域名")
	}
	return updated, nil
}

func turnstileNewHandler(w http.ResponseWriter, r *http.Request) {
	if !allowCaptchaChallenge(w, r) {
		return
	}
	cfg, err := loadTurnstileConfig()
	if err != nil {
		sendError(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	// The secret and hostname policy never leave the backend.
	sendSuccess(w, map[string]string{"captchaType": "turnstile", "siteKey": cfg.SiteKey}, "获取验证码成功")
}

func verifyTurnstileToken(ctx context.Context, cfg turnstileConfig, token, scene, clientIP string) error {
	if len(token) == 0 || len(token) > 2048 || len(cfg.Hostnames) == 0 || cfg.SecretKey == "" {
		return fmt.Errorf("安全验证无效，请重新验证")
	}
	form := url.Values{"secret": {cfg.SecretKey}, "response": {token}}
	if clientIP != "" {
		form.Set("remoteip", clientIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, turnstileVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("安全验证服务暂不可用，请重试")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := turnstileHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("安全验证服务暂不可用，请重试")
	}
	defer resp.Body.Close()
	var result struct {
		Success  bool   `json:"success"`
		Action   string `json:"action"`
		Hostname string `json:"hostname"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&result) != nil {
		return fmt.Errorf("安全验证服务暂不可用，请重试")
	}
	if !result.Success || result.Action != scene {
		return fmt.Errorf("安全验证失败或已过期，请重新验证")
	}
	for _, hostname := range cfg.Hostnames {
		if result.Hostname == hostname {
			return nil
		}
	}
	return fmt.Errorf("安全验证域名不匹配，请联系管理员")
}

func turnstileVerifyHandler(w http.ResponseWriter, r *http.Request, req puzzleCaptchaVerifyRequest) {
	// Apply a separate budget to Siteverify calls, including failed submissions.
	if !checkCaptchaRefreshRate("turnstile-verify:" + getClientIPBestEffort(r)) {
		sendError(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
		return
	}
	cfg, err := loadTurnstileConfig()
	if err != nil {
		sendError(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err := verifyTurnstileToken(r.Context(), cfg, req.Token, req.Scene, getClientIPBestEffort(r)); err != nil {
		sendError(w, err.Error(), http.StatusForbidden)
		return
	}
	ticket := uuid.NewString()
	PuzzleCaptchaTicketCache.Set(ticket, &PuzzleCaptchaTicketRecord{
		CaptchaType: "turnstile",
		Scene:       req.Scene,
		RequestHash: captchaRequestHash(r),
		CreatedAt:   time.Now(),
	}, puzzleCaptchaTicketTTL)
	if PuzzleCaptchaTicketCache.Get(ticket) == nil {
		sendError(w, "安全验证服务暂不可用，请重试", http.StatusServiceUnavailable)
		return
	}
	sendSuccess(w, map[string]interface{}{"ticket": ticket, "expiresIn": int(puzzleCaptchaTicketTTL.Seconds())}, "验证通过")
}
