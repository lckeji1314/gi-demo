<template>
  <div>
    <a-divider>分配跑步时间</a-divider>

    <div v-show="editing" class="allocator-editor">
      <div class="allocator-toolbar">
        <a-space wrap>
          <a-checkbox v-model="timePrefer.isActive" @change="regenerateAll">尽量早于</a-checkbox>
          <a-time-picker
            v-model="timePrefer.endTime"
            format="HH:mm"
            :disabled="!timePrefer.isActive"
            style="width: 120px;"
            @change="regenerateAll"
          />
          <a-button type="outline" size="small" @click="() => addRunParam()">增加时段</a-button>
        </a-space>
        <a-tooltip
          v-if="validationMessage"
          position="top"
          :trigger="['hover', 'click']"
          :content="validationMessage"
        >
          <a-button type="text" size="small" class="allocator-help-trigger warning">
            <template #icon><IconInfoCircle /></template>
            时间提示
          </a-button>
        </a-tooltip>
      </div>

      <div v-for="(param, paramIndex) in runParamList" :key="param.id" class="run-param-panel">
        <div class="run-param-header">
          <strong>时段 {{ paramIndex + 1 }}</strong>
          <a-button
            type="text"
            status="danger"
            size="small"
            :disabled="runParamList.length === 1"
            @click="removeRunParam(param.id)"
          >
            删除时段
          </a-button>
        </div>

        <a-form-item label="跑步时段">
          <template #label>
            <span class="form-label-with-help">
              跑步时段
              <a-tooltip
                position="top"
                :trigger="['hover', 'click']"
                content="可选择官方时段，也可以手动调整范围；系统会在选中范围内随机生成跑步时间。"
              >
                <IconInfoCircle class="label-help-icon" />
              </a-tooltip>
            </span>
          </template>
          <div class="time-range-list">
            <div v-for="slot in param.timeRanges" :key="slot.id" class="time-range-row">
              <a-checkbox v-model="slot.isSelect" @change="regenerateAll">
                {{ formatTimeItem(slot) }}
              </a-checkbox>
              <a-time-picker
                v-model="slot.range"
                type="time-range"
                format="HH:mm"
                :disabled="!slot.isSelect"
                style="width: 210px;"
                @change="regenerateAll"
              />
              <a-button type="text" size="mini" :disabled="!slot.isSelect" @click="setRangeToNow(slot)">
                Now
              </a-button>
              <a-tooltip
                v-if="slot.tip"
                position="top"
                :trigger="['hover', 'click']"
                :content="slot.tip"
              >
                <a-button type="text" size="small" class="allocator-help-trigger warning">
                  <template #icon><IconInfoCircle /></template>
                  时段说明
                </a-button>
              </a-tooltip>
            </div>
          </div>
        </a-form-item>

        <a-form-item label="开始日期">
          <a-date-picker
            v-model="param.startDate"
            format="YYYY-MM-DD"
            value-format="YYYY-MM-DD"
            :disabled-date="disabledStartDate"
            style="width: 100%;"
            @change="regenerateAll"
          />
        </a-form-item>

        <a-form-item label="天数">
          <a-input-number
            v-model="param.days"
            :min="1"
            :step="1"
            style="width: 100%;"
            @change="regenerateAll"
          />
        </a-form-item>

        <a-form-item label="按周">
          <a-checkbox-group v-model="param.weeks" @change="regenerateAll">
            <a-checkbox v-for="item in weekOptions" :key="item.value" :value="item.value">
              {{ item.label }}
            </a-checkbox>
          </a-checkbox-group>
        </a-form-item>

        <a-form-item label="本段时间">
          <div v-if="param.taskList.length > 0" class="task-tags-container compact">
            <a-tag v-for="item in param.taskList" :key="item.ts" color="blue" size="medium">
              {{ item.text }}
            </a-tag>
          </div>
          <span v-else style="color: var(--color-text-3);">没有</span>
        </a-form-item>
      </div>

      <div class="allocator-actions">
        <span v-if="isEdit" class="allocator-meta">可修改次数：{{ initialRunCount || taskList.length }}</span>
        <span class="allocator-meta strong">总计：{{ generatedCount }} 次</span>
        <a-button type="primary" status="success" @click="finishEditing">分配完成</a-button>
      </div>
    </div>

    <a-form-item label="跑步时间">
      <div v-if="taskList.length === 0 && !editing">
        <span style="color: var(--color-text-3);">暂未分配时间</span>
        <a-button type="primary" size="small" style="margin-left: 12px;" @click="startEditing">开始分配</a-button>
      </div>
      <div v-if="taskList.length > 0" class="task-tags-container">
        <a-tag v-for="(item, index) in taskList" :key="`${item.start_time}-${index}`" color="blue" size="medium">
          {{ item.start_time }}
        </a-tag>
      </div>
    </a-form-item>
  </div>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { computed, reactive, ref, watch } from 'vue'
import IconInfoCircle from '@arco-design/web-vue/es/icon/icon-info-circle'

interface TimeSlot {
  id: string
  name: string
  beg: string
  end: string
  range: string[]
  isSelect: boolean
  isFree?: boolean
  min_dis?: number
  min_sec?: number
  max_sec?: number
  week?: number[]
  tip?: string
}

interface RunParam {
  id: string
  startDate: string
  days: number
  weeks: number[]
  timeRanges: TimeSlot[]
  taskList: GeneratedTask[]
}

interface GeneratedTask {
  ts: number
  text: string
  start_time: string
}

const props = withDefaults(defineProps<{
  taskList: any[]
  isEdit: boolean
  initialRunCount: number
  timeSlotList?: any[]
  startDate?: string | Date | null
  laterNow?: boolean
}>(), {
  taskList: () => [],
  initialRunCount: 1,
  timeSlotList: () => [],
  startDate: null,
  laterNow: true
})

const emit = defineEmits<{
  (e: 'update:taskList', list: any[]): void
}>()

const editing = ref(false)
const runParamList = ref<RunParam[]>([])
const validationMessage = ref('')
let idSeed = 0

const timePrefer = reactive({
  isActive: false,
  endTime: '17:00'
})

const weekOptions = [
  { label: '周一', value: 1 },
  { label: '周二', value: 2 },
  { label: '周三', value: 3 },
  { label: '周四', value: 4 },
  { label: '周五', value: 5 },
  { label: '周六', value: 6 },
  { label: '周日', value: 0 }
]

const generatedCount = computed(() =>
  runParamList.value.reduce((sum, item) => sum + item.taskList.length, 0)
)

watch(() => props.initialRunCount, (val) => {
  if (runParamList.value.length === 1) {
    runParamList.value[0].days = val || 1
    regenerateAll()
  }
}, { immediate: false })

watch(() => props.timeSlotList, () => {
  if (editing.value || runParamList.value.length > 0) {
    rebuildTimeRanges()
    regenerateAll()
  }
}, { deep: true })

watch(() => props.startDate, () => {
  if (runParamList.value.length > 0) {
    runParamList.value.forEach((item) => {
      item.startDate = resolveStartDate()
    })
    regenerateAll()
  }
})

function startEditing() {
  editing.value = true
  ensureRunParam()
}

function stopEditing() {
  editing.value = false
}

function finishEditing() {
  if (validateTaskSpacing(props.taskList)) {
    editing.value = false
  }
}

function reset() {
  editing.value = false
  validationMessage.value = ''
  timePrefer.isActive = false
  timePrefer.endTime = '17:00'
  runParamList.value = []
  emit('update:taskList', [])
}

function ensureRunParam() {
  if (runParamList.value.length === 0) {
    addRunParam(props.initialRunCount || 1)
  }
}

function addRunParam(days = 1) {
  runParamList.value.push({
    id: `param-${Date.now()}-${idSeed++}`,
    startDate: resolveStartDate(),
    days,
    weeks: [1, 2, 3, 4, 5, 6, 0],
    timeRanges: buildTimeRanges(),
    taskList: []
  })
  regenerateAll()
}

function removeRunParam(id: string) {
  if (runParamList.value.length === 1) return
  runParamList.value = runParamList.value.filter((item) => item.id !== id)
  regenerateAll()
}

function rebuildTimeRanges() {
  runParamList.value.forEach((item) => {
    const selectedByName = new Map(item.timeRanges.map((slot) => [slot.name, slot.isSelect]))
    item.timeRanges = buildTimeRanges().map((slot) => ({
      ...slot,
      isSelect: selectedByName.get(slot.name) ?? slot.isSelect
    }))
  })
}

function regenerateAll() {
  validationMessage.value = ''
  const allTasks: GeneratedTask[] = []
  runParamList.value.forEach((param) => {
    param.taskList = generateForParam(param)
    allTasks.push(...param.taskList)
  })
  allTasks.sort((a, b) => a.ts - b.ts)
  validateTaskSpacing(allTasks, true)
  emit('update:taskList', allTasks.map((item) => ({ start_time: item.start_time })))
}

function generateForParam(param: RunParam): GeneratedTask[] {
  if (!param.startDate || !param.days || param.weeks.length === 0) return []
  const selected = param.timeRanges.filter((item) => {
    const range = normalizeSlotRange(item, false)
    return item.isSelect && range.endSec > range.startSec
  })
  if (selected.length === 0) return []
  if (!param.weeks.some((day) => Number.isInteger(day) && day >= 0 && day <= 6 && selected.some((slot) => !slot.week || slot.week.includes(day)))) return []

  const tasks: GeneratedTask[] = []
  const cursor = parseDate(param.startDate)
  while (tasks.length < param.days && Number.isFinite(cursor.getTime())) {
    const day = cursor.getDay()
    if (param.weeks.includes(day)) {
      const availableSlots = selected.filter((slot) => !slot.week || slot.week.includes(day))
      const generated = generateTaskInDate(cursor, availableSlots, tasks.length === 0 && isSameDay(cursor, parseDate(param.startDate)))
      if (generated) {
        tasks.push(generated)
      }
    }
    cursor.setDate(cursor.getDate() + 1)
  }
  if (tasks.length < param.days) {
    validationMessage.value = `可用时段不足，仅生成 ${tasks.length} 次`
  }
  return tasks
}

function generateTaskInDate(date: Date, slots: TimeSlot[], isFirstTask: boolean): GeneratedTask | null {
  if (slots.length === 0) return null
  const now = new Date()
  const today = isSameDay(date, now)
  const avoidPast = today && props.laterNow && isFirstTask
  const sourceSlots = avoidPast ? [slots[slots.length - 1]] : slots
  const usable = sourceSlots
    .map((slot) => normalizeSlotRange(slot, avoidPast))
    .filter((slot) => slot.endSec > slot.startSec)

  if (usable.length === 0) return null
  const chosen = usable[Math.floor(Math.random() * usable.length)]
  const randomSec = chosen.startSec + Math.floor(Math.random() * Math.max(1, chosen.endSec - chosen.startSec + 1))
  const taskDate = new Date(date)
  taskDate.setHours(0, 0, 0, 0)
  const ts = taskDate.getTime() + randomSec * 1000
  return {
    ts,
    text: formatTaskText(new Date(ts)),
    start_time: formatDateTime(new Date(ts))
  }
}

function normalizeSlotRange(slot: TimeSlot, avoidPast: boolean) {
  let startSec = parseTimeToMinutes(slot.range?.[0] || slot.beg) * 60 + 90
  let endSec = parseTimeToMinutes(slot.range?.[1] || slot.end) * 60 - 90

  if (endSec <= startSec) {
    startSec = parseTimeToMinutes(slot.range?.[0] || slot.beg) * 60
    endSec = parseTimeToMinutes(slot.range?.[1] || slot.end) * 60
  }

  if (timePrefer.isActive && timePrefer.endTime) {
    const preferEndSec = parseTimeToMinutes(timePrefer.endTime) * 60 - 30
    if (preferEndSec > startSec && preferEndSec < endSec) {
      endSec = preferEndSec
    }
  }

  if (avoidPast) {
    const now = new Date()
    const nowSec = now.getHours() * 3600 + now.getMinutes() * 60 + now.getSeconds()
    if (nowSec > endSec) {
      return { startSec: 0, endSec: 0 }
    }
    startSec = Math.max(startSec, nowSec)
  }

  return { startSec, endSec }
}

function validateTaskSpacing(list: any[], silent = false) {
  const sorted = list
    .map((item) => ({
      ts: item.ts || new Date(item.start_time).getTime(),
      text: item.text || item.start_time
    }))
    .filter((item) => Number.isFinite(item.ts))
    .sort((a, b) => a.ts - b.ts)

  for (let i = 1; i < sorted.length; i += 1) {
    if (sorted[i].ts - sorted[i - 1].ts < 30 * 60 * 1000) {
      const msg = `跑步时间过于接近：${sorted[i - 1].text} 和 ${sorted[i].text}`
      validationMessage.value = msg
      if (!silent) Message.error(msg)
      return false
    }
  }
  validationMessage.value = ''
  return true
}

function buildTimeRanges(): TimeSlot[] {
  const source = props.timeSlotList && props.timeSlotList.length > 0
    ? props.timeSlotList
    : [{ isFree: true, name: '时间距离无限制', beg: '06:00', end: '23:00', min_sec: 180, max_sec: 720, min_dis: 1 }]

  return source.map((item: any, index: number) => {
    const beg = normalizeTimeText(item.re_beg ? minutesToTime(Number(item.re_beg)) : item.beg || '06:00')
    const end = normalizeTimeText(item.re_end ? minutesToTime(Number(item.re_end)) : item.end || '23:00')
    return {
      id: `slot-${index}-${item.name || ''}`,
      name: item.name || `时段${index + 1}`,
      beg,
      end,
      range: [clampStartTime(beg), clampEndTime(end)],
      isSelect: index === 0,
      isFree: Boolean(item.isFree),
      min_dis: Number(item.min_dis || item.minDistance || 0),
      min_sec: Number(item.min_sec || 0),
      max_sec: Number(item.max_sec || 0),
      week: Array.isArray(item.week) ? item.week : undefined
    }
  })
}

function formatTimeItem(slot: TimeSlot) {
  if (slot.isFree) return `${slot.name}(可任意修改)`
  const weekText = slot.week && slot.week.length
    ? `,周${slot.week.map((item) => ['日', '一', '二', '三', '四', '五', '六'][item]).join('')}`
    : ''
  const disText = slot.min_dis ? `,${slot.min_dis}km` : ''
  return `${slot.name ? `${slot.name}:` : ''}${slot.beg}~${slot.end}${disText}${weekText}`
}

function setRangeToNow(slot: TimeSlot) {
  const now = new Date()
  const start = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`
  const next = new Date(now.getTime() + 60 * 1000)
  const endHour = next.getDate() === now.getDate() ? next.getHours() : 23
  const endMinute = next.getDate() === now.getDate() ? next.getMinutes() : 59
  const end = `${String(endHour).padStart(2, '0')}:${String(endMinute).padStart(2, '0')}`
  slot.range = [start, end]
  regenerateAll()
}

function resolveStartDate() {
  if (props.startDate) {
    if (props.startDate instanceof Date) return formatDate(props.startDate)
    return String(props.startDate).slice(0, 10)
  }
  return formatDate(new Date())
}

function disabledStartDate(current?: Date) {
  if (!current) return false
  const min = props.startDate
    ? parseDate(resolveStartDate())
    : new Date(new Date().setHours(0, 0, 0, 0))
  return current.getTime() < min.getTime()
}

function parseDate(value: string) {
  const [year, month, day] = value.split('-').map(Number)
  return new Date(year, (month || 1) - 1, day || 1)
}

function isSameDay(a: Date, b: Date) {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate()
}

function parseTimeToMinutes(value: string) {
  const [hour, minute] = normalizeTimeText(value).split(':').map(Number)
  return hour * 60 + minute
}

function normalizeTimeText(value: string) {
  if (!value) return '00:00'
  const text = String(value)
  const match = text.match(/(\d{1,2}):?(\d{2})?/)
  if (!match) return '00:00'
  const hour = Math.min(23, Math.max(0, Number(match[1] || 0)))
  const minute = Math.min(59, Math.max(0, Number(match[2] || 0)))
  return `${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')}`
}

function minutesToTime(minutes: number) {
  const hour = Math.floor(minutes / 60)
  const minute = minutes % 60
  return `${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')}`
}

function clampStartTime(value: string) {
  const minutes = Math.max(parseTimeToMinutes(value), 360)
  return minutesToTime(minutes)
}

function clampEndTime(value: string) {
  const minutes = Math.min(parseTimeToMinutes(value), 1410)
  return minutesToTime(minutes)
}

function formatDate(value: Date) {
  return `${value.getFullYear()}-${String(value.getMonth() + 1).padStart(2, '0')}-${String(value.getDate()).padStart(2, '0')}`
}

function formatDateTime(value: Date) {
  return `${formatDate(value)} ${String(value.getHours()).padStart(2, '0')}:${String(value.getMinutes()).padStart(2, '0')}:${String(value.getSeconds()).padStart(2, '0')}`
}

function formatTaskText(value: Date) {
  return `${value.getMonth() + 1}月${value.getDate()}日${String(value.getHours()).padStart(2, '0')}:${String(value.getMinutes()).padStart(2, '0')}`
}

defineExpose({ editing, startEditing, stopEditing, reset, validateTaskSpacing })
</script>

<style scoped>
.allocator-editor {
  margin-bottom: 12px;
}

.allocator-toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.allocator-help-trigger {
  height: 26px;
  padding: 0 6px;
  color: var(--color-text-2);
  border-radius: 4px;
}

.allocator-help-trigger:hover {
  color: rgb(var(--arcoblue-6));
  background-color: var(--color-fill-2);
}

.allocator-help-trigger.warning {
  color: rgb(var(--orange-6));
}

.run-param-panel {
  padding: 12px;
  margin-bottom: 12px;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
}

.run-param-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.form-label-with-help {
  display: inline-flex;
  gap: 4px;
  align-items: center;
}

.label-help-icon {
  font-size: 15px;
  color: var(--color-text-3);
  cursor: help;
}

.label-help-icon:hover {
  color: rgb(var(--arcoblue-6));
}

.time-range-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
}

.time-range-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.allocator-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: center;
  margin-bottom: 12px;
}

.allocator-meta {
  font-size: 13px;
  color: var(--color-text-2);
}

.allocator-meta.strong {
  font-weight: 500;
  color: rgb(var(--arcoblue-6));
}

.task-tags-container {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  width: 100%;
  min-height: 48px;
  padding: 12px;
  background-color: var(--color-fill-2);
  border-radius: 4px;
}

.task-tags-container.compact {
  min-height: auto;
  padding: 8px;
}

@media screen and (width <= 576px) {
  .time-range-row :deep(.arco-picker) {
    width: 100% !important;
  }
}
</style>
