<template>
  <a-modal v-model:visible="visible" title="编辑订单" width="calc(100% - 32px)" :modal-style="{ maxWidth: '640px' }"
    :fullscreen="isMobile" :mask-closable="false" :closable="!loading" :esc-to-close="!loading" unmount-on-close @close="reset">
    <a-spin :loading="loading" style="width: 100%">
      <a-space direction="vertical" fill :size="20">
        <a-alert v-if="order && !project" type="warning">当前项目资料尚未加载或项目不可用，请稍后重试。</a-alert>
        <template v-if="order && project">
          <a-descriptions :column="isMobile ? 1 : 2" size="small" bordered>
            <a-descriptions-item label="项目">{{ order.project_name }}</a-descriptions-item>
            <a-descriptions-item label="账号 / 姓名">{{ order.account }}</a-descriptions-item>
            <a-descriptions-item v-if="order.school" label="学校">{{ order.school }}</a-descriptions-item>
            <a-descriptions-item v-if="order.plan_name" label="计划">{{ order.plan_name }}</a-descriptions-item>
            <a-descriptions-item label="每次距离">{{ order.distance }} km</a-descriptions-item>
            <a-descriptions-item v-if="Number(order.pace)" label="配速">{{ order.pace }} 分钟 / km</a-descriptions-item>
            <a-descriptions-item label="开始日期">{{ order.start_date }}</a-descriptions-item>
            <a-descriptions-item label="计费方式">按{{ billingLabels[order.billing_method] }}计费</a-descriptions-item>
          </a-descriptions>
          <a-alert v-if="pending" type="warning">
            上次编辑结果待核对，请先同步订单。
            <template #action><a-button :loading="loading" @click="sync">同步订单</a-button></template>
          </a-alert>
          <a-form v-else-if="step === 0" ref="FormRef" :model="form" :disabled="loading" layout="vertical">
            <a-form-item v-if="canChangePassword" field="password" :label="project.verification_method === 2 ? '新学号' : '新密码'">
              <a-input-password v-model="form.password" placeholder="留空保留原值" :max-length="100" autocomplete="new-password" />
            </a-form-item>
            <a-form-item v-if="showDevice" field="device_info" label="设备信息" :rules="deviceRules">
              <a-input v-model="form.device_info" :disabled="isSemester" placeholder="请输入设备信息" :max-length="255" allow-clear />
            </a-form-item>
            <a-form-item v-if="showIdentity" field="identity_info" label="身份信息" :rules="identityRules">
              <a-input v-model="form.identity_info" :disabled="isSemester" placeholder="请输入身份证号" :max-length="18" allow-clear />
            </a-form-item>
            <a-form-item field="count" label="总次数" :rules="[{ required: true, validator: validateCount }]">
              <a-input-number v-model="form.count" :min="order.count" :max="100000" :precision="0" :disabled="isSemester" />
              <template #extra>{{ isSemester ? '学期订单次数固定' : `原 ${order.count} 次，只能增加，追加费用将在下一步确认` }}</template>
            </a-form-item>
            <a-form-item field="run_days" label="跑步周期" :rules="[{ required: true, type: 'array', minLength: 1, message: '至少选择一天' }]">
              <a-checkbox-group v-model="form.run_days" :options="weekOptions" />
            </a-form-item>
          </a-form>
          <template v-else>
            <a-descriptions title="确认修改" :column="isMobile ? 1 : 2" bordered>
              <a-descriptions-item label="总次数">{{ order.count }} → {{ form.count }} 次</a-descriptions-item>
              <a-descriptions-item label="跑步周期">{{ dayLabels }}</a-descriptions-item>
              <a-descriptions-item v-if="form.password" :label="project.verification_method === 2 ? '学号' : '密码'">已填写新值</a-descriptions-item>
              <a-descriptions-item v-if="showDevice && !isSemester" label="设备信息">{{ form.device_info || '—' }}</a-descriptions-item>
              <a-descriptions-item v-if="showIdentity && !isSemester" label="身份信息">{{ form.identity_info || '—' }}</a-descriptions-item>
            </a-descriptions>
            <a-alert v-if="activation?.pending" type="warning">开通结果待核对，请核对原开通记录后再保存。</a-alert>
            <a-alert v-else-if="activation?.required && !activation.activated" type="warning">
              新学号需要开通，开通费 ¥ {{ activation.amount }}。
              <template #action><a-button type="primary" :loading="loading" @click="confirmActivation">确认支付开通费</a-button></template>
            </a-alert>
            <PriceSummary title="本次追加费用" :amount="quote?.extra_fee || '0'" />
          </template>
        </template>
      </a-space>
    </a-spin>
    <template #footer>
      <a-space wrap>
        <a-button :disabled="loading" @click="visible = false">取消</a-button>
        <a-button v-if="step === 1" :disabled="loading" @click="step = 0">返回修改</a-button>
        <a-button v-if="step === 0" type="primary" :loading="loading" :disabled="!order || !project || pending" @click="next">下一步，确认修改</a-button>
        <a-button v-else type="primary" :loading="loading" :disabled="Boolean(activation?.pending || (activation?.required && !activation.activated))" @click="confirm">
          {{ Number(quote?.extra_fee) > 0 ? '确认支付并保存' : '确认保存' }}
        </a-button>
      </a-space>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import type { FieldRule, FormInstance } from '@arco-design/web-vue'
import type { Activation, Order, OrderEditForm, OrderEditQuote, Project } from '@/apis/campus-sports/xingtu'
import { Message } from '@arco-design/web-vue'
import { computed, reactive, ref } from 'vue'
import { activateAccount, checkActivation, editOrder, quoteOrderEdit, syncOrder, verifyAccount } from '@/apis/campus-sports/xingtu'
import { useDevice } from '@/hooks'
import { billingLabels, getInitForm, showActivationMessage, showReceiptMessage, weekOptions } from '../options'
import PriceSummary from './price-summary.vue'

const props = defineProps<{ projects: Project[] }>()
const emit = defineEmits<{ (e: 'success'): void, (e: 'updated', order: Order): void }>()
const { isMobile } = useDevice()
const FormRef = ref<FormInstance>()
const visible = ref(false)
const loading = ref(false)
const step = ref(0)
const requestId = ref('')
const order = ref<Order>()
const project = computed(() => props.projects.find((item) => item.id === order.value?.project_id))
const pending = computed(() => !!order.value?.edit_pending)
const quote = ref<OrderEditQuote>()
const activation = ref<Activation>()
const getInitEditForm = () => ({ id: 0, password: '', count: 1, run_days: [] as number[], identity_info: '', device_info: '' })
const form = reactive(getInitEditForm())
const isSemester = computed(() => order.value?.billing_method === 3)
const canChangePassword = computed(() => !isSemester.value || project.value?.verification_method === 2)
const showDevice = computed(() => project.value?.is_device === 1 || !!order.value?.device_info)
const showIdentity = computed(() => project.value?.is_identity === 1 || !!order.value?.identity_info)
const dayLabels = computed(() => weekOptions.filter((day) => form.run_days.includes(day.value)).map((day) => day.label).join('、'))
const deviceRules = computed<FieldRule[]>(() => [{ required: !isSemester.value && project.value?.is_device === 1, message: '请填写设备信息' }])
const identityRules = computed<FieldRule[]>(() => (isSemester.value
  ? []
  : [
      { required: !isSemester.value && project.value?.is_identity === 1, message: '请填写身份信息' },
      { match: /^(?:\d{1,18}|\d{17}[A-Z])?$/i, message: '请填写有效身份证号' }
    ]))
const validateCount = (value: number, callback: (error?: string) => void) => callback(Number.isInteger(value) && value >= (order.value?.count || 1) && value <= 100000 ? undefined : '次数不可下调，最多100000次')
const activationForm = computed(() => ({
  ...getInitForm(),
  ...order.value,
  order_id: order.value?.id,
  password: form.password,
  count: form.count,
  run_days: [...form.run_days],
  distance: Number(order.value?.distance || 0),
  pace: Number(order.value?.pace || 0),
  calories: Number(order.value?.calories || 0),
  elevation_gain: Number(order.value?.elevation_gain || 0)
}))
const getPayload = (): OrderEditForm => ({
  id: form.id,
  password: canChangePassword.value ? form.password : '',
  count: form.count,
  run_days: [...form.run_days],
  ...(isSemester.value ? {} : { identity_info: form.identity_info.trim(), device_info: form.device_info.trim() })
})
const reset = () => {
  order.value = undefined
  quote.value = undefined
  activation.value = undefined
  Object.assign(form, getInitEditForm())
}
const setOrder = (item: Order) => {
  order.value = { ...item, run_days: [...item.run_days] }
  Object.assign(form, { id: item.id, password: '', count: item.count, run_days: [...item.run_days], identity_info: item.identity_info || '', device_info: item.device_info || '' })
}
const edit = (item: Order) => {
  if (loading.value) return
  reset()
  setOrder(item)
  requestId.value = crypto.randomUUID()
  step.value = 0
  visible.value = true
}
const sync = async () => {
  if (loading.value || !order.value) return
  loading.value = true
  try {
    const res = await syncOrder(order.value.id)
    setOrder(res.data)
    emit('updated', res.data)
    Message.success('订单已同步')
  } finally {
    loading.value = false
  }
}
const next = async () => {
  if (loading.value || !order.value || !project.value || pending.value || await FormRef.value?.validate()) return
  loading.value = true
  quote.value = undefined
  activation.value = undefined
  try {
    if (form.password && project.value?.api_url) await verifyAccount(activationForm.value)
    if (form.password) activation.value = (await checkActivation(activationForm.value)).data
    quote.value = (await quoteOrderEdit(getPayload())).data
    step.value = 1
  } finally {
    loading.value = false
  }
}
const confirmActivation = async () => {
  if (loading.value || !activation.value?.quote_token) return
  loading.value = true
  try {
    activation.value = (await activateAccount({ ...activationForm.value, quote_token: activation.value.quote_token })).data
    showActivationMessage(activation.value)
  } finally {
    loading.value = false
  }
}
const confirm = async () => {
  if (loading.value || !quote.value || activation.value?.pending || (activation.value?.required && !activation.value.activated)) return
  loading.value = true
  try {
    const res = await editOrder({ ...getPayload(), request_id: requestId.value, quote_token: quote.value.quote_token })
    showReceiptMessage(res.data)
    emit('success')
    visible.value = false
  } finally {
    loading.value = false
  }
}
defineExpose({ edit })
</script>
