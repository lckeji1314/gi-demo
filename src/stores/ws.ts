import type { ChatFileMeta, ChatMessage, ChatSession } from '@/apis/chat/type'
import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { useUserStore } from '@/stores/useUserStore'
import { getToken } from '@/utils/auth'
import {
  clearAllChatCache,
  getCachedMessages,
  getCachedSessions,
  saveMessagesToCache,
  saveSessionsToCache
} from '@/utils/chatCache'
import { executeTokenRefresh } from '@/utils/http'

export const WS_MESSAGE_TYPE = {
  GET_SESSIONS: 'get_sessions',
  GET_MESSAGES: 'get_messages',
  SEND_MESSAGE: 'send_message',
  MARK_READ: 'mark_read',
  SESSIONS: 'sessions',
  MESSAGES: 'messages',
  MESSAGE_SENT: 'message_sent',
  MARKED_READ: 'marked_read',
  ERROR: 'error',
  NEW_MESSAGE: 'new_message',
  READ_SYNC: 'read_sync'
} as const

type WSMessageType = typeof WS_MESSAGE_TYPE[keyof typeof WS_MESSAGE_TYPE]

interface PendingRequest {
  resolve: (data: any) => void
  reject: (error: any) => void
  reqType: string
  resType: string
}

const _REQUEST_TO_RESPONSE: Record<string, string> = {
  get_sessions: 'sessions',
  get_messages: 'messages',
  send_message: 'message_sent',
  mark_read: 'marked_read'
}

export const useWsStore = defineStore('ws', () => {
  const socket = ref<WebSocket | null>(null)
  const isConnected = ref(false)
  const lastMessage = ref<any>(null)
  const reconnectAttempts = ref(0)

  // 握手期鉴权失败只试一次静默刷新的守卫，见 onclose 中的说明。onopen 成功后复位。
  let authRetryUsed = false

  // 🌟 新增：连接彻底死亡标记，重连失败后 UI 可读取此状态
  const isDead = ref(false)

  // 防止 WS 疯狂触发 Token 刷新的状态锁（与 HTTP 拦截器共用同一把全局锁 executeTokenRefresh）
  const isRefreshing = ref(false)

  const pendingRequests = new Map<string, PendingRequest>()
  let reqSeq = 0 // 🌟 请求序列号，用于生成唯一 req_id

  // 状态数据
  const chatSessions = ref<ChatSession[]>([])
  const chatHistory = ref<Record<number, ChatMessage[]>>({})
  const loadingMap = ref<Record<number, boolean>>({})

  // 🌟 当前打开的会话 target_uid（由 ChatDrawer 同步）。
  // store 据此在"对方消息到达且正开着该会话"时自动已读，并在 resync 时补拉该会话最新消息。
  const activeTargetUid = ref(0)
  const setActiveTarget = (uid: number) => {
    activeTargetUid.value = uid
  }

  const totalUnread = computed(() =>
    chatSessions.value.reduce((sum, s) => sum + (Number(s.unread_count) || 0), 0)
  )

  const dbWriteTimers = new Map<string, ReturnType<typeof setTimeout>>()
  const currentUID = () => Number(useUserStore().uid) || 0

  const scheduleDbWrite = (targetUid: number, messages: ChatMessage[]) => {
    const ownerUid = currentUID()
    if (ownerUid <= 0) return
    const timerKey = `${ownerUid}:${targetUid}`
    const existing = dbWriteTimers.get(timerKey)
    if (existing) clearTimeout(existing)
    dbWriteTimers.set(timerKey, setTimeout(() => {
      saveMessagesToCache(ownerUid, targetUid, messages)
      dbWriteTimers.delete(timerKey)
    }, 500))
  }

  // 会话列表写盘也做 500ms 尾防抖（此前每条消息都全量结构化克隆写 IndexedDB，无合并）
  let sessionWriteTimer: ReturnType<typeof setTimeout> | null = null
  const scheduleSessionWrite = () => {
    if (sessionWriteTimer) clearTimeout(sessionWriteTimer)
    sessionWriteTimer = setTimeout(() => {
      saveSessionsToCache(currentUID(), chatSessions.value)
      sessionWriteTimer = null
    }, 500)
  }

  // 内存/持久化保留的单会话消息上限：更早的历史随时可用游标向上翻页重新拉取，
  // 无需常驻内存，也避免长会话下 flattedMessages 重算与全量写盘的 O(n) 成本无上限增长。
  //
  // 截断保留的是【最新】的 N 条（slice(-N)），因为没有向下翻页，丢弃最新消息会造成新问题。
  // 代价是向上翻页一旦累积到上限，新拉回的更早消息会立刻被从头部截掉 —— 由
  // loadOlderMessages 的撞顶探测负责识别并停止翻页，见那里的注释。
  // 上限从 300 提到 1000 只是让撞顶变得罕见，正确性由撞顶探测保证。
  const MAX_HISTORY_KEEP = 1000
  const isPendingLocal = (m: ChatMessage): boolean =>
    !!(m.msg_id?.startsWith('temp_') || m.status === 'uploading' || m.status === 'failed')

  // 统一的历史合并：服务器消息为权威，但绝不丢弃本地未确认的乐观/失败消息（temp_/uploading/failed）。
  // 按 msg_id 去重（服务器版本覆盖同 id 的本地版本），按 created_at 升序稳定排序后截断到上限。
  const mergeHistory = (targetUid: number, incoming: ChatMessage[]) => {
    const local = chatHistory.value[targetUid] || []
    const byId = new Map<string, ChatMessage>()
    for (const m of local) {
      if (m.msg_id) byId.set(m.msg_id, m)
    }
    // 服务器消息覆盖本地同 id（拿到权威 created_at/id/content）
    for (const m of incoming) {
      if (m.msg_id) byId.set(m.msg_id, m)
    }
    const merged = Array.from(byId.values())
    // 升序稳定排序：优先 created_at，其次自增 id（乐观消息 id=0 靠 created_at 定位在最后）
    merged.sort((a, b) => (a.created_at - b.created_at) || (Number(a.id || 0) - Number(b.id || 0)))
    const capped = merged.length > MAX_HISTORY_KEEP ? merged.slice(-MAX_HISTORY_KEEP) : merged
    chatHistory.value[targetUid] = capped
    scheduleDbWrite(targetUid, capped)
    return capped
  }

  const buildPreview = (msg: ChatMessage): string => {
    if (msg.type === 2) return msg.images?.length ? `[图片×${msg.images.length}]` : '[图片]'
    if (msg.type === 3) return msg.files?.length ? `[文件×${msg.files.length}]` : '[文件]'
    try {
      const data = JSON.parse(msg.content)
      return data?.text || data?.url || data?.image || msg.content
    } catch {
      return msg.content
    }
  }

  const updateSessionStatus = (msg: ChatMessage, targetUid: number, isReceive: boolean) => {
    const session = chatSessions.value.find((s) => s.target_uid === targetUid)
    if (!session) return

    session.last_msg_content = buildPreview(msg)
    session.last_msg_time = msg.created_at
    if (isReceive && msg.sender_uid !== useUserStore().uid) {
      session.unread_count = (session.unread_count || 0) + 1
    }

    const idx = chatSessions.value.indexOf(session)
    if (idx > 0) {
      chatSessions.value.splice(idx, 1)
      chatSessions.value.unshift(session)
    }
    scheduleSessionWrite()
  }

  const isLoadingMessages = (targetUid: number): boolean => !!loadingMap.value[targetUid]

  const receiveMessage = (msg: ChatMessage) => {
    const myUid = useUserStore().uid
    if (!myUid) return

    const targetUid = msg.sender_uid === myUid ? msg.receiver_uid : msg.sender_uid
    chatHistory.value[targetUid] ??= []

    if (!chatHistory.value[targetUid].some((m) => m.msg_id === msg.msg_id)) {
      chatHistory.value[targetUid].push(msg)
      scheduleDbWrite(targetUid, chatHistory.value[targetUid])
    }
    updateSessionStatus(msg, targetUid, true)

    // 🌟 单一数据源：对方发来的消息若正是当前打开的会话，由 store 直接自动已读，
    // 不再依赖 ChatDrawer 的 watch（避免双监听靠执行顺序保证正确性的脆弱性）。
    if (msg.sender_uid !== myUid && activeTargetUid.value === msg.sender_uid) {
      // eslint-disable-next-line ts/no-use-before-define
      clearUnread(msg.sender_uid)
      // eslint-disable-next-line ts/no-use-before-define
      markRead(msg.sender_uid).catch(() => {})
    }
  }

  const confirmMessage = (msg: ChatMessage) => {
    const targetUid = msg.receiver_uid
    chatHistory.value[targetUid] ??= []

    const idx = chatHistory.value[targetUid].findIndex((m) => m.msg_id === msg.msg_id)
    if (idx !== -1) chatHistory.value[targetUid].splice(idx, 1, msg)
    else chatHistory.value[targetUid].push(msg)

    scheduleDbWrite(targetUid, chatHistory.value[targetUid])
    updateSessionStatus(msg, targetUid, false)
  }

  const removeTempMessage = (targetUid: number, tempId: string) => {
    const list = chatHistory.value[targetUid]
    if (!list) return
    const idx = list.findIndex((m) => m.msg_id === tempId)
    if (idx !== -1) {
      list.splice(idx, 1)
      scheduleDbWrite(targetUid, list)
    }
  }

  const clearUnread = (targetUid: number) => {
    const session = chatSessions.value.find((s) => s.target_uid === targetUid)
    if (session) {
      session.unread_count = 0
      scheduleSessionWrite()
    }
  }

  const disconnect = () => {
    socket.value?.close()
    isConnected.value = false
  }

  // 🌟 立即保活：连接已断/假死则马上重连，不等 onclose 的 3s 退避或心跳 5s 超时。
  // 用于标签页重聚焦、网络恢复等"需要立刻恢复"的场景。connect() 自身幂等。
  const ensureAlive = () => {
    const state = socket.value?.readyState
    if (state === WebSocket.OPEN || state === WebSocket.CONNECTING) return
    reconnectAttempts.value = 0 // 重置退避计数，给一次干净的重连机会
    isDead.value = false
    // eslint-disable-next-line ts/no-use-before-define
    connect()
  }

  // 🌟 重新同步：标签页回前台 / 网络恢复时调用。保活 + 补拉会话列表 + 补拉当前会话最新消息。
  // 1.5s 防抖，避免用户快速切换标签页触发请求风暴。
  let resyncTimer: ReturnType<typeof setTimeout> | null = null
  const resync = () => {
    if (resyncTimer) return // 短窗口内合并多次触发
    resyncTimer = setTimeout(() => {
      resyncTimer = null
    }, 1500)

    ensureAlive()
    // eslint-disable-next-line ts/no-use-before-define
    getSessions().catch(() => {})
    if (activeTargetUid.value) {
      // 拉最新一页并按 msg_id 合并（保留乐观/失败消息），漏消息 > 一页时内部自动向前补拉补洞
      // eslint-disable-next-line ts/no-use-before-define
      getMessages(activeTargetUid.value).catch(() => {})
    }
  }

  // 统一的 WS Token 刷新处理机制：无论是 onmessage 收到 401 消息还是 onclose 收到特殊断连码，都会走到这里
  const handleAuthError = async () => {
    // 已在刷新中，不重复触发
    if (isRefreshing.value) return

    isRefreshing.value = true
    disconnect() // 立即断开废弃连接

    try {
      // 核心：调用 axios 封装里的全局锁，乖乖排队！即便 HTTP 侧也在刷新，这里只会发一次请求
      await executeTokenRefresh()
      // 必须在此显式重连：executeTokenRefresh 内部的重连有 `isConnected || socket` 前置条件，
      // 而从 onclose 进入本函数时 socket 已被置为 null、isConnected 已为 false，
      // 那个条件恒不成立 —— 只刷新 Token 却不重连，聊天会一直保持断开。
      // connect() 自身幂等（OPEN/CONNECTING 时直接返回），重复调用无副作用。
      isRefreshing.value = false // 先复位，否则 connect→onclose 的 isRefreshing 短路会吞掉重连退避
      reconnectAttempts.value = 0
      // eslint-disable-next-line ts/no-use-before-define
      connect()
    } catch {
      // 刷新失败：executeTokenRefresh 已清 Token 并跳转登录页，此处不再重连
    } finally {
      isRefreshing.value = false
    }
  }

  const request = async <T = any>(type: WSMessageType, data?: any): Promise<T> => {
    if (!socket.value || socket.value.readyState === WebSocket.CLOSED || socket.value.readyState === WebSocket.CLOSING) {
      // eslint-disable-next-line ts/no-use-before-define
      connect()
    }

    if (socket.value?.readyState !== WebSocket.OPEN) {
      await new Promise<void>((resolve, reject) => {
        let attempts = 0
        const checkTimer = setInterval(() => {
          const state = socket.value?.readyState
          if (state === WebSocket.OPEN) {
            clearInterval(checkTimer)
            resolve()
          } else if (state === WebSocket.CLOSED || state === WebSocket.CLOSING) {
            // 🌟 核心修复2：如果发现 Socket 已死，立马熔断，坚决生死不等 5 秒
            clearInterval(checkTimer)
            reject(new Error('WebSocket 连接已断开'))
          } else if (attempts >= 50) {
            clearInterval(checkTimer)
            reject(new Error('WebSocket 连接超时，请检查网络'))
          }
          attempts++
        }, 100)
      })
    }

    return new Promise((resolve, reject) => {
      if (socket.value?.readyState !== WebSocket.OPEN) return reject(new Error('未连接'))

      // 🌟 致命修复1：用唯一 req_id 作为 key，彻底解决并发请求互相覆盖的问题
      const reqId = `req_${++reqSeq}_${Date.now()}`
      pendingRequests.set(reqId, { resolve, reject, reqType: type, resType: type })

      socket.value.send(JSON.stringify({ type, data, req_id: reqId }))

      setTimeout(() => {
        if (pendingRequests.has(reqId)) {
          pendingRequests.delete(reqId)
          reject(new Error('请求服务器超时'))
        }
      }, 30000)
    })
  }

  // ================= 核心业务方法 (增加柔性降级 try/catch) =================
  const getSessions = async () => {
    const cached = await getCachedSessions(currentUID())
    if (cached.length) chatSessions.value = cached

    try {
      const data = await request<{ sessions: ChatSession[] }>(WS_MESSAGE_TYPE.GET_SESSIONS)
      if (data?.sessions.length) {
        const localMap = new Map(chatSessions.value.map((s) => [s.target_uid, s]))
        // 服务器为会话成员的权威来源；逐会话对账，避免陈旧快照覆盖本地更新的未读/预览。
        const reconciled = data.sessions.map((srv) => {
          const local = localMap.get(srv.target_uid)
          if (!local) return srv
          // 本地实时 WS 推送可能已领先于服务器（异步落库 + 30s 缓存窗口）：
          // 未读取两者较大值，预览/时间取较新者，避免闪回。
          const localNewer = (local.last_msg_time || 0) > (srv.last_msg_time || 0)
          return {
            ...srv,
            unread_count: Math.max(Number(srv.unread_count) || 0, Number(local.unread_count) || 0),
            last_msg_time: localNewer ? local.last_msg_time : srv.last_msg_time,
            last_msg_content: localNewer ? local.last_msg_content : srv.last_msg_content
          }
        })
        // 服务器未返回但本地仍有未确认乐观消息的会话，保留（否则发到一半切后台会话会消失）
        const serverIds = new Set(data.sessions.map((s) => s.target_uid))
        const keepLocalOnly = chatSessions.value.filter(
          (s) => !serverIds.has(s.target_uid) && (chatHistory.value[s.target_uid] || []).some(isPendingLocal)
        )
        chatSessions.value = [...reconciled, ...keepLocalOnly].sort(
          (a, b) => (Number(b.last_msg_time) || 0) - (Number(a.last_msg_time) || 0)
        )
        scheduleSessionWrite()
      }
    } catch {
      // ignore
    }

    return chatSessions.value
  }

  // 返回 WebSocket 连接地址。
  // 开发环境优先使用同源 /ws，让 Vite 的 ws 代理转发到宝塔后端；
  // 这样浏览器 Origin 保持 localhost:5173，不会被远程后端的 CSWSH 来源校验拒绝。
  // 生产环境同样使用同源地址；只有显式配置完整 VITE_WS_URL 时才直连指定主机。
  const resolveWsURL = (): string => {
    const configured = String(import.meta.env.VITE_WS_URL || '').trim()
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    if (!configured || configured.startsWith('/')) {
      const path = configured || '/ws'
      return `${protocol}//${window.location.host}${path}`
    }
    try {
      const parsed = new URL(configured)
      const wsProtocol = parsed.protocol === 'https:' ? 'wss:' : parsed.protocol === 'wss:' ? 'wss:' : 'ws:'
      return `${wsProtocol}//${parsed.host}${parsed.pathname || '/ws'}${parsed.search || ''}`
    } catch {
      return `${protocol}//${window.location.host}/ws`
    }
  }

  // 探测 /ws 的真实鉴权状态：不带 Upgrade 头的普通 GET 会经过 wsHandler 同一套
  // refresh_token 校验 —— 鉴权失败返回 401，鉴权通过则由 upgrader 因缺少 Upgrade 头返回 400。
  //
  // 为什么需要探测：wsHandler 在 upgrade 之前校验并返回 HTTP 401，浏览器侧只能看到
  // close code 1006，与断网完全无法区分。而 executeTokenRefresh 失败会 resetToken +
  // 跳登录页，所以"握手失败就刷新"会让一次网络抖动直接把用户踢下线。
  // 只有确认 401 才刷新，其余情况按网络故障退避重连。
  const probeWsAuthExpired = async (): Promise<boolean> => {
    try {
      const wsURL = resolveWsURL()
      const httpURL = wsURL.replace(/^wss:/, 'https:').replace(/^ws:/, 'http:')
      const res = await fetch(httpURL, {
        method: 'GET',
        credentials: 'include',
        cache: 'no-store'
      })
      return res.status === 401
    } catch {
      return false // 请求本身发不出去 = 网络问题，不是鉴权问题
    }
  }

  const connect = () => {
    const state = socket.value?.readyState
    // 🌟 核心修复1：如果正在连接中(CONNECTING)，绝对不执行后续关闭逻辑，避免打断并发请求
    if (isConnected.value || state === WebSocket.OPEN || state === WebSocket.CONNECTING) return

    if (!getToken()) return

    socket.value?.close()
    // thisSocket 固定指向本次 connect() 创建的实例，所有回调据此校验身份。
    // 旧连接的 close 事件可能在新连接建立【之后】才被投递（典型触发：onmessage 收到 401
    // → handleAuthError → disconnect() 关闭旧连接，而 executeTokenRefresh 若返回的是
    // 已完成的 Promise，其后续会在微任务里先跑完并建好新连接，旧 close 才作为宏任务到达）。
    // 此时旧回调若无条件执行 socket.value = null，会把刚建好的新连接引用清空，
    // 且因自身 opened 为 false 而再次触发探测与刷新。
    const thisSocket = new WebSocket(resolveWsURL())
    socket.value = thisSocket

    // 本次连接是否成功建立过。用于区分"握手就被拒"（可能是会话过期）与
    // "连上后掉线"（网络/服务端重启）。每次 connect() 独立，因此连接期间
    // refresh_token 过期后的下一次重连仍能被正确识别为握手期鉴权失败。
    let opened = false

    thisSocket.onopen = () => {
      if (socket.value !== thisSocket) return // 已被更新的连接取代，本回调作废
      opened = true
      authRetryUsed = false // 成功建连，允许下次鉴权失败时再试一次刷新
      isConnected.value = true
      isDead.value = false // 重连成功，清除死亡标记
      if (reconnectAttempts.value > 0 || chatSessions.value.length > 0) getSessions()
      reconnectAttempts.value = 0
    }

    thisSocket.onmessage = (e) => {
      if (socket.value !== thisSocket) return // 陈旧连接的残留消息，丢弃
      try {
        const rawMessages = e.data.split('\n')
        for (const rawMsg of rawMessages) {
          if (!rawMsg.trim()) continue
          const data = JSON.parse(rawMsg)
          lastMessage.value = data

          if (data.type === WS_MESSAGE_TYPE.ERROR) {
            const error = new Error(data.msg || '请求失败')
            if (data.req_id && pendingRequests.has(data.req_id)) {
              pendingRequests.get(data.req_id)!.reject(error)
              pendingRequests.delete(data.req_id)
            } else {
              pendingRequests.forEach((pending) => pending.reject(error))
              pendingRequests.clear()
            }
            // 目前 sendWSError 恒发 code=400，此分支实际不可达；保留作为服务端未来
            // 显式下发 401 时的正确入口。已移除原先的 msg.includes('token') 模糊匹配：
            // 服务端错误文案均为中文，该判断永不命中，却可能被无关文案误触发登出。
            if (data.code === 401) {
              handleAuthError()
              return
            }
            continue
          }

          if (data.req_id && pendingRequests.has(data.req_id)) {
            pendingRequests.get(data.req_id)!.resolve(data.data)
            pendingRequests.delete(data.req_id)
            continue
          }
          if (data.type === WS_MESSAGE_TYPE.NEW_MESSAGE) {
            receiveMessage(data.data)
          } else if (data.type === WS_MESSAGE_TYPE.READ_SYNC) {
            // 多端已读同步：清空本设备与 target_uid 的未读，不发请求（仅本地状态）
            const t = data?.data?.target_uid
            if (t) clearUnread(Number(t))
          }
        }
      } catch { /* ignore */ }
    }

    // 🌟 致命修复3：5 次重连全部失败后，标记为彻底死亡并通知用户
    const scheduleReconnect = () => {
      if (reconnectAttempts.value < 5) {
        reconnectAttempts.value++
        setTimeout(() => getToken() && connect(), 3000)
      } else {
        isDead.value = true
        console.error('[WS] 聊天服务器连接断开，请检查网络后刷新页面重试')
        // 延迟导入避免循环依赖
        import('@arco-design/web-vue').then(({ Message }) => {
          Message.error('聊天服务器连接断开，请检查网络后刷新页面重试')
        })
      }
    }

    thisSocket.onclose = () => {
      // 身份校验：若 socket.value 已指向更新的连接，本回调属于被取代的旧连接，
      // 必须直接返回 —— 否则会把新连接的引用置 null 并停掉它的心跳。
      if (socket.value !== thisSocket) return
      isConnected.value = false
      socket.value = null
      pendingRequests.forEach((r) => r.reject(new Error('连接关闭')))
      pendingRequests.clear()

      // 必须最先判断：handleAuthError 内部会 disconnect()，从而重入本回调
      if (isRefreshing.value) return

      // 从未成功建连 = 握手阶段就被拒，可能是 refresh_token 过期（服务端在 upgrade
      // 之前返回 HTTP 401，浏览器只给得到 1006，与断网不可区分）。
      // 先探测确认确实是 401 再刷新：executeTokenRefresh 失败会清 token 跳登录页，
      // 把一次网络抖动误判成会话过期会直接把用户踢下线。
      // authRetryUsed 只在真正发起刷新时置位，网络故障不消耗这次机会。
      if (!opened && !authRetryUsed && getToken()) {
        probeWsAuthExpired().then((expired) => {
          if (!expired) {
            scheduleReconnect()
            return
          }
          authRetryUsed = true
          handleAuthError() // 走全局锁刷新，成功后自动重连
        })
        return
      }

      scheduleReconnect()
    }
  }

  const PAGE_SIZE = 50

  // 非乐观（真实、已落库）消息中最旧/最新的一条，用于派生游标。乐观消息 id=0 不参与游标。
  const realMessages = (targetUid: number) =>
    (chatHistory.value[targetUid] || []).filter((m) => !isPendingLocal(m) && m.msg_id)

  // 向上翻历史一页：复合游标 (created_at, id) 严格早于当前最旧真实消息，杜绝同毫秒边界丢消息。
  // 返回本页服务器条数，UI 据此判断是否还有更多（少于 pageSize 即到顶）。
  const loadOlderMessages = async (targetUid: number, pageSize = 20): Promise<number> => {
    const reals = realMessages(targetUid)
    const oldest = reals[0]
    if (!oldest) return 0
    try {
      const res = await request<{ messages: ChatMessage[] }>(WS_MESSAGE_TYPE.GET_MESSAGES, {
        target_uid: targetUid,
        pageSize,
        cursor: oldest.created_at,
        cursor_id: oldest.id || 0
      })
      const older = res?.messages || []
      if (!older.length) return 0
      mergeHistory(targetUid, older)

      // 撞顶探测：mergeHistory 截断保留的是最新 MAX_HISTORY_KEEP 条，累积到上限后
      // 本次拉回的更早消息会立刻被从头部丢掉，最旧真实消息不会前移。
      // 若不识别这种情况，调用方看到 fetched>0 会继续翻页 —— 反复请求同一页、
      // 界面转圈但内容不动（死循环），后端也被重复打。返回 0 让调用方按"已到顶"处理。
      // 比较用 (created_at, id) 复合序，与游标语义一致，避免同毫秒消息误判为无进展。
      const newOldest = realMessages(targetUid)[0]
      const advanced = !!newOldest && (
        newOldest.created_at < oldest.created_at
        || (newOldest.created_at === oldest.created_at
          && Number(newOldest.id || 0) < Number(oldest.id || 0))
      )
      return advanced ? older.length : 0
    } catch {
      return 0
    }
  }

  // 向前补拉：从指定锚点(anchorTime/anchorId)按 after 游标正序循环拉取，直到不足一页。
  // 锚点必须是"合并服务器最新页之前"的本地最新真实消息，否则会跳过中间空洞。
  // 每页返回按 created_at ASC 排序，推进锚点到本页最后一条继续，dedupe 由 mergeHistory 保证。
  const backfillNewer = async (targetUid: number, anchorTime: number, anchorId: number) => {
    let guard = 0
    let after = anchorTime
    let afterId = anchorId
    while (guard++ < 40) {
      let page: ChatMessage[] = []
      try {
        const res = await request<{ messages: ChatMessage[] }>(WS_MESSAGE_TYPE.GET_MESSAGES, {
          target_uid: targetUid,
          pageSize: PAGE_SIZE,
          after,
          after_id: afterId
        })
        page = res?.messages || []
      } catch {
        return
      }
      if (!page.length) return
      mergeHistory(targetUid, page)
      if (page.length < PAGE_SIZE) return // 不足一页，已补齐到最新
      const last = page[page.length - 1] // ASC，最后一条最新，作为下一页锚点
      after = last.created_at
      afterId = last.id || 0
    }
  }

  // 首次打开会话 / resync：先回填本地缓存秒开，再拉服务器最新一页并按 msg_id 合并（保留乐观/失败消息），
  // 若服务器最新一页是满页且比本地最新还新，说明离线期间漏了 >pageSize 条，触发向前补拉补齐空洞。
  // 返回服务器最新一页条数，供 UI 判断"是否还有更早历史"。
  const getMessages = async (targetUid: number): Promise<number> => {
    loadingMap.value[targetUid] = true
    try {
      if (!(chatHistory.value[targetUid]?.length)) {
        const dbCached = await getCachedMessages(currentUID(), targetUid)
        if (dbCached.length) chatHistory.value[targetUid] = dbCached
      }

      let serverCount = 0
      try {
        const res = await request<{ messages: ChatMessage[] }>(WS_MESSAGE_TYPE.GET_MESSAGES, {
          target_uid: targetUid,
          pageSize: PAGE_SIZE
        })
        const serverMsgs = res?.messages || []
        serverCount = serverMsgs.length
        // 合并前记录本地最新真实消息，作为补洞锚点（合并后再取会指向服务器页尾，跳过空洞）
        const localNewestBefore = realMessages(targetUid).slice(-1)[0]
        if (serverMsgs.length) mergeHistory(targetUid, serverMsgs)

        // 空洞探测：服务器满页 且 本地此前最新消息比服务器本页最旧的还旧 → 中间有缺口，从锚点向前补拉
        const oldestServer = serverMsgs[0]
        if (serverMsgs.length >= PAGE_SIZE && localNewestBefore && oldestServer
          && localNewestBefore.created_at < oldestServer.created_at) {
          await backfillNewer(targetUid, localNewestBefore.created_at, localNewestBefore.id || 0)
        }
      } catch { /* 网络失败保留本地缓存，降级可用 */ }

      return serverCount
    } finally {
      loadingMap.value[targetUid] = false
    }
  }

  const sendMessage = (
    receiverUid: number,
    type: number,
    content: string,
    images?: string[],
    files?: ChatFileMeta[]
  ) => request(WS_MESSAGE_TYPE.SEND_MESSAGE, {
    receiver_uid: receiverUid,
    type,
    content,
    images: images || [],
    files: files || []
  })

  const markRead = (targetUid: number) => request(WS_MESSAGE_TYPE.MARK_READ, { target_uid: targetUid })

  const clearChatCache = async () => {
    dbWriteTimers.forEach(clearTimeout)
    dbWriteTimers.clear()
    if (sessionWriteTimer) {
      clearTimeout(sessionWriteTimer)
      sessionWriteTimer = null
    }
    chatSessions.value = []
    chatHistory.value = {}
    loadingMap.value = {}
    await clearAllChatCache()
  }

  // 🌟 致命修复3（续）：提供手动重连方法，UI 横幅可调用
  const retry = () => {
    isDead.value = false
    reconnectAttempts.value = 0
    connect()
  }

  return {
    socket,
    isConnected,
    isRefreshing,
    isDead,
    lastMessage,
    WS_MESSAGE_TYPE,
    chatSessions,
    chatHistory,
    totalUnread,
    connect,
    disconnect,
    ensureAlive,
    resync,
    request,
    sendMessage,
    markRead,
    retry,
    getSessions,
    getMessages,
    loadOlderMessages,
    isLoadingMessages,
    activeTargetUid,
    setActiveTarget,
    receiveMessage,
    confirmMessage,
    removeTempMessage,
    clearUnread,
    clearChatCache,
    getCachedSessions: () => chatSessions.value,
    getCachedMessages: (uid: number) => chatHistory.value[uid] || []
  }
})
