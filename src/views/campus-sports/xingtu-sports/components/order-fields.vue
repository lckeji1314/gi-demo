<template>
  <a-form ref="FormRef" :model="form" :disabled="disabled" layout="vertical" :class="{ 'compact-order-form': compact }">
    <a-grid :key="form.project_id" :cols="{ xs: 1, sm: 2 }" :col-gap="compact ? 12 : 20">
      <a-grid-item :span="compact && !project?.is_school ? 2 : 1" :class="{ 'mobile-single-column': compact }">
        <a-form-item field="project_id" label="运动项目" :rules="[{ required: true, message: '请选择运动项目' }]">
          <a-select v-model="form.project_id" placeholder="选择项目" :options="projectOptions" />
        </a-form-item>
      </a-grid-item>
      <a-grid-item v-if="project?.is_school">
        <a-form-item field="school" label="学校" :rules="[{ required: true, message: '请选择学校' }]">
          <a-select v-model="form.school" :loading="schoolLoading" :options="schools" placeholder="搜索学校" allow-search />
        </a-form-item>
      </a-grid-item>
      <a-grid-item v-if="!batch">
        <a-form-item field="account" :label="isStudent ? '姓名' : '账号'" :rules="[{ required: true, message: '请输入姓名或账号' }]">
          <a-input v-model="form.account" :max-length="100" autocomplete="off" :placeholder="isStudent ? '请输入姓名' : '请输入运动平台账号'" />
        </a-form-item>
      </a-grid-item>
      <a-grid-item v-if="!batch">
        <a-form-item field="password" :label="isStudent ? '学号' : '密码'" :rules="[{ required: true, message: '请输入学号或密码' }]">
          <a-input v-if="isStudent" v-model="form.password" :max-length="100" placeholder="请输入学号" />
          <a-input-password v-else v-model="form.password" :max-length="100" autocomplete="new-password" placeholder="请输入运动平台密码" />
        </a-form-item>
      </a-grid-item>
      <a-grid-item v-if="project?.is_identity && !batch">
        <a-form-item field="identity_info" label="身份信息" :rules="[{ required: true, match: /^(?:\d{1,18}|\d{17}[a-z])$/i, message: '请填写有效身份号码，最多18位' }]">
          <a-input v-model="form.identity_info" :max-length="18" placeholder="请输入身份号码" />
        </a-form-item>
      </a-grid-item>
      <a-grid-item v-if="project?.is_device && !batch">
        <a-form-item field="device_info" label="设备信息" :rules="[{ required: true, message: '请输入项目要求的设备信息' }]">
          <a-input v-model="form.device_info" :max-length="255" placeholder="请输入设备型号或设备标识" />
        </a-form-item>
      </a-grid-item>
    </a-grid>
    <a-form-item v-if="!batch && project?.api_url && !isStudent" :label="compact ? undefined : '账号验证'">
      <a-space :direction="compact ? 'horizontal' : 'vertical'" fill wrap :size="8">
        <a-button :loading="verifying" :disabled="disabled || !form.account.trim() || !form.password.trim()" @click="verify()">
          {{ project.is_running ? '验证账号并获取历史轨迹' : '验证账号' }}
        </a-button>
        <a-typography-text v-if="verifyMessage" :type="verifyFailed ? 'danger' : 'secondary'" role="status">{{ verifyMessage }}</a-typography-text>
      </a-space>
    </a-form-item>
    <h3 v-if="compact" class="section-heading">跑步安排</h3>
    <a-divider v-else orientation="left">跑步安排</a-divider>
    <a-grid :cols="compact ? { xs: 2, sm: 3 } : { xs: 1, sm: 2 }" :col-gap="compact ? 12 : 20">
      <a-grid-item>
        <a-form-item field="distance" label="每次距离（km）" :rules="[{ type: 'number', min: project?.billing_method === 1 ? 0.01 : 0, message: '按公里计费时距离必须大于0' }]">
          <a-input-number v-model="form.distance" :min="0" :max="1000" :precision="2" />
        </a-form-item>
      </a-grid-item>
      <a-grid-item>
        <a-form-item field="count" label="跑步次数" :rules="[{ required: true, type: 'number', min: 1, max: 100000, message: '请输入1至100000次' }]">
          <a-input-number v-model="form.count" :min="1" :max="100000" :precision="0" />
          <template v-if="project?.billing_method === 3" #extra>学期订单仅收一次费用，下单后次数不可修改，删除不退款。</template>
        </a-form-item>
      </a-grid-item>
      <a-grid-item v-if="compact">
        <a-form-item field="pace" label="配速（分钟 / km）">
          <a-input-number v-model="form.pace" :min="0" :max="60" :precision="2" />
        </a-form-item>
      </a-grid-item>
      <a-grid-item>
        <a-form-item field="start_date" label="开始日期" :rules="[{ required: true, message: '请选择开始日期' }]">
          <a-date-picker v-model="form.start_date" value-format="YYYY-MM-DD" :disabled-date="(date) => dayjs(date).isBefore(dayjs(), 'day')" />
        </a-form-item>
      </a-grid-item>
      <a-grid-item :span="compact ? 2 : 1">
        <a-form-item field="run_time_slot" label="跑步时段">
          <RunTimeSlot v-model="form.run_time_slot" :disabled="disabled" :compact="compact" />
        </a-form-item>
      </a-grid-item>
      <a-grid-item v-if="!compact">
        <a-form-item field="pace" label="配速（分钟 / km）">
          <a-input-number v-model="form.pace" :min="0" :max="60" :precision="2" />
        </a-form-item>
      </a-grid-item>
      <a-grid-item v-if="project?.plan_name" :span="compact ? 2 : 1">
        <a-form-item field="plan_name" label="计划名称"><a-input v-model="form.plan_name" :max-length="100" placeholder="填写计划名称（选填）" /></a-form-item>
      </a-grid-item>
    </a-grid>
    <a-form-item field="run_days" label="跑步周期" :rules="[{ required: true, type: 'array', minLength: 1, message: '至少选择一天' }]">
      <a-checkbox-group v-model="form.run_days" :options="weekOptions" :class="{ 'week-options': compact }" />
    </a-form-item>
    <template v-if="project?.is_running">
      <a-form-item field="template_id" label="跑步轨迹" :rules="[{ required: true, message: '请搜索并选择轨迹' }]">
        <a-select v-model="form.template_id" :loading="trackLoading" :options="tracks" allow-search :filter-option="false" placeholder="输入关键词搜索历史轨迹或模板" @search="searchTracks" @change="changeTrack" />
      </a-form-item>
      <a-collapse :bordered="false">
        <a-collapse-item key="metrics" header="更多运动数据（选填）">
          <a-grid :cols="compact ? 2 : { xs: 1, sm: 2 }" :col-gap="compact ? 12 : 20">
            <a-grid-item v-for="item in metrics" :key="item.key">
              <a-form-item :label="item.label"><a-input-number v-model="form[item.key]" :min="0" :max="9999" :precision="item.precision" /></a-form-item>
            </a-grid-item>
          </a-grid>
        </a-collapse-item>
      </a-collapse>
    </template>
    <OrderCostPreview v-if="project && !batch" ref="CostPreviewRef" :form="form" :project="project" :disabled="disabled" :compact="compact" />
  </a-form>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { Activation, OrderForm, Project, Track } from '@/apis/campus-sports/xingtu'
import { useDebounceFn } from '@vueuse/core'
import dayjs from 'dayjs'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { getSchools, getTracks, verifyAccount } from '@/apis/campus-sports/xingtu'
import { getInitForm, weekOptions } from '@/views/campus-sports/xingtu-sports/options'
import OrderCostPreview from './order-cost-preview.vue'
import RunTimeSlot from './run-time-slot.vue'

const form = defineModel<OrderForm>({ required: true })
const props = defineProps<{ projects: Project[], batch?: boolean, disabled?: boolean, compact?: boolean }>()
const FormRef = ref<FormInstance>()
const CostPreviewRef = ref<InstanceType<typeof OrderCostPreview>>()
const schools = ref<string[]>([])
const remoteTracks = ref<Track[]>([])
const personalTracks = ref<Track[]>([])
const tracks = computed(() => {
  const items = new Map<string, { label: string, value: string }>()
  for (const track of personalTracks.value) items.set(track.id, { label: `个人历史 · ${track.name}${track.distance ? ` · ${track.distance} km` : ''}`, value: track.id })
  for (const track of remoteTracks.value) {
    if (!items.has(track.id)) items.set(track.id, { label: track.name, value: track.id })
  }
  return [...items.values()]
})
const schoolLoading = ref(false)
const trackLoading = ref(false)
const project = computed(() => props.projects.find((p) => p.id === form.value.project_id))
const projectOptions = computed(() => props.projects.map((p) => ({ label: p.name, value: p.id })))
const isStudent = computed(() => project.value?.verification_method === 2)
const verifying = ref(false)
const verifyFailed = ref(false)
const verifyMessage = ref('')
const accountKey = computed(() => JSON.stringify([form.value.project_id, form.value.account, form.value.password, form.value.school]))
const metrics = [
  { key: 'calories', label: '卡路里（kcal）', precision: 2 },
  { key: 'cadence', label: '步频', precision: 0 },
  { key: 'heart_rate', label: '心率', precision: 0 },
  { key: 'elevation_gain', label: '爬升高度（m）', precision: 2 }
] as const
let schoolVersion = 0
let trackVersion = 0
let accountVersion = 0
let verifiedAccount = ''
watch(accountKey, () => {
  accountVersion++
  trackVersion++
  personalTracks.value = []
  form.value.template_id = ''
  form.value.template_name = ''
  verifying.value = false
  verifyFailed.value = false
  verifyMessage.value = ''
  verifiedAccount = ''
  trackLoading.value = false
}, { flush: 'sync' })
onBeforeUnmount(() => {
  schoolVersion++
  trackVersion++
  accountVersion++
})
const verify = async (force = true) => {
  if (!force && verifiedAccount === accountKey.value) return true
  if (verifying.value || !form.value.account.trim() || !form.value.password.trim()) return false
  const version = ++accountVersion
  const key = accountKey.value
  verifying.value = true
  verifiedAccount = ''
  verifyFailed.value = false
  verifyMessage.value = ''
  try {
    const res = await verifyAccount({ project_id: form.value.project_id, account: form.value.account, password: form.value.password })
    if (version !== accountVersion || key !== accountKey.value) return false
    personalTracks.value = project.value?.is_running ? res.data.records || [] : []
    verifiedAccount = key
    verifyMessage.value = personalTracks.value.length ? `已获取 ${personalTracks.value.length} 条个人历史轨迹` : '账号验证成功'
    return true
  } catch {
    if (version === accountVersion) {
      verifyFailed.value = true
      verifyMessage.value = '账号验证失败，请检查账号资料后重试'
    }
    return false
  } finally {
    if (version === accountVersion) verifying.value = false
  }
}
const loadTracks = async (keyword: string, key = accountKey.value) => {
  if (key !== accountKey.value) return
  const version = ++trackVersion
  const projectId = form.value.project_id
  trackLoading.value = true
  try {
    const res = await getTracks({ project_id: projectId, keyword })
    if (version === trackVersion && key === accountKey.value) remoteTracks.value = res.data
  } finally {
    if (version === trackVersion) trackLoading.value = false
  }
}
const searchRemoteTracks = useDebounceFn(loadTracks, 350)
const searchTracks = (keyword: string) => searchRemoteTracks(keyword, accountKey.value)
const changeTrack = () => {
  const track = personalTracks.value.find((item) => item.id === form.value.template_id) || remoteTracks.value.find((item) => item.id === form.value.template_id)
  form.value.template_name = track?.name || ''
}
const changeProject = async (projectId: string, previousProjectId?: string) => {
  if (previousProjectId !== undefined) Object.assign(form.value, getInitForm(), { project_id: projectId })
  schools.value = []
  remoteTracks.value = []
  trackVersion++
  FormRef.value?.clearValidate()
  const version = ++schoolVersion
  schoolLoading.value = Boolean(project.value?.is_school)
  try {
    if (project.value?.is_school) {
      const res = await getSchools(projectId)
      if (version === schoolVersion) schools.value = res.data
    }
  } finally {
    if (version === schoolVersion) schoolLoading.value = false
  }
  if (project.value?.is_running && projectId === form.value.project_id) await loadTracks('')
}
const validate = () => FormRef.value?.validate()
const setActivation = (value: Activation) => CostPreviewRef.value?.setActivation(value)
watch(() => form.value.project_id, changeProject, { immediate: true })
defineExpose({ validate, verify, setActivation })
</script>

<style scoped>
.compact-order-form :deep(.arco-form-item) { margin-bottom: 12px; }
.compact-order-form :deep(.arco-form-item-label-col) { margin-bottom: 4px; }
.compact-order-form :deep(.arco-picker) { width: 100%; }

.compact-order-form :deep(.arco-input),
.compact-order-form :deep(.arco-textarea),
.compact-order-form :deep(.arco-select-view-value),
.compact-order-form :deep(.arco-select-view-input),
.compact-order-form :deep(.arco-picker-input input) { color: var(--color-text-1); }

.section-heading { padding-top: 12px; margin: 0 0 12px; font-size: 14px; font-weight: 600; color: var(--color-text-1); border-top: 1px solid var(--color-border-2); }
.week-options { display: flex; flex-wrap: wrap; gap: 4px 8px; }

@media (width <= 575px) {
  .mobile-single-column { grid-column: span 1 !important; }
  .compact-order-form :deep(.arco-btn) { min-height: 36px; }
}
</style>
