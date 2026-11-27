<template>
  <a-space direction="vertical" fill :size="compact ? 8 : 12" :class="{ 'compact-cost-preview': compact }">
    <a-descriptions title="费用预览" :column="compact ? { xs: 1, sm: 2 } : 1" size="small" :bordered="!compact">
      <a-descriptions-item label="预计跑步费用">{{ orderAmount === undefined ? '请填写有效次数及距离，并确认项目售价已配置' : `¥ ${orderAmount}` }}</a-descriptions-item>
      <a-descriptions-item v-if="project.is_activation" label="首次开通费">{{ activationFee === undefined ? '未配置，请联系管理员设置开通费' : `¥ ${activationFee}` }}</a-descriptions-item>
      <a-descriptions-item v-if="project.is_activation || !compact" :label="knownState ? '本次下单预计合计' : '首次下单预计合计'">{{ total === undefined ? '待确认' : `¥ ${total}` }}</a-descriptions-item>
    </a-descriptions>
    <template v-if="project.is_activation">
      <a-space wrap>
        <a-button :loading="loading" :disabled="disabled || !canCheck" @click="check">查询开通状态</a-button>
        <a-typography-text v-if="!canCheck" type="secondary">请先填写{{ project.verification_method === 2 ? '姓名、学号' : '账号、密码' }}{{ project.is_school ? '和学校' : '' }}。</a-typography-text>
      </a-space>
      <a-alert v-if="failed" type="warning">开通状态查询失败，请重试。查询不会扣费。</a-alert>
      <a-alert v-else-if="status?.pending" type="warning">原开通结果待核对，请联系管理员核对，勿重复支付。</a-alert>
      <template v-else-if="compact">
        <a-typography-text v-if="status && !status.required" type="secondary" role="status">当前账号无需开通，本次不收取开通费。</a-typography-text>
        <a-typography-text v-else-if="status?.activated" type="secondary" role="status">账号已开通，本次不收取开通费。</a-typography-text>
        <a-typography-text v-else-if="status?.required" type="secondary" role="status">账号尚未开通，首次需另付开通费 ¥ {{ status.amount }}。</a-typography-text>
      </template>
      <a-alert v-else-if="status && !status.required" type="success">当前账号无需开通，本次不收取开通费。</a-alert>
      <a-alert v-else-if="status?.activated" type="success">账号已开通，本次不收取开通费。</a-alert>
      <a-alert v-else-if="status?.required" type="info">账号尚未开通，首次需另付开通费 ¥ {{ status.amount }}。</a-alert>
    </template>
    <a-typography-text type="secondary" :class="{ 'cost-hint': compact }">{{ compact ? (project.is_activation ? '仅查询状态，不扣费；实际费用在下一步确认。' : '费用为预估，以确认页为准。') : (project.is_activation ? '仅查询状态，不扣费；开通及下单费用将在下一步重新确认。' : '费用为预估，下单前将重新确认实际费用。') }}</a-typography-text>
  </a-space>
</template>

<script setup lang="ts">
import type { Activation, ActivationIdentity, OrderForm, Project } from '@/apis/campus-sports/xingtu'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { checkActivation } from '@/apis/campus-sports/xingtu'
import { estimateOrderPrice, sumPrices } from '../options'

const props = defineProps<{ form: OrderForm, project: Project, disabled?: boolean, compact?: boolean }>()
const loading = ref(false)
const failed = ref(false)
const status = ref<Activation>()
const identity = computed<ActivationIdentity>(() => ({ project_id: props.form.project_id, school: props.form.school, account: props.form.account, password: props.form.password }))
const identityKey = computed(() => JSON.stringify(identity.value))
const canCheck = computed(() => !!(identity.value.project_id && identity.value.account.trim() && identity.value.password.trim() && (!props.project.is_school || identity.value.school.trim())))
const orderAmount = computed(() => estimateOrderPrice(props.project, props.form))
const activationFee = computed(() => props.project.activation_fee_configured && props.project.activation_fee != null ? props.project.activation_fee : undefined)
const knownState = computed(() => !!status.value && !status.value.pending)
const total = computed(() => {
  if (orderAmount.value === undefined || status.value?.pending) return undefined
  if (!props.project.is_activation || (status.value && (!status.value.required || status.value.activated))) return orderAmount.value
  const fee = status.value?.amount ?? activationFee.value
  return fee === undefined ? undefined : sumPrices([orderAmount.value, fee])
})
let version = 0
watch(identityKey, () => {
  version++
  status.value = undefined
  failed.value = false
  loading.value = false
}, { flush: 'sync' })
onBeforeUnmount(() => version++)
const check = async () => {
  if (!canCheck.value || loading.value || props.disabled) return
  const current = ++version
  const key = identityKey.value
  loading.value = true
  failed.value = false
  try {
    const res = await checkActivation({ ...identity.value })
    if (current === version && key === identityKey.value) status.value = res.data
  } catch {
    if (current === version) failed.value = true
  } finally {
    if (current === version) loading.value = false
  }
}
const setActivation = (value: Activation) => {
  version++
  status.value = { ...value }
  failed.value = false
  loading.value = false
}
defineExpose({ setActivation })
</script>

<style scoped>
.compact-cost-preview { padding-top: 12px; margin-top: 12px; border-top: 1px solid var(--color-border-2); }
.compact-cost-preview :deep(.arco-descriptions-title) { margin-bottom: 8px; font-size: 14px; }
.compact-cost-preview :deep(.arco-descriptions-item) { padding-bottom: 4px; overflow-wrap: anywhere; }
.cost-hint { font-size: 12px; }
</style>
