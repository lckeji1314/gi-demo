<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">论文排版</h2>
      <p class="yy-subtitle">上传论文文件，选择排版模板，一键完成专业格式排版，支持通用标准模板与自定义模板。</p>
    </header>

    <!-- 文件上传 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">上传论文文件 <span class="yy-req">*</span></h3>
      </div>
      <div
        class="yy-dropzone"
        :class="{ 'is-active': dragover, 'is-picked': !!file }"
        role="button"
        tabindex="0"
        @click="pickFile"
        @keydown.enter.prevent="pickFile"
        @keydown.space.prevent="pickFile"
        @dragover.prevent="dragover = true"
        @dragleave.prevent="dragover = false"
        @drop.prevent="onDrop"
      >
        <template v-if="!file">
          <IconUpload :size="28" class="yy-dropzone-icon" />
          <div class="yy-dropzone-title">点击或拖拽上传论文文件</div>
          <div class="yy-dropzone-tip">仅支持 DOCX 格式（DOC 请先在 Word 中转换为 DOCX）</div>
        </template>
        <template v-else>
          <IconCheckCircleFill :size="28" class="yy-dropzone-icon is-ok" />
          <div class="yy-dropzone-title">{{ file.name }}</div>
          <div class="yy-dropzone-tip">点击更换文件</div>
        </template>
      </div>
      <input ref="fileInput" type="file" accept=".docx" class="yy-hidden-input" @change="onFileInput">
    </section>

    <!-- 模板选择 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">选择排版模板</h3>
      </div>
      <div class="yy-tiles">
        <button
          type="button"
          class="yy-tile"
          :class="{ 'is-active': !useCustomTemplate }"
          :aria-pressed="!useCustomTemplate"
          @click="chooseStandard"
        >
          <span class="yy-tile-head">
            <IconFile class="yy-tile-icon" />
            <span class="yy-tile-label">通用标准模板</span>
          </span>
          <span class="yy-tile-desc">系统默认排版格式</span>
        </button>
        <button
          type="button"
          class="yy-tile"
          :class="{ 'is-active': useCustomTemplate }"
          :aria-pressed="useCustomTemplate"
          @click="openTemplateDialog"
        >
          <span class="yy-tile-head">
            <IconApps class="yy-tile-icon" />
            <span class="yy-tile-label">自定义模板</span>
          </span>
          <span class="yy-tile-desc yy-ellipsis">{{ selectedTemplate ? selectedTemplate.name : '点击选择模板' }}</span>
        </button>
      </div>
    </section>

    <!-- 费用 + 提交 -->
    <section class="yy-section">
      <div class="yy-costbar">
        <div class="yy-cost">
          <span class="yy-cost-label">预估费用</span>
          <span class="yy-cost-amount">¥{{ price.toFixed(priceScale) }}</span>
        </div>
        <a-button
          type="primary"
          size="large"
          class="yy-submit"
          :loading="submitting"
          :disabled="!file"
          @click="submit"
        >
          {{ submitting ? '正在提交...' : '开始排版' }}
        </a-button>
      </div>
    </section>

    <!-- 排版记录 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">排版记录</h3>
        <div class="yy-head-actions">
          <span class="yy-meta-hint">下载链接 24 小时后过期</span>
          <a-button size="small" :loading="historyLoading" @click="fetchHistory">
            <template #icon><IconRefresh /></template>刷新
          </a-button>
        </div>
      </div>

      <a-spin :loading="historyLoading" class="yy-spin">
        <a-empty v-if="!history.length" description="暂无排版记录，提交首个排版任务后将显示在这里" />

        <div v-else class="yy-tasks">
          <div v-for="task in history" :key="task.task_id" class="yy-task">
            <div class="yy-task-head">
              <div class="yy-task-meta">
                <div class="yy-task-name">{{ task.title || '论文排版' }}</div>
                <div class="yy-task-mode">{{ templateNameOf(task) }} · {{ formatTime(task.create_time) }}</div>
              </div>
              <div class="yy-task-actions">
                <a-tag v-if="isProcessing(task)" color="orange" size="small">
                  <template #icon><IconLoading /></template>排版中
                </a-tag>
                <a-tag v-else-if="task.status === 'completed' && !isExpired(task)" color="green" size="small">已完成</a-tag>
                <a-tag v-else-if="task.status === 'completed' && isExpired(task)" color="gray" size="small">下载链接已过期</a-tag>
                <a-tag v-else-if="task.status === 'failed'" color="red" size="small">排版失败，已退款</a-tag>

                <a-button
                  v-if="task.status === 'completed' && !isExpired(task)"
                  type="primary"
                  size="small"
                  @click="download(task.task_id)"
                >
                  <template #icon><IconDownload /></template>下载
                </a-button>

                <a-popconfirm
                  v-if="task.status === 'failed'"
                  content="确定要删除这条记录吗？"
                  type="warning"
                  @ok="remove(task.task_id)"
                >
                  <a-button type="text" status="danger" size="small">
                    <template #icon><IconDelete /></template>
                  </a-button>
                </a-popconfirm>
              </div>
            </div>

            <a-progress
              :percent="progressOf(task) / 100"
              :status="task.status === 'completed' ? 'success' : (task.status === 'failed' ? 'danger' : 'normal')"
            />
          </div>
        </div>
      </a-spin>
    </section>

    <!-- 自定义模板选择 / 管理对话框 -->
    <TemplatePickerDialog
      v-model:visible="templateDialogVisible"
      :selected-id="selectedTemplate ? String(selectedTemplate.id) : ''"
      @pick="onTemplatePick"
    />
  </div>
</template>

<script setup lang="ts">
import type { YouyouFormatHistoryRow } from '@/apis/paper-service/youyou-format'
import type { YouyouTemplate } from '@/apis/paper-service/youyou-template'
import { Message } from '@arco-design/web-vue'
import {
  IconApps,
  IconCheckCircleFill,
  IconDelete,
  IconFile,
  IconLoading,
  IconRefresh,
  IconUpload
} from '@arco-design/web-vue/es/icon'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import {
  deleteYouyouFormatTask,
  downloadYouyouFormat,
  getYouyouFormatHistory,
  getYouyouFormatStatus,
  submitYouyouFormat
} from '@/apis/paper-service/youyou-format'
import { useDevice } from '@/hooks'
import { formatYouyouTime as formatTime } from './common/format'
import TemplatePickerDialog from './template/TemplatePickerDialog.vue'

defineOptions({ name: 'FormatModule' })

const { isMobile } = useDevice()

// ============ 文件上传 ============
const fileInput = ref<HTMLInputElement | null>(null)
const file = ref<File | null>(null)
const dragover = ref(false)

function pickFile() {
  fileInput.value?.click()
}

function acceptFile(f: File | undefined | null) {
  if (!f) return
  if (!f.name.toLowerCase().endsWith('.docx')) {
    Message.error('只支持 .docx 格式的文件')
    return
  }
  file.value = f
}

function onFileInput(e: Event) {
  acceptFile((e.target as HTMLInputElement).files?.[0])
}

function onDrop(e: DragEvent) {
  dragover.value = false
  acceptFile(e.dataTransfer?.files?.[0])
}

// ============ 价格（prices.format 已是最终单价，FLAT 计费） ============
const runtimePrices = ref<Record<string, number>>({})
const priceScale = ref(2)
const price = computed(() => {
  const unit = Number(runtimePrices.value?.format) || 0
  return unit > 0 ? unit : 0
})

// ============ 模板选择 ============
const useCustomTemplate = ref(false)
const selectedTemplate = ref<YouyouTemplate | null>(null)
const templateDialogVisible = ref(false)

function chooseStandard() {
  useCustomTemplate.value = false
  selectedTemplate.value = null
}

function openTemplateDialog() {
  useCustomTemplate.value = true
  templateDialogVisible.value = true
}

function onTemplatePick(t: YouyouTemplate) {
  selectedTemplate.value = t
  useCustomTemplate.value = true
  Message.success(`已选择模板：${t.name}`)
}

// ============ 提交 + 轮询 ============
const submitting = ref(false)
const history = ref<YouyouFormatHistoryRow[]>([])
const historyLoading = ref(false)

async function submit() {
  if (!file.value) {
    Message.error('请选择要排版的论文文件')
    return
  }
  submitting.value = true
  try {
    const templateId = useCustomTemplate.value && selectedTemplate.value ? selectedTemplate.value.id : undefined
    const templateName = useCustomTemplate.value && selectedTemplate.value ? selectedTemplate.value.name : '通用标准模板'
    const res: any = await submitYouyouFormat(file.value, templateId, templateName)
    const taskId = res.data?.task_id
    if (!taskId) {
      Message.error('未获取到任务ID')
      return
    }
    Message.success('任务已提交')
    file.value = null
    if (fileInput.value) fileInput.value.value = ''
    await fetchHistory()
    startPolling(taskId)
  } catch {
    /* 拦截器已提示 */
  } finally {
    submitting.value = false
  }
}

// 每个任务最多轮询 60 次（约 10 分钟），每 10s 一次（镜像 vendor startTaskPolling）。
const pollTimers = new Map<string, ReturnType<typeof setTimeout>>()

function clearTimer(taskId: string) {
  const t = pollTimers.get(taskId)
  if (t) {
    clearTimeout(t)
    pollTimers.delete(taskId)
  }
}

function startPolling(taskId: string) {
  clearTimer(taskId)
  let attempts = 0
  const poll = async () => {
    if (attempts++ > 60) {
      clearTimer(taskId)
      return
    }
    try {
      const res: any = await getYouyouFormatStatus(taskId)
      const data = res.data || {}
      const row = history.value.find((x) => x.task_id === taskId)
      if (row) {
        row.status = data.status || row.status
        if (data.progress !== undefined) (row as any).progress = Number(data.progress) || 0
      }
      if (data.status === 'completed') {
        Message.success('排版完成')
        clearTimer(taskId)
        await fetchHistory()
        return
      }
      if (data.status === 'failed') {
        clearTimer(taskId)
        await fetchHistory()
        return
      }
    } catch {
      /* 忽略单次轮询失败，继续重试 */
    }
    pollTimers.set(taskId, setTimeout(poll, 10000))
  }
  poll()
}

// ============ 下载 ============
async function download(taskId: string) {
  try {
    await downloadYouyouFormat(taskId)
  } catch (e: any) {
    Message.error(e?.message || '下载失败')
  }
}

// ============ 删除 ============
async function remove(taskId: string) {
  try {
    await deleteYouyouFormatTask(taskId)
    Message.success('删除成功')
    clearTimer(taskId)
    history.value = history.value.filter((x) => x.task_id !== taskId)
  } catch {
    /* 拦截器已提示 */
  }
}

// ============ 历史记录 ============
async function fetchHistory() {
  historyLoading.value = true
  try {
    const res = await getYouyouFormatHistory({ page: 1, pageSize: 100 })
    history.value = res.data?.records || []
    // 未过期且仍在处理中的任务恢复轮询。
    history.value.forEach((task) => {
      if (!isExpired(task) && isProcessing(task)) startPolling(task.task_id)
    })
  } catch {
    /* 拦截器已提示 */
  } finally {
    historyLoading.value = false
  }
}

onMounted(async () => {
  try {
    const res = await getYouyouRuntimeConfig()
    if (res.data) {
      runtimePrices.value = res.data.prices || {}
      priceScale.value = Number(res.data.scale) || 2
    }
  } catch {
    /* 拦截器已提示 */
  }
  fetchHistory()
})

onUnmounted(() => {
  pollTimers.forEach((t) => clearTimeout(t))
  pollTimers.clear()
})

// ============ 展示辅助 ============
function templateNameOf(task: YouyouFormatHistoryRow) {
  return task.ext_json?.template_name || '通用标准模板'
}

function isExpired(task: YouyouFormatHistoryRow) {
  return Number(task.download_expired) === 1
}

function isProcessing(task: YouyouFormatHistoryRow) {
  return task.status === 'processing' || task.status === 'pending'
}

function progressOf(task: YouyouFormatHistoryRow) {
  if (task.status === 'completed' || task.status === 'failed') return 100
  return Number((task as any).progress) || 10
}
</script>

<style scoped lang="scss">
.yy-module {
  display: flex;
  flex-direction: column;
  gap: 24px;
  width: 100%;
  max-width: 1100px;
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

/* ---------- 区块 ---------- */
.yy-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.yy-section-head {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-section-title {
  margin: 0;
  font-size: 1rem;
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-req {
  color: rgb(var(--danger-6));
}

.yy-head-actions {
  display: flex;
  gap: 12px;
  align-items: center;
}

.yy-meta-hint {
  color: var(--color-text-3);
}

.yy-spin {
  width: 100%;
}

/* ---------- 文档上传 ---------- */
.yy-dropzone {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
  padding: 32px 16px;
  text-align: center;
  cursor: pointer;
  background: var(--color-fill-1);
  border: 2px dashed var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.15s ease-out, background-color 0.15s ease-out;

  &:hover {
    background: var(--color-fill-2);
    border-color: rgb(var(--primary-5));
  }

  &:focus-visible {
    outline: 2px solid rgb(var(--primary-6));
    outline-offset: 2px;
  }

  &.is-active {
    background: rgb(var(--primary-1));
    border-color: rgb(var(--primary-6));
  }

  &.is-picked {
    background: var(--color-fill-2);
    border-color: rgb(var(--success-6));
  }
}

.yy-dropzone-icon {
  color: rgb(var(--primary-6));

  &.is-ok {
    color: rgb(var(--success-6));
  }
}

.yy-dropzone-title {
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-dropzone-tip {
  line-height: 1.6;
  color: var(--color-text-3);
}

.yy-hidden-input {
  display: none;
}

/* ---------- 模板磁贴 ---------- */
.yy-tiles {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 12px;
}

.yy-tile {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  text-align: left;
  cursor: pointer;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.15s ease-out, background-color 0.15s ease-out;

  &:hover {
    border-color: rgb(var(--primary-4));
  }

  &:focus-visible {
    outline: 2px solid rgb(var(--primary-6));
    outline-offset: 2px;
  }

  &.is-active {
    background: rgb(var(--primary-1));
    border-color: rgb(var(--primary-6));
  }
}

.yy-tile-head {
  display: flex;
  gap: 8px;
  align-items: center;
}

.yy-tile-icon {
  color: rgb(var(--primary-6));
}

.yy-tile-label {
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-tile-desc {
  line-height: 1.6;
  color: var(--color-text-3);
}

.yy-ellipsis {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* ---------- 费用 + 提交 ---------- */
.yy-costbar {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  padding: 16px 20px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 12px;
}

.yy-cost {
  display: flex;
  gap: 10px;
  align-items: baseline;
}

.yy-cost-label {
  color: var(--color-text-3);
}

.yy-cost-amount {
  font-size: 1.5rem;
  font-weight: 600;
  line-height: 1.2;
  color: rgb(var(--danger-6));
}

.yy-submit {
  min-width: 140px;
}

/* ---------- 任务列表 ---------- */
.yy-tasks {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.yy-task {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-task-head {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  justify-content: space-between;
}

.yy-task-meta {
  min-width: 0;
}

.yy-task-name {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 600;
  color: var(--color-text-1);
  white-space: nowrap;
}

.yy-task-mode {
  margin-top: 4px;
  color: var(--color-text-3);
}

.yy-task-actions {
  display: flex;
  flex-shrink: 0;
  gap: 8px;
  align-items: center;
}

/* ---------- 响应式 ---------- */
.yy-module.is-mobile {
  gap: 20px;

  .yy-tiles {
    grid-template-columns: 1fr;
  }

  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }

  .yy-task-head {
    flex-direction: column;
    align-items: flex-start;
  }
}

@media (width <= 768px) {
  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }
}

@media (prefers-reduced-motion: reduce) {
  .yy-tile,
  .yy-dropzone {
    transition: none;
  }
}
</style>
