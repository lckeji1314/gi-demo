<template>
  <div class="chat-layout">
    <div v-show="!isMobile || !currentTargetUid" class="chat-sidebar" :class="{ 'chat-sidebar--mobile': isMobile }">
      <div class="chat-sidebar__header">
        <div class="header-title-area">
          <span class="app-title">消息中心</span>
          <a-tag v-if="wsStore.totalUnread > 0" color="red" size="small" circle class="unread-tag">
            {{ wsStore.totalUnread > 99 ? '99+' : wsStore.totalUnread }}
          </a-tag>
        </div>
        <a-button v-if="isMobile" type="text" size="mini" class="close-btn" aria-label="关闭聊天" @click="handleCloseDrawer">
          <template #icon><icon-close /></template>
        </a-button>
      </div>

      <div class="chat-sidebar__search">
        <a-input v-model="sessionKeyword" allow-clear placeholder="搜索用户姓名">
          <template #prefix><icon-search /></template>
        </a-input>
      </div>

      <div class="chat-sidebar__list-wrapper">
        <a-list class="chat-sidebar__list" :virtual-list-props="sessionListProps" :data="filteredChatSessions" :loading="loading" :hoverable="true">
          <template #item="{ item: session }">
            <div class="session-item-wrapper">
              <div class="session-item" :class="{ 'session-item--active': currentTargetUid === session.target_uid }" @click="handleSelectSession(session)">
                <div class="session-avatar">
                  <a-avatar :size="40" shape="square">
                    <img v-if="session.target_avatar" :src="thumbUrl(session.target_avatar, 128)" :alt="session.target_name" />
                    <icon-wechat v-else />
                  </a-avatar>
                  <div v-if="session.unread_count > 0" class="badge-dot">{{ session.unread_count }}</div>
                </div>
                <div class="session-info">
                  <div class="session-top">
                    <span class="session-name">
                      {{ session.target_name }}
                      <a-tag v-if="session.target_role === 'system_admin'" color="red" size="small" class="role-tag">系统管理员</a-tag>
                      <a-tag v-else-if="session.target_role === 'superior'" color="blue" size="small" class="role-tag">上级</a-tag>
                      <a-tag v-else-if="session.target_role === 'subordinate'" color="green" size="small" class="role-tag">下级</a-tag>
                    </span>
                    <span class="session-time">{{ formatTime(session.last_msg_time) }}</span>
                  </div>
                  <div class="session-preview">{{ session.last_msg_content || '暂无消息' }}</div>
                </div>
              </div>
            </div>
          </template>
          <template #empty>
            <div class="empty-session"><a-empty :description="sessionKeyword ? '未找到用户' : '暂无会话'" /></div>
          </template>
        </a-list>
      </div>
    </div>

    <div v-show="!isMobile || currentTargetUid" class="chat-main">
      <template v-if="currentTargetUid">
        <div class="chat-main__header">
          <a-button v-if="isMobile" type="text" size="small" class="back-btn" aria-label="返回会话列表" @click="handleBackToList">
            <template #icon><icon-left /></template>
          </a-button>
          <span class="chat-title">
            {{ currentSession?.target_name || '聊天' }}
            <a-tag v-if="currentSession?.target_role === 'system_admin'" color="red" size="small" class="role-tag">系统管理员</a-tag>
            <a-tag v-else-if="currentSession?.target_role === 'superior'" color="blue" size="small" class="role-tag">上级</a-tag>
            <a-tag v-else-if="currentSession?.target_role === 'subordinate'" color="green" size="small" class="role-tag">下级</a-tag>
          </span>
          <div class="header-actions">
            <a-tooltip :content="wsStore.isConnected ? '连接正常' : '连接断开，重连中…'">
              <span class="ws-status-dot" :class="wsStore.isConnected ? 'ws-status-dot--online' : 'ws-status-dot--offline'" />
            </a-tooltip>
            <a-button type="text" size="mini" aria-label="关闭聊天" @click="handleCloseDrawer">
              <template #icon><icon-close /></template>
            </a-button>
          </div>
        </div>

        <div ref="messagesContainer" class="chat-main__messages" @scroll="handleScroll">
          <template v-if="displayMessages.length > 0">
<div v-show="loadingMoreHistory" class="history-loading-indicator">
              <icon-loading class="spin-icon" />
              <span>加载中...</span>
            </div>

            <div class="message-list-inner">
              <div v-for="msgItem in displayMessages" :key="msgItem.uniqueKey">
<div v-if="msgItem.type === 'date-divider'" class="message-date">
                  <span>{{ msgItem.date }}</span>
                </div>

                <div v-else class="message-row" :class="{ 'message-row--mine': msgItem.sender_uid === userStore.uid }">
                  <a-avatar :size="36" shape="square" class="msg-avatar">
                    <img v-if="msgItem.sender_avatar" :src="thumbUrl(msgItem.sender_avatar, 128)" alt="发送者头像" />
                    <icon-user v-else />
                  </a-avatar>

                  <div class="msg-content-wrapper">
                    <div v-if="msgItem.status === 'failed'" class="msg-bubble failed-bubble">
                      <div v-if="msgItem.msg_type === 1 || (msgItem.msg_type && !msgItem.images?.length && !msgItem.files?.length)" class="text-content" v-html="renderMessageContent(msgItem.content || '')"></div>
                      <div v-else-if="msgItem.msg_type === 3" class="file-content">
                        <div v-if="getMessageText(msgItem.content || '')" class="text-content" v-html="renderMessageContent(msgItem.content || '')"></div>
                        <div class="file-list">
                          <div v-for="(file, idx) in msgItem.files" :key="`${file.name}-${idx}`" class="file-card file-card--pending">
                            <GiSvgIcon :name="getFileIconName(file.ext)" :size="36" class="file-card__icon" aria-hidden="true" />
                            <div class="file-card__info">
                              <span class="file-card__name" :title="file.name">{{ file.name }}</span>
                              <span class="file-card__size">{{ formatFileSize(file.size) }}</span>
                            </div>
                          </div>
                        </div>
                      </div>
                      <div class="failed-indicator" @click="retrySend(msgItem)">
                        <icon-close-circle class="failed-icon" />
                        <span>发送失败，点击重试</span>
                      </div>
                    </div>

                    <div v-else class="msg-bubble" :class="{ 'is-optimistic': msgItem.status === 'uploading' }">
                      <div v-if="msgItem.msg_type === 1" class="text-content" v-html="renderMessageContent(msgItem.content || '')"></div>
                      <div v-else-if="msgItem.msg_type === 2" class="image-content">
                        <div v-if="getMessageText(msgItem.content || '') !== ''" class="text-content" v-html="renderMessageContent(msgItem.content || '')"></div>
                        <template v-if="msgItem.images && msgItem.images.length > 0">
                          <div class="image-grid" :class="{ 'image-grid--single': msgItem.images.length === 1, 'image-grid--multi': msgItem.images.length > 1 }">
                            <a-image v-for="(imgUrl, idx) in msgItem.images" :key="idx" :src="thumbUrl(getDisplayImageUrl(imgUrl), 512)" alt="聊天图片" class="chat-image-item" :preview-props="{ src: getDisplayImageUrl(imgUrl), actionsLayout: ['rotateRight', 'zoomIn', 'zoomOut'] }" @load="onImageLoad" />
                          </div>
                        </template>
                        <a-image v-else :src="thumbUrl(getDisplayImageUrl(getImageUrl(msgItem.content || '')), 512)" alt="聊天图片" class="chat-image-item" :preview-props="{ src: getDisplayImageUrl(getImageUrl(msgItem.content || '')), actionsLayout: ['rotateRight', 'zoomIn', 'zoomOut'] }" @load="onImageLoad" />
                      </div>
                      <div v-else-if="msgItem.msg_type === 3" class="file-content">
                        <div v-if="getMessageText(msgItem.content || '')" class="text-content" v-html="renderMessageContent(msgItem.content || '')"></div>
                        <div v-if="msgItem.files?.length" class="file-list">
                          <template v-for="(file, idx) in msgItem.files" :key="`${file.name}-${idx}`">
                            <!-- 保留 href 以维持链接语义与键盘可达性，但拦截点击：
                                 默认导航在文件已被清理时会把用户带到裸的 404 文本页，
                                 由 handleFileDownload 判定状态码后给出应用内提示。 -->
                            <a v-if="getSafeFileDownloadUrl(file.url)" :href="getSafeFileDownloadUrl(file.url)" :download="file.name" class="file-card" :class="{ 'file-card--loading': downloadingFiles.has(file.url) }" :aria-label="`下载文件 ${file.name}`" :aria-busy="downloadingFiles.has(file.url)" @click.prevent="handleFileDownload(file)">
                              <GiSvgIcon :name="getFileIconName(file.ext)" :size="36" class="file-card__icon" aria-hidden="true" />
                              <div class="file-card__info">
                                <span class="file-card__name" :title="file.name">{{ file.name }}</span>
                                <span class="file-card__size">{{ formatFileSize(file.size) }}</span>
                              </div>
                              <icon-loading v-if="downloadingFiles.has(file.url)" class="file-card__download" aria-hidden="true" />
                              <icon-download v-else class="file-card__download" aria-hidden="true" />
                            </a>
                            <div v-else class="file-card file-card--pending">
                              <GiSvgIcon :name="getFileIconName(file.ext)" :size="36" class="file-card__icon" aria-hidden="true" />
                              <div class="file-card__info">
                                <span class="file-card__name" :title="file.name">{{ file.name }}</span>
                                <span class="file-card__size">{{ formatFileSize(file.size) }}</span>
                              </div>
                            </div>
                          </template>
                        </div>
                        <div v-else class="text-content">文件附件不可用</div>
                      </div>
                      <div v-else class="text-content">不支持的消息类型</div>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </template>

          <div v-else-if="!isMessagesLoading && messages.length === 0" class="chat-empty-state">
            <icon-message :size="48" style="color: var(--color-text-4)" />
            <span class="empty-text">开始新的对话</span>
          </div>

          <div v-if="isMessagesLoading && messages.length === 0" class="chat-loading-state">
            <a-spin :size="32" />
          </div>
        </div>

        <div class="chat-main__input">
          <div class="input-toolbar">
            <a-popover v-model:visible="emojiPopoverVisible" trigger="click" position="tl" content-class="emoji-popover-container" :unmount-on-close="false">
              <a-tooltip content="表情">
                <a-button type="text" size="mini" class="toolbar-icon-button" aria-label="打开表情选择器">
                  <template #icon><icon-face-smile-fill /></template>
                </a-button>
              </a-tooltip>
              <template #content>
                <keep-alive><EmojiPickerLocal @select="handleSelectEmoji" /></keep-alive>
              </template>
            </a-popover>
            <a-tooltip content="上传图片">
              <a-button type="text" size="mini" class="toolbar-icon-button" aria-label="上传图片" @click="triggerImageUpload">
                <template #icon><icon-image /></template>
              </a-button>
            </a-tooltip>
            <a-tooltip content="上传文件">
              <a-button type="text" size="mini" class="toolbar-icon-button" aria-label="上传文件" @click="triggerChatFileUpload">
                <template #icon><icon-file /></template>
              </a-button>
            </a-tooltip>
            <input ref="imageInputRef" type="file" accept="image/*" multiple style="display: none" @change="handleImageSelect" />
            <input ref="chatFileInputRef" type="file" multiple style="display: none" @change="handleChatFileSelect" />

            <div v-if="pendingImages.length > 0" class="pending-images">
              <div v-for="(img, idx) in pendingImages" :key="idx" class="pending-image-item">
                <img :src="img.url" alt="待发送图片" />
                <div class="pending-image-overlay" @click.stop="removePendingImage(idx)">
                  <icon-close />
                </div>
              </div>
            </div>
            <div v-if="pendingFiles.length > 0" class="pending-files">
              <div v-for="(file, idx) in pendingFiles" :key="`${file.name}-${idx}`" class="pending-file-item">
                <GiSvgIcon :name="getFileIconName(file.ext)" :size="28" class="pending-file-icon" aria-hidden="true" />
                <div class="pending-file-info">
                  <span class="pending-file-name" :title="file.name">{{ file.name }}</span>
                  <span class="pending-file-size">{{ formatFileSize(file.size) }}</span>
                </div>
                <a-button type="text" size="mini" class="remove-pending-file" :aria-label="`移除文件 ${file.name}`" @click="removePendingFile(idx)">
                  <template #icon><icon-close /></template>
                </a-button>
              </div>
            </div>
          </div>
          <!-- max-length 与后端 chatMaxContentRunes 一致：不加限制时超长消息会走到"发送失败"，用户无从得知原因 -->
          <a-textarea ref="inputRef" v-model="inputContent" placeholder="按 Enter 发送，Ctrl + Enter 换行，可粘贴图片" :max-length="MAX_CONTENT_LENGTH" :auto-size="{ minRows: 3, maxRows: 5 }" class="custom-textarea" @keydown.enter="handleEnterKey" @paste="handlePaste" />
          <div class="input-actions">
            <span v-if="pendingImages.length > 0" class="image-count">已选 {{ pendingImages.length }}/5 张图片</span>
            <span v-else-if="pendingFiles.length > 0" class="image-count">已选 {{ pendingFiles.length }}/5 个文件</span>
            <a-button type="primary" size="small" :disabled="!canSend" @click="handleSendMessage">
              发送
            </a-button>
          </div>
        </div>
      </template>

      <template v-else>
        <div class="chat-placeholder">
          <div class="placeholder-content">
            <icon-wechat :size="64" style="color: var(--color-primary-light-3)" />
            <h3>在线客服系统</h3>
            <p>选择左侧会话开始聊天</p>
          </div>
          <div class="close-drawer-btn" @click="handleCloseDrawer"><icon-close /></div>
        </div>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { ChatFileMeta, ChatMessage, ChatSession } from '@/apis/chat/type'
import { Message } from '@arco-design/web-vue'
import dayjs from 'dayjs'
import relativeTime from 'dayjs/plugin/relativeTime'
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { uploadChatFiles, uploadChatImages } from '@/apis/chat'
import EmojiPickerLocal from '@/components/EmojiPickerLocal/index.vue'
import { FILE_ICON_MAP } from '@/constant/file'
import { useDevice } from '@/hooks'
import { useUserStore, useWsStore } from '@/stores'
import { formatFileSize } from '@/utils'
import { preloadEmojiImages } from '@/utils/emojiCache'
import { thumbUrl } from '@/utils/thumb'
import 'dayjs/locale/zh-cn'

defineOptions({ name: 'ChatDrawer' })
const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{ (e: 'update:visible', visible: boolean): void }>()
dayjs.locale('zh-cn')
dayjs.extend(relativeTime)

const userStore = useUserStore()
const wsStore = useWsStore()
const imageInputRef = ref<HTMLInputElement>()
const chatFileInputRef = ref<HTMLInputElement>()
const inputRef = ref()
const messagesContainer = ref<HTMLElement>()

// ========== 自适应高度计算 ==========
const { isMobile } = useDevice()
const listHeight = ref(600)

const updateSize = () => {
  // 动态计算列表高度：屏幕高度减去顶部和搜索区域高度
  listHeight.value = window.innerHeight - 108
}

onMounted(() => {
  updateSize()
  window.addEventListener('resize', updateSize)
})
onUnmounted(() => window.removeEventListener('resize', updateSize))

const loading = ref(false)
const sessionKeyword = ref('')
const sessionListProps = computed(() => {
  if (isMobile.value) return undefined
  return { height: listHeight.value, threshold: 20, isStaticItemHeight: true, estimatedSize: 72, bufferSize: 5, itemKey: 'target_uid' }
})

const filteredChatSessions = computed(() => {
  const keyword = sessionKeyword.value.trim().toLowerCase()
  if (!keyword) return wsStore.chatSessions
  return wsStore.chatSessions.filter((session) => {
    return String(session.target_name || '').toLowerCase().includes(keyword)
  })
})

const currentTargetUid = ref(0)
const currentSession = computed(() => wsStore.chatSessions.find((s) => s.target_uid === currentTargetUid.value))
const messages = computed<ChatMessage[]>(() => wsStore.chatHistory[currentTargetUid.value] || [])
const isMessagesLoading = computed(() => currentTargetUid.value !== 0 && wsStore.isLoadingMessages(currentTargetUid.value))

const hasMoreHistory = ref(true)
const oldestMessageTime = ref<number>(0)
const sending = ref(false)
const inputContent = ref('')
const emojiPopoverVisible = ref(false)

interface PendingImage { url: string, file: File }
const pendingImages = ref<PendingImage[]>([])
const MAX_CHAT_IMAGES = 5

interface PendingFile extends ChatFileMeta { file: File }
const pendingFiles = ref<PendingFile[]>([])
const pendingFileRetryCache = new Map<string, File[]>()
const MAX_CHAT_FILES = 5
const MAX_CHAT_FILE_SIZE = 20 * 1024 * 1024
// 与后端 chatMaxContentRunes 保持一致（handlers_chat_optimized.go）
const MAX_CONTENT_LENGTH = 5000

interface FlatMessage {
  uniqueKey: string
  type: 'message' | 'date-divider'
  date?: string
  id?: number
  msg_id?: string
  sender_uid?: number
  receiver_uid?: number
  content?: string
  sender_avatar?: string
  status?: 'uploading' | 'failed' | 'sent'
  images?: string[]
  files?: ChatFileMeta[]
  msg_type?: number
}

const getMessageFiles = (content: string): ChatFileMeta[] => {
  try {
    const files = JSON.parse(content)?.files
    if (!Array.isArray(files)) return []
    return files.filter((file): file is ChatFileMeta => (
      file
      && typeof file.url === 'string'
      && typeof file.name === 'string'
      && typeof file.size === 'number'
      && typeof file.ext === 'string'
    ))
  } catch {
    return []
  }
}

// 🚀 本地视图截断：只渲染最近 renderCount 条，向上滚动时增长
const renderCount = ref(30)

// 只对可见窗口做 dayjs/日期分隔计算，避免长会话每次消息变动都 O(全量) 重算。
// 去重已由 store 的 mergeHistory（按 msg_id）保证，这里无需再建 Set。
const displayMessages = computed<FlatMessage[]>(() => {
  const windowed = messages.value.slice(-renderCount.value)
  const result: FlatMessage[] = []
  const now = dayjs()
  const today = now.format('YYYYMMDD')
  let lastDateKey = ''

  windowed.forEach((msg) => {
    const msgTime = dayjs(msg.created_at)
    let dateKey: string
    // 注意：先判断"5分钟内"，再判断"今天"，否则"刚刚"逻辑永远不会触发
    if (msgTime.isAfter(now.subtract(5, 'minute'))) {
      dateKey = '刚刚'
    } else if (msgTime.format('YYYYMMDD') === today) {
      dateKey = msgTime.format('HH:mm')
    } else if (msgTime.format('YYYY') === now.format('YYYY')) {
      dateKey = msgTime.format('M月D日 HH:mm')
    } else {
      dateKey = msgTime.format('YYYY年M月D日 HH:mm')
    }

    if (dateKey !== lastDateKey) {
      result.push({ uniqueKey: `date-${msg.created_at}`, type: 'date-divider', date: dateKey })
      lastDateKey = dateKey
    }

    result.push({
      uniqueKey: msg.msg_id || `msg-${msg.id}-${msg.created_at}`,
      type: 'message',
      id: msg.id,
      msg_id: msg.msg_id,
      sender_uid: msg.sender_uid,
      receiver_uid: msg.receiver_uid,
      content: msg.content,
      sender_avatar: msg.sender_avatar,
      images: msg.images,
      files: msg.files || getMessageFiles(msg.content),
      msg_type: msg.type,
      status: msg.status || 'sent'
    })
  })
  return result
})

// ==========================================
// 🚀 核心优化1：强力滚动窗口期 (彻底解决打开页面图片未加载导致高度不对)
// ==========================================
const forceScrollWindow = ref(false)
let forceScrollTimer: ReturnType<typeof setTimeout> | null = null

// 开启滚动保护期：在此期间任何图片的 @load 都会无脑滚到底部
const enableForceScrollWindow = (duration = 800) => {
  forceScrollWindow.value = true
  if (forceScrollTimer) clearTimeout(forceScrollTimer)
  forceScrollTimer = setTimeout(() => {
    forceScrollWindow.value = false
  }, duration)
}

const scrollToBottom = (force = false) => {
  nextTick(() => {
    requestAnimationFrame(() => {
      const el = messagesContainer.value
      if (!el) return
      // 加大判定阈值，如果距离底部不足 300px，说明用户在看最新的，跟随滚动
      const isNearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 300
      if (force || forceScrollWindow.value || isNearBottom) {
        el.scrollTop = el.scrollHeight
      }
    })
  })
}

// 图片加载完毕后触发
const onImageLoad = () => {
  scrollToBottom(false) // 内部会判断 forceScrollWindow 的状态
}

const getMessageText = (content: string) => {
  try {
    const d = JSON.parse(content)
    if (d && typeof d === 'object') return d.text !== undefined ? d.text : content
    return content
  } catch { return content }
}

const getFileIconName = (ext: string) => {
  const normalizedExt = ext.trim().toLowerCase().replace(/^\./, '')
  return FILE_ICON_MAP[normalizedExt] || FILE_ICON_MAP.other
}

// 视图层反应：消息写入 chatHistory、自动已读均由 store 的 receiveMessage 负责（单一数据源）。
// 这里只做纯 UI 反应：当前会话则跟随滚动，非当前会话弹提示。
watch(() => wsStore.lastMessage, (data) => {
  if (data && data.type === 'new_message') {
    const msg: ChatMessage = data.data
    const isMine = String(msg.sender_uid) === String(userStore.uid)

    if (!isMine && currentTargetUid.value && String(currentTargetUid.value) === String(msg.sender_uid)) {
      scrollToBottom(false)
      return
    }
    if (!isMine && (!currentTargetUid.value || String(currentTargetUid.value) !== String(msg.sender_uid))) {
      Message.info(`收到新消息: ${getMessageText(msg.content)}`)
    }
  }
})

// ==========================================
// 🚀 核心优化2：本地幽灵图片缓存 (彻底解决发送成功瞬间图片变空白的闪烁)
// ==========================================
// 用于把后端的 URL 映射到本地极速 Blob URL 上
const localImageCache = new Map<string, string>()

const getFullImageUrl = (url: string) => {
  if (!url) return ''
  // 精准拦截 blob: / data: / 已带协议的绝对路径，防止重复拼接
  if (
    url.startsWith('http://')
    || url.startsWith('https://')
    || url.startsWith('blob:')
    || url.startsWith('data:')
  ) {
    return url
  }
  // /uploads 保持同源相对路径，供静态服务或 CDN 提供聊天媒体。
  if (url.startsWith('/')) return url
  const baseUrl = import.meta.env.VITE_API_BASE_URL
  // 生产环境：baseUrl 为相对路径（如 /api），图片路径同域，直接返回相对路径
  // 开发环境：baseUrl 为完整 URL，需要拼接域名
  if (!baseUrl || baseUrl.startsWith('/')) {
    return url
  }
  return `${baseUrl.replace(/\/$/, '')}${url}`
}

// 视图层获取图片的唯一入口：优先使用本地极速缓存
const getDisplayImageUrl = (url: string) => {
  if (!url) return ''
  // 1. 命中幽灵缓存：直接返回无需网络的 Blob URL
  if (localImageCache.has(url)) {
    return localImageCache.get(url)!
  }
  // 2. 没有缓存：老老实实拼接后端 URL 请求
  return getFullImageUrl(url)
}

// 文件附件只能指向后端签发的聊天文件路径，避免消息中的任意 URL 变成下载链接。
// 文件附件只接受两种形状：本服务签发的 /uploads/chatfile/<name>，
// 或启用存储桶后返回的 http(s) 绝对地址（由后端校验归属，前端只做形状过滤）。
const getSafeFileDownloadUrl = (url: string) => {
  if (!url || url.includes('..')) return ''
  if (/^\/uploads\/chatfile\/[a-zA-Z0-9][\w.\-]*$/.test(url)) return getFullImageUrl(url)
  if (/^https?:\/\/[^\s"'<>]+$/.test(url)) return url
  return ''
}

// 正在下载的文件 URL 集合，用于禁用重复点击并给出反馈
const downloadingFiles = ref<Set<string>>(new Set())

// 附件下载。
//
// 【为什么不能直接用 <a download> 的默认行为】URL 形状合法不代表文件还在：
// 附件超过保留期会被清理任务删除，而消息行永不删除，所以链接会一直渲染。
// 默认行为是整页导航到该地址，服务端返回的 404/403 是纯文本，用户看到的是
// 一个裸的 "404 page not found" 页面，既不知道发生了什么，也丢失了聊天界面。
//
// 改为 fetch 判定状态码后再落盘，把各种失败翻译成应用内提示。
// 附件上限 20MB，因此整体读入 Blob 的内存开销是有界的。
const handleFileDownload = async (file: ChatFileMeta) => {
  const url = getSafeFileDownloadUrl(file.url)
  if (!url || downloadingFiles.value.has(file.url)) return

  downloadingFiles.value.add(file.url)
  // Set 是引用类型，重新赋值以触发模板更新
  downloadingFiles.value = new Set(downloadingFiles.value)
  try {
    // 存储桶地址与本站不同源，fetch 会被 CORS 拦下；对象本身带
    // Content-Disposition: attachment，直接导航即可下载。
    const isCrossOrigin = /^https?:\/\//.test(url) && !url.startsWith(window.location.origin)
    if (isCrossOrigin) {
      window.open(url, '_blank', 'noopener')
      return
    }
    const res = await fetch(url, { credentials: 'omit' })
    if (!res.ok) {
      if (res.status === 404) {
        Message.warning('文件已过期或被清理，无法下载')
      } else if (res.status === 403) {
        Message.error('文件下载请求被拒绝')
      } else if (res.status === 429) {
        Message.warning('下载过于频繁，请稍后再试')
      } else {
        Message.error(`下载失败（${res.status}）`)
      }
      return
    }

    const blob = await res.blob()
    const blobUrl = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = blobUrl
    a.download = file.name || '下载文件'
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
    // 必须回收，否则 Blob 会一直占着内存直到页面关闭
    URL.revokeObjectURL(blobUrl)
  } catch {
    Message.error('下载失败，请检查网络后重试')
  } finally {
    downloadingFiles.value.delete(file.url)
    downloadingFiles.value = new Set(downloadingFiles.value)
  }
}

const triggerImageUpload = () => imageInputRef.value?.click()
const triggerChatFileUpload = () => chatFileInputRef.value?.click()

// 支持 Ctrl+V 粘贴图片
const handlePaste = (e: ClipboardEvent) => {
  const items = e.clipboardData?.items
  if (!items) return
  const imageFiles: File[] = []
  for (const item of Array.from(items)) {
    if (item.kind === 'file') {
      const file = item.getAsFile()
      if (file) imageFiles.push(file)
    }
  }
  if (imageFiles.length === 0) return
  e.preventDefault()
  if (pendingFiles.value.length > 0) {
    Message.warning('图片和普通文件请分开发送')
    return
  }
  if (pendingImages.value.length + imageFiles.length > MAX_CHAT_IMAGES) {
    Message.warning(`最多只能上传 ${MAX_CHAT_IMAGES} 张图片`)
    return
  }
  for (const file of imageFiles) {
    if (file.size > 5 * 1024 * 1024) {
      Message.warning('图片大小不能超过 5MB')
      continue
    }
    pendingImages.value.push({ url: URL.createObjectURL(file), file })
  }
}
const handleImageSelect = (e: Event) => {
  const input = e.target as HTMLInputElement
  if (!input.files || input.files.length === 0) return
  const files = Array.from(input.files)

  if (pendingFiles.value.length > 0) {
    Message.warning('图片和普通文件请分开发送')
    input.value = ''
    return
  }

  if (pendingImages.value.length + files.length > MAX_CHAT_IMAGES) {
    Message.warning(`最多只能上传 ${MAX_CHAT_IMAGES} 张图片`)
    input.value = ''
    return
  }

  for (const file of files) {
    if (file.size > 5 * 1024 * 1024) {
      Message.warning('图片大小不能超过 5MB')
      continue
    }
    pendingImages.value.push({ url: URL.createObjectURL(file), file })
  }
  input.value = ''
}

const getFileExtension = (fileName: string) => {
  const dotIndex = fileName.lastIndexOf('.')
  return dotIndex > 0 ? fileName.slice(dotIndex + 1).toLowerCase() : ''
}

const handleChatFileSelect = (e: Event) => {
  const input = e.target as HTMLInputElement
  if (!input.files || input.files.length === 0) return
  const files = Array.from(input.files)

  if (pendingImages.value.length > 0) {
    Message.warning('图片和普通文件请分开发送')
    input.value = ''
    return
  }
  if (pendingFiles.value.length + files.length > MAX_CHAT_FILES) {
    Message.warning(`最多只能上传 ${MAX_CHAT_FILES} 个文件`)
    input.value = ''
    return
  }

  for (const file of files) {
    const ext = getFileExtension(file.name)
    if (file.size <= 0) {
      Message.warning(`${file.name} 为空文件`)
      continue
    }
    if (file.size > MAX_CHAT_FILE_SIZE) {
      Message.warning(`${file.name} 超出 20MB 限制`)
      continue
    }
    pendingFiles.value.push({
      file,
      url: '',
      name: file.name,
      size: file.size,
      ext: `.${ext}`
    })
  }
  input.value = ''
}

const removePendingImage = (index: number) => {
  if (pendingImages.value[index]) {
    URL.revokeObjectURL(pendingImages.value[index].url)
    pendingImages.value.splice(index, 1)
  }
}

const removePendingFile = (index: number) => pendingFiles.value.splice(index, 1)

// ========== 极速无感发送逻辑 ==========
const handleSendMessage = async () => {
  const content = inputContent.value.trim()
  const hasImages = pendingImages.value.length > 0
  const hasFiles = pendingFiles.value.length > 0

  if (!content && !hasImages && !hasFiles) return
  if (currentTargetUid.value === 0 || sending.value) return

  const now = Date.now()
  const tempId = `temp_${now}`

  sending.value = true
  inputContent.value = ''

  const optimisticImages = pendingImages.value.map((img) => img.url)
  const optimisticFiles: ChatFileMeta[] = pendingFiles.value.map(({ url, name, size, ext }) => ({ url, name, size, ext }))
  const optimisticMessage: ChatMessage = {
    id: 0,
    msg_id: tempId,
    sender_uid: userStore.uid,
    receiver_uid: currentTargetUid.value,
    type: hasFiles ? 3 : hasImages ? 2 : 1,
    content,
    images: optimisticImages,
    files: optimisticFiles,
    created_at: now,
    sender_avatar: userStore.avatar,
    is_mine: true
  }
  optimisticMessage.status = 'uploading'
  wsStore.confirmMessage(optimisticMessage)

  const originalImageFiles = pendingImages.value.map((img) => img.file)
  const blobUrls = pendingImages.value.map((img) => img.url)
  const originalChatFiles = pendingFiles.value.map((file) => file.file)
  if (hasFiles) pendingFileRetryCache.set(tempId, originalChatFiles)
  pendingImages.value = []
  pendingFiles.value = []

  sending.value = false

  // 发送时，开启 500 毫秒保护，确保自己的新图片一定顶到底部
  enableForceScrollWindow(500)
  scrollToBottom(true)

  // 未被提升进 localImageCache 的 blob 都要回收，避免失败/部分成功时对象 URL 泄漏
  const revokeUnpromoted = () => {
    for (const u of blobUrls) {
      if (u.startsWith('blob:') && ![...localImageCache.values()].includes(u)) {
        URL.revokeObjectURL(u)
      }
    }
  }

  const session = wsStore.chatSessions.find((s) => s.target_uid === currentTargetUid.value)
  if (session) {
    // 预览与后端保持一致：单图为 [图片]，多图为 [图片×N]
    session.last_msg_content = hasFiles
      ? (optimisticFiles.length > 1 ? `[文件×${optimisticFiles.length}]` : '[文件]')
      : hasImages
        ? (optimisticImages.length > 1 ? `[图片×${optimisticImages.length}]` : '[图片]')
        : content
    session.last_msg_time = now
    const idx = wsStore.chatSessions.findIndex((s) => s.target_uid === currentTargetUid.value)
    if (idx > 0) {
      const [s] = wsStore.chatSessions.splice(idx, 1)
      wsStore.chatSessions.unshift(s)
    }
  }

  const uploadedUrls: string[] = []
  const uploadedImageIndices: number[] = []
  const uploadedFiles: ChatFileMeta[] = []
  if (hasImages) {
    try {
      const res = await uploadChatImages(originalImageFiles)
      if (res.data?.results) {
        for (const result of res.data.results) {
          if (result.ok) {
            uploadedUrls.push(result.url)
            uploadedImageIndices.push(result.index)
          }
        }
        const failedCount = res.data.results.length - uploadedUrls.length
        if (failedCount > 0) Message.warning(`${failedCount} 张图片上传失败`)
      }
      if (uploadedUrls.length === 0) {
        wsStore.removeTempMessage(currentTargetUid.value, tempId)
        const failedMsg: ChatMessage = { ...optimisticMessage, images: [], status: 'failed' }
        wsStore.confirmMessage(failedMsg)
        revokeUnpromoted()
        return
      }
    } catch (error) {
      Message.error(error instanceof Error ? error.message : '图片上传失败')
      wsStore.removeTempMessage(currentTargetUid.value, tempId)
      const failedMsg: ChatMessage = { ...optimisticMessage, images: [], status: 'failed' }
      wsStore.confirmMessage(failedMsg)
      revokeUnpromoted()
      return
    }
  }
  if (hasFiles) {
    try {
      const res = await uploadChatFiles(originalChatFiles)
      if (res.data?.results) {
        for (const result of res.data.results) {
          if (result.ok) {
            uploadedFiles.push({
              url: result.url,
              name: result.name,
              size: result.size,
              ext: result.ext
            })
          }
        }
        const failedCount = res.data.results.length - uploadedFiles.length
        if (failedCount > 0) Message.warning(`${failedCount} 个文件上传失败，未发送`)
      }
    } catch (error) {
      Message.error(error instanceof Error ? error.message : '文件上传失败')
      wsStore.removeTempMessage(currentTargetUid.value, tempId)
      const failedMsg: ChatMessage = { ...optimisticMessage, status: 'failed' }
      wsStore.confirmMessage(failedMsg)
      return
    }
    if (uploadedFiles.length === 0) {
      wsStore.removeTempMessage(currentTargetUid.value, tempId)
      const failedMsg: ChatMessage = { ...optimisticMessage, status: 'failed' }
      wsStore.confirmMessage(failedMsg)
      return
    }
  }

  const hasValidImages = uploadedUrls.length > 0
  const hasValidFiles = uploadedFiles.length > 0

  try {
    let res: any
    if (hasValidFiles) {
      res = await wsStore.sendMessage(currentTargetUid.value, 3, content, undefined, uploadedFiles)
    } else if (hasValidImages) {
      res = await wsStore.sendMessage(currentTargetUid.value, 2, content, uploadedUrls)
    } else {
      res = await wsStore.sendMessage(currentTargetUid.value, 1, content)
    }
    const serverMsgId = res?.msg_id || ''

    const realMessage: ChatMessage = {
      ...optimisticMessage,
      msg_id: serverMsgId || optimisticMessage.msg_id,
      type: hasValidFiles ? 3 : hasValidImages ? 2 : 1,
      content,
      images: hasValidImages ? uploadedUrls : undefined,
      files: hasValidFiles ? uploadedFiles : undefined,
      // 以服务器时间为准，保证多端/收发双方同一条消息 created_at 一致（消除时钟偏移导致的分栏/排序漂移）
      created_at: res?.created_at || optimisticMessage.created_at,
      status: 'sent'
    }

    wsStore.removeTempMessage(currentTargetUid.value, tempId)
    wsStore.confirmMessage(realMessage)

    // 魔法操作：发送成功后，将后端 URL 强制映射为本地刚传的 Blob URL
    // 这样视图更新时就不会出现"网络加载等待的白屏闪烁"！仅映射成功上传的那几张。
    if (hasValidImages) {
      uploadedUrls.forEach((remoteUrl, idx) => {
        const blobUrl = blobUrls[uploadedImageIndices[idx]]
        if (blobUrl) localImageCache.set(remoteUrl, blobUrl)
      })
    }
    pendingFileRetryCache.delete(tempId)
    // 上传成功数少于选择数（部分失败）时，回收未被映射的 blob
    revokeUnpromoted()
    // 发送成功后自动 focus 输入框
    nextTick(() => inputRef.value?.focus())
  } catch {
    wsStore.removeTempMessage(currentTargetUid.value, tempId)
    const failedMsg: ChatMessage = { ...optimisticMessage, images: hasFiles ? undefined : [], status: 'failed' }
    wsStore.confirmMessage(failedMsg)
    revokeUnpromoted()
  }
}

const handleSelectEmoji = (emoji: { i: string, code: string }) => {
  inputContent.value += emoji.i
  nextTick(() => inputRef.value?.focus())
}

const handleEnterKey = (e: KeyboardEvent) => {
  if (e.ctrlKey || e.shiftKey) return
  e.preventDefault()
  handleSendMessage()
}

const canSend = computed(() => {
  const hasText = inputContent.value.trim().length > 0
  const hasImages = pendingImages.value.length > 0
  const hasFiles = pendingFiles.value.length > 0
  return (hasText || hasImages || hasFiles) && currentTargetUid.value !== 0 && !sending.value
})

const handleSelectSession = async (session: ChatSession) => {
  currentTargetUid.value = session.target_uid
  wsStore.setActiveTarget(session.target_uid) // 告知 store 当前打开的会话，用于自动已读 + 重聚焦补拉
  hasMoreHistory.value = true
  oldestMessageTime.value = 0
  renderCount.value = 30

  // 返回服务器最新一页的真实条数；满页(50)才可能还有更早历史，避免短会话空翻一页+转圈闪烁
  const serverCount = await wsStore.getMessages(session.target_uid)

  const msgs = wsStore.getCachedMessages(session.target_uid)
  if (msgs.length > 0) oldestMessageTime.value = msgs[0].created_at

  hasMoreHistory.value = serverCount >= 50

  if (session.unread_count > 0) {
    session.unread_count = 0
    wsStore.markRead(session.target_uid).catch(() => {})
  }

  // 💡 切换会话时，开启 1000 毫秒的强力滚动保护，历史图片加载完毕必然滚到底部！
  enableForceScrollWindow(1000)
  setTimeout(() => scrollToBottom(true), 20)
}

const handleBackToList = () => {
  currentTargetUid.value = 0
  wsStore.setActiveTarget(0)
}
const handleCloseDrawer = () => emit('update:visible', false)

const retrySend = async (item: any) => {
  if (!item.msg_id?.startsWith('temp_')) return
  wsStore.removeTempMessage(currentTargetUid.value, item.msg_id)
  if (item.images && item.images.length > 0) {
    for (const imgUrl of item.images) {
      try {
        const response = await fetch(imgUrl, { credentials: 'omit' })
        if (!response.ok) continue
        const blob = await response.blob()
        const file = new File([blob], 'retry.png', { type: 'image/png' })
        pendingImages.value.push({ url: imgUrl, file })
      } catch {}
    }
  }
  if (item.files && item.files.length > 0) {
    const retryFiles = pendingFileRetryCache.get(item.msg_id) || []
    item.files.forEach((meta: ChatFileMeta, index: number) => {
      const file = retryFiles[index]
      if (file) pendingFiles.value.push({ ...meta, file })
    })
    pendingFileRetryCache.delete(item.msg_id)
  }
  if (item.content) inputContent.value = item.content
  nextTick(() => handleSendMessage())
}

const loadingMoreHistory = ref(false)

const handleLoadMoreHistory = async () => {
  if (loadingMoreHistory.value || !hasMoreHistory.value || messages.value.length === 0) return
  const el = messagesContainer.value
  if (!el) return

  const prevScrollHeight = el.scrollHeight

  // 先扩大渲染窗口：内存里还有未展示的更早消息时，只增窗口不发请求
  if (renderCount.value < messages.value.length) {
    const currentScrollTop = el.scrollTop
    renderCount.value = Math.min(renderCount.value + 30, messages.value.length)
    nextTick(() => {
      el.scrollTop = currentScrollTop + (el.scrollHeight - prevScrollHeight)
    })
    return
  }

  loadingMoreHistory.value = true

  try {
    // 向服务器要更早一页（复合游标，store 内部按 msg_id 合并、保留乐观消息）
    const fetched = await wsStore.loadOlderMessages(currentTargetUid.value, 20)

    if (fetched === 0) {
      hasMoreHistory.value = false
    } else {
      renderCount.value += fetched
      const updated = wsStore.getCachedMessages(currentTargetUid.value)
      if (updated.length > 0) oldestMessageTime.value = updated[0].created_at
      if (fetched < 20) hasMoreHistory.value = false // 不足一页，已到顶
      nextTick(() => {
        el.scrollTop = el.scrollTop + (el.scrollHeight - prevScrollHeight)
      })
    }
  } catch {
    Message.error('同步消息失败')
  } finally {
    loadingMoreHistory.value = false
  }
}

const handleScroll = (e: Event) => {
  const el = e.target as HTMLElement
  if (el.scrollTop <= 20 && !loadingMoreHistory.value && hasMoreHistory.value && messages.value.length > 0) {
    handleLoadMoreHistory()
  }
}

const getImageUrl = (content: string) => {
  try {
    const d = JSON.parse(content)
    if (d && typeof d === 'object') return d.url || d.image || d.src || content
    return content
  } catch { return content }
}

const emojiRegex = /[\u{1F600}-\u{1F64F}\u{1F300}-\u{1F5FF}\u{1F680}-\u{1F6FF}\u{1F700}-\u{1F77F}\u{1F780}-\u{1F7FF}\u{1F800}-\u{1F8FF}\u{1F900}-\u{1F9FF}\u{1FA00}-\u{1FA6F}\u{1FA70}-\u{1FAFF}\u{2600}-\u{26FF}\u{2700}-\u{27BF}]/gu
const renderMessageContent = (content: string) => {
  let text = content
  try {
    const d = JSON.parse(content)
    if (d && typeof d === 'object' && d.text !== undefined) text = d.text
  } catch {}

  if (!text) return ''

  text = text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#039;').replace(/\n/g, '<br>')
  return text.replace(emojiRegex, (match) => {
    const codePoint = match.codePointAt(0)?.toString(16)
    if (!codePoint) return match
    return `<img src="/emoji/${codePoint}.png?v=v1" class="emoji-inline" loading="lazy" alt="${match}" data-emoji="true" />`
  })
}

let emojiObserver: MutationObserver | null = null
const setupEmojiObserver = () => {
  if (emojiObserver) return
  emojiObserver = new MutationObserver((mutations) => {
    const hasNewEmoji = mutations.some((m) => Array.from(m.addedNodes).some((n) => n.nodeType === 1 && (n as HTMLElement).classList?.contains('emoji-inline')))
    if (hasNewEmoji) setTimeout(() => scrollToBottom(false), 50)
  })
}
const startEmojiObserver = () => {
  if (emojiObserver && messagesContainer.value)
    emojiObserver.observe(messagesContainer.value, { childList: true, subtree: true })
}
const stopEmojiObserver = () => emojiObserver?.disconnect()
const formatTime = (timestamp: number) => timestamp ? dayjs(timestamp).fromNow() : ''

watch(() => props.visible, (val) => {
  if (val) {
    wsStore.getSessions()
    preloadEmojiImages()
    setupEmojiObserver()
  } else {
    stopEmojiObserver()
  }
}, { immediate: true })

watch(currentTargetUid, (newUid) => {
  if (newUid) nextTick(() => startEmojiObserver())
  else stopEmojiObserver()
})

onUnmounted(() => {
  stopEmojiObserver()
  // 抽屉关闭即卸载（父级 v-if），清除 store 里的"当前会话"，避免关闭后仍被误判为打开状态
  wsStore.setActiveTarget(0)
  pendingImages.value.forEach((image) => URL.revokeObjectURL(image.url))
  pendingFileRetryCache.clear()
  // 组件销毁时再统一清理 Blob URL 防止内存泄露
  localImageCache.forEach((blobUrl) => URL.revokeObjectURL(blobUrl))
  localImageCache.clear()
})
</script>

<style lang="scss" scoped>
$sidebar-width: 280px;
$sidebar-bg: var(--color-bg-2);
$main-bg: var(--color-fill-2);
$item-hover: var(--color-fill-3);
$border-color: var(--color-border-2);

.chat-layout { display: flex; width: 100%; height: 100%; overflow: hidden; background: var(--color-bg-1); }

.chat-sidebar { display: flex; flex-direction: column;
  width: $sidebar-width; height: 100%; min-height: 0; overflow: hidden; background: $sidebar-bg; border-right: 1px solid $border-color;
  &--mobile { width: 100%; }

  &__header { display: flex; align-items: center;
    height: 60px; padding: 0 16px; background: linear-gradient(180deg, var(--color-bg-2) 0%, var(--color-fill-1) 100%); border-bottom: 1px solid $border-color;
    .header-title-area { display: flex; flex: 1; gap: 8px; align-items: center; }
    .close-btn { color: var(--color-text-3); }
    .app-title { font-size: 18px; font-weight: 600; color: var(--color-text-1); letter-spacing: 1px; }
    .unread-tag { margin-left: 4px; }
  }

  &__search {
    padding: 8px 12px;
    background: var(--color-bg-2);
    border-bottom: 1px solid $border-color;
  }

  &__list-wrapper { flex: 1; overflow: hidden auto; }
  .session-item-wrapper { width: 100%; }

  .session-item {
    display: flex; padding: 12px 14px; cursor: pointer;
    &:hover { background: $item-hover; }
    &--active { background: var(--color-fill-3); }

    .session-avatar {
      position: relative; margin-right: 12px;
      .badge-dot { position: absolute; top: -4px; right: -4px; min-width: 16px; height: 16px; padding: 0 4px; font-size: 10px; line-height: 16px; color: #fff; text-align: center; background: rgb(var(--danger-6)); border-radius: 10px; box-shadow: 0 0 0 2px var(--color-bg-2); }
    }

    .session-info { display: flex; flex: 1; flex-direction: column; justify-content: space-between; min-width: 0; padding: 2px 0; }
    .session-top { display: flex; gap: 4px; align-items: center; justify-content: space-between; .session-name { display: flex; flex-wrap: wrap; gap: 4px; align-items: center; font-size: 14px; font-weight: 500; color: var(--color-text-1); } .session-time { flex-shrink: 0; font-size: 12px; color: var(--color-text-4); } .role-tag { padding: 0 4px; font-size: 10px; line-height: 18px; } }
    .session-preview { overflow: hidden; text-overflow: ellipsis; font-size: 12px; color: var(--color-text-3); white-space: nowrap; }
  }
}

.chat-main { position: relative; display: flex;
  flex: 1; flex-direction: column; background: $main-bg;

  &__header { display: flex; align-items: center; justify-content: space-between;
    height: 60px; padding: 0 20px; background: var(--color-bg-2); border-bottom: 1px solid $border-color;
    .back-btn { margin-right: 8px; }
    .chat-title { display: flex; flex: 1; gap: 6px; align-items: center; font-size: 16px; font-weight: 600; color: var(--color-text-1); }
    .header-actions { display: flex; gap: 8px; align-items: center; }
  }

  // WebSocket 连接状态指示点
  .ws-status-dot {
    display: inline-block; flex-shrink: 0; width: 8px; height: 8px; border-radius: 50%;
    &--online { background: rgb(var(--success-6)); box-shadow: 0 0 0 2px rgb(var(--success-6), 0.25); }

    &--offline {
      background: rgb(var(--danger-6));
      animation: ws-blink 1.2s ease-in-out infinite;
    }
  }

  &__messages { position: relative;
    flex: 1; padding: 20px; overflow: hidden auto; scroll-behavior: auto;
    &::-webkit-scrollbar { width: 6px; }
    &::-webkit-scrollbar-thumb { background: var(--color-fill-4); border-radius: 3px; }
  }

  .history-loading-indicator { display: flex; gap: 6px; align-items: center; justify-content: center; padding: 10px 0 16px; font-size: 12px; color: var(--color-text-4); .spin-icon { animation: spin 1s linear infinite; } }

  .chat-empty-state { display: flex; flex-direction: column; gap: 12px; align-items: center; justify-content: center; height: 100%; .empty-text { font-size: 14px; color: var(--color-text-4); } }
  .chat-loading-state { position: absolute; top: 50%; left: 50%; transform: translate(-50%, -50%); }

  .message-date { margin-bottom: 16px; text-align: center; span { padding: 2px 8px; font-size: 12px; color: var(--color-text-4); background: var(--color-fill-3); border-radius: 4px; } }

  .message-row {
    display: flex; margin-bottom: 16px;

    &--mine {
      flex-direction: row-reverse;
      .msg-avatar { margin-right: 0; margin-left: 12px; }
      .msg-bubble { color: #fff; background: rgb(var(--primary-6)); border-top-left-radius: 8px; border-top-right-radius: 2px; &::before { display: none; } }

      // 蓝底气泡上用白色半透明，与白字保持一致的通透观感；
      // 主题变量（--color-fill-2 等）在蓝底上会变成突兀的浅灰块。
      .file-card { background: rgb(255 255 255 / 14%); border-color: rgb(255 255 255 / 26%); }
      a.file-card:hover, a.file-card:focus-visible { background: rgb(255 255 255 / 22%); border-color: rgb(255 255 255 / 48%); }
    }

    &:not(.message-row--mine) .msg-bubble {
      background: var(--color-bg-2); border: 1px solid var(--color-border-1); border-top-left-radius: 2px; border-top-right-radius: 8px;
      &::before { position: absolute; top: 12px; left: -8px; content: ''; border: 4px solid transparent; border-right-color: var(--color-bg-2); }
    }
  }

  .msg-avatar { flex-shrink: 0; margin-right: 12px; }
  .msg-content-wrapper { min-width: 0; max-width: 65%; }

  .msg-bubble { position: relative; box-sizing: border-box; max-width: 100%;
    padding: 10px 14px; font-size: 14px; line-height: 1.6; word-break: break-all; border-radius: 8px; box-shadow: 0 1px 2px rgb(0 0 0 / 5%);

    &.is-optimistic .image-content, &.is-optimistic .file-content { opacity: 0.85; transition: opacity 0.3s ease; }

    .text-content {
      white-space: pre-wrap;
      :deep(.emoji-inline) { width: 20px; height: 20px; margin: 0 1px; vertical-align: text-bottom; pointer-events: none; }
    }

    .failed-bubble { color: var(--color-text-1) !important; background: rgb(var(--danger-1), 0.1) !important; border-color: rgb(var(--danger-3)) !important; }
    .failed-indicator { display: flex; gap: 4px; align-items: center; margin-top: 4px; font-size: 12px; color: rgb(var(--danger-6)); cursor: pointer; &:hover { text-decoration: underline; } .failed-icon { flex-shrink: 0; } }

    .image-content {
      min-width: 0; max-width: 100%; overflow: hidden;
      .text-content { margin-bottom: 6px; }
      .image-grid { box-sizing: border-box; display: grid; gap: 6px; width: 100%; max-width: min(260px, 100%); &--single { grid-template-columns: minmax(0, 1fr); } &--multi { grid-template-columns: repeat(2, minmax(0, 1fr)); } }

      :deep(.arco-image) { width: 100% !important; min-width: 0; max-width: 100%; overflow: hidden; vertical-align: top; border-radius: 4px; }
      :deep(.arco-image-img) { display: block; width: 100% !important; max-width: 100%; height: auto !important; min-height: 80px; max-height: 220px; vertical-align: top; object-fit: contain; object-position: center; background-color: var(--color-fill-2); }
      .image-grid--multi :deep(.arco-image-img) { height: 96px !important; max-height: 96px; object-fit: cover; }
    }

    .file-content { min-width: 220px; max-width: min(320px, 100%); }
    .file-list { display: flex; flex-direction: column; gap: 8px; }

    // 默认用主题变量：对方气泡背景是 var(--color-bg-2)（浅色主题下为白色），
    // 若卡片沿用白色半透明会与气泡同色而完全看不见边界。
    // 自己气泡是 primary-6 蓝底，需要白色半透明，见 .message-row--mine 下的覆盖。
    // 文件卡片有独立的浅色背景，不能继承发送气泡的白色文字；使用主题正文色保证明亮主题可读，暗色主题仍保持浅色文字。
    .file-card { display: flex; gap: 10px; align-items: center; min-width: 0; padding: 10px; color: var(--color-text-1); text-decoration: none; background: var(--color-fill-2); border: 1px solid var(--color-border-2); border-radius: 8px; transition: background-color 0.15s ease, border-color 0.15s ease; }
    a.file-card { cursor: pointer; &:hover, &:focus-visible { outline: none; background: var(--color-fill-3); border-color: var(--color-border-3); } }
    .file-card--pending { cursor: default; }

    // 下载中：降低不透明度并屏蔽指针事件防重复点击（逻辑侧另有 downloadingFiles 守卫）
    .file-card--loading { pointer-events: none; opacity: 0.65; }
    .file-card__icon { flex-shrink: 0; }
    .file-card__info { display: flex; flex: 1; flex-direction: column; gap: 2px; min-width: 0; }
    .file-card__name { overflow: hidden; text-overflow: ellipsis; font-size: 13px; font-weight: 500; white-space: nowrap; }
    .file-card__size { font-size: 12px; opacity: 0.72; }
    .file-card__download { flex-shrink: 0; opacity: 0.82; }
  }

  &__input {
    display: flex; flex-direction: column; gap: 8px; min-height: 160px; padding: 12px 20px; background: var(--color-bg-2); border-top: 1px solid $border-color;

    .input-toolbar {
      display: flex; flex-wrap: wrap; gap: 10px; align-items: flex-start; margin-bottom: 4px; color: var(--color-text-2);
      .toolbar-icon-button { width: 32px; height: 32px; padding: 0; font-size: 20px; color: inherit; }

      .pending-images { display: flex; flex-wrap: wrap; gap: 8px; max-width: 300px;

        .pending-image-item { position: relative; width: 60px; height: 60px; overflow: hidden; border: 1px solid var(--color-border-2); border-radius: 4px;
          img { width: 100%; height: 100%; object-fit: cover; }
          .pending-image-overlay { position: absolute; top: 0; left: 0; display: flex; align-items: center; justify-content: center; width: 100%; height: 100%; font-size: 16px; color: #fff; cursor: pointer; background: rgb(0 0 0 / 50%); opacity: 0; transition: opacity 0.2s; &:hover { opacity: 1; } }
        }
      }

      .pending-files { display: flex; flex: 1; flex-wrap: wrap; gap: 8px; min-width: min(260px, 100%); max-width: 100%; }
      .pending-file-item { display: flex; gap: 8px; align-items: center; min-width: 180px; max-width: min(300px, 100%); padding: 6px 8px; background: var(--color-fill-2); border: 1px solid var(--color-border-2); border-radius: 6px; }
      .pending-file-icon { flex-shrink: 0; }
      .pending-file-info { display: flex; flex: 1; flex-direction: column; gap: 1px; min-width: 0; }
      .pending-file-name { overflow: hidden; text-overflow: ellipsis; font-size: 12px; color: var(--color-text-1); white-space: nowrap; }
      .pending-file-size { font-size: 11px; color: var(--color-text-4); }
      .remove-pending-file { flex-shrink: 0; color: var(--color-text-3); }
    }
    .custom-textarea { flex: 1; padding: 0; resize: none; background: transparent; border: none; :deep(.arco-textarea), :deep(.arco-textarea-focus) { background: transparent; border: none; box-shadow: none; } }
    .input-actions { display: flex; gap: 12px; align-items: center; justify-content: flex-end; .image-count { font-size: 12px; color: var(--color-text-4); } }
  }
}

.chat-placeholder { position: relative; display: flex; flex: 1; flex-direction: column; align-items: center; justify-content: center; .placeholder-content { text-align: center; h3 { margin: 16px 0 8px; color: var(--color-text-1); } } .close-drawer-btn { position: absolute; top: 16px; right: 16px; padding: 8px; font-size: 20px; color: var(--color-text-3); cursor: pointer; &:hover { color: var(--color-text-1); } } }

@media screen and (width <= 768px) {
  .chat-layout { position: relative; width: 100%; height: 100%; height: 100dvh; overflow: hidden; }
  .chat-sidebar { position: absolute; top: 0; left: 0; z-index: 1; display: flex; flex-direction: column; width: 100%; height: 100%; &__list-wrapper { flex: 1; overflow-y: auto; :deep(.arco-list-wrapper), :deep(.arco-list-spin), :deep(.arco-list) { height: auto; overflow: visible; } } }

  .chat-main { position: absolute; top: 0; left: 0; z-index: 2; display: flex; flex-direction: column;
    width: 100%; height: 100%;
    &__header { flex-shrink: 0; height: 50px; }
    &__messages { flex: 1; padding: 12px; overflow-y: auto; }
    &__input { display: flex; flex-shrink: 0; flex-direction: row; align-items: center; min-height: 56px; padding: 8px 12px; background: var(--color-bg-2); border-top: 1px solid var(--color-border-2); .input-toolbar { display: flex; flex-shrink: 0; gap: 12px; } .custom-textarea { flex: 1; min-height: 36px; max-height: 80px; padding: 6px 10px; background: var(--color-fill-2); border: 1px solid var(--color-border); border-radius: 4px; :deep(.arco-textarea) { background: transparent; } } .input-actions { flex-shrink: 0; } }
  }
}

:deep(.emoji-popover-container) { .arco-popover-content { padding: 0; overflow: hidden; border: none; border-radius: 8px; box-shadow: 0 4px 12px rgb(0 0 0 / 15%); } }

@keyframes spin { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }

@keyframes ws-blink { 0%, 100% { opacity: 1; } 50% { opacity: 0.3; } }
</style>
