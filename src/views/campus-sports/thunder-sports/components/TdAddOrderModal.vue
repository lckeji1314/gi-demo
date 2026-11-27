<template>
  <a-modal v-model:visible="visible" title="新增雷电订单" :width="isMobile ? '100%' : '550px'" :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}" :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}" :mask-closable="false" @cancel="handleClose">
    <a-form :model="addForm" layout="vertical">
      <a-form-item label="选择平台" required>
        <a-select v-model="addForm.app_id" placeholder="请选择平台" allow-clear @change="handleAppChange">
          <a-option v-for="plat in platformOptions" :key="plat.value" :value="plat.value">
            <SportsOptionLabel :name="plat.label" :price="plat.price" unit="次" />
          </a-option>
        </a-select>
      </a-form-item>

      <a-form-item :label="addForm.app_id === '4' ? '手机号' : '用户 UID'" required>
        <a-input-group style="width: 100%;">
          <a-input v-model="userUid" :placeholder="addForm.app_id === '4' ? '请输入绑定的手机号' : '请输入APP内的UID'" allow-clear />
          <a-button v-if="addForm.app_id !== '4'" type="primary" :loading="ruleLoading" @click="getRunRule">获取规则</a-button>
        </a-input-group>
      </a-form-item>

      <template v-if="ruleLoaded || addForm.app_id === '4'">
        <a-row :gutter="12">
          <a-col :span="12">
            <a-form-item v-if="addForm.school_name" label="学校"><a-input v-model="addForm.school_name" disabled /></a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item v-if="addForm.app_id !== '4'" label="跑步区域" required>
              <a-select v-model="addForm.zone_id" placeholder="请选择跑区" @change="(val: any) => { const z = runZoneOptions.find((z) => String(z.id) === String(val)); if (z) addForm.zone_name = z.name }">
                <a-option v-for="zone in runZoneOptions" :key="zone.id" :value="zone.id" :label="zone.name" />
              </a-select>
            </a-form-item>
          </a-col>
        </a-row>
        <a-row :gutter="12">
          <a-col :span="12"><a-form-item label="开始日期" required><a-date-picker v-model="addForm.start_date" format="YYYY-MM-DD" value-format="YYYY-MM-DD" style="width: 100%;" /></a-form-item></a-col>
          <a-col :span="12"><a-form-item label="每日里程 (KM)" required><a-input-number v-model="addForm.mile" :precision="1" :step="0.1" :min="1" :max="10" /></a-form-item></a-col>
        </a-row>

        <a-form-item label="跑步时间设置" required>
          <a-space direction="vertical" style="width: 100%;">
            <a-switch v-if="addForm.app_id !== '4'" v-model="customTime.flag">
              <template #checked>自定义时间</template><template #unchecked>官方预设时间</template>
            </a-switch>
            <a-select v-if="!customTime.flag && addForm.app_id !== '4'" v-model="addForm.run_time" placeholder="请选择官方规定时间段">
              <a-option v-for="time in startTimeRangeOptions" :key="time.time" :value="time.time" :label="time.time" />
            </a-select>
            <a-row v-if="customTime.flag || addForm.app_id === '4'" :gutter="12">
              <a-col :span="12"><a-time-picker v-model="customTime.start" format="HH:mm:ss" value-format="HH:mm:ss" placeholder="开始时间" style="width: 100%;" /></a-col>
              <a-col :span="12"><a-time-picker v-model="customTime.end" format="HH:mm:ss" value-format="HH:mm:ss" placeholder="结束时间" style="width: 100%;" /></a-col>
            </a-row>
          </a-space>
        </a-form-item>

        <a-form-item label="跑步周期" required>
          <a-checkbox-group v-model="addForm.weeks">
            <a-checkbox :value="1">周一</a-checkbox><a-checkbox :value="2">周二</a-checkbox><a-checkbox :value="3">周三</a-checkbox>
            <a-checkbox :value="4">周四</a-checkbox><a-checkbox :value="5">周五</a-checkbox><a-checkbox :value="6">周六</a-checkbox><a-checkbox :value="7">周日</a-checkbox>
          </a-checkbox-group>
        </a-form-item>

        <a-form-item label="下单天数/次数" required>
          <a-input-number v-model="addForm.days" :min="1" :max="100" :step="1" />
        </a-form-item>

        <SportsPriceSummary
          v-if="addForm.mile && addForm.days"
          :amount="computedTotal"
          label="价格核算"
          :detail="['1', '2', '3', '5', '6'].includes(addForm.app_id) && addForm.mile > 2 ? '步道系列单次超过 2km 时，最高按 2km 计费' : ''"
        />
      </template>
    </a-form>
    <template #footer>
      <a-space>
        <a-button @click="handleClose">取消</a-button>
        <a-button type="primary" :loading="submitLoading" :disabled="!(ruleLoaded || addForm.app_id === '4')" @click="submitOrder">确认下单</a-button>
      </a-space>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { computed, reactive, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'
import SportsOptionLabel from '../../components/SportsOptionLabel.vue'
import SportsPriceSummary from '../../components/SportsPriceSummary.vue'
import { useSportsPriceScale } from '../../composables/useSportsPriceScale'

const props = defineProps<{ leidianList: any[] }>()
const emit = defineEmits<{ (e: 'success'): void }>()

const visible = ref(false)
const { isMobile } = useDevice()
const { formatSportsPrice } = useSportsPriceScale()

const ruleLoading = ref(false)
const submitLoading = ref(false)
const ruleLoaded = ref(false)
const userUid = ref('')
const runZoneOptions = ref<any[]>([])
const startTimeRangeOptions = ref<any[]>([])
const customTime = reactive({ flag: false, start: '06:00:00', end: '23:00:00' })

const addForm = reactive({
  app_id: '1',
  uid: '',
  school_name: '',
  zone_id: '',
  zone_name: '',
  start_date: localDate(),
  run_time: '',
  mile: 2.0,
  weeks: [1, 2, 3, 4, 5, 6, 7],
  days: 1
})

const appIdMap: Record<string, string> = {
  1: 'leidian_bdlp',
  2: 'leidian_bdlr',
  3: 'leidian_bdzyyp',
  4: 'leidian_lejian',
  5: 'leidian_wugan',
  6: 'leidian_wxmini'
}
const nameMap: Record<string, string> = {
  1: '步道乐跑',
  2: '步道人脸跑',
  3: '步道自由跑',
  4: '乐健体育',
  5: '步道无感抓拍',
  6: '步道微信小程序'
}

const platformOptions = computed(() => Object.entries(appIdMap).map(([value, configId]) => {
  const cfg = props.leidianList.find((item) => item.id === configId)
  return { value, label: nameMap[value], price: formatSportsPrice(cfg?.price || 0) }
}))

const computedTotal = computed(() => {
  const cfg = props.leidianList.find((item) => item.id === appIdMap[addForm.app_id])
  const mile = ['1', '2', '3', '5', '6'].includes(addForm.app_id) ? Math.min(Number(addForm.mile) || 0, 2) : Number(addForm.mile) || 0
  const cents = roundedProductCents(String(cfg?.price ?? '0'), String(mile))
  return formatCents(cents * BigInt(Math.max(1, Number(addForm.days) || 1)))
})

function localDate(date = new Date()) {
  const offset = date.getTimezoneOffset() * 60_000
  return new Date(date.getTime() - offset).toISOString().slice(0, 10)
}

/** Decimal-string multiplication rounded half-up to cents, without binary float errors. */
function roundedProductCents(left: string, right: string) {
  const parse = (value: string) => {
    const match = value.trim().match(/^(\d+)(?:\.(\d+))?$/)
    if (!match) return { amount: 0n, scale: 0 }
    const fraction = match[2] || ''
    return { amount: BigInt(`${match[1]}${fraction}`), scale: fraction.length }
  }
  const a = parse(left)
  const b = parse(right)
  const product = a.amount * b.amount
  const divisor = 10n ** BigInt(a.scale + b.scale)
  return (product * 100n * 2n + divisor) / (divisor * 2n)
}

function formatCents(cents: bigint) {
  return `${cents / 100n}.${String(cents % 100n).padStart(2, '0')}`
}

const normalizeTime = (value: unknown) => {
  const text = String(value || '').trim()
  if (!text) return ''
  const match = text.match(/^(\d{1,2}):(\d{2})(?::(\d{2}))?$/)
  if (!match) return text
  return `${String(Number(match[1])).padStart(2, '0')}:${match[2]}:${match[3] || '00'}`
}

let ruleRequestGeneration = 0

function resetForm() {
  userUid.value = ''
  ruleLoaded.value = false
  runZoneOptions.value = []
  startTimeRangeOptions.value = []
  customTime.flag = false
  customTime.start = '06:00:00'
  customTime.end = '23:00:00'
  Object.assign(addForm, { app_id: '1', uid: '', school_name: '', zone_id: '', zone_name: '', start_date: localDate(), run_time: '', mile: 2.0, weeks: [1, 2, 3, 4, 5, 6, 7], days: 1 })
}

function handleClose() {
  visible.value = false
  resetForm()
}

function add(projectId?: string) {
  resetForm()
  addForm.app_id = Object.entries(appIdMap).find(([, configId]) => configId === projectId)?.[0] || '1'
  handleAppChange()
  visible.value = true
}

function handleAppChange() {
  ruleRequestGeneration++
  ruleLoaded.value = false
  runZoneOptions.value = []
  startTimeRangeOptions.value = []
  addForm.school_name = ''
  addForm.zone_id = ''
  addForm.zone_name = ''
  addForm.run_time = ''
  customTime.flag = addForm.app_id === '4'
  customTime.start = '06:00:00'
  customTime.end = '23:00:00'
}

async function getRunRule() {
  if (!userUid.value) {
    return Message.warning('请输入 APP 内的用户 UID')
  }
  const appId = addForm.app_id
  const uid = userUid.value.trim()
  const requestGeneration = ++ruleRequestGeneration
  ruleLoading.value = true
  ruleLoaded.value = false
  try {
    const res: any = await http.post('/thunder/get_rule', { uid, app_id: appId })
    if (requestGeneration !== ruleRequestGeneration || appId !== addForm.app_id || uid !== userUid.value.trim()) return
    if (res.success && res.data) {
      const data = res.data
      if (!Array.isArray(data.rule) || !data.rule.length || !Array.isArray(data.run_zones) || !data.run_zones.length) {
        ruleLoaded.value = false
        return Message.warning('未查询到跑步规则，请核对学生UID，并在对应App设置跑区后重新获取规则')
      }
      addForm.uid = uid
      addForm.school_name = data.school || ''
      runZoneOptions.value = (data.run_zones || []).map((z: any) => ({ id: z.id, name: z.name }))
      startTimeRangeOptions.value = (data.rule || []).map((r: any, i: number) => ({ id: i, mile: r.mile, time: `${normalizeTime(r.start_time)} - ${normalizeTime(r.end_time)}` }))
      if (runZoneOptions.value.length > 0) {
        addForm.zone_id = runZoneOptions.value[0].id
        addForm.zone_name = runZoneOptions.value[0].name
      }
      if (startTimeRangeOptions.value.length > 0) addForm.mile = startTimeRangeOptions.value[0].mile || 2.0
      ruleLoaded.value = true
      Message.success(res.message || '规则获取成功，请完善配置')
    }
  } catch { /* 拦截器处理 */ } finally {
    if (requestGeneration === ruleRequestGeneration) ruleLoading.value = false
  }
}

async function submitOrder() {
  if (submitLoading.value) return
  if (addForm.app_id === '4') addForm.uid = userUid.value.trim()
  if (!addForm.uid) {
    return Message.warning('账号为空，请填写完整或获取规则')
  }
  if (addForm.app_id !== '4' && !addForm.zone_id) {
    return Message.warning('请选择跑步区域')
  }
  if (!addForm.start_date) {
    return Message.warning('请选择开始日期')
  }
  if (addForm.weeks.length === 0) {
    return Message.warning('至少选择一天跑步周期')
  }
  if (customTime.flag || addForm.app_id === '4') {
    if (!customTime.start || !customTime.end) {
      return Message.warning('自定义时间不可为空')
    }
    addForm.run_time = `${normalizeTime(customTime.start)} - ${normalizeTime(customTime.end)}`
  } else {
    if (!addForm.run_time) {
      Message.warning('请选择官方规定时间段')
      return
    }
  }

  submitLoading.value = true
  try {
    const payload = {
      app_id: addForm.app_id,
      uid: addForm.uid,
      school_name: addForm.school_name || '-',
      zone_id: String(addForm.app_id === '4' ? '1' : addForm.zone_id),
      zone_name: addForm.app_id === '4' ? '-' : addForm.zone_name,
      start_date: addForm.start_date,
      run_time: addForm.run_time.split(' - ').map(normalizeTime).join(' - '),
      mile: String(addForm.mile),
      weeks: addForm.weeks.map(String),
      days: String(addForm.days),
      custom_time: Boolean(customTime.flag)
    }
    const res: any = await http.post('/thunder/order/add', payload)
    Message.success(res.message || '下单成功')
    handleClose()
    emit('success')
  } catch {
    /* 拦截器处理 */
  } finally {
    submitLoading.value = false
  }
}

watch(userUid, (uid) => {
  if (addForm.app_id !== '4' && uid.trim() !== addForm.uid) {
    ruleRequestGeneration++
    ruleLoaded.value = false
    addForm.uid = ''
    addForm.zone_id = ''
    addForm.zone_name = ''
    addForm.run_time = ''
    runZoneOptions.value = []
    startTimeRangeOptions.value = []
  }
})

defineExpose({ add })
</script>
