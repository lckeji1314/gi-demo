<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">论文管理</h2>
      <p class="yy-subtitle">查看和管理所有生成的论文，支持按类型、状态、名称筛选，并批量下载正文、任务书与开题报告。</p>
    </header>

    <!-- 筛选栏 -->
    <div class="yy-filterbar">
      <a-space wrap :size="12">
        <a-select
          v-model="search.product_type"
          placeholder="全部类型"
          allow-clear
          class="yy-filter-select"
          @change="onSearch"
        >
          <a-option v-for="item in productTypes" :key="item.value" :value="item.value">{{ item.label }}</a-option>
        </a-select>
        <a-select
          v-model="search.status"
          placeholder="全部状态"
          allow-clear
          class="yy-filter-select"
          @change="onSearch"
        >
          <a-option v-for="item in statusOptions" :key="item.value" :value="item.value">{{ item.label }}</a-option>
        </a-select>
        <a-input-search
          v-model="search.title"
          placeholder="输入论文标题"
          allow-clear
          class="yy-filter-search"
          @search="onSearch"
          @press-enter="onSearch"
        />
      </a-space>
    </div>

    <!-- 工具栏 -->
    <div class="yy-toolbar">
      <a-space wrap :size="12">
        <a-button type="primary" :disabled="selectedKeys.length === 0" @click="handleBatchDownload">
          <template #icon><IconDownload /></template>批量下载
        </a-button>
        <a-button :loading="syncing" @click="syncPendingStatus">
          <template #icon><IconRefresh /></template>同步状态
        </a-button>
        <span class="yy-meta-hint yy-meta-hint--accent">下载链接 24 小时后过期</span>
        <span v-if="selectedKeys.length > 0" class="yy-meta-hint">
          已选 <b>{{ selectedKeys.length }}</b> 项
        </span>
      </a-space>
      <span class="yy-meta-hint">共 <b>{{ total }}</b> 条记录</span>
    </div>

    <!-- 论文列表 -->
    <div class="yy-section">
      <a-table
        v-model:selected-keys="selectedKeys"
        class="gi_table"
        row-key="task_id"
        :data="items"
        :loading="loading"
        :pagination="false"
        :row-selection="rowSelection"
        :scroll="{ x: 1300 }"
        :bordered="{ cell: true }"
        size="small"
      >
        <template #empty>
          <a-empty description="暂无论文记录，提交订单后将显示在这里" />
        </template>
        <template #columns>
          <a-table-column title="商品名称" data-index="product_name" :width="120" align="center" ellipsis tooltip />
          <a-table-column title="论文名称" data-index="title" :min-width="200" align="center" ellipsis tooltip />
          <a-table-column title="论文要求" :width="140" align="center" ellipsis tooltip>
            <template #cell="{ record }">{{ record.requirements || '无要求' }}</template>
          </a-table-column>
          <a-table-column title="是否降重" :width="90" align="center">
            <template #cell="{ record }">
              <a-tag :color="record.plagiarism_check ? 'orange' : 'gray'" size="small">
                {{ record.plagiarism_check ? '需要' : '无需' }}
              </a-tag>
            </template>
          </a-table-column>
          <a-table-column title="降低AIGC" :width="90" align="center">
            <template #cell="{ record }">
              <a-tag :color="record.reduce_aigc ? 'green' : 'gray'" size="small">
                {{ record.reduce_aigc ? '需要' : '无需' }}
              </a-tag>
            </template>
          </a-table-column>
          <a-table-column title="论文下载" :width="110" align="center">
            <template #cell="{ record }">
              <a-tag v-if="record.download_expired" color="red" size="small">已过期</a-tag>
              <a-link v-else-if="record.has_file" @click="downloadPaper(record)">下载</a-link>
              <span v-else class="yy-muted">-</span>
            </template>
          </a-table-column>
          <a-table-column title="价格" :width="80" align="center">
            <template #cell="{ record }"><span class="yy-price">¥{{ record.price || record.final_price || 0 }}</span></template>
          </a-table-column>
          <a-table-column title="状态" :width="90" align="center">
            <template #cell="{ record }">
              <a-tag :color="statusColor(record.status)" size="small">{{ statusText(record.status) }}</a-tag>
            </template>
          </a-table-column>
          <a-table-column title="下单时间" :width="160" align="center">
            <template #cell="{ record }">{{ formatDateTime(record.created_at) }}</template>
          </a-table-column>
          <a-table-column title="任务书" :width="120" align="center">
            <template #cell="{ record }">
              <a-tag v-if="record.taskbook_download_expired" color="red" size="small">已过期</a-tag>
              <a-link v-else-if="record.has_task_book" @click="downloadTaskbook(record)">下载</a-link>
              <template v-else-if="record.status === 'completed' && !record.download_expired">
                <span v-if="taskbookGenerating[record.task_id]" class="yy-generating">
                  <IconLoading spin /> 生成中
                </span>
                <a-button v-else size="mini" type="outline" @click="openGenerate(record, 'taskbook')">生成</a-button>
              </template>
              <span v-else class="yy-muted">-</span>
            </template>
          </a-table-column>
          <a-table-column title="开题报告" :width="130" align="center">
            <template #cell="{ record }">
              <a-tag v-if="record.proposal_download_expired" color="red" size="small">已过期</a-tag>
              <a-link v-else-if="record.has_proposal" class="yy-link-proposal" @click="downloadProposal(record)">下载</a-link>
              <template v-else-if="record.status === 'completed' && !record.download_expired">
                <span v-if="proposalGenerating[record.task_id]" class="yy-generating">
                  <IconLoading spin /> 生成中
                </span>
                <a-button v-else size="mini" type="outline" @click="openGenerate(record, 'proposal')">生成</a-button>
              </template>
              <span v-else class="yy-muted">-</span>
            </template>
          </a-table-column>
        </template>
      </a-table>

      <!-- 分页 -->
      <div v-if="totalPages > 1" class="yy-pager">
        <a-pagination
          :total="total"
          :current="search.page"
          :page-size="search.page_size"
          simple
          @change="onPageChange"
        />
      </div>
    </div>

    <!-- 生成确认弹窗 -->
    <a-modal
      v-model:visible="confirmVisible"
      :title="genType === 'taskbook' ? '确认生成任务书' : '确认生成开题报告'"
      :ok-text="confirmOkText"
      :ok-button-props="{ disabled: confirmDisabled }"
      :confirm-loading="submitting"
      :mask-closable="!submitting"
      :ok-loading="submitting"
      cancel-text="取消"
      @ok="confirmGenerate"
      @cancel="closeGenerate"
    >
      <div v-if="genRow" class="yy-confirm">
        <p class="yy-confirm-line">论文标题：<b>{{ genRow.title }}</b></p>
        <p class="yy-confirm-line">
          将从余额中扣除 <span class="yy-confirm-price">¥{{ unitPrice.toFixed(priceScale) }}</span>
        </p>
        <p v-if="balanceLoaded" class="yy-confirm-balance">
          当前余额：¥{{ balance.toFixed(2) }}
          <span v-if="balanceInsufficient" class="yy-confirm-warn">（余额不足）</span>
        </p>
      </div>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import type { TableRowSelection } from '@arco-design/web-vue'
import type { YouyouPaperListItem } from '@/apis/paper-service/youyou-list'
import { Message } from '@arco-design/web-vue'
import { IconDownload, IconLoading, IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import { getYouyouPaperList } from '@/apis/paper-service/youyou-list'
import {
  downloadYouyouPaper,
  generateYouyouProposal,
  generateYouyouTaskbook,
  getYouyouProposalStatus,
  getYouyouTaskbookStatus
} from '@/apis/paper-service/youyou-paper'
import { useDevice } from '@/hooks'
import { getUserProfile } from '@/views/profile/user/api'

defineOptions({ name: 'OrderListModule' })

const { isMobile } = useDevice()

const productTypes = [
  { value: 'paper_3000', label: '论文3000字' },
  { value: 'paper_5000', label: '论文5000字' },
  { value: 'paper_6000', label: '论文6000字' },
  { value: 'paper_8000', label: '论文8000字' },
  { value: 'paper_10000', label: '论文10000字' },
  { value: 'paper_12000', label: '论文12000字' },
  { value: 'paper_15000', label: '论文15000字' },
  { value: 'paper_20000', label: '论文20000字' },
  { value: 'rewrite_duplicate', label: '降重复率' },
  { value: 'rewrite_aigc', label: '降AIGC' },
  { value: 'rewrite_both', label: '降重+降AIGC' },
  { value: 'polish', label: '润色修改' }
]
const statusOptions = [
  { value: 'pending', label: '排队中' },
  { value: 'processing', label: '生成中' },
  { value: 'completed', label: '已完成' }
]

const search = reactive({
  page: 1,
  page_size: 14,
  product_type: '',
  title: '',
  status: ''
})

const items = ref<YouyouPaperListItem[]>([])
const total = ref(0)
const loading = ref(false)
const syncing = ref(false)
const selectedKeys = ref<string[]>([])
let autoRefreshTimer: ReturnType<typeof setInterval> | null = null

// 每行的“生成中”标记（按 task_id）。供 checkAutoRefresh 与模板使用，需在前面声明。
const taskbookGenerating = reactive<Record<string, boolean>>({})
const proposalGenerating = reactive<Record<string, boolean>>({})

const rowSelection: TableRowSelection = { type: 'checkbox', showCheckedAll: true }

const totalPages = computed(() => Math.ceil(total.value / search.page_size))

async function loadPapers(silent = false) {
  if (!silent) loading.value = true
  try {
    const res = await getYouyouPaperList(
      {
        page: search.page,
        page_size: search.page_size,
        product_type: search.product_type || undefined,
        title: search.title || undefined,
        status: search.status || undefined
      },
      { silent }
    )
    items.value = res.data?.items || []
    total.value = res.data?.total || 0
    checkAutoRefresh()
  } catch {
    /* 拦截器已提示（静默时忽略） */
  } finally {
    if (!silent) loading.value = false
  }
}

// 有未完成任务、或有正在补生成的任务书/开题时，启动 8s 静默自动刷新；全部完成后停止。
function checkAutoRefresh() {
  const hasPending = items.value.some((p) => ['pending', 'processing', 'queued'].includes(p.status))
  const hasGenerating = Object.values(taskbookGenerating).some(Boolean) || Object.values(proposalGenerating).some(Boolean)
  if (hasPending || hasGenerating) {
    if (!autoRefreshTimer) {
      autoRefreshTimer = setInterval(() => loadPapers(true), 8000)
    }
  } else if (autoRefreshTimer) {
    clearInterval(autoRefreshTimer)
    autoRefreshTimer = null
  }
}

function onSearch() {
  search.page = 1
  loadPapers()
}

function onPageChange(page: number) {
  search.page = page
  loadPapers()
}

// ============ 下载 ============
function isDownloadable(p: YouyouPaperListItem) {
  return !p.download_expired && p.has_file
}

async function doDownload(p: YouyouPaperListItem, fileType: '' | 'taskbook' | 'proposal') {
  try {
    await downloadYouyouPaper(p.task_id, fileType)
  } catch (e: any) {
    Message.error(e?.message || '下载失败')
  }
}

function downloadPaper(p: YouyouPaperListItem) {
  doDownload(p, '')
}
function downloadTaskbook(p: YouyouPaperListItem) {
  doDownload(p, 'taskbook')
}
function downloadProposal(p: YouyouPaperListItem) {
  doDownload(p, 'proposal')
}

function handleBatchDownload() {
  if (selectedKeys.value.length === 0) {
    Message.warning('请先选择要下载的记录')
    return
  }
  const selected = items.value.filter((p) => selectedKeys.value.includes(p.task_id))
  const downloadable = selected.filter(isDownloadable)
  if (downloadable.length === 0) {
    const expiredCount = selected.filter((p) => p.download_expired && p.has_file).length
    Message.error(expiredCount > 0 ? `选中的 ${expiredCount} 个文件已过期，无法下载` : '选中的记录中没有可下载的文件')
    return
  }
  Message.info(`开始下载 ${downloadable.length} 个文件...`)
  downloadable.forEach((p, index) => {
    setTimeout(() => downloadPaper(p), index * 500)
  })
}

// 同步状态：本项目状态写回在后端轮询，这里以静默重载列表实现，与 vendor 行为对齐。
async function syncPendingStatus() {
  const need = items.value.filter((p) => ['pending', 'processing', 'queued', 'completed'].includes(p.status))
  if (need.length === 0) {
    Message.info('没有需要同步的任务')
    return
  }
  syncing.value = true
  try {
    await loadPapers(true)
    Message.success('同步完成')
  } finally {
    syncing.value = false
  }
}

// ============ 生成任务书 / 开题报告 ============
type GenType = 'taskbook' | 'proposal'

// 价格配置：prices.taskbook / prices.proposal 为最终单价，scale 为小数位。
const prices = reactive<Record<string, number>>({})
const priceScale = ref(2)

// 当前余额（来自 /user/getUserProfile，与个人中心同源）。
const balance = ref(0)
const balanceLoaded = ref(false)

// 轮询计时器与次数（按 task_id），便于卸载时清理。
const pollTimers: Record<string, ReturnType<typeof setTimeout>> = {}
const POLL_INTERVAL = 3000
const POLL_MAX = 100 // 100 × 3s = 5 分钟，开题/任务书生成耗时较长

// 弹窗状态
const confirmVisible = ref(false)
const genType = ref<GenType>('taskbook')
const genRow = ref<YouyouPaperListItem | null>(null)
const submitting = ref(false)

const unitPrice = computed(() => Number(prices[genType.value]) || 0)
const balanceInsufficient = computed(() => balanceLoaded.value && balance.value < unitPrice.value)
const confirmDisabled = computed(() => submitting.value || balanceInsufficient.value)
const confirmOkText = computed(() => (balanceInsufficient.value ? '余额不足' : '确认生成'))

async function refreshBalance() {
  try {
    const res = await getUserProfile()
    balance.value = Number(res.data?.balance) || 0
    balanceLoaded.value = true
  } catch {
    /* 取不到余额时不阻断生成，仅不展示余额行 */
  }
}

async function openGenerate(row: YouyouPaperListItem, type: GenType) {
  genRow.value = row
  genType.value = type
  confirmVisible.value = true
  // 打开弹窗时刷新一次余额，保证扣费判断基于最新值。
  refreshBalance()
}

function closeGenerate() {
  if (submitting.value) return
  confirmVisible.value = false
  genRow.value = null
}

async function confirmGenerate() {
  const row = genRow.value
  if (!row) return
  if (balanceInsufficient.value) {
    Message.warning('余额不足，请先充值')
    return
  }
  const type = genType.value
  const taskId = row.task_id
  submitting.value = true
  try {
    const res = type === 'taskbook'
      ? await generateYouyouTaskbook(taskId)
      : await generateYouyouProposal(taskId)
    confirmVisible.value = false
    genRow.value = null
    // already=true：后端已存在文件、未扣费，直接刷新列表即可。
    if (res.data?.already) {
      Message.success(type === 'taskbook' ? '任务书已生成' : '开题报告已生成')
      await loadPapers(true)
      return
    }
    Message.success('已提交生成，请稍候...')
    refreshBalance()
    startPoll(taskId, type)
  } catch {
    // 非静默 HTTP 请求失败已由统一拦截器提示。
  } finally {
    submitting.value = false
  }
}

function startPoll(taskId: string, type: GenType) {
  const flags = type === 'taskbook' ? taskbookGenerating : proposalGenerating
  flags[taskId] = true
  let attempt = 0

  const tick = async () => {
    attempt++
    try {
      const res = type === 'taskbook'
        ? await getYouyouTaskbookStatus(taskId)
        : await getYouyouProposalStatus(taskId)
      const done = type === 'taskbook' ? res.data?.has_task_book : res.data?.has_proposal
      if (done) {
        flags[taskId] = false
        delete pollTimers[taskId]
        await loadPapers(true)
        Message.success(type === 'taskbook' ? '任务书生成完成' : '开题报告生成完成')
        return
      }
      // 仍在生成、或未达上限：继续轮询。
      if (res.data?.generating || attempt < POLL_MAX) {
        pollTimers[taskId] = setTimeout(tick, POLL_INTERVAL)
        return
      }
      // 既未完成、也未在生成、且已到上限：视为失败。
      flags[taskId] = false
      delete pollTimers[taskId]
      Message.error(res.data?.message || (type === 'taskbook' ? '任务书生成失败' : '开题报告生成失败'))
    } catch {
      // 网络抖动：在上限内继续重试。
      if (attempt < POLL_MAX) {
        pollTimers[taskId] = setTimeout(tick, POLL_INTERVAL)
      } else {
        flags[taskId] = false
        delete pollTimers[taskId]
      }
    }
  }

  pollTimers[taskId] = setTimeout(tick, POLL_INTERVAL)
}

// ============ 展示 ============
function statusText(s: string) {
  return ({ pending: '排队中', queued: '排队中', processing: '生成中', completed: '已完成', failed: '已退款' } as Record<string, string>)[s] || s
}
function statusColor(s: string) {
  return ({ pending: 'gray', queued: 'gray', processing: 'orange', completed: 'green', failed: 'red' } as Record<string, string>)[s] || 'gray'
}
function formatDateTime(dateStr: string) {
  if (!dateStr) return '-'
  const date = new Date(dateStr.replace(' ', 'T'))
  if (Number.isNaN(date.getTime())) return dateStr
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

onMounted(async () => {
  try {
    const res = await getYouyouRuntimeConfig()
    if (res.data) {
      Object.assign(prices, res.data.prices || {})
      priceScale.value = Number(res.data.scale) || 2
    }
  } catch {
    /* 拦截器已提示 */
  }
  loadPapers()
})
onBeforeUnmount(() => {
  if (autoRefreshTimer) {
    clearInterval(autoRefreshTimer)
    autoRefreshTimer = null
  }
  Object.values(pollTimers).forEach((t) => clearTimeout(t))
})
</script>

<style scoped lang="scss">
.yy-module {
  display: flex;
  flex-direction: column;
  gap: 16px;
  width: 100%;
  max-width: 1280px;
  margin: 0 auto;
}

/* ---------- 模块标题 ---------- */
.yy-header {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.yy-title {
  margin: 0;
  font-size: 1.375rem;
  font-weight: 600;
  line-height: 1.4;
  color: var(--color-text-1);
}

.yy-subtitle {
  margin: 0;
  line-height: 1.6;
  color: var(--color-text-3);
}

/* ---------- 筛选 / 工具栏 ---------- */
.yy-filterbar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  padding: 16px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-filter-select {
  width: 180px;
}

.yy-filter-search {
  width: 260px;
}

.yy-toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-meta-hint {
  color: var(--color-text-3);

  b {
    color: rgb(var(--primary-6));
  }
}

.yy-meta-hint--accent {
  padding: 2px 8px;
  color: rgb(var(--purple-6));
  background: var(--color-fill-2);
  border-radius: 6px;
}

/* ---------- 区块 ---------- */
.yy-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

/* ---------- 表格 ---------- */
.gi_table :deep(.arco-table-th) {
  font-weight: 600;
  background: var(--color-fill-2);
}

.yy-price {
  font-weight: 600;
  color: rgb(var(--danger-6));
}

.yy-muted {
  color: var(--color-text-4);
}

.yy-link-proposal {
  color: rgb(var(--purple-6));
}

.yy-generating {
  display: inline-flex;
  gap: 4px;
  align-items: center;
  color: rgb(var(--orange-6));
}

.yy-pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}

/* ---------- 生成确认弹窗 ---------- */
.yy-confirm {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.yy-confirm-line {
  margin: 0;
  color: var(--color-text-2);

  b {
    color: var(--color-text-1);
  }
}

.yy-confirm-price {
  font-weight: 600;
  color: rgb(var(--orange-6));
}

.yy-confirm-balance {
  margin: 0;
  color: var(--color-text-3);
}

.yy-confirm-warn {
  color: rgb(var(--danger-6));
}

/* ---------- 响应式 ---------- */
@media (width <= 768px) {
  .yy-filterbar {
    flex-direction: column;
  }

  .yy-filter-select,
  .yy-filter-search {
    width: 100%;
  }

  .yy-toolbar {
    flex-direction: column;
    align-items: stretch;
  }
}

.yy-module.is-mobile {
  .yy-filterbar {
    flex-direction: column;
  }

  .yy-filter-select,
  .yy-filter-search {
    width: 100%;
  }
}
</style>
