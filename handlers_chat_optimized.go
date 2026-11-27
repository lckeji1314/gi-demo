package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"mime/multipart"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/tidwall/gjson"
)

// ================================
// Conversation ID Helper
// ================================

// BuildConversationID 根据发送者和接收者 UID 生成会话 ID
// 规则：将两个 UID 中较小值排前、较大值排后，用下划线拼接
// 示例：BuildConversationID(8, 3) → "3_8"
// 这样无论谁先发起对话，同一会话都生成相同的 conversation_id
func BuildConversationID(uid1, uid2 int64) string {
	if uid1 <= 0 || uid2 <= 0 {
		return ""
	}
	if uid1 < uid2 {
		return fmt.Sprintf("%d_%d", uid1, uid2)
	}
	return fmt.Sprintf("%d_%d", uid2, uid1)
}

// ================================
// 异步消息落库 Channel（削峰填谷）
// ================================

// ChatMessageTask 投递到异步队列的消息任务
type ChatMessageTask struct {
	SenderUID   int64
	ReceiverUID int64
	ConvID      string // conversation_id
	MsgType     int
	Content     string
	Preview     string
	MsgID       string
	CreatedAt   int64
}

// chatMessageQueue 缓冲 Channel，用于生产端和消费端解耦。
// 消息本体由 sendMessageToUser 同步落库，此队列只承载派生的会话行更新；
// 缓冲容量 10000，满时生产端走非阻塞 default 分支同步兜底更新（见 sendMessageToUser）。
var chatMessageQueue = make(chan *ChatMessageTask, 10000)

// chatWorkerMu 保护 worker 启动状态，防止多次启动
var chatWorkerMu sync.Mutex
var chatWorkerStarted bool

// StartChatMessageWorker 启动后台会话行更新 Worker（幂等调用）。
// Worker 从 Channel 消费已落库的消息任务，批量合并后 upsert 会话行（预览/时间/未读）。
// 消息本体不在此路径：已由 sendMessageToUser 同步 INSERT。
func StartChatMessageWorker(ctx context.Context, workerCount int, flushInterval time.Duration) {
	chatWorkerMu.Lock()
	if chatWorkerStarted {
		chatWorkerMu.Unlock()
		return
	}
	chatWorkerStarted = true
	chatWorkerMu.Unlock()

	for i := 0; i < workerCount; i++ {
		go runChatMessageWorker(ctx, i, flushInterval)
	}
	log.Printf("聊天消息异步落库 Worker 启动（协程数: %d, flush间隔: %v）", workerCount, flushInterval)
}

// runChatMessageWorker 单个 Worker 实现
// 使用带超时的批量提交策略：积累 flushInterval 或 500 条消息后一次性落库
func runChatMessageWorker(ctx context.Context, id int, flushInterval time.Duration) {
	// 批量缓冲
	batch := make([]*ChatMessageTask, 0, 500)
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			// Context 取消时，将剩余缓冲消息全部落库
			flushBatch(batch)
			return

		case task := <-chatMessageQueue:
			batch = append(batch, task)
			if len(batch) >= 500 {
				flushBatch(batch)
				batch = make([]*ChatMessageTask, 0, 500)
			}

		case <-ticker.C:
			if len(batch) > 0 {
				flushBatch(batch)
				batch = make([]*ChatMessageTask, 0, 500)
			}
		}
	}
}

// insertChatMessage 同步落库单条消息，返回自增 id。
//
// 用普通 INSERT 而非 INSERT IGNORE：msg_id 是每次调用新生成的 UUID，不存在重复；
// 而 INSERT IGNORE 会把「内容超长」等真实错误降级为 warning 并静默丢行，
// 在同步路径上会导致「返回成功但库里没有」—— 正是本次改造要消除的那类问题。
// uk_msg_id 唯一键仍然保留，作为防御性约束与查询索引。
// atts 非空时，附件索引行与消息行在同一事务内写入，
// 避免已发送附件缺少引用记录而被当作孤儿文件清理。
func insertChatMessage(t *ChatMessageTask, atts []chatAttachment) (int64, error) {
	if len(atts) == 0 {
		res, err := db.Exec(
			"INSERT INTO lc_study_messages (msg_id, sender_uid, receiver_uid, conversation_id, type, content, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			t.MsgID, t.SenderUID, t.ReceiverUID, t.ConvID, t.MsgType, t.Content, t.CreatedAt)
		if err != nil {
			return 0, err
		}
		// 拿不到自增 id 不算失败：行已提交，前端仅失去 tiebreak 精度（退化为按 created_at 排序）
		id, err := res.LastInsertId()
		if err != nil {
			log.Printf("[chat] 取自增 id 失败（消息已落库）msg_id=%s: %v", t.MsgID, err)
			return 0, nil
		}
		return id, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var msgRowID int64
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		res, err := tx.Exec(
			"INSERT INTO lc_study_messages (msg_id, sender_uid, receiver_uid, conversation_id, type, content, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			t.MsgID, t.SenderUID, t.ReceiverUID, t.ConvID, t.MsgType, t.Content, t.CreatedAt)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			// 附件行的唯一键 uk_stored_msg 依赖 message_id，拿不到 id 就无法正确登记，
			// 必须整体回滚而不是留下没有引用记录的附件。
			return fmt.Errorf("取自增 id 失败: %w", err)
		}
		msgRowID = id
		return insertChatAttachments(tx, id, t.MsgID, t.SenderUID, t.ReceiverUID, atts, t.CreatedAt)
	})
	if err != nil {
		return 0, err
	}
	return msgRowID, nil
}

// sessionUpdate 单个会话的聚合更新（key: "ownerUID_targetUID"）。
// 同一 owner 在一批里可能既是发送方又是接收方（双向对话落在同一 flush 窗口），
// 因此两种角色统一归并到同一条目：UnreadInc 累计收到的条数，SentWatermark 记录发出的最新时间。
// （旧实现用 IncUnread bool 区分角色，双向同批时 key 碰撞会丢失未读增量。）
type sessionUpdate struct {
	OwnerUID       int64
	TargetUID      int64
	LastMsgContent string
	LastMsgTime    int64
	UnreadInc      int   // 本批 owner 作为接收方新收到的消息条数（修复同批多条只 +1 的漏计）
	SentWatermark  int64 // 本批 owner 作为发送方发出的最新消息时间（发送即已读，推进水位线）
}

// flushBatch 批量更新会话行（预览/时间/未读）。
//
// 消息本体已由 sendMessageToUser 同步落库，此处只处理派生的会话视图态：
// 失败可由下一条消息的 upsert 自愈，因此仅尽力而为、不重试。
// 会话行是竞争最激烈的热行，批量合并的收益集中在这里 —— 同一会话在一个 flush
// 窗口内的多条消息会归并为一次 upsert。
func flushBatch(tasks []*ChatMessageTask) {
	if len(tasks) == 0 {
		return
	}
	updateSessionsBestEffort(tasks)
	invalidateSessionsCache(tasks)
}

// buildSessionUpdates 将一批消息聚合为按会话归并的更新映射。
// 每条消息更新两行：发送方行（推进已读水位线）与接收方行（未读 +1）；
// 同 key 双向消息合并累计，UnreadInc 精确等于本批 owner 收到的条数。
func buildSessionUpdates(tasks []*ChatMessageTask) map[string]*sessionUpdate {
	sessionUpdates := make(map[string]*sessionUpdate)
	upsert := func(owner, target int64, preview string, createdAt int64) *sessionUpdate {
		key := fmt.Sprintf("%d_%d", owner, target)
		su, exists := sessionUpdates[key]
		if !exists {
			su = &sessionUpdate{
				OwnerUID:       owner,
				TargetUID:      target,
				LastMsgContent: preview,
				LastMsgTime:    createdAt,
			}
			sessionUpdates[key] = su
		} else if createdAt > su.LastMsgTime {
			su.LastMsgTime = createdAt
			su.LastMsgContent = preview
		}
		return su
	}
	for _, t := range tasks {
		// 发送方会话：发送即视为已读到这条，推进水位线
		s := upsert(t.SenderUID, t.ReceiverUID, t.Preview, t.CreatedAt)
		if t.CreatedAt > s.SentWatermark {
			s.SentWatermark = t.CreatedAt
		}
		// 接收方会话：未读 +1
		r := upsert(t.ReceiverUID, t.SenderUID, t.Preview, t.CreatedAt)
		r.UnreadInc++
	}
	return sessionUpdates
}

// updateSessionsBestEffort 尽力而为地更新双方会话表（预览/时间/未读）。单次尝试，失败仅记日志，
// 下一条消息的 upsert 会自愈。独立事务，不连带回滚已落库的消息。
func updateSessionsBestEffort(tasks []*ChatMessageTask) {
	sessionUpdates := buildSessionUpdates(tasks)
	if len(sessionUpdates) == 0 {
		return
	}

	// 【死锁规避】对会话更新按 key 排序，确保所有 Worker 更新顺序一致
	sessionKeys := make([]string, 0, len(sessionUpdates))
	for k := range sessionUpdates {
		sessionKeys = append(sessionKeys, k)
	}
	sort.Strings(sessionKeys)

	tx, err := db.Begin()
	if err != nil {
		log.Printf("[chat_worker] 会话更新开启事务失败(忽略): %v", err)
		return
	}
	defer tx.Rollback()

	now := time.Now().UnixMilli()
	for _, key := range sessionKeys {
		if err := upsertSession(tx, sessionUpdates[key], now); err != nil {
			log.Printf("[chat_worker] 会话更新失败(忽略，下条消息自愈) key=%s: %v", key, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		log.Printf("[chat_worker] 会话更新提交失败(忽略): %v", err)
	}
}

// upsertSession 对单个会话做 ON DUPLICATE KEY UPDATE（依赖 uk_owner_target 唯一键）。
// 未读增量以 last_read_time 已读水位线为闸门：
// - 本批最新消息不晚于水位线（接收方已读到更晚位置，如正开着会话）→ +0，消除幻影未读；
// - 否则 +UnreadInc（本批实际收到条数，修复旧实现同批多条只 +1 的漏计）。
// SentWatermark：发送即视为已读到自己发出的这条，随 upsert 推进水位线。
// 边界：同批混合"已读线前后"的消息时可能整批计入（最多 500ms 窗口），
// 由接收端开会话时的 mark_read 清零自愈，不会长期漂移。
func upsertSession(tx *sql.Tx, su *sessionUpdate, now int64) error {
	query := `
		INSERT INTO lc_study_chat_sessions (owner_uid, target_uid, last_msg_content, last_msg_time, unread_count, last_read_time, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			last_msg_content = VALUES(last_msg_content), last_msg_time = VALUES(last_msg_time),
			unread_count = unread_count + IF(VALUES(last_msg_time) > last_read_time, ?, 0),
			last_read_time = GREATEST(last_read_time, VALUES(last_read_time)),
			updated_at = VALUES(updated_at)`
	_, err := tx.Exec(query,
		su.OwnerUID, su.TargetUID, su.LastMsgContent, su.LastMsgTime,
		su.UnreadInc, su.SentWatermark, now, now,
		su.UnreadInc)
	return err
}

// invalidateSessionsCache 失效本批涉及的所有 owner 的会话列表缓存（收发双方各 own 一行，去重）
func invalidateSessionsCache(tasks []*ChatMessageTask) {
	owners := make(map[int64]struct{}, len(tasks)*2)
	for _, t := range tasks {
		owners[t.SenderUID] = struct{}{}
		owners[t.ReceiverUID] = struct{}{}
	}
	for uid := range owners {
		invalidateChatSessionCache(uid)
	}
}

// ================================
// 聊天会话列表缓存（Redis）
// ================================

// ChatSessionCacheItem 单条会话缓存项
type ChatSessionCacheItem struct {
	Sessions []ChatSession `json:"sessions"`
}

// ChatSessionCacheItem 携带写入时的失效版本号，用于抵御 set-after-invalidate 竞态。
// TTL 缩短到 30s：会话行是派生视图态，缓存主要用于抵挡并发风暴而非长时间兜底，
// 缩短 TTL 显著收窄"陈旧未读被 pin 住"的最坏窗口。
var chatSessionCache = NewRedisJSONCache[string, *ChatSessionCacheItem](RedisDBMiscRuntime, "chat:sessions", 30*time.Second)

// chatSessionCacheVer 每个 owner 的失效版本号（进程内单调递增）。
// 读取前捕获版本 → 查库 → 写缓存时若版本已变则丢弃本次写入，
// 避免"读取的 DB 快照早于某次写入，但缓存写入晚于该写入的失效"从而 pin 住陈旧数据。
var chatSessionCacheVer sync.Map // key: int64(uid) -> *atomic.Int64

func chatSessionVerCounter(uid int64) *atomic.Int64 {
	if v, ok := chatSessionCacheVer.Load(uid); ok {
		return v.(*atomic.Int64)
	}
	v, _ := chatSessionCacheVer.LoadOrStore(uid, new(atomic.Int64))
	return v.(*atomic.Int64)
}

// getCachedChatSessions 获取会话列表缓存
func getCachedChatSessions(uid int64) (*ChatSessionCacheItem, bool) {
	key := fmt.Sprintf("%d", uid)
	if item := chatSessionCache.Get(key); item != nil {
		return item.Value(), true
	}
	return nil, false
}

// setCachedChatSessions 设置会话列表缓存（带版本校验，capturedVer 为查库前捕获的版本）
func setCachedChatSessions(uid int64, sessions []ChatSession, capturedVer int64) {
	// 查库期间发生过失效则本次快照已陈旧，直接丢弃不写缓存
	if chatSessionVerCounter(uid).Load() != capturedVer {
		return
	}
	key := fmt.Sprintf("%d", uid)
	chatSessionCache.Set(key, &ChatSessionCacheItem{Sessions: sessions}, CacheDefaultTTL)
}

// invalidateChatSessionCache 失效指定用户的会话列表缓存
// 在发送消息、标记已读、新增会话等写入操作后必须调用
func invalidateChatSessionCache(uid int64) {
	chatSessionVerCounter(uid).Add(1) // 先递增版本，令并发中的陈旧写入失效
	key := fmt.Sprintf("%d", uid)
	chatSessionCache.Delete(key)
}

// ================================
// 用户聊天元信息缓存（roles + 上级 uid）
// ================================

// userChatMeta 权限判定所需的用户元信息（角色 + 上级 uid），供 canChatWith 与会话列表复用。
type userChatMeta struct {
	Roles     string `json:"roles"`
	ParentUID int64  `json:"parent_uid"`
}

// userChatMetaCache 权限元信息缓存。TTL 60s：roles/uuid 极少变化，
// 短 TTL 将 canChatWith 的每次点查降为多数命中缓存，权限变更最多 60s 后一致。
var userChatMetaCache = NewRedisJSONCache[string, *userChatMeta](RedisDBMiscRuntime, "chat:usermeta", 60*time.Second)

// getUserChatMeta 读取用户元信息（带缓存）。
func getUserChatMeta(uid int64) (*userChatMeta, error) {
	key := fmt.Sprintf("%d", uid)
	if item := userChatMetaCache.Get(key); item != nil {
		return item.Value(), nil
	}
	var info UserBasicInfo
	if err := db.Get(&info, "SELECT roles, uuid FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil {
		return nil, err
	}
	meta := &userChatMeta{Roles: SafeStr(info.Roles)}
	if u := SafeStr(info.UUID); u != "" {
		meta.ParentUID, _ = strconv.ParseInt(u, 10, 64)
	}
	userChatMetaCache.Set(key, meta, CacheDefaultTTL)
	return meta, nil
}

// chatContactLimit 会话列表单次下发的行数上限，作用于全部来源：存量会话行、
// 全站用户枚举（uid=1）、下级列表。防止大用户量 / 大代理下单帧多 MB + 全表物化的
// 伸缩性悬崖。可用 CHAT_CONTACT_LIMIT 覆盖（兼容旧名 CHAT_ADMIN_CONTACT_LIMIT）。
func chatContactLimit() int {
	for _, key := range []string{"CHAT_CONTACT_LIMIT", "CHAT_ADMIN_CONTACT_LIMIT"} {
		if v, err := strconv.Atoi(getEnv(key, "")); err == nil && v > 0 {
			return v
		}
	}
	return 1000
}

// ================================
// 聊天限流（已认证用户的资源耗尽面防护）
// ================================
//
// 此前聊天链路完全没有限流：单个已登录用户可持续发 512KB 的帧（maxMessageSize 上限），
// 每条消息触发两次广播推送 + 一次同步落库；图片接口单请求 30MB 且无每用户配额。
// 以下四个维度的阈值按"正常用户绝不会触碰"设定。
//
// 上传与发送限流器共用固定窗口计数（redisAtomicFixedWindowAllow）。注意其在 Redis 故障时
// 返回 allowed=true（fail-open）—— 对聊天是正确取向：宁可短暂失去限流，不可让聊天不可用。
var (
	// chatSendRateCache 发消息频率，key=uid
	chatSendRateCache = NewRedisJSONCache[string, int](RedisDBMiscRuntime, "chat:send_rate", chatSendRateWindow)
	// chatImageMinuteRateCache 图片上传分钟配额，key=uid
	chatImageMinuteRateCache = NewRedisJSONCache[string, int](RedisDBMiscRuntime, "chat:img_rate_min", time.Minute)
	// chatImageDailyRateCache 图片上传日配额，key=uid:YYYYMMDD
	chatImageDailyRateCache = NewRedisJSONCache[string, int](RedisDBMiscRuntime, "chat:img_rate_day", 24*time.Hour)
	// chatFileMinuteRateCache 文件上传分钟配额，key=uid
	chatFileMinuteRateCache = NewRedisJSONCache[string, int](RedisDBMiscRuntime, "chat:file_rate_min", time.Minute)
	// chatFileDailyRateCache 文件上传日配额，key=uid:YYYYMMDD
	chatFileDailyRateCache = NewRedisJSONCache[string, int](RedisDBMiscRuntime, "chat:file_rate_day", 24*time.Hour)
)

const (
	chatSendRateWindow        = 10 * time.Second // 发消息限流窗口
	chatSendRateLimit   int64 = 30               // 窗口内最多发送条数
	chatMaxContentRunes       = 5000             // 单条文本消息最大字符数（按 rune 计，非字节）

	chatImagePerMinute int64 = 20  // 每分钟最多上传图片数
	chatImagePerDay    int64 = 200 // 每日最多上传图片数
	chatFilePerMinute  int64 = 10  // 每分钟最多上传普通文件数
	chatFilePerDay     int64 = 50  // 每日最多上传普通文件数

	// maxConnsPerUser 单用户并发 WS 连接上限（多标签页 + 多设备）。
	// 超出时踢掉最早的连接，防止无上限累积每条 256 缓冲的 goroutine 对。
	maxConnsPerUser = 10
)

// allowChatSend 判定 uid 是否可继续发送消息（固定窗口）
func allowChatSend(uid int64) bool {
	allowed, _, err := redisAtomicFixedWindowAllow(
		chatSendRateCache, strconv.FormatInt(uid, 10), chatSendRateLimit, chatSendRateWindow)
	return err != nil || allowed
}

// allowChatImageUpload 判定 uid 是否可继续上传 n 张图片（分钟 + 日双配额）。
// 返回 false 时附带面向用户的提示文案。
//
// 计数按"张"而非"请求"：分钟配额先行判定，超限时不再消耗日配额，
// 避免用户在触发分钟限流后仍被扣掉当日额度。
func allowChatImageUpload(uid int64, n int) (bool, string) {
	key := strconv.FormatInt(uid, 10)
	for i := 0; i < n; i++ {
		allowed, _, err := redisAtomicFixedWindowAllow(
			chatImageMinuteRateCache, key, chatImagePerMinute, time.Minute)
		if err == nil && !allowed {
			return false, "图片上传过于频繁，请稍后再试"
		}
	}
	dayKey := fmt.Sprintf("%s:%s", key, time.Now().Format("20060102"))
	for i := 0; i < n; i++ {
		allowed, _, err := redisAtomicFixedWindowAllow(
			chatImageDailyRateCache, dayKey, chatImagePerDay, 24*time.Hour)
		if err == nil && !allowed {
			return false, "今日图片上传数量已达上限"
		}
	}
	return true, ""
}

// allowChatFileUpload 判定 uid 是否可继续上传 n 个普通附件。
// 单个附件可达 20MB，因此配额低于图片，限制磁盘和网络带宽消耗。
func allowChatFileUpload(uid int64, n int) (bool, string) {
	key := strconv.FormatInt(uid, 10)
	for i := 0; i < n; i++ {
		allowed, _, err := redisAtomicFixedWindowAllow(
			chatFileMinuteRateCache, key, chatFilePerMinute, time.Minute)
		if err == nil && !allowed {
			return false, "文件上传过于频繁，请稍后再试"
		}
	}
	dayKey := fmt.Sprintf("%s:%s", key, time.Now().Format("20060102"))
	for i := 0; i < n; i++ {
		allowed, _, err := redisAtomicFixedWindowAllow(
			chatFileDailyRateCache, dayKey, chatFilePerDay, 24*time.Hour)
		if err == nil && !allowed {
			return false, "今日文件上传数量已达上限"
		}
	}
	return true, ""
}

// ================================
// 聊天表结构自检/迁移（启动时调用）
// ================================

// ensureChatSchema 校验聊天两张表的关键约束并补齐 last_read_time 列。
// 幂等性(uk_msg_id)、会话 upsert(uk_owner_target)、游标分页(idx_conversation) 均是
// 代码正确性的硬依赖：缺失时不能静默运行（会导致重复消息/会话行爆炸/全表扫描），
// 因此缺 key 直接 Fatal，快速失败好过带病运行。
func ensureChatSchema() error {
	requiredKeys := []struct{ table, index string }{
		{"lc_study_messages", "uk_msg_id"},
		{"lc_study_messages", "idx_conversation"},
		{"lc_study_chat_sessions", "uk_owner_target"},
	}
	for _, k := range requiredKeys {
		var cnt int
		if err := db.Get(&cnt, `
			SELECT COUNT(1) FROM information_schema.statistics
			WHERE table_schema = DATABASE() AND table_name = ? AND index_name = ?`,
			k.table, k.index); err != nil {
			return fmt.Errorf("检查索引 %s.%s 失败: %w", k.table, k.index, err)
		}
		if cnt == 0 {
			return fmt.Errorf("聊天表缺少关键索引 %s.%s（代码幂等/upsert/分页依赖它），请先执行 scripts/create_chat_tables.sql", k.table, k.index)
		}
	}

	// 补齐 last_read_time（已读水位线，消除幻影未读竞态）
	var colCnt int
	if err := db.Get(&colCnt, `
		SELECT COUNT(1) FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = 'lc_study_chat_sessions' AND column_name = 'last_read_time'`,
	); err != nil {
		return fmt.Errorf("检查 last_read_time 列失败: %w", err)
	}
	if colCnt == 0 {
		if _, err := db.Exec(`ALTER TABLE lc_study_chat_sessions ADD COLUMN last_read_time BIGINT NOT NULL DEFAULT 0 COMMENT '已读水位线(毫秒)，晚于此时间的消息才计未读'`); err != nil {
			return fmt.Errorf("添加 last_read_time 列失败: %w", err)
		}
		log.Println("[chat] 已为 lc_study_chat_sessions 添加 last_read_time 列")
	}

	return nil
}

// ================================
// 会话列表数据查询（支持缓存）
// ================================

// getChatSessionsFromDB 原始数据库查询（不带缓存，供内部调用）
//
// 会话列表 = 已存在的会话行（经权限过滤）+ 尚未对话过的可见联系人占位。
// 两部分都必须经过 chatScope.allows —— 存量会话行此前完全没有过滤，
// 只要聊过天会话行就永久可见，层级关系变更后仍会下发对方的姓名/头像/消息预览
// （但点进去会被 canChatWith 拒绝）。现在权限规则只有 chatScope 一处。
//
// 可见范围（与 chatScope.allows 共用规则）：
// - uid=1（系统管理员）：所有人
// - 非 uid=1 的管理员：所有下级 + uid=1
// - 非管理员且上级是1（总代理）：上级(uid=1) + 下级
// - 非管理员且上级不是1：上级 + 下级 + uid=1
func getChatSessionsFromDB(uid int64) ([]ChatSession, error) {
	scope, err := newChatScope(uid)
	if err != nil {
		return nil, err
	}
	limit := chatContactLimit()

	// getUserRoleTag 需要当前用户的 uuid 原文（即上级 uid 的字符串形式）
	currentUserUUID := ""
	if scope.ParentUID > 0 {
		currentUserUUID = strconv.FormatInt(scope.ParentUID, 10)
	}

	// 存量会话行：按最近活跃排序后截断，超限时丢掉的是最久没说过话的会话
	var sessionRows []ChatSessionRow
	err = db.Select(&sessionRows, `
		SELECT s.target_uid,
		       u.name as target_name, u.avatar as target_avatar, u.uuid as target_uuid,
		       s.last_msg_content, s.last_msg_time, s.unread_count
		FROM lc_study_chat_sessions s
		LEFT JOIN lc_study_user u ON s.target_uid = u.uid
		WHERE s.owner_uid = ?
		ORDER BY s.last_msg_time DESC
		LIMIT ?`, uid, limit)
	if err != nil {
		return nil, err
	}
	if len(sessionRows) == limit {
		log.Printf("[chat] 会话列表达到上限 %d，已截断 uid=%d（可用 CHAT_CONTACT_LIMIT 调整）", limit, uid)
	}

	sessions := make([]ChatSession, 0, len(sessionRows))
	existingSessions := make(map[int64]struct{}, len(sessionRows))
	for _, sr := range sessionRows {
		targetUUID := SafeStr(sr.TargetUUID)
		var targetParentUID int64
		if targetUUID != "" {
			targetParentUID, _ = strconv.ParseInt(targetUUID, 10, 64)
		}
		// 权限过滤：不再可聊的历史会话不下发（数据仍在库中，仅不展示）。
		// 用户已被删除时 target_uuid/target_name 均为 NULL，也会在此被丢弃。
		if !scope.allows(sr.TargetUID, targetParentUID) {
			continue
		}
		existingSessions[sr.TargetUID] = struct{}{}
		sessions = append(sessions, ChatSession{
			TargetUID:      sr.TargetUID,
			TargetName:     SafeStr(sr.TargetName),
			TargetAvatar:   SafeStr(sr.TargetAvatar),
			LastMsgContent: sr.LastMsgContent,
			LastMsgTime:    sr.LastMsgTime,
			UnreadCount:    sr.UnreadCount,
			TargetRole:     getUserRoleTag(uid, currentUserUUID, sr.TargetUID, targetUUID),
		})
	}

	// addPlaceholder 追加"尚未对话过"的联系人占位；已有会话行的跳过。
	// roleOverride 非空时直接采用（uid=1 固定为 system_admin），否则按层级关系推导。
	addPlaceholder := func(u UserBasicInfo, preview, roleOverride string) {
		if u.UID <= 0 {
			return
		}
		if _, exists := existingSessions[u.UID]; exists {
			return
		}
		existingSessions[u.UID] = struct{}{}
		role := roleOverride
		if role == "" {
			role = getUserRoleTag(uid, currentUserUUID, u.UID, SafeStr(u.UUID))
		}
		sessions = append(sessions, ChatSession{
			TargetUID:      u.UID,
			TargetName:     SafeStr(u.Name),
			TargetAvatar:   SafeStr(u.Avatar),
			LastMsgContent: preview,
			LastMsgTime:    0,
			UnreadCount:    0,
			TargetRole:     role,
		})
	}

	// fetchUser 取单个用户（上级 / 系统管理员占位用）
	fetchUser := func(targetUID int64) (UserBasicInfo, bool) {
		var u UserBasicInfo
		if err := db.Get(&u, "SELECT uid, name, avatar, uuid FROM lc_study_user WHERE uid = ? LIMIT 1", targetUID); err != nil || u.UID <= 0 {
			return UserBasicInfo{}, false
		}
		return u, true
	}

	// appendSubordinates 追加直接下级占位。
	// 【伸缩性防护】此前只有 uid=1 的全站枚举有 LIMIT，查下级的三处分支都没有 ——
	// 带几万下级的顶级代理会在一帧 WS 里收到全部下级。同一个悬崖，这里补上另一半。
	// 注意 uuid 是 varchar 但沿用整型入参（与原实现一致，依赖 MySQL 隐式转换，
	// 以免 "01" 这类历史脏值在改成字符串比较后匹配不上）。
	appendSubordinates := func() {
		var subs []UserBasicInfo
		if err := db.Select(&subs,
			"SELECT uid, name, avatar, uuid FROM lc_study_user WHERE uuid = ? ORDER BY uid DESC LIMIT ?",
			uid, limit); err != nil {
			return
		}
		if len(subs) == limit {
			log.Printf("[chat] 下级联系人列表达到上限 %d，已截断 uid=%d（可用 CHAT_CONTACT_LIMIT 调整）", limit, uid)
		}
		for _, sub := range subs {
			addPlaceholder(sub, "点击发起对话", "")
		}
	}

	// appendSystemAdmin 追加系统管理员(uid=1)占位
	appendSystemAdmin := func() {
		if adminInfo, ok := fetchUser(1); ok {
			addPlaceholder(adminInfo, "点击联系管理员", "system_admin")
		}
	}

	switch {
	// uid=1（系统管理员）：全站用户。LIMIT 防止用户量增长时全表物化 + 单帧多 MB。
	case scope.UID == 1:
		var allUsers []UserBasicInfo
		if err := db.Select(&allUsers,
			"SELECT uid, name, avatar, uuid FROM lc_study_user WHERE uid != ? ORDER BY uid DESC LIMIT ?",
			uid, limit); err == nil {
			if len(allUsers) == limit {
				log.Printf("[chat] 管理员联系人列表达到上限 %d，已截断（可用 CHAT_CONTACT_LIMIT 调整）", limit)
			}
			for _, u := range allUsers {
				addPlaceholder(u, "点击发起对话", "")
			}
		}

	// 非 uid=1 的管理员：下级 + uid=1
	case scope.IsAdmin:
		appendSystemAdmin()
		appendSubordinates()

	// 非管理员且上级是 1（总代理）：上级(uid=1) + 下级。
	// 对总代理而言 uid=1 既是系统管理员也是其上级，沿用"点击联系上级"文案。
	case scope.ParentUID == 1:
		if adminInfo, ok := fetchUser(1); ok {
			addPlaceholder(adminInfo, "点击联系上级", "system_admin")
		}
		appendSubordinates()

	// 非管理员且上级不是 1：上级 + uid=1 + 下级
	default:
		if scope.ParentUID > 0 {
			if parentInfo, ok := fetchUser(scope.ParentUID); ok {
				addPlaceholder(parentInfo, "点击联系上级", "")
			}
		}
		appendSystemAdmin()
		appendSubordinates()
	}

	return sessions, nil
}

// ================================
// 聊天消息历史查询（游标分页 + 缓存友好）
// ================================

// chatMessageSelectCols 统一的消息查询列（含自增 id，供前端做复合游标 tiebreak）
const chatMessageSelectCols = `m.id, m.msg_id, m.sender_uid, m.receiver_uid, m.type, m.content, m.created_at,
		       u.name as sender_name, u.avatar as sender_avatar`

// getChatMessagesByCursor 向上翻历史（复合游标 created_at + id，利用 idx_conversation）
// cursor/cursorID: 上一页最旧消息的 created_at 与 id，首次请求传 0/0
// 复合游标彻底解决同毫秒消息在分页边界被 `created_at < ?` 静默丢弃的问题。
func getChatMessagesByCursor(ctx context.Context, convID string, cursor, cursorID int64, pageSize int) ([]ChatMessage, error) {
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 50
	}

	var rows []ChatMessageRow
	var err error

	if cursor <= 0 {
		// 首次加载：无游标，直接取最新消息
		err = db.SelectContext(ctx, &rows, `
			SELECT `+chatMessageSelectCols+`
			FROM lc_study_messages m
			LEFT JOIN lc_study_user u ON m.sender_uid = u.uid
			WHERE m.conversation_id = ?
			ORDER BY m.created_at DESC, m.id DESC LIMIT ?`,
			convID, pageSize)
	} else {
		// 游标翻页：(created_at, id) 复合游标，严格早于上一页最旧消息
		err = db.SelectContext(ctx, &rows, `
			SELECT `+chatMessageSelectCols+`
			FROM lc_study_messages m
			LEFT JOIN lc_study_user u ON m.sender_uid = u.uid
			WHERE m.conversation_id = ? AND (m.created_at < ? OR (m.created_at = ? AND m.id < ?))
			ORDER BY m.created_at DESC, m.id DESC LIMIT ?`,
			convID, cursor, cursor, cursorID, pageSize)
	}

	if err != nil {
		return nil, err
	}

	messages := mapChatMessageRows(rows)

	// 反转为正序，最新消息在最后（前端加载更自然）
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}

	return messages, nil
}

// getChatMessagesAfter 向前补拉：取严格晚于 (after, afterID) 的消息，正序返回。
// 断线/后台期间错过 >pageSize 条消息时，前端循环调用直到不足一页，补齐空洞。
func getChatMessagesAfter(ctx context.Context, convID string, after, afterID int64, pageSize int) ([]ChatMessage, error) {
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 50
	}
	var rows []ChatMessageRow
	err := db.SelectContext(ctx, &rows, `
		SELECT `+chatMessageSelectCols+`
		FROM lc_study_messages m
		LEFT JOIN lc_study_user u ON m.sender_uid = u.uid
		WHERE m.conversation_id = ? AND (m.created_at > ? OR (m.created_at = ? AND m.id > ?))
		ORDER BY m.created_at ASC, m.id ASC LIMIT ?`,
		convID, after, after, afterID, pageSize)
	if err != nil {
		return nil, err
	}
	// 已是正序（ASC），直接映射
	return mapChatMessageRows(rows), nil
}

// mapChatMessageRows 将 DB 行映射为 ChatMessage（含图片和文件附件 JSON 解析），不改变顺序
func mapChatMessageRows(rows []ChatMessageRow) []ChatMessage {
	messages := make([]ChatMessage, 0, len(rows))
	for _, mr := range rows {
		m := ChatMessage{
			ID:          mr.ID,
			MsgID:       mr.MsgID,
			SenderUID:   mr.SenderUID,
			ReceiverUID: mr.ReceiverUID,
			Type:        mr.Type,
			Content:     mr.Content,
			CreatedAt:   mr.CreatedAt,
		}
		m.SenderName = SafeStr(mr.SenderName)
		m.SenderAvatar = SafeStr(mr.SenderAvatar)
		if mr.Type == 2 && strings.HasPrefix(mr.Content, "{") {
			imagesStr := gjson.Get(mr.Content, "images").Raw
			if imagesStr != "" && imagesStr != "null" {
				var images []string
				if err := json.Unmarshal([]byte(imagesStr), &images); err == nil {
					m.Images = images
				}
			}
		}
		if mr.Type == 3 && strings.HasPrefix(mr.Content, "{") {
			filesJSON := gjson.Get(mr.Content, "files").Raw
			if filesJSON != "" && filesJSON != "null" {
				var files []ChatFileMeta
				if err := json.Unmarshal([]byte(filesJSON), &files); err == nil {
					m.Files = files
				}
			}
		}
		messages = append(messages, m)
	}
	return messages
}

// ================================
// 标记消息已读（带缓存失效）
// ================================

// markMessageReadCached 标记消息已读：清零未读并推进 last_read_time 水位线，同步失效会话缓存。
// last_read_time 是权威已读水位线：Worker 落库增量未读时，早于该水位线的消息不再计数，
// 从根本上消除"同步清零 vs 异步 +1"的幻影未读竞态。
// 用 upsert 而非 UPDATE：会话首条消息场景下行还不存在（Worker 500ms 后才 INSERT），
// 先落水位线行才能让随后的增量判断生效；行的预览/时间随后由 Worker 的 upsert 补齐。
func markMessageReadCached(uid, targetUID int64) error {
	now := time.Now().UnixMilli()
	_, err := db.Exec(`
		INSERT INTO lc_study_chat_sessions (owner_uid, target_uid, last_msg_content, last_msg_time, unread_count, last_read_time, created_at, updated_at)
		VALUES (?, ?, '', 0, 0, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			unread_count = 0, last_read_time = GREATEST(last_read_time, VALUES(last_read_time)), updated_at = VALUES(updated_at)`,
		uid, targetUID, now, now, now)
	if err == nil {
		invalidateChatSessionCache(uid)
	}
	return err
}

// ================================
// 图片并发上传辅助
// ================================

// imageUploadTask 单张图片处理任务
type imageUploadTask struct {
	Index    int
	Header   interface{} // *multipart.FileHeader
	File     interface{} // multipart.File
	OK       bool
	URL      string
	Filename string
	ErrMsg   string
}

// processImageTask 并发处理单张图片（ProcessImage + 落盘）
func processImageTask(task *imageUploadTask, uid int64, uploadDir string) {
	header, ok := task.Header.(*multipart.FileHeader)
	if !ok {
		task.OK = false
		task.ErrMsg = "文件头解析失败"
		return
	}

	// 文件大小校验（每张最大 5MB，已在入口层校验，这里防御性检查）
	if header.Size > chatImageMaxSize {
		task.OK = false
		task.ErrMsg = "图片大小超出5MB限制"
		return
	}

	file, ok := task.File.(multipart.File)
	if !ok {
		task.OK = false
		task.ErrMsg = "无法读取文件"
		return
	}
	defer file.Close()

	// 安全处理图片（解码 + 重编码，清洗恶意内容；自动 JPEG/PNG + 限制边长减小体积）
	encoded, ext, err := ProcessImageEx(file, ImageOption{
		MaxSize: chatImageMaxSize,
		Allowed: []string{"image/jpeg", "image/png", "image/webp"},
		MaxDim:  1600,
	})
	if err != nil {
		task.OK = false
		task.ErrMsg = err.Error()
		return
	}

	// 生成唯一文件名（后缀由编码格式决定）
	newFilename := fmt.Sprintf("chat_%d_%d_%s%s", uid, time.Now().UnixMilli(),
		uuid.New().String()[:8], ext)

	// 启用存储桶时直接写入对象存储，消息里存绝对地址，读图不再经过本服务。
	if storageEnabled() {
		cfg := currentS3Config()
		key := storageChatImageKey(cfg, newFilename)
		if err := s3PutReader(encoded, key, imageContentType(ext), "public, max-age=2592000, immutable"); err != nil {
			logS3Error("上传聊天图片", key, err)
			task.OK = false
			task.ErrMsg = "保存文件失败"
			return
		}
		task.OK = true
		task.URL = cfg.objectURL(key)
		task.Filename = newFilename
		return
	}

	dstPath := filepath.Clean(filepath.Join(uploadDir, newFilename))
	// 路径遍历防护：确保最终路径在 uploadDir 内
	if !strings.HasPrefix(dstPath, filepath.Clean(uploadDir)+string(os.PathSeparator)) {
		task.OK = false
		task.ErrMsg = "非法的文件路径"
		return
	}

	out, err := os.Create(dstPath)
	if err != nil {
		task.OK = false
		task.ErrMsg = "保存文件失败"
		return
	}
	if _, err := out.Write(encoded); err != nil {
		out.Close()
		task.OK = false
		task.ErrMsg = "写入文件失败"
		return
	}
	out.Close()

	task.OK = true
	task.URL = fmt.Sprintf("/uploads/chat/%s", newFilename)
	task.Filename = newFilename
}
