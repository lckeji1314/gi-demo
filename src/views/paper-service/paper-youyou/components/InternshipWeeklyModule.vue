<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">实习周志生成</h2>
      <p class="yy-subtitle">根据实习信息，智能生成专业的实习周志（每篇约500字）。</p>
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
              <a-input v-model="form.position" placeholder="例如：产品运营实习生" allow-clear />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="指导老师/导师">
              <a-input v-model="form.mentor" placeholder="例如：李经理（可选）" allow-clear />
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
                  周志篇数（5-30篇）
                  <a-tooltip content="每篇约500字，建议根据实际实习周数选择">
                    <IconInfoCircle class="yy-tip-icon" />
                  </a-tooltip>
                </span>
              </template>
              <div class="yy-slider-row">
                <a-slider v-model="form.weekly_count" :min="5" :max="30" :step="1" class="yy-slider" />
                <span class="yy-slider-value">{{ form.weekly_count }} 篇</span>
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
          <span class="yy-cost-amount">¥{{ estimatedPrice.toFixed(priceScale) }}</span>
          <span class="yy-cost-hint">{{ form.weekly_count }} 篇 × ¥{{ unitPrice.toFixed(priceScale) }}/篇</span>
        </div>
        <a-button
          type="primary"
          size="large"
          class="yy-submit"
          :loading="submitting"
          @click="submit"
        >
          <template #icon><IconCheck /></template>
          {{ submitting ? '正在提交...' : '开始生成实习周志' }}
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
        <a-empty v-if="!history.length" description="暂无生成记录，提交首个任务后将显示在这里" />

        <div v-else class="yy-tasks">
          <div v-for="task in history" :key="task.task_id" class="yy-task">
            <div class="yy-task-head">
              <div class="yy-task-info">
                <div class="yy-task-name">{{ task.title }}</div>
                <div class="yy-task-mode">{{ task.word_count }} 篇周志 · {{ formatTime(task.create_time) }}</div>
              </div>
              <a-space :size="12" class="yy-task-ops">
                <a-tag :color="statusColor(task)">{{ statusText(task) }}</a-tag>
                <a-button
                  v-if="task.status === 'completed' && !isExpired(task)"
                  type="primary"
                  size="small"
                  @click="download(task.task_id)"
                >
                  <template #icon><IconDownload /></template>下载
                </a-button>
              </a-space>
            </div>
            <div class="yy-task-progress">
              <a-progress
                :percentage="taskPercent(task) / 100"
                :status="progressStatus(task)"
                :stroke-width="8"
                :show-text="false"
                class="yy-progress-bar"
              />
              <span class="yy-progress-text" :class="progressStatus(task)">
                {{ taskPercent(task) }}%
              </span>
            </div>
          </div>
        </div>
      </a-spin>

      <div v-if="historyTotal > historyPageSize" class="yy-pager">
        <a-pagination
          :total="historyTotal"
          :current="historyPage"
          :page-size="historyPageSize"
          size="small"
          simple
          @change="onHistoryPage"
        />
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import type { YouyouWeeklyHistoryRow } from '@/apis/paper-service/youyou-internship-weekly'
import { Message } from '@arco-design/web-vue'
import { IconCheck, IconDownload, IconInfoCircle, IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import {
  downloadYouyouWeekly,
  generateYouyouWeekly,
  getYouyouWeeklyHistory,
  getYouyouWeeklyStatus
} from '@/apis/paper-service/youyou-internship-weekly'
import { useDevice } from '@/hooks'
import { formatYouyouTime as formatTime } from './common/format'
import { usePollTask } from './common/usePollTask'

defineOptions({ name: 'InternshipWeeklyModule' })

const { isMobile } = useDevice()

const workContentPlaceholder = `可选填写，不填则根据岗位智能生成。填写示例：
1. 负责App用户增长活动的策划与执行
2. 分析用户行为数据，撰写运营周报
3. 协助运营社群，处理用户反馈
描述越详细，生成的周志内容越贴切！`

const form = reactive({
  company: '',
  department: '',
  position: '',
  mentor: '',
  start_date: '',
  end_date: '',
  weekly_count: 5,
  work_content: ''
})

// 运行时价格配置（prices.internship_weekly 已是最终单价）。
const runtime = reactive<{ prices: Record<string, number> }>({
  prices: {}
})
const priceScale = ref(2)

// 单价：后端已乘费率，直接取 internship_weekly；总价 = 篇数 × 单价。
const unitPrice = computed(() => Number(runtime.prices.internship_weekly) || 1.5)
const estimatedPrice = computed(() => {
  const total = Number(form.weekly_count) * unitPrice.value
  return total > 0 ? total : 0
})

// ============ 提交 + 轮询 ============
const submitting = ref(false)
const { start: startPoll } = usePollTask(async (taskId: string) => {
  const res = await getYouyouWeeklyStatus(taskId)
  return res.data as { status: string, [k: string]: any }
})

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
    const res: any = await generateYouyouWeekly({
      company: form.company.trim(),
      department: form.department.trim() || undefined,
      position: form.position.trim(),
      mentor: form.mentor.trim() || undefined,
      start_date: form.start_date,
      end_date: form.end_date,
      weekly_count: form.weekly_count,
      work_content: form.work_content.trim()
    })
    const taskId = res.data?.task_id
    if (!taskId) {
      Message.error('未获取到任务ID')
      return
    }
    Message.success('任务提交成功')
    resetForm()
    fetchHistory()
    startPoll(
      taskId,
      () => {
        Message.success('实习周志生成完成')
        fetchHistory()
      },
      () => {
        Message.error('实习周志生成失败')
        fetchHistory()
      },
      (data: any) => patchWeeklyProgress(taskId, data)
    )
  } catch {
    /* 拦截器已提示 */
  } finally {
    submitting.value = false
  }
}

function resetForm() {
  form.company = ''
  form.department = ''
  form.position = ''
  form.mentor = ''
  form.start_date = ''
  form.end_date = ''
  form.weekly_count = 5
  form.work_content = ''
}

// ============ 下载 ============
async function download(taskId: string) {
  try {
    await downloadYouyouWeekly(taskId)
  } catch (e: any) {
    Message.error(e?.message || '下载失败')
  }
}

// ============ 历史 ============
const history = ref<YouyouWeeklyHistoryRow[]>([])
const historyTotal = ref(0)
const historyPage = ref(1)
const historyPageSize = 10
const historyLoading = ref(false)

let historyRequest = 0
async function fetchHistory() {
  const request = ++historyRequest
  historyLoading.value = true
  try {
    const res = await getYouyouWeeklyHistory({ page: historyPage.value, pageSize: historyPageSize })
    if (request !== historyRequest) return
    history.value = res.data?.records || []
    historyTotal.value = res.data?.total || 0
    // 对未完成任务启动轮询，使进度条平滑递增（含刷新/重进页面的场景）。
    history.value.forEach((task) => {
      if (['processing', 'pending', 'queued'].includes(task.status)) {
        startPoll(
          task.task_id,
          () => fetchHistory(),
          () => fetchHistory(),
          (data: any) => patchWeeklyProgress(task.task_id, data)
        )
      }
    })
  } catch {
    /* 拦截器已提示 */
  } finally {
    if (request === historyRequest) historyLoading.value = false
  }
}

// 轮询每拍把上游实时进度/状态写回对应 history 行（不重拉列表，避免闪烁）。
function patchWeeklyProgress(taskId: string, data: any) {
  const idx = history.value.findIndex((t) => t.task_id === taskId)
  if (idx === -1) return
  const row = history.value[idx] as any
  if (data?.progress !== undefined) row.progress = Number(data.progress) || 0
  if (data?.status) row.status = data.status
}

function onHistoryPage(page: number) {
  historyPage.value = page
  fetchHistory()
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

// ============ 状态展示 ============
// 下载链接 24 小时后过期（从创建时间起算），与后端 history 的 download_expired 逻辑一致。
function isExpired(task: YouyouWeeklyHistoryRow) {
  if (task.status !== 'completed') return false
  const t = new Date(task.create_time).getTime()
  if (Number.isNaN(t)) return true
  return Date.now() - t > 86400 * 1000
}

function statusText(task: YouyouWeeklyHistoryRow) {
  if (task.status === 'completed') return isExpired(task) ? '下载链接已过期' : '已完成'
  if (task.status === 'failed') return '失败'
  if (task.status === 'pending') return '等待中'
  return '生成中'
}

function statusColor(task: YouyouWeeklyHistoryRow) {
  if (task.status === 'completed') return isExpired(task) ? 'gray' : 'green'
  if (task.status === 'failed') return 'red'
  if (task.status === 'pending') return 'gray'
  return 'orange'
}

function taskPercent(task: YouyouWeeklyHistoryRow) {
  if (task.status === 'completed' || task.status === 'failed') return 100
  return Number((task as any).progress) || 0
}

function progressStatus(task: YouyouWeeklyHistoryRow): 'success' | 'danger' | 'normal' {
  if (task.status === 'completed') return 'success'
  if (task.status === 'failed') return 'danger'
  return 'normal'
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
  gap: 16px;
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
  flex-shrink: 0;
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
