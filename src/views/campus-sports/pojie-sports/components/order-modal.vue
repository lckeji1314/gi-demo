<template>
  <a-modal v-model:visible="visible" modal-class="pojie-surface" title="添加破界运动订单" width="calc(100% - 32px)" :modal-style="{ maxWidth: '760px' }"
    :body-style="isMobile ? { padding: '16px' } : { padding: '16px 20px', maxHeight: 'calc(100dvh - 180px)', overflowY: 'auto' }"
    :fullscreen="isMobile" :mask-closable="false" :closable="!submitting" :esc-to-close="!submitting" unmount-on-close @before-cancel="beforeClose">
    <a-form ref="FormRef" :model="form" layout="vertical" :disabled="submitting" class="order-form">
      <a-form-item field="platform" label="运动项目" :rules="[{ required: true, message: '请选择运动项目' }]">
        <a-select :model-value="form.platform" placeholder="选择已开通的项目" @change="changeProject(String($event))">
          <a-option v-for="project in availableProjects" :key="project.id" :value="project.id">{{ project.name }} · ¥ {{ project.price }} / 次</a-option>
        </a-select>
      </a-form-item>
      <p v-if="definition && !['hqt', 'joyrunworld'].includes(form.platform)" class="form-note" :class="{ 'project-warning': ['sd', 'yzyun'].includes(form.platform) }">{{ definition.hint }}</p>
      <section>
        <a-grid :cols="{ xs: 1, sm: 2 }" :col-gap="12">
          <a-grid-item v-if="form.platform === 'yzyun'" :span="2" class="school-field">
            <a-form-item field="school_id" label="学校" :rules="[{ required: true, message: '请先选择学校' }]">
              <a-select v-model="form.school_id" :loading="schoolLoading" allow-search placeholder="搜索并选择学校" @change="selectSchool">
                <a-option v-for="school in schools" :key="school.id" :value="String(school.id)">{{ school.name }}</a-option>
              </a-select>
              <template v-if="schoolFailed" #extra><a-link @click="loadSchools">学校加载失败，点击重试</a-link></template>
            </a-form-item>
          </a-grid-item>
          <a-grid-item v-if="form.platform === 'hqt'">
            <a-form-item field="schoolno" label="学校代码" :rules="[{ required: true, match: /^\d+$/, message: '请输入数字学校代码' }]">
              <a-input v-model="form.schoolno" placeholder="输入学校数字代码" />
            </a-form-item>
          </a-grid-item>
          <a-grid-item>
            <a-form-item field="user" :label="definition?.account || '账号'" :rules="[{ required: true, validator: validateNonempty }]">
              <a-input v-model="form.user" :placeholder="`输入${definition?.account || '账号'}`" :input-attrs="{ autocomplete: 'username' }" allow-clear @press-enter="query" />
            </a-form-item>
          </a-grid-item>
          <a-grid-item>
            <a-form-item field="pass" label="账号密码" :rules="[{ required: true, message: '请填写账号密码' }]">
              <a-input-password v-model="form.pass" placeholder="输入运动账号密码" :input-attrs="{ autocomplete: 'current-password' }" @press-enter="query" />
            </a-form-item>
          </a-grid-item>
        </a-grid>
        <div class="account-actions">
          <a-button type="outline" :loading="querying" :disabled="!form.platform" @click="query">{{ verified ? '重新查询' : '查询账号' }}</a-button>
          <div v-if="verified && account" class="account-summary" role="status">
            <span class="account-name">{{ account.name || '账号已确认' }}<span v-if="form.school"> · {{ form.school }}</span></span>
            <span v-if="accountSummary" class="account-extra">{{ accountSummary }}</span>
          </div>
          <a-typography-text v-else type="secondary">查询后设置运动参数</a-typography-text>
        </div>
        <a-alert v-if="queryFailed" type="error" class="account-result">账号查询失败，请检查账号、密码及学校后重试。</a-alert>
      </section>
      <section v-if="verified" class="form-section">
        <h3 class="section-heading">运动参数</h3>
          <a-grid :cols="{ xs: 1, sm: 2 }" :col-gap="12">
            <a-grid-item v-if="form.platform === 'joyrunworld'">
              <a-form-item field="plan_code" label="跑步计划" :rules="[{ required: true, message: '请选择跑步计划' }]">
                <a-select v-model="form.plan_code" placeholder="请选择计划" :options="plans.map((plan) => ({ label: plan.name, value: plan.code }))" @change="selectPlan" />
                <template v-if="!plans.length" #extra><span class="field-error">未返回可用计划，请重新查询账号。</span></template>
              </a-form-item>
            </a-grid-item>
            <a-grid-item v-if="fences.length || ['joyrunworld', 'youma'].includes(form.platform)">
              <a-form-item field="fence" :label="form.platform === 'youma' ? '跑区' : '围栏 / 跑区'" :rules="[{ required: fenceRequired, message: '请选择可用跑区' }]">
                <a-select v-model="form.fence" placeholder="请选择跑区" :options="fences" allow-search @change="selectFence" />
                <template v-if="!fences.length" #extra><span class="field-error">未返回可用跑区，请重新查询账号。</span></template>
              </a-form-item>
            </a-grid-item>
          </a-grid>
          <a-form-item field="rule" label="跑步类型" :rules="[{ required: true, message: '请选择跑步类型' }]">
            <a-radio-group v-model="form.rule" type="button" :options="definition?.rules || []" />
          </a-form-item>
          <a-grid :cols="{ xs: 2, sm: 3 }" :col-gap="12">
            <a-grid-item><a-form-item field="distance" label="单次距离（km）" :rules="[{ required: true, type: 'number', min: 0.1, max: 50, message: '距离应在 0.1～50 km 之间' }]"><a-input-number v-model="form.distance" :min="0.1" :max="50" :step="0.5" :precision="2" /></a-form-item></a-grid-item>
            <a-grid-item><a-form-item field="run_times" label="跑步次数" :rules="[{ required: true, type: 'number', min: 1, max: 200, message: '次数应为 1～200 次' }]"><a-input-number v-model="form.run_times" :min="1" :max="200" :precision="0" /></a-form-item></a-grid-item>
            <a-grid-item><a-form-item field="pace" :label="form.platform === 'hqt' ? '配速（m/s，选填）' : '配速（选填）'"><a-input v-model="form.pace" placeholder="留空使用项目默认配速" /></a-form-item></a-grid-item>
            <a-grid-item><a-form-item field="start_date" label="开始日期" :rules="[{ required: true, message: '请选择开始日期' }]"><a-date-picker v-model="form.start_date" value-format="YYYY-MM-DD" class="full-width" /></a-form-item></a-grid-item>
            <a-grid-item><a-form-item field="start_time" label="开始时间" :rules="[{ required: true, message: '请选择开始时间' }]"><a-time-picker v-model="form.start_time" format="HH:mm" class="full-width" /></a-form-item></a-grid-item>
            <a-grid-item><a-form-item field="end_time" label="结束时间" :rules="[{ required: true, validator: validateEndTime }]"><a-time-picker v-model="form.end_time" format="HH:mm" class="full-width" /></a-form-item></a-grid-item>
          </a-grid>
          <a-form-item field="run_days" label="跑步星期" :rules="[{ type: 'array', required: true, minLength: 1, message: '请至少选择一个跑步日' }]"><a-checkbox-group v-model="form.run_days" :options="weekOptions" class="week-options" /></a-form-item>
          <a-form-item v-if="form.platform === 'joyrunworld'" label="人脸核验">
            <a-checkbox v-model="form.use_face" :disabled="!faceRegistered">使用已注册的人脸</a-checkbox>
            <template #extra>{{ faceRegistered ? '已检测到注册人脸，执行时直接复用。' : '尚未注册人脸，如需开启，请本人先在 App 内采集后重新查询。' }}</template>
          </a-form-item>
      </section>
      <a-alert v-if="quoteFailed" type="warning" class="form-notice">费用暂未获取，请检查参数后重新报价。<template #action><a-button size="small" :loading="quoting" @click="refreshQuote">重新报价</a-button></template></a-alert>
    </a-form>
    <template #footer>
      <div class="order-footer">
        <div v-if="verified" class="quote-panel" aria-live="polite"><a-spin :loading="quoting"><span>{{ quote ? `¥ ${quote.unit_price} / 次 × ${form.run_times} 次` : quoting ? '费用计算中…' : '待获取费用' }}</span></a-spin></div>
        <a-space class="footer-actions">
          <a-button :disabled="submitting" @click="visible = false">取消</a-button>
          <a-button type="primary" :loading="submitting" :disabled="!verified || !quote || quoting || querying" @click="submit">确认下单{{ quote ? ` · ¥ ${quote.amount}` : '' }}</a-button>
        </a-space>
      </div>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { AccountInfo, Fence, OrderForm, Plan, Project, Quote, School } from '@/apis/campus-sports/pojie'
import { Message } from '@arco-design/web-vue'
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { addOrder, getSchools, quoteOrder, verifyAccount } from '@/apis/campus-sports/pojie'
import { useDevice } from '@/hooks'
import { blankForm, normalizeFences, normalizePlans, platformDefinitions, showReceipt, weekOptions } from '../options'

const props = defineProps<{
  projects: Project[]
}>()
const emit = defineEmits<{
  (e: 'success'): void
}>()
const { isMobile } = useDevice()
const FormRef = ref<FormInstance>()
const visible = ref(false)
const form = reactive<OrderForm>(blankForm(''))
const querying = ref(false)
const queryFailed = ref(false)
const submitting = ref(false)
const verified = ref(false)
const account = ref<AccountInfo>()
const schools = ref<School[]>([])
const schoolLoading = ref(false)
const schoolFailed = ref(false)
const plans = ref<Plan[]>([])
const fences = ref<Fence[]>([])
const quote = ref<Quote>()
const quoting = ref(false)
const quoteFailed = ref(false)
const requestId = ref('')
const availableProjects = computed(() => props.projects.filter((project) => project.enabled && Number(project.price) > 0))
const definition = computed(() => platformDefinitions.find((item) => item.id === form.platform))
const faceRegistered = computed(() => Boolean(account.value?.face_registered || account.value?.faceRegistered))
const fenceRequired = computed(() => ['joyrunworld', 'youma'].includes(form.platform) || (fences.value.length > 0 && (form.platform !== 'sportworld' || form.rule !== '自由跑')))
const accountSummary = computed(() => {
  const info = account.value
  if (!info)
    return ''
  return [info.class_name, info.week_num !== undefined ? `已跑 ${info.week_num} 次` : '', info.week_distance !== undefined ? `本周 ${info.week_distance} km` : '', info.rule_time ? `学校时间 ${info.rule_time}` : ''].filter(Boolean).join(' · ')
})
let accountVersion = 0
let quoteVersion = 0
let quoteTimer: ReturnType<typeof setTimeout> | undefined
let applyingQuery = false
const validateNonempty = (value: string, callback: (error?: string) => void) => callback(value.trim() ? undefined : '请填写账号')
const validateEndTime = (value: string, callback: (error?: string) => void) => callback(/^\d{2}:\d{2}$/.test(value || '') && value > form.start_time ? undefined : '结束时间须晚于开始时间')
const invalidateAccount = () => {
  accountVersion++
  verified.value = false
  account.value = undefined
  plans.value = []
  fences.value = []
  queryFailed.value = false
  querying.value = false
  form.plan_code = ''
  form.fence = ''
  form.fence_code = ''
  form.origin_lat = ''
  form.origin_lng = ''
  form.campus_id = ''
  form.ra_id = ''
  if (!['yzyun', 'xiaobu'].includes(form.platform)) form.school = ''
  form.use_face = false
  quote.value = undefined
  quoteVersion++
  quoting.value = false
}
const loadSchools = async () => {
  if (schoolLoading.value || schools.value.length)
    return
  schoolLoading.value = true
  schoolFailed.value = false
  try {
    schools.value = (await getSchools()).data
  } catch {
    schoolFailed.value = true
  } finally {
    schoolLoading.value = false
  }
}
const selectSchool = () => {
  form.school = schools.value.find((school) => String(school.id) === form.school_id)?.name || ''
}
const selectPlan = () => {
  const plan = plans.value.find((item) => item.code === form.plan_code)
  if (plan?.start_time)
    form.start_time = plan.start_time
  if (plan?.end_time)
    form.end_time = plan.end_time
}
const selectFence = () => {
  const fence = fences.value.find((item) => item.value === form.fence)
  form.fence_code = fence?.fence_code || ''
  form.origin_lat = fence?.lat || ''
  form.origin_lng = fence?.lng || ''
}
const changeProject = (platform: string) => {
  invalidateAccount()
  Object.assign(form, blankForm(platform))
  requestId.value = crypto.randomUUID()
  quoteFailed.value = false
  void nextTick(() => FormRef.value?.clearValidate())
  if (platform === 'yzyun')
    void loadSchools()
}
const refreshQuote = async () => {
  clearTimeout(quoteTimer)
  const version = ++quoteVersion
  quote.value = undefined
  quoteFailed.value = false
  if (!visible.value || !verified.value || submitting.value)
    return
  quoting.value = true
  try {
    const res = await quoteOrder({ ...form, run_days: [...form.run_days] })
    if (version === quoteVersion && visible.value)
      quote.value = res.data
  } catch {
    if (version === quoteVersion)
      quoteFailed.value = true
  } finally {
    if (version === quoteVersion)
      quoting.value = false
  }
}
const query = async () => {
  if (querying.value || submitting.value)
    return
  const fields = ['platform', 'user', 'pass', ...(form.platform === 'hqt' ? ['schoolno'] : []), ...(form.platform === 'yzyun' ? ['school_id'] : [])]
  if (await FormRef.value?.validateField(fields))
    return
  invalidateAccount()
  querying.value = true
  const version = accountVersion
  try {
    const res = await verifyAccount({ ...form, user: form.user.trim() })
    if (version !== accountVersion || !visible.value)
      return
    applyingQuery = true
    const info = res.data
    account.value = info
    form.user = form.user.trim()
    if (info.school)
      form.school = info.school
    for (const key of ['school_id', 'schoolno', 'campus_id', 'ra_id'] as const) {
      if (info[key] !== undefined && info[key] !== '')
        form[key] = String(info[key])
    }
    let minDistance = Number(info.min_distance || Number(info.rule?.target_distance_m || 0) / 1000)
    if (['xiaobu', 'sd'].includes(form.platform) && minDistance > 50)
      minDistance /= 1000
    if (minDistance > 0)
      form.distance = minDistance
    const time = info.rule_time?.split('-').map((value) => value.trim())
    if (time?.length === 2)
      [form.start_time, form.end_time] = time
    plans.value = normalizePlans(info)
    fences.value = normalizeFences(info, form.platform)
    form.plan_code = plans.value[0]?.code || ''
    form.fence = fences.value.find((item) => item.value === info.fence && !item.disabled)?.value || fences.value.find((item) => !item.disabled)?.value || ''
    selectPlan()
    selectFence()
    form.use_face = form.platform === 'joyrunworld' && faceRegistered.value
    verified.value = true
    await nextTick()
    Message.success('账号查询成功，请确认运动参数')
    void refreshQuote()
  } catch {
    if (version === accountVersion)
      queryFailed.value = true
  } finally {
    applyingQuery = false
    if (version === accountVersion)
      querying.value = false
  }
}
const submit = async () => {
  if (submitting.value || !verified.value || !quote.value || quoting.value || await FormRef.value?.validate())
    return
  const confirmedQuote = quote.value
  submitting.value = true
  try {
    const res = await addOrder({ ...form, run_days: [...form.run_days], request_id: requestId.value, quote_token: confirmedQuote.quote_token })
    showReceipt(res.data)
    if (res.data.state !== 'rejected') {
      visible.value = false
      emit('success')
    }
  } finally {
    submitting.value = false
  }
}
const beforeClose = () => !submitting.value
const add = (platform?: string) => {
  const selected = availableProjects.value.find((project) => project.id === platform) || availableProjects.value[0]
  if (!selected)
    return Message.warning('暂无已开通的运动项目，请联系管理员配置价格')
  changeProject(selected.id)
  visible.value = true
}
watch(() => [form.user, form.pass, form.school_id, form.schoolno], () => {
  if (!applyingQuery)
    invalidateAccount()
}, { flush: 'sync' })
watch(form, () => {
  quoteVersion++
  quote.value = undefined
  quoting.value = false
  quoteFailed.value = false
  clearTimeout(quoteTimer)
  if (!submitting.value)
    requestId.value = crypto.randomUUID()
  if (visible.value && verified.value && !applyingQuery)
    quoteTimer = setTimeout(() => void refreshQuote(), 450)
}, { deep: true, flush: 'sync' })
watch(visible, (value) => {
  if (!value) {
    clearTimeout(quoteTimer)
    accountVersion++
    quoteVersion++
    form.pass = ''
  }
})
onBeforeUnmount(() => clearTimeout(quoteTimer))
defineExpose({ add })
</script>

<style scoped>
.order-form :deep(.arco-form-item) { margin-bottom: 12px; }
.order-form :deep(.arco-form-item-label-col) { margin-bottom: 4px; }
.form-notice { margin-top: 12px; }
.form-note { margin: 0 0 12px; line-height: 1.6; color: var(--color-text-2); overflow-wrap: anywhere; }
.project-warning { color: rgb(var(--orange-7)); }
.form-section { padding-top: 12px; margin-top: 12px; border-top: 1px solid var(--color-border-2); }
.form-section > :deep(.arco-form-item:last-child) { margin-bottom: 0; }
.section-heading { margin: 0 0 12px; font-size: 14px; font-weight: 600; color: var(--color-text-1); }
.account-actions { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; }
.account-actions > .arco-btn { flex-shrink: 0; }
.account-summary { display: flex; flex: 1; flex-direction: column; min-width: 160px; overflow-wrap: anywhere; }
.account-name { color: var(--color-text-1); }
.account-extra { margin-top: 2px; font-size: 12px; color: var(--color-text-2); }
.account-result { margin-top: 12px; }
.full-width { width: 100%; }
.field-error { color: rgb(var(--danger-6)); }
.week-options { display: flex; flex-wrap: wrap; gap: 8px; }
.order-footer { display: flex; flex-wrap: wrap; gap: 8px 16px; align-items: center; justify-content: space-between; }
.quote-panel { font-size: 13px; font-variant-numeric: tabular-nums; color: var(--color-text-2); }
.footer-actions { margin-left: auto; }

@media (width <= 575px) {
  .school-field { grid-column: span 1 !important; }
  :deep(.arco-btn) { min-height: 36px; }
  :deep(.arco-radio-button) { min-height: 36px; line-height: 36px; }
}
</style>
