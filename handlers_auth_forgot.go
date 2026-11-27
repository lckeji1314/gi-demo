package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	json "github.com/json-iterator/go"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"
)

// ================================
// 忘记密码（免登录找回）
// ================================
// 安全约定：
//  1. 响应一律模糊化 —— 账号不存在、未绑定推送 token、推送发送失败，
//     统一返回同一句话与同一个 HTTP 状态码，避免被用于账号枚举/探测推送绑定情况。
//     真正的原因只写服务端日志。
//  2. 验证码只经用户自己的推送通道下发，绝不出现在任何 HTTP 响应体里。
//  3. Redis 只存验证码的 SHA-256，比对走 constantTimeEqual。
//  4. 票据绑定 captchaRequestHash，签发环境之外无法消费。
//  5. 重置成功后吊销全部 refresh token，防止旧会话在改密后继续存活。
// ================================

const (
	forgotPasswordTTL         = 5 * time.Minute
	forgotPasswordMaxAttempts = 5
	// 同一账号 15 分钟内最多发起 3 次，既防枚举也防借接口骚扰他人推送通道
	forgotPasswordUserWindow = 15 * time.Minute
	forgotPasswordUserMax    = 3
	// 同一 IP 1 小时最多 10 次
	forgotPasswordIPWindow = time.Hour
	forgotPasswordIPMax    = 10
)

// forgotPasswordVagueMsg 对外统一话术：无论账号是否存在、是否绑定推送、推送是否成功，都是这一句。
const forgotPasswordVagueMsg = "若该账号可通过推送找回，验证码已发送至你绑定的推送通道；若未收到请联系上级"

var forgotPwdCodeRe = regexp.MustCompile(`^\d{6}$`)

// sendForgotPasswordCodeHandler 第一步：校验滑块 → 下发验证码到用户推送通道 → 返回重置票据
func sendForgotPasswordCodeHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username      string `json:"username"`
		CaptchaTicket string `json:"captchaTicket"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求格式错误", 400)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		sendError(w, "请输入账号", 400)
		return
	}

	if ok, msg := consumePuzzleCaptchaTicket(req.CaptchaTicket, "forgotPassword", r); !ok {
		sendError(w, msg, 400)
		return
	}

	clientIP := getClientIPBestEffort(r)
	if clientIP != "" && !allowForgotPasswordRate("ip:"+clientIP, forgotPasswordIPMax, forgotPasswordIPWindow) {
		sendError(w, "操作过于频繁，请稍后再试", 429)
		return
	}
	// 账号允许任意符号，直接拼进 key 会和 ip: 命名空间撞车，故用哈希做键
	if !allowForgotPasswordRate("user:"+hashSHA256(req.Username), forgotPasswordUserMax, forgotPasswordUserWindow) {
		sendError(w, "操作过于频繁，请稍后再试", 429)
		return
	}

	// 以下所有失败分支都返回 forgotPasswordVagueMsg，调用方无法区分
	ticket := uuid.NewString()
	var row struct {
		UID          int64   `db:"uid"`
		User         string  `db:"user"`
		Tuisongtoken *string `db:"tuisongtoken"`
	}
	err := db.Get(&row, "SELECT uid, `user`, tuisongtoken FROM lc_study_user WHERE `user` = ? LIMIT 1", req.Username)
	if err != nil {
		log.Printf("[ForgotPwd] 账号不存在或查询失败 user=%s ip=%s err=%v", req.Username, clientIP, err)
		setForgotPasswordDecoy(ticket, r)
		sendSuccess(w, map[string]interface{}{"resetTicket": ticket}, forgotPasswordVagueMsg)
		return
	}
	var pushURL string
	if row.Tuisongtoken != nil {
		pushURL = strings.TrimSpace(*row.Tuisongtoken)
	}
	if pushURL == "" {
		log.Printf("[ForgotPwd] 未绑定推送 token uid=%d ip=%s", row.UID, clientIP)
		setForgotPasswordDecoy(ticket, r)
		sendSuccess(w, map[string]interface{}{"resetTicket": ticket}, forgotPasswordVagueMsg)
		return
	}

	code, err := generateNumericCode(6)
	if err != nil {
		log.Printf("[ForgotPwd] 生成验证码失败 uid=%d err=%v", row.UID, err)
		setForgotPasswordDecoy(ticket, r)
		sendSuccess(w, map[string]interface{}{"resetTicket": ticket}, forgotPasswordVagueMsg)
		return
	}

	// 同步直发：绕开 doPush 的通知开关与异步队列，
	// 否则用户关掉开关或队列满时验证码会被静默丢弃，而接口已返回成功。
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	content := fmt.Sprintf(
		"你正在找回账号 %s 的登录密码。\n验证码：%s\n有效期 %d 分钟，请勿转发他人。\n若非本人操作请忽略本条消息并联系上级。",
		row.User, code, int(forgotPasswordTTL.Minutes()),
	)
	if err := callShowdoc(ctx, pushURL, "找回密码验证码", content); err != nil {
		log.Printf("[ForgotPwd] 推送验证码失败 uid=%d err=%v", row.UID, err)
		setForgotPasswordDecoy(ticket, r)
		sendSuccess(w, map[string]interface{}{"resetTicket": ticket}, forgotPasswordVagueMsg)
		return
	}

	ForgotPasswordCache.Set(ticket, &ForgotPasswordRecord{
		UID:         row.UID,
		Username:    row.User,
		CodeHash:    hashSHA256(code),
		RequestHash: captchaRequestHash(r),
		CreatedAt:   time.Now(),
	}, forgotPasswordTTL)

	sendSuccess(w, map[string]interface{}{"resetTicket": ticket}, forgotPasswordVagueMsg)
}

// resetPasswordByCodeHandler 第二步：校验验证码（+可选 2FA）并重置密码
func resetPasswordByCodeHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ResetTicket string `json:"resetTicket"`
		Code        string `json:"code"`
		NewPassword string `json:"newPassword"`
		TotpCode    string `json:"totpCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求格式错误", 400)
		return
	}
	req.ResetTicket = strings.TrimSpace(req.ResetTicket)
	req.Code = strings.TrimSpace(req.Code)
	if req.ResetTicket == "" || req.Code == "" || req.NewPassword == "" {
		sendError(w, "参数不能为空", 400)
		return
	}
	if !forgotPwdCodeRe.MatchString(req.Code) {
		sendError(w, "验证码格式错误，必须为6位数字", 400)
		return
	}
	if ok, msg := validatePasswordStrength(req.NewPassword); !ok {
		sendError(w, msg, 400)
		return
	}

	item := ForgotPasswordCache.Get(req.ResetTicket)
	if item == nil {
		sendError(w, "验证码已过期，请重新获取", 400)
		return
	}
	record := item.Value()
	if record == nil {
		ForgotPasswordCache.Delete(req.ResetTicket)
		sendError(w, "验证码已过期，请重新获取", 400)
		return
	}
	if record.RequestHash != captchaRequestHash(r) {
		ForgotPasswordCache.Delete(req.ResetTicket)
		sendError(w, "验证环境已变化，请重新获取", 400)
		return
	}
	if record.Attempts >= forgotPasswordMaxAttempts {
		ForgotPasswordCache.Delete(req.ResetTicket)
		sendError(w, "验证码错误次数过多，请重新获取", 400)
		return
	}
	if !constantTimeEqual(record.CodeHash, hashSHA256(req.Code)) {
		record.Attempts++
		if record.Attempts >= forgotPasswordMaxAttempts {
			ForgotPasswordCache.Delete(req.ResetTicket)
		} else {
			ForgotPasswordCache.Set(req.ResetTicket, record, forgotPasswordTTL)
		}
		sendError(w, "验证码错误", 400)
		return
	}

	userRow, err := getUserRowByUID(record.UID)
	if err != nil || userRow == nil {
		ForgotPasswordCache.Delete(req.ResetTicket)
		sendError(w, "重置失败，请重新获取验证码", 400)
		return
	}

	// 推送 token 一旦泄露，找回密码就成了单因素通道；已绑 2FA 的账号补一层 TOTP
	if userRow.Google2FaSecret != "" {
		if !consume2FAAttempt(record.UID) {
			sendError(w, "验证失败次数过多，请15分钟后再试", 429)
			return
		}
		totpCode := strings.TrimSpace(req.TotpCode)
		if totpCode == "" {
			sendError(w, "该账号已开启双重验证，请输入验证器动态码", 400, map[string]interface{}{"require2FA": true})
			return
		}
		valid, _ := totp.ValidateCustom(totpCode, userRow.Google2FaSecret, time.Now(), totp.ValidateOpts{
			Period:    30,
			Digits:    6,
			Algorithm: otp.AlgorithmSHA1,
		})
		if !valid {
			sendError(w, "动态码错误或已过期", 400, map[string]interface{}{"require2FA": true})
			return
		}
		clear2FARateLimit(record.UID)
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcryptCost)
	if err != nil {
		sendError(w, "密码加密失败", 500)
		return
	}
	if err := updateUserPassword(record.UID, hashed); err != nil {
		sendError(w, "重置密码失败", 500)
		return
	}

	ForgotPasswordCache.Delete(req.ResetTicket)
	invalidateUserCache(record.UID)
	revokeUserRefreshTokens(record.UID)

	clientIP := getClientIPBestEffort(r)
	_ = insertLog("找回密码", fmt.Sprintf("账号 %s 通过推送验证码重置密码成功，IP：%s", record.Username, clientIP), decimal.Zero, decimal.Zero, record.UID)
	PushPasswordChange(record.UID, record.Username, clientIP, "")

	sendSuccess(w, nil, "密码重置成功，请使用新密码登录")
}

// setForgotPasswordDecoy 为「账号不存在 / 未绑推送 / 推送失败」写一条无法猜中的诱饵记录。
// 否则第二步会用「验证码已过期」（无记录）和「验证码错误」（有记录）泄露账号是否存在，
// 第一步的模糊话术就白做了。诱饵的验证码从未下发，任何输入都只会得到「验证码错误」。
func setForgotPasswordDecoy(ticket string, r *http.Request) {
	decoy, err := generateNumericCode(32)
	if err != nil {
		decoy = uuid.NewString()
	}
	ForgotPasswordCache.Set(ticket, &ForgotPasswordRecord{
		CodeHash:    hashSHA256(decoy),
		RequestHash: captchaRequestHash(r),
		CreatedAt:   time.Now(),
	}, forgotPasswordTTL)
}

// allowForgotPasswordRate 固定窗口限流，Redis 异常时保守放行（前面仍有滑块验证码兜底）
func allowForgotPasswordRate(key string, max int, window time.Duration) bool {
	if ForgotPasswordRateCache == nil {
		return true
	}
	n, err := redisAtomicFixedWindowIncr(ForgotPasswordRateCache, key, window)
	if err != nil {
		return true
	}
	return n <= int64(max)
}

// generateNumericCode 使用 crypto/rand 生成指定位数的纯数字验证码
func generateNumericCode(length int) (string, error) {
	var sb strings.Builder
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		sb.WriteByte(byte('0' + n.Int64()))
	}
	return sb.String(), nil
}
