<template>
  <div class="order-log-container">
    <a-card class="general-card" :bordered="false">
      <a-form :model="filterForm" layout="inline">
        <a-form-item field="orderId" label="订单ID">
          <a-input
            v-model="filterForm.orderId"
            placeholder="请输入完整订单号"
            :style="{ width: '280px' }"
            allow-clear
            @input="handleOrderIdSearch"
            @clear="handleOrderIdSearch"
          />
        </a-form-item>
      </a-form>
    </a-card>

    <a-card class="general-card" :bordered="false" style="margin-top: 16px;">
      <div style=" margin-bottom: 12px;text-align: right;">
        <a-checkbox v-model="autoScroll">自动滚动至最新</a-checkbox>
      </div>
      <div class="terminal-window">
        <div class="terminal-header">
          <div class="window-controls">
            <span class="control close"></span>
            <span class="control minimize"></span>
            <span class="control maximize"></span>
          </div>
          <div class="terminal-title">订单日志 {{ isConnected ? '(连接)' : '(断开)' }}</div>
          <div class="terminal-status">
            <a-badge :status="isConnected ? 'success' : 'normal'" :text="isConnected ? 'Connected' : 'Offline'" />
          </div>
        </div>

        <div ref="terminalBodyRef" class="terminal-body" @scroll="onScroll">
          <div v-if="logs.length === 0" class="empty-state">
            等待接收实时日志信号...
          </div>
          <template v-else>
            <!-- 上方占位 -->
            <div :style="{ height: topPadding + 'px' }" />
            <!-- 只渲染可视区域的日志行 -->
            <div
              v-for="log in visibleLogs"
              :key="log._uid"
              class="log-line"
              :class="`log-level-${(log.level || 'info').toLowerCase()}`"
            >
              <span class="log-time">[{{ log.timestamp }}]</span>
              <span class="log-level">[{{ log.level }}]</span>
              <span v-if="log.orderId" class="log-order">[{{ log.orderId }}]</span>
              <span class="log-message">{{ log.message }}</span>
            </div>
            <!-- 下方占位 -->
            <div :style="{ height: bottomPadding + 'px' }" />
          </template>
        </div>
      </div>
    </a-card>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { fetchWithAuth } from '@/utils/http'

defineOptions({ name: 'ExtrasOrderLogs' })

// ================================
// 类型 & 常量
// ================================

interface LogEntry {
  _uid: string
  id?: string | number
  timestamp: string
  level: string
  orderId?: string
  message: string
}

const LOG_MAX = 3000
const LOG_TRIM_TO = 2000
const INITIAL_HISTORY_LIMIT = 500
const ITEM_HEIGHT = 28 // 固定行高，与 CSS .log-line 对应
const OVERSCAN = 20

// ================================
// 状态
// ================================

const filterForm = reactive({ orderId: '' })

const logs = ref<LogEntry[]>([])
const terminalBodyRef = ref<HTMLElement | null>(null)
const autoScroll = ref(true)
const _isConnecting = ref(false)
const isConnected = ref(false)

let _abortController: AbortController | null = null
let logBuffer: LogEntry[] = []
let flushRAF: number | null = null
let scrollRAF: number | null = null
let searchTimer: ReturnType<typeof setTimeout> | null = null

// 虚拟滚动状态
const scrollTop = ref(0)
const viewHeight = ref(600)

// ================================
// 筛选
// ================================

const filteredLogs = computed(() => {
  const orderId = filterForm.orderId?.trim()
  // 无筛选条件时直接返回原始数组引用，避免遍历和内存拷贝
  if (!orderId) {
    return logs.value
  }
  return logs.value.filter((log) => {
    return log.orderId?.includes(orderId)
  })
})

// ================================
// 虚拟滚动计算
// ================================

const startIndex = computed(() => {
  const idx = Math.floor(scrollTop.value / ITEM_HEIGHT) - OVERSCAN
  return Math.max(0, idx)
})

const endIndex = computed(() => {
  const idx = Math.ceil((scrollTop.value + viewHeight.value) / ITEM_HEIGHT) + OVERSCAN
  return Math.min(filteredLogs.value.length, idx)
})

const visibleLogs = computed(() => filteredLogs.value.slice(startIndex.value, endIndex.value))
const topPadding = computed(() => startIndex.value * ITEM_HEIGHT)
const bottomPadding = computed(() => Math.max(0, (filteredLogs.value.length - endIndex.value) * ITEM_HEIGHT))

// ================================
// 滚动
// ================================

const onScroll = () => {
  const el = terminalBodyRef.value
  if (!el) return
  scrollTop.value = el.scrollTop
  viewHeight.value = el.clientHeight
  autoScroll.value = el.scrollHeight - el.scrollTop - el.clientHeight <= 50
}

const scrollToBottom = () => {
  if (!autoScroll.value) return
  nextTick(() => {
    const el = terminalBodyRef.value
    if (!el) return

    el.scrollTop = el.scrollHeight
    scrollTop.value = el.scrollTop
    viewHeight.value = el.clientHeight

    if (scrollRAF !== null) cancelAnimationFrame(scrollRAF)
    scrollRAF = requestAnimationFrame(() => {
      scrollRAF = null
      const currentEl = terminalBodyRef.value
      if (!currentEl || !autoScroll.value) return
      currentEl.scrollTop = currentEl.scrollHeight
      scrollTop.value = currentEl.scrollTop
      viewHeight.value = currentEl.clientHeight
    })
  })
}

// ================================
// 日志缓冲与刷新
// ================================

const formatTime = (isoString: string) => {
  if (!isoString) return ''
  try {
    const date = new Date(isoString)
    if (Number.isNaN(date.getTime())) return isoString
    const Y = date.getFullYear()
    const M = String(date.getMonth() + 1).padStart(2, '0')
    const D = String(date.getDate()).padStart(2, '0')
    const h = String(date.getHours()).padStart(2, '0')
    const m = String(date.getMinutes()).padStart(2, '0')
    const s = String(date.getSeconds()).padStart(2, '0')
    return `${Y}-${M}-${D} ${h}:${m}:${s}`
  } catch {
    return isoString
  }
}

const scheduleFlush = () => {
  if (flushRAF !== null) return
  flushRAF = requestAnimationFrame(flushLogs)
}

const flushLogs = () => {
  flushRAF = null
  if (logBuffer.length === 0) return

  const batch = logBuffer
  logBuffer = [] // 立刻换出，避免阻塞后续 appendLog

  let arr = logs.value
  if (arr.length + batch.length > LOG_MAX) {
    const keep = LOG_TRIM_TO - batch.length
    arr = keep > 0 ? arr.slice(arr.length - keep) : []
  }
  logs.value = arr.concat(batch) // concat 比 spread 更快
  scrollToBottom()
}

let idCounter = 0
const makeUid = (ts: string): string => `${ts}_${++idCounter}`

const _appendLog = (entry: Omit<LogEntry, '_uid'>) => {
  logBuffer.push({
    _uid: makeUid(entry.timestamp),
    ...entry,
    timestamp: formatTime(entry.timestamp)
  })
  scheduleFlush()
}

const _appendLogs = (entries: Omit<LogEntry, '_uid'>[]) => {
  for (let i = 0; i < entries.length; i++) {
    logBuffer.push({
      _uid: makeUid(entries[i].timestamp),
      ...entries[i],
      timestamp: formatTime(entries[i].timestamp)
    })
  }
  scheduleFlush()
}

// ================================
// SSE 流
// ================================

const clearLogs = () => {
  logs.value = []
  logBuffer = []
  idCounter = 0
  scrollTop.value = 0
  autoScroll.value = true
}

const stopStream = () => {
  if (_abortController) {
    _abortController.abort()
    _abortController = null
  }
  isConnected.value = false
  _isConnecting.value = false
}

const startStream = async () => {
  if (_isConnecting.value) return

  stopStream()
  _isConnecting.value = true
  _abortController = new AbortController()

  try {
    const queryParams = new URLSearchParams()
    if (filterForm.orderId) {
      queryParams.append('orderId', filterForm.orderId)
    }
    queryParams.append('history_limit', String(INITIAL_HISTORY_LIMIT))

    const response = await fetchWithAuth(`/api/orders/logs/stream?${queryParams.toString()}`, {
      method: 'GET',
      signal: _abortController.signal,
      autoRefresh: true
    })

    if (!response.ok) {
      throw new Error(`连接失败，状态码: ${response.status}`)
    }

    isConnected.value = true
    _isConnecting.value = false

    const reader = response.body?.getReader()
    const decoder = new TextDecoder('utf-8')
    let buffer = ''

    if (reader) {
      let currentEvent = 'message'

      while (true) {
        const { done, value } = await reader.read()
        if (done) break

        buffer += decoder.decode(value, { stream: true })

        const lines = buffer.split('\n')
        buffer = lines.pop() || ''

        for (const line of lines) {
          const trimmedLine = line.trim()
          if (!trimmedLine) {
            currentEvent = 'message'
            continue
          }
          // SSE 注释（例如 : keep-alive）只用于保活，不属于任何业务事件。
          if (trimmedLine.startsWith(':')) continue

          if (trimmedLine.startsWith('event:')) {
            currentEvent = trimmedLine.substring(6).trim()
            continue
          }

          let jsonStr = trimmedLine
          if (trimmedLine.startsWith('data:')) {
            jsonStr = trimmedLine.substring(5).trim()
          }

          if (!jsonStr || (!jsonStr.startsWith('{') && !jsonStr.startsWith('['))) continue

          if (currentEvent === 'heartbeat' || currentEvent === 'connected') continue

          try {
            const logData = JSON.parse(jsonStr)
            if (currentEvent === 'error') {
              _appendLog({
                level: 'error',
                timestamp: new Date().toISOString(),
                message: logData.message || jsonStr
              })
              continue
            }
            if (logData.entries && logData.entries.length > 0) {
              _appendLogs(logData.entries.map((e: any) => ({
                level: e.level || 'info',
                timestamp: e.timestamp || new Date().toISOString(),
                orderId: e.orderId,
                message: e.message || ''
              })))
            } else {
              _appendLog({
                level: logData.level || 'info',
                timestamp: logData.timestamp || new Date().toISOString(),
                orderId: logData.orderId,
                message: logData.message || jsonStr
              })
            }
          } catch {
            _appendLog({
              level: 'info',
              timestamp: new Date().toISOString(),
              message: trimmedLine
            })
          }
        }
      }
    }
  } catch (error: any) {
    if (error.name === 'AbortError') {
      console.log('日志流已主动终止')
    } else {
      console.error('获取日志流异常:', error)
      _appendLog({
        level: 'error',
        timestamp: new Date().toISOString(),
        message: `连接已断开: ${error.message || '未知错误'}`
      })
    }
  } finally {
    isConnected.value = false
    _isConnecting.value = false
  }
}

const handleOrderIdSearch = () => {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    stopStream()
    clearLogs()
    startStream()
  }, 500)
}

// ================================
// 生命周期
// ================================

onMounted(() => {
  if (terminalBodyRef.value) {
    viewHeight.value = terminalBodyRef.value.clientHeight
  }
  startStream()
})

onBeforeUnmount(() => {
  if (searchTimer) clearTimeout(searchTimer)
  stopStream()
  if (flushRAF !== null) {
    cancelAnimationFrame(flushRAF)
    flushRAF = null
  }
  if (scrollRAF !== null) {
    cancelAnimationFrame(scrollRAF)
    scrollRAF = null
  }
})
</script>

<style scoped>
.order-log-container {
  padding: 16px;
}

.terminal-window {
  overflow: hidden;
  background-color: #141414;
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  box-shadow: 0 4px 20px rgb(0 0 0 / 15%);
}

.terminal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px;
  background-color: #232324;
  border-bottom: 1px solid #333;
}

.window-controls {
  display: flex;
  gap: 8px;
  width: 60px;
}

.control {
  width: 12px;
  height: 12px;
  border-radius: 50%;
}

.close { background-color: #ff5f56; }
.minimize { background-color: #ffbd2e; }
.maximize { background-color: #27c93f; }

.terminal-title {
  flex: 1;
  font-family: Consolas, Monaco, "Courier New", monospace;
  font-size: 13px;
  font-weight: 500;
  color: #a9a9a9;
  text-align: center;
}

.terminal-status {
  width: 60px;
  text-align: right;
}

.terminal-body {
  height: calc(100vh - 300px);
  min-height: 400px;
  padding: 16px;
  overflow: auto;
  font-family: "Fira Code", Consolas, Monaco, "Courier New", monospace;
  font-size: 13px;
  line-height: 1;
  color: #e0e0e0;
  white-space: pre;
}

.terminal-body::-webkit-scrollbar {
  width: 8px;
  height: 8px;
}

.terminal-body::-webkit-scrollbar-track {
  background: #141414;
}

.terminal-body::-webkit-scrollbar-thumb {
  background: #444;
  border-radius: 4px;
}

.terminal-body::-webkit-scrollbar-thumb:hover {
  background: #666;
}

.empty-state {
  margin-top: 100px;
  font-style: italic;
  color: #666;
  text-align: center;
}

.log-line {
  height: 28px;
  padding: 0 4px;
  line-height: 28px;
  white-space: pre;
}

.log-line:hover {
  background-color: rgb(255 255 255 / 5%);
}

.log-time {
  margin-right: 8px;
  color: #888;
}

.log-order {
  margin-right: 8px;
  color: #c678dd;
}

.log-level {
  margin-right: 8px;
  font-weight: bold;
}

.log-level-info .log-level { color: #61afef; }
.log-level-info .log-message { color: #abb2bf; }

.log-level-success .log-level { color: #98c379; }
.log-level-success .log-message { color: #98c379; }

.log-level-warn .log-level { color: #e5c07b; }
.log-level-warn .log-message { color: #e5c07b; }

.log-level-error .log-level { color: #e06c75; }
.log-level-error .log-message { color: #e06c75; }
</style>
