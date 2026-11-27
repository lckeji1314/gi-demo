package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	json "github.com/json-iterator/go"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"
)

// ================================
// 全局变量
// ================================

// regIPCache 用于限制单个 IP 的注册频率 (24小时 TTL)
var regIPCache = NewRedisJSONCache[string, bool](RedisDBAuthSecurity, "reg:ip", 24*time.Hour)

// pendingVerify2FACache 存储待验证操作（2FA 验证通过后执行的变更任务）
// Key: uid|action（如 "123|changePassword"），Value: JSON 结构体 PendingAction
var pendingVerify2FACache = NewRedisJSONCache[string, string](RedisDBAuthSecurity, "2fa:pending", 5*time.Minute)

const max2FAVerifyAttempts = 5

// PendingAction 待执行的变更任务结构体
type PendingAction struct {
	Action   string `json:"action"`          // 操作类型: changePassword|changeUsername|changeIp|changeApiKey|regenerateKey
	NewValue string `json:"newValue"`        // 新值（账号变更传新账号名，其余变更传新IP等）
	OldValue string `json:"oldValue"`        // 旧值（用于日志记录变更前后）
	Money    string `json:"money,omitempty"` // 扣费金额（decimal 字符串）
}

// consume2FAAttempt 原子地占用一次 TOTP 尝试额度（读-判-增由 Redis Lua 一次完成），
// 避免并发请求同时读到 n<max 而全部放行。验证成功后由 clear2FARateLimit 归零。
func consume2FAAttempt(uid int64) bool {
	if TwoFARateCache == nil {
		return true
	}
	n, err := redisAtomicFixedWindowIncr(TwoFARateCache, fmt.Sprintf("%d", uid), 15*time.Minute)
	if err != nil {
		// Redis 异常时保守放行，避免误锁正常用户（其它层仍有 JWT 鉴权保护）
		return true
	}
	return n <= int64(max2FAVerifyAttempts)
}

// clear2FARateLimit TOTP 校验成功后清除该 uid 的失败计数。
func clear2FARateLimit(uid int64) {
	if TwoFARateCache == nil {
		return
	}
	TwoFARateCache.Delete(fmt.Sprintf("%d", uid))
}

// 获取用户信息
func getUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	// 查询用户信息（带 Redis 缓存）
	userInfo, _ := queryUserInfoByUID(uid)
	if userInfo == nil {
		sendError(w, "用户信息不存在", 401)
		return
	}
	roles := parseList(userInfo["roles"])
	permissions := parseList(userInfo["permissions"])

	// 使用 Redis 读取用户活动
	item := UserActivityCache.Get(uid)
	var activity UserActivity
	if item == nil {
		activity = UserActivity{
			LastOperationTime: "--",
			LastOperationIP:   "--",
		}
	} else {
		activity = item.Value()
	}

	resp := map[string]interface{}{
		"uid":               uid,
		"nickname":          userInfo["name"],
		"avatar":            userInfo["avatar"],
		"roles":             roles,
		"permissions":       permissions,
		"lastOperationTime": activity.LastOperationTime,
		"lastOperationIP":   activity.LastOperationIP,
	}
	sendSuccess(w, resp, "获取用户信息成功")
}

func getUserProfileHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	// 记录用户活动信息
	recordActivity(uid, r)

	// 使用 sqlx 结构体映射查询用户资料
	var profileDB UserProfileDB
	err := db.Get(&profileDB, "SELECT name, avatar, roles, permissions, active, user, money, money2, addprice, ip_address, google2fa_secret, yqm, yqprice, notice, tuisongtoken, `dock_key`, `dock_uid`, tongzhi, 2fayz, zxcz_json FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
	if err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "用户不存在", 401)
			return
		}
		sendError(w, "查询失败", 500)
		return
	}

	// 检查账号状态
	if profileDB.Active != nil && *profileDB.Active == 0 {
		sendError(w, "账号已禁用", 403)
		return
	}

	// 解析 roles 与 permissions
	roleList := parseList(SafeStr(profileDB.Roles))
	permList := parseList(SafeStr(profileDB.Permissions))

	// 使用 Redis 读取用户活动
	item := UserActivityCache.Get(uid)
	var activity UserActivity
	if item == nil {
		activity = UserActivity{
			LastOperationTime: "--",
			LastOperationIP:   "--",
		}
	} else {
		activity = item.Value()
	}

	// twoFactorAuth 状态（google2fa_secret 不为空则表示已开启）
	twoFactorAuth := profileDB.Google2FaSecret != nil && *profileDB.Google2FaSecret != ""

	// key 状态（dock_key 不为 "0" 且不为空则表示开启）
	keyEnabled := profileDB.DockKey != nil && *profileDB.DockKey != "" && *profileDB.DockKey != "0"

	// 解析安全场景验证设置（格式：loginVerify|changePasswordVerify|changeApiKeyVerify|changeIpVerify）
	// 默认值：登录验证强制开启，其他都为 true
	securitySettings := map[string]bool{
		"loginVerify":          true, // 登录验证强制开启
		"changePasswordVerify": true,
		"changeApiKeyVerify":   true,
		"changeIpVerify":       true,
	}
	if profileDB.Fayz != nil && *profileDB.Fayz != "" {
		parts := strings.Split(*profileDB.Fayz, "|")
		if len(parts) >= 4 {
			// 格式：loginVerify|changePasswordVerify|changeApiKeyVerify|changeIpVerify
			securitySettings["loginVerify"] = parts[0] == "1"
			securitySettings["changePasswordVerify"] = parts[1] == "1"
			securitySettings["changeApiKeyVerify"] = parts[2] == "1"
			securitySettings["changeIpVerify"] = parts[3] == "1"
		}
	}

	// 返回完整用户信息
	resp := map[string]interface{}{
		"id":                uid,
		"username":          SafeStr(profileDB.User),
		"name":              SafeStr(profileDB.Name),
		"avatar":            SafeStr(profileDB.Avatar),
		"balance":           SafeStr(profileDB.Money),
		"pledgedBalance":    SafeStr(profileDB.Money2),
		"level":             SafeStr(profileDB.Addprice),
		"ipAddress":         SafeStr(profileDB.IpAddress),
		"roles":             roleList,
		"permissions":       permList,
		"twoFactorAuth":     twoFactorAuth,
		"inviteCode":        SafeStr(profileDB.Yqm),
		"inviteLevel":       SafeStr(profileDB.Yqprice),
		"bio":               SafeStr(profileDB.Notice),
		"pushToken":         SafeStr(profileDB.Tuisongtoken),
		"keyStatus":         keyEnabled,
		"dockUid":           SafeStr(profileDB.DockUid), // 对接UID
		"noticeSettings":    SafeStr(profileDB.Tongzhi),
		"zxczJson":          SafeStr(profileDB.ZxczJSON),
		"lastOperationTime": activity.LastOperationTime,
		"lastOperationIP":   activity.LastOperationIP,
		"securitySettings":  securitySettings,
	}
	sendSuccess(w, resp, "获取用户资料成功")
}

// 更新用户资料
func updateProfileHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	var req struct {
		Name                 string  `json:"name"`
		InviteCode           string  `json:"inviteCode"`
		InviteLevel          string  `json:"inviteLevel"`
		Bio                  string  `json:"bio"`
		PushToken            string  `json:"pushToken"`
		NoticeSettings       *string `json:"noticeSettings"`
		LoginVerify          bool    `json:"loginVerify"`
		ChangePasswordVerify bool    `json:"changePasswordVerify"`
		ChangeApiKeyVerify   bool    `json:"changeApiKeyVerify"`
		ChangeIpVerify       bool    `json:"changeIpVerify"`
		ZxczJSON             *string `json:"zxczJson"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	if inviteLevel := strings.TrimSpace(req.InviteLevel); inviteLevel != "" {
		inviteLevelDec, err := decimal.NewFromString(inviteLevel)
		if err != nil {
			sendError(w, "邀请码等级格式错误", 400)
			return
		}
		var userAddprice string
		if err := db.Get(&userAddprice, "SELECT COALESCE(addprice, '') FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil {
			sendError(w, "查询用户等级失败", 500)
			return
		}
		userAddpriceDec, err := decimal.NewFromString(strings.TrimSpace(userAddprice))
		if err == nil && userAddpriceDec.GreaterThan(decimal.Zero) && inviteLevelDec.LessThan(userAddpriceDec) {
			sendError(w, "邀请注册等级不能高于邀请人当前等级", 400)
			return
		}
	}

	// 构建安全设置字符串（格式：loginVerify|changePasswordVerify|changeApiKeyVerify|changeIpVerify）
	securitySettings := fmt.Sprintf("1|%d|%d|%d",
		map[bool]int{true: 1, false: 0}[req.ChangePasswordVerify],
		map[bool]int{true: 1, false: 0}[req.ChangeApiKeyVerify],
		map[bool]int{true: 1, false: 0}[req.ChangeIpVerify],
	)

	// 通知设置仅在请求明确提交时更新，避免其他保存操作清空 tongzhi。
	query := "UPDATE lc_study_user SET name = ?, yqm = ?, yqprice = ?, notice = ?, tuisongtoken = ?, 2fayz = ?"
	args := []interface{}{
		CleanStr(req.Name),
		CleanStr(req.InviteCode),
		CleanStr(req.InviteLevel),
		CleanStr(req.Bio),
		CleanStr(req.PushToken),
		securitySettings,
	}
	if req.NoticeSettings != nil {
		query += ", tongzhi = ?"
		args = append(args, CleanStr(*req.NoticeSettings))
	}
	if req.ZxczJSON != nil {
		var payload interface{}
		if strings.TrimSpace(*req.ZxczJSON) != "" && json.Unmarshal([]byte(*req.ZxczJSON), &payload) != nil {
			sendError(w, "代理充值配置JSON格式错误", 400)
			return
		}
		query += ", zxcz_json = ?"
		args = append(args, CleanStr(*req.ZxczJSON))
	}
	query += " WHERE uid = ?"
	args = append(args, uid)

	_, err := db.Exec(query, args...)
	if err != nil {
		sendError(w, "保存失败", 500)
		return
	}

	invalidateUserCache(uid)
	sendSuccess(w, nil, "保存成功")
}

// 修改密码
func updateUserPasswordHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	var req struct {
		OldPassword string `json:"oldPassword" validate:"required"`
		NewPassword string `json:"newPassword" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求参数错误", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "密码不能为空", 400)
		return
	}

	// 密码强度验证
	if ok, msg := validatePasswordStrength(req.NewPassword); !ok {
		sendError(w, msg, 400)
		return
	}

	// 查询用户密码
	userRow, err := getUserRowByUID(uid)
	if err != nil || userRow == nil {
		sendError(w, "用户不存在", 404)
		return
	}

	// 验证原密码
	passStr := userRow.Pass

	if err := bcrypt.CompareHashAndPassword([]byte(passStr), []byte(req.OldPassword)); err != nil {
		sendError(w, "原密码错误", 401)
		return
	}
	if req.NewPassword == req.OldPassword {
		sendError(w, "新密码不能与原密码相同", 400)
		return
	}

	// 读取安全设置：是否需要2FA验证
	changePwdVerify, _, _ := getUserSecuritySettings(uid)
	has2FA := userRow.Google2FaSecret != ""
	requires2FA := has2FA && changePwdVerify

	if requires2FA {
		cacheKey := fmt.Sprintf("%d|changePassword", uid)
		action := PendingAction{
			Action:   "changePassword",
			NewValue: req.NewPassword,
		}
		data, _ := json.Marshal(action)
		pendingVerify2FACache.Set(cacheKey, string(data), CacheDefaultTTL)
		sendSuccess(w, map[string]interface{}{"requireVerify2FA": true}, "请完成双重验证以继续")
		return
	}

	executePasswordChange(w, r, uid, req.NewPassword)
}

// executePasswordChange 执行密码变更（无扣费）
func executePasswordChange(w http.ResponseWriter, r *http.Request, uid int64, newPassword string) {
	// 更新密码
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcryptCost)
	if err != nil {
		sendError(w, "密码加密失败", 500)
		return
	}
	if err := updateUserPassword(uid, hashedPassword); err != nil {
		sendError(w, "更新密码失败", 500)
		return
	}

	invalidateUserCache(uid)
	sendSuccess(w, nil, "密码修改成功，请重新登录")

	// 异步推送密码修改通知
	clientIP := getClientIPBestEffort(r)
	userRow, _ := getUserRowByUID(uid)
	username := ""
	if userRow != nil {
		username = userRow.User
	}
	PushPasswordChange(uid, username, clientIP, "")
}

// getUserRowByUID 根据UID获取用户信息（包含密码）
func getUserRowByUID(uid int64) (*UserRowDB, error) {
	var userRow UserRowDB
	err := db.Get(&userRow, "SELECT uid, user, pass, `dock_key`, google2fa_secret, dock_uid FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
	if err != nil {
		return nil, err
	}
	return &userRow, nil
}

// updateUsernameHandler 修改账号（需要验证原密码；如开启2FA二次验证则先进入待验证状态）
func updateUsernameHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	var req struct {
		NewUsername string `json:"newUsername" validate:"required"`
		Password    string `json:"password" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求参数错误", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不能为空", 400)
		return
	}
	if len(req.NewUsername) < 3 || len(req.NewUsername) > 20 {
		sendError(w, "账号长度需为3-20位", 400)
		return
	}

	// 查询当前账号（用于日志）
	type usernameRow struct {
		User *string `db:"user"`
	}
	var uRow usernameRow
	_ = db.Get(&uRow, "SELECT user FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
	oldUsername := SafeStr(uRow.User)

	// 验证原密码
	userRow, err := getUserRowByUID(uid)
	if err != nil || userRow == nil {
		sendError(w, "用户不存在", 404)
		return
	}
	passStr := userRow.Pass
	if passStr == "" {
		sendError(w, "用户密码不存在", 400)
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(passStr), []byte(req.Password)); err != nil {
		sendError(w, "密码错误", 401)
		return
	}

	// 检查新账号是否已存在
	existingUser, _ := getUserByUsername(req.NewUsername)
	if existingUser != nil && existingUser.Uid != uid {
		sendError(w, "该账号已被使用", 409)
		return
	}

	// 读取安全设置：是否需要2FA验证（账号变更受密码验证/IP验证开关控制）
	changePwdVerify, _, changeIpVerify := getUserSecuritySettings(uid)
	has2FA := userRow.Google2FaSecret != ""
	requires2FA := has2FA && (changePwdVerify || changeIpVerify)

	if requires2FA {
		// 写入 pending 任务，等待2FA验证通过后执行
		cacheKey := fmt.Sprintf("%d|changeUsername", uid)
		action := PendingAction{
			Action:   "changeUsername",
			NewValue: req.NewUsername,
			OldValue: oldUsername,
		}
		data, _ := json.Marshal(action)
		pendingVerify2FACache.Set(cacheKey, string(data), CacheDefaultTTL)
		sendSuccess(w, map[string]interface{}{"requireVerify2FA": true}, "请完成双重验证以继续")
		return
	}

	executeUsernameChange(w, r, uid, req.NewUsername, oldUsername)
}

// executeUsernameChange 执行账号变更：扣费1元 + insertLog + 更新账号
// 使用原子 SQL 保证并发安全
func executeUsernameChange(w http.ResponseWriter, r *http.Request, uid int64, newUsername, oldUsername string) {
	// 先查询当前余额用于日志记录
	type moneyRow struct {
		Money *string `db:"money"`
	}
	var mRow moneyRow
	if err := db.Get(&mRow, "SELECT money FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil {
		sendError(w, "查询用户失败", 500)
		return
	}
	curMoney, _ := decimal.NewFromString(SafeStr(mRow.Money))
	if curMoney.LessThan(decimal.NewFromFloat(1)) {
		sendError(w, "余额不足，修改账号需1元", 402)
		return
	}

	// 使用原子 SQL：直接扣减余额，同时检查余额充足
	// money = money - 1 保证原子性，WHERE money >= 1 保证不会超扣
	result, err := db.Exec("UPDATE lc_study_user SET money = money - 1 WHERE uid = ? AND money >= 1", uid)
	if err != nil {
		sendError(w, "扣费失败", 500)
		return
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		sendError(w, "余额不足，修改账号需1元", 402)
		return
	}

	// 记录日志（扣费后余额 = 当前余额 - 1）
	newMoney := curMoney.Sub(decimal.NewFromFloat(1))
	_ = insertLog("账号修改", fmt.Sprintf("账号由 %s 修改为 %s，扣费1元", oldUsername, newUsername), decimal.NewFromInt(-1), newMoney, uid)

	// 更新账号
	if _, err := db.Exec("UPDATE lc_study_user SET user = ? WHERE uid = ?", CleanStr(newUsername), uid); err != nil {
		sendError(w, "更新账号失败", 500)
		return
	}

	invalidateUserCache(uid)
	sendSuccess(w, nil, "账号修改成功，扣除1元，请重新登录")
}

// generateSecureTOTPSecret 生成高质量的 TOTP 密钥（160 位 = 20 字节）
func generateSecureTOTPSecret() (string, error) {
	// 使用 crypto/rand 生成 20 字节的高熵随机数
	secret := make([]byte, 20)
	if _, err := rand.Read(secret); err != nil {
		return "", fmt.Errorf("生成密钥失败: %w", err)
	}

	// 转换为 Base32 编码（TOTP 标准格式）
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret), nil
}

// init2FAHandler 初始化2FA（生成二维码和密钥）
func init2FAHandler(w http.ResponseWriter, r *http.Request) {
	// 从 header 获取用户ID（中间件已验证）
	uid := mustGetUID(r)

	// 查询用户信息
	userRow, err := getUserRowByUID(uid)
	if err != nil {
		sendError(w, "查询用户失败", 500)
		return
	}
	if userRow == nil {
		sendError(w, "用户不存在", 404)
		return
	}

	// 如果已启用2FA，返回错误
	google2faStr := userRow.Google2FaSecret
	if google2faStr != "" {
		sendError(w, "2FA已启用，如需重置请先禁用", 400)
		return
	}

	// 生成高质量的 TOTP 密钥（使用 crypto/rand 生成 20 字节高熵随机数）
	secretStr, err := generateSecureTOTPSecret()
	if err != nil {
		sendError(w, "生成密钥失败", 500)
		return
	}

	issuer, _ := GetConfigFromDB("sitename")

	// 手动构建 otpauth URL（使用 SHA1 算法保持最大兼容性）
	otpauthURL := fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&digits=6&period=30&algorithm=SHA1",
		url.PathEscape(issuer),
		url.PathEscape(userRow.User),
		secretStr,
		url.PathEscape(issuer),
	)

	// 将密钥临时存储在内存中（验证时使用），实际存储需要用户验证密码后
	// 密钥有效期设置为10分钟
	// 存储原始 Base32 密钥，不做额外编码
	tempKey := secretStr

	// 存储临时密钥（带TTL）
	temp2FACacheKey := fmt.Sprintf("2fa_setup_%d", uid)
	tempData, _ := json.Marshal(map[string]interface{}{
		"secret": tempKey,
		"expire": time.Now().Add(10 * time.Minute).Unix(),
	})
	TokenCache.Set(temp2FACacheKey, string(tempData), 10*time.Minute)

	sendSuccess(w, map[string]interface{}{
		"secret":     secretStr,
		"qrCodeUrl":  otpauthURL,
		"account":    userRow.User,
		"issuer":     issuer,
		"tempKey":    tempKey,
		"expireTime": 10 * 60, // 10分钟有效期
	}, "")
}

// verify2FAHandler 验证并启用2FA
func verify2FAHandler(w http.ResponseWriter, r *http.Request) {
	// 解析请求体
	var req struct {
		Code     string `json:"code" validate:"required"`
		Password string `json:"password" validate:"required"`
		TempKey  string `json:"tempKey" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求参数错误", 400)
		return
	}

	// 使用 validator 校验
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不能为空", 400)
		return
	}

	// 从 header 获取用户ID（中间件已验证）
	uid := mustGetUID(r)

	// 查询用户信息
	userRow, err := getUserRowByUID(uid)
	if err != nil {
		sendError(w, "查询用户失败", 500)
		return
	}
	if userRow == nil {
		sendError(w, "用户不存在", 404)
		return
	}

	// 验证密码
	passStr := userRow.Pass
	if passStr == "" {
		sendError(w, "用户密码不存在", 400)
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(passStr), []byte(req.Password)); err != nil {
		sendError(w, "密码错误", 401)
		return
	}

	// 验证临时密钥
	temp2FACacheKey := fmt.Sprintf("2fa_setup_%d", uid)
	item := TokenCache.Get(temp2FACacheKey)
	if item == nil {
		sendError(w, "2FA初始化已过期，请重新获取二维码", 400)
		return
	}

	var tempMap map[string]interface{}
	if err := json.Unmarshal([]byte(item.Value()), &tempMap); err != nil {
		sendError(w, "解析临时密钥失败", 500)
		return
	}

	// 检查是否过期（使用安全类型断言）
	expireVal, ok := tempMap["expire"].(float64)
	if !ok || time.Now().Unix() > int64(expireVal) {
		TokenCache.Delete(temp2FACacheKey)
		sendError(w, "2FA初始化已过期，请重新获取二维码", 400)
		return
	}

	// 验证临时密钥是否匹配（使用安全类型断言）
	secretVal, ok := tempMap["secret"].(string)
	if !ok || secretVal != req.TempKey {
		sendError(w, "临时密钥不匹配", 400)
		return
	}
	// 防爆破：限制该用户 TOTP 二次验证的失败次数
	if !consume2FAAttempt(uid) {
		sendError(w, "验证尝试次数过多，请 15 分钟后再试", 429)
		return
	}

	// 验证TOTP验证码（使用标准30秒周期，允许一定时间误差）
	// 密钥已经是 Base32 格式，直接使用
	valid, err := totp.ValidateCustom(req.Code, secretVal, time.Now(), totp.ValidateOpts{
		Period:    30, // 标准30秒周期
		Digits:    6,
		Algorithm: otp.AlgorithmSHA1,
	})
	if !valid {
		sendError(w, "验证码错误或已过期", 400)
		return
	}

	// 验证成功后，将密钥存储到数据库的 google2fa_secret 字段
	// 密钥已经是 Base32 格式，直接存储
	_, err = db.Exec("UPDATE lc_study_user SET google2fa_secret = ? WHERE uid = ?", secretVal, uid)
	if err != nil {
		sendError(w, "启用失败", 500)
		return
	}

	// 清除临时密钥
	TokenCache.Delete(temp2FACacheKey)
	// 清除用户缓存
	invalidateUserCache(uid)

	sendSuccess(w, nil, "2FA启用成功")
}

// disable2FAHandler 禁用2FA
func disable2FAHandler(w http.ResponseWriter, r *http.Request) {
	// 解析请求体
	var req struct {
		Code     string `json:"code" validate:"required"`
		Password string `json:"password" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求参数错误", 400)
		return
	}

	// 使用 validator 校验
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不能为空", 400)
		return
	}

	// 从 header 获取用户ID（中间件已验证）
	uid := mustGetUID(r)

	// 查询用户信息
	userRow, err := getUserRowByUID(uid)
	if err != nil {
		sendError(w, "查询用户失败", 500)
		return
	}
	if userRow == nil {
		sendError(w, "用户不存在", 404)
		return
	}

	// 验证密码
	passStr := userRow.Pass
	if passStr == "" {
		sendError(w, "用户密码不存在", 400)
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(passStr), []byte(req.Password)); err != nil {
		sendError(w, "密码错误", 401)
		return
	}

	// 从 google2fa_secret 字段读取密钥（已经是 Base32 格式）
	google2faStr := userRow.Google2FaSecret
	if google2faStr == "" {
		sendError(w, "2FA未启用", 400)
		return
	}
	if !consume2FAAttempt(uid) {
		sendError(w, "验证尝试次数过多，请 15 分钟后再试", 429)
		return
	}

	// 验证TOTP验证码（使用标准30秒周期，允许一定时间误差）
	valid, err := totp.ValidateCustom(req.Code, google2faStr, time.Now(), totp.ValidateOpts{
		Period:    30, // 标准30秒周期
		Digits:    6,
		Algorithm: otp.AlgorithmSHA1,
	})
	if !valid {
		sendError(w, "验证码错误", 400)
		return
	}

	// 清空数据库中的2FA密钥
	_, err = db.Exec("UPDATE lc_study_user SET google2fa_secret = '' WHERE uid = ?", uid)
	if err != nil {
		sendError(w, "禁用失败", 500)
		return
	}

	// 清除用户缓存
	invalidateUserCache(uid)

	clear2FARateLimit(uid)
	sendSuccess(w, nil, "2FA已禁用")
}

// verify2FACodeHandler 验证2FA验证码（用于二次验证场景：修改密码、修改IP、修改KEY等）
func verify2FACodeHandler(w http.ResponseWriter, r *http.Request) {
	// 解析请求体
	var req struct {
		Code string `json:"code" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求参数错误", 400)
		return
	}

	// 使用 validator 校验
	if err := validate.Struct(req); err != nil {
		sendError(w, "验证码不能为空", 400)
		return
	}

	// 验证码格式验证（6位数字）
	if !regexp.MustCompile(`^\d{6}$`).MatchString(req.Code) {
		sendError(w, "验证码格式错误，必须为6位数字", 400)
		return
	}

	// 从 header 获取用户ID（中间件已验证）
	uid := mustGetUID(r)

	// 查询用户信息
	userRow, err := getUserRowByUID(uid)
	if err != nil {
		log.Printf("[auth] 查询用户失败: uid=%d, err=%v", uid, err)
		sendError(w, "查询用户失败", 500)
		return
	}
	if userRow == nil {
		sendError(w, "用户不存在", 404)
		return
	}

	// 检查是否已绑定2FA（google2fa_secret 不为空）
	google2faStr := userRow.Google2FaSecret
	if google2faStr == "" {
		sendError(w, "未绑定双重验证", 400)
		return
	}
	if !consume2FAAttempt(uid) {
		sendError(w, "验证尝试次数过多，请 15 分钟后再试", 429)
		return
	}

	// 验证TOTP验证码（使用标准30秒周期，仅当前时间周期有效）
	valid, err := totp.ValidateCustom(req.Code, google2faStr, time.Now(), totp.ValidateOpts{
		Period:    30,
		Digits:    6,
		Algorithm: otp.AlgorithmSHA1,
	})
	if !valid {
		sendError(w, "验证码错误或已过期", 400)
		return
	}

	clear2FARateLimit(uid)
	sendSuccess(w, nil, "验证成功")
}

// verifyAndUpdateHandler 验证2FA并执行待定操作（变更密码/账号/IP/KEY等）
func verifyAndUpdateHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code   string `json:"code" validate:"required"`
		Action string `json:"action" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求参数错误", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不能为空", 400)
		return
	}
	if !regexp.MustCompile(`^\d{6}$`).MatchString(req.Code) {
		sendError(w, "验证码格式错误，必须为6位数字", 400)
		return
	}

	uid := mustGetUID(r)
	userRow, err := getUserRowByUID(uid)
	if err != nil || userRow == nil {
		sendError(w, "用户不存在", 404)
		return
	}
	google2faStr := userRow.Google2FaSecret
	if google2faStr == "" {
		sendError(w, "未绑定双重验证", 400)
		return
	}
	if !consume2FAAttempt(uid) {
		sendError(w, "验证尝试次数过多，请 15 分钟后再试", 429)
		return
	}
	valid, err := totp.ValidateCustom(req.Code, google2faStr, time.Now(), totp.ValidateOpts{
		Period:    30,
		Digits:    6,
		Algorithm: otp.AlgorithmSHA1,
	})
	if !valid {
		sendError(w, "验证码错误或已过期", 400)
		return
	}
	clear2FARateLimit(uid)

	// 取出 pending 任务后立即失效，防止重放
	cacheKey := fmt.Sprintf("%d|%s", uid, req.Action)
	item := pendingVerify2FACache.Get(cacheKey)
	if item == nil {
		sendError(w, "验证任务已过期，请重新发起操作", 400)
		return
	}
	var pendingAction PendingAction
	if err := json.Unmarshal([]byte(item.Value()), &pendingAction); err != nil {
		sendError(w, "任务数据异常", 500)
		return
	}
	pendingVerify2FACache.Delete(cacheKey)

	switch req.Action {
	case "changePassword":
		executePasswordChange(w, r, uid, pendingAction.NewValue)
	case "changeUsername":
		executeUsernameChange(w, r, uid, pendingAction.NewValue, pendingAction.OldValue)
	case "changeApiKey":
		executeKeyAction(w, r, uid, pendingAction.NewValue)
	case "regenerateKey":
		executeKeyAction(w, r, uid, pendingAction.NewValue)
	case "changeIp":
		executeIpChange(w, uid, pendingAction.NewValue, pendingAction.OldValue)
	default:
		sendError(w, "未知操作类型", 400)
	}
}

// executeKeyAction 执行 KEY 操作（开通/关闭/更换）
// 安全策略：生成明文 → 返回给前端展示 → SHA-256 哈希后存入数据库（数据库永远不存明文）
func executeKeyAction(w http.ResponseWriter, r *http.Request, uid int64, action string) {
	switch action {
	case "enable":
		newKey := generateDockKey()
		newUid := generateDockUid()
		// 哈希后存库，明文仅返回前端一次
		hashedKey := hashSHA256(newKey)
		hashedUid := hashSHA256(newUid)
		_, err := db.Exec("UPDATE lc_study_user SET dock_key = ?, dock_uid = ? WHERE uid = ?", hashedKey, hashedUid, uid)
		if err != nil {
			sendError(w, "开通失败", 500)
			return
		}
		invalidateUserCache(uid)
		invalidateDockAuthCache(uid)
		sendSuccess(w, map[string]interface{}{"dockUid": newUid, "dockKey": newKey, "keyStatus": true}, "密钥服务开通成功")

	case "disable":
		_, err := db.Exec("UPDATE lc_study_user SET dock_key = '0', dock_uid = '' WHERE uid = ?", uid)
		if err != nil {
			sendError(w, "关闭失败", 500)
			return
		}
		invalidateUserCache(uid)
		invalidateDockAuthCache(uid)
		sendSuccess(w, map[string]interface{}{"keyStatus": false}, "密钥服务已关闭")

	case "regenerate":
		newKey := generateDockKey()
		newUid := generateDockUid()
		// 哈希后存库，明文仅返回前端一次
		hashedKey := hashSHA256(newKey)
		hashedUid := hashSHA256(newUid)
		_, err := db.Exec("UPDATE lc_study_user SET dock_key = ?, dock_uid = ? WHERE uid = ?", hashedKey, hashedUid, uid)
		if err != nil {
			sendError(w, "更换失败", 500)
			return
		}
		invalidateUserCache(uid)
		invalidateDockAuthCache(uid)
		sendSuccess(w, map[string]interface{}{"dockUid": newUid, "dockKey": newKey, "keyStatus": true}, "密钥更换成功")

	default:
		sendError(w, "未知操作", 400)
	}
}

// executeIpChange 执行IP白名单变更（2FA验证通过后调用）
func executeIpChange(w http.ResponseWriter, uid int64, newIpAddress, oldIpAddress string) {
	_, err := db.Exec("UPDATE lc_study_user SET ip_address = ? WHERE uid = ?", CleanStr(newIpAddress), uid)
	if err != nil {
		sendError(w, "IP白名单保存失败", 500)
		return
	}
	invalidateUserCache(uid)
	invalidateDockAuthCache(uid)
	enqueueCfIPSync(uid, oldIpAddress, newIpAddress)
	sendSuccess(w, nil, "IP白名单保存成功")
}

// ================================
// 文件上传
// ================================
// uploadIconHandler 网站图标上传（/api/upload/icon）
// 三重安全防护：请求大小限制 → Magic Bytes 验证 → 解码重编码清洗
func uploadIconHandler(w http.ResponseWriter, r *http.Request) {
	// ---------- 请求体大小硬限制 ----------
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	if err := r.ParseMultipartForm(5 << 20); err != nil {
		sendError(w, "文件大小超出5MB限制", 400)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		sendError(w, "未找到上传文件", 400)
		return
	}
	defer file.Close()

	// ---------- 安全处理图片（Magic Bytes 验证 + 解码重编码清洗；限制边长，Logo 最大显示 36px） ----------
	_, err = ProcessImageToFile(file, "./uploads", "favicon.png", ImageOption{MaxDim: 512})
	if err != nil {
		sendClientSafeError(w, err, "操作失败", 400)
		return
	}
	logoPath := fmt.Sprintf("/uploads/favicon.png?v=%d", time.Now().UnixNano())

	// ---------- 保存路径到配置表 logo 字段 ----------
	ctx := r.Context()
	_, err = db.ExecContext(ctx,
		"INSERT INTO lc_study_config (config_key, config_value) VALUES (?, ?) ON DUPLICATE KEY UPDATE config_value = VALUES(config_value)",
		"logo", logoPath)
	if err != nil {
		sendError(w, "保存配置失败", 500)
		return
	}

	deleteCachedConfig("logo")
	InvalidateDictDataCache()
	_ = header // 原始文件名已丢弃，不使用
	sendSuccess(w, map[string]string{"path": logoPath}, "上传成功")
}

// ================================
// 运动平台配置接口
// ================================

// SportsConfigResponse 运动配置响应结构
// Value 类型使用 json.RawMessage，完美兼容 jsoniter
type SportsConfigResponse map[string]json.RawMessage

// isSupportedSportsConfigCode reports whether a platform has an active config editor.
func isSupportedSportsConfigCode(code string) bool {
	switch code {
	case "juzi", "pojie", "xingtu", "whale_group", "leidian", "shandian", "killer_sports":
		return true
	default:
		return false
	}
}

// getSportsConfigHandler 获取所有运动配置
func getSportsConfigHandler(w http.ResponseWriter, r *http.Request) {
	// 1. 尝试从缓存读取复合配置
	if val, ok := getCachedConfig("all_sports_configs"); ok && val != "" {
		var cachedResult SportsConfigResponse
		if err := json.Unmarshal([]byte(val), &cachedResult); err == nil {
			for code := range cachedResult {
				if !isSupportedSportsConfigCode(code) {
					delete(cachedResult, code)
				}
			}
			sendSuccess(w, jzRedactSportsConfig(pjRedactSportsConfig(cachedResult)), "获取成功(走缓存)")
			return
		}
	}

	// 2. 缓存未命中，查库
	ctx := r.Context()
	rows, err := db.QueryContext(ctx, "SELECT config_key, config_value FROM lc_study_config WHERE config_key LIKE 'sports_config_%'")
	if err != nil {
		sendError(w, "查询配置失败", 500)
		return
	}
	defer rows.Close()

	result := make(SportsConfigResponse)
	for rows.Next() {
		var configKey, configValue string
		if err := rows.Scan(&configKey, &configValue); err != nil {
			continue
		}

		// 提取平台代码 (sports_config_lepao -> lepao)
		platform := strings.TrimPrefix(configKey, "sports_config_")
		if platform == configKey || !isSupportedSportsConfigCode(platform) {
			continue
		}

		// 数据库里取出来的已经是 JSON 字符串，防止空值报错
		if configValue == "" {
			configValue = "{}"
		}

		// 强转为 json.RawMessage，让 goccy 原样输出
		result[platform] = json.RawMessage(configValue)
	}

	if err := rows.Err(); err != nil {
		sendError(w, "读取配置出错", 500)
		return
	}

	// 3. 序列化并写入缓存 (复用 utils.go 里的 setCachedConfig)
	if cacheBytes, err := json.Marshal(result); err == nil {
		setCachedConfig("all_sports_configs", string(cacheBytes))
	}

	sendSuccess(w, jzRedactSportsConfig(pjRedactSportsConfig(result)), "获取成功")
}

// SaveSportsConfigRequest 保存运动配置请求结构
type SaveSportsConfigRequest struct {
	Code string `json:"code"`
	// 使用 jsoniter 提供的 json.RawMessage 接收任意 JSON 流
	Config json.RawMessage `json:"config"`
}

// saveSportsConfigHandler 保存单个平台配置
func saveSportsConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req SaveSportsConfigRequest
	// jsoniter 会在遇到 RawMessage 时直接把对应的字节段截取下来
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}

	// 参数校验
	if req.Code == "" {
		sendError(w, "平台代码不能为空", 400)
		return
	}

	if !isSupportedSportsConfigCode(req.Code) {
		sendError(w, "不支持的运动平台", 400)
		return
	}

	// 基础拦截，防止前端传 null
	if len(req.Config) == 0 || string(req.Config) == "null" {
		sendError(w, "配置内容不能为空", 400)
		return
	}

	if req.Code == "xingtu" {
		if err := xtValidateConfig(req.Config); err != nil {
			sendError(w, err.Error(), 400)
			return
		}
	}
	if req.Code == "pojie" {
		prepared, err := pjPrepareConfig(req.Config)
		if err != nil {
			sendError(w, err.Error(), 400)
			return
		}
		req.Config = prepared
	}
	if req.Code == "juzi" {
		prepared, err := jzPrepareConfig(req.Config)
		if err != nil {
			sendError(w, err.Error(), 400)
			return
		}
		req.Config = prepared
	}
	if req.Code == "killer_sports" {
		var config KillerSportsConfig
		if err := json.Unmarshal(req.Config, &config); err != nil || config.HighestLevel <= 0 {
			sendError(w, "请填写大于0的本站最高等级", 400)
			return
		}
	}

	// 拼接实际数据库 Key
	dbKey := "sports_config_" + req.Code

	// req.Config 已经是 []byte，直接强转为 string 存入数据库
	configJSONStr := string(req.Config)

	// 使用 INSERT ... ON DUPLICATE KEY UPDATE 存入数据库
	_, err := db.ExecContext(ctx,
		"INSERT INTO lc_study_config (config_key, config_value) VALUES (?, ?) ON DUPLICATE KEY UPDATE config_value = VALUES(config_value)",
		dbKey, configJSONStr)

	if err != nil {
		sendError(w, "保存配置失败，请稍后重试", 500)
		return
	}

	// 数据库保存成功后，主动清除复合缓存，使得下次读取时重新加载
	deleteCachedConfig("all_sports_configs")
	// 同时清除单个 key 的缓存（如果其他地方有用到精确查询的话）
	deleteCachedConfig(dbKey)

	InvalidateDictDataCache()
	sendSuccess(w, nil, "保存成功")
}

// getPaperConfigHandler 获取论文服务配置
func getPaperConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var configValue string
	err := db.QueryRowContext(ctx, "SELECT config_value FROM lc_study_config WHERE config_key = 'paper_config'").Scan(&configValue)
	if err != nil {
		// 配置不存在，返回空对象
		sendSuccess(w, map[string]interface{}{}, "获取成功")
		return
	}

	// 返回 JSON 字符串
	sendSuccess(w, configValue, "获取成功")
}

// SavePaperConfigRequest 保存论文配置请求结构
type SavePaperConfigRequest struct {
	Code   string          `json:"code"`
	Config json.RawMessage `json:"config"`
}

// savePaperConfigHandler 保存论文服务配置
func savePaperConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req SavePaperConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}

	// 参数校验
	if req.Code == "" {
		sendError(w, "配置代码不能为空", 400)
		return
	}

	// 基础拦截，防止前端传 null
	if len(req.Config) == 0 || string(req.Config) == "null" {
		sendError(w, "配置内容不能为空", 400)
		return
	}

	// req.Config 已经是 []byte，直接强转为 string 存入数据库
	configJSONStr := string(req.Config)

	// 使用 INSERT ... ON DUPLICATE KEY UPDATE 存入数据库
	_, err := db.ExecContext(ctx,
		"INSERT INTO lc_study_config (config_key, config_value) VALUES (?, ?) ON DUPLICATE KEY UPDATE config_value = VALUES(config_value)",
		"paper_config", configJSONStr)

	if err != nil {
		sendError(w, "保存配置失败，请稍后重试", 500)
		return
	}

	deleteCachedConfig("paper_config")
	InvalidateDictDataCache()
	sendSuccess(w, nil, "保存成功")
}
