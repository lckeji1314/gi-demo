package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	json "github.com/json-iterator/go"

	jwtv5 "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"
)

// ================================
// 架构说明
// ================================
//
// 双 Token 分离 + RTR 轮换架构：
//   Access Token  — 纯 JWT，2 小时有效，放 Authorization Header，后端只做签名校验，不查 Redis。
//   Refresh Token — UUID v4，7 天绝对过期，存 Redis (rt:<uuid> → uid)，写 HttpOnly Secure Cookie。
//   RTR 轮换     — 每次刷新必须销毁旧 UUID、生成新 UUID，新 UUID 继承旧 UUID 的剩余 TTL，
//                  确保从首次登录起 7 天后绝对要求重新登录。
//
// ================================

const (
	// accessTokenTTL Access Token 有效期（短期，CPU 级别 JWT 校验）
	accessTokenTTL = 15 * time.Minute
	// refreshTokenTTL Refresh Token 首次写入时的绝对过期时长（3天）
	refreshTokenTTL = 3 * 24 * time.Hour
	// redisKeyPrefix Redis Key 前缀，格式: rt:<uuid> → uid
	redisKeyPrefix = "rt:"
	// refreshGraceKeyPrefix 记录 old UUID 在宽限窗口内轮换出的新 UUID，供并发请求复用
	refreshGraceKeyPrefix = "rt_grace:"

	// maxLoginErrors 连续登录失败最大次数，达到后禁止登录
	maxLoginErrors = 5
	// loginLockoutDuration 登录禁止时长（1小时）
	loginLockoutDuration = 1 * time.Hour
	// maxLoginAttemptsPerIP 同一 IP 在 15 分钟内最大登录失败次数（防撞库）
	maxLoginAttemptsPerIP = 30
	// maxRefreshPerMinute 同一 UID 每分钟最多刷新 Token 次数
	maxRefreshPerMinute = 10
	// refreshGraceWindow 旧 Refresh Token 轮换后的宽限窗口；窗口内重放直接复用胜者令牌
	refreshGraceWindow = 30 * time.Second
)

var loginTimingDummyHash []byte

func equalizeLoginTiming(password string) {
	if len(loginTimingDummyHash) > 0 {
		_ = bcrypt.CompareHashAndPassword(loginTimingDummyHash, []byte(password))
	}
}

// AuthService 认证服务（使用 Redis 替代 Redis）
type AuthService struct {
	jwtSecret []byte // JWT 签名密钥，初始化后不可变
}

// jwtClaims JWT 载荷：仅携带 uid，不存任何敏感信息
type jwtClaims struct {
	UID int64 `json:"uid"`
	jwtv5.RegisteredClaims
}

// 全局认证服务实例（初始化后不可变）
var globalAuthService *AuthService

// NewAuthService 初始化认证服务：读取 JWT_SECRET 环境变量
func NewAuthService() (*AuthService, error) {
	secret := getEnv("JWT_SECRET", "")
	if secret == "" {
		return nil, fmt.Errorf("环境变量 JWT_SECRET 未设置，拒绝启动以防止安全风险")
	}

	svc := &AuthService{
		jwtSecret: []byte(secret),
	}
	globalAuthService = svc // 全局保存供其他模块使用
	// 预生成 dummy bcrypt 哈希，供登录时抹平"账号不存在"的时序差异（防枚举）。
	// 使用与真实密码相同的 cost，确保耗时等价。
	if h, err := bcrypt.GenerateFromPassword([]byte("timing-equalizer-placeholder"), bcryptCost); err == nil {
		loginTimingDummyHash = h
	}
	return svc, nil
}

// GetJWTSecret 获取 JWT 密钥（供其他模块验证 Token 使用）
func (s *AuthService) GetJWTSecret() []byte {
	return s.jwtSecret
}

// generateAccessToken 签发 HS256 JWT，有效期 accessTokenTTL
func (s *AuthService) generateAccessToken(uid int64) (string, error) {
	now := time.Now()
	claims := jwtClaims{
		UID: uid,
		RegisteredClaims: jwtv5.RegisteredClaims{
			ExpiresAt: jwtv5.NewNumericDate(now.Add(accessTokenTTL)),
			IssuedAt:  jwtv5.NewNumericDate(now),
		},
	}
	return jwtv5.NewWithClaims(jwtv5.SigningMethodHS256, claims).SignedString(s.jwtSecret)
}

// checkLoginBlocked 检查账号是否被禁止登录（login_errors >= 7 且 last_error_time 在 24 小时内）。
func checkLoginBlocked(u *User) bool {
	if u.LoginErrors < maxLoginErrors {
		return false
	}
	// last_error_time 为空，视为被封禁（历史遗留数据安全兜底）
	if len(u.LastErrorTime) == 0 {
		return true
	}
	lastErrTime, err := time.ParseInLocation("2006-01-02 15:04:05", string(u.LastErrorTime), time.Local)
	if err != nil {
		// 解析失败，视为仍在封禁期
		return true
	}
	return time.Since(lastErrTime) < loginLockoutDuration
}

// recordLoginError 记录一次登录失败：原子递增 login_errors，更新 last_error_time。
// 成功后由调用方负责将 login_errors 清零。
func recordLoginError(uid int64) error {
	_, err := db.Exec(`
		UPDATE lc_study_user
		SET login_errors = login_errors + 1,
		    last_error_time = NOW()
		WHERE uid = ?`,
		uid)
	return err
}

// clearLoginErrors 登录成功后清除失败记录。
func clearLoginErrors(uid int64) error {
	_, err := db.Exec(`
		UPDATE lc_study_user
		SET login_errors = 0, last_error_time = '', endtime = ?
		WHERE uid = ?`,
		time.Now().Format("2006-01-02 15:04:05"), uid)
	return err
}

// ================================
// LoginHandler — 登录接口
// ================================

func authCookieSameSite() http.SameSite {
	if strings.EqualFold(getEnv("WEBAUTHN_CROSS_SITE", ""), "1") {
		return http.SameSiteNoneMode
	}
	return http.SameSiteLaxMode
}

// issueLoginTokens 统一签发 Access Token 与 Refresh Token，供密码登录和 Passkey 登录共用。
// method 为登录方式（loginMethodPassword / loginMethodPasskey），用于设备/会话管理展示。
func (s *AuthService) issueLoginTokens(w http.ResponseWriter, r *http.Request, uid int64, method string) (string, error) {
	accessToken, err := s.generateAccessToken(uid)
	if err != nil {
		return "", err
	}
	if TokenCache == nil {
		return "", fmt.Errorf("refresh token cache is not initialized")
	}

	refreshUUID := uuid.NewString()
	uidStr := fmt.Sprintf("%d", uid)
	TokenCache.Set(redisKeyPrefix+refreshUUID, uidStr, refreshTokenTTL)

	// 写入登录会话/设备元数据（Option B：稳定 sid + refresh UUID 反向索引）。
	// 内部对缓存未初始化做了兜底，绝不因旁路缓存故障阻断正常登录。
	recordLoginSession(uid, r, refreshUUID, method)

	isSecure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     "refresh_token",
		Value:    refreshUUID,
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: authCookieSameSite(),
		MaxAge:   int(refreshTokenTTL.Seconds()),
	})
	return accessToken, nil
}

// LoginHandler 验证账号密码（+可选 2FA），颁发 JWT Access Token 与 UUID Refresh Token
func (s *AuthService) LoginHandler(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求格式错误", 400)
		return
	}

	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	clientIP := getClientIPBestEffort(r)
	isSecondStage := strings.TrimSpace(req.LoginTicket) != ""
	if !isSecondStage {
		// 本地图形验证码按失败次数触发；Turnstile 为无感类型，始终校验。
		requireCaptcha := true
		if shouldGateLoginCaptcha() {
			requireCaptcha, _, _ = loginCaptchaRequired(clientIP, req.Username)
		}
		if requireCaptcha {
			if ok, msg := consumePuzzleCaptchaTicket(req.CaptchaTicket, "login", r); !ok {
				sendError(w, msg, 400)
				return
			}
		}
	}

	if ipCount, err := redisAtomicFixedWindowValue(LoginIPRateCache, clientIP); err == nil && ipCount >= maxLoginAttemptsPerIP {
		log.Printf("[SECURITY] IP限流触发: ip=%s, attempts=%d", clientIP, ipCount)
		sendError(w, "当前网络登录失败次数过多，请稍后再试", 429)
		return
	}

	u, err := getUserByUsernameFromDB(req.Username)
	if err != nil || u == nil {
		equalizeLoginTiming(req.Password)
		_, _ = redisAtomicFixedWindowIncr(LoginIPRateCache, clientIP, 15*time.Minute)
		recordLoginCaptchaFailure(clientIP, req.Username)
		sendError(w, "用户名或密码错误", 400)
		return
	}

	insertLoginFailureLog := func(reason string) {
		logInfo := fmt.Sprintf("用户 %s 登录失败，UID: %d，原因: %s，IP: %s", req.Username, u.Uid, reason, clientIP)
		remainBal, _ := getUserMoneyDecimal(r.Context(), u.Uid)
		_ = insertLog("登录失败", logInfo, decimal.Zero, remainBal, u.Uid)
	}
	if u.Active != 1 {
		equalizeLoginTiming(req.Password)
		insertLoginFailureLog("账号已禁用")
		sendError(w, "账号已禁用", http.StatusForbidden)
		return
	}

	if checkLoginBlocked(u) {
		log.Printf("[SECURITY] 账号锁定: uid=%d, ip=%s, errors=%d", u.Uid, clientIP, u.LoginErrors)
		insertLoginFailureLog("账号已锁定")
		sendError(w, "登录失败次数过多，账号已被锁定，请 1 小时后再试", 429)
		return
	}

	if isSecondStage {
		if ok, msg := verifyPendingLogin2FATicket(req.LoginTicket, u.Uid, req.Username, r); !ok {
			insertLoginFailureLog(msg)
			sendError(w, msg, 400)
			return
		}
	}

	if u.Pass == "" || bcrypt.CompareHashAndPassword([]byte(u.Pass), []byte(req.Password)) != nil {
		uid := u.Uid
		if rerr := recordLoginError(uid); rerr != nil {
			log.Printf("[SECURITY] 记录登录失败计数失败: uid=%d err=%v", uid, rerr)
		}

		_, incrErr := redisAtomicFixedWindowIncr(LoginIPRateCache, clientIP, 15*time.Minute)
		if incrErr != nil {
			log.Printf("[SECURITY] 登录失败IP计数写入Redis失败: ip=%s err=%v", clientIP, incrErr)
		}
		recordLoginCaptchaFailure(clientIP, req.Username)

		PushLoginFail(uid, req.Username, "用户名或密码错误", clientIP, "")
		insertLoginFailureLog("用户名或密码错误")
		sendError(w, "用户名或密码错误", 400)
		return
	}

	if u.Google2FaSecret != "" {
		if !isSecondStage {
			loginTicket := createPendingLogin2FATicket(u.Uid, req.Username, r)
			sendSuccess(w, map[string]interface{}{"require2FA": true, "loginTicket": loginTicket}, "需要两步验证")
			return
		}

		if !verifyGoogle2FA(u.Google2FaSecret, req.TwoFACode) {
			uid := u.Uid
			if rerr := recordLoginError(uid); rerr != nil {
				log.Printf("[SECURITY] 记录登录失败计数失败: uid=%d err=%v", uid, rerr)
			}
			_, _ = redisAtomicFixedWindowIncr(LoginIPRateCache, clientIP, 15*time.Minute)
			recordLoginCaptchaFailure(clientIP, req.Username)

			PushLoginFail(uid, req.Username, "动态验证码错误", clientIP, "")
			insertLoginFailureLog("动态验证码错误")
			sendError(w, "动态验证码错误", 400)
			return
		}

		consumePendingLogin2FATicket(req.LoginTicket)
	} else if isSecondStage {
		consumePendingLogin2FATicket(req.LoginTicket)
		insertLoginFailureLog("登录验证无效")
		sendError(w, "登录验证无效，请重新登录", 400)
		return
	}

	uid := u.Uid
	if cerr := clearLoginErrors(uid); cerr != nil {
		log.Printf("[SECURITY] 清除登录失败计数失败: uid=%d err=%v", uid, cerr)
	}
	clearLoginCaptchaFailures(clientIP, req.Username)

	accessToken, err := s.issueLoginTokens(w, r, u.Uid, loginMethodPassword)
	if err != nil {
		insertLoginFailureLog("生成访问令牌失败")
		sendError(w, "生成访问令牌失败", 500)
		return
	}

	sendSuccess(w, map[string]interface{}{"accessToken": accessToken}, "登录成功")

	logInfo := fmt.Sprintf("用户 %s 登录成功，UID: %d", req.Username, u.Uid)
	remainBal, _ := getUserMoneyDecimal(r.Context(), u.Uid)
	_ = insertLog("登录成功", logInfo, decimal.Zero, remainBal, u.Uid)

	PushLoginSuccess(u.Uid, req.Username, clientIP, "")
}

// ================================
// AuthMiddleware — 纯 JWT 校验
// ================================

// AuthMiddleware 验证 Authorization: Bearer <JWT>，并确认账号仍处于启用状态。
func (s *AuthService) AuthMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// OPTIONS 预检由全局 corsMiddleware 处理，直接放行
			if r.Method == "OPTIONS" {
				next.ServeHTTP(w, r)
				return
			}

			tokenStr := extractBearerToken(r)
			if tokenStr == "" {
				sendError(w, "未提供访问令牌", 401)
				return
			}

			claims := &jwtClaims{}
			token, err := jwtv5.ParseWithClaims(tokenStr, claims, func(t *jwtv5.Token) (interface{}, error) {
				// 严格校验签名算法，只允许 HS256，防止 alg:none 和算法混淆攻击
				if t.Method.Alg() != "HS256" {
					return nil, fmt.Errorf("invalid token algorithm")
				}
				return s.jwtSecret, nil
			})

			if err != nil || !token.Valid {
				sendError(w, "登录状态已过期", 401)
				return
			}

			uid := claims.UID
			if !isUserActive(r.Context(), uid) {
				sendError(w, "账号已禁用或不存在", http.StatusForbidden)
				return
			}
			// 统一注入 userID，所有 Handler 通过 mustGetUID(r) 获取
			ctx := context.WithValue(r.Context(), "userID", uid)

			// 异步记录活跃，防止阻塞每个 HTTP 请求
			go recordActivity(uid, r)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func isUserActive(ctx context.Context, uid int64) bool {
	var active int
	return db.GetContext(ctx, &active, "SELECT active FROM lc_study_user WHERE uid = ? LIMIT 1", uid) == nil && active == 1
}

const refreshTokenRotateLua = `
local oldKey = KEYS[1]
local newKey = KEYS[2]
local graceKey = KEYS[3]

local rateTTL = tonumber(ARGV[1])
local ratePrefix = ARGV[2]
local rateLimit = tonumber(ARGV[3])
local graceTTL = tonumber(ARGV[4])
local rtPrefix = ARGV[5]
local newUUID = ARGV[6]

local val = redis.call("GET", oldKey)
if not val then
	-- 宽限窗口内：同一 old UUID 的并发刷新直接复用胜者已签发的新令牌
	local winner = redis.call("GET", graceKey)
	if winner then
		winner = string.gsub(winner, '"', '')
		local winnerKey = rtPrefix .. winner
		local wval = redis.call("GET", winnerKey)
		local wttl = redis.call("PTTL", winnerKey)
		if wval and wttl > 0 then
			return {3, wval, wttl, 0, winner}
		end
		redis.call("DEL", graceKey)
	end
	return {0, "", 0, 0, ""}
end

local ttl = redis.call("PTTL", oldKey)
if ttl <= 0 then
	redis.call("DEL", oldKey)
	return {-1, "", ttl, 0, ""}
end

local uid = val
if string.sub(uid, 1, 1) == '"' and string.sub(uid, -1) == '"' then
	uid = string.sub(uid, 2, -2)
end

local rateKey = ratePrefix .. uid
local n = redis.call("INCR", rateKey)
if n == 1 then
	redis.call("PEXPIRE", rateKey, rateTTL)
end

if n > rateLimit then
	return {2, val, ttl, n, ""}
end

redis.call("DEL", oldKey)
redis.call("PSETEX", newKey, ttl, val)
redis.call("SET", graceKey, newUUID, "PX", graceTTL)

return {1, val, ttl, n, newUUID}
`

func redisLuaInt64(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	case []byte:
		n, _ := strconv.ParseInt(string(x), 10, 64)
		return n
	default:
		return 0
	}
}

func redisLuaString(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprint(x)
	}
}

func decodeRedisJSONString(raw string) string {
	var uidStr string
	if err := json.Unmarshal([]byte(raw), &uidStr); err == nil {
		return uidStr
	}
	return strings.Trim(raw, `"`)
}

func rotateRefreshTokenAtomically(ctx context.Context, oldUUID, newUUID string) (string, time.Duration, string, int64, error) {
	if TokenCache == nil || RefreshRateCache == nil {
		return "", 0, "", 0, fmt.Errorf("认证缓存未初始化")
	}

	client, err := GetRedisClient(RedisDBAuthSecurity)
	if err != nil {
		return "", 0, "", 0, err
	}

	oldKey := TokenCache.redisKey(redisKeyPrefix + oldUUID)
	newKey := TokenCache.redisKey(redisKeyPrefix + newUUID)
	graceKey := TokenCache.redisKey(refreshGraceKeyPrefix + oldUUID)
	ratePrefix := RefreshRateCache.redisKey("rf:")

	res, err := client.Eval(ctx, refreshTokenRotateLua, []string{oldKey, newKey, graceKey},
		int64(time.Minute/time.Millisecond),
		ratePrefix,
		maxRefreshPerMinute,
		int64(refreshGraceWindow/time.Millisecond),
		TokenCache.redisKey(redisKeyPrefix),
		newUUID,
	).Result()
	if err != nil {
		return "", 0, "", 0, err
	}

	arr, ok := res.([]interface{})
	if !ok || len(arr) < 4 {
		return "", 0, "", 0, fmt.Errorf("Redis Lua 返回格式异常")
	}

	status := redisLuaInt64(arr[0])
	rawUID := redisLuaString(arr[1])
	remaining := time.Duration(redisLuaInt64(arr[2])) * time.Millisecond

	switch status {
	case 1:
		uidStr := decodeRedisJSONString(rawUID)
		if uidStr == "" {
			return "", 0, "", 0, fmt.Errorf("刷新令牌UID为空")
		}
		// cookieUUID 返回胜者签发的新 UUID，调用方直接写入 Cookie
		return uidStr, remaining, newUUID, status, nil
	case 3:
		uidStr := decodeRedisJSONString(rawUID)
		winner := ""
		if len(arr) >= 5 {
			winner = redisLuaString(arr[4])
		}
		if uidStr == "" || winner == "" {
			return "", 0, "", 0, fmt.Errorf("刷新令牌宽限数据异常")
		}
		return uidStr, remaining, winner, status, nil
	default:
		return "", remaining, "", status, nil
	}
}

// ================================
// RefreshTokenHandler — RTR 核心
// ================================

// RefreshTokenHandler RTR 轮换：读旧 UUID → 校验 → 获取剩余 TTL → 删旧写新 → 签发新 JWT
// 此接口不需要 AuthMiddleware 保护，自身验证 Cookie 中的 Refresh Token
func (s *AuthService) RefreshTokenHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		return
	}

	cookie, err := r.Cookie("refresh_token")
	if err != nil || cookie.Value == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]interface{}{
			"success": false,
			"code":    401,
			"message": "缺少刷新令牌，请重新登录",
		})
		return
	}

	oldUUID := cookie.Value
	newUUID := uuid.NewString()

	luaCtx, cancel := context.WithTimeout(r.Context(), 800*time.Millisecond)
	uidStr, remainingTTL, cookieUUID, status, err := rotateRefreshTokenAtomically(luaCtx, oldUUID, newUUID)
	cancel()

	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"success": false,
			"code":    500,
			"message": "刷新令牌失败，请稍后重试",
		})
		return
	}

	switch status {
	case 0:
		writeJSON(w, http.StatusUnauthorized, map[string]interface{}{
			"success": false,
			"code":    401,
			"message": "刷新令牌已失效，请重新登录",
		})
		return
	case -1:
		writeJSON(w, http.StatusUnauthorized, map[string]interface{}{
			"success": false,
			"code":    401,
			"message": "刷新令牌已过期，请重新登录",
		})
		return
	case 2:
		writeJSON(w, http.StatusTooManyRequests, map[string]interface{}{
			"success": false,
			"code":    429,
			"message": "刷新过于频繁，请稍后再试",
		})
		return
	case 1, 3:
	default:
		writeJSON(w, http.StatusUnauthorized, map[string]interface{}{
			"success": false,
			"code":    401,
			"message": "刷新令牌状态异常，请重新登录",
		})
		return
	}

	if remainingTTL <= 0 {
		writeJSON(w, http.StatusUnauthorized, map[string]interface{}{
			"success": false,
			"code":    401,
			"message": "刷新令牌已过期，请重新登录",
		})
		return
	}

	uid, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]interface{}{
			"success": false,
			"code":    401,
			"message": "刷新令牌数据异常，请重新登录",
		})
		return
	}

	var active int
	if err := db.GetContext(r.Context(), &active, "SELECT active FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil || active != 1 {
		TokenCache.Delete(redisKeyPrefix + cookieUUID)
		writeJSON(w, http.StatusForbidden, map[string]interface{}{
			"success": false,
			"code":    403,
			"message": "账号已禁用",
		})
		return
	}

	// 会话自我裁决（Option B / R1）：吊销在一个刷新周期内（≤15 分钟）必然生效。
	// 必须在发放新 Cookie / 写响应之前完成（R3），使"Lua 成功后崩溃"退化为无人持有的悬空 key。
	// status=3 为宽限命中：会话元数据已由胜者迁移，无需重复裁决
	if status == 1 && !adjudicateRefreshSession(uid, oldUUID, newUUID, remainingTTL) {
		writeJSON(w, http.StatusUnauthorized, map[string]interface{}{
			"success": false,
			"code":    401,
			"message": "会话已在其它设备被注销，请重新登录",
		})
		return
	}

	newAccessToken, err := s.generateAccessToken(uid)
	if err != nil {
		sendError(w, "生成访问令牌失败", 500)
		return
	}

	isSecure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     "refresh_token",
		Value:    cookieUUID,
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: authCookieSameSite(),
		MaxAge:   int(remainingTTL.Seconds()),
	})

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"code":    200,
		"data":    map[string]interface{}{"accessToken": newAccessToken},
	})
}

// ================================
// LogoutHandler — 吊销 Refresh Token
// ================================

// LogoutHandler 从 Cookie 读取 UUID 并在 TokenCache 中删除，然后清除浏览器 Cookie
// JWT Access Token 无需服务端吊销（短生命周期自然失效）
func (s *AuthService) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("refresh_token"); err == nil && cookie.Value != "" {
		// 吊销 Refresh Token：从 TokenCache 删除即可（JWT 短期内自动失效）
		TokenCache.Delete(redisKeyPrefix + cookie.Value)
		// 同步清理该会话的设备元数据与反向索引，使会话列表不再残留本设备
		cleanupSessionByRefreshUUID(cookie.Value)
	}

	// 下发 MaxAge: -1 的同名 Cookie，让浏览器立即删除；Secure 动态适配
	isSecure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     "refresh_token",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: authCookieSameSite(),
		MaxAge:   -1,
	})

	sendSuccess(w, nil, "退出成功")
}

// ================================
// 辅助函数（登录相关，不涉及 Token 核心逻辑）
// ================================

// getUserByUsernameFromDB 根据用户名查询用户（登录专用，包含登录失败计数）
func getUserByUsernameFromDB(username string) (*User, error) {
	var u User
	err := db.Get(&u, `
		SELECT uid, user, pass, dock_key, google2fa_secret, active,
		        login_errors, last_error_time
		FROM lc_study_user WHERE user = ? LIMIT 1`, username)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// User 登录查询轻量结构体（包含登录失败计数与禁止时间）
type User struct {
	Uid             int64  `db:"uid"`
	User            string `db:"user"`
	Pass            string `db:"pass"`
	DockKey         string `db:"dock_key"`
	Google2FaSecret string `db:"google2fa_secret"`
	Active          int    `db:"active"`
	LoginErrors     int    `db:"login_errors"`
	LastErrorTime   []byte `db:"last_error_time"` // varchar(512)，Go 用 []byte 接收
}

func revokeUserRefreshTokens(uid int64) {
	if uid <= 0 || TokenCache == nil {
		return
	}
	target := strconv.FormatInt(uid, 10)
	keys := make([]string, 0)
	TokenCache.Range(func(item *RedisCacheItem[string, string]) bool {
		if item.Value() == target {
			keys = append(keys, item.Key())
		}
		return true
	})
	for _, key := range keys {
		TokenCache.Delete(key)
	}
	// 一并清空该 uid 的所有会话元数据与反向索引，确保强制登出后设备列表清空
	purgeUserSessions(uid)
}

// verifyGoogle2FA 验证 Google TOTP（SHA1，30s 周期，6 位）
func verifyGoogle2FA(secret string, code string) bool {
	// 数据库存储的是 Base32 格式，直接使用
	valid, err := totp.ValidateCustom(code, secret, time.Now(), totp.ValidateOpts{
		Period:    30,
		Digits:    6,
		Algorithm: otp.AlgorithmSHA1,
	})
	return valid && err == nil
}

// extractBearerToken 从 Authorization Header 提取 Bearer Token
func extractBearerToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if auth == "" {
		return ""
	}
	parts := strings.SplitN(auth, " ", 2)
	if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
		return ""
	}
	return parts[1]
}

// writeJSON 快速写入 JSON 响应（带 Cache-Control: no-store）
func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
