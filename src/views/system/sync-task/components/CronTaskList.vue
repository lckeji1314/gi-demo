<template>
  <div class="cron-task-list">
    <div class="cron-toolbar">
      <div class="cron-toolbar__stat">
        <span class="num">{{ cronTaskList.length }}</span> 个任务
        <span class="divider">·</span>
        <span class="num on">{{ enabledCount }}</span> 启用
      </div>
      <a-button size="small" :loading="cronLoading" @click="fetchCronTasks">
        <template #icon><IconRefresh /></template>
        刷新
      </a-button>
    </div>

    <a-spin :loading="cronLoading" style="display:block">
      <a-row :gutter="[14, 14]">
        <a-col v-for="task in cronTaskList" :key="task.task_key" :xs="24" :sm="12" :md="8" :lg="6" :xl="6">
          <div class="task-card" :class="{ 'is-off': !task.manual && !task.is_enabled, 'is-manual': task.manual }" @click="task.manual ? openLogDrawer(task) : openCronDrawer(task)">
            <div class="task-card__top">
              <span class="dot" :class="task.manual ? 'off' : (task.is_enabled ? 'on' : 'off')" />
              <span class="task-card__name">{{ task.task_name }}</span>
              <a-tooltip content="查看该任务日志">
                <a-button class="log-btn" type="text" size="mini" @click.stop="openLogDrawer(task)">
                  <template #icon><IconFile /></template>
                </a-button>
              </a-tooltip>
              <a-switch v-if="!task.manual"
                v-model="task.is_enabled"
                size="small"
                @click.stop
                @change="handleCronToggle(task)"
              />
            </div>

            <div class="task-card__cron">
              <span class="cron-code">{{ task.manual ? '手动触发，无 Cron' : (task.cron_expression || '未配置') }}</span>
              <IconEdit v-if="!task.manual" class="edit-hint" />
            </div>

            <div class="task-card__foot">
              <span class="lbl">{{ task.manual ? '日志查看' : '上次执行' }}</span>
              <span class="val" :class="{ none: !task.last_run_time }">
                {{ task.manual ? '点击查看' : (task.last_run_time ? fmtTime(task.last_run_time) : '从未执行') }}
              </span>
            </div>
          </div>
        </a-col>
      </a-row>

      <a-empty v-if="!cronLoading && !cronTaskList.length" description="暂无定时任务" style="margin: 48px 0" />
    </a-spin>
  </div>

  <!-- Cron 编辑抽屉 -->
  <a-drawer
    v-model:visible="cronDrawerVisible"
    :title="`编辑定时任务 - ${currentCronTask?.task_name || ''}`"
    :width="isMobile ? '100%' : 560"
    placement="right"
    @before-ok="handleCronSave"
  >
    <a-form ref="cronFormRef" :model="cronFormData" :rules="cronRules" layout="vertical" scroll-to-first-error>
      <a-form-item label="任务名称">
        <a-input :model-value="currentCronTask?.task_name" disabled />
      </a-form-item>
      <a-form-item label="任务标识">
        <a-input :model-value="currentCronTask?.task_key" disabled />
      </a-form-item>
      <a-form-item label="是否启用">
        <a-switch v-model="cronFormData.is_enabled" />
      </a-form-item>
      <a-form-item label="Cron 表达式">
        <a-input v-model="cronFormData.cron_expression" placeholder="如: 0 */30 * * * *" allow-clear />
        <template #extra>
          <div class="cron-hint">
            <span>格式: 秒 分 时 日 月 星期</span>
            <a-link @click="openCronHelp">查看示例</a-link>
          </div>
          <div class="cron-examples">
            <span v-for="ex in cronExamples" :key="ex.value" class="cron-ex-tag" @click="cronFormData.cron_expression = ex.value">
              {{ ex.label }}
            </span>
          </div>
        </template>
      </a-form-item>
      <template v-if="currentCronTask?.task_key === 'order_submit'">
        <a-divider orientation="center">下单配置</a-divider>
        <a-row :gutter="12">
          <a-col :span="12">
            <a-form-item label="每批数量">
              <a-input-number
                v-model="cronFormData.dock_config!.dock_batch_size"
                :min="1"
                :max="500"
                :default-value="50"
                placeholder="默认 50，最大 500"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="并发数">
              <a-input-number
                v-model="cronFormData.dock_config!.dock_concurrency"
                :min="1"
                :max="10"
                :default-value="10"
                placeholder="默认 10，最大 10"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
        </a-row>
        <a-row :gutter="12">
          <a-col :span="12">
            <a-form-item label="休眠时间(秒)">
              <a-input-number
                v-model="cronFormData.dock_config!.dock_interval_sec"
                :min="1"
                :max="3600"
                :default-value="60"
                placeholder="默认 60，最小 1 秒"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
        </a-row>
      </template>
      <template v-if="currentCronTask?.task_key === 'order_sync'">
        <a-divider orientation="center">同步配置</a-divider>
        <a-alert type="info" style="margin-bottom: 16px">
          上游请求速率 ≈ 活跃订单数 ÷ 轮询间隔，与并发数无关。订单变多跑不动就调并发，
          被上游风控就调大轮询间隔。
        </a-alert>
        <a-row :gutter="12">
          <a-col :span="12">
            <a-form-item
              label="并发数"
              field="order_sync_config.sync_concurrency"
              tooltip="同时向货源发起的请求数上限。只影响队列消化速度，不影响稳态上游请求量"
            >
              <a-input-number
                v-model="cronFormData.order_sync_config!.sync_concurrency"
                :min="1"
                :max="50"
                :default-value="8"
                placeholder="默认 8，最大 50"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item
              label="轮询间隔(秒)"
              field="order_sync_config.active_cooldown_sec"
              tooltip="同一笔进行中订单两次查询之间的最小间隔。调大能显著降低上游压力，代价是进度刷新变慢"
            >
              <a-input-number
                v-model="cronFormData.order_sync_config!.active_cooldown_sec"
                :min="30"
                :max="3600"
                :default-value="120"
                placeholder="默认 120，被风控建议 300"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item
              label="请求超时(秒)"
              field="order_sync_config.request_timeout_sec"
              tooltip="单次查询货源接口的超时时间。货源较慢时调大，避免频繁超时被判为同步失败"
            >
              <a-input-number
                v-model="cronFormData.order_sync_config!.request_timeout_sec"
                :min="5"
                :max="120"
                :default-value="20"
                placeholder="默认 20，最大 120"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
        </a-row>
      </template>
      <a-form-item v-if="currentCronTask?.task_key === 'order_sync'" label="排除货源" field="order_sync_config.excluded_hids">
        <a-select
          v-model="cronFormData.order_sync_config!.excluded_hids"
          :options="excludedSourceOptions"
          :loading="sourceLoading"
          :max-tag-count="4"
          multiple
          allow-search
          allow-clear
          placeholder="选择不参与订单同步的货源，可搜索名称或 HID"
        />
        <template #extra>
          <span>留空表示不排除。选中货源的订单将跳过本任务，取消选择后恢复同步。</span>
          <a-link v-if="sourceLoadFailed" @click="loadSources">货源加载失败，点击重试</a-link>
        </template>
      </a-form-item>
      <template v-if="currentCronTask?.task_key === 'order_sync'">
        <a-form-item label="同步最近天数" field="order_sync_config.max_age_days">
          <a-input-number v-model="cronFormData.order_sync_config!.max_age_days" :min="0" :max="36500" :precision="0" style="width: 100%" />
          <template #extra>按下单时间计算，超过此天数不再自动同步；0 表示不限。放宽天数后符合条件的订单会恢复同步。</template>
        </a-form-item>
        <a-form-item label="响应排除关键词" field="order_sync_config.excluded_response_keywords">
          <a-input-tag v-model="cronFormData.order_sync_config!.excluded_response_keywords" allow-clear placeholder="输入关键词后按回车，例如：订单已超6个月" />
          <template #extra>响应包含任意关键词即停止该订单的自动同步，删除命中的关键词后恢复。留空表示不按响应排除；这些规则不限制手动同步。</template>
        </a-form-item>
        <a-form-item label="终止状态关键词" field="order_sync_config.final_status_keywords">
          <a-input-tag v-model="cronFormData.order_sync_config!.final_status_keywords" allow-clear placeholder="输入状态关键词后按回车，例如：已退款、异常" />
          <template #extra>命中时停止常规同步；同时命中低频复查关键词的订单仍每小时复查。留空表示不按状态过滤。</template>
        </a-form-item>
        <a-form-item label="低频复查状态关键词" field="order_sync_config.hourly_status_keywords">
          <a-input-tag v-model="cronFormData.order_sync_config!.hourly_status_keywords" allow-clear placeholder="输入后按回车，例如：已完成" />
          <template #extra>命中时每小时复查一次；仍遵守货源、天数和响应排除规则。留空关闭低频复查。</template>
        </a-form-item>
      </template>
      <template v-if="currentCronTask?.task_key === 'pull_order_sync'">
        <a-divider orientation="center">拉单配置</a-divider>
        <a-alert style="margin-bottom: 16px">
          在「网课 API 模板」中为货源配置「批量查单」动作，设置请求参数、字段映射和订单匹配方式。此处设置调度频率与拉取范围。
        </a-alert>
        <a-row :gutter="12">
          <a-col :span="12">
            <a-form-item label="每页条数" field="pull_order_sync_config.page_size" tooltip="单次请求上游返回的最大行数，默认 500">
              <a-input-number
                v-model="cronFormData.pull_order_sync_config!.page_size"
                :min="1"
                :max="2000"
                placeholder="默认 500，最大 2000"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="单次翻页上限" field="pull_order_sync_config.max_pages_per_run" tooltip="一次执行最多翻几页，剩余页数留到下一次执行继续（断点续页）">
              <a-input-number
                v-model="cronFormData.pull_order_sync_config!.max_pages_per_run"
                :min="1"
                :max="200"
                placeholder="默认 4，最大 200"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="单次最长秒数" field="pull_order_sync_config.max_run_seconds" tooltip="限制一次任务的运行时长，未完成的分页下次继续">
              <a-input-number
                v-model="cronFormData.pull_order_sync_config!.max_run_seconds"
                :min="1"
                :max="900"
                placeholder="默认 45，最大 900"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="水位回退秒数" field="pull_order_sync_config.overlap_seconds" tooltip="每轮从上次水位往前回退的秒数，防止边界漏单，建议 300">
              <a-input-number
                v-model="cronFormData.pull_order_sync_config!.overlap_seconds"
                :min="0"
                :max="86400"
                placeholder="建议 300"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="首次回补天数" field="pull_order_sync_config.first_backfill_days" tooltip="自动确定首次起点时使用，之后按水位增量推进；已有水位需重置后才重新回补">
              <a-input-number
                v-model="cronFormData.pull_order_sync_config!.first_backfill_days"
                :min="1"
                :max="3650"
                placeholder="默认 180"
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="请求时间单位">
              <a-select v-model="cronFormData.pull_order_sync_config!.time_unit" :options="timeUnitOptions" />
            </a-form-item>
          </a-col>
          <a-col :span="24">
            <a-form-item label="首次回补起点（Unix 秒）" field="pull_order_sync_config.initial_timestamp" tooltip="0 表示自动确定；填写正整数指定起点。即使请求使用毫秒，这里也填写秒。已有水位需重置后才生效。">
              <a-input-number v-model="cronFormData.pull_order_sync_config!.initial_timestamp" :min="0" :max="4102444800" :precision="0" style="width: 100%" />
              <template #extra>{{ pullInitialTimeHint }}</template>
            </a-form-item>
          </a-col>
          <a-col :span="24">
            <a-form-item label="限定货源hid" tooltip="留空表示所有配置了批量查单模板的货源，多个用逗号分割">
              <a-input
                v-model="cronFormData.pull_order_sync_config!.hids"
                placeholder="留空为全部，如 12,15"
                allow-clear
                style="width: 100%"
              />
            </a-form-item>
          </a-col>
        </a-row>
        <a-form-item label="同步水位">
          <a-button status="warning" :disabled="!currentCronTask?.id || cronSaveLoading" :loading="resetStateLoading" @click="confirmResetState">
            重置同步水位
          </a-button>
          <template #extra>保存配置不会清除分页进度。重置会清除全部货源水位，下次按已保存的配置重新回补；修改起点后请先保存。</template>
        </a-form-item>
      </template>
      <a-form-item label="执行说明">
        <span class="cron-desc">{{ currentCronTask?.description || '无' }}</span>
      </a-form-item>
    </a-form>
    <template #footer>
      <a-button @click="cronDrawerVisible = false">取消</a-button>
      <a-button type="primary" :loading="cronSaveLoading" @click="handleCronSave">保存</a-button>
    </template>
  </a-drawer>

  <!-- 任务日志抽屉 -->
  <a-drawer
    v-model:visible="logDrawerVisible"
    :title="`任务日志 - ${logTask?.task_name || ''}`"
    :width="isMobile ? '100%' : 920"
    placement="right"
    :footer="false"
    unmount-on-close
  >
    <TaskLogViewer v-if="logDrawerVisible && logTaskType" :task-type="logTaskType" />
    <a-empty v-else-if="logDrawerVisible" description="该任务暂无对应日志类型" />
  </a-drawer>
</template>

<script setup lang="ts">
import type { FieldRule, FormInstance } from '@arco-design/web-vue'
import type { CronTaskItem, OrderSyncConfig, PullOrderSyncConfig, SaveCronTaskParams } from '@/apis/system/syncTask'
import { Message, Modal } from '@arco-design/web-vue'
import { IconEdit, IconFile, IconRefresh } from '@arco-design/web-vue/es/icon'
import dayjs from 'dayjs'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { baseAPI as sourceAPI } from '@/apis/system/dept'
import { getCronTaskList, resetCronTaskState, saveCronTask, taskKeyToLogType } from '@/apis/system/syncTask'
import TaskLogViewer from '@/views/system/cron-task/components/TaskLogViewer.vue'

defineOptions({ name: 'CronTaskList' })

// ISO / 标准时间统一显示成 YYYY-MM-DD HH:mm:ss
const fmtTime = (t?: string) => {
  if (!t) return ''
  const d = dayjs(t)
  return d.isValid() ? d.format('YYYY-MM-DD HH:mm:ss') : t
}

const logDrawerVisible = ref(false)
const logTask = ref<CronTaskItem | null>(null)
const logTaskType = computed(() => (logTask.value ? taskKeyToLogType[logTask.value.task_key] || '' : ''))

const openLogDrawer = (task: CronTaskItem) => {
  logTask.value = task
  logDrawerVisible.value = true
}

const isMobile = ref(false)

const checkMobile = () => {
  isMobile.value = window.innerWidth <= 768
}

const cronTaskList = ref<CronTaskItem[]>([])
const enabledCount = computed(() => cronTaskList.value.filter((t) => !t.manual && t.is_enabled).length)
const cronLoading = ref(false)
const cronDrawerVisible = ref(false)
const cronSaveLoading = ref(false)
const currentCronTask = ref<CronTaskItem | null>(null)
const cronFormRef = ref<FormInstance>()
const resetStateLoading = ref(false)
const defaultOrderSyncConfig: OrderSyncConfig = {
  sync_concurrency: 8,
  active_cooldown_sec: 120,
  request_timeout_sec: 20,
  excluded_hids: [],
  max_age_days: 0,
  excluded_response_keywords: [],
  final_status_keywords: ['已完成', '已完成学习', '已完结', '已退款', '异常', 'done'],
  hourly_status_keywords: ['已完成']
}
const defaultPullOrderSyncConfig: PullOrderSyncConfig = {
  page_size: 500,
  max_pages_per_run: 4,
  max_run_seconds: 45,
  overlap_seconds: 300,
  first_backfill_days: 180,
  initial_timestamp: 0,
  time_unit: 'seconds',
  hids: ''
}
const timeUnitOptions = [
  { label: '秒（10 位时间戳）', value: 'seconds' },
  { label: '毫秒（13 位时间戳）', value: 'milliseconds' }
]
const cronRules: Record<string, FieldRule[]> = Object.fromEntries([
  ['page_size', 1, 2000, '每页条数'],
  ['max_pages_per_run', 1, 200, '单次翻页上限'],
  ['max_run_seconds', 1, 900, '单次最长秒数'],
  ['overlap_seconds', 0, 86400, '水位回退秒数'],
  ['first_backfill_days', 1, 3650, '首次回补天数'],
  ['initial_timestamp', 0, 4102444800, '首次回补起点']
].map(([key, min, max, label]) => [`pull_order_sync_config.${key}`, [{
  validator(value: unknown, callback: (error?: string) => void) {
    callback(typeof value === 'number' && Number.isInteger(value) && value >= Number(min) && value <= Number(max)
      ? undefined
      : `${label}须为 ${min}～${max} 之间的整数`)
  }
}]]))

const cronFormData = reactive<SaveCronTaskParams>({
  task_key: '',
  is_enabled: true,
  cron_expression: '',
  dock_config: {
    dock_batch_size: 50,
    dock_concurrency: 10,
    dock_interval_sec: 60
  },
  order_sync_config: { ...defaultOrderSyncConfig },
  pull_order_sync_config: { ...defaultPullOrderSyncConfig }
})

const sourceOptions = ref<{ label: string, value: string }[]>([])
const sourceLoading = ref(false)
const sourceLoadFailed = ref(false)
const excludedSourceOptions = computed(() => {
  const known = new Set(sourceOptions.value.map((source) => source.value))
  const missing = (cronFormData.order_sync_config?.excluded_hids || [])
    .filter((hid) => !known.has(hid))
    .map((hid) => ({ value: hid, label: `HID: ${hid}（未在货源列表中）` }))
  return [...sourceOptions.value, ...missing]
})
const loadSources = async () => {
  if (sourceLoading.value) return
  sourceLoading.value = true
  sourceLoadFailed.value = false
  try {
    const options: { label: string, value: string }[] = []
    for (let page = 1; ; page++) {
      const { data } = await sourceAPI.getList({ page, pageSize: 200 })
      const records = data.records || []
      options.push(...records.map((source) => ({ value: String(source.hid), label: `${source.name || source.pt || '未命名货源'}（HID: ${source.hid}）` })))
      if (!records.length || options.length >= data.total) break
    }
    sourceOptions.value = options
  } catch {
    sourceLoadFailed.value = true
  } finally {
    sourceLoading.value = false
  }
}

const pullInitialTimeHint = computed(() => {
  const timestamp = cronFormData.pull_order_sync_config?.initial_timestamp
  return timestamp ? `对应本地时间：${dayjs.unix(timestamp).format('YYYY-MM-DD HH:mm:ss')}` : '自动从最早订单与首次回补天数确定起点'
})

const cronExamples = [
  { label: '每分钟', value: '0 * * * * *' },
  { label: '每30分钟', value: '0 */30 * * * *' },
  { label: '每小时', value: '0 0 * * * *' },
  { label: '每两小时', value: '0 0 */2 * * *' },
  { label: '每天凌晨', value: '0 0 0 * * *' },
  { label: '每天8点', value: '0 0 8 * * *' },
  { label: '每周一', value: '0 0 0 * * 1' },
  { label: '每月1号', value: '0 0 0 1 * *' }
]

const fetchCronTasks = async () => {
  cronLoading.value = true
  try {
    const res = await getCronTaskList()
    cronTaskList.value = res.data || []
  } finally {
    cronLoading.value = false
  }
}

const openCronDrawer = (task: CronTaskItem) => {
  currentCronTask.value = task
  cronFormData.task_key = task.task_key
  cronFormData.is_enabled = task.is_enabled
  cronFormData.cron_expression = task.cron_expression || ''
  if (task.dock_config) {
    cronFormData.dock_config = { ...task.dock_config }
  } else {
    cronFormData.dock_config = {
      dock_batch_size: 50,
      dock_concurrency: 10,
      dock_interval_sec: 60
    }
  }
  cronFormData.order_sync_config = {
    ...defaultOrderSyncConfig,
    ...(task.order_sync_config || {}),
    excluded_hids: [...(task.order_sync_config?.excluded_hids || [])],
    excluded_response_keywords: [...(task.order_sync_config?.excluded_response_keywords || [])],
    final_status_keywords: [...(task.order_sync_config?.final_status_keywords || defaultOrderSyncConfig.final_status_keywords || [])],
    hourly_status_keywords: [...(task.order_sync_config?.hourly_status_keywords || defaultOrderSyncConfig.hourly_status_keywords || [])]
  }
  cronFormData.pull_order_sync_config = {
    ...defaultPullOrderSyncConfig,
    ...(task.pull_order_sync_config || {})
  }
  cronDrawerVisible.value = true
  if (task.task_key === 'order_sync') void loadSources()
  cronFormRef.value?.clearValidate()
}

const handleCronSave = async () => {
  if (cronSaveLoading.value) return false
  if (!cronFormRef.value) return false
  const errors = await cronFormRef.value.validate()
  if (errors) return false
  cronSaveLoading.value = true
  try {
    const payload: SaveCronTaskParams = { ...cronFormData }
    if (payload.task_key !== 'order_submit') {
      delete payload.dock_config
    }
    if (payload.task_key !== 'order_sync') {
      delete payload.order_sync_config
    }
    if (payload.task_key !== 'pull_order_sync') {
      delete payload.pull_order_sync_config
    }
    await saveCronTask(payload)
    Message.success('保存成功')
    cronDrawerVisible.value = false
    fetchCronTasks()
  } finally {
    cronSaveLoading.value = false
  }
}

const confirmResetState = () => {
  Modal.warning({
    title: '重置批量拉单同步水位',
    content: '将清除全部货源的分页进度和同步水位。下次执行会按已保存的回补起点重新拉取；本窗口未保存的修改不会生效。确定重置？',
    hideCancel: false,
    okText: '重置水位',
    onBeforeOk: async () => {
      resetStateLoading.value = true
      try {
        await resetCronTaskState('pull_order_sync')
        Message.success('同步水位已重置，下次执行将重新回补')
        return true
      } catch {
        return false
      } finally {
        resetStateLoading.value = false
      }
    }
  })
}

const handleCronToggle = async (task: CronTaskItem) => {
  try {
    await saveCronTask({ task_key: task.task_key, is_enabled: task.is_enabled })
    Message.success('状态已切换')
  } catch {
    task.is_enabled = !task.is_enabled
  }
}

const openCronHelp = () => {
  Modal.info({
    title: 'Cron 表达式说明',
    content:
      '格式: 秒 分 时 日 月 星期\n\n'
      + '示例:\n'
      + '0 */5 * * * * — 每5分钟\n'
      + '0 */30 * * * * — 每30分钟\n'
      + '0 0 * * * * — 每小时整点\n'
      + '0 0 */2 * * * — 每两小时\n'
      + '0 0 0 * * * — 每天凌晨\n'
      + '0 0 8 * * * — 每天8点\n'
      + '0 0 0 * * 1    — 每周一凌晨\n'
      + '0 0 0 1 * * — 每月1号凌晨'
  })
}

onMounted(() => {
  checkMobile()
  window.addEventListener('resize', checkMobile)
  fetchCronTasks()
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', checkMobile)
})
</script>

<style lang="scss" scoped>
.cron-task-list {
  padding: 2px;
}

.cron-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;

  &__stat {
    font-size: 13px;
    color: var(--color-text-3);

    .num {
      margin-right: 2px;
      font-size: 18px;
      font-weight: 700;
      color: var(--color-text-1);
      &.on { color: rgb(var(--green-6)); }
    }
    .divider { margin: 0 10px; color: var(--color-text-4); }
  }
}

.task-card {
  position: relative;
  height: 100%;
  padding: 16px 16px 14px;
  overflow: hidden;
  cursor: pointer;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.2s, box-shadow 0.2s, transform 0.2s;

  // 左侧细色条：启用=主色，禁用=灰
  &::before {
    position: absolute;
    top: 0;
    bottom: 0;
    left: 0;
    width: 3px;
    content: '';
    background: rgb(var(--primary-6));
    transition: background 0.2s;
  }

  &.is-off::before { background: var(--color-fill-3); }

  &:hover {
    border-color: rgb(var(--primary-5));
    box-shadow: 0 6px 18px -8px rgb(var(--primary-6), 0.35);
    transform: translateY(-2px);

    .edit-hint { opacity: 1; }
  }

  &__top {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-bottom: 14px;

    .dot {
      flex-shrink: 0;
      width: 7px;
      height: 7px;
      border-radius: 50%;
      &.on { background: rgb(var(--green-6)); box-shadow: 0 0 0 3px rgb(var(--green-6), 0.15); }
      &.off { background: var(--color-fill-4); }
    }

    .log-btn {
      color: var(--color-text-3);
      &:hover { color: rgb(var(--primary-6)); }
    }
  }

  &__name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 14px;
    font-weight: 600;
    color: var(--color-text-1);
    white-space: nowrap;
  }

  &__cron {
    display: flex;
    gap: 8px;
    align-items: center;
    padding: 7px 10px;
    background: var(--color-fill-1);
    border-radius: 7px;

    .cron-code {
      flex: 1;
      font-family: 'JetBrains Mono', 'Courier New', monospace;
      font-size: 12.5px;
      color: var(--color-text-2);
      letter-spacing: 0.3px;
    }

    .edit-hint {
      font-size: 13px;
      color: var(--color-text-3);
      opacity: 0;
      transition: opacity 0.2s;
    }
  }

  &__foot {
    display: flex;
    gap: 6px;
    align-items: center;
    margin-top: 12px;
    font-size: 12px;

    .lbl { color: var(--color-text-4); }
    .val { color: var(--color-text-2); &.none { font-style: italic; color: var(--color-text-4); } }
  }
}

.cron-hint {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 4px;
  font-size: 12px;
  color: var(--color-text-3);
}

.cron-examples {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 10px;

  .cron-ex-tag {
    padding: 2px 10px;
    font-size: 12px;
    color: var(--color-text-2);
    cursor: pointer;
    background: var(--color-fill-reading);
    border: 1px solid var(--color-border);
    border-radius: 4px;
    transition: all 0.2s;

    &:hover {
      color: var(--color-primary);
      background: var(--color-fill-reading-hover);
      border-color: var(--color-primary);
    }
  }
}

.cron-desc {
  font-size: 13px;
  color: var(--color-text-3);
}

@media (width <= 768px) {
  .task-card__cron .cron-code {
    word-break: break-all;
  }
}
</style>
