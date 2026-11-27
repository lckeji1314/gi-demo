package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	json "github.com/json-iterator/go"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/tidwall/gjson"
)

// ================================
// 聊天图片上传常量
// ================================

const (
	chatImageUploadDir = "./uploads/chat" // 聊天图片上传目录
	maxChatImages      = 5                // 单次最多上传图片数
	chatImageMaxSize   = 5 << 20          // 单张图片最大 5MB
)

// ================================
// WebSocket 心跳常量（企业级保活配置）
// ================================
const (
	writeWait      = 10 * time.Second    // 写入超时时间
	pongWait       = 60 * time.Second    // 等待 Pong 的最大时间 (Nginx 默认超时 60s)
	pingPeriod     = (pongWait * 9) / 10 // 发送 Ping 频率，必须小于 pongWait (54 秒)
	maxMessageSize = 512 * 1024          // 限制最大消息体，防止恶意攻击爆内存
)

// ================================
// WebSocket 配置
// ================================

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     isAllowedWebSocketOrigin,
}

// ================================
// 聊天相关结构体（使用指针处理 NULL）
// ================================

// UserBasicInfo 用户基本信息
type UserBasicInfo struct {
	UID    int64   `db:"uid"`
	Name   *string `db:"name"`
	Avatar *string `db:"avatar"`
	UUID   *string `db:"uuid"`
	Roles  *string `db:"roles"`
}

// ChatSessionRow 会话行结构（需要从 JOIN 查询映射）
type ChatSessionRow struct {
	TargetUID      int64   `db:"target_uid"`
	TargetName     *string `db:"target_name"`
	TargetAvatar   *string `db:"target_avatar"`
	TargetUUID     *string `db:"target_uuid"`
	LastMsgContent string  `db:"last_msg_content"`
	LastMsgTime    int64   `db:"last_msg_time"`
	UnreadCount    int     `db:"unread_count"`
}

// ChatMessageRow 消息行结构（需要从 JOIN 查询映射）
type ChatMessageRow struct {
	ID             int64   `db:"id"`
	MsgID          string  `db:"msg_id"`
	SenderUID      int64   `db:"sender_uid"`
	ReceiverUID    int64   `db:"receiver_uid"`
	ConversationID *string `db:"conversation_id"`
	Type           int     `db:"type"`
	Content        string  `db:"content"`
	CreatedAt      int64   `db:"created_at"`
	SenderName     *string `db:"sender_name"`
	SenderAvatar   *string `db:"sender_avatar"`
}

// WSRequestType WebSocket 请求类型
type WSRequestType string

const (
	WSReqGetSessions WSRequestType = "get_sessions" // 获取会话列表
	WSReqGetMessages WSRequestType = "get_messages" // 获取聊天记录
	WSReqSendMessage WSRequestType = "send_message" // 发送消息
	WSReqMarkRead    WSRequestType = "mark_read"    // 标记已读
)

// WSResponseType WebSocket 响应类型
type WSResponseType string

const (
	WSResSessions    WSResponseType = "sessions"     // 会话列表响应
	WSResMessages    WSResponseType = "messages"     // 聊天记录响应
	WSResMessageSent WSResponseType = "message_sent" // 消息发送响应
	WSResMarkedRead  WSResponseType = "marked_read"  // 标记已读响应
	WSResError       WSResponseType = "error"        // 错误响应
)

// WSMessage WebSocket 基础消息结构
type WSMessage struct {
	Type  WSRequestType `json:"type"`
	Data  any           `json:"data,omitempty"`
	ReqID string        `json:"req_id,omitempty"` // 前端请求唯一 ID，后端原样返回用于精准匹配
}

// WSResponse WebSocket 响应结构
type WSResponse struct {
	Type  WSResponseType `json:"type"`
	Code  int            `json:"code"`
	Msg   string         `json:"msg,omitempty"`
	Data  any            `json:"data,omitempty"`
	ReqID string         `json:"req_id,omitempty"` // 前端请求唯一 ID，原样返回
}

// ChatMessage 消息结构
type ChatMessage struct {
	ID             int64          `json:"id"`
	MsgID          string         `json:"msg_id"`
	SenderUID      int64          `json:"sender_uid"`
	ReceiverUID    int64          `json:"receiver_uid"`
	ConversationID string         `json:"conversation_id,omitempty"`
	Type           int            `json:"type"`
	Content        string         `json:"content"`
	Images         []string       `json:"images,omitempty"` // 图片 URL 列表
	Files          []ChatFileMeta `json:"files,omitempty"`  // 普通文件附件列表
	CreatedAt      int64          `json:"created_at"`
	SenderName     string         `json:"sender_name,omitempty"`
	SenderAvatar   string         `json:"sender_avatar,omitempty"`
}

// ChatSession 会话结构
type ChatSession struct {
	TargetUID      int64  `json:"target_uid"`
	TargetName     string `json:"target_name"`
	TargetAvatar   string `json:"target_avatar"`
	LastMsgContent string `json:"last_msg_content"`
	LastMsgTime    int64  `json:"last_msg_time"`
	UnreadCount    int    `json:"unread_count"`
	TargetRole     string `json:"target_role"` // 目标用户角色标签：system_admin(系统管理员)、superior(上级)、subordinate(下级)、normal(普通用户)
}

// 请求数据结构
type WSGetMessagesData struct {
	TargetUID int64 `json:"target_uid"`
	Cursor    int64 `json:"cursor,omitempty"`    // 向上翻页：上一页最旧消息的 created_at（毫秒），首次请求传 0
	CursorID  int64 `json:"cursor_id,omitempty"` // 向上翻页：上一页最旧消息的 id，用于同毫秒 tiebreak
	After     int64 `json:"after,omitempty"`     // 向前补拉：本地已知最新消息的 created_at（毫秒），断线重连补洞用
	AfterID   int64 `json:"after_id,omitempty"`  // 向前补拉：本地已知最新消息的 id，用于同毫秒 tiebreak
	PageSize  int   `json:"pageSize,omitempty"`
}

type WSSendMessageData struct {
	ReceiverUID int64          `json:"receiver_uid"`
	Type        int            `json:"type"`
	Content     string         `json:"content"`
	Images      []string       `json:"images,omitempty"` // 图片 URL 列表（最多5张）
	Files       []ChatFileMeta `json:"files,omitempty"`  // 普通文件附件列表（最多5个）
}

type WSMarkReadData struct {
	TargetUID int64 `json:"target_uid"`
}

// 响应数据结构
type WSSessionsResponseData struct {
	Sessions []ChatSession `json:"sessions"`
}

type WSMessagesResponseData struct {
	Messages []ChatMessage `json:"messages"`
}

type WSMessageSentResponseData struct {
	MsgID          string `json:"msg_id"`
	ConversationID string `json:"conversation_id"`
	CreatedAt      int64  `json:"created_at"`
}

// ================================
// WebSocket 客户端与 Hub
// ================================

// WSClient WebSocket 客户端
//
// 【生命周期约定】client.Send 永远不会被 close，改用 Done 广播退出信号。
// 原因：Send 有多个生产者（Hub.Run 广播、readPump 里的 sendWSSuccess/sendWSError），
// 任何一方 close 都会让其他生产者 panic("send on closed channel") 从而杀死整个进程。
// 关闭流程统一为：closed.Store(true) → close(Done) → writePump 退出并 Conn.Close() → readPump 退出。
type WSClient struct {
	Conn   *websocket.Conn
	Send   chan []byte
	Done   chan struct{} // 关闭信号（只 close 一次，由 closed 保证）
	UserID int64
	closed atomic.Bool // 防止重复关闭 Done 导致 panic
}

// shutdown 幂等地标记客户端已关闭并广播退出信号。绝不 close(Send)。
func (c *WSClient) shutdown() {
	if !c.closed.Swap(true) {
		close(c.Done)
	}
}

// trySend 非阻塞安全发送：客户端已关闭或缓冲区满时直接丢弃并返回 false，
// 永不阻塞 readPump，也永不向已关闭的客户端写入。
func (c *WSClient) trySend(data []byte) bool {
	if c.closed.Load() {
		return false
	}
	select {
	case c.Send <- data:
		return true
	case <-c.Done:
		return false
	default:
		// 缓冲区满：客户端消费不过来，主动踢出而不是阻塞服务端
		c.shutdown()
		return false
	}
}

// WSHub WebSocket 消息中心
type WSHub struct {
	Clients   map[int64][]*WSClient
	Mutex     sync.RWMutex
	Broadcast chan *WSBroadcastMessage
}

// WSBroadcastMessage 发送给特定用户的消息
type WSBroadcastMessage struct {
	UserID int64
	Data   []byte
}

// 全局 WebSocket Hub
var GlobalWSHub = &WSHub{
	Clients:   make(map[int64][]*WSClient),
	Broadcast: make(chan *WSBroadcastMessage, 256),
}

// Run 启动 Hub 循环
func (h *WSHub) Run() {
	for msg := range h.Broadcast {
		// 1. 快速拷贝用户客户端列表，不要在锁内做耗时操作
		h.Mutex.RLock()
		targets := make([]*WSClient, len(h.Clients[msg.UserID]))
		copy(targets, h.Clients[msg.UserID])
		h.Mutex.RUnlock() // 立即释放锁

		// 2. 锁外发送，避免阻塞其他 goroutine
		// 缓冲区满 = 慢客户端：trySend 内部会 shutdown（只关 Done，不关 Send），
		// 由 writePump/readPump 各自的 defer 完成摘除与连接关闭。
		for _, client := range targets {
			if !client.trySend(msg.Data) {
				h.RemoveClient(msg.UserID, client)
			}
		}
	}
}

// AddClient 添加客户端。
// 单用户连接数超过 maxConnsPerUser 时踢掉最早的连接（切片头部即最早接入）：
// 每条连接都持有一对 goroutine 与 256 容量的缓冲，无上限累积会让单个已认证用户
// 撑爆服务端内存。被踢连接的 readPump/writePump 由 Done 信号驱动各自退出并清理。
func (h *WSHub) AddClient(userID int64, client *WSClient) {
	h.Mutex.Lock()
	clients := append(h.Clients[userID], client)
	var evicted []*WSClient
	if len(clients) > maxConnsPerUser {
		cut := len(clients) - maxConnsPerUser
		evicted = append(evicted, clients[:cut]...)
		// 复制到新切片而非直接 clients[cut:]：后者与原数组共享存储，
		// 数组头部仍持有被踢客户端的指针，使其（及 Send 通道里残留的消息）无法回收。
		kept := make([]*WSClient, maxConnsPerUser)
		copy(kept, clients[cut:])
		clients = kept
	}
	h.Clients[userID] = clients
	h.Mutex.Unlock()

	// 锁外 shutdown：虽然 shutdown 本身不取 Hub 锁，仍避免在持锁期间触发对端清理路径
	for _, old := range evicted {
		log.Printf("[WS] 单用户连接数超过 %d，踢出最早连接 uid=%d", maxConnsPerUser, userID)
		old.shutdown()
	}
}

// RemoveClient 移除客户端
func (h *WSHub) RemoveClient(userID int64, client *WSClient) {
	h.Mutex.Lock()
	h.removeClient(userID, client)
	h.Mutex.Unlock()
}

func (h *WSHub) removeClient(userID int64, client *WSClient) {
	clients := h.Clients[userID]
	for i, c := range clients {
		if c == client {
			h.Clients[userID] = append(clients[:i], clients[i+1:]...)
			break
		}
	}
	if len(h.Clients[userID]) == 0 {
		delete(h.Clients, userID)
	}
}

// IsOnline 检查用户是否在线
func (h *WSHub) IsOnline(userID int64) bool {
	h.Mutex.RLock()
	defer h.Mutex.RUnlock()
	return len(h.Clients[userID]) > 0
}

// SendToUser 向特定用户发送消息
func (h *WSHub) SendToUser(userID int64, message interface{}) {
	data, _ := json.Marshal(message)
	select {
	case h.Broadcast <- &WSBroadcastMessage{UserID: userID, Data: data}:
	default:
		// Broadcast 队列满（256）时不阻塞业务 goroutine，丢弃这一帧推送。
		// 消息本身仍由异步 Worker 落库，客户端重连/resync 时会补拉，不丢数据。
		log.Printf("[WS] Broadcast 队列已满，丢弃推送 uid=%d", userID)
	}
}

// 启动 Hub
func init() {
	go GlobalWSHub.Run()
}

// ================================
// WebSocket 处理器
// ================================

// uidFromRefreshCookie 从 HttpOnly 的 refresh_token Cookie 解析并校验用户身份。
//
// 用于浏览器无法携带 Authorization 头的 WebSocket 握手。
// Access Token 存于 localStorage，握手不能使用 Bearer 头；
// refresh_token 是 Path=/ 的 HttpOnly Cookie，浏览器会自动附带。
// 返回 uid>0 表示身份有效（含账号仍处于激活状态的校验）。
func uidFromRefreshCookie(r *http.Request) (int64, bool) {
	cookie, err := r.Cookie("refresh_token")
	if err != nil || cookie.Value == "" {
		return 0, false
	}
	if TokenCache == nil {
		return 0, false
	}
	item := TokenCache.Get(redisKeyPrefix + cookie.Value)
	if item == nil {
		return 0, false
	}
	uid, err := strconv.ParseInt(item.Value(), 10, 64)
	if err != nil || uid <= 0 || !isUserActive(r.Context(), uid) {
		return 0, false
	}
	return uid, true
}

// wsHandler WebSocket 连接处理
func wsHandler(w http.ResponseWriter, r *http.Request) {
	uid, ok := uidFromRefreshCookie(r)
	if !ok {
		http.Error(w, "无效的认证会话", http.StatusUnauthorized)
		return
	}

	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	client := &WSClient{
		Conn:   conn,
		Send:   make(chan []byte, 256),
		Done:   make(chan struct{}),
		UserID: uid,
	}

	GlobalWSHub.AddClient(uid, client)

	// 启动读写协程
	go writePump(client)
	go readPump(client, uid) // 传递 uid 参数
}

func isAllowedWebSocketOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		// 浏览器发起的 WS 握手一定带 Origin；空 Origin 只可能来自非浏览器客户端。
		// 默认拒绝以杜绝 CSWSH 隐患；确需放行非浏览器客户端时置 WS_ALLOW_EMPTY_ORIGIN=true。
		return getEnv("WS_ALLOW_EMPTY_ORIGIN", "") == "true"
	}
	parsedOrigin, err := url.Parse(origin)
	if err != nil || parsedOrigin.Host == "" {
		return false
	}
	if strings.EqualFold(parsedOrigin.Host, r.Host) {
		return true
	}
	for _, allowedOrigin := range strings.Split(getEnv("WS_ALLOWED_ORIGINS", ""), ",") {
		allowedOrigin = strings.TrimSpace(allowedOrigin)
		if allowedOrigin != "" && strings.EqualFold(strings.TrimRight(allowedOrigin, "/"), strings.TrimRight(origin, "/")) {
			return true
		}
	}
	return false
}

// readPump 读取消息并处理请求
// 企业级实现：包含心跳保活、超时控制、内存泄漏防御
func readPump(client *WSClient, uid int64) {
	defer func() {
		// 防御性 recover：任何残留 panic 只影响这一个连接，绝不波及整个进程
		if r := recover(); r != nil {
			log.Printf("[WS] readPump panic 已恢复 uid=%d: %v", uid, r)
		}
		client.shutdown() // 广播退出信号，触发 writePump 退出
		GlobalWSHub.RemoveClient(client.UserID, client)
		// 关闭连接以触发 writePump 退出
		client.Conn.Close()
	}()

	// 1. 限制消息大小，防止恶意攻击爆内存
	client.Conn.SetReadLimit(maxMessageSize)

	// 2. 设定初次死亡倒计时
	client.Conn.SetReadDeadline(time.Now().Add(pongWait))

	// 3. 注册 Pong 处理器（核心续命逻辑）
	// 每次收到客户端的 Pong 响应，重置死亡倒计时
	client.Conn.SetPongHandler(func(appData string) error {
		client.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	// 4. 消息读取循环
	for {
		_, message, err := client.Conn.ReadMessage()
		if err != nil {
			// 读取错误说明客户端已断开，必须退出循环
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure, websocket.CloseNormalClosure) {
			}
			break
		}

		// 解析并处理请求消息
		var req WSMessage
		if err := json.Unmarshal(message, &req); err != nil {
			sendWSError(client, "消息格式错误", "")
			continue
		}

		// 处理心跳消息（兼容旧版前端）：直接回发本连接，收到应用层 ping 也重置读超时
		if req.Type == "ping" {
			client.Conn.SetReadDeadline(time.Now().Add(pongWait))
			pong, _ := json.Marshal(map[string]string{"type": "pong"})
			client.trySend(pong)
			continue
		}

		// 处理业务请求
		handleWSRequest(client, uid, req)
	}
}

// handleWSRequest 处理 WebSocket 请求
func handleWSRequest(client *WSClient, uid int64, req WSMessage) {
	switch req.Type {
	case WSReqGetSessions:
		handleGetSessions(client, uid, req.ReqID)
	case WSReqGetMessages:
		handleGetMessages(client, uid, req.Data, req.ReqID)
	case WSReqSendMessage:
		handleSendMessage(client, uid, req.Data, req.ReqID)
	case WSReqMarkRead:
		handleMarkRead(client, uid, req.Data, req.ReqID)
	default:
		sendWSError(client, "未知的请求类型: "+string(req.Type), req.ReqID)
	}
}

// sendWSError 发送错误响应（非阻塞安全发送，绝不 panic）
func sendWSError(client *WSClient, msg string, reqID string) {
	data, _ := json.Marshal(WSResponse{
		Type:  WSResError,
		Code:  400,
		Msg:   msg,
		ReqID: reqID,
	})
	client.trySend(data)
}

// sendWSSuccess 发送成功响应（非阻塞安全发送，绝不 panic）
func sendWSSuccess(client *WSClient, respType WSResponseType, data any, reqID string) {
	resp := WSResponse{
		Type:  respType,
		Code:  200,
		Msg:   "success",
		Data:  data,
		ReqID: reqID,
	}
	jsonData, _ := json.Marshal(resp)
	client.trySend(jsonData)
}

// handleGetSessions 处理获取会话列表请求
func handleGetSessions(client *WSClient, uid int64, reqID string) {
	sessions, err := getChatSessions(uid)
	if err != nil {
		log.Printf("[WS] 获取会话列表失败: uid=%d, err=%v", uid, err)
		sendWSError(client, "获取会话列表失败，请稍后重试", reqID)
		return
	}
	sendWSSuccess(client, WSResSessions, WSSessionsResponseData{Sessions: sessions}, reqID)
}

// handleGetMessages 处理获取聊天记录请求（游标分页）
func handleGetMessages(client *WSClient, uid int64, data any, reqID string) {
	var reqData WSGetMessagesData
	jsonData, err := json.Marshal(data)
	if err != nil {
		sendWSError(client, "参数格式错误", reqID)
		return
	}
	if err := json.Unmarshal(jsonData, &reqData); err != nil {
		sendWSError(client, "参数格式错误", reqID)
		return
	}

	if reqData.TargetUID <= 0 {
		sendWSError(client, "参数错误: target_uid 为空", reqID)
		return
	}

	// 权限验证：检查是否可以与目标用户聊天
	if allowed, msg := canChatWith(uid, reqData.TargetUID); !allowed {
		sendWSError(client, msg, reqID)
		return
	}

	// 生成 conversation_id
	convID := BuildConversationID(uid, reqData.TargetUID)
	if convID == "" {
		sendWSError(client, "会话ID生成失败", reqID)
		return
	}

	pageSize := reqData.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 50
	}

	// 使用游标分页查询（利用 idx_conversation 联合索引 + id tiebreak）
	// After>0 表示向前补拉（断线重连补洞）；否则按 Cursor 向上翻历史。
	var messages []ChatMessage
	if reqData.After > 0 {
		messages, err = getChatMessagesAfter(context.Background(), convID, reqData.After, reqData.AfterID, pageSize)
	} else {
		messages, err = getChatMessagesByCursor(context.Background(), convID, reqData.Cursor, reqData.CursorID, pageSize)
	}
	if err != nil {
		log.Printf("[WS] 获取消息记录失败: uid=%d, err=%v", uid, err)
		sendWSError(client, "获取消息记录失败，请稍后重试", reqID)
		return
	}

	sendWSSuccess(client, WSResMessages, WSMessagesResponseData{Messages: messages}, reqID)
}

// ================================
// 聊天权限：单一真相源
// ================================

// chatScope 是聊天权限的唯一判定依据：一次解析出当前用户的角色与上级，
// 之后可对任意 target 做 O(1) 判定。
//
// 【为什么要有这个类型】此前权限规则在 canChatWith（发消息/读消息）和
// getChatSessionsFromDB（会话列表）里各实现了一遍，且列表侧对"已存在的会话行"
// 完全没有过滤 —— 只要聊过天，会话行就永久可见，无论层级关系后来怎么变。
// 表现为"列表里看得到但发不出去"，并泄漏对方姓名/头像/最后一条消息预览。
// 现在两条路径都必须经过 allows，规则只有一处。
type chatScope struct {
	UID       int64
	IsAdmin   bool
	ParentUID int64 // 上级 uid（用户表 uuid 列存的是上级 uid）
}

// newChatScope 构建当前用户的权限视图（走 60s 元信息缓存）。
func newChatScope(uid int64) (chatScope, error) {
	meta, err := getUserChatMeta(uid)
	if err != nil {
		return chatScope{}, err
	}
	return chatScope{
		UID:       uid,
		IsAdmin:   uid == 1 || hasRole(meta.Roles, "role_admin"),
		ParentUID: meta.ParentUID,
	}, nil
}

// allows 判定当前用户是否可与 target 通信。
//
// targetParentUID 由调用方提供而非内部查库：会话列表一次要判定上千个联系人，
// 而那条 JOIN 查询本就带出了 u.uuid，内部回查会变成上千次 Redis 往返。
//
// 规则（与下方 getChatSessionsFromDB 共用）：
//   - uid=1（系统管理员）：与所有人可聊
//   - 任何人：与自己的直接下级可聊
//   - 非 uid=1 的管理员：额外只可聊 uid=1
//   - 非管理员且上级是 1（总代理）：额外只可聊上级(uid=1)
//   - 非管理员且上级不是 1：额外可聊上级与 uid=1
func (s chatScope) allows(targetUID, targetParentUID int64) bool {
	if targetUID <= 0 || targetUID == s.UID {
		return false
	}
	if s.UID == 1 {
		return true
	}
	// 直接下级：三种身份都允许
	if targetParentUID > 0 && targetParentUID == s.UID {
		return true
	}
	if s.IsAdmin {
		return targetUID == 1
	}
	if s.ParentUID == 1 {
		return targetUID == 1
	}
	return targetUID == 1 || (s.ParentUID > 0 && s.ParentUID == targetUID)
}

// canChatWith 检查用户是否有权限与目标用户聊天（发消息/读消息/标记已读的入口校验）。
func canChatWith(uid, targetUID int64) (bool, string) {
	if uid == targetUID {
		return false, "不能和自己聊天"
	}

	scope, err := newChatScope(uid)
	if err != nil {
		return false, "获取用户信息失败"
	}
	// uid=1 与所有人可聊，无需回查 target 元信息
	if scope.UID == 1 {
		return true, ""
	}

	// target 元信息取不到时按"非下级"处理：其余分支（上级/uid=1）不依赖它
	var targetParentUID int64
	if tMeta, err := getUserChatMeta(targetUID); err == nil {
		targetParentUID = tMeta.ParentUID
	}

	if scope.allows(targetUID, targetParentUID) {
		return true, ""
	}
	return false, "没有聊天权限"
}

// handleSendMessage 处理发送消息请求（支持文本和图片）
func handleSendMessage(client *WSClient, uid int64, data any, reqID string) {
	var reqData WSSendMessageData
	jsonData, err := json.Marshal(data)
	if err != nil {
		sendWSError(client, "参数格式错误", reqID)
		return
	}
	if err := json.Unmarshal(jsonData, &reqData); err != nil {
		sendWSError(client, "参数格式错误", reqID)
		return
	}

	if reqData.ReceiverUID <= 0 {
		sendWSError(client, "参数错误: receiver_uid 无效", reqID)
		return
	}

	if reqData.ReceiverUID == uid {
		sendWSError(client, "不能给自己发消息", reqID)
		return
	}

	// 限流置于权限校验之前：拒绝路径不应消耗 Redis 点查与落库资源
	if !allowChatSend(uid) {
		sendWSError(client, "发送过于频繁，请稍后再试", reqID)
		return
	}

	// 权限验证：检查是否可以与目标用户聊天
	if allowed, msg := canChatWith(uid, reqData.ReceiverUID); !allowed {
		sendWSError(client, msg, reqID)
		return
	}

	if reqData.Type <= 0 {
		reqData.Type = 1
	}

	// 图片与文件消息校验。文件必须在此再次核验，不能信任上传接口返回后
	// 客户端自行拼出的 URL、文件名或大小。
	if reqData.Type == 2 {
		// 图片同样必须校验 URL 形状：此前只检查数量，客户端可传任意外站地址，
		// 前端会直接放进 <img src>，使会话成为钓鱼图/追踪像素的投递面
		// （外站服务器能拿到每个查看者的 IP 与查看时间）。
		imgs, err := validateChatImages(uid, reqData.Images)
		if err != nil {
			sendWSError(client, err.Error(), reqID)
			return
		}
		reqData.Images = imgs
	} else if reqData.Type == 3 {
		files, err := validateChatFiles(uid, reqData.Files)
		if err != nil {
			sendWSError(client, err.Error(), reqID)
			return
		}
		reqData.Files = files
	} else {
		// 文本消息：content 不能为空
		if reqData.Content == "" {
			sendWSError(client, "参数错误: content 为空", reqID)
			return
		}
	}

	// 文本长度上限：maxMessageSize（512KB）是整帧上限，对单条文本消息过宽，
	// 直接决定了能往 DB 里塞多少垃圾。按 rune 计数，避免中文被按字节误判。
	// 图片消息的 content 是附带文字，同样受限。
	if utf8.RuneCountInString(reqData.Content) > chatMaxContentRunes {
		sendWSError(client, fmt.Sprintf("消息内容过长，最多%d字", chatMaxContentRunes), reqID)
		return
	}

	msgID, createdAt, err := sendMessageToUser(uid, reqData.ReceiverUID, reqData.Type, reqData.Content, reqData.Images, reqData.Files)
	if err != nil {
		log.Printf("[WS] 发送消息失败: uid=%d, receiver=%d, err=%v", uid, reqData.ReceiverUID, err)
		sendWSError(client, "发送失败，请稍后重试", reqID)
		return
	}

	convID := BuildConversationID(uid, reqData.ReceiverUID)
	sendWSSuccess(client, WSResMessageSent, WSMessageSentResponseData{
		MsgID:          msgID,
		ConversationID: convID,
		CreatedAt:      createdAt,
	}, reqID)
}

// handleMarkRead 处理标记已读请求
func handleMarkRead(client *WSClient, uid int64, data any, reqID string) {
	var reqData WSMarkReadData
	jsonData, err := json.Marshal(data)
	if err != nil {
		sendWSError(client, "参数格式错误", reqID)
		return
	}
	if err := json.Unmarshal(jsonData, &reqData); err != nil {
		sendWSError(client, "参数格式错误", reqID)
		return
	}

	if reqData.TargetUID <= 0 {
		sendWSError(client, "参数错误: target_uid 无效", reqID)
		return
	}

	// 权限验证：检查是否可以与目标用户聊天
	if allowed, msg := canChatWith(uid, reqData.TargetUID); !allowed {
		sendWSError(client, msg, reqID)
		return
	}

	// 标记已读（带缓存失效）
	if err := markMessageReadCached(uid, reqData.TargetUID); err != nil {
		log.Printf("[WS] 标记已读失败: uid=%d, target=%d, err=%v", uid, reqData.TargetUID, err)
		sendWSError(client, "标记失败，请稍后重试", reqID)
		return
	}

	// 多端已读同步：推给【本用户的所有在线连接】（不是对方），让其他标签页/设备同步清空该会话未读。
	// read_sync 无 req_id，与 marked_read 响应（带 req_id、仅回发起方）是两个不同帧。
	GlobalWSHub.SendToUser(uid, map[string]interface{}{
		"type": "read_sync",
		"data": map[string]interface{}{"target_uid": reqData.TargetUID},
	})

	sendWSSuccess(client, WSResMarkedRead, nil, reqID)
}

// ================================
// 数据库操作函数（从 handlers 提取）
// ================================

// getUserRoleTag 获取用户角色标签
// currentUID: 当前用户uid, currentUserUUID: 当前用户uuid（当前用户的 uuid 等于其上级的 uid）
// targetUID: 目标用户uid, targetUserUUID: 目标用户uuid
// 返回值：system_admin(系统管理员)、superior(上级)、subordinate(下级)
func getUserRoleTag(currentUID int64, currentUserUUID string, targetUID int64, targetUserUUID string) string {
	// 系统管理员 uid=1
	if targetUID == 1 {
		return "system_admin"
	}
	// targetUserUUID == currentUID 表示：目标用户的uuid等于当前用户的uid，说明当前用户是目标用户的下级
	if targetUserUUID != "" {
		if pid, err := strconv.ParseInt(targetUserUUID, 10, 64); err == nil && pid == currentUID {
			return "subordinate"
		}
	}
	// currentUserUUID == targetUID 表示：当前用户的uuid等于目标用户的uid，说明目标用户是当前用户的上级
	if currentUserUUID != "" {
		if pid, err := strconv.ParseInt(currentUserUUID, 10, 64); err == nil && pid == targetUID {
			return "superior"
		}
	}
	return ""
}

// getChatSessions 获取会话列表（带 Redis 缓存，TTL 30s，版本号防陈旧回填）
// 规则：
// - uid=1: 可以和所有用户除了uid1的聊天
// - uid!=1 且 uuid=1: 可以和下级、上级(uuid是1)聊天
// - uid!=1 且 uuid!=1: 可以和下级、上级(uuid不是1)和系统管理员(uuid是1)聊天
func getChatSessions(uid int64) ([]ChatSession, error) {
	// 优先从缓存读取
	if cached, ok := getCachedChatSessions(uid); ok {
		return cached.Sessions, nil
	}

	// 查库前捕获失效版本：若查库期间发生失效，setCachedChatSessions 会丢弃陈旧写入
	capturedVer := chatSessionVerCounter(uid).Load()

	// 缓存未命中，从数据库查询
	sessions, err := getChatSessionsFromDB(uid)
	if err != nil {
		return nil, err
	}

	// 写入缓存（版本校验）
	setCachedChatSessions(uid, sessions, capturedVer)
	return sessions, nil
}

// getChatMessages 获取聊天记录

// sendMessageToUser 发送消息给用户（支持文本和图片消息）
//
// 【落库时序】消息同步落库成功后才推送与 ack。
// 此前是"先推送、再异步落库"，中间存在最长 500ms 的窗口：进程在窗口内崩溃时，
// 收发双方都已看到过的消息在库里不存在，刷新即消失。改为同步落库后该窗口消失，
// 代价是一次 DB 往返（聊天场景不可感知），收益是能把真实自增 id 一并推给前端，
// 使乐观消息也能参与 (created_at, id) 复合游标的 tiebreak。
//
// 会话行（预览/未读）仍走异步批量：它是派生视图态、失败可由下一条消息自愈，
// 且是竞争最激烈的热行 —— 批量合并的收益全在这里，而崩溃窗口的风险全在消息侧。
func sendMessageToUser(senderUID, receiverUID int64, msgType int, content string, images []string, files []ChatFileMeta) (string, int64, error) {
	// 生成消息 ID 和时间戳（前端需要立即展示）
	msgID := uuid.New().String()
	now := time.Now().UnixMilli()
	preview := truncatePreview(content, msgType)

	// 生成 conversation_id
	convID := BuildConversationID(senderUID, receiverUID)
	if convID == "" {
		return "", 0, fmt.Errorf("会话ID生成失败")
	}

	// 图片消息特殊处理
	if msgType == 2 && len(images) > 0 {
		imageContent := map[string]interface{}{
			"text":   content,
			"images": images,
		}
		contentBytes, _ := json.Marshal(imageContent)
		content = string(contentBytes)
		if len(images) == 1 {
			preview = "[图片]"
		} else {
			preview = fmt.Sprintf("[图片×%d]", len(images))
		}
	}
	if msgType == 3 && len(files) > 0 {
		fileContent := map[string]interface{}{
			"text":  content,
			"files": files,
		}
		contentBytes, _ := json.Marshal(fileContent)
		content = string(contentBytes)
		if len(files) == 1 {
			preview = "[文件]"
		} else {
			preview = fmt.Sprintf("[文件×%d]", len(files))
		}
	}

	task := &ChatMessageTask{
		SenderUID:   senderUID,
		ReceiverUID: receiverUID,
		ConvID:      convID,
		MsgType:     msgType,
		Content:     CleanStr(content),
		Preview:     CleanStr(preview),
		MsgID:       msgID,
		CreatedAt:   now,
	}

	// 收集文件与图片的附件索引行，保留展示名、摘要和磁盘回收所需的引用记录。
	// 图片此前只校验"是不是登录用户"，任何登录用户猜到文件名即可读他人私聊图片。
	atts := buildChatAttachments(images, files)

	// 同步落库：失败直接返回 error，前端已有"发送失败，点击重试"的 UI。
	// 附件行与消息行同事务，见 insertChatMessage。
	msgRowID, err := insertChatMessage(task, atts)
	if err != nil {
		return "", 0, err
	}

	// 落库成功后推送。收发双方同一份 payload（发送方也推，用于多端回显）。
	payload := ChatMessage{
		ID:             msgRowID,
		MsgID:          msgID,
		SenderUID:      senderUID,
		ReceiverUID:    receiverUID,
		ConversationID: convID,
		Type:           msgType,
		Content:        content,
		Images:         images,
		Files:          files,
		CreatedAt:      now,
	}
	wsMessage := map[string]interface{}{"type": "new_message", "data": payload}
	GlobalWSHub.SendToUser(receiverUID, wsMessage)
	GlobalWSHub.SendToUser(senderUID, wsMessage)

	// 同步递增双方会话缓存版本号：会话行更新仍是异步的，此处先失效，
	// 让任何并发/后续的 getSessions 丢弃"未含这条消息"的陈旧库快照，
	// 避免刚推送的未读/预览被回填覆盖（读放大侧竞态）。
	invalidateChatSessionCache(senderUID)
	invalidateChatSessionCache(receiverUID)

	select {
	case chatMessageQueue <- task:
		// 投递成功，后台 Worker 批量更新会话行
	default:
		// 队列满：同步兜底更新会话行（罕见背压路径）。消息本身已落库，此处失败也不丢数据。
		log.Printf("[chat] 会话更新队列已满，同步兜底 msg_id=%s sender=%d receiver=%d", msgID, senderUID, receiverUID)
		updateSessionsBestEffort([]*ChatMessageTask{task})
	}

	return msgID, now, nil
}

// markMessageRead 标记消息已读
// 将与 targetUID 的会话未读数清零
// writePump 写入消息
// 企业级实现：规范化心跳机制、写入超时控制、资源清理
func writePump(client *WSClient) {
	// 使用 defer 确保协程退出时彻底清理资源
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[WS] writePump panic 已恢复 uid=%d: %v", client.UserID, r)
		}
		// 关闭连接以触发 readPump 退出
		client.Conn.Close()
	}()

	// 创建心跳定时器
	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-client.Done:
			// 收到关闭信号：礼貌地发送 Close 帧后退出
			client.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			client.Conn.WriteMessage(websocket.CloseMessage, []byte{})
			return

		case message := <-client.Send:
			// 每次写入都设置超时，防止阻塞
			client.Conn.SetWriteDeadline(time.Now().Add(writeWait))

			// 写入业务消息
			w, err := client.Conn.NextWriter(websocket.TextMessage)
			if err != nil {
				return
			}
			w.Write(message)

			// 批量发送队列中的待发送消息（优化 I/O）
			n := len(client.Send)
			for i := 0; i < n; i++ {
				w.Write([]byte{'\n'})
				w.Write(<-client.Send)
			}

			if err := w.Close(); err != nil {
				return
			}

		case <-ticker.C:
			// 定时发送 Ping 帧，保持连接活跃
			client.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := client.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				// Ping 失败说明连接已断开，立即退出
				return
			}
		}
	}
}

// truncatePreview 截断预览文本（安全版本，使用 gjson）
func truncatePreview(content string, msgType int) string {
	// 空内容直接返回
	if content == "" {
		return ""
	}

	// 文本类型(1)可能是 JSON 格式，需要安全提取
	if msgType == 1 && strings.HasPrefix(content, "{") {
		// 使用 gjson 安全提取 text 字段，避免切片越界
		text := gjson.Get(content, "text").String()
		if text != "" {
			// 对提取的文本进行长度截断
			if len(text) > 500 {
				return text[:500]
			}
			return text
		}
		// 如果没有 text 字段或为空，返回原始内容（已截断）
		if len(content) > 500 {
			return content[:500]
		}
		return content
	}
	// 图片消息预览
	if msgType == 2 {
		return "[图片]"
	}
	// 文件消息预览
	if msgType == 3 {
		return "[文件]"
	}
	// 语音消息预览
	if msgType == 4 {
		return "[语音]"
	}
	// 其他直接截断
	if len(content) > 500 {
		content = content[:500]
	}
	return content
}

// ================================
// 聊天图片上传接口
// ================================

// uploadChatImageHandler 聊天图片上传接口（并发优化版）
// 支持多图片上传，单次最多5张，每张最大5MB
// 【优化】使用 sync.WaitGroup 将串行处理（ProcessImage + 落盘）改为并发执行
func uploadChatImageHandler(w http.ResponseWriter, r *http.Request) {
	if rejectMultipartWhenS3Enabled(w) {
		return
	}
	uid := mustGetUID(r)

	// 请求体大小限制（5张 * 5MB + 其他开销）
	r.Body = http.MaxBytesReader(w, r.Body, 30<<20)
	if err := r.ParseMultipartForm(30 << 20); err != nil {
		sendError(w, "文件大小超出限制或请求格式错误", 400)
		return
	}

	form := r.MultipartForm
	if form == nil || form.File == nil {
		sendError(w, "未找到上传文件", 400)
		return
	}

	fileHeaders := form.File["files"]
	if len(fileHeaders) == 0 {
		fileHeaders = form.File["file"]
	}
	if len(fileHeaders) == 0 {
		sendError(w, "未找到上传文件", 400)
		return
	}

	// 限制最多5张
	if len(fileHeaders) > maxChatImages {
		sendError(w, fmt.Sprintf("单次最多上传%d张图片", maxChatImages), 400)
		return
	}

	// 每用户图片配额（分钟 + 日）。置于张数校验之后，按实际张数计费；
	// 在 ProcessImage 解码之前拦截，避免限流用户仍能消耗 CPU 与磁盘。
	if allowed, msg := allowChatImageUpload(uid, len(fileHeaders)); !allowed {
		sendError(w, msg, 429)
		return
	}

	// 确保上传目录存在。启用存储桶后不再需要本机目录。
	uploadDir := chatImageUploadDir
	if !storageEnabled() {
		if err := os.MkdirAll(uploadDir, 0755); err != nil {
			sendError(w, "创建上传目录失败", 500)
			return
		}
	}

	// 构建任务列表（先打开文件）
	tasks := make([]*imageUploadTask, len(fileHeaders))
	for i, header := range fileHeaders {
		// 文件大小预校验（每张最大 5MB）
		if header.Size > chatImageMaxSize {
			tasks[i] = &imageUploadTask{
				Index:    i,
				Header:   header,
				OK:       false,
				ErrMsg:   "图片大小超出5MB限制",
				Filename: header.Filename,
			}
			continue
		}

		file, err := header.Open()
		if err != nil {
			tasks[i] = &imageUploadTask{
				Index:    i,
				Header:   header,
				OK:       false,
				ErrMsg:   "无法读取文件",
				Filename: header.Filename,
			}
			continue
		}
		tasks[i] = &imageUploadTask{
			Index:    i,
			Header:   header,
			File:     file,
			OK:       false,
			Filename: header.Filename,
		}
	}

	// 使用 WaitGroup 并发处理（最多同时处理 5 张图片）
	var wg sync.WaitGroup
	for _, task := range tasks {
		if task.File == nil {
			// 文件已校验失败，无需处理
			continue
		}
		wg.Add(1)
		go func(t *imageUploadTask) {
			defer wg.Done()
			processImageTask(t, uid, uploadDir)
		}(task)
	}
	wg.Wait()

	// 收集结果
	type resultItem struct {
		Index    int    `json:"index"`
		URL      string `json:"url"`
		Filename string `json:"filename"`
		OK       bool   `json:"ok"`
		Err      string `json:"err,omitempty"`
	}

	results := make([]resultItem, 0, len(tasks))
	for _, task := range tasks {
		results = append(results, resultItem{
			Index:    task.Index,
			URL:      task.URL,
			Filename: task.Filename,
			OK:       task.OK,
			Err:      task.ErrMsg,
		})
	}

	// 统计成功数量
	successCount := 0
	for _, r := range results {
		if r.OK {
			successCount++
		}
	}

	sendSuccess(w, map[string]interface{}{
		"total":    len(fileHeaders),
		"uploaded": successCount,
		"results":  results,
	}, fmt.Sprintf("处理完成，成功 %d 个", successCount))
}
