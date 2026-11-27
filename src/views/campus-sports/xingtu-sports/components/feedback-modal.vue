<template>
  <a-modal v-model:visible="visible" :title="`订单 #${order?.id || ''} · 工单反馈`" width="calc(100% - 32px)"
    :modal-style="{ maxWidth: '720px' }" :fullscreen="isMobile" :footer="false" :mask-closable="false" :closable="!sending" :esc-to-close="!sending" unmount-on-close>
    <a-space direction="vertical" fill :size="20">
      <a-descriptions key="order-info" :column="{ xs: 1, sm: 2 }" size="small">
        <a-descriptions-item label="项目">{{ order?.project_name }}</a-descriptions-item>
        <a-descriptions-item label="账号 / 姓名">{{ order?.account }}</a-descriptions-item>
      </a-descriptions>
      <a-alert v-if="failed" key="load-error" type="warning">工单加载失败。<template #action><a-button @click="load">重试</a-button></template></a-alert>
      <a-spin key="content" :loading="loading" class="feedback-content">
        <a-space v-if="!failed" direction="vertical" fill :size="16">
          <a-row v-if="tickets.length && (pagination.total > 1 || canSubmit)" key="tools" justify="space-between" align="center" :gutter="[8, 8]">
            <a-col flex="auto">
              <a-select v-if="pagination.total > 1" v-model="selectedId" aria-label="选择工单" :disabled="sending || loading" @change="showForm = false">
                <a-option v-for="ticket in tickets" :key="ticket.id" :value="ticket.id">#{{ ticket.id }} · {{ statusLabels[ticket.status] }} · {{ formatTime(ticket.created_at) }}</a-option>
                <template v-if="tickets.length < pagination.total" #footer><a-button type="text" long :loading="loadingMore" @click.stop="loadMore">加载更早工单</a-button></template>
              </a-select>
            </a-col>
            <a-col v-if="canSubmit && !showForm" flex="none"><a-button :disabled="sending" @click="showForm = true">提交新反馈</a-button></a-col>
          </a-row>
          <TicketThread v-if="selectedId && order && !showForm" :key="`${order.id}-${selectedId}`" :ticket-id="selectedId" :order-id="order.id" @loaded="syncTicket" @updated="emit('success')" @busy-change="replying = $event" />
          <a-form v-if="canSubmit && (showForm || !selectedId)" key="new-form" ref="FormRef" :model="form" :disabled="sending" layout="vertical">
            <a-form-item field="content" label="问题描述" :rules="[{ required: true, validator: validateContent }]">
              <a-textarea v-model="form.content" placeholder="请详细描述您遇到的问题" :auto-size="{ minRows: 5, maxRows: 10 }" :max-length="500" show-word-limit />
            </a-form-item>
            <a-space>
              <a-button type="primary" :loading="submitting" @click="confirm">提交反馈</a-button>
              <a-button v-if="selectedId" :disabled="sending" @click="showForm = false">取消</a-button>
            </a-space>
          </a-form>
          <a-empty v-if="!loading && !selectedId && !canSubmit" key="empty" description="暂无工单" />
        </a-space>
      </a-spin>
    </a-space>
  </a-modal>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { Order, Ticket } from '@/apis/campus-sports/xingtu'
import { computed, reactive, ref, watch } from 'vue'
import { addTicket, getTickets } from '@/apis/campus-sports/xingtu'
import { useDevice } from '@/hooks'
import { formatTime, showReceiptMessage } from '../options'
import TicketThread from './ticket-thread.vue'

const emit = defineEmits<{ (e: 'success'): void }>()
const { isMobile } = useDevice()
const FormRef = ref<FormInstance>()
const visible = ref(false)
const loading = ref(false)
const loadingMore = ref(false)
const submitting = ref(false)
const replying = ref(false)
const sending = computed(() => submitting.value || replying.value)
const failed = ref(false)
const showForm = ref(false)
const selectedId = ref(0)
const order = ref<Order>()
const tickets = ref<Ticket[]>([])
const form = reactive({ content: '', request_id: '' })
const pagination = reactive({ current: 1, pageSize: 10, total: 0 })
const hasOpenTicket = ref(false)
const canSubmit = computed(() => !loading.value && !failed.value && !hasOpenTicket.value && order.value?.state === 'confirmed')
const statusLabels: Record<number, string> = { 0: '待核对', 1: '待处理', 2: '处理中', 3: '已关闭' }
const validateContent = (value: string, callback: (error?: string) => void) => callback(value.trim() ? undefined : '请填写问题描述')
let version = 0
const getPage = async (page: number, orderId: number) => {
  const res = await getTickets({ page, pageSize: pagination.pageSize, order_id: orderId })
  if (res.data.records.some((ticket) => ticket.order_id !== orderId)) throw new Error('工单与订单不匹配')
  return res.data
}
const load = async () => {
  if (!order.value) return
  const current = ++version
  const orderId = order.value.id
  loading.value = true
  failed.value = false
  try {
    let page = 1
    let data = await getPage(page, orderId)
    const records = [...data.records]
    while (data.has_open_ticket && !records.some((ticket) => ticket.status !== 3) && page * pagination.pageSize < data.total) {
      if (current !== version || !visible.value) return
      data = await getPage(++page, orderId)
      records.push(...data.records)
    }
    if (current !== version || !visible.value) return
    tickets.value = records
    Object.assign(pagination, { current: page, total: data.total })
    hasOpenTicket.value = data.has_open_ticket
    selectedId.value = records.find((ticket) => ticket.status !== 3)?.id || records[0]?.id || 0
  } catch {
    if (current === version) failed.value = true
  } finally {
    if (current === version) loading.value = false
  }
}
const loadMore = async () => {
  if (!order.value || sending.value || loadingMore.value || tickets.value.length >= pagination.total) return
  const current = version
  loadingMore.value = true
  try {
    const data = await getPage(pagination.current + 1, order.value.id)
    if (current !== version || !visible.value) return
    tickets.value.push(...data.records.filter((ticket) => !tickets.value.some((item) => item.id === ticket.id)))
    pagination.current++
    pagination.total = data.total
  } finally {
    if (current === version) loadingMore.value = false
  }
}
const syncTicket = (ticket: Ticket) => {
  if (!visible.value || ticket.order_id !== order.value?.id || ticket.id !== selectedId.value) return
  const index = tickets.value.findIndex((item) => item.id === ticket.id)
  if (index >= 0) {
    tickets.value[index] = ticket
  } else {
    tickets.value.unshift(ticket)
    pagination.total++
  }
  hasOpenTicket.value = tickets.value.some((item) => item.status !== 3)
}
const open = (item: Order) => {
  order.value = item
  tickets.value = []
  selectedId.value = 0
  showForm.value = false
  hasOpenTicket.value = false
  loadingMore.value = false
  Object.assign(pagination, { current: 1, total: 0 })
  Object.assign(form, { content: '', request_id: crypto.randomUUID() })
  visible.value = true
  void load()
}
const confirm = async () => {
  if (sending.value || !canSubmit.value || !order.value || await FormRef.value?.validate()) return
  const currentOrder = order.value.id
  submitting.value = true
  try {
    const res = await addTicket({ ...form, order_id: currentOrder })
    showReceiptMessage({ ...res.data, message: res.data.state === 'confirmed' ? '反馈已提交' : res.data.message })
    if (currentOrder !== order.value?.id || res.data.state === 'rejected') return
    Object.assign(form, { content: '', request_id: crypto.randomUUID() })
    hasOpenTicket.value = true
    showForm.value = false
    selectedId.value = res.data.id
    emit('success')
  } finally {
    submitting.value = false
  }
}
watch(visible, (value) => {
  if (!value) version++
})
defineExpose({ open })
</script>

<style scoped>
.feedback-content { width: 100%; }
</style>
