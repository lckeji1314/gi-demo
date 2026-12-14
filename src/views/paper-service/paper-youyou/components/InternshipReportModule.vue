<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">实习报告生成</h2>
      <p class="yy-subtitle">根据实习信息，智能生成专业的实习报告。</p>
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
              <a-input v-model="form.position" placeholder="例如：算法工程师实习生" allow-clear />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="指导老师/导师">
              <a-input v-model="form.mentor" placeholder="例如：李工、张经理（可选）" allow-clear />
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

          <!-- 报告字数档位 -->
          <a-col :span="24">
            <a-form-item label="报告字数">
              <div class="yy-tiles">
                <button
                  type="button"
                  class="yy-tile"
                  :class="{ 'is-active': form.word_count === 3000 }"
                  :aria-pressed="form.word_count === 3000"
                  @click="form.word_count = 3000"
                >
                  <span class="yy-tile-label">3000字</span>
                </button>
                <button
                  type="button"
                  class="yy-tile"
                  :class="{ 'is-active': form.word_count === 5000 }"
                  :aria-pressed="form.word_count === 5000"
                  @click="form.word_count = 5000"
                >
                  <span class="yy-tile-label">5000字</span>
                </button>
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
                :auto-size="{ minRows: 6, maxRows: 12 }"
                :placeholder="workContentPlaceholder"
              />
            </a-form-item>
          </a-col>
        </a-row>
      </a-form>

      <!-- 费用 + 提交 -->
      <div class="yy-costbar">
        <div class="yy-cost">
          <span class="yy-cost-label">费用</span>
          <span class="yy-cost-amount">¥{{ finalPrice.toFixed(priceScale) }}</span>
          <span class="yy-cost-hint">{{ form.word_count }} 字</span>
        </div>
        <a-button
          type="primary"
          size="large"
          class="yy-submit"
          :loading="submitting"
          @click="submit"
        >
          <template v-if="!submitting" #icon><IconCheck /></template>
          {{ submitting ? '正在提交...' : '开始生成实习报告' }}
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

      <!-- 空状态 -->
      <a-empty v-if="tasks.length === 0" description="暂无生成记录，提交首个任务后将显示在这里" />

      <!-- 任务列表 -->
      <div v-else class="yy-tasks">
        <div v-for="task in paginatedTasks" :key="task.task_id" class="yy-task">
          <div class="yy-task-head">
            <div class="yy-task-info">
              <div class="yy-task-name">{{ task.company }}</div>
              <div class="yy-task-mode">{{ task.word_count }}字 · {{ formatTime(task.created_at) }}</div>
            </div>
            <div class="yy-task-ops">
              <a-tag v-if="task.status === 'pending' || task.status === 'queued'" color="gray">
                {{ task.status === 'queued' ? '排队中' : '等待中' }}
              </a-tag>
              <a-tag v-else-if="task.status === 'processing'" color="orange">
                生成中
              </a-tag>
              <a-tag v-else-if="task.status === 'completed' && !task.download_expired" color="green">
                已完成
              </a-tag>
              <a-tag v-else-if="task.status === 'completed' && task.download_expired" color="gray">
                下载链接已过期
              </a-tag>
              <a-tag v-else-if="task.status === 'failed'" color="red">
                生成失败
              </a-tag>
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
          <!-- 进度条 -->
          <div class="yy-task-progress">
            <a-progress
              v-if="task.status === 'completed'"
              :percent="1"
              status="success"
              :stroke-width="8"
              :show-text="false"
              class="yy-progress-bar"
            />
            <a-progress
              v-else-if="task.status === 'failed'"
              :percent="1"
              status="danger"
              :stroke-width="8"
              :show-text="false"
              class="yy-progress-bar"
            />
            <a-progress
              v-else
              :percent="(task.progress || 0) / 100"
              :stroke-width="8"
              :show-text="false"
              class="yy-progress-bar"
            />
            <span class="yy-progress-text" :class="progressTextClass(task)">
              {{ task.status === 'completed' || task.status === 'failed' ? '100' : (task.progress || 0) }}%
            </span>
          </div>
          <div v-if="task.message" class="yy-task-msg">
            {{ filterTaskMessage(task.message) }}
          </div>
        </div>

        <!-- 分页 -->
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
    </section>
  </div>
</template>

<script setup lang="ts">
import type { YouyouInternshipReportHistoryRow } from '@/apis/paper-service/youyou-internship-report'
import { Message } from '@arco-design/web-vue'
import { IconCheck, IconDownload, IconInfoCircle, IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import {
  downloadYouyouInternshipReport,
  generateYouyouInternshipReport,
  getYouyouInternshipReportHistory,
  getYouyouInternshipReportStatus
} from '@/apis/paper-service/youyou-internship-report'
import { useDevice } from '@/hooks'
import { formatYouyouTime as formatTime } from './common/format'
import { usePollTask } from './common/usePollTask'

defineOptions({ name: 'InternshipReportModule' })

const { isMobile } = useDevice()

const workContentPlaceholder = `可选填写，不填则根据岗位智能生成。填写示例：
1. 参与智能推荐系统项目的数据处理和模型搭建
2. 使用Python进行数据清洗、特征工程
3. 学习TensorFlow搭建神经网络模型
4. 参与项目周例会，汇报工作进展
描述越详细，生成的报告内容越贴切！`

const form = reactive<{
  company: string
  department: string
  position: string
  mentor: string
  start_date: string
  end_date: string
  word_count: 3000 | 5000
  work_content: string
}>({
  company: '',
  department: '',
  position: '',
  mentor: '',
  start_date: '',
  end_date: '',
  word_count: 3000,
  work_content: ''
})

// 运行时价格配置（prices.internship_report_3000 / _5000 已是最终价）。
const runtime = reactive<{ prices: Record<string, number> }>({
  prices: {}
})
const priceScale = ref(2)

// 价格测算：按字数档位直接取最终价（后端已乘费率）。
const finalPrice = computed(() => {
  const p = runtime.prices || {}
  const total = Number(form.word_count >= 5000 ? p.internship_report_5000 : p.internship_report_3000) || 0
  return total > 0 ? total : 0
})

// ============ 历史记录状态 ============
interface ReportTask {
  task_id: string
  company: string
  word_count: number
  status: string
  progress: number
  message?: string
  created_at: string
  download_expired: boolean
}

const tasks = ref<ReportTask[]>([])
const currentPage = ref(1)
const pageSize = 10

// ============ 提交 + 轮询 ============
const submitting = ref(false)

const { start: startPoll } = usePollTask(async (taskId: string) => {
  const res = await getYouyouInternshipReportStatus(taskId)
  return res.data as { status: string, [k: string]: any }
})

function pollReport(taskId: string) {
  const update = (data: { status: string, progress?: number, message?: string }) => {
    const task = tasks.value.find((t) => t.task_id === taskId)
    if (!task) return
    task.status = data.status
    if (data.progress !== undefined) task.progress = Number(data.progress) || 0
    if (data.message) task.message = data.message
  }
  startPoll(
    taskId,
    (data) => {
      update(data)
      Message.success('实习报告生成完成')
    },
    (data) => {
      update(data)
      Message.error('实习报告生成失败')
    },
    update
  )
}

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
    const res: any = await generateYouyouInternshipReport({
      company: form.company.trim(),
      department: form.department.trim(),
      position: form.position.trim(),
      mentor: form.mentor.trim(),
      start_date: form.start_date,
      end_date: form.end_date,
      word_count: form.word_count,
      work_content: form.work_content.trim()
    })
    const taskId = res.data?.task_id
    if (!taskId) {
      Message.error('未获取到任务ID')
      return
    }
    Message.success('任务提交成功')

    const company = form.company.trim()
    const wordCount = form.word_count
    // 乐观插入一条记录，随后由轮询/刷新覆盖。
    tasks.value.unshift({
      task_id: taskId,
      company,
      word_count: wordCount,
      status: 'processing',
      progress: 0,
      message: '正在生成实习报告...',
      created_at: new Date().toLocaleString(),
      download_expired: false
    })
    currentPage.value = 1

    // 重置表单。
    form.company = ''
    form.department = ''
    form.position = ''
    form.mentor = ''
    form.start_date = ''
    form.end_date = ''
    form.word_count = 3000
    form.work_content = ''

    pollReport(taskId)
  } catch {
    /* 拦截器已提示 */
  } finally {
    submitting.value = false
  }
}

// ============ 下载 ============
async function download(taskId: string) {
  try {
    await downloadYouyouInternshipReport(taskId)
  } catch (e: any) {
    Message.error(e?.message || '下载失败')
  }
}

// ============ 历史 ============
const paginatedTasks = computed(() => {
  const start = (currentPage.value - 1) * pageSize
  return tasks.value.slice(start, start + pageSize)
})

async function fetchHistory() {
  try {
    const res = await getYouyouInternshipReportHistory({ page: 1, pageSize: 100 })
    const records: YouyouInternshipReportHistoryRow[] = res.data?.records || []
    tasks.value = records.map((r) => {
      const status = (r.status || '').toLowerCase().trim()
      const isExpired = status === 'completed' && expiredFromRow(r)
      const progress = isExpired || status === 'completed' || status === 'failed' ? 100 : 0
      return {
        task_id: r.task_id,
        company: r.title || '未知单位',
        word_count: r.word_count,
        status,
        progress,
        created_at: r.create_time,
        download_expired: isExpired
      }
    })
    for (const task of tasks.value) {
      if (['processing', 'pending', 'queued'].includes(task.status)) pollReport(task.task_id)
    }
  } catch {
    /* 拦截器已提示 */
  }
}

// 下载链接 24 小时后过期（自创建时间起算），与后端 internship_report_history 一致。
function expiredFromRow(r: { create_time?: string, download_url?: string }) {
  const t = r.create_time ? new Date(r.create_time).getTime() : Number.NaN
  if (Number.isNaN(t)) return true
  return Date.now() - t > 86400 * 1000
}

function filterTaskMessage(message?: string) {
  if (!message) return ''
  return message.replace(/批次\s*\d+\/\d+\s*完成[，。、]?\s*/g, '').trim()
}

function progressTextClass(task: ReportTask) {
  if (task.status === 'failed') return 'is-failed'
  if (task.status === 'completed') return 'is-completed'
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

/* ---------- 字数档位磁贴 ---------- */
.yy-tiles {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 12px;
  width: 100%;
}

.yy-tile {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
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

    .yy-tile-label {
      color: rgb(var(--primary-6));
    }
  }
}

.yy-tile-label {
  font-size: 1rem;
  font-weight: 600;
  color: var(--color-text-1);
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

  &.is-failed {
    color: rgb(var(--danger-6));
  }

  &.is-completed {
    color: rgb(var(--success-6));
  }

  &.is-processing {
    color: var(--color-text-2);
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
