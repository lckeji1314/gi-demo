<template>
  <a-modal v-model:visible="visible" :title="`订单 #${order?.id || ''} · ${kind === 'renew' ? '续费' : '更新密码'}`" width="calc(100% - 32px)" :modal-style="{ maxWidth: '520px' }" :mask-closable="false" :closable="!submitting" :esc-to-close="!submitting" unmount-on-close>
    <a-space direction="vertical" fill :size="16">
      <a-alert>{{ order?.school }} · {{ order?.user }}</a-alert>
      <a-alert v-if="uncertain" type="warning">续费结果待核对，请恢复原请求，不要重复提交。</a-alert>
      <a-form ref="FormRef" :model="form" layout="vertical" :disabled="submitting || uncertain">
        <a-form-item v-if="kind === 'renew'" field="addTimes" label="增加次数" :rules="[{ required: true, type: 'number', min: 1, max: 800, message: '请输入 1～800 次' }]"><a-input-number v-model="form.addTimes" :min="1" :max="800" :precision="0" /></a-form-item>
        <a-form-item v-else field="pass" label="新的运动账号密码" :rules="[{ required: true, maxLength: 200, message: '请输入新的运动账号密码，最多 200 字符' }]"><a-input-password v-model="form.pass" placeholder="填写已在运动平台修改的密码" :input-attrs="{ autocomplete: 'new-password' }" /></a-form-item>
      </a-form>
      <a-alert v-if="failed" type="error">费用获取失败，请稍后重新核算。</a-alert>
      <SportsPriceSummary v-if="quote" class="renew-summary" :amount="quote.amount" label="本次续费" :detail="`¥ ${quote.unitPrice} / 次 × ${form.addTimes} 次`" />
    </a-space>
    <template #footer><a-space><a-button :disabled="submitting" @click="visible = false">取消</a-button><a-button v-if="kind === 'renew' && !quote && !uncertain" type="primary" :loading="quoting" @click="getQuote">核算费用</a-button><a-button v-else type="primary" :loading="submitting" @click="submit">{{ uncertain ? '恢复原请求' : kind === 'renew' ? `确认续费 · ¥ ${quote?.amount}` : '保存密码' }}</a-button></a-space></template>
  </a-modal>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { Order, Quote } from '@/apis/campus-sports/juzi'
import { Message } from '@arco-design/web-vue'
import { reactive, ref, watch } from 'vue'
import { getOrder, operationError, quoteRenewal, recoverOrder, renewOrder, updatePassword } from '@/apis/campus-sports/juzi'
import SportsPriceSummary from '@/views/campus-sports/components/SportsPriceSummary.vue'

const emit = defineEmits<{ (e: 'updated', order: Order): void, (e: 'refresh'): void }>()
const FormRef = ref<FormInstance>()
const visible = ref(false)
const order = ref<Order>()
const kind = ref<'renew' | 'password'>('renew')
const form = reactive({ addTimes: 1, pass: '' })
const quote = ref<Quote>()
const quoting = ref(false)
const submitting = ref(false)
const failed = ref(false)
const uncertain = ref(false)
const requestId = ref('')
let version = 0
const getQuote = async () => {
  if (!order.value || quoting.value || await FormRef.value?.validate()) return
  const current = ++version
  quoting.value = true
  failed.value = false
  try {
    const response = await quoteRenewal(order.value.id, form.addTimes)
    if (current === version && visible.value) quote.value = response.data
  } catch {
    if (current === version) failed.value = true
  } finally {
    if (current === version) quoting.value = false
  }
}
const submit = async () => {
  if (!order.value || submitting.value || await FormRef.value?.validate()) return
  if (kind.value === 'renew' && !quote.value && !uncertain.value) return
  submitting.value = true
  try {
    const response = uncertain.value ? await recoverOrder(order.value.id, requestId.value) : kind.value === 'password' ? await updatePassword(order.value.id, form.pass) : await renewOrder({ id: order.value.id, addTimes: form.addTimes, requestId: requestId.value, quoteToken: quote.value!.quoteToken })
    emit('updated', response.data)
    if (response.data.pending_operation) Message.warning('操作已受理，结果待核对，请在列表恢复原请求')
    else Message.success(kind.value === 'renew' ? '续费已完成' : '密码已更新')
    uncertain.value = false
    visible.value = false
    form.pass = ''
  } catch (error) {
    if (kind.value === 'renew') {
      const outcome = operationError(error)
      uncertain.value = !outcome.rejected
      if (outcome.rejected) {
        quote.value = undefined
        requestId.value = crypto.randomUUID()
      }
      try {
        const current = await getOrder(order.value.id)
        emit('updated', current.data)
        if (current.data.pending_operation) uncertain.value = true
      } catch {
        // Retain the original request when confirmation is unavailable.
      }
    }
    emit('refresh')
  } finally {
    submitting.value = false
  }
}
const open = (item: Order, action: 'renew' | 'password') => {
  version++
  order.value = item
  kind.value = action
  form.addTimes = 1
  form.pass = ''
  quote.value = undefined
  failed.value = false
  uncertain.value = false
  quoting.value = false
  requestId.value = crypto.randomUUID()
  visible.value = true
}
watch(() => form.addTimes, () => {
  version++
  quote.value = undefined
  failed.value = false
  quoting.value = false
  requestId.value = crypto.randomUUID()
}, { flush: 'sync' })
watch(visible, (value) => {
  if (!value) {
    version++
    form.pass = ''
  }
})
defineExpose({ open })
</script>

<style scoped>
.renew-summary { box-sizing: border-box; }
</style>
