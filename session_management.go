package main

import (
	stdjson "encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ================================
// 登录设备 / 会话管理
// ================================
//
// 设计（Option B：稳定 sid + Refresh UUID 反向索引，轮换 Lua 与无状态 AuthMiddleware 均不改动）：
//   SessionMetaCache  key = "<uid>:<sid>"  →  *SessionMeta（设备元数据，sid 登录时生成、跨轮换稳定）
//   RefreshToSidCache key = <refreshUUID>  →  "<uid>:<sid>"（把不断轮换的 refresh UUID 关联回同一会话）
//
// 吊销语义（用户确认：自然过期，≤15 分钟）：吊销只删除该会话的 Refresh Token，
// 该设备手上仍有效的 15 分钟 Access JWT 会继续工作到自然过期；下一次 Refresh 时被本文件
// 的 adjudicateRefreshSession 拒掉。AuthMiddleware 因此保持纯 JWT、零 Redis 查询。

const (
	// 登录方式标识，写入 SessionMeta.Method 供设备列表展示
	loginMethodPassword = "password"
	loginMethodPasskey  = "passkey"
)

// SessionDTO 会话列表响应体。故意不序列化 SessionMeta，避免把 CurrentRefreshUUID
// （活的 bearer 凭据，即当前 rt:<uuid> 的 uuid 部分）下发给前端。
type SessionDTO struct {
	SID        string    `json:"sid"`
	Method     string    `json:"method"`
	IP         string    `json:"ip"`
	RawUA      string    `json:"rawUA"`
	LoginAt    time.Time `json:"loginAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	IsCurrent  bool      `json:"isCurrent"`
}

// buildSessionKey 组合会话元数据 key。sid 由服务端生成（UUID），不含分隔符，故 uid 前缀可安全截取。
func buildSessionKey(uid int64, sid string) string {
	return strconv.FormatInt(uid, 10) + ":" + sid
}

// uidSessionKeyPrefix 返回 "<uid>:"，用于区分会话归属。
// 末尾冒号不可省略：否则 uid=12 会命中 uid=123 的 key。
func uidSessionKeyPrefix(uid int64) string {
	return strconv.FormatInt(uid, 10) + ":"
}

// refreshUUIDFromRequest 读取浏览器 Cookie 中的 refresh UUID，缺失返回空串（列表据此判定无"当前设备"）。
func refreshUUIDFromRequest(r *http.Request) string {
	cookie, err := r.Cookie("refresh_token")
	if err != nil {
		return ""
	}
	return cookie.Value
}

// recordLoginSession 登录成功后写入设备元数据与反向索引。
// 旁路缓存故障绝不阻断登录：任一缓存未初始化时只记日志并跳过。
func recordLoginSession(uid int64, r *http.Request, refreshUUID, method string) {
	if SessionMetaCache == nil || RefreshToSidCache == nil {
		log.Printf("[SESSION] 会话缓存未初始化，跳过设备元数据写入 uid=%d", uid)
		return
	}
	now := time.Now()
	sid := uuid.NewString()
	meta := &SessionMeta{
		UID:                uid,
		SID:                sid,
		RawUA:              r.UserAgent(),
		IP:                 getClientIPBestEffort(r),
		Method:             method,
		LoginAt:            now,
		LastSeenAt:         now,
		AbsoluteExpiry:     now.Add(refreshTokenTTL),
		CurrentRefreshUUID: refreshUUID,
	}
	metaKey := buildSessionKey(uid, sid)
	SessionMetaCache.Set(metaKey, meta, refreshTokenTTL)
	RefreshToSidCache.Set(refreshUUID, metaKey, refreshTokenTTL)
}

// adjudicateRefreshSession 刷新路径的会话自我裁决，必须在本接口下发新 Cookie / 写响应之前调用。
// 返回 false 表示该会话已被吊销，调用方应回 401 并终止本次刷新。
//
// 三分支规则：
//   - 反向索引缺失   → 存量/孤儿会话（升级前登录）→ 放行且不写元数据，下次重登补齐；
//   - 索引在、元数据不在 → 该会话已被吊销 → 自毁刚签发的 rt:newUUID 并拒绝；
//   - 两者都在       → 正常续期：迁移反向索引 old→new，并以 Lua 返回的剩余 TTL 重设两个缓存。
func adjudicateRefreshSession(uid int64, oldUUID, newUUID string, remainingTTL time.Duration) bool {
	if SessionMetaCache == nil || RefreshToSidCache == nil {
		return true
	}
	indexItem := RefreshToSidCache.Get(oldUUID)
	if indexItem == nil || indexItem.Value() == "" {
		return true
	}
	metaKey := indexItem.Value()

	metaItem := SessionMetaCache.Get(metaKey)
	if metaItem == nil || metaItem.Value() == nil {
		// 会话已被吊销：Lua 已把 old 轮换成 new，需要把 new 一并清掉，
		// 否则会留下一个没有任何元数据背书、却能继续刷新的悬空令牌。
		TokenCache.Delete(redisKeyPrefix + newUUID)
		RefreshToSidCache.Delete(oldUUID)
		log.Printf("[SESSION] 拒绝已吊销会话的刷新 uid=%d key=%s", uid, metaKey)
		return false
	}

	meta := metaItem.Value()
	// 防御性一致性校验：key 里编码的 uid 必须与令牌携带的 uid 一致，否则不更新也不拒绝。
	if !strings.HasPrefix(metaKey, uidSessionKeyPrefix(uid)) {
		log.Printf("[SESSION] 会话归属不一致，跳过元数据更新 uid=%d key=%s", uid, metaKey)
		return true
	}
	// TTL 兜底：remainingTTL 已在上游校验过一次，这里再挡一次，避免写出 ttl<=0 的即时过期键。
	ttl := remainingTTL
	if ttl <= 0 {
		ttl = refreshTokenTTL
	}
	meta.LastSeenAt = time.Now()
	meta.CurrentRefreshUUID = newUUID
	SessionMetaCache.Set(metaKey, meta, ttl)
	RefreshToSidCache.Delete(oldUUID)
	RefreshToSidCache.Set(newUUID, metaKey, ttl)
	return true
}

// cleanupSessionByRefreshUUID 登出时按 refresh UUID 反查并清理该会话的元数据与反向索引。
// 先删元数据（打墓碑）再删索引，确保"元数据缺失"这一吊销信号始终先行成立。
func cleanupSessionByRefreshUUID(refreshUUID string) {
	if refreshUUID == "" || SessionMetaCache == nil || RefreshToSidCache == nil {
		return
	}
	if indexItem := RefreshToSidCache.Get(refreshUUID); indexItem != nil && indexItem.Value() != "" {
		SessionMetaCache.Delete(indexItem.Value())
	}
	RefreshToSidCache.Delete(refreshUUID)
}

// purgeUserSessions 清空某 uid 的全部会话元数据与反向索引（强制登出用）。
func purgeUserSessions(uid int64) {
	if uid <= 0 || SessionMetaCache == nil || RefreshToSidCache == nil {
		return
	}
	prefix := uidSessionKeyPrefix(uid)

	metaKeys := make([]string, 0)
	SessionMetaCache.Range(func(item *RedisCacheItem[string, *SessionMeta]) bool {
		if strings.HasPrefix(item.Key(), prefix) {
			metaKeys = append(metaKeys, item.Key())
		}
		return true
	})
	for _, key := range metaKeys {
		SessionMetaCache.Delete(key)
	}

	indexKeys := make([]string, 0)
	RefreshToSidCache.Range(func(item *RedisCacheItem[string, string]) bool {
		if strings.HasPrefix(item.Value(), prefix) {
			indexKeys = append(indexKeys, item.Key())
		}
		return true
	})
	for _, key := range indexKeys {
		RefreshToSidCache.Delete(key)
	}
}

// revokeSessionByKey 吊销单个会话：先删元数据（墓碑），再删该会话当前的 rt: 键与反向索引。
func revokeSessionByKey(metaKey string, meta *SessionMeta) {
	SessionMetaCache.Delete(metaKey)
	if meta.CurrentRefreshUUID != "" {
		if TokenCache != nil {
			TokenCache.Delete(redisKeyPrefix + meta.CurrentRefreshUUID)
		}
		RefreshToSidCache.Delete(meta.CurrentRefreshUUID)
	}
}

// resolveOwnedSession 用已鉴权的 uid 组装 key 并读取元数据，同时断言归属，
// 防止越权操作他人会话。ok=false 时调用方直接返回 notFound 提示。
func resolveOwnedSession(uid int64, sid string) (string, *SessionMeta, bool) {
	if sid == "" || SessionMetaCache == nil {
		return "", nil, false
	}
	metaKey := buildSessionKey(uid, sid)
	metaItem := SessionMetaCache.Get(metaKey)
	if metaItem == nil || metaItem.Value() == nil {
		return "", nil, false
	}
	meta := metaItem.Value()
	if meta.UID != uid {
		return "", nil, false
	}
	return metaKey, meta, true
}

// sessionListHandler GET /user/sessions — 列出当前账号的全部活跃会话（设备）。
func sessionListHandler(w http.ResponseWriter, r *http.Request) {
	if SessionMetaCache == nil {
		sendError(w, "会话服务暂不可用", http.StatusServiceUnavailable)
		return
	}
	uid := mustGetUID(r)
	prefix := uidSessionKeyPrefix(uid)
	currentUUID := refreshUUIDFromRequest(r)

	items := make([]SessionDTO, 0)
	SessionMetaCache.Range(func(item *RedisCacheItem[string, *SessionMeta]) bool {
		if !strings.HasPrefix(item.Key(), prefix) {
			return true
		}
		meta := item.Value()
		if meta == nil || meta.UID != uid {
			return true
		}
		expiresAt := meta.AbsoluteExpiry
		if expiresAt.IsZero() {
			expiresAt = item.ExpiresAt()
		}
		items = append(items, SessionDTO{
			SID:        meta.SID,
			Method:     meta.Method,
			IP:         meta.IP,
			RawUA:      meta.RawUA,
			LoginAt:    meta.LoginAt,
			LastSeenAt: meta.LastSeenAt,
			ExpiresAt:  expiresAt,
			IsCurrent:  currentUUID != "" && meta.CurrentRefreshUUID == currentUUID,
		})
		return true
	})
	sendSuccess(w, items, "获取成功")
}

// sessionRevokeHandler POST /user/sessions/revoke — 注销指定会话（不允许注销当前设备）。
func sessionRevokeHandler(w http.ResponseWriter, r *http.Request) {
	if SessionMetaCache == nil {
		sendError(w, "会话服务暂不可用", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		SID string `json:"sid"`
	}
	if err := stdjson.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil || strings.TrimSpace(req.SID) == "" {
		sendError(w, "参数错误", http.StatusBadRequest)
		return
	}

	uid := mustGetUID(r)
	metaKey, meta, ok := resolveOwnedSession(uid, strings.TrimSpace(req.SID))
	if !ok {
		sendError(w, "设备会话不存在或已失效", http.StatusNotFound)
		return
	}
	if currentUUID := refreshUUIDFromRequest(r); currentUUID != "" && meta.CurrentRefreshUUID == currentUUID {
		sendError(w, "当前设备无法注销，请使用「退出登录」", http.StatusBadRequest)
		return
	}

	revokeSessionByKey(metaKey, meta)
	sendSuccess(w, nil, "该设备已退出登录")
}

// sessionRevokeOthersHandler POST /user/sessions/revoke-others — 一键注销除当前设备外的所有会话。
func sessionRevokeOthersHandler(w http.ResponseWriter, r *http.Request) {
	if SessionMetaCache == nil {
		sendError(w, "会话服务暂不可用", http.StatusServiceUnavailable)
		return
	}
	uid := mustGetUID(r)

	// 必须先解析出当前会话；解析不到就拒绝执行，避免把用户自己也踢下线（R4）。
	currentUUID := refreshUUIDFromRequest(r)
	if currentUUID == "" {
		sendError(w, "无法识别当前设备，请重新登录后再试", http.StatusBadRequest)
		return
	}
	currentSID := ""
	if item := RefreshToSidCache.Get(currentUUID); item != nil && item.Value() != "" {
		if _, sid, found := strings.Cut(item.Value(), ":"); found {
			currentSID = sid
		}
	}
	if currentSID == "" {
		sendError(w, "无法识别当前设备，请重新登录后再试", http.StatusBadRequest)
		return
	}

	prefix := uidSessionKeyPrefix(uid)
	targets := make([]string, 0)
	SessionMetaCache.Range(func(item *RedisCacheItem[string, *SessionMeta]) bool {
		if !strings.HasPrefix(item.Key(), prefix) {
			return true
		}
		if meta := item.Value(); meta != nil && meta.UID == uid && meta.SID != currentSID {
			targets = append(targets, item.Key())
		}
		return true
	})

	revoked := 0
	for _, metaKey := range targets {
		metaItem := SessionMetaCache.Get(metaKey)
		if metaItem == nil || metaItem.Value() == nil {
			continue
		}
		meta := metaItem.Value()
		if meta.SID == currentSID {
			continue
		}
		revokeSessionByKey(metaKey, meta)
		revoked++
	}
	sendSuccess(w, map[string]interface{}{"revoked": revoked}, "其它设备已全部退出登录")
}
