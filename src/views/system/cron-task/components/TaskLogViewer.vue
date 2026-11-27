<template>
  <div class="task-log">
    <div class="task-log__filters">
      <a-space wrap>
        <a-select v-model="logFilter.level" placeholder="日志级别" style="width: 120px" allow-clear @change="triggerSearch">
          <a-option value="info">INFO</a-option>
          <a-option value="warn">WARN</a-option>
          <a-option value="error">ERROR</a-option>
          <a-option value="debug">DEBUG</a-option>
        </a-select>

        <a-range-picker
          v-model="logFilter.timeRange"
          style="width: 320px"
          show-time
          format="YYYY-MM-DD HH:mm:ss"
          :placeholder="['开始时间', '结束时间']"
          @change="triggerSearch"
        />

        <a-input-search
          v-model="logFilter.keyword"
          placeholder="搜索日志内容..."
          style="width: 220px"
          allow-clear
          search-button
          @search="triggerSearch"
          @change="debouncedSearch"
        />

        <a-button type="primary" :status="isSSEConnected ? 'danger' : 'normal'" @click="toggleSSE">
          <template #icon>
            <IconStop v-if="isSSEConnected" />
            <IconPlayArrow v-else />
          </template>
          {{ isSSEConnected ? '断开监听' : '实时监听' }}
        </a-button>

        <a-button @click="triggerSearch">
          <template #icon><IconRefresh /></template>
          刷新
        </a-button>

        <a-button @click="clearLogs">
          <template #icon><IconDelete /></template>
          清空显示
        </a-button>

        <a-tag v-if="logStats.total > 0" color="arcoblue">已显示 {{ logStats.total }} 条</a-tag>

        <a-button v-if="hasMoreSearch" :loading="isSearching" type="outline" @click="loadMoreSearch">
          加载更早日志
        </a-button>

        <a-spin v-if="isSearching" :size="16" />
      </a-space>
    </div>

    <div ref="logViewerRef" class="task-log__viewer" :class="{ 'is-loading': isSearching }" @scroll="onScroll">
      <template v-if="filteredLogs.length > 0">
        <div :style="{ height: `${topPadding}px` }" />
        <div v-for="log in visibleLogs" :key="log.id" class="log-line" :class="`log-level-${log.level}`">
          <span class="log-time">[{{ log.time }}]</span>
          <span class="log-level" :class="`level-${log.level}`">[{{ log.level.toUpperCase() }}]</span>
          <span class="log-msg">{{ log.message }}</span>
        </div>
        <div :style="{ height: `${bottomPadding}px` }" />
      </template>
      <div v-else class="log-empty">
        {{ isSearching ? '正在搜索日志...' : '暂无日志，等待实时日志或调整筛选条件...' }}
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { IconDelete, IconPlayArrow, IconRefresh, IconStop } from '@arco-design/web-vue/es/icon'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { fetchWithAuth } from '@/utils/http'

defineOptions({ name: 'TaskLogViewer' })

const props = defineProps<{ taskType: string }>()

interface LogItem {
  id: string
  time: string
  level: string
  message: string
  task_type: string
}

const LOG_MAX = 10000
const LOG_TRIM_TO = 9000
const SEARCH_PAGE_SIZE = 1000
const ITEM_HEIGHT = 25
const OVERSCAN = 30

const logFilter = reactive({
  level: '',
  timeRange: [] as string[],
  keyword: ''
})

const logs = ref<LogItem[]>([])
const logViewerRef = ref<HTMLElement | null>(null)
const isSSEConnected = ref(false)
const isSearching = ref(false)
const autoScroll = ref(true)
const hasMoreSearch = ref(false)

let abortController: AbortController | null = null
let searchAbortController: AbortController | null = null
let logBuffer: LogItem[] = []
let flushRAF: number | null = null
let searchCursor = ''

const scrollTop = ref(0)
const viewHeight = ref(600)

const buildSearchParams = (cursor = '') => {
  const params = new URLSearchParams()
  params.append('limit', String(SEARCH_PAGE_SIZE))
  params.append('type', props.taskType) // 类型锁定为当前任务
  if (cursor) params.append('cursor', cursor)
  if (logFilter.keyword) params.append('keyword', logFilter.keyword)
  if (logFilter.level) params.append('level', logFilter.level)
  if (logFilter.timeRange && logFilter.timeRange.length === 2) {
    params.append('start', logFilter.timeRange[0])
    params.append('end', logFilter.timeRange[1])
  }
  return params
}

async function triggerSearch() {
  logs.value = []
  logBuffer = []
  searchCursor = ''
  hasMoreSearch.value = false
  await runSearchPage(false)
}

async function loadMoreSearch() {
  if (!hasMoreSearch.value || isSearching.value) return
  await runSearchPage(true)
}

async function runSearchPage(append: boolean) {
  if (searchAbortController) searchAbortController.abort()
  searchAbortController = new AbortController()
  isSearching.value = true
  try {
    const params = buildSearchParams(append ? searchCursor : '')
    const res = await fetchWithAuth(`/api/sync/log/search?${params.toString()}`, {
      signal: searchAbortController.signal
    })
    const json = await res.json()
    if (json.code === 0 && json.data) {
      const pageLogs = json.data.map((item: any, idx: number) => ({
        ...item,
        id: `history_${item.file_index ?? 0}_${item.time}_${idx}_${Date.now()}`
      }))
      const el = logViewerRef.value
      const beforeHeight = el?.scrollHeight || 0
      const beforeTop = el?.scrollTop || 0
      logs.value = append ? pageLogs.concat(logs.value) : pageLogs
      if (logs.value.length > LOG_MAX) {
        logs.value = append ? logs.value.slice(0, LOG_TRIM_TO) : logs.value.slice(logs.value.length - LOG_TRIM_TO)
      }
      searchCursor = json.next_cursor || ''
      hasMoreSearch.value = !!json.has_more && !!searchCursor

      if (append) {
        nextTick(() => {
          const currentEl = logViewerRef.value
          if (!currentEl) return
          currentEl.scrollTop = beforeTop + Math.max(0, currentEl.scrollHeight - beforeHeight)
          scrollTop.value = currentEl.scrollTop
          viewHeight.value = currentEl.clientHeight
        })
      } else {
        autoScroll.value = true
        scrollToBottom()
      }
    } else {
      if (!append) logs.value = []
      hasMoreSearch.value = false
      searchCursor = ''
    }
  } catch (err: any) {
    if (err.name !== 'AbortError') console.error('搜索日志失败', err)
  } finally {
    isSearching.value = false
  }
}

let debounceTimer: ReturnType<typeof setTimeout> | null = null
const debouncedSearch = () => {
  if (debounceTimer) clearTimeout(debounceTimer)
  debounceTimer = setTimeout(() => void triggerSearch(), 500)
}

const logStats = computed(() => ({ total: logs.value.length }))

// SSE 已按 type 服务端过滤，这里仅按级别/关键词/时间做前端兜底过滤
const filteredLogs = computed(() => {
  const { level, keyword, timeRange } = logFilter
  const hasFilter = level || keyword || (timeRange && timeRange.length === 2)
  if (!hasFilter) return logs.value
  const kw = keyword.toLowerCase()
  return logs.value.filter((log) => {
    if (level && log.level !== level) return false
    if (keyword && !log.message.toLowerCase().includes(kw)) return false
    return true
  })
})

const startIndex = computed(() => Math.max(0, Math.floor(scrollTop.value / ITEM_HEIGHT) - OVERSCAN))
const endIndex = computed(() => Math.min(filteredLogs.value.length, Math.ceil((scrollTop.value + viewHeight.value) / ITEM_HEIGHT) + OVERSCAN))
const visibleLogs = computed(() => filteredLogs.value.slice(startIndex.value, endIndex.value))
const topPadding = computed(() => startIndex.value * ITEM_HEIGHT)
const bottomPadding = computed(() => (filteredLogs.value.length - endIndex.value) * ITEM_HEIGHT)

const onScroll = () => {
  const el = logViewerRef.value
  if (!el) return
  scrollTop.value = el.scrollTop
  viewHeight.value = el.clientHeight
  autoScroll.value = el.scrollHeight - el.scrollTop - el.clientHeight <= 50
}

function scrollToBottom() {
  if (!autoScroll.value) return
  nextTick(() => {
    const el = logViewerRef.value
    if (el) el.scrollTop = el.scrollHeight
  })
}

const scheduleFlush = () => {
  if (flushRAF !== null) return
  flushRAF = requestAnimationFrame(flushLogs)
}

function flushLogs() {
  flushRAF = null
  if (logBuffer.length === 0) return
  const batch = logBuffer
  logBuffer = []
  let arr = logs.value
  if (arr.length + batch.length > LOG_MAX) {
    const keep = LOG_TRIM_TO - batch.length
    arr = keep > 0 ? arr.slice(arr.length - keep) : []
  }
  logs.value = arr.concat(batch)
  scrollToBottom()
}

let idCounter = 0
const appendLogs = (entries: any[]) => {
  for (let i = 0; i < entries.length; i++) {
    logBuffer.push({ ...entries[i], id: `sse_${Date.now()}_${++idCounter}` })
  }
  scheduleFlush()
}

const connectSSE = async () => {
  if (isSSEConnected.value) return
  abortController = new AbortController()
  try {
    const response = await fetchWithAuth(`/api/sync/log/stream?type=${encodeURIComponent(props.taskType)}`, {
      method: 'GET',
      signal: abortController.signal
    })
    isSSEConnected.value = true
    const reader = response.body?.getReader()
    const decoder = new TextDecoder('utf-8')
    let buffer = ''
    if (reader) {
      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        const lines = buffer.split('\n')
        buffer = lines.pop() || ''
        for (const line of lines) {
          const trimmed = line.trim()
          if (!trimmed || !trimmed.startsWith('data:')) continue
          const jsonStr = trimmed.substring(5).trim()
          if (!jsonStr.startsWith('{') && !jsonStr.startsWith('[')) continue
          try {
            const data = JSON.parse(jsonStr)
            if (data.entries && data.entries.length > 0) appendLogs(data.entries)
          } catch {}
        }
      }
    }
  } catch {
    isSSEConnected.value = false
  }
}

const toggleSSE = () => {
  if (isSSEConnected.value) {
    if (abortController) abortController.abort()
    isSSEConnected.value = false
  } else {
    connectSSE()
  }
}

const clearLogs = () => {
  logs.value = []
  logBuffer = []
  searchCursor = ''
  hasMoreSearch.value = false
}

onMounted(() => {
  if (logViewerRef.value) viewHeight.value = logViewerRef.value.clientHeight
  triggerSearch() // 先拉该任务历史日志
  connectSSE() // 再挂实时监听
})

onBeforeUnmount(() => {
  if (abortController) abortController.abort()
  if (searchAbortController) searchAbortController.abort()
  if (flushRAF !== null) cancelAnimationFrame(flushRAF)
})
</script>

<style lang="scss" scoped>
.task-log {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 420px;
}

.task-log__filters {
  padding: 12px 14px;
  margin-bottom: 12px;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.task-log__viewer {
  flex: 1;
  min-height: 320px;
  padding: 14px 16px;
  overflow-y: auto;
  font-family: 'JetBrains Mono', Consolas, 'Courier New', Courier, monospace;
  font-size: 13px;
  line-height: 1;
  color: #ccc;
  background-color: #16181d;
  border: 1px solid #23262e;
  border-radius: 12px;
  box-shadow: 0 8px 30px -12px rgb(0 0 0 / 45%);
  transition: opacity 0.3s;

  &.is-loading { pointer-events: none; opacity: 0.6; }

  &::-webkit-scrollbar { width: 8px; }
  &::-webkit-scrollbar-track { background: transparent; }
  &::-webkit-scrollbar-thumb { background: #3a3e48; border-radius: 4px; }
  &::-webkit-scrollbar-thumb:hover { background: #50545f; }

  .log-empty { margin-top: 18%; color: #666; text-align: center; }

  .log-line {
    height: 25px;
    padding: 0 6px;
    line-height: 25px;
    white-space: pre;
    border-radius: 4px;
    &:hover { background-color: rgb(255 255 255 / 6%); }
  }

  .log-time { margin-right: 8px; color: #858585; }
  .log-level { margin-right: 8px; font-weight: bold; }
  .log-msg { color: #d4d4d4; }

  .level-info { color: #608b4e; }
  .level-warn { color: #d7ba7d; }
  .level-error { color: #f44336; }
  .level-debug { color: #9cdcfe; }
}
</style>
