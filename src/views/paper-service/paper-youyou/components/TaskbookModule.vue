<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">任务书生成</h2>
      <p class="yy-subtitle">根据论文标题或内容，智能生成专业的毕业设计任务书。</p>
    </header>

    <!-- 模式选择 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">选择模式</h3>
      </div>
      <div class="yy-tiles">
        <button
          type="button"
          class="yy-tile"
          :class="{ 'is-active': mode === 'title' }"
          :aria-pressed="mode === 'title'"
          @click="mode = 'title'"
        >
          <span class="yy-tile-head">
            <IconEdit class="yy-tile-icon" />
            <span class="yy-tile-label">输入标题生成</span>
          </span>
          <span class="yy-tile-desc">根据论文标题智能生成任务书</span>
        </button>
        <button
          type="button"
          class="yy-tile"
          :class="{ 'is-active': mode === 'file' }"
          :aria-pressed="mode === 'file'"
          @click="mode = 'file'"
        >
          <span class="yy-tile-head">
            <IconFile class="yy-tile-icon" />
            <span class="yy-tile-label">上传文件生成</span>
          </span>
          <span class="yy-tile-desc">根据论文内容精准生成任务书</span>
        </button>
      </div>
    </section>

    <!-- 输入区域 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">{{ mode === 'title' ? '论文标题' : '上传论文文件' }}</h3>
      </div>

      <!-- 输入标题模式 -->
      <a-form v-if="mode === 'title'" :model="form" layout="vertical">
        <a-form-item field="title" hide-label>
          <a-input
            v-model="form.title"
            placeholder="请输入您的论文标题，例如：新媒体时代大学生阅读习惯变化及引导策略研究"
            allow-clear
          />
          <template #help>系统将自动识别学科类型，生成专业的任务书</template>
        </a-form-item>
      </a-form>

      <!-- 上传文件模式 -->
      <div v-else class="yy-input-doc">
        <a-upload
          v-if="!uploadFile"
          :auto-upload="false"
          :show-file-list="false"
          :limit="1"
          accept=".docx"
          draggable
          @change="onFileChange"
        >
          <template #upload-button>
            <div class="yy-dropzone">
              <IconUpload :size="28" class="yy-dropzone-icon" />
              <div class="yy-dropzone-title">点击上传论文文件</div>
              <div class="yy-dropzone-tip">点击或拖拽上传 · 仅支持 DOCX 格式 · 最大 10MB</div>
              <a-button type="primary">选择文件</a-button>
            </div>
          </template>
        </a-upload>

        <div v-else class="yy-file-card">
          <div class="yy-file-head">
            <div class="yy-file-info">
              <div class="yy-file-icon"><IconFile :size="20" /></div>
              <div class="yy-file-meta">
                <div class="yy-file-name">{{ uploadFile.name }}</div>
                <div class="yy-file-size">{{ (uploadFile.size / 1024).toFixed(1) }} KB</div>
              </div>
            </div>
            <a-upload
              :auto-upload="false"
              :show-file-list="false"
              :limit="1"
              accept=".docx"
              @change="onFileChange"
            >
              <template #upload-button>
                <a-button size="small">更换文件</a-button>
              </template>
            </a-upload>
          </div>
          <div class="yy-file-hint">系统将读取论文内容，生成与论文高度匹配的任务书</div>
        </div>
      </div>
    </section>

    <!-- 费用 + 提交 -->
    <section class="yy-section">
      <div class="yy-costbar">
        <div class="yy-cost">
          <span class="yy-cost-label">预估费用</span>
          <span class="yy-cost-amount">¥{{ estimatedPrice.toFixed(priceScale) }}</span>
        </div>
        <a-button
          type="primary"
          size="large"
          class="yy-submit"
          :loading="submitting"
          @click="submit"
        >
          <template v-if="!submitting" #icon><IconCheck /></template>
          {{ submitting ? '正在提交...' : '开始生成任务书' }}
        </a-button>
      </div>
    </section>

    <!-- 历史记录 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">生成记录</h3>
        <div class="yy-head-extra">
          <span class="yy-expire-hint">下载链接24小时后过期</span>
          <a-button size="small" @click="fetchHistory">
            <template #icon><IconRefresh /></template>刷新
          </a-button>
        </div>
      </div>

      <a-empty v-if="tasks.length === 0" description="暂无生成记录，提交首个任务后将显示在这里" />

      <template v-else>
        <div class="yy-tasks">
          <div v-for="task in paginatedTasks" :key="task.task_id" class="yy-task">
            <div class="yy-task-head">
              <div class="yy-task-info">
                <span class="yy-task-name">{{ task.title }}</span>
                <span class="yy-task-mode">
                  {{ task.mode === 'file' ? '文件生成' : '标题生成' }} · {{ formatTime(task.create_time) }}
                </span>
              </div>
              <div class="yy-task-ops">
                <a-tag v-if="task.status === 'pending' || task.status === 'queued'" color="gray" size="small">
                  {{ task.status === 'queued' ? '排队中' : '等待中' }}
                </a-tag>
                <a-tag v-else-if="task.status === 'processing'" color="orange" size="small">
                  <template #icon><IconLoading /></template>生成中
                </a-tag>
                <a-tag v-else-if="task.status === 'completed' && !task.download_expired" color="green" size="small">
                  已完成
                </a-tag>
                <a-tag v-else-if="task.status === 'completed' && task.download_expired" color="gray" size="small">
                  下载链接已过期
                </a-tag>
                <a-tag v-else-if="task.status === 'failed'" color="red" size="small">
                  失败（已退款）
                </a-tag>

                <a-button
                  v-if="task.status === 'completed' && !task.download_expired"
                  type="primary"
                  size="small"
                  @click="download(task.task_id)"
                >
                  <template #icon><IconDownload /></template>下载
                </a-button>

                <a-button
                  v-if="task.status === 'failed'"
                  type="text"
                  status="danger"
                  size="small"
                  @click="remove(task.task_id)"
                >
                  <template #icon><IconDelete /></template>
                </a-button>
              </div>
            </div>

            <div class="yy-task-progress">
              <a-progress
                v-if="task.status === 'completed'"
                :percent="1"
                status="success"
                :stroke-width="8"
                :show-text="false"
              />
              <a-progress
                v-else-if="task.status === 'failed'"
                :percent="1"
                status="danger"
                :stroke-width="8"
                :show-text="false"
              />
              <a-progress
                v-else
                :percent="(task.progress || 0) / 100"
                :stroke-width="8"
                :show-text="false"
              />
              <span class="yy-progress-text" :class="progressClass(task.status)">
                {{ task.status === 'completed' || task.status === 'failed' ? '100' : (task.progress || 0) }}%
              </span>
            </div>

            <div v-if="task.message" class="yy-task-msg">
              <IconInfoCircle /> {{ filterMessage(task.message) }}
            </div>
          </div>
        </div>

        <div v-if="tasks.length > pageSize" class="yy-pager">
          <a-pagination
            :total="tasks.length"
            :current="currentPage"
            :page-size="pageSize"
            size="small"
            simple
            @change="onPageChange"
          />
        </div>
      </template>
    </section>
  </div>
</template>

<script setup lang="ts">
import type { FileItem } from '@arco-design/web-vue'
import type { YouyouTaskbookHistoryRow } from '@/apis/paper-service/youyou-taskbook'
import { Message } from '@arco-design/web-vue'
import {
  IconCheck,
  IconDelete,
  IconDownload,
  IconEdit,
  IconFile,
  IconInfoCircle,
  IconLoading,
  IconRefresh,
  IconUpload
} from '@arco-design/web-vue/es/icon'
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import {
  deleteYouyouTaskbook,
  downloadYouyouTaskbook,
  generateYouyouTaskbookByFile,
  generateYouyouTaskbookByTitle,
  getYouyouTaskbookHistory,
  getYouyouTaskbookStatus
} from '@/apis/paper-service/youyou-taskbook'
import { useDevice } from '@/hooks'
import { formatYouyouTime as formatTime } from './common/format'

defineOptions({ name: 'TaskbookModule' })

const { isMobile } = useDevice()

const mode = ref<'title' | 'file'>('title')
const form = reactive({ title: '' })
const uploadFile = ref<File | null>(null)

// 运行时价格配置（含 prices.taskbook 最终单价）
const runtime = reactive<{ prices: Record<string, number> }>({
  prices: {}
})
const priceScale = ref(2)

// FLAT 单价：taskbook（已含费率）
const estimatedPrice = computed(() => {
  const total = Number(runtime.prices?.taskbook) || 0
  return total > 0 ? total : 0
})

function onFileChange(_list: FileItem[], item: FileItem) {
  uploadFile.value = item.file || null
}

// ============ 历史 + 进度任务 ============
interface TaskRow extends YouyouTaskbookHistoryRow {
  mode?: string
  progress?: number
  message?: string
  download_expired?: boolean
}

const tasks = ref<TaskRow[]>([])
const currentPage = ref(1)
const pageSize = 10
const submitting = ref(false)
const pollTimers: Record<string, ReturnType<typeof setInterval>> = {}

const paginatedTasks = computed(() => {
  const start = (currentPage.value - 1) * pageSize
  return tasks.value.slice(start, start + pageSize)
})

// 下载链接 24 小时后过期（基于落单时间推导）。
function isDownloadExpired(createTime: string): boolean {
  const t = new Date(String(createTime).replace(/-/g, '/')).getTime()
  if (Number.isNaN(t)) return false
  return Date.now() - t > 24 * 60 * 60 * 1000
}

function filterMessage(message?: string): string {
  if (!message) return ''
  return message.replace(/批次\s*\d+\/\d+\s*完成[，。、]?\s*/g, '').trim()
}

async function fetchHistory() {
  try {
    const res = await getYouyouTaskbookHistory({ page: 1, pageSize: 1000 })
    const rows = res.data?.records || []
    tasks.value = rows.map((row) => {
      const status = (row.status || '').toLowerCase().trim()
      return {
        ...row,
        status,
        progress: status === 'completed' || status === 'failed' ? 100 : 0,
        download_expired: status === 'completed' && isDownloadExpired(row.create_time)
      }
    })
    // 仅对未完成任务启动轮询
    tasks.value.forEach((task) => {
      if (task.status !== 'completed' && task.status !== 'failed' && task.task_id) {
        startPolling(task.task_id)
      }
    })
  } catch {
    /* 拦截器已提示 */
  }
}

function startPolling(taskId: string) {
  if (pollTimers[taskId]) return

  const tick = async () => {
    try {
      const res = await getYouyouTaskbookStatus(taskId)
      const data = res.data as { status?: string, progress?: number, message?: string }
      const idx = tasks.value.findIndex((t) => t.task_id === taskId)
      if (idx === -1) return
      const oldStatus = tasks.value[idx].status
      if (data.progress !== undefined) tasks.value[idx].progress = data.progress
      if (data.status) tasks.value[idx].status = data.status
      if (data.message) tasks.value[idx].message = data.message

      if (data.status === 'completed' || data.status === 'failed') {
        stopPolling(taskId)
        if (data.status === 'completed' && oldStatus !== 'completed') {
          Message.success(`任务书【${tasks.value[idx].title}】生成完成！`)
        }
      }
    } catch {
      /* 网络抖动忽略，继续轮询 */
    }
  }

  tick()
  pollTimers[taskId] = setInterval(tick, 8000)
}

function stopPolling(taskId: string) {
  if (pollTimers[taskId]) {
    clearInterval(pollTimers[taskId])
    delete pollTimers[taskId]
  }
}

// ============ 提交 ============
async function submit() {
  if (mode.value === 'title') {
    if (!form.title.trim()) {
      Message.error('请输入论文标题')
      return
    }
  } else {
    if (!uploadFile.value) {
      Message.error('请上传论文文件')
      return
    }
    if (uploadFile.value.size > 10 * 1024 * 1024) {
      Message.error('文件最大支持 10MB')
      return
    }
  }

  submitting.value = true
  try {
    const res: any = mode.value === 'title'
      ? await generateYouyouTaskbookByTitle({ title: form.title })
      : await generateYouyouTaskbookByFile(uploadFile.value as File)
    const taskId = res.data?.task_id
    if (!taskId) {
      Message.error('未获取到任务ID')
      return
    }
    Message.success(`任务书生成中，已扣费 ¥${estimatedPrice.value.toFixed(priceScale.value)}`)
    form.title = ''
    uploadFile.value = null
    await fetchHistory()
  } catch {
    /* 拦截器已提示 */
  } finally {
    submitting.value = false
  }
}

// ============ 下载 ============
async function download(taskId: string) {
  try {
    await downloadYouyouTaskbook(taskId)
  } catch (e: any) {
    Message.error(e?.message || '下载失败')
  }
}

// ============ 删除 ============
async function remove(taskId: string) {
  try {
    await deleteYouyouTaskbook(taskId)
    tasks.value = tasks.value.filter((t) => t.task_id !== taskId)
    Message.success('删除成功')
  } catch {
    /* 拦截器已提示 */
  }
}

function onPageChange(page: number) {
  currentPage.value = page
}

function progressClass(status: string) {
  if (status === 'failed') return 'is-failed'
  if (status === 'completed') return 'is-completed'
  return 'is-processing'
}

onMounted(async () => {
  try {
    const res = await getYouyouRuntimeConfig()
    if (res.data) {
      Object.assign(runtime, res.data)
      priceScale.value = Number(res.data.scale) || 2
    }
  } catch {
    /* 拦截器已提示 */
  }
  fetchHistory()
})

onUnmounted(() => {
  Object.keys(pollTimers).forEach(stopPolling)
})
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

.yy-head-extra {
  display: flex;
  gap: 12px;
  align-items: center;
}

.yy-expire-hint {
  color: var(--color-text-4);
}

/* ---------- 模式磁贴 ---------- */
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
  font-size: 18px;
  color: var(--color-text-3);
}

.yy-tile.is-active .yy-tile-icon {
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

/* ---------- 文档上传 ---------- */
.yy-input-doc > :deep(.arco-upload) {
  width: 100%;
}

.yy-input-doc :deep(.arco-upload-list) {
  display: none;
}

.yy-dropzone {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
  padding: 32px 16px;
  text-align: center;
  background: var(--color-fill-1);
  border: 1px dashed var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.15s ease-out, background-color 0.15s ease-out;

  &:hover {
    background: var(--color-fill-2);
    border-color: rgb(var(--primary-5));
  }
}

.yy-dropzone-icon {
  color: rgb(var(--primary-6));
}

.yy-dropzone-title {
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-dropzone-tip {
  margin-bottom: 4px;
  line-height: 1.6;
  color: var(--color-text-3);
}

.yy-file-card {
  padding: 16px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-file-card :deep(.arco-upload) {
  flex-shrink: 0;
  width: auto;
}

.yy-file-head {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-file-info {
  display: flex;
  gap: 12px;
  align-items: center;
  min-width: 0;
}

.yy-file-icon {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  color: rgb(var(--primary-6));
  background: var(--color-fill-2);
  border-radius: 8px;
}

.yy-file-meta {
  min-width: 0;
}

.yy-file-name {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 500;
  color: var(--color-text-1);
  white-space: nowrap;
}

.yy-file-size {
  color: var(--color-text-3);
}

.yy-file-hint {
  padding-top: 12px;
  margin-top: 12px;
  line-height: 1.6;
  color: var(--color-text-3);
  border-top: 1px solid var(--color-border-1);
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
  min-width: 180px;
}

/* ---------- 任务卡片 ---------- */
.yy-tasks {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.yy-task {
  display: flex;
  flex-direction: column;
  gap: 12px;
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

.yy-task-info {
  display: flex;
  flex-direction: column;
  gap: 6px;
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
  color: var(--color-text-3);
}

.yy-task-ops {
  display: flex;
  flex-shrink: 0;
  gap: 12px;
  align-items: center;
}

.yy-task-progress {
  display: flex;
  gap: 12px;
  align-items: center;

  :deep(.arco-progress) {
    flex: 1;
  }
}

.yy-progress-text {
  min-width: 50px;
  font-weight: 600;
  text-align: right;

  &.is-failed {
    color: rgb(var(--danger-6));
  }

  &.is-completed {
    color: rgb(var(--success-6));
  }

  &.is-processing {
    color: rgb(var(--primary-6));
  }
}

.yy-task-msg {
  color: var(--color-text-3);
}

/* ---------- 分页 ---------- */
.yy-pager {
  display: flex;
  justify-content: center;
  margin-top: 12px;
}

/* ---------- 响应式 ---------- */
.yy-module.is-mobile {
  gap: 20px;

  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }

  .yy-task-head {
    flex-direction: column;
    gap: 12px;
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
