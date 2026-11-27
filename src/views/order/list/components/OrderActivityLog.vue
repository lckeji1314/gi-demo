<template>
  <a-card :bordered="false" size="small" class="activity-card">
    <template #title>订单日志</template>
    <template #extra>
      <a-space size="small">
        <span class="connection-state" role="status">{{ stateText }}</span>
        <a-button size="mini" :disabled="state === 'connecting'" @click="connect">重新连接</a-button>
      </a-space>
    </template>
    <div class="log-tools">
      <span>已显示 {{ logs.length }} 条{{ trimmed ? '（仅保留最近 500 条）' : '' }}</span>
      <a-checkbox v-model="autoScroll" @change="scrollToLatest">跟随最新</a-checkbox>
    </div>
    <a-alert v-if="errorText" type="warning" class="log-error">{{ errorText }}</a-alert>
    <div ref="bodyRef" class="log-body" role="region" aria-label="订单实时日志" tabindex="0" @scroll="onScroll">
      <div v-if="!logs.length" class="log-empty">
        {{ state === 'connecting' ? '正在加载订单日志…' : state === 'connected' ? '暂无日志，新增记录会实时显示' : '暂未获取到日志，可重新连接' }}
      </div>
      <div v-for="log in logs" :key="log.id" class="log-line" :class="{ 'log-line--error': log.level?.toUpperCase() === 'ERROR' }">
        <div class="log-meta"><time>{{ formatOrderLogTimestamp(log.timestamp) || '时间未知' }}</time><span>{{ log.level || 'INFO' }}</span></div>
        <div class="log-message">{{ log.message }}</div>
      </div>
    </div>
  </a-card>
</template>

<script setup lang="ts">
import type { OrderLogEntry } from '../utils/logStream'
import { computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, ref, watch } from 'vue'
import { fetchWithAuth } from '@/utils/http'
import { createLogStreamParser, formatOrderLogTimestamp, getOrderLogEntries } from '../utils/logStream'

const props = defineProps<{ orderId: string }>()
const logs = ref<OrderLogEntry[]>([])
const bodyRef = ref<HTMLElement>()
const autoScroll = ref(true)
const trimmed = ref(false)
const state = ref<'connecting' | 'connected' | 'disconnected'>('connecting')
const stateText = computed(() => ({ connecting: '连接中', connected: '实时接收中', disconnected: '已断开' })[state.value])
const errorText = ref('')
let controller: AbortController | undefined
let reader: ReadableStreamDefaultReader<Uint8Array> | undefined
let retryTimer: ReturnType<typeof setTimeout> | undefined
let cursor = ''
let retryDelay = 3000

function stop() {
  clearTimeout(retryTimer)
  controller?.abort()
  void reader?.cancel().catch(() => {})
  reader = undefined
  controller = undefined
}

function scrollToLatest() {
  void nextTick(() => {
    if (autoScroll.value && bodyRef.value) bodyRef.value.scrollTop = bodyRef.value.scrollHeight
  })
}

function onScroll() {
  const el = bodyRef.value
  if (el) autoScroll.value = el.scrollHeight - el.scrollTop - el.clientHeight < 50
}

async function connect() {
  stop()
  if (!props.orderId) return
  const current = new AbortController()
  controller = current
  const orderId = props.orderId
  state.value = 'connecting'
  errorText.value = ''
  let canRetry = true
  let currentReader: ReadableStreamDefaultReader<Uint8Array> | undefined
  try {
    const params = new URLSearchParams({ orderId })
    if (cursor) params.set('since_id', cursor)
    const response = await fetchWithAuth(`/api/orders/logs/stream?${params}`, {
      signal: current.signal,
      headers: { Accept: 'text/event-stream' }
    })
    if (current.signal.aborted) {
      void response.body?.cancel().catch(() => {})
      return
    }
    if (!response.ok || !response.body) {
      canRetry = response.status !== 401 && response.status !== 403
      throw new Error(canRetry ? '日志连接失败，稍后自动重试' : '登录已过期或无权查看该订单日志')
    }
    state.value = 'connected'
    currentReader = response.body.getReader()
    reader = currentReader
    const decoder = new TextDecoder()
    const parse = createLogStreamParser((event) => {
      if (current.signal.aborted) return
      if (event.type === 'error') throw new Error('日志暂时不可用，稍后自动重试')
      if (event.type !== 'message') return
      const entries = getOrderLogEntries(JSON.parse(event.data), orderId)
      const seen = new Set(logs.value.map((log) => String(log.id)))
      const fresh = entries.filter((log) => {
        const id = String(log.id)
        if (seen.has(id)) return false
        seen.add(id)
        return true
      })
      if (fresh.length) {
        const next = logs.value.concat(fresh)
        trimmed.value ||= next.length > 500
        logs.value = next.slice(-500)
        scrollToLatest()
      }
      if (/^\d+$/.test(event.id)) cursor = event.id
      retryDelay = 3000
    })
    while (!current.signal.aborted) {
      const { done, value } = await currentReader.read()
      if (done) break
      parse(decoder.decode(value, { stream: true }))
    }
    if (!current.signal.aborted) errorText.value = '连接已断开，正在尝试重新连接'
  } catch (error) {
    if (!current.signal.aborted) errorText.value = error instanceof Error ? error.message : '日志连接失败，稍后自动重试'
  } finally {
    void currentReader?.cancel().catch(() => {})
    if (controller === current && !current.signal.aborted) {
      reader = undefined
      state.value = 'disconnected'
      if (canRetry) {
        retryTimer = setTimeout(() => void connect(), retryDelay)
        retryDelay = Math.min(retryDelay * 2, 30000)
      }
    }
  }
}

watch(() => props.orderId, () => {
  stop()
  logs.value = []
  cursor = ''
  trimmed.value = false
  autoScroll.value = true
  retryDelay = 3000
  void connect()
}, { immediate: true })
onBeforeUnmount(stop)
onDeactivated(stop)
onActivated(() => {
  if (!controller) void connect()
})
</script>

<style scoped lang="scss">
.activity-card { min-width: 0; }
.connection-state,
.log-tools,
.log-meta { font-size: 12px; color: var(--color-text-3); }
.log-tools,
.log-meta { display: flex; flex-wrap: wrap; gap: 8px; justify-content: space-between; }
.log-tools,
.log-error { margin-bottom: 6px; }
.log-body {
  max-height: 260px;
  min-height: 72px;
  overflow-y: auto;
  overscroll-behavior: contain;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
}
.log-empty { padding: 22px 12px; color: var(--color-text-3); text-align: center; }
.log-line { padding: 7px 10px; }
.log-line + .log-line { border-top: 1px solid var(--color-border-2); }
.log-line--error .log-meta { color: rgb(var(--danger-6)); }
.log-message { margin-top: 2px; font-size: 13px; line-height: 1.55; color: var(--color-text-1); overflow-wrap: anywhere; white-space: pre-wrap; }
</style>
