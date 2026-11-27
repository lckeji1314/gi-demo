<template>
  <a-modal
    :visible="visible"
    :hide-title="true"
    :width="isMobile ? '100%' : '700px'"
    :footer="false"
    :body-style="{ padding: 0 }"
    :modal-style="{ background: 'transparent', boxShadow: 'none', ...(isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}) }"
    :style="isMobile ? { maxWidth: '100%' } : { top: '10vh' }"
    @cancel="handleClose"
    @update:visible="onVisibleChange"
  >
    <div class="terminal-window">
      <div class="terminal-header">
        <div class="window-controls">
          <span class="control close" @click="handleClose"></span>
          <span class="control minimize"></span>
          <span class="control maximize"></span>
        </div>
        <div class="terminal-title">订单日志</div>
        <div class="terminal-status"></div>
      </div>
      <div ref="logListRef" class="terminal-body" @scroll="handleLogListScroll">
        <div v-if="logLoading" class="empty-state">
          加载中...
        </div>
        <div v-else-if="logList.length === 0" class="empty-state">
          暂无日志记录
        </div>
        <template v-else>
          <div v-for="(log, index) in logList" :key="index" class="log-line">
            <span class="log-time">[{{ log.time || '-' }}]</span>
            <span class="log-message">{{ log.content || '-' }}</span>
          </div>
        </template>
      </div>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { queryLog } from '@/apis/order/list'
import { useDevice } from '@/hooks'
import { fetchWithAuth } from '@/utils/http'

interface OrderItem {
  oid: string
  ptname?: string
}

const props = defineProps<{
  visible: boolean
  record: OrderItem | null
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
}>()

const { isMobile } = useDevice()

let isUserScrolling = false

function handleLogListScroll(e: Event) {
  const el = e.target as HTMLElement
  const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 50
  isUserScrolling = !atBottom
}

const logList = ref<{ time: string, content: string }[]>([])
const logListRef = ref<HTMLElement | null>(null)
const logLoading = ref(false)
let logAbortController: AbortController | null = null
let activeReader: ReadableStreamDefaultReader | null = null

function scrollToBottom() {
  nextTick(() => {
    const el = logListRef.value
    if (el && !isUserScrolling) {
      el.scrollTop = el.scrollHeight
    }
  })
}

watch(() => props.visible, (val) => {
  if (val && props.record) {
    loadLog(props.record)
  } else if (!val) {
    cleanup()
  }
})

// 兼容各种时间格式：2026-07-25 19:32:47 / 2026年07月20日 18:03:13 / 无年份 / 无秒 等
// 按顺序提取数字：[年?] 月 日 时 分 [秒?]，解析失败返回 null
function parseLogTime(str?: string): number | null {
  if (!str) return null
  const nums = str.match(/\d+/g)
  if (!nums || nums.length < 2) return null
  let i = 0
  let year = new Date().getFullYear()
  if (nums[0].length === 4) {
    year = Number(nums[i++])
  }
  const month = Number(nums[i++] || 0)
  const day = Number(nums[i++] || 0)
  const hour = Number(nums[i++] || 0)
  const minute = Number(nums[i++] || 0)
  const second = Number(nums[i++] || 0)
  if (!month || !day) return null
  return new Date(year, month - 1, day, hour, minute, second).getTime()
}

// 按时间从老到新排序；解析不了时间的行沿用前一行的时间，保持原相对位置（sort 是稳定的）
function sortLogsAsc(list: { time: string, content: string }[]) {
  let lastKey = -Infinity
  const keyed = list.map((log) => {
    const key = parseLogTime(log.time)
    if (key !== null) lastKey = key
    return { log, key: key !== null ? key : lastKey }
  })
  keyed.sort((a, b) => a.key - b.key)
  return keyed.map((item) => item.log)
}

async function loadLog(record: OrderItem) {
  logList.value = []
  logLoading.value = true

  const isLongLong = record.ptname?.includes('龙龙')

  if (isLongLong) {
    logLoading.value = false
    logAbortController = new AbortController()
    try {
      const url = `${import.meta.env.VITE_API_PREFIX}/order/list/logStream?oid=${record.oid}`
      const response = await fetchWithAuth(url, { signal: logAbortController.signal })
      if (!response.ok) return

      const reader = response.body!.getReader()
      activeReader = reader
      const decoder = new TextDecoder()
      let buffer = ''
      let eventType = 'message'

      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        const lines = buffer.split('\n')
        buffer = lines.pop()!

        const batchLogs: { time: string, content: string }[] = []
        // SSE 心跳使用 event: ping；只有默认的 message 事件才是订单日志。
        // 不能只看 data:，否则心跳 { time } 会被当成日志，因缺少 content 显示为 "-"。
        for (const line of lines) {
          if (line.startsWith('event:')) {
            eventType = line.slice(6).trim() || 'message'
            continue
          }
          if (line.trim() === '') {
            eventType = 'message'
            continue
          }
          if (line.startsWith('data: ')) {
            if (eventType !== 'message') continue
            try {
              const rawData = line.slice(6).trim()
              if (!rawData) continue
              const parsed = JSON.parse(rawData)
              if (parsed && typeof parsed.content === 'string' && parsed.content.length > 0) {
                batchLogs.push(parsed)
              }
            } catch {
              // 跳过解析失败的行
            }
          }
        }

        if (batchLogs.length > 0) {
          logList.value = sortLogsAsc([...logList.value, ...batchLogs])
          scrollToBottom()
        }
      }
    } catch (err: any) {
      if (err.name !== 'AbortError') {
        console.error('SSE 读取异常', err)
      }
    }
  } else {
    try {
      const res = await queryLog(record.oid)
      if (Array.isArray(res.data)) {
        logList.value = sortLogsAsc(res.data)
      } else if (Array.isArray((res.data as any)?.data)) {
        logList.value = sortLogsAsc((res.data as any).data)
      }
    } finally {
      logLoading.value = false
      scrollToBottom()
    }
  }
}

function cleanup() {
  const reader = activeReader
  const controller = logAbortController
  activeReader = null
  logAbortController = null

  if (reader) {
    reader.cancel().catch(() => {})
  }
  if (controller) {
    controller.abort()
  }

  logList.value = []
  isUserScrolling = false
}

function handleClose() {
  emit('update:visible', false)
}

function onVisibleChange(val: boolean) {
  if (!val) handleClose()
}
</script>

<style scoped lang="scss">
.terminal-window {
  overflow: hidden;
  background-color: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  box-shadow: 0 4px 20px rgb(0 0 0 / 15%);
}

.terminal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px;
  background-color: var(--color-fill-2);
  border-bottom: 1px solid var(--color-border-2);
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

.close {
  cursor: pointer;
  background-color: #ff5f56;
}
.minimize { background-color: #ffbd2e; }
.maximize { background-color: #27c93f; }

.terminal-title {
  flex: 1;
  font-family: Consolas, Monaco, "Courier New", monospace;
  font-size: 13px;
  font-weight: 500;
  color: var(--color-text-2);
  text-align: center;
}

.terminal-status {
  width: 60px;
}

.terminal-body {
  height: calc(70vh - 120px);
  min-height: 300px;
  padding: 12px 16px;
  overflow-y: auto;
  font-family: "Fira Code", Consolas, Monaco, "Courier New", monospace;
  font-size: 13px;
  color: var(--color-text-1);

  &::-webkit-scrollbar {
    width: 8px;
    height: 8px;
  }

  &::-webkit-scrollbar-track {
    background: transparent;
  }

  &::-webkit-scrollbar-thumb {
    background: var(--color-fill-4);
    border-radius: 4px;
  }
}

.empty-state {
  margin-top: 100px;
  font-style: italic;
  color: var(--color-text-3);
  text-align: center;
}

.log-line {
  padding: 5px 8px;
  line-height: 1.7;
  word-break: break-all;
  border-radius: 4px;

  &:nth-child(odd) {
    background-color: var(--color-fill-1);
  }

  &:hover {
    background-color: var(--color-fill-3);
  }
}

.log-time {
  margin-right: 8px;
  color: rgb(var(--primary-6));
}

.log-message {
  font-weight: 500;
  color: var(--color-text-1);
}
</style>
