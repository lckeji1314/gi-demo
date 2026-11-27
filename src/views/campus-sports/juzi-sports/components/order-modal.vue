<template>
  <a-modal v-model:visible="visible" title="添加橘子运动订单" width="calc(100% - 32px)" :modal-style="{ maxWidth: '760px' }"
    :body-style="isMobile ? { padding: '16px' } : { padding: '16px 20px', maxHeight: 'calc(100dvh - 180px)', overflowY: 'auto' }"
    :fullscreen="isMobile" :mask-closable="false" :closable="!submitting" :esc-to-close="!submitting" unmount-on-close @before-cancel="() => !submitting">
    <a-alert v-if="uncertain" type="warning" class="form-notice">提交结果尚未确认，资料已保留。请核对原请求，或返回列表同步订单，避免重复下单。</a-alert>
    <a-form ref="FormRef" :model="form" layout="vertical" :disabled="submitting || uncertain" class="order-form">
      <a-form-item field="service" label="运动项目" :rules="[{ required: true, message: '请选择运动项目' }]">
        <a-select :model-value="form.service" placeholder="选择已开通的项目" @change="changeProject($event as Service)">
          <a-option v-for="project in availableProjects" :key="project.id" :value="project.id">{{ project.name }} · ¥ {{ project.price }} / {{ billingUnit(project.id) }}</a-option>
        </a-select>
      </a-form-item>
      <p class="form-note">{{ definition.hint }}</p>
      <a-alert v-if="infoFailed" type="error" class="form-notice">学校信息加载失败，已填内容会保留。<template #action><a-button :loading="infoLoading" @click="loadInfo">重新加载</a-button></template></a-alert>
      <a-alert v-else-if="info && !info.canOrder" type="warning" class="form-notice">当前项目暂不可下单，请联系管理员核对项目配置。</a-alert>
      <a-grid :cols="{ xs: 1, sm: 2 }" :col-gap="12">
        <a-grid-item>
          <a-form-item field="school" label="学校" :rules="[{ required: form.service !== 'ttts', validator: validateSchool }]">
            <a-select v-model="form.school" :loading="infoLoading || schoolLoading" allow-search :allow-clear="form.service === 'ttts'" :filter-option="form.service !== 'ttts'" :options="schoolChoices" :disabled="!info || !info.canOrder"
              :placeholder="form.service === 'ttts' ? '留空自动识别，或输入校名搜索' : '搜索并选择学校'" @search="searchSchools" @change="selectSchool" />
            <template #extra><span :role="schoolFailed ? 'alert' : undefined">{{ schoolFailed ? '学校搜索失败，请重试；天天跳绳也可留空自动识别。' : hasMore ? '匹配较多，请补全校名或使用地区筛选。' : form.service === 'ttts' ? '留空由运动平台执行时识别学校，能否执行仍取决于平台支持范围；手填须选择完整校名，地区仅用于筛选。' : '请选择支持的完整校名，不要自行附加地区或校区。' }}</span></template>
          </a-form-item>
        </a-grid-item>
        <a-grid-item v-if="form.service === 'ttts'"><a-form-item label="地区筛选（选填）"><a-input v-model="region" placeholder="省、市或区县" allow-clear @change="regionChanged" /></a-form-item></a-grid-item>
        <a-grid-item><a-form-item field="user" label="运动账号" :rules="[{ required: true, validator: validateAccount }]"><a-input v-model="form.user" placeholder="输入运动账号" :input-attrs="{ autocomplete: 'username' }" allow-clear /></a-form-item></a-grid-item>
        <a-grid-item><a-form-item field="pass" label="账号密码" :rules="[{ required: true, message: '请填写账号密码' }]"><a-input-password v-model="form.pass" placeholder="输入运动账号密码" :input-attrs="{ autocomplete: 'current-password' }" /></a-form-item></a-grid-item>
      </a-grid>
      <section class="form-section">
        <h3 class="section-heading">运动参数</h3>
        <a-form-item v-if="form.service === 'ttts'" field="workMode" label="服务模式"><a-radio-group v-model="form.workMode" type="button" :options="modeOptions" /></a-form-item>
        <a-form-item v-if="canChooseDrills" field="drillPlan" label="体育作业" :rules="[{ validator: validateDrills }]">
          <div class="drill-picker">
            <a-checkbox v-model="customDrills">自选作业与等级</a-checkbox>
            <p class="form-note drill-help">默认处理全部作业。自由练习不依赖学校布置；学校作业未布置且无法匹配替代项目时可能跳过。等级仅为目标，以运动平台最终判定为准。</p>
            <template v-if="customDrills">
              <a-alert v-if="drillsFailed" type="error" class="drill-feedback">作业清单加载失败，请重试；关闭自选仍可使用全部作业模式。</a-alert>
              <div class="drill-toolbar">
                <a-form-item label="搜索作业" class="drill-search"><a-input v-model="drillSearch" placeholder="输入作业名称" allow-clear :max-length="100" /></a-form-item>
                <a-form-item label="作业类型" class="drill-type"><a-select v-model="drillType" :options="drillTypeOptions" /></a-form-item>
              </div>
              <div class="drill-summary"><span role="status" aria-live="polite">{{ drillsLoading ? '正在加载作业清单…' : `共 ${drills.length} 项，当前显示 ${filteredDrills.length} 项，已选 ${form.drillPlan?.length || 0} 项` }}</span><a-button size="small" :loading="drillsLoading" :disabled="submitting || uncertain" @click="loadDrills">{{ drillsReady ? '刷新作业清单' : '重新加载作业清单' }}</a-button></div>
              <p v-if="drillsReady" class="form-note drill-help">筛选不会取消已选项目。</p>
              <a-spin :loading="drillsLoading" class="drill-content">
                <div v-if="filteredDrills.length" class="drill-list">
                  <div v-for="drill in filteredDrills" :key="drill.drillKey" class="drill-item" :data-drill-key="drill.drillKey">
                    <div class="drill-item-label"><a-checkbox :model-value="isDrillSelected(drill.drillKey)" @update:model-value="toggleDrill(drill, Boolean($event))">{{ drill.name }}</a-checkbox><a-typography-text type="secondary">{{ drillKindLabel(drill) }}</a-typography-text></div>
                    <div class="drill-grade"><a-select :aria-label="`${drill.name}目标等级`" :model-value="selectedGrade(drill)" :options="drill.gradeOptions" :disabled="!isDrillSelected(drill.drillKey)" @update:model-value="changeDrillGrade(drill.drillKey, String($event))" /></div>
                  </div>
                </div>
                <a-empty v-else-if="drillsReady" :description="drills.length ? '没有匹配的作业，请调整筛选' : '暂无可选作业，关闭自选可使用全部作业模式'" />
              </a-spin>
            </template>
          </div>
        </a-form-item>
        <a-grid :cols="{ xs: 1, sm: 2 }" :col-gap="12">
          <a-grid-item v-if="definition.fence"><a-form-item field="fence" label="校区 / 跑区" :rules="[{ required: true, message: '请选择或填写校区 / 跑区' }]"><a-select v-if="selectedSchool?.fences.length" v-model="form.fence" :options="selectedSchool.fences" placeholder="选择学校支持的校区 / 跑区" /><a-input v-else v-model="form.fence" placeholder="填写学校支持的校区 / 跑区" /></a-form-item></a-grid-item>
          <a-grid-item v-if="showDistance"><a-form-item field="distance" label="单次距离（km）" :rules="[{ required: true, validator: validateDistance }]"><a-select v-if="selectedSchool?.distances.length && form.service !== 'ttts'" v-model="form.distance" :options="selectedSchool.distances.map(value => ({ label: `${value} km`, value }))" /><a-input-number v-else :model-value="Number(form.distance)" :min="0.1" :max="form.service === 'ttts' ? 5 : 1000" :step="0.1" :precision="1" @update:model-value="form.distance = String($event ?? '')" /></a-form-item></a-grid-item>
          <a-grid-item><a-form-item field="sportNum" label="购买次数" :rules="[{ required: true, type: 'number', min: 1, max: 999, message: '次数应为 1～999 次' }]"><a-input-number v-model="form.sportNum" :min="1" :max="999" :precision="0" /></a-form-item></a-grid-item>
          <a-grid-item><a-form-item field="startDate" label="开始日期" :rules="[{ required: true, validator: validateDate }]"><a-date-picker v-model="form.startDate" value-format="YYYY-MM-DD" :disabled-date="disabledDate" class="full-width" /></a-form-item></a-grid-item>
          <a-grid-item><a-form-item field="speedRange" label="配速范围（分钟 / km）" :rules="[{ validator: validateSpeed }]"><a-space fill><a-input-number v-model="form.speedRange[0]" :min="3" :max="20" :precision="0" aria-label="最低配速" /><span>～</span><a-input-number v-model="form.speedRange[1]" :min="3" :max="20" :precision="0" aria-label="最高配速" /></a-space></a-form-item></a-grid-item>
          <a-grid-item><a-form-item field="startTimeRange" label="执行时段" :rules="[{ validator: validateTime }]"><a-space fill><a-time-picker v-model="timeFrom" format="HH:mm" aria-label="开始时间" class="full-width" /><span>～</span><a-time-picker v-model="timeTo" format="HH:mm" aria-label="结束时间" class="full-width" /></a-space></a-form-item></a-grid-item>
          <a-grid-item v-if="['yyd', 'hqt'].includes(form.service)"><a-form-item field="runWeekTimes" label="每周执行次数" :rules="[{ validator: validateWeekly }]"><a-input-number v-model="form.runWeekTimes" :min="1" :max="7 - form.norunWeekDay.length" :precision="0" /></a-form-item></a-grid-item>
        </a-grid>
        <a-form-item v-if="definition.week === 'run'" field="runWeekDay" label="执行星期" :rules="[{ type: 'array', required: true, minLength: 1, message: '请至少选择一个执行日' }]"><a-checkbox-group v-model="form.runWeekDay" :options="weekOptions" class="week-options" /></a-form-item>
        <a-form-item v-else field="norunWeekDay" label="休息日（可不选）" :rules="[{ type: 'array', maxLength: 6, message: '每周至少保留一天执行' }]"><a-checkbox-group v-model="form.norunWeekDay" :options="weekOptions" class="week-options" /></a-form-item>
      </section>
      <a-alert v-if="quote?.backfill" type="warning" class="form-notice">本单包含历史日期，按 1.5 倍计费。{{ form.service === 'ttts' ? '历史日期只补体育作业，不补跑步。' : '' }}</a-alert>
      <a-alert v-if="quoteFailed" type="error" class="form-notice">费用获取失败，请检查参数后重新核算。</a-alert>
      <SportsPriceSummary v-if="quote" :amount="quote.amount" label="本次费用" :detail="`¥ ${quote.unitPrice} / ${billingUnit(form.service)} × ${definition.billing === 'distance' ? `${form.distance} km × ` : ''}${form.sportNum} 次${quote.backfill ? ' × 1.5' : ''}`" />
    </a-form>
    <template #footer>
      <div class="order-footer">
        <div class="quote-panel" aria-live="polite"><a-spin :loading="quoting">{{ quote ? `本单合计 ¥ ${quote.amount}` : '填写资料后核算费用' }}</a-spin></div>
        <a-space class="footer-actions"><a-button :disabled="submitting" @click="visible = false">{{ uncertain ? '返回订单' : '取消' }}</a-button><a-button v-if="!quote && !uncertain" type="primary" :loading="quoting" :disabled="!info?.canOrder || infoLoading" @click="refreshQuote">核算费用</a-button><a-button v-else type="primary" :loading="submitting" :disabled="quoting" @click="submit">{{ uncertain ? '核对原请求' : `确认下单 · ¥ ${quote?.amount}` }}</a-button></a-space>
      </div>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { Drill, OrderForm, Project, Quote, School, Service, ServiceInfo } from '@/apis/campus-sports/juzi'
import { Message } from '@arco-design/web-vue'
import dayjs from 'dayjs'
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { addOrder, getDrills, getInfo, getSchools, operationError, quoteOrder } from '@/apis/campus-sports/juzi'
import { useDevice } from '@/hooks'
import SportsPriceSummary from '@/views/campus-sports/components/SportsPriceSummary.vue'
import { billingUnit, blankForm, modeOptions, serviceDefinitions, showReceipt, weekOptions } from '../options'

const props = defineProps<{ projects: Project[] }>()
const emit = defineEmits<{ (e: 'success'): void }>()
const { isMobile } = useDevice()
const FormRef = ref<FormInstance>()
const visible = ref(false)
const form = reactive<OrderForm>(blankForm('ttts'))
const info = ref<ServiceInfo>()
const infoLoading = ref(false)
const infoFailed = ref(false)
const schools = ref<School[]>([])
const schoolLoading = ref(false)
const schoolFailed = ref(false)
const hasMore = ref(false)
const region = ref('')
const customDrills = ref(false)
const drills = ref<Drill[]>([])
const drillsReady = ref(false)
const drillsLoading = ref(false)
const drillsFailed = ref(false)
const drillSearch = ref('')
const drillType = ref('all')
let drillVersion = 0
const drillTypeOptions = [{ value: 'all', label: '全部类型' }, { value: 'free', label: '自由练习' }, { value: 'school', label: '学校作业' }, { value: 'unknown', label: '类型未提供' }]
const quote = ref<Quote>()
const quoting = ref(false)
const quoteFailed = ref(false)
const submitting = ref(false)
const uncertain = ref(false)
const requestId = ref('')
let submittedForm: OrderForm | undefined
let quotedForm: OrderForm | undefined
let infoVersion = 0
let schoolVersion = 0
let quoteVersion = 0
let searchText = ''
let schoolTimer: ReturnType<typeof setTimeout> | undefined
const availableProjects = computed(() => props.projects.filter((project) => project.enabled && Number(project.price) > 0))
const definition = computed(() => serviceDefinitions.find((item) => item.id === form.service)!)
const showDistance = computed(() => definition.value.distance && !(form.service === 'ttts' && form.workMode === 'homework'))
const canChooseDrills = computed(() => form.service === 'ttts' && form.workMode !== 'run')
const drillKind = (drill: Drill) => drill.freePractice === true ? 'free' : drill.freePractice === false ? 'school' : 'unknown'
const drillKindLabel = (drill: Drill) => drillTypeOptions.find((option) => option.value === drillKind(drill))!.label
const filteredDrills = computed(() => drills.value.filter((drill) => (drillType.value === 'all' || drillKind(drill) === drillType.value) && drill.name.toLocaleLowerCase().includes(drillSearch.value.trim().toLocaleLowerCase())))
const isDrillSelected = (key: string) => Boolean(form.drillPlan?.some((item) => item.key === key))
const selectedGrade = (drill: Drill) => form.drillPlan?.find((item) => item.key === drill.drillKey)?.grade || drill.defaultGrade
const toggleDrill = (drill: Drill, selected: boolean) => {
  form.drillPlan = (form.drillPlan || []).filter((item) => item.key !== drill.drillKey)
  if (selected) form.drillPlan.push({ key: drill.drillKey, grade: drill.defaultGrade })
}
const changeDrillGrade = (key: string, grade: string) => {
  form.drillPlan = (form.drillPlan || []).map((item) => item.key === key ? { ...item, grade } : item)
}
const selectedSchool = computed(() => info.value?.schoolOptions.find((school) => school.name === form.school))
const schoolChoices = computed(() => {
  const choices = new Map((info.value?.schools || []).map((name) => [name, { value: name, label: name }]))
  for (const school of schools.value) choices.set(school.value, { value: school.value, label: [school.name, [school.province, school.city, school.district].filter(Boolean).join(' / ')].filter(Boolean).join(' · ') })
  return [...choices.values()]
})
const timeFrom = computed({
  get: () => form.startTimeRange.split('~')[0] || '',
  set: (value) => {
    form.startTimeRange = `${value || ''}~${form.startTimeRange.split('~')[1] || ''}`
  }
})
const timeTo = computed({
  get: () => form.startTimeRange.split('~')[1] || '',
  set: (value) => {
    form.startTimeRange = `${form.startTimeRange.split('~')[0] || ''}~${value || ''}`
  }
})
const validateSchool = (value: string, callback: (error?: string) => void) => callback((form.service === 'ttts' && !value) || schoolChoices.value.some((school) => school.value === value) ? undefined : '请选择当前项目支持的完整学校名称')
const validateDrills = (_value: unknown, callback: (error?: string) => void) => {
  if (!canChooseDrills.value || !customDrills.value) return callback()
  if (!drillsReady.value || drillsLoading.value) return callback('请先成功加载作业清单，或关闭自选以使用全部作业模式')
  callback(form.drillPlan?.length ? undefined : '请至少选择一项作业，或关闭自选以使用全部作业模式')
}
const invalidateQuote = () => {
  if (submitting.value || uncertain.value) return
  quoteVersion++
  quote.value = undefined
  quotedForm = undefined
  quoteFailed.value = false
  quoting.value = false
  requestId.value = crypto.randomUUID()
}
const loadDrills = async () => {
  if (drillsLoading.value || form.service !== 'ttts') return
  invalidateQuote()
  const version = ++drillVersion
  drillsLoading.value = true
  drillsReady.value = false
  drillsFailed.value = false
  try {
    const response = await getDrills()
    if (version !== drillVersion || !visible.value) return
    const catalog = response.data
    const keys = new Set<string>()
    if (!Array.isArray(catalog) || catalog.some((item) => {
      if (!item || typeof item.drillKey !== 'string' || !/^[\w-]{1,64}$/.test(item.drillKey) || keys.has(item.drillKey) || typeof item.name !== 'string' || !item.name || !Array.isArray(item.gradeOptions) || !item.gradeOptions.length || item.gradeOptions.some((grade) => typeof grade !== 'string' || !/^[A-Z][A-Z0-9+_-]{0,7}$/.test(grade)) || !item.gradeOptions.includes(item.defaultGrade) || (item.freePractice != null && typeof item.freePractice !== 'boolean')) return true
      keys.add(item.drillKey)
      return false
    })) {
      throw new Error('作业清单格式异常')
    }
    drills.value = catalog.filter((item) => item.enabled)
    const available = new Map(drills.value.map((item) => [item.drillKey, item]))
    const previous = form.drillPlan || []
    form.drillPlan = previous.flatMap((item) => {
      const drill = available.get(item.key)
      return drill ? [{ key: item.key, grade: drill.gradeOptions.includes(item.grade) ? item.grade : drill.defaultGrade }] : []
    })
    if (JSON.stringify(previous) !== JSON.stringify(form.drillPlan)) Message.info('作业清单已更新，请重新核对所选项目与等级')
    drillsReady.value = true
    void FormRef.value?.clearValidate('drillPlan')
  } catch {
    if (version === drillVersion) drillsFailed.value = true
  } finally {
    if (version === drillVersion) drillsLoading.value = false
  }
}
const validateAccount = (value: string, callback: (error?: string) => void) => callback(value?.trim() ? undefined : '请填写运动账号')
const validateDistance = (value: string, callback: (error?: string) => void) => callback(/^\d+(?:\.\d)?$/.test(value) && Number(value) >= 0.1 && Number(value) <= (form.service === 'ttts' ? 5 : 1000) ? undefined : '请输入有效距离，最多一位小数')
const validateSpeed = (value: number[], callback: (error?: string) => void) => callback(value.every((item) => Number.isInteger(item) && item >= 3 && item <= 20) && value[0] <= value[1] ? undefined : '配速应为 3～20 的整数，最低值不大于最高值')
const validateTime = (value: string, callback: (error?: string) => void) => callback(/^(?:[01]\d|2[0-3]):[0-5]\d~(?:[01]\d|2[0-3]):[0-5]\d$/.test(value) && timeFrom.value < timeTo.value ? undefined : '结束时间须晚于开始时间')
const validateWeekly = (value: number, callback: (error?: string) => void) => callback(Number.isInteger(value) && value >= 1 && value <= 7 - form.norunWeekDay.length ? undefined : '每周次数不能超过可执行天数')
const disabledDate = (value?: Date) => {
  if (!value) return true
  const day = dayjs(value).format('YYYY-MM-DD')
  const today = info.value?.today || dayjs().format('YYYY-MM-DD')
  let minimum = today
  if (form.service === 'ttts' && form.workMode !== 'run') minimum = dayjs(today).subtract(7, 'day').format('YYYY-MM-DD')
  if (form.service === 'hqt' && form.school !== '西南林业大学') minimum = '2026-02-01'
  return day < minimum || day > dayjs(today).add(365, 'day').format('YYYY-MM-DD')
}
const validateDate = (value: string, callback: (error?: string) => void) => callback(/^\d{4}-\d{2}-\d{2}$/.test(value || '') && !disabledDate(new Date(`${value}T12:00:00`)) ? undefined : '开始日期不符合当前项目或学校规则')
const loadInfo = async () => {
  const version = ++infoVersion
  infoLoading.value = true
  infoFailed.value = false
  try {
    const response = await getInfo(form.service)
    if (version !== infoVersion || !visible.value) return
    info.value = response.data
    if (!form.startDate) form.startDate = response.data.today
  } catch {
    if (version === infoVersion) infoFailed.value = true
  } finally {
    if (version === infoVersion) infoLoading.value = false
  }
}
const searchSchools = (query: string) => {
  searchText = query.trim()
  clearTimeout(schoolTimer)
  const version = ++schoolVersion
  schoolLoading.value = false
  schoolFailed.value = false
  hasMore.value = false
  if (form.service !== 'ttts' || !info.value?.schoolSearch || [...searchText].length < 2) return
  schoolLoading.value = true
  schoolTimer = setTimeout(async () => {
    try {
      const response = await getSchools(searchText, region.value.trim())
      if (version !== schoolVersion || !visible.value) return
      schools.value = response.data.schools
      hasMore.value = response.data.hasMore
    } catch {
      if (version === schoolVersion) schoolFailed.value = true
    } finally {
      if (version === schoolVersion) schoolLoading.value = false
    }
  }, 350)
}
const regionChanged = () => {
  form.school = ''
  schools.value = []
  searchSchools(searchText)
}
const selectSchool = () => {
  const selected = selectedSchool.value
  if (selected?.distances.length && !selected.distances.includes(form.distance)) form.distance = selected.distances[0]
  if (definition.value.fence) form.fence = selected?.fences[0] || ''
}
const payload = (): OrderForm => ({ ...form, school: form.school || '', user: form.user.trim(), drillPlan: canChooseDrills.value && customDrills.value ? form.drillPlan?.map(({ key, grade }) => ({ key, grade })) : undefined, distance: showDistance.value ? form.distance : '0', runWeekDay: [...form.runWeekDay], norunWeekDay: [...form.norunWeekDay], speedRange: [...form.speedRange] })
const refreshQuote = async () => {
  if (quoting.value || submitting.value || uncertain.value || !info.value?.canOrder || await FormRef.value?.validate()) return
  const version = ++quoteVersion
  quoting.value = true
  quoteFailed.value = false
  const snapshot = payload()
  try {
    const response = await quoteOrder(snapshot)
    if (version !== quoteVersion || !visible.value) return
    quotedForm = snapshot
    quote.value = response.data
  } catch {
    if (version === quoteVersion) quoteFailed.value = true
  } finally {
    if (version === quoteVersion) quoting.value = false
  }
}
const submit = async () => {
  if (submitting.value || !quote.value || !quotedForm) return
  submitting.value = true
  submittedForm ||= quotedForm
  try {
    const response = await addOrder({ ...submittedForm, requestId: requestId.value, quoteToken: quote.value.quoteToken })
    showReceipt(response.data)
    uncertain.value = false
    visible.value = false
    submittedForm = undefined
    form.pass = ''
    emit('success')
  } catch (error) {
    uncertain.value = !operationError(error).rejected
    if (!uncertain.value) {
      submittedForm = undefined
      quote.value = undefined
      requestId.value = crypto.randomUUID()
    }
    emit('success')
  } finally {
    submitting.value = false
  }
}
const changeProject = (service: Service) => {
  clearTimeout(schoolTimer)
  schoolVersion++
  info.value = undefined
  schools.value = []
  region.value = ''
  searchText = ''
  schoolLoading.value = false
  schoolFailed.value = false
  hasMore.value = false
  drillVersion++
  customDrills.value = false
  drills.value = []
  drillsReady.value = false
  drillsLoading.value = false
  drillsFailed.value = false
  drillSearch.value = ''
  drillType.value = 'all'
  Object.assign(form, blankForm(service), { drillPlan: [] })
  requestId.value = crypto.randomUUID()
  submittedForm = undefined
  void nextTick(() => FormRef.value?.clearValidate())
  void loadInfo()
}
const add = (service?: Service) => {
  if (uncertain.value) {
    visible.value = true
    return
  }
  const selected = availableProjects.value.find((project) => project.id === service) || availableProjects.value[0]
  if (!selected) return Message.warning('暂无已开通项目，请联系管理员配置价格')
  visible.value = true
  changeProject(selected.id)
}
watch(form, invalidateQuote, { deep: true, flush: 'sync' })
watch(customDrills, invalidateQuote, { flush: 'sync' })
watch([customDrills, canChooseDrills], ([custom, enabled]) => {
  void FormRef.value?.clearValidate('drillPlan')
  if (custom && enabled && !drillsReady.value && !drillsLoading.value) void loadDrills()
})
watch(visible, (value) => {
  if (value) return
  clearTimeout(schoolTimer)
  infoVersion++
  schoolVersion++
  drillVersion++
  drillsLoading.value = false
  quoteVersion++
  if (!uncertain.value) form.pass = ''
})
onBeforeUnmount(() => clearTimeout(schoolTimer))
defineExpose({ add })
</script>

<style scoped>
.order-form :deep(.arco-form-item) { margin-bottom: 12px; }
.order-form :deep(.arco-form-item-label-col) { margin-bottom: 4px; }
.order-form :deep(.sports-price-summary) { box-sizing: border-box; }
.form-notice { margin-bottom: 12px; }
.form-note { margin: 0 0 12px; line-height: 1.6; color: var(--color-text-2); overflow-wrap: anywhere; }
.form-section { padding-top: 12px; margin-top: 12px; border-top: 1px solid var(--color-border-2); }
.section-heading { margin: 0 0 12px; font-size: 14px; font-weight: 600; color: var(--color-text-1); }
.full-width { width: 100%; }
.week-options { display: flex; flex-wrap: wrap; gap: 8px; }
.drill-picker, .drill-content { width: 100%; min-width: 0; }
.drill-help { margin: 8px 0; }
.drill-feedback { margin: 12px 0; }
.drill-toolbar { display: flex; flex-wrap: wrap; gap: 12px; margin-top: 12px; }
.drill-search { flex: 1 1 180px; min-width: 0; }
.drill-type { flex: 1 1 150px; min-width: 0; }
.drill-summary { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; line-height: 1.6; }
.drill-list { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; margin-top: 12px; }
.drill-item { display: grid; grid-template-columns: minmax(0, 1fr) 78px; align-items: center; gap: 12px; padding: 12px; border: 1px solid var(--color-border-2); border-radius: var(--border-radius-medium); }
.drill-item-label { display: flex; flex-direction: column; gap: 6px; min-width: 0; overflow-wrap: anywhere; }
.drill-item-label :deep(.arco-checkbox) { min-height: 32px; }
.drill-grade { width: 78px; min-width: 0; }
.drill-grade :deep(.arco-select-view-single) { min-height: 36px; }
@media (max-width: 575px) {
  .drill-list { grid-template-columns: minmax(0, 1fr); }
  .drill-item-label :deep(.arco-checkbox), .drill-grade :deep(.arco-select-view-single) { min-height: 44px; }
}
.order-footer { display: flex; flex-wrap: wrap; gap: 8px 16px; align-items: center; justify-content: space-between; }
.quote-panel { font-size: 13px; font-variant-numeric: tabular-nums; color: var(--color-text-2); }
.footer-actions { margin-left: auto; }
</style>
