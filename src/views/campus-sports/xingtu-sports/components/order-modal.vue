<template>
  <a-modal v-model:visible="visible" modal-class="xingtu-order-surface" :title="step === 0 ? '新建星途订单' : '确认星途订单'" width="calc(100% - 32px)" :modal-style="{ maxWidth: '760px' }"
    :body-style="isMobile ? { padding: '16px' } : { padding: '16px 20px', maxHeight: 'calc(100dvh - 180px)', overflowY: 'auto' }"
    :fullscreen="isMobile" :mask-closable="false" :esc-to-close="!loading" :closable="!loading" unmount-on-close @before-cancel="() => !loading">
    <div v-show="step === 0">
      <a-alert v-if="!projects.length" type="warning">暂无可用项目，请先配置星途接口或刷新页面。</a-alert>
      <OrderFields ref="OrderFieldsRef" :model-value="form" :projects="projects" :disabled="loading" compact @update:model-value="(value) => Object.assign(form, value)" />
    </div>
    <a-space v-if="step === 1" direction="vertical" fill :size="12" class="order-confirmation">
      <a-descriptions :column="{ xs: 1, sm: 2 }" size="small">
        <a-descriptions-item label="项目">{{ project?.name }}</a-descriptions-item>
        <a-descriptions-item label="账号 / 姓名">{{ form.account }}</a-descriptions-item>
        <a-descriptions-item label="学校">{{ form.school || '—' }}</a-descriptions-item>
        <a-descriptions-item label="跑步安排">{{ form.count }} 次 · 每次 {{ form.distance }} km</a-descriptions-item>
        <a-descriptions-item label="开始日期">{{ form.start_date }}</a-descriptions-item>
        <a-descriptions-item label="计费方式">按{{ billingLabels[quote?.billing_method || 1] }}计费</a-descriptions-item>
      </a-descriptions>
      <a-alert v-if="activation?.pending" type="warning">开通结果待核对，请联系管理员核对原开通记录，勿重复支付。</a-alert>
      <a-alert v-else-if="activation?.required && !activation.activated" type="warning">
        该账号需要先开通，开通费 ¥ {{ activation.amount }}，与订单费用分别收取。
        <template #action><a-button type="primary" status="warning" :loading="loading" @click="confirmActivation">确认支付开通费</a-button></template>
      </a-alert>
      <a-typography-text v-else-if="activation?.activated" type="secondary" role="status">账号已开通，可以提交订单。</a-typography-text>
      <a-typography-text v-else-if="activation && !activation.required" type="secondary" role="status">当前账号无需开通，可以提交订单。</a-typography-text>
      <a-alert v-if="quote?.billing_method === 3" type="warning">学期订单每单收费一次，下单后次数固定，删除不退款。</a-alert>
    </a-space>
    <template #footer>
      <div class="order-footer">
        <div v-if="step === 1 && quote" class="order-total" aria-live="polite">
          <div>订单费用 <strong>¥ {{ quote.amount }}</strong></div>
          <span class="unit-price">单价 ¥ {{ quote.unit_price }} / {{ billingLabels[quote.billing_method] }}</span>
        </div>
        <a-space wrap class="footer-actions">
          <a-button :disabled="loading" @click="visible = false">取消</a-button>
          <a-button v-if="step === 1" :disabled="loading" @click="step = 0">返回修改</a-button>
          <a-button v-if="step === 0" type="primary" :loading="loading" :disabled="!projects.length" @click="next">下一步，确认费用</a-button>
          <a-button v-else type="primary" :loading="loading" :disabled="Boolean(activation?.pending || (activation?.required && !activation.activated))" @click="confirm">确认支付并下单</a-button>
        </a-space>
      </div>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import type { Activation, Project, Quote } from '@/apis/campus-sports/xingtu'
import { computed, reactive, ref } from 'vue'
import { activateAccount, addOrder, checkActivation, quoteOrder } from '@/apis/campus-sports/xingtu'
import { useDevice } from '@/hooks'
import { billingLabels, getInitForm, showActivationMessage, showReceiptMessage } from '@/views/campus-sports/xingtu-sports/options'
import OrderFields from './order-fields.vue'

const props = defineProps<{ projects: Project[] }>()
const emit = defineEmits<{ (e: 'success'): void }>()
const { isMobile } = useDevice()
const OrderFieldsRef = ref<InstanceType<typeof OrderFields>>()
const visible = ref(false)
const loading = ref(false)
const step = ref(0)
const form = reactive(getInitForm())
const quote = ref<Quote>()
const activation = ref<Activation>()
const requestId = ref('')
const project = computed(() => props.projects.find((item) => item.id === form.project_id))
const add = (projectId?: string) => {
  Object.assign(form, getInitForm(), { project_id: props.projects.find((item) => item.id === projectId)?.id || '' })
  quote.value = undefined
  activation.value = undefined
  requestId.value = crypto.randomUUID()
  step.value = 0
  visible.value = true
}
const next = async () => {
  if (await OrderFieldsRef.value?.validate()) return
  loading.value = true
  try {
    if (project.value?.api_url && project.value.verification_method !== 2 && !await OrderFieldsRef.value?.verify(false)) return
    activation.value = (await checkActivation(form)).data
    OrderFieldsRef.value?.setActivation(activation.value)
    quote.value = (await quoteOrder(form)).data
    step.value = 1
  } finally {
    loading.value = false
  }
}
const confirmActivation = async () => {
  if (!activation.value?.quote_token) return
  loading.value = true
  try {
    activation.value = (await activateAccount({ ...form, quote_token: activation.value.quote_token })).data
    OrderFieldsRef.value?.setActivation(activation.value)
    showActivationMessage(activation.value)
  } finally {
    loading.value = false
  }
}
const confirm = async () => {
  if (!quote.value || loading.value || activation.value?.pending || (activation.value?.required && !activation.value.activated)) return
  loading.value = true
  try {
    const res = await addOrder({ ...form, quote_token: quote.value.quote_token, request_id: requestId.value })
    const messages: Record<string, string> = { pending: '订单已记录，结果待核对。请在订单列表同步，勿重复下单。', rejected: res.data.message || '下单未受理，预扣已退回', confirmed: '订单提交成功' }
    showReceiptMessage({ ...res.data, message: messages[res.data.state] || res.data.message })
    visible.value = false
    emit('success')
  } finally {
    loading.value = false
  }
}
defineExpose({ add })
</script>

<style scoped>
.order-confirmation { overflow-wrap: anywhere; }
.order-footer { display: flex; flex-wrap: wrap; gap: 8px 16px; align-items: center; justify-content: space-between; }
.order-total { font-size: 13px; color: var(--color-text-2); text-align: left; }
.order-total strong { margin-left: 4px; font-size: 18px; font-variant-numeric: tabular-nums; color: var(--color-text-1); }
.unit-price { font-size: 12px; }
.footer-actions { margin-left: auto; }

@media (width <= 575px) {
  .footer-actions :deep(.arco-btn) { min-height: 36px; }
}
</style>

<style lang="scss">
body[arco-theme='dark'] .xingtu-order-surface {
  .arco-input,
  .arco-select-view-value,
  .arco-select-view-input,
  .arco-picker-input input,
  .arco-btn:not(.arco-btn-primary, .arco-btn-disabled) {
    color: var(--color-text-1);
  }
}
</style>
