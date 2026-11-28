package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	json "github.com/json-iterator/go"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

var (
	PuzzleCaptchaCache       *RedisJSONCache[string, *PuzzleCaptchaRecord]
	PuzzleCaptchaTicketCache *RedisJSONCache[string, *PuzzleCaptchaTicketRecord]
	PendingLogin2FACache     *RedisJSONCache[string, *PendingLogin2FARecord]
	PendingLogin2FATryCache  *RedisJSONCache[string, int]
	ForgotPasswordCache      *RedisJSONCache[string, *ForgotPasswordRecord]
	ForgotPasswordRateCache  *RedisJSONCache[string, int]
)

// ================================
// 全局变量与缓存实例
// ================================

// 统一管理的缓存实例（Redis 缓存，不再使用进程内 Redis）
var (
	UserCache         *RedisJSONCache[string, *CachedUserInfo] // 用户信息缓存
	TokenCache        *RedisJSONCache[string, string]          // Token 缓存
	UserActivityCache *RedisJSONCache[int64, UserActivity]     // 用户活动缓存
	MenuCache         *RedisJSONCache[string, []*MenuItem]     // 菜单缓存
	CaptchaRateCache  *RedisJSONCache[string, int]             // 验证码防刷缓存
	LoginIPRateCache  *RedisJSONCache[string, int]             // 登录 IP 防刷缓存
	// LoginCaptchaFailCache 登录失败计数（按 IP / 用户名双维度），用于决定是否弹出验证码
	LoginCaptchaFailCache *RedisJSONCache[string, int]
	TwoFARateCache        *RedisJSONCache[string, int]
	RefreshRateCache      *RedisJSONCache[string, int]           // Refresh Token 刷新限流缓存
	DockAuthCache         *RedisJSONCache[string, *DockAuthInfo] // API 对接鉴权缓存（key: dock_uid 哈希值）
	SessionMetaCache      *RedisJSONCache[string, *SessionMeta]  // 登录会话/设备元数据缓存（key: <uid>:<sid>）
	RefreshToSidCache     *RedisJSONCache[string, string]        // Refresh UUID → <uid>:<sid> 反向索引
)

// DockAuthInfo API 对接鉴权缓存结构体（缓存 dock_uid 哈希 → 用户信息，避免每次请求查库）
type DockAuthInfo struct {
	UID       int64  // 用户真实 uid
	DockKey   string // dock_key 的 SHA-256 哈希值
	IpAddress string // IP 白名单（逗号分隔）
}

// SessionMeta 登录会话/设备元数据。key 为 "<uid>:<sid>"，sid 是登录时生成、跨 Refresh 轮换保持稳定的会话标识。
//
// 安全注意：CurrentRefreshUUID 是活的 bearer 凭据（当前 rt:<uuid> 的 uuid 部分），
// 必须持久化到 Redis 以便吊销时定位并删除对应的 rt: 键，因此这里【不能】用 json:"-" 丢弃它。
// 会话列表接口禁止直接序列化本结构，必须转换为不含该字段的 SessionDTO 再下发。
type SessionMeta struct {
	UID                int64     `json:"uid"`
	SID                string    `json:"sid"`
	RawUA              string    `json:"rawUA"`
	IP                 string    `json:"ip"`
	Method             string    `json:"method"` // "password" | "passkey"
	LoginAt            time.Time `json:"loginAt"`
	LastSeenAt         time.Time `json:"lastSeenAt"`
	AbsoluteExpiry     time.Time `json:"absoluteExpiry"`
	CurrentRefreshUUID string    `json:"currentRefreshUUID"`
}

// 验证码配置
const (
	captchaRefreshLimit = 10 // 每分钟最大刷新次数（滑块验证码刷新限流共用）
)

// logQueue 日志队列（容量在 main.go 中初始化时统一设置）
var logQueue = make(chan LogEntry, 1000)

// orderLogQueue 订单操作日志队列（非阻塞异步写入 lc_study_order_logs）
var orderLogQueue = make(chan OrderLogEntry, 1000)

// OrderLogEntry 订单操作日志条目
type OrderLogEntry struct {
	UID       int64
	OID       string
	Remarks   string
	CreatedAt time.Time
}

// ================================
// 中间件
// ================================

// 管理员权限检查中间件
func adminAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uidVal := r.Context().Value("userID")
		if uidVal == nil {
			sendError(w, "无权限", 401)
			return
		}
		uid := uidVal.(int64)

		uiMap, err := queryUserInfoByUID(uid)
		if err != nil || uiMap == nil {
			sendError(w, "用户不存在", 401)
			return
		}

		userRoles := parseList(uiMap["roles"])
		hasAdminRole := false
		for _, role := range userRoles {
			if strings.TrimSpace(role) == "role_admin" {
				hasAdminRole = true
				break
			}
		}

		if !hasAdminRole {
			zap.L().Warn("权限拒绝: 非管理员访问管理接口",
				zap.Int64("uid", uid),
				zap.String("path", r.URL.Path),
				zap.String("ip", getClientIP(r)),
			)
			sendError(w, "权限不足：需要管理员权限", 403)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// ================================
// API 对接鉴权中间件（dock_key + IP 白名单）
// ================================

// apiKeyAuthMiddleware 第三方 API 对接鉴权：POST 传入 uid(对接UID) + key(对接密钥) → 校验密钥 → 校验 IP 白名单 → 注入 userID
// 安全策略：
//   - 数据库存储的是 SHA-256 哈希值，不存明文
//   - 外部传入明文 uid/key → 服务端 SHA-256 哈希 → 与数据库哈希值用 subtle.ConstantTimeCompare 比对（防时序攻击）
//   - 通过 dock_uid 哈希查找用户，再校验 dock_key 哈希
//
// 验证通过后与 AuthMiddleware 行为一致：将用户真实 uid 注入 context，后续 Handler 通过 mustGetUID(r) 获取
func apiKeyAuthMiddleware(next http.Handler) http.Handler {
	return apiKeyAuthMiddlewareWithError(next, sendDockError)
}

// apiKeyWebAuthMiddleware uses the same dock credentials and IP policy with APIResponse errors.
func apiKeyWebAuthMiddleware(next http.Handler) http.Handler {
	authenticated := apiKeyAuthMiddlewareWithError(next, func(w http.ResponseWriter, message string, status int) {
		sendError(w, message, status)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		authenticated.ServeHTTP(w, r)
	})
}

type apiDockRequestContextKey struct{}

func apiKeyAuthMiddlewareWithError(next http.Handler, writeError func(http.ResponseWriter, string, int)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// OPTIONS 预检直接放行
		if r.Method == "OPTIONS" {
			next.ServeHTTP(w, r)
			return
		}

		// 0. 检查 API 对接功能是否开启（缓存读取配置表）
		apiSwitch, _ := GetConfigFromDB("agent_backend_open")
		if strings.TrimSpace(apiSwitch) != "1" {
			writeError(w, "API功能未开启", 403)
			return
		}

		// 1. 从 POST 表单或 JSON 读取对接 uid 和 key（明文）
		dockUID, dockKey := extractDockCredentials(w, r)
		if dockUID == "" || dockKey == "" {
			writeError(w, "缺少对接参数 uid 或 key", 401)
			return
		}

		// 2. 将传入的对接 uid 进行 SHA-256 哈希，作为缓存 key 和查库条件
		incomingUidHash := sha256Hex(dockUID)

		// 3. 优先从缓存获取对接信息（避免频繁查库）
		authInfo, err := getDockAuthInfo(incomingUidHash)
		if err != nil {
			writeError(w, "对接UID无效", 401)
			return
		}

		// 4. 校验 dock_key（为空或为 "0" 表示未开通）
		if authInfo.DockKey == "" || authInfo.DockKey == "0" {
			writeError(w, "未开通对接密钥服务", 401)
			return
		}

		// 5. 将传入的 key 进行 SHA-256 哈希，与缓存中的哈希值用 ConstantTimeCompare 比对（防时序攻击）
		incomingKeyHash := sha256Hex(dockKey)
		if subtle.ConstantTimeCompare([]byte(incomingKeyHash), []byte(authInfo.DockKey)) != 1 {
			writeError(w, "对接密钥错误", 401)
			return
		}

		// 6. 校验 IP 白名单（对接必填，为空直接拒绝）
		clientIP := getClientIP(r)
		ipWhitelist := strings.TrimSpace(authInfo.IpAddress)

		if ipWhitelist == "" {
			writeError(w, "请先配置对接IP白名单", 403)
			return
		}

		ipAllowed := false
		clientParsedIP := net.ParseIP(clientIP)
		for _, allowedIP := range strings.Split(ipWhitelist, ",") {
			allowed := strings.TrimSpace(allowedIP)
			if allowed == "" {
				continue
			}
			if allowed == clientIP {
				ipAllowed = true
				break
			}
			// IPv6 同一地址存在大小写/压缩/前导零等多种写法，字符串不等时解析后再比对
			if clientParsedIP != nil {
				if parsed := net.ParseIP(allowed); parsed != nil && parsed.Equal(clientParsedIP) {
					ipAllowed = true
					break
				}
			}
		}
		if !ipAllowed {
			writeError(w, fmt.Sprintf("请将IP: %s 加入对接IP白名单", clientIP), 403)
			return
		}

		// 7. 验证通过，注入用户真实 uid 到 context（与 AuthMiddleware 保持一致）
		ctx := context.WithValue(r.Context(), "userID", authInfo.UID)
		ctx = context.WithValue(ctx, apiDockRequestContextKey{}, true)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

const (
	// DockSuccessCode / DockErrorCode 是默认对接 API 业务码。
	// 外部 API 如需适配其他成功/失败值，使用 sendDockResponse 自定义 code。
	DockSuccessCode = 1
	DockErrorCode   = 0
)

// sendDockResponse 写第三方对接 API 响应。
// 固定保留 code/msg；data 只有非 nil 时返回；extra 用于兼容旧接口里的 money、oid 等顶层字段。
func sendDockResponse(w http.ResponseWriter, httpStatus int, code interface{}, msg string, data interface{}, extra map[string]interface{}) {
	if httpStatus == 0 {
		httpStatus = http.StatusOK
	}
	resp := map[string]interface{}{
		"code": code,
		"msg":  msg,
	}
	if data != nil {
		resp["data"] = data
	}
	for k, v := range extra {
		if k == "" || k == "code" || k == "msg" || k == "data" {
			continue
		}
		resp[k] = v
	}
	writeJSON(w, httpStatus, resp)
}

// sendDockSuccess 对接 API 默认成功响应：{"code":1,"msg":"...","data":可选}。
func sendDockSuccess(w http.ResponseWriter, msg string, data interface{}, extra map[string]interface{}) {
	if msg == "" {
		msg = "success"
	}
	sendDockResponse(w, http.StatusOK, DockSuccessCode, msg, data, extra)
}

// sendDockFailure 对接 API 默认失败响应：{"code":0,"msg":"...","data":可选}。
func sendDockFailure(w http.ResponseWriter, msg string, httpStatus int, data interface{}) {
	if msg == "" {
		msg = "请求失败"
	}
	sendDockResponse(w, httpStatus, DockErrorCode, msg, data, nil)
}

// sendDockError 对接 API 专用错误返回（兼容旧调用：{"code":0,"msg":"xxx"}）。
func sendDockError(w http.ResponseWriter, msg string, httpStatus int) {
	sendDockFailure(w, msg, httpStatus, nil)
}

// getDockAuthInfo 获取对接鉴权信息（优先缓存，未命中查库并写入缓存）
func getDockAuthInfo(dockUidHash string) (*DockAuthInfo, error) {
	// 缓存命中
	if item := DockAuthCache.Get(dockUidHash); item != nil {
		return item.Value(), nil
	}

	// 缓存未命中，查库
	var userRow struct {
		UID       int64   `db:"uid"`
		DockKey   string  `db:"dock_key"`
		IpAddress *string `db:"ip_address"`
	}
	err := db.Get(&userRow, "SELECT uid, dock_key, ip_address FROM lc_study_user WHERE dock_uid = ? LIMIT 1", dockUidHash)
	if err != nil {
		return nil, err
	}

	ipAddr := ""
	if userRow.IpAddress != nil {
		ipAddr = *userRow.IpAddress
	}

	info := &DockAuthInfo{
		UID:       userRow.UID,
		DockKey:   userRow.DockKey,
		IpAddress: ipAddr,
	}

	// 写入缓存
	DockAuthCache.Set(dockUidHash, info, CacheDefaultTTL)
	return info, nil
}

// invalidateDockAuthCache 使指定用户的对接鉴权缓存失效
// 在修改对接密钥、修改 IP 白名单、关闭密钥服务时调用
func invalidateDockAuthCache(uid int64) {
	// dock_uid 哈希值作为 key，需要遍历删除该 uid 对应的缓存
	DockAuthCache.Range(func(item *RedisCacheItem[string, *DockAuthInfo]) bool {
		if item.Value().UID == uid {
			DockAuthCache.Delete(item.Key())
		}
		return true
	})
}

// sha256Hex 计算 SHA-256 哈希并返回小写十六进制字符串
func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// extractDockCredentials 从请求中提取对接凭证（uid 和 key）
// 支持三种格式：application/x-www-form-urlencoded、multipart/form-data、application/json
func extractDockCredentials(w http.ResponseWriter, r *http.Request) (uid, key string) {
	contentType := r.Header.Get("Content-Type")

	// JSON 格式
	if strings.Contains(contentType, "application/json") {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		// 读取 body 并回写（允许后续 Handler 再次读取）
		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			return "", ""
		}
		r.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

		var jsonBody map[string]interface{}
		if err := json.Unmarshal(bodyBytes, &jsonBody); err != nil {
			return "", ""
		}
		if v, ok := jsonBody["uid"]; ok {
			uid = fmt.Sprintf("%v", v)
		}
		if v, ok := jsonBody["key"]; ok {
			key = fmt.Sprintf("%v", v)
		}
		return uid, key
	}

	// 表单格式（form-urlencoded 或 multipart/form-data）
	if strings.Contains(contentType, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, 3<<20)
		_ = r.ParseMultipartForm(2 << 20) // 2MB 足够表单字段
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		_ = r.ParseForm()
	}
	uid = r.FormValue("uid")
	key = r.FormValue("key")
	return uid, key
}

// CORS中间件 (前端本地联调后端Baota时使用，上线打包部署同源后可直接在路由处摘除)

// securityHeadersMiddleware 安全响应头（防 MIME 嗅探 + 防点击劫持）
// 注：HSTS 和 CSP 由 Nginx 层配置，Go 作为纯 API 服务无需设置
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// ================================
// 验证码与防刷模块 (基于 Redis 解决 OOM)
// ================================

// checkCaptchaRefreshRate 检查验证码刷新频率 (1分钟内限制刷新次数)
func checkCaptchaRefreshRate(ip string) bool {
	allowed, count, err := redisAtomicFixedWindowAllow(CaptchaRateCache, ip, captchaRefreshLimit, time.Minute)
	if err != nil {
		zap.L().Warn("验证码刷新限流Redis计数失败，临时放行",
			zap.String("ip", ip),
			zap.Error(err),
		)
		return true
	}

	if !allowed {
		zap.L().Warn("验证码刷新过于频繁",
			zap.String("ip", ip),
			zap.Int64("count", count),
		)
		return false
	}

	return true
}

// ================================
// 网络与请求辅助函数
// ================================

func recordActivity(uid int64, r *http.Request) {
	now := time.Now()
	UserActivityCache.Set(uid, UserActivity{
		LastOperationTime: now.Format("2006-01-02 15:04:05"),
		LastOperationIP:   getClientIP(r),
		LastSeen:          now,
	}, CacheDefaultTTL)
}

// ================================
// 缓存声明周期管理
// ================================

func initCache() error {
	UserCache = NewRedisJSONCache[string, *CachedUserInfo](RedisDBUserRuntime, "user:info", 2*time.Minute)
	TokenCache = NewRedisJSONCache[string, string](RedisDBAuthSecurity, "auth:refresh_token", 7*24*time.Hour)
	UserActivityCache = NewRedisJSONCache[int64, UserActivity](RedisDBUserRuntime, "user:activity", 1*time.Hour)
	PuzzleCaptchaCache = NewRedisJSONCache[string, *PuzzleCaptchaRecord](RedisDBAuthSecurity, "captcha:puzzle", puzzleCaptchaTTL)
	PuzzleCaptchaTicketCache = NewRedisJSONCache[string, *PuzzleCaptchaTicketRecord](RedisDBAuthSecurity, "captcha:puzzle_ticket", puzzleCaptchaTicketTTL)
	PendingLogin2FACache = NewRedisJSONCache[string, *PendingLogin2FARecord](RedisDBAuthSecurity, "auth:pending_login_2fa", puzzlePendingLoginTTL)
	PendingLogin2FATryCache = NewRedisJSONCache[string, int](RedisDBAuthSecurity, "auth:pending_login_2fa_try", puzzlePendingLoginTTL)
	ForgotPasswordCache = NewRedisJSONCache[string, *ForgotPasswordRecord](RedisDBAuthSecurity, "auth:forgot_pwd", forgotPasswordTTL)
	ForgotPasswordRateCache = NewRedisJSONCache[string, int](RedisDBAuthSecurity, "auth:forgot_pwd_rate", forgotPasswordUserWindow)
	CaptchaRateCache = NewRedisJSONCache[string, int](RedisDBAuthSecurity, "captcha:rate", 1*time.Minute)
	LoginIPRateCache = NewRedisJSONCache[string, int](RedisDBAuthSecurity, "login:ip_rate", 15*time.Minute)
	LoginCaptchaFailCache = NewRedisJSONCache[string, int](RedisDBAuthSecurity, "login:captcha_fail", loginCaptchaFailureTTL)
	TwoFARateCache = NewRedisJSONCache[string, int](RedisDBAuthSecurity, "2fa:rate", 15*time.Minute)
	RefreshRateCache = NewRedisJSONCache[string, int](RedisDBAuthSecurity, "auth:refresh_rate", 1*time.Minute)
	DockAuthCache = NewRedisJSONCache[string, *DockAuthInfo](RedisDBUserRuntime, "dock:auth", 5*time.Minute)
	SessionMetaCache = NewRedisJSONCache[string, *SessionMeta](RedisDBAuthSecurity, "auth:session_meta", refreshTokenTTL)
	RefreshToSidCache = NewRedisJSONCache[string, string](RedisDBAuthSecurity, "auth:rt_sid", refreshTokenTTL)
	MenuCache = NewRedisJSONCache[string, []*MenuItem](RedisDBCatalog, "menu", CacheNoTTL)
	return nil
}

func invalidateUserCache(uid int64) {
	key := fmt.Sprintf("user_%d", uid)
	UserCache.Delete(key)
}

func getCachedUserInfo(uid int64) (*CachedUserInfo, error) {
	key := fmt.Sprintf("user_%d", uid)
	item := UserCache.Get(key)
	if item == nil {
		return nil, fmt.Errorf("cache miss")
	}
	return item.Value(), nil
}

func setCachedUserInfo(uid int64, info *CachedUserInfo) {
	key := fmt.Sprintf("user_%d", uid)
	UserCache.Set(key, info, CacheDefaultTTL)
}

func getMenusCached() ([]*MenuItem, error) {
	const menuCacheKey = "menu_tree"
	item := MenuCache.Get(menuCacheKey)
	if item != nil {
		return deepCopyMenus(item.Value()), nil
	}

	roots, err := loadMenusFromDB()
	if err != nil {
		return nil, err
	}

	MenuCache.Set(menuCacheKey, roots, CacheNoTTL)
	return deepCopyMenus(roots), nil
}

func invalidateMenuCache() {
	const menuCacheKey = "menu_tree"
	MenuCache.Delete(menuCacheKey)
}

func mustParseInt64(s string) int64 {
	v, _ := strconv.ParseInt(s, 10, 64)
	return v
}

// ================================
// 高性能异步日志引擎 (MQ 模式)
// ================================

// insertRequestLog 为通过 API 对接鉴权的请求添加日志标题前缀。
func insertRequestLog(ctx context.Context, title, content string, consumeAmount, remainingAmount decimal.Decimal, uid int64) error {
	if apiRequest, _ := ctx.Value(apiDockRequestContextKey{}).(bool); apiRequest {
		title = "API" + title
	}
	return insertLog(title, content, consumeAmount, remainingAmount, uid)
}

// insertLog 将日志投入批量缓冲队列（非阻塞）
func insertLog(title, content string, consumeAmount, remainingAmount decimal.Decimal, uid int64) error {
	entry := LogEntry{
		Title:           title,
		Content:         content,
		ConsumeAmount:   consumeAmount,
		RemainingAmount: remainingAmount,
		UID:             uid,
		OperationTime:   time.Now(),
	}

	select {
	case logQueue <- entry:
		return nil
	default:
	}

	timer := time.NewTimer(50 * time.Millisecond)
	defer timer.Stop()

	select {
	case logQueue <- entry:
		return nil
	case <-timer.C:
		zap.L().Warn("日志队列已满，丢弃本次资金日志",
			zap.String("title", title),
			zap.Int64("uid", uid),
		)
		return fmt.Errorf("日志队列繁忙")
	}
}

// insertLogSync 单条同步写入日志（降级预案）
func insertLogSync(entry LogEntry) error {
	ctx := context.Background()
	_, err := db.Exec("INSERT INTO lc_study_logs (title, content, operation_time, consume_amount, remaining_amount, uid) VALUES (?, ?, ?, ?, ?, ?)",
		entry.Title, entry.Content, entry.OperationTime.Format("2006-01-02 15:04:05"),
		FormatPrice(entry.ConsumeAmount, ctx), FormatPrice(entry.RemainingAmount, ctx), entry.UID)
	return err
}

// startLogWorker 后台守护进程：按批次与时间窗口刷入数据库（需在 main.go 启动调用）
func startLogWorker(ctx context.Context, batchSize int, flushInterval time.Duration) {
	if batchSize <= 0 {
		batchSize = 100
	}
	if flushInterval <= 0 {
		flushInterval = time.Second
	}

	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()

	batch := make([]LogEntry, 0, batchSize)

	flush := func() {
		if len(batch) == 0 {
			return
		}

		items := batch
		batch = make([]LogEntry, 0, batchSize)

		tx, err := db.Begin()
		if err != nil {
			for _, e := range items {
				_ = insertLogSync(e)
			}
			return
		}

		stmt, err := tx.Prepare("INSERT INTO lc_study_logs (title, content, operation_time, consume_amount, remaining_amount, uid) VALUES (?, ?, ?, ?, ?, ?)")
		if err != nil {
			_ = tx.Rollback()
			for _, e := range items {
				_ = insertLogSync(e)
			}
			return
		}

		ok := true
		for _, e := range items {
			formatCtx := context.Background()
			if _, err := stmt.Exec(
				e.Title,
				e.Content,
				e.OperationTime.Format("2006-01-02 15:04:05"),
				FormatPrice(e.ConsumeAmount, formatCtx),
				FormatPrice(e.RemainingAmount, formatCtx),
				e.UID,
			); err != nil {
				ok = false
				zap.L().Error("批量写入资金日志失败，准备降级单条写入", zap.Error(err))
				break
			}
		}

		_ = stmt.Close()

		if !ok {
			_ = tx.Rollback()
			for _, e := range items {
				_ = insertLogSync(e)
			}
			return
		}

		if err := tx.Commit(); err != nil {
			for _, e := range items {
				_ = insertLogSync(e)
			}
			return
		}
	}

	drain := func() {
		for {
			select {
			case e := <-logQueue:
				batch = append(batch, e)
				if len(batch) >= batchSize {
					flush()
				}
			default:
				flush()
				return
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			drain()
			return
		case e := <-logQueue:
			batch = append(batch, e)
			if len(batch) >= batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

// startOrderLogWorker 后台守护进程：异步批量写入 lc_study_order_logs
func startOrderLogWorker(ctx context.Context, batchSize int, flushInterval time.Duration) {
	if batchSize <= 0 {
		batchSize = 100
	}
	if flushInterval <= 0 {
		flushInterval = time.Second
	}

	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()

	batch := make([]OrderLogEntry, 0, batchSize)

	insertOne := func(e OrderLogEntry) {
		res, err := db.Exec(
			"INSERT INTO lc_study_order_logs (uid, oid, remarks, created_at) VALUES (?, ?, ?, ?)",
			e.UID,
			e.OID,
			e.Remarks,
			e.CreatedAt.Format("2006-01-02 15:04:05"),
		)
		if err != nil {
			zap.L().Error("单条写入订单操作日志失败", zap.Error(err), zap.Int64("uid", e.UID), zap.String("oid", e.OID))
			return
		}

		logID, _ := res.LastInsertId()
		PublishOrderLogToSSE(OrderLogRow{
			ID:       logID,
			OID:      e.OID,
			UID:      fmt.Sprintf("%d", e.UID),
			Remarks:  e.Remarks,
			CreateAt: e.CreatedAt.Format("2006-01-02 15:04:05"),
		})
	}

	flush := func() {
		if len(batch) == 0 {
			return
		}

		items := batch
		batch = make([]OrderLogEntry, 0, batchSize)

		valBuf := strings.Builder{}
		valBuf.WriteString("(?, ?, ?, ?)")
		args := make([]interface{}, 0, len(items)*4)
		args = append(args, items[0].UID, items[0].OID, items[0].Remarks, items[0].CreatedAt.Format("2006-01-02 15:04:05"))

		for i := 1; i < len(items); i++ {
			valBuf.WriteString(", (?, ?, ?, ?)")
			args = append(args, items[i].UID, items[i].OID, items[i].Remarks, items[i].CreatedAt.Format("2006-01-02 15:04:05"))
		}

		query := "INSERT INTO lc_study_order_logs (uid, oid, remarks, created_at) VALUES " + valBuf.String()
		res, err := db.Exec(query, args...)
		if err != nil {
			zap.L().Error("批量写入订单操作日志失败，准备降级单条写入", zap.Error(err))
			for _, item := range items {
				insertOne(item)
			}
			return
		}

		firstID, _ := res.LastInsertId()

		for i := range items {
			logID := int64(0)
			if firstID > 0 {
				logID = firstID + int64(i)
			}
			row := OrderLogRow{
				ID:       logID,
				OID:      items[i].OID,
				UID:      fmt.Sprintf("%d", items[i].UID),
				Remarks:  items[i].Remarks,
				CreateAt: items[i].CreatedAt.Format("2006-01-02 15:04:05"),
			}
			PublishOrderLogToSSE(row)
		}
	}

	drain := func() {
		for {
			select {
			case e := <-orderLogQueue:
				batch = append(batch, e)
				if len(batch) >= batchSize {
					flush()
				}
			default:
				flush()
				return
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			drain()
			return
		case e := <-orderLogQueue:
			batch = append(batch, e)
			if len(batch) >= batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}
