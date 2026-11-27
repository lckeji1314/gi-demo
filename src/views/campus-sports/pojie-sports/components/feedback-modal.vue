<template>
  <a-modal v-model:visible="visible" modal-class="pojie-surface" :title="`订单 #${order?.id || ''} · 工单反馈`" width="calc(100% - 32px)" :modal-style="{ maxWidth: '720px' }"
    :fullscreen="isMobile" :footer="false" :mask-closable="false" :closable="!sending" :esc-to-close="!sending" unmount-on-close>
    <a-space direction="vertical" fill :size="20">
      <a-descriptions :column="{ xs: 1, sm: 2 }" size="small"><a-descriptions-item label="运动项目">{{ order?.project_name }}</a-descriptions-item><a-descriptions-item label="账号">{{ order?.user }}</a-descriptions-item></a-descriptions>
      <a-alert v-if="failed" type="warning">工单加载失败，请重试。<template #action><a-button @click="load">重试</a-button></template></a-alert>
      <a-spin :loading="loading" class="feedback-content">
        <a-space v-if="!failed" direction="vertical" fill :size="16">
          <a-space v-if="tickets.length" fill wrap>
            <a-select v-model="selectedId" aria-label="选择工单" :disabled="sending" class="ticket-select" @change="showNew = false">
              <a-option v-for="ticket in tickets" :key="ticket.id" :value="ticket.id">#{{ ticket.id }} · {{ ticketStatus(ticket.status) }} · {{ formatTime(ticket.created_at) }}</a-option>
            </a-select>
            <a-button v-if="canCreate" :disabled="sending || hasPending" @click="showNew = true">新建反馈</a-button>
            <a-button :loading="threadLoading" :disabled="sending" @click="loadThread">刷新</a-button>
          </a-space>
          <template v-if="selectedId && !showNew">
            <a-alert v-if="threadFailed || detail?.sync_failed" type="warning">最新反馈暂未同步，请刷新重试。</a-alert>
            <a-alert v-if="hasPending" type="warning">反馈已受理，结果待核对。请刷新工单确认后再发送新的内容。</a-alert>
            <a-alert v-else-if="detail && !detail.can_reply" type="info">{{ canCreate ? '该工单已结束，如需处理其他问题可新建反馈。' : '当前工单暂不支持继续回复，可查看回复记录或联系管理员处理。' }}</a-alert>
            <a-spin :loading="threadLoading" class="feedback-content">
              <div v-if="detail" ref="ChatRef" class="ticket-thread" role="log" aria-label="工单对话" aria-live="polite" aria-relevant="additions" tabindex="0" @scroll="onChatScroll">
                <div v-for="message in messages" :key="message.id" class="message-row" :class="{ 'is-mine': isMine(message) }">
                  <a-space direction="vertical" :size="4" class="message-body">
                    <a-space wrap :size="8">
                      <a-typography-text bold>{{ getSender(message) }}</a-typography-text>
                      <a-typography-text type="secondary">{{ formatTime(message.created_at) }}</a-typography-text>
                    </a-space>
                    <a-card :bordered="false" size="small" class="message-bubble"><span class="reply-text">{{ message.content }}</span></a-card>
                    <a-tag v-if="message.state === 'pending'" color="orange">发送结果待核对</a-tag>
                    <a-tag v-else-if="message.state === 'rejected'" color="red">发送未受理</a-tag>
                  </a-space>
                </div>
              </div>
            </a-spin>
          </template>
          <a-form v-if="showNew || !selectedId || detail?.can_reply" ref="FormRef" :model="form" layout="vertical" :disabled="sending || loading || threadLoading || hasPending">
            <a-form-item field="content" :label="showNew || !selectedId ? '问题描述' : '补充说明'" :rules="[{ required: true, validator: validateContent }]">
              <a-textarea v-model="form.content" :placeholder="showNew || !selectedId ? '请详细描述该订单遇到的问题' : '补充问题信息，方便客服核对'" :max-length="1000" show-word-limit :auto-size="{ minRows: 4, maxRows: 8 }" />
            </a-form-item>
            <a-space><a-button type="primary" :loading="sending" :disabled="loading || threadLoading || (!showNew && threadFailed) || hasPending" @click="submit">{{ showNew || !selectedId ? '提交反馈' : '发送补充' }}</a-button><a-button v-if="showNew && selectedId" :disabled="sending" @click="showNew = false">返回工单</a-button></a-space>
          </a-form>
        </a-space>
      </a-spin>
    </a-space>
  </a-modal>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { Order, Ticket, TicketDetail, TicketMessage } from '@/apis/campus-sports/pojie'
import { useResizeObserver } from '@vueuse/core'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { addTicket, getTicket, getTickets, replyTicket } from '@/apis/campus-sports/pojie'
import { useDevice } from '@/hooks'
import { formatTime, showReceipt } from '../options'

const emit = defineEmits<{
  (e: 'success'): void
}>()
const { isMobile } = useDevice()
const FormRef = ref<FormInstance>()
const ChatRef = ref<HTMLDivElement>()
const stayAtBottom = ref(true)
const visible = ref(false)
const order = ref<Order>()
const tickets = ref<Ticket[]>([])
const selectedId = ref(0)
const detail = ref<TicketDetail>()
const messages = computed<TicketMessage[]>(() => detail.value
  ? [{ id: `question-${detail.value.ticket.id}`, content: detail.value.ticket.content, created_at: detail.value.ticket.created_at, state: detail.value.ticket.state }, ...detail.value.messages]
  : [])
const isMine = (message: TicketMessage) => !message.is_admin && !message.is_source
const getSender = (message: TicketMessage) => message.is_source ? '平台回复' : message.is_admin ? '管理员' : '我'
const showNew = ref(false)
const loading = ref(false)
const failed = ref(false)
const threadLoading = ref(false)
const threadFailed = ref(false)
const sending = ref(false)
const receiptPending = ref(false)
const hasPending = computed(() => receiptPending.value || tickets.value.some((ticket) => ticket.state === 'pending') || detail.value?.messages.some((message) => message.state === 'pending'))
const canCreate = computed(() => !tickets.value.some((ticket) => ticket.state !== 'rejected' && String(ticket.status) !== '2'))
const form = reactive({ content: '', request_id: '' })
let version = 0
let threadVersion = 0
const ticketStatus = (status: number | string) => typeof status === 'number' ? ({ 0: '待回复', 1: '已回复', 2: '已结束' }[status] || '待回复') : status || '待回复'
const validateContent = (value: string, callback: (error?: string) => void) => callback(value.trim() ? undefined : '请填写问题内容')
const scrollToBottom = async () => {
  stayAtBottom.value = true
  await nextTick()
  if (ChatRef.value) ChatRef.value.scrollTop = ChatRef.value.scrollHeight
}
const onChatScroll = () => {
  const chat = ChatRef.value
  if (chat) stayAtBottom.value = chat.scrollHeight - chat.scrollTop - chat.clientHeight < 48
}
useResizeObserver(ChatRef, () => {
  if (stayAtBottom.value) void scrollToBottom()
})
const loadThread = async () => {
  if (!selectedId.value || !order.value)
    return
  const current = ++threadVersion
  const currentOrder = order.value.id
  threadLoading.value = true
  threadFailed.value = false
  try {
    const res = await getTicket(selectedId.value, currentOrder)
    if (current !== threadVersion || !visible.value || currentOrder !== order.value?.id)
      return
    detail.value = res.data
    const index = tickets.value.findIndex((ticket) => ticket.id === res.data.ticket.id)
    if (index >= 0) tickets.value[index] = res.data.ticket
    if (!res.data.sync_failed && res.data.ticket.state !== 'pending' && !res.data.messages.some((message) => message.state === 'pending')) {
      if (receiptPending.value) Object.assign(form, { content: '', request_id: crypto.randomUUID() })
      receiptPending.value = false
    }
    if (stayAtBottom.value) await scrollToBottom()
  } catch {
    if (current === threadVersion)
      threadFailed.value = true
  } finally {
    if (current === threadVersion)
      threadLoading.value = false
  }
}
const load = async () => {
  if (!order.value)
    return
  const current = version
  loading.value = true
  failed.value = false
  try {
    const res = await getTickets(order.value.id)
    if (current !== version || !visible.value)
      return
    tickets.value = res.data.records
    if (!tickets.value.some((item) => item.id === selectedId.value))
      selectedId.value = tickets.value[0]?.id || 0
    if (selectedId.value)
      await loadThread()
  } catch {
    if (current === version)
      failed.value = true
  } finally {
    if (current === version)
      loading.value = false
  }
}
const submit = async () => {
  if (!order.value || sending.value || hasPending.value || await FormRef.value?.validate())
    return
  sending.value = true
  try {
    const isNew = showNew.value || !selectedId.value
    const res = isNew
      ? await addTicket({ order_id: order.value.id, content: form.content.trim(), request_id: form.request_id })
      : await replyTicket({ id: selectedId.value, content: form.content.trim(), request_id: form.request_id })
    showReceipt(res.data)
    if (res.data.state === 'rejected')
      return
    if (res.data.state === 'pending') {
      receiptPending.value = true
      if (isNew && res.data.id)
        selectedId.value = res.data.id
      showNew.value = false
      await load()
      await scrollToBottom()
      emit('success')
      return
    }
    Object.assign(form, { content: '', request_id: crypto.randomUUID() })
    showNew.value = false
    if (isNew && res.data.id)
      selectedId.value = res.data.id
    await load()
    await scrollToBottom()
    emit('success')
  } finally {
    sending.value = false
  }
}
const open = (item: Order) => {
  version++
  threadVersion++
  order.value = item
  tickets.value = []
  selectedId.value = 0
  detail.value = undefined
  stayAtBottom.value = true
  showNew.value = false
  threadFailed.value = false
  threadLoading.value = false
  receiptPending.value = false
  Object.assign(form, { content: '', request_id: crypto.randomUUID() })
  visible.value = true
  void load()
}
watch(selectedId, () => {
  detail.value = undefined
  stayAtBottom.value = true
  void loadThread()
})
watch(showNew, (value) => {
  if (!value) void scrollToBottom()
  if (!receiptPending.value) {
    form.content = ''
    form.request_id = crypto.randomUUID()
  }
  FormRef.value?.clearValidate()
})
watch(() => form.content, () => {
  if (!sending.value && !hasPending.value)
    form.request_id = crypto.randomUUID()
})
watch(visible, (value) => {
  if (!value) {
    version++
    threadVersion++
  }
})
defineExpose({ open })
</script>

<style scoped>
.feedback-content { width: 100%; }
.ticket-select { min-width: 240px; max-width: 100%; }
.ticket-thread { display: flex; flex-direction: column; gap: 16px; max-height: min(360px, 40dvh); padding: 12px; overflow-y: auto; background: var(--color-fill-1); border-radius: var(--border-radius-medium); }
.message-row { display: flex; }
.is-mine { justify-content: flex-end; }
.message-body { min-width: 0; max-width: 90%; }
.message-bubble { background: var(--color-bg-2); }
.is-mine .message-bubble { background: var(--color-primary-light-1); }
.reply-text { overflow-wrap: anywhere; white-space: pre-wrap; }

@media (width <= 575px) {
  :deep(.arco-btn) { min-height: 44px; }
}
</style>
