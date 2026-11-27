package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/go-webauthn/webauthn/protocol"
	webauthnlib "github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
)

const (
	passkeySessionTTL     = 5 * time.Minute
	passkeyOperationTTL   = 5 * time.Second
	passkeyMaxBodyBytes   = 256 * 1024
	passkeySessionPrefix  = "auth:passkey:session:"
	passkeySessionCookie  = "passkey_session"
	passkeyRateLimit      = 30
	passkeyBrowserTimeout = 30 * time.Second
)

var (
	passkeyWebAuthn       *webauthnlib.WebAuthn
	passkeyUserHandleKey  []byte
	errPasskeyRateLimited = errors.New("passkey request rate limit exceeded")
)

// passkeySessionRecord is kept server-side; the browser only receives the opaque ID.
type passkeySessionRecord struct {
	UID      int64                   `json:"uid"`
	Ceremony string                  `json:"ceremony"`
	Session  webauthnlib.SessionData `json:"session"`
}

type passkeyCredentialRow struct {
	ID             int64  `db:"id"`
	UID            int64  `db:"uid"`
	RPID           string `db:"rp_id"`
	CredentialID   []byte `db:"credential_id"`
	CredentialHash []byte `db:"credential_id_hash"`
	UserHandle     []byte `db:"user_handle"`
	CredentialJSON string `db:"credential_json"`
	DeviceName     string `db:"device_name"`
	SignCount      uint64 `db:"sign_count"`
	UserVerified   int    `db:"user_verified"`
	BackupEligible int    `db:"backup_eligible"`
	BackupState    int    `db:"backup_state"`
}

type passkeyUserRow struct {
	UID      int64          `db:"uid"`
	Username string         `db:"user"`
	Name     sql.NullString `db:"name"`
	Active   int            `db:"active"`
}

// passkeyUser adapts the existing lc_study_user record to webauthn.User.
type passkeyUser struct {
	uid         int64
	username    string
	displayName string
	userHandle  []byte
	credentials []webauthnlib.Credential
}

func (u *passkeyUser) WebAuthnID() []byte {
	return append([]byte(nil), u.userHandle...)
}

func (u *passkeyUser) WebAuthnName() string {
	return u.username
}

func (u *passkeyUser) WebAuthnDisplayName() string {
	return u.displayName
}

func (u *passkeyUser) WebAuthnCredentials() []webauthnlib.Credential {
	return append([]webauthnlib.Credential(nil), u.credentials...)
}

// initPasskeyService enables Passkey only when a valid RP configuration exists.
// Development gets a localhost-only default; production must configure its own domain.
func initPasskeyService() error {
	rpID := strings.TrimSpace(os.Getenv("WEBAUTHN_RP_ID"))
	origins := passkeyCSVEnv("WEBAUTHN_ORIGINS")
	if rpID == "" && len(origins) == 0 {
		env := strings.ToLower(strings.TrimSpace(getEnv("APP_ENV", "")))
		if env == "development" || env == "dev" {
			rpID = "localhost"
			origins = []string{
				"http://localhost:5173", "http://localhost:4173",
				"http://localhost:8080", "http://localhost:18080",
			}
		}
	}
	if rpID == "" && len(origins) == 0 {
		log.Println("Passkey 未配置 WEBAUTHN_RP_ID/WEBAUTHN_ORIGINS，功能保持关闭")
		return nil
	}
	if rpID == "" || len(origins) == 0 {
		return fmt.Errorf("WEBAUTHN_RP_ID 与 WEBAUTHN_ORIGINS 必须同时配置")
	}

	secret := strings.TrimSpace(os.Getenv("WEBAUTHN_USER_HANDLE_SECRET"))
	if secret == "" {
		secret = strings.TrimSpace(os.Getenv("JWT_SECRET"))
	}
	if secret == "" {
		return fmt.Errorf("WEBAUTHN_USER_HANDLE_SECRET 或 JWT_SECRET 未配置")
	}
	if len([]byte(secret)) < 32 {
		return fmt.Errorf("WEBAUTHN_USER_HANDLE_SECRET 至少需要 32 字节")
	}
	passkeyUserHandleKey = []byte(secret)
	rpDisplayName, nameErr := GetConfigFromDB("sitename")
	rpDisplayName = strings.TrimSpace(rpDisplayName)
	if nameErr != nil {
		log.Printf("读取 sitename 失败，Passkey 名称回退为 RP ID: %v", nameErr)
	}
	if rpDisplayName == "" {
		rpDisplayName = rpID
	}

	service, err := webauthnlib.New(&webauthnlib.Config{
		RPID:                  rpID,
		RPDisplayName:         rpDisplayName,
		RPOrigins:             origins,
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			UserVerification: protocol.VerificationRequired,
		},
		Timeouts: webauthnlib.TimeoutsConfig{
			Login: webauthnlib.TimeoutConfig{
				Enforce:    true,
				Timeout:    passkeyBrowserTimeout,
				TimeoutUVD: passkeyBrowserTimeout,
			},
			Registration: webauthnlib.TimeoutConfig{
				Enforce:    true,
				Timeout:    passkeyBrowserTimeout,
				TimeoutUVD: passkeyBrowserTimeout,
			},
		},
	})
	if err != nil {
		return fmt.Errorf("初始化 WebAuthn 失败: %w", err)
	}
	passkeyWebAuthn = service
	log.Printf("Passkey 已启用: rp_id=%s origins=%s", rpID, strings.Join(origins, ","))
	return nil
}

func passkeyCSVEnv(name string) []string {
	parts := strings.Split(os.Getenv(name), ",")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			values = append(values, strings.TrimRight(part, "/"))
		}
	}
	return values
}

func ensurePasskeySchema() error {
	if passkeyWebAuthn == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), passkeyOperationTTL)
	defer cancel()
	_, err := db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS lc_study_passkey_credentials (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  uid BIGINT NOT NULL,
  rp_id VARCHAR(255) NOT NULL,
  credential_id VARBINARY(1023) NOT NULL,
  credential_id_hash BINARY(32) NOT NULL,
  user_handle VARBINARY(64) NOT NULL,
  credential_json MEDIUMTEXT NOT NULL,
  device_name VARCHAR(100) NOT NULL DEFAULT '',
  sign_count BIGINT UNSIGNED NOT NULL DEFAULT 0,
  user_verified TINYINT(1) NOT NULL DEFAULT 0,
  backup_eligible TINYINT(1) NOT NULL DEFAULT 0,
  backup_state TINYINT(1) NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_used_at DATETIME NULL,
  revoked_at DATETIME NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_lc_passkey_credential_hash (credential_id_hash),
  KEY idx_lc_passkey_uid (uid, revoked_at),
  KEY idx_lc_passkey_user_handle (user_handle)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
	if err != nil {
		return fmt.Errorf("创建 Passkey 凭据表失败: %w", err)
	}
	return nil
}

func passkeyUserHandle(uid int64) []byte {
	mac := hmac.New(sha256.New, passkeyUserHandleKey)
	_, _ = mac.Write([]byte("gi-demo-passkey-user:"))
	var encoded [8]byte
	binary.BigEndian.PutUint64(encoded[:], uint64(uid))
	_, _ = mac.Write(encoded[:])
	return mac.Sum(nil)
}

func passkeyCredentialHash(id []byte) []byte {
	sum := sha256.Sum256(id)
	return sum[:]
}

func passkeyServiceAvailable(w http.ResponseWriter) bool {
	if passkeyWebAuthn != nil {
		return true
	}
	sendError(w, "通行密钥功能尚未配置", http.StatusServiceUnavailable)
	return false
}

func passkeyNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}

func passkeyStatusHandler(w http.ResponseWriter, _ *http.Request) {
	passkeyNoStore(w)
	sendSuccess(w, map[string]interface{}{
		"enabled": passkeyWebAuthn != nil,
	}, "获取成功")
}

// passkeyOriginForRequest binds each ceremony to the exact browser origin that
// initiated it. Never derive this from Host or accept an arbitrary Origin.
func passkeyOriginForRequest(r *http.Request) (string, error) {
	origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
	if origin == "" || strings.EqualFold(origin, "null") {
		return "", errors.New("missing browser origin")
	}
	for _, allowed := range passkeyWebAuthn.Config.RPOrigins {
		if strings.EqualFold(strings.TrimRight(allowed, "/"), origin) {
			return origin, nil
		}
	}
	return "", errors.New("origin is not allowed")
}

func checkPasskeyRateLimit(r *http.Request) error {
	if LoginIPRateCache == nil {
		return nil
	}
	key := "passkey:" + getClientIPBestEffort(r)
	allowed, _, err := redisAtomicFixedWindowAllow(LoginIPRateCache, key, passkeyRateLimit, time.Minute)
	if err != nil {
		return err
	}
	if !allowed {
		return errPasskeyRateLimited
	}
	return nil
}

func passkeySessionKey(id string) string {
	return passkeySessionPrefix + id
}

func savePasskeySession(id string, record passkeySessionRecord) error {
	client, err := GetRedisClient(RedisDBAuthSecurity)
	if err != nil {
		return err
	}
	raw, err := stdjson.Marshal(record)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), passkeyOperationTTL)
	defer cancel()
	return client.Set(ctx, passkeySessionKey(id), raw, passkeySessionTTL).Err()
}

// takePasskeySession uses Redis GETDEL so a challenge can never be consumed twice.
func takePasskeySession(id string) (*passkeySessionRecord, error) {
	client, err := GetRedisClient(RedisDBAuthSecurity)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), passkeyOperationTTL)
	defer cancel()
	raw, err := client.GetDel(ctx, passkeySessionKey(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var record passkeySessionRecord
	if err := stdjson.Unmarshal(raw, &record); err != nil {
		return nil, err
	}
	return &record, nil
}

func passkeySessionID(r *http.Request) (string, error) {
	headerID := strings.TrimSpace(r.Header.Get("X-Passkey-Session"))
	cookie, cookieErr := r.Cookie(passkeySessionCookie)
	cookieID := ""
	if cookieErr == nil {
		cookieID = strings.TrimSpace(cookie.Value)
	}
	if headerID != "" && cookieID != "" && headerID != cookieID {
		return "", errors.New("passkey session mismatch")
	}
	id := headerID
	if id == "" {
		id = cookieID
	}
	if _, err := uuid.Parse(id); err != nil {
		return "", errors.New("invalid passkey session")
	}
	return id, nil
}

func setPasskeySessionCookie(w http.ResponseWriter, r *http.Request, id string) {
	isSecure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     passkeySessionCookie,
		Value:    id,
		Path:     "/api/user/passkey",
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: authCookieSameSite(),
		MaxAge:   int(passkeySessionTTL.Seconds()),
	})
}

func clearPasskeySessionCookie(w http.ResponseWriter, r *http.Request) {
	isSecure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     passkeySessionCookie,
		Value:    "",
		Path:     "/api/user/passkey",
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: authCookieSameSite(),
		MaxAge:   -1,
	})
}

func loadPasskeyUser(ctx context.Context, uid int64) (*passkeyUser, error) {
	if uid <= 0 {
		return nil, errors.New("invalid user")
	}
	var row passkeyUserRow
	if err := db.GetContext(ctx, &row, "SELECT uid, user, name, active FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil {
		return nil, err
	}
	if row.Active != 1 {
		return nil, errors.New("user inactive")
	}

	var rows []passkeyCredentialRow
	if err := db.SelectContext(ctx, &rows, `
SELECT id, uid, rp_id, credential_id, credential_id_hash, user_handle, credential_json,
       device_name, sign_count, user_verified, backup_eligible, backup_state
FROM lc_study_passkey_credentials
WHERE uid = ? AND rp_id = ? AND revoked_at IS NULL
ORDER BY id ASC`, uid, passkeyWebAuthn.Config.RPID); err != nil {
		return nil, err
	}

	userHandle := passkeyUserHandle(uid)
	user := &passkeyUser{
		uid:         uid,
		username:    row.Username,
		displayName: row.Username,
		userHandle:  userHandle,
		credentials: make([]webauthnlib.Credential, 0, len(rows)),
	}
	if row.Name.Valid && strings.TrimSpace(row.Name.String) != "" {
		user.displayName = row.Name.String
	}
	for _, stored := range rows {
		if !bytes.Equal(stored.UserHandle, userHandle) {
			return nil, errors.New("passkey user handle mismatch")
		}
		var credential webauthnlib.Credential
		if err := stdjson.Unmarshal([]byte(stored.CredentialJSON), &credential); err != nil {
			return nil, fmt.Errorf("读取 Passkey 凭据失败: %w", err)
		}
		if !bytes.Equal(credential.ID, stored.CredentialID) {
			return nil, errors.New("passkey credential id mismatch")
		}
		user.credentials = append(user.credentials, credential)
	}
	return user, nil
}

func loadPasskeyUserByCredential(ctx context.Context, rawID, userHandle []byte) (*passkeyUser, *passkeyCredentialRow, error) {
	hash := passkeyCredentialHash(rawID)
	var row passkeyCredentialRow
	err := db.GetContext(ctx, &row, `
SELECT id, uid, rp_id, credential_id, credential_id_hash, user_handle, credential_json,
       device_name, sign_count, user_verified, backup_eligible, backup_state
FROM lc_study_passkey_credentials
WHERE credential_id_hash = ? AND rp_id = ? AND revoked_at IS NULL LIMIT 1`, hash, passkeyWebAuthn.Config.RPID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if !bytes.Equal(row.CredentialID, rawID) || !bytes.Equal(row.UserHandle, userHandle) {
		return nil, nil, nil
	}
	user, err := loadPasskeyUser(ctx, row.UID)
	if err != nil {
		return nil, nil, err
	}
	return user, &row, nil
}

func sanitizePasskeyDeviceName(name string) string {
	return strings.TrimSpace(strings.Map(func(char rune) rune {
		if unicode.IsControl(char) {
			return -1
		}
		return char
	}, name))
}

func passkeyDeviceName(r *http.Request) string {
	rawName := strings.TrimSpace(r.Header.Get("X-Passkey-Device-Name"))
	name, err := url.PathUnescape(rawName)
	if err != nil {
		name = rawName
	}
	name = sanitizePasskeyDeviceName(name)
	if name == "" {
		return "我的设备（Chrome浏览器）"
	}
	if len([]rune(name)) > 100 {
		name = string([]rune(name)[:100])
	}
	return name
}

func passkeyRegisterOptionsHandler(w http.ResponseWriter, r *http.Request) {
	passkeyNoStore(w)
	if !passkeyServiceAvailable(w) {
		return
	}
	if err := checkPasskeyRateLimit(r); err != nil {
		if errors.Is(err, errPasskeyRateLimited) {
			sendError(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
		} else {
			sendError(w, "通行密钥服务暂不可用", http.StatusServiceUnavailable)
		}
		return
	}
	uid := mustGetUID(r)
	origin, err := passkeyOriginForRequest(r)
	if err != nil {
		sendError(w, "通行密钥请求来源无效", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), passkeyOperationTTL)
	defer cancel()
	user, err := loadPasskeyUser(ctx, uid)
	if err != nil {
		sendError(w, "无法读取账户信息", http.StatusInternalServerError)
		return
	}
	creation, session, err := passkeyWebAuthn.BeginRegistration(
		user,
		webauthnlib.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthnlib.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationRequired,
		}),
		webauthnlib.WithExclusions(webauthnlib.Credentials(user.WebAuthnCredentials()).CredentialDescriptors()),
		webauthnlib.WithRegistrationOrigin(origin),
	)
	if err != nil {
		sendError(w, "无法生成通行密钥注册请求", http.StatusInternalServerError)
		return
	}
	sessionID := uuid.NewString()
	if err := savePasskeySession(sessionID, passkeySessionRecord{UID: uid, Ceremony: "registration", Session: *session}); err != nil {
		sendError(w, "无法保存注册会话", http.StatusServiceUnavailable)
		return
	}
	setPasskeySessionCookie(w, r, sessionID)
	sendSuccess(w, map[string]interface{}{"sessionId": sessionID, "options": creation}, "请完成通行密钥验证")
}

func passkeyRegisterVerifyHandler(w http.ResponseWriter, r *http.Request) {
	passkeyNoStore(w)
	if !passkeyServiceAvailable(w) {
		return
	}
	if err := checkPasskeyRateLimit(r); err != nil {
		sendError(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
		return
	}
	sessionID, err := passkeySessionID(r)
	if err != nil {
		sendError(w, "注册会话无效，请重新开始", http.StatusBadRequest)
		return
	}
	defer clearPasskeySessionCookie(w, r)
	record, err := takePasskeySession(sessionID)
	if err != nil || record == nil || record.Ceremony != "registration" {
		sendError(w, "注册会话已失效，请重新开始", http.StatusBadRequest)
		return
	}
	uid := mustGetUID(r)
	if record.UID != uid {
		sendError(w, "注册会话与当前账户不匹配", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), passkeyOperationTTL)
	defer cancel()
	user, err := loadPasskeyUser(ctx, uid)
	if err != nil {
		sendError(w, "无法读取账户信息", http.StatusInternalServerError)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, passkeyMaxBodyBytes)
	credential, err := passkeyWebAuthn.FinishRegistration(user, record.Session, r)
	if err != nil || credential == nil {
		log.Printf("[SECURITY] Passkey 注册验证失败 uid=%d err=%v", uid, err)
		sendError(w, "通行密钥验证失败，请重试", http.StatusBadRequest)
		return
	}
	if len(credential.ID) == 0 || len(credential.ID) > 1023 {
		sendError(w, "通行密钥数据无效", http.StatusBadRequest)
		return
	}
	credentialJSON, err := stdjson.Marshal(credential)
	if err != nil {
		sendError(w, "保存通行密钥失败", http.StatusInternalServerError)
		return
	}
	hash := passkeyCredentialHash(credential.ID)
	_, err = db.ExecContext(ctx, `
INSERT INTO lc_study_passkey_credentials
  (uid, rp_id, credential_id, credential_id_hash, user_handle, credential_json, device_name,
   sign_count, user_verified, backup_eligible, backup_state)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uid,
		passkeyWebAuthn.Config.RPID,
		credential.ID,
		hash,
		user.WebAuthnID(),
		string(credentialJSON),
		passkeyDeviceName(r),
		credential.Authenticator.SignCount,
		boolToInt(credential.Flags.UserVerified),
		boolToInt(credential.Flags.BackupEligible),
		boolToInt(credential.Flags.BackupState),
	)
	if err != nil {
		// The unique credential hash turns duplicate registration into a safe retryable error.
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			sendError(w, "该通行密钥已经绑定", http.StatusConflict)
			return
		}
		sendError(w, "保存通行密钥失败", http.StatusInternalServerError)
		return
	}
	sendSuccess(w, nil, "通行密钥绑定成功")
}

func passkeyLoginOptionsHandler(w http.ResponseWriter, r *http.Request) {
	passkeyNoStore(w)
	if !passkeyServiceAvailable(w) {
		return
	}
	if err := checkPasskeyRateLimit(r); err != nil {
		if errors.Is(err, errPasskeyRateLimited) {
			sendError(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
		} else {
			sendError(w, "通行密钥服务暂不可用", http.StatusServiceUnavailable)
		}
		return
	}
	origin, err := passkeyOriginForRequest(r)
	if err != nil {
		sendError(w, "通行密钥请求来源无效", http.StatusForbidden)
		return
	}
	assertion, session, err := passkeyWebAuthn.BeginDiscoverableLogin(
		webauthnlib.WithUserVerification(protocol.VerificationRequired),
		webauthnlib.WithLoginOrigin(origin),
	)
	if err != nil {
		sendError(w, "无法生成通行密钥登录请求", http.StatusInternalServerError)
		return
	}
	sessionID := uuid.NewString()
	if err := savePasskeySession(sessionID, passkeySessionRecord{Ceremony: "authentication", Session: *session}); err != nil {
		sendError(w, "无法保存登录会话", http.StatusServiceUnavailable)
		return
	}
	setPasskeySessionCookie(w, r, sessionID)
	sendSuccess(w, map[string]interface{}{"sessionId": sessionID, "options": assertion}, "请完成通行密钥验证")
}

func passkeyLoginVerifyHandler(s *AuthService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		passkeyNoStore(w)
		if !passkeyServiceAvailable(w) {
			return
		}
		if err := checkPasskeyRateLimit(r); err != nil {
			if errors.Is(err, errPasskeyRateLimited) {
				sendError(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
			} else {
				sendError(w, "通行密钥服务暂不可用", http.StatusServiceUnavailable)
			}
			return
		}
		sessionID, err := passkeySessionID(r)
		if err != nil {
			sendError(w, "登录会话无效，请重新开始", http.StatusBadRequest)
			return
		}
		defer clearPasskeySessionCookie(w, r)
		record, err := takePasskeySession(sessionID)
		if err != nil || record == nil || record.Ceremony != "authentication" {
			sendError(w, "登录会话已失效，请重新开始", http.StatusUnauthorized)
			return
		}
		var validatedUser *passkeyUser
		var storedRow *passkeyCredentialRow
		lookupCtx, lookupCancel := context.WithTimeout(r.Context(), passkeyOperationTTL)
		defer lookupCancel()
		handler := func(rawID, userHandle []byte) (webauthnlib.User, error) {
			user, row, lookupErr := loadPasskeyUserByCredential(lookupCtx, rawID, userHandle)
			if lookupErr != nil {
				return nil, lookupErr
			}
			if user == nil || row == nil {
				return nil, errors.New("unknown credential")
			}
			validatedUser = user
			storedRow = row
			return user, nil
		}
		r.Body = http.MaxBytesReader(w, r.Body, passkeyMaxBodyBytes)
		validatedUserFromLibrary, validatedCredential, err := passkeyWebAuthn.FinishPasskeyLogin(handler, record.Session, r)
		if err != nil || validatedCredential == nil || validatedUser == nil || storedRow == nil {
			log.Printf("[SECURITY] Passkey 登录验证失败 err=%v", err)
			sendError(w, "通行密钥验证失败，请重试", http.StatusUnauthorized)
			return
		}
		if validatedUserFromLibrary != validatedUser || validatedUser.uid != storedRow.UID {
			sendError(w, "通行密钥验证失败，请重试", http.StatusUnauthorized)
			return
		}
		if validatedCredential.Authenticator.CloneWarning {
			log.Printf("[SECURITY] Passkey counter anomaly uid=%d credential=%x", storedRow.UID, storedRow.CredentialHash)
			sendError(w, "通行密钥状态异常，请使用其他验证方式", http.StatusUnauthorized)
			return
		}
		credentialJSON, err := stdjson.Marshal(validatedCredential)
		if err != nil {
			sendError(w, "登录状态保存失败", http.StatusInternalServerError)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), passkeyOperationTTL)
		defer cancel()
		result, err := db.ExecContext(ctx, `
UPDATE lc_study_passkey_credentials
SET credential_json = ?, sign_count = ?, user_verified = ?, backup_eligible = ?, backup_state = ?, last_used_at = NOW()
WHERE id = ? AND uid = ? AND rp_id = ? AND revoked_at IS NULL AND sign_count = ?`,
			string(credentialJSON),
			validatedCredential.Authenticator.SignCount,
			boolToInt(validatedCredential.Flags.UserVerified),
			boolToInt(validatedCredential.Flags.BackupEligible),
			boolToInt(validatedCredential.Flags.BackupState),
			storedRow.ID,
			storedRow.UID,
			storedRow.RPID,
			storedRow.SignCount,
		)
		if err != nil {
			sendError(w, "登录状态保存失败", http.StatusInternalServerError)
			return
		}
		affected, err := result.RowsAffected()
		if err != nil || affected != 1 {
			sendError(w, "登录请求已失效，请重试", http.StatusUnauthorized)
			return
		}
		if err := clearLoginErrors(storedRow.UID); err != nil {
			log.Printf("[SECURITY] 清除 Passkey 登录失败计数失败 uid=%d err=%v", storedRow.UID, err)
		}
		accessToken, err := s.issueLoginTokens(w, r, storedRow.UID, loginMethodPasskey)
		if err != nil {
			sendError(w, "生成访问令牌失败", http.StatusInternalServerError)
			return
		}
		sendSuccess(w, map[string]interface{}{"accessToken": accessToken}, "登录成功")
		clientIP := getClientIPBestEffort(r)
		logCtx, logCancel := context.WithTimeout(r.Context(), time.Second)
		remainBal, _ := getUserMoneyDecimal(logCtx, storedRow.UID)
		logCancel()
		_ = insertLog("登录成功", fmt.Sprintf("用户 %s 使用通行密钥登录成功，UID: %d", validatedUser.username, storedRow.UID), decimal.Zero, remainBal, storedRow.UID)
		PushLoginSuccess(storedRow.UID, validatedUser.username, clientIP, "")
	}
}

func passkeyListHandler(w http.ResponseWriter, r *http.Request) {
	passkeyNoStore(w)
	if !passkeyServiceAvailable(w) {
		return
	}
	uid := mustGetUID(r)
	ctx, cancel := context.WithTimeout(r.Context(), passkeyOperationTTL)
	defer cancel()
	var rows []struct {
		ID             int64      `db:"id"`
		DeviceName     string     `db:"device_name"`
		CreatedAt      time.Time  `db:"created_at"`
		LastUsedAt     *time.Time `db:"last_used_at"`
		UserVerified   int        `db:"user_verified"`
		BackupEligible int        `db:"backup_eligible"`
		BackupState    int        `db:"backup_state"`
	}
	err := db.SelectContext(ctx, &rows, `
SELECT id, device_name, created_at, last_used_at, user_verified, backup_eligible, backup_state
FROM lc_study_passkey_credentials
WHERE uid = ? AND rp_id = ? AND revoked_at IS NULL ORDER BY created_at DESC`, uid, passkeyWebAuthn.Config.RPID)
	if err != nil {
		sendError(w, "读取通行密钥失败", http.StatusInternalServerError)
		return
	}
	items := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		deviceName := strings.TrimSpace(row.DeviceName)
		if deviceName == "" {
			deviceName = "我的设备（Chrome浏览器）"
		}
		items = append(items, map[string]interface{}{
			"id":             row.ID,
			"deviceName":     deviceName,
			"createdAt":      row.CreatedAt,
			"lastUsedAt":     row.LastUsedAt,
			"userVerified":   row.UserVerified == 1,
			"backupEligible": row.BackupEligible == 1,
			"backupState":    row.BackupState == 1,
		})
	}
	sendSuccess(w, items, "获取成功")
}

func passkeyRevokeHandler(w http.ResponseWriter, r *http.Request) {
	passkeyNoStore(w)
	if !passkeyServiceAvailable(w) {
		return
	}
	if err := checkPasskeyRateLimit(r); err != nil {
		if errors.Is(err, errPasskeyRateLimited) {
			sendError(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
		} else {
			sendError(w, "通行密钥服务暂不可用", http.StatusServiceUnavailable)
		}
		return
	}
	uid := mustGetUID(r)
	var req struct {
		ID int64 `json:"id"`
	}
	if err := stdjson.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil || req.ID <= 0 {
		sendError(w, "参数错误", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), passkeyOperationTTL)
	defer cancel()
	result, err := db.ExecContext(ctx, `UPDATE lc_study_passkey_credentials SET revoked_at = NOW() WHERE id = ? AND uid = ? AND rp_id = ? AND revoked_at IS NULL`, req.ID, uid, passkeyWebAuthn.Config.RPID)
	if err != nil {
		sendError(w, "撤销通行密钥失败", http.StatusInternalServerError)
		return
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		sendError(w, "通行密钥不存在", http.StatusNotFound)
		return
	}
	sendSuccess(w, nil, "通行密钥已撤销")
}

func passkeyRenameHandler(w http.ResponseWriter, r *http.Request) {
	passkeyNoStore(w)
	if !passkeyServiceAvailable(w) {
		return
	}
	if err := checkPasskeyRateLimit(r); err != nil {
		if errors.Is(err, errPasskeyRateLimited) {
			sendError(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
		} else {
			sendError(w, "通行密钥服务暂不可用", http.StatusServiceUnavailable)
		}
		return
	}

	uid := mustGetUID(r)
	var req struct {
		ID         int64  `json:"id"`
		DeviceName string `json:"deviceName"`
	}
	if err := stdjson.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil || req.ID <= 0 {
		sendError(w, "参数错误", http.StatusBadRequest)
		return
	}
	deviceName := sanitizePasskeyDeviceName(req.DeviceName)
	if deviceName == "" {
		sendError(w, "设备名称不能为空", http.StatusBadRequest)
		return
	}
	if len([]rune(deviceName)) > 100 {
		sendError(w, "设备名称不能超过 100 个字符", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), passkeyOperationTTL)
	defer cancel()
	result, err := db.ExecContext(ctx, `UPDATE lc_study_passkey_credentials SET device_name = ? WHERE id = ? AND uid = ? AND rp_id = ? AND revoked_at IS NULL`, deviceName, req.ID, uid, passkeyWebAuthn.Config.RPID)
	if err != nil {
		sendError(w, "修改通行密钥名称失败", http.StatusInternalServerError)
		return
	}
	affected, err := result.RowsAffected()
	if err != nil {
		sendError(w, "修改通行密钥名称失败", http.StatusInternalServerError)
		return
	}
	if affected == 0 {
		var exists int
		if err := db.GetContext(ctx, &exists, `SELECT COUNT(1) FROM lc_study_passkey_credentials WHERE id = ? AND uid = ? AND rp_id = ? AND revoked_at IS NULL`, req.ID, uid, passkeyWebAuthn.Config.RPID); err != nil {
			sendError(w, "修改通行密钥名称失败", http.StatusInternalServerError)
			return
		}
		if exists == 0 {
			sendError(w, "通行密钥不存在", http.StatusNotFound)
			return
		}
	}
	sendSuccess(w, nil, "通行密钥名称已修改")
}
