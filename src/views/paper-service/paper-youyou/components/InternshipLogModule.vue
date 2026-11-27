<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">实习日志生成</h2>
      <p class="yy-subtitle">根据实习信息，智能生成专业的实习日志（每篇约500字）。</p>
    </header>

    <!-- 生成表单 -->
    <section class="yy-section">
      <a-form :model="form" layout="vertical" size="large" class="yy-form">
        <a-row :gutter="24">
          <a-col :xs="24" :sm="12">
            <a-form-item label="实习单位" required>
              <a-input v-model="form.company" placeholder="例如：XX科技有限公司" allow-clear />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="实习部门">
              <a-input v-model="form.department" placeholder="例如：技术研发部（可选）" allow-clear />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="实习岗位" required>
              <a-input v-model="form.position" placeholder="例如：Java开发工程师" allow-clear />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="指导老师/导师">
              <a-input v-model="form.mentor" placeholder="例如：王工（可选）" allow-clear />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="开始日期" required>
              <a-date-picker v-model="form.start_date" class="yy-w-full" value-format="YYYY-MM-DD" placeholder="选择开始日期" />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="结束日期" required>
              <a-date-picker v-model="form.end_date" class="yy-w-full" value-format="YYYY-MM-DD" placeholder="选择结束日期" />
            </a-form-item>
          </a-col>
          <a-col :span="24">
            <a-form-item>
              <template #label>
                <span class="yy-label-with-tip">
                  日志篇数（10-180篇）
                  <a-tooltip content="每篇约500字，建议根据实际实习天数选择">
                    <IconInfoCircle class="yy-tip-icon" />
                  </a-tooltip>
                </span>
              </template>
              <div class="yy-slider-row">
                <a-slider v-model="form.log_count" :min="10" :max="180" :step="5" class="yy-slider" />
                <span class="yy-slider-value">{{ form.log_count }} 篇</span>
              </div>
            </a-form-item>
          </a-col>
          <a-col :span="24">
            <a-form-item>
              <template #label>
                <span class="yy-label-with-tip">
                  主要工作内容（可选）
                  <a-tooltip content="不填写将根据岗位智能生成工作内容">
                    <IconInfoCircle class="yy-tip-icon" />
                  </a-tooltip>
                </span>
              </template>
              <a-textarea
                v-model="form.work_content"
                :auto-size="{ minRows: 5, maxRows: 8 }"
                :placeholder="workContentPlaceholder"
              />
            </a-form-item>
          </a-col>
        </a-row>
      </a-form>

      <!-- 费用 + 提交 -->
      <div class="yy-costbar">
        <div class="yy-cost">
          <span class="yy-cost-label">预估费用</span>
          <span class="yy-cost-amount">¥{{ finalPrice.toFixed(priceScale) }}</span>
          <span class="yy-cost-hint">{{ form.log_count }} 篇 × ¥{{ perUnitPrice.toFixed(priceScale) }}/篇</span>
        </div>
        <a-button
          type="primary"
          size="large"
          class="yy-submit"
          :loading="submitting || polling"
          @click="submit"
        >
          <template #icon><IconCheck /></template>
          {{ (submitting || polling) ? '正在提交...' : '开始生成实习日志' }}
        </a-button>
      </div>
    </section>

    <!-- 生成记录 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">生成记录</h3>
        <a-space :size="12">
          <span class="yy-expire-tip">下载链接24小时后过期</span>
          <a-button size="small" @click="fetchHistory">
            <template #icon><IconRefresh /></template>刷新
          </a-button>
        </a-space>
      </div>

      <a-spin :loading="historyLoading" class="yy-w-full">
        <a-empty v-if="tasks.length === 0" description="暂无生成记录，提交首个任务后将显示在这里" />
        <div v-else class="yy-tasks">
          <div v-for="task in pagedTasks" :key="task.task_id" class="yy-task">
            <div class="yy-task-head">
              <div class="yy-task-info">
                <div class="yy-task-name">{{ task.company }}</div>
                <div class="yy-task-mode">{{ task.log_count }} 篇日志 · {{ formatTime(task.create_time) }}</div>
              </div>
              <div class="yy-task-ops">
                <a-tag v-if="task.status === 'pending' || task.status === 'queued'" color="gray">
                  {{ task.status === 'queued' ? '排队中' : '等待中' }}
                </a-tag>
                <a-tag v-else-if="task.status === 'processing'" color="orange">生成中</a-tag>
                <a-tag v-else-if="task.status === 'completed' && !task.download_expired" color="green">已完成</a-tag>
                <a-tag v-else-if="task.status === 'completed' && task.download_expired" color="gray">下载链接已过期</a-tag>
                <a-tag v-else-if="task.status === 'failed'" color="red">失败</a-tag>
                <a-button
                  v-if="task.status === 'completed' && !task.download_expired"
                  type="primary"
                  size="small"
                  @click="download(task.task_id)"
                >
                  <template #icon><IconDownload /></template>下载
                </a-button>
              </div>
            </div>
            <div class="yy-task-progress">
              <a-progress
                :percent="progressPercent(task)"
                :status="progressStatus(task)"
                :show-text="false"
                class="yy-progress-bar"
              />
              <span class="yy-progress-text" :class="progressStatus(task)">
                {{ (task.status === 'completed' || task.status === 'failed') ? 100 : (task.progress || 0) }}%
              </span>
            </div>
            <div v-if="task.message" class="yy-task-msg">
              <IconInfoCircle /> {{ filterTaskMessage(task.message) }}
            </div>
          </div>

          <div v-if="tasks.length > pageSize" class="yy-pager">
            <a-pagination
              :total="tasks.length"
              :current="currentPage"
              :page-size="pageSize"
              size="small"
              simple
              @change="(p: number) => (currentPage = p)"
            />
          </div>
        </div>
      </a-spin>
    </section>
  </div>
</template>

<script setup lang="ts">
import type { YouyouInternshipLogHistoryRow } from '@/apis/paper-service/youyou-internship-log'
import { Message } from '@arco-design/web-vue'
import {
  IconCheck,
  IconDownload,
  IconInfoCircle,
  IconRefresh
} from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import {
  downloadYouyouInternshipLog,
  generateYouyouInternshipLog,
  getYouyouInternshipLogHistory,
  getYouyouInternshipLogStatus
} from '@/apis/paper-service/youyou-internship-log'
import { useDevice } from '@/hooks'
import { formatYouyouTime as formatTime } from './common/format'
import { usePollTask } from './common/usePollTask'

defineOptions({ name: 'InternshipLogModule' })

const { isMobile } = useDevice()

const workContentPlaceholder = `可选填写，不填则根据岗位智能生成。填写示例：
1. 参与公司电商平台后端系统的开发与维护
2. 负责用户模块的接口开发，使用Spring Boot框架
3. 编写单元测试，参与代码评审
描述越详细，生成的日志内容越贴切！`

interface InternshipLogForm {
  company: string
  department: string
  position: string
  mentor: string
  start_date: string
  end_date: string
  log_count: number
  work_content: string
}

function newForm(): InternshipLogForm {
  return {
    company: '',
    department: '',
    position: '',
    mentor: '',
    start_date: '',
    end_date: '',
    log_count: 10,
    work_content: ''
  }
}

const form = reactive<InternshipLogForm>(newForm())

// 运行时价格配置（prices.internship_log 已是最终单价）。
const runtime = reactive<{ prices: Record<string, number> }>({
  prices: {}
})
const priceScale = ref(2)

// 单价 = internship_log（后端已乘费率）；总价 = 篇数 × 单价。
const perUnitPrice = computed(() => Number(runtime.prices?.internship_log) || 0)
const finalPrice = computed(() => (Number(form.log_count) || 0) * perUnitPrice.value)

// ============ 任务列表 ============
interface LogTask {
  task_id: string
  company: string
  log_count: number
  status: string
  progress: number
  message?: string
  download_expired: boolean
  create_time: string
}

const tasks = ref<LogTask[]>([])
const historyLoading = ref(false)
const currentPage = ref(1)
const pageSize = 10

const pagedTasks = computed(() => {
  const start = (currentPage.value - 1) * pageSize
  return tasks.value.slice(start, start + pageSize)
})

const { polling, start: startPoll } = usePollTask(async (taskId: string) => {
  const res = await getYouyouInternshipLogStatus(taskId)
  return res.data as { status: string, [k: string]: any }
})

function filterTaskMessage(message?: string) {
  if (!message) return ''
  return message.replace(/批次\s*\d+\/\d+\s*完成[，。、]?\s*/g, '').trim()
}

function progressPercent(task: LogTask) {
  if (task.status === 'completed' || task.status === 'failed') return 1
  return (task.progress || 0) / 100
}
function progressStatus(task: LogTask): 'success' | 'danger' | 'normal' {
  if (task.status === 'completed') return 'success'
  if (task.status === 'failed') return 'danger'
  return 'normal'
}

function mapRow(row: YouyouInternshipLogHistoryRow): LogTask {
  const ext = row.ext_json || {}
  const expired = row.download_expired === true || Number(row.download_expired) === 1
  const status = expired ? 'completed' : (row.status || '').toLowerCase().trim()
  return {
    task_id: row.task_id,
    company: ext.company || row.title || '未知单位',
    log_count: row.word_count,
    status,
    progress: status === 'completed' || status === 'failed' ? 100 : 0,
    download_expired: expired,
    create_time: row.create_time
  }
}

async function fetchHistory() {
  historyLoading.value = true
  try {
    const res = await getYouyouInternshipLogHistory({ page: 1, pageSize: 200 })
    tasks.value = (res.data?.records || []).map(mapRow)
    tasks.value.forEach((task) => {
      if (!task.download_expired && ['processing', 'pending', 'queued'].includes(task.status)) {
        poll(task.task_id)
      }
    })
  } catch {
    /* 拦截器已提示 */
  } finally {
    historyLoading.value = false
  }
}

function poll(taskId: string) {
  startPoll(
    taskId,
    (data: any) => {
      patchTask(taskId, { status: 'completed', progress: 100, message: data?.message })
      fetchHistory()
    },
    (data: any) => {
      patchTask(taskId, { status: 'failed', progress: 100, message: data?.message })
    },
    (data: any) => {
      patchTask(taskId, {
        status: data?.status || 'processing',
        progress: Number(data?.progress) || 0,
        message: data?.message
      })
    }
  )
}

function patchTask(taskId: string, patch: Partial<LogTask>) {
  const idx = tasks.value.findIndex((t) => t.task_id === taskId)
  if (idx !== -1) tasks.value[idx] = { ...tasks.value[idx], ...patch }
}

// ============ 提交 ============
const submitting = ref(false)

async function submit() {
  if (!form.company.trim()) {
    Message.error('请输入实习单位')
    return
  }
  if (!form.position.trim()) {
    Message.error('请输入实习岗位')
    return
  }
  if (!form.start_date || !form.end_date) {
    Message.error('请选择实习日期范围')
    return
  }
  if (new Date(form.start_date) > new Date(form.end_date)) {
    Message.error('开始日期不能晚于结束日期')
    return
  }

  submitting.value = true
  try {
    const company = form.company.trim()
    const logCount = form.log_count
    const res: any = await generateYouyouInternshipLog({
      company,
      department: form.department.trim() || undefined,
      position: form.position.trim(),
      mentor: form.mentor.trim() || undefined,
      start_date: form.start_date,
      end_date: form.end_date,
      log_count: logCount,
      work_content: form.work_content.trim()
    })
    const taskId = res.data?.task_id
    if (!taskId) {
      Message.error('未获取到任务ID')
      return
    }
    Message.success('任务提交成功')
    tasks.value.unshift({
      task_id: taskId,
      company,
      log_count: logCount,
      status: 'processing',
      progress: 0,
      message: '正在生成实习日志...',
      download_expired: false,
      create_time: new Date().toLocaleString()
    })
    currentPage.value = 1
    Object.assign(form, newForm())
    poll(taskId)
  } catch {
    /* 拦截器已提示 */
  } finally {
    submitting.value = false
  }
}

async function download(taskId: string) {
  try {
    await downloadYouyouInternshipLog(taskId)
  } catch (e: any) {
    Message.error(e?.message || '下载失败')
  }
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

.yy-w-full {
  width: 100%;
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

/* ---------- 表单 ---------- */
.yy-slider-row {
  display: flex;
  gap: 16px;
  align-items: center;
  width: 100%;
}

.yy-slider {
  flex: 1;
}

.yy-slider-value {
  min-width: 72px;
  font-size: 1rem;
  font-weight: 600;
  color: var(--color-text-1);
  text-align: right;
}

.yy-label-with-tip {
  display: inline-flex;
  gap: 4px;
  align-items: center;
}

.yy-tip-icon {
  color: var(--color-text-3);
  cursor: help;
  transition: color 0.15s ease-out;

  &:hover {
    color: rgb(var(--primary-6));
  }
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
  flex-wrap: wrap;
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

.yy-cost-hint {
  color: var(--color-text-3);
}

.yy-submit {
  min-width: 180px;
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
  gap: 12px;
  padding: 16px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-task-head {
  display: flex;
  gap: 20px;
  align-items: flex-start;
  justify-content: space-between;
}

.yy-task-info {
  flex: 1;
  min-width: 0;
}

.yy-task-name {
  margin-bottom: 6px;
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
}

.yy-progress-bar {
  flex: 1;
}

.yy-progress-text {
  min-width: 50px;
  font-weight: 600;
  color: var(--color-text-2);
  text-align: right;

  &.success {
    color: rgb(var(--success-6));
  }

  &.danger {
    color: rgb(var(--danger-6));
  }
}

.yy-task-msg {
  color: var(--color-text-3);
}

.yy-expire-tip {
  color: var(--color-text-4);
}

.yy-pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}

/* ---------- 响应式 ---------- */
.yy-module.is-mobile {
  gap: 20px;
}

@media (width <= 768px) {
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
</style>
