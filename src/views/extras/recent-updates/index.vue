<template>
  <GiPageLayout margin>
    <div class="updates-page">
      <div class="type-filter">
        <a-radio-group v-model="activeType" type="button" @change="onFilterChange">
          <a-radio value="">全部动态</a-radio>
          <a-radio value="new">上新</a-radio>
          <a-radio value="price_down">降价</a-radio>
          <a-radio value="price_up">涨价</a-radio>
          <a-radio value="rename">改名</a-radio>
          <a-radio value="content">说明更新</a-radio>
          <a-radio value="offline">下架</a-radio>
        </a-radio-group>

        <a-tooltip content="刷新动态">
          <a-button shape="circle" :loading="loading" aria-label="刷新动态" @click="refresh">
            <template #icon><icon-refresh /></template>
          </a-button>
        </a-tooltip>
      </div>

      <div class="terminal-window">
        <div class="terminal-header">
          <div class="window-controls">
            <span class="control close"></span>
            <span class="control minimize"></span>
            <span class="control maximize"></span>
          </div>
          <div class="terminal-title">近期变动</div>
          <div class="terminal-status">
            <span class="status-dot"></span>
            <span class="status-text">{{ total }} 条</span>
          </div>
        </div>

        <div ref="bodyRef" class="terminal-body" @scroll="onScroll">
          <div v-if="!list.length && loading" class="empty-state">// 加载中…</div>
          <div v-else-if="!list.length && !loading" class="empty-state">// 暂无近期变动</div>

          <template v-else>
            <div
              v-for="item in list"
              :key="`${item.cid}-${item.change_type}-${item.created_at}`"
              class="log-line"
              :class="`t-${item.change_type}`"
            >
              <span class="log-time">[{{ fmtClock(item.created_at) }}]</span>
              <span class="log-type">[{{ labelOf(item.change_type) }}]</span>
              <span class="log-name">{{ displayName(item) }}</span>
              <span v-if="item.is_pledge" class="log-pledge">#密价</span>
              <span class="log-desc">{{ describe(item) }}</span>
            </div>

            <div v-if="loadingMore" class="log-line log-more">// 加载中…</div>
            <div v-else-if="finished && list.length" class="log-line log-more">// 已加载全部 {{ total }} 条</div>
            <div v-else ref="sentinelRef" style="height:1px"></div>
          </template>
        </div>
      </div>
    </div>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { ProductDynamicType, RecentUpdateItem, RecentUpdateParams } from '@/apis/extras'
import dayjs from 'dayjs'
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getRecentUpdates } from '@/apis/extras'

defineOptions({ name: 'ExtrasRecentUpdates' })

const activeType = ref<ProductDynamicType | ''>('')

// ===== 滚动加载（日志流式，无分页器）=====
const PAGE_SIZE = 50
const bodyRef = ref<HTMLElement>()
const sentinelRef = ref<HTMLElement>()
const list = ref<RecentUpdateItem[]>([])
const total = ref(0)
const page = ref(1)
const loading = ref(false)
const loadingMore = ref(false)
const finished = ref(false)
let requestId = 0
let observer: IntersectionObserver | null = null

async function fetchPage(reset = false) {
  if (reset) {
    requestId++
    page.value = 1
    finished.value = false
    list.value = []
    total.value = 0
    loading.value = true
  } else {
    if (loading.value || loadingMore.value || finished.value) return
    loadingMore.value = true
  }
  try {
    const params: RecentUpdateParams = { page: page.value, pageSize: PAGE_SIZE }
    if (activeType.value) params.type = activeType.value
    const res = await getRecentUpdates(params)
    const records = res.data?.records || []
    const newList = reset ? records : [...list.value, ...records]
    total.value = res.data?.total ?? 0
    list.value = newList
    finished.value = total.value > 0 && newList.length >= total.value
    page.value += 1
  } catch {
    /* 拦截器已提示 */
  } finally {
    loading.value = false
    loadingMore.value = false
  }
}

onMounted(() => {
  observer = new IntersectionObserver(
    (entries) => { if (entries[0].isIntersecting) fetchPage() },
    { threshold: 0.1 }
  )
})

onBeforeUnmount(() => observer?.disconnect())

watch(sentinelRef, (el) => {
  observer?.disconnect()
  if (el && observer) observer.observe(el)
})

// 距底部 60px 内触发加载下一页
function onScroll(e: Event) {
  const el = e.target as HTMLElement
  if (el.scrollHeight - el.scrollTop - el.clientHeight < 60) {
    fetchPage()
  }
}

const onFilterChange = () => {
  bodyRef.value?.scrollTo({ top: 0 })
  fetchPage(true)
}

const refresh = () => {
  bodyRef.value?.scrollTo({ top: 0 })
  fetchPage(true)
}

fetchPage(true)

const fmtClock = (t?: string) => {
  if (!t) return ''
  const d = dayjs(t)
  return d.isValid() ? d.format('MM-DD HH:mm:ss') : t
}

const LABELS: Record<ProductDynamicType, string> = {
  new: '上新',
  price_up: '涨价',
  price_down: '降价',
  rename: '改名',
  content: '说明更新',
  offline: '下架'
}
const labelOf = (t: ProductDynamicType) => LABELS[t] || t

// 改名时标题用新名，其余用商品名
const displayName = (item: RecentUpdateItem) => {
  if (item.change_type === 'rename' && item.new_value) return item.new_value
  return item.name
}

const money = (v?: number | string) => {
  if (v == null || v === '') return ''
  const n = typeof v === 'string' ? Number(v) : v
  return Number.isFinite(n) ? `¥${n.toFixed(2)}` : ''
}

// 价格优先显示用户到手价，测试/缓存缺失时兜底用同步基础价(new_value)
const priceText = (item: RecentUpdateItem) => money(item.user_price ?? item.new_value)

const describe = (item: RecentUpdateItem): string => {
  switch (item.change_type) {
    case 'new': {
      const p = priceText(item)
      return p ? `新商品上架，到手价 ${p}` : '新商品上架'
    }
    case 'price_up': {
      const p = priceText(item)
      return p ? `价格上调，当前 ${p}` : '价格上调'
    }
    case 'price_down': {
      const p = priceText(item)
      return p ? `价格下调，当前 ${p}` : '价格下调'
    }
    case 'rename':
      return `${item.old_value || '原名称'} → ${item.new_value || item.name}`
    case 'content':
      return '商品说明已更新'
    case 'offline':
      return '商品已下架'
    default:
      return ''
  }
}
</script>

<style lang="scss" scoped>
.updates-page {
  // Terminal palette — intentionally fixed (stays dark regardless of app theme)
  --t-bg: #141414;
  --t-header-bg: #232324;
  --t-border: #333;
  --t-ctrl-close: #ff5f56;
  --t-ctrl-min: #ffbd2e;
  --t-ctrl-max: #27c93f;
  --t-muted: #a9a9a9;
  --t-text: #e0e0e0;
  --t-text-bright: #e5e5e5;
  --t-text-dim: #888;
  --t-text-faint: #666;
  --t-scrollbar: #444;
  --t-scrollbar-hover: #666;
  --t-pledge: #d19a66;
  --t-desc: #abb2bf;
  --t-green: #98c379;
  --t-red: #e06c75;
  --t-blue: #61afef;
  --t-cyan: #56b6c2;
  --t-gray: #7f848e;

  width: 100%;
  height: 100%;
  overflow-y: auto;
}

.type-filter {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
  overflow-x: auto;

  :deep(.arco-radio-group) {
    display: inline-flex;
    flex-wrap: nowrap;
    white-space: nowrap;
  }

  :deep(.arco-radio-button) {
    white-space: nowrap;
  }

  &::-webkit-scrollbar {
    height: 0;
  }
}

/* ===== 终端窗口外壳 ===== */
.terminal-window {
  overflow: hidden;
  background-color: var(--t-bg);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  box-shadow: 0 4px 20px rgb(0 0 0 / 15%);
}

.terminal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px;
  background-color: var(--t-header-bg);
  border-bottom: 1px solid var(--t-border);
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

.close { background-color: var(--t-ctrl-close); }
.minimize { background-color: var(--t-ctrl-min); }
.maximize { background-color: var(--t-ctrl-max); }

.terminal-title {
  flex: 1;
  font-family: Consolas, Monaco, "Courier New", monospace;
  font-size: 13px;
  font-weight: 500;
  color: var(--t-muted);
  text-align: center;
}

.terminal-status {
  display: flex;
  gap: 6px;
  align-items: center;
  justify-content: flex-end;
  min-width: 60px;
}

.status-dot {
  width: 7px;
  height: 7px;
  background-color: var(--t-ctrl-max);
  border-radius: 50%;
  box-shadow: 0 0 4px rgb(39 201 63 / 60%);
}

.status-text {
  font-family: Consolas, Monaco, "Courier New", monospace;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--t-muted);
}

.terminal-body {
  height: calc(100vh - 320px);
  min-height: 360px;
  padding: 14px 16px;
  overflow: auto;
  font-family: "Fira Code", Consolas, Monaco, "Courier New", monospace;
  font-size: 13px;
  line-height: 1.9;
  color: var(--t-text);
}

.terminal-body::-webkit-scrollbar {
  width: 8px;
  height: 8px;
}

.terminal-body::-webkit-scrollbar-track {
  background: var(--t-bg);
}

.terminal-body::-webkit-scrollbar-thumb {
  background: var(--t-scrollbar);
  border-radius: 4px;
}

.terminal-body::-webkit-scrollbar-thumb:hover {
  background: var(--t-scrollbar-hover);
}

.empty-state {
  margin-top: 80px;
  font-style: italic;
  color: var(--t-text-faint);
  text-align: center;
}

/* ===== 日志行 ===== */
.log-line {
  padding: 1px 6px;
  white-space: nowrap;
  border-radius: 3px;

  &:hover {
    background-color: rgb(255 255 255 / 5%);
  }
}

.log-time {
  margin-right: 8px;
  color: var(--t-text-dim);
}

.log-type {
  margin-right: 8px;
  font-weight: bold;
}

.log-name {
  margin-right: 8px;
  font-weight: 600;
  color: var(--t-text-bright);
}

.log-pledge {
  margin-right: 8px;
  color: var(--t-pledge);
}

.log-desc {
  color: var(--t-desc);
}

/* ===== 按类型着色（终端配色）===== */
.t-new .log-type { color: var(--t-green); }
.t-new .log-desc { color: var(--t-green); }

.t-price_up .log-type { color: var(--t-red); }
.t-price_up .log-desc { color: var(--t-red); }

.t-price_down .log-type { color: var(--t-green); }
.t-price_down .log-desc { color: var(--t-green); }

.t-rename .log-type { color: var(--t-blue); }

.t-content .log-type { color: var(--t-cyan); }

.t-offline .log-type { color: var(--t-gray); }
.t-offline .log-name { color: var(--t-gray); }
.t-offline .log-desc { color: var(--t-gray); }

/* ===== 底部状态行 ===== */
.log-more {
  color: var(--t-text-faint);
  font-style: italic;
  padding-top: 8px;
}

@media (width <= 768px) {
  .updates-page {
    height: auto;
    overflow: visible;
  }

  .terminal-body {
    height: auto;
    max-height: 60vh;
    font-size: 12px;
  }
}
</style>
