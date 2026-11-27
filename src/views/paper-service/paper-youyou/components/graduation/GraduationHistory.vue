<script setup lang="ts">
import type { GraduationHistoryRow, GraduationStatus } from '@/apis/paper-service/youyou-graduation'
import { Message } from '@arco-design/web-vue'
import { IconDownload, IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { downloadGraduationFile, getGraduationHistory, getGraduationStatus } from '@/apis/paper-service/youyou-graduation'
import { useDevice } from '@/hooks'

const props = defineProps<{ newTask: GraduationHistoryRow | null, priceScale: number }>()
const { isMobile } = useDevice()
const records = ref<GraduationHistoryRow[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 10
const loading = ref(false)
const historyError = ref('')
const selected = ref<GraduationHistoryRow | null>(null)
const status = ref<GraduationStatus | null>(null)
const statusLoading = ref(false)
const statusError = ref('')
const downloading = ref('')
let disposed = false
let historyVersion = 0
let statusVersion = 0
let statusTimer: ReturnType<typeof setTimeout> | undefined
let historyTimer: ReturnType<typeof setTimeout> | undefined

const activeStatus = computed<GraduationStatus>(() => ({
  ...selected.value,
  ...status.value,
  expired: Boolean(selected.value?.expired || selected.value?.download_expired || status.value?.expired || status.value?.download_expired)
}))
const expired = computed(() => Boolean(activeStatus.value.expired || activeStatus.value.download_expired))
const failed = computed(() => isFailed(activeStatus.value))
const codeDone = computed(() => activeStatus.value.has_zip || activeStatus.value.stage === 'done')

function isFailed(item: GraduationStatus) {
  return item.status === 'failed' || item.stage === 'failed' || item.paper_status === 'failed'
}

function isCompleted(item: GraduationStatus) {
  return Boolean(item.paper_done || item.status === 'completed')
}

function isFinished(item: GraduationStatus) {
  return Boolean(item.expired || item.download_expired || isFailed(item) || isCompleted(item))
}

function statusText(item: GraduationStatus) {
  if (item.expired || item.download_expired) return '文件已过期'
  if (isFailed(item)) return item.refunded ? '失败，已退款' : '生成失败'
  if (isCompleted(item)) return '已完成'
  if (item.status === 'uncertain' || item.status === 'submission_unknown' || item.stage === 'submission_unknown' || item.stage === 'submitting') return '订单确认中'
  if (item.stage === 'done' || item.has_zip) return '论文生成中'
  if (item.stage === 'pending' || item.status === 'pending') return '排队中'
  return '生成中'
}

function statusColor(item: GraduationStatus) {
  if (item.expired || item.download_expired) return 'gray'
  if (isFailed(item)) return 'red'
  if (isCompleted(item)) return 'green'
  return 'arcoblue'
}

function formatPrice(value: string | number) {
  const amount = Number(value)
  return Number.isFinite(amount) ? amount.toFixed(props.priceScale) : '--'
}

async function loadHistory(quiet = false) {
  const version = ++historyVersion
  clearTimeout(historyTimer)
  if (!quiet) loading.value = true
  historyError.value = ''
  try {
    const res = await getGraduationHistory({ page: page.value, pageSize })
    if (disposed || version !== historyVersion) return
    records.value = res.data.records || []
    total.value = res.data.total || 0
    const updated = records.value.find((item) => item.task_id === selected.value?.task_id)
    if (updated && isCompleted(updated)) {
      clearTimeout(statusTimer)
      statusVersion++
      selected.value = updated
      status.value = null
      statusError.value = ''
      statusLoading.value = false
    }
    if (!selected.value) {
      const pending = records.value.find((item) => !isFinished(item))
      if (pending) selectTask(pending)
    }
  } catch (err) {
    if (!disposed && version === historyVersion) historyError.value = err instanceof Error ? err.message : '历史记录加载失败'
  } finally {
    if (!disposed && version === historyVersion) {
      loading.value = false
      if (records.value.some((item) => !isFinished(item))) historyTimer = setTimeout(() => loadHistory(true), 30000)
    }
  }
}

function selectTask(item: GraduationHistoryRow) {
  if (isCompleted(item)) return
  clearTimeout(statusTimer)
  statusVersion++
  selected.value = item
  status.value = null
  statusError.value = ''
  refreshStatus()
}

async function refreshStatus() {
  if (!selected.value || isCompleted(activeStatus.value)) return
  clearTimeout(statusTimer)
  const version = ++statusVersion
  const taskId = selected.value.task_id
  statusLoading.value = true
  statusError.value = ''
  let shouldPoll = true
  try {
    const res = await getGraduationStatus(taskId)
    if (disposed || version !== statusVersion) return
    status.value = res.data
    shouldPoll = !isFinished(activeStatus.value)
    records.value = records.value.map((item) => item.task_id === taskId ? { ...item, ...res.data, expired: Boolean(item.expired || res.data.expired) } : item)
    if (!shouldPoll) loadHistory(true)
  } catch (err) {
    if (!disposed && version === statusVersion) statusError.value = err instanceof Error ? err.message : '进度查询失败'
  } finally {
    if (!disposed && version === statusVersion) {
      statusLoading.value = false
      if (shouldPoll) statusTimer = setTimeout(refreshStatus, statusError.value ? 20000 : 10000)
    }
  }
}

async function refreshAll() {
  await loadHistory()
  if (selected.value) await refreshStatus()
}

async function download(item: GraduationHistoryRow, type: 'zip' | 'paper') {
  if (downloading.value) return
  const availability = selected.value?.task_id === item.task_id ? activeStatus.value : item
  if (availability.expired || availability.download_expired) {
    Message.warning('文件已过期')
    return
  }
  downloading.value = `${item.task_id}:${type}`
  try {
    await downloadGraduationFile(item.task_id, type)
  } catch (err) {
    Message.error(err instanceof Error ? err.message : '下载失败')
  } finally {
    downloading.value = ''
  }
}

watch(page, () => loadHistory())
watch(() => props.newTask, (task) => {
  if (!task) return
  selectTask(task)
  if (page.value !== 1) page.value = 1
  else loadHistory()
})
onMounted(() => loadHistory())
onBeforeUnmount(() => {
  disposed = true
  historyVersion++
  statusVersion++
  clearTimeout(statusTimer)
  clearTimeout(historyTimer)
})
</script>

<template>
  <div class="grad-history">
    <section v-if="selected && !isCompleted(activeStatus)" class="grad-progress" aria-label="毕业设计生成进度" aria-live="polite">
      <div class="progress-heading">
        <div class="progress-title">
          <h3>{{ selected.title }}</h3>
          <span class="muted">{{ selected.create_time }}</span>
        </div>
        <a-tag :color="statusColor(activeStatus)">{{ statusText(activeStatus) }}</a-tag>
      </div>
      <div class="progress-stages">
        <div class="progress-stage">
          <span>{{ selected.category === 'empirical' ? '数据与分析脚本' : '源码与系统截图' }}</span>
          <a-tag :color="codeDone ? 'green' : failed ? 'red' : 'arcoblue'">{{ codeDone ? '已完成' : failed ? '已停止' : '生成中' }}</a-tag>
        </div>
        <div class="progress-stage">
          <span>毕业论文</span>
          <a-tag :color="activeStatus.paper_done ? 'green' : failed ? 'red' : codeDone ? 'arcoblue' : 'gray'">
            {{ activeStatus.paper_done ? '已完成' : failed ? '已停止' : codeDone ? '生成中' : '等待项目完成' }}
          </a-tag>
        </div>
      </div>
      <p v-if="activeStatus.detail" class="progress-detail" :class="{ danger: failed }">{{ activeStatus.detail }}</p>
      <p v-if="activeStatus.paper_detail" class="progress-detail">{{ activeStatus.paper_detail }}</p>
      <p v-if="activeStatus.paper_error" class="progress-detail danger">{{ activeStatus.paper_error }}</p>
      <a-alert v-if="statusError" type="warning" class="status-error">
        {{ statusError }}
        <template #action><a-link @click="refreshStatus">重试</a-link></template>
      </a-alert>
      <div class="progress-footer">
        <span class="muted">{{ expired ? '交付文件已过期' : `已生成 ${activeStatus.file_count || 0} 个项目文件` }}</span>
        <a-space wrap>
          <a-button
            v-if="activeStatus.has_zip && !expired"
            :loading="downloading === `${selected.task_id}:zip`"
            @click="download(selected, 'zip')"
          >
            <template #icon><IconDownload /></template>下载交付包
          </a-button>
          <a-button
            v-if="activeStatus.paper_done && !expired"
            type="primary"
            :loading="downloading === `${selected.task_id}:paper`"
            @click="download(selected, 'paper')"
          >
            <template #icon><IconDownload /></template>下载论文
          </a-button>
        </a-space>
      </div>
    </section>

    <div class="history-heading">
      <h3>生成记录 <span class="muted">{{ total }}</span></h3>
      <a-button :loading="loading || statusLoading" @click="refreshAll"><template #icon><IconRefresh /></template>刷新</a-button>
    </div>
    <a-alert v-if="historyError" type="error" class="status-error">
      {{ historyError }}
      <template #action><a-link @click="loadHistory()">重试</a-link></template>
    </a-alert>
    <a-table v-if="!isMobile" :data="records" :loading="loading" :pagination="false" :bordered="false" :scroll="{ x: 1040 }" row-key="task_id">
      <template #columns>
        <a-table-column title="毕设题目" :width="260">
          <template #cell="{ record }">
            <span v-if="isCompleted(record)" class="history-title">{{ record.title || '未命名毕业设计' }}</span>
            <a-link v-else class="history-title" @click="selectTask(record)">{{ record.title || '未命名毕业设计' }}</a-link>
          </template>
        </a-table-column>
        <a-table-column title="类型" :width="110">
          <template #cell="{ record }">{{ record.category === 'empirical' ? '实证分析类' : '计算机类' }}</template>
        </a-table-column>
        <a-table-column title="状态" :width="130">
          <template #cell="{ record }"><a-tag :color="statusColor(record)">{{ statusText(record) }}</a-tag></template>
        </a-table-column>
        <a-table-column title="费用" :width="100">
          <template #cell="{ record }">¥{{ formatPrice(record.final_price) }}</template>
        </a-table-column>
        <a-table-column title="创建时间" data-index="create_time" :width="170" />
        <a-table-column title="操作" :width="170">
          <template #cell="{ record }">
            <a-space wrap>
              <a-link v-if="!isCompleted(record)" @click="selectTask(record)">进度</a-link>
              <a-link v-if="record.has_zip && !record.expired && !record.download_expired" :loading="downloading === `${record.task_id}:zip`" @click="download(record, 'zip')">交付包</a-link>
              <a-link v-if="record.paper_done && !record.expired && !record.download_expired" :loading="downloading === `${record.task_id}:paper`" @click="download(record, 'paper')">论文</a-link>
            </a-space>
          </template>
        </a-table-column>
      </template>
      <template #empty><a-empty description="暂无毕业设计记录" /></template>
    </a-table>
    <a-spin v-else :loading="loading" class="history-mobile">
      <a-empty v-if="!records.length" description="暂无毕业设计记录" />
      <article v-for="record in records" :key="record.task_id" class="history-row">
        <div class="history-row-heading">
          <span v-if="isCompleted(record)" class="history-title">{{ record.title || '未命名毕业设计' }}</span>
          <a-link v-else class="history-title" @click="selectTask(record)">{{ record.title || '未命名毕业设计' }}</a-link>
          <a-tag :color="statusColor(record)">{{ statusText(record) }}</a-tag>
        </div>
        <div class="history-row-meta"><span>{{ record.create_time }}</span><span>¥{{ formatPrice(record.final_price) }}</span></div>
        <a-space wrap>
          <a-button v-if="!isCompleted(record)" size="small" @click="selectTask(record)">查看进度</a-button>
          <a-button v-if="record.has_zip && !record.expired && !record.download_expired" size="small" :loading="downloading === `${record.task_id}:zip`" @click="download(record, 'zip')"><template #icon><IconDownload /></template>交付包</a-button>
          <a-button v-if="record.paper_done && !record.expired && !record.download_expired" size="small" :loading="downloading === `${record.task_id}:paper`" @click="download(record, 'paper')"><template #icon><IconDownload /></template>论文</a-button>
        </a-space>
      </article>
    </a-spin>
    <a-pagination v-if="total > pageSize" v-model:current="page" :total="total" :page-size="pageSize" :simple="isMobile" class="history-pagination" />
  </div>
</template>

<style scoped lang="scss">
.grad-history {
  min-width: 0;
}

.grad-progress {
  padding-bottom: 24px;
  margin-bottom: 24px;
  border-bottom: 1px solid var(--color-border-2);
}

.progress-heading,
.progress-footer,
.history-heading,
.history-row-heading,
.history-row-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--color-text-1);
}

.progress-title {
  flex: 1;
  min-width: 160px;
  overflow-wrap: anywhere;

  h3 {
    margin-bottom: 8px;
    line-height: 1.6;
  }
}

.muted,
.history-row-meta {
  font-size: 12px;
  color: var(--color-text-3);
}

.progress-stages {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 24px;
  padding: 20px 0;
}

.progress-stage {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 12px;
  border-bottom: 2px solid var(--color-border-2);
}

.progress-detail {
  margin: 0 0 16px;
  line-height: 1.7;
  color: var(--color-text-2);
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.danger {
  color: rgb(var(--danger-6));
}

.status-error,
.history-heading {
  margin-bottom: 16px;
}

.history-title {
  max-width: 100%;
  line-height: 1.6;
  text-align: left;
  overflow-wrap: anywhere;
  white-space: normal;
}

.history-mobile {
  display: block;
  width: 100%;
}

.history-row {
  padding: 16px 0;
  border-bottom: 1px solid var(--color-border-2);
}

.history-row-heading {
  align-items: flex-start;

  .history-title {
    flex: 1;
    min-width: 140px;
  }
}

.history-row-meta {
  margin: 12px 0;
}

.history-pagination {
  justify-content: flex-end;
  margin-top: 20px;
}

@media (width <= 767px) {
  .progress-stages {
    grid-template-columns: minmax(0, 1fr);
    gap: 12px;
  }
}
</style>
