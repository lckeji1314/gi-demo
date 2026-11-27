<template>
  <a-spin :loading="loading" class="ticket-content">
    <a-space direction="vertical" fill :size="20">
      <a-alert v-if="failed" key="load-error" type="warning">回复获取失败，请刷新重试。<template #action><a-button @click="load">重试</a-button></template></a-alert>
      <a-alert v-else-if="syncFailed" key="sync-error" type="warning">上游回复同步失败，当前显示已保存记录。<template #action><a-button @click="load">重试</a-button></template></a-alert>
      <template v-if="ticket">
        <a-row key="header" justify="space-between" align="center" :gutter="[8, 8]">
          <a-col flex="auto"><a-typography-text bold>工单 #{{ ticket.id }}</a-typography-text></a-col>
          <a-col flex="none"><a-tag :color="statusColors[ticket.status]">{{ statusLabels[ticket.status] }}</a-tag></a-col>
        </a-row>
        <div key="messages" ref="ChatRef" class="ticket-messages" role="log" aria-label="工单对话" aria-relevant="additions" tabindex="0" @scroll="onChatScroll">
          <div v-for="message in messages" :key="message.id" class="message-row" :class="{ 'is-mine': isMine(message) }">
            <a-space direction="vertical" :size="4" class="message-body">
              <a-space wrap :size="8">
                <a-typography-text bold>{{ getSender(message) }}</a-typography-text>
                <a-typography-text type="secondary">{{ formatTime(message.created_at) }}</a-typography-text>
              </a-space>
              <a-card :bordered="false" size="small" class="message-bubble"><span class="reply-text">{{ message.content }}</span></a-card>
              <a-tag v-if="message.state === 'pending'" color="orange">发送结果待核对</a-tag>
              <a-tag v-else-if="message.state === 'rejected'" color="red">{{ message.message || '发送未受理' }}</a-tag>
            </a-space>
          </div>
        </div>
        <a-alert v-if="ticket.status === 3" key="closed" type="normal">工单已关闭。</a-alert>
        <a-form v-else key="reply-form" ref="FormRef" :model="form" :disabled="sending" layout="vertical">
          <a-form-item label="回复内容" field="content" :rules="[{ required: true, validator: validateContent }]">
            <a-textarea v-model="form.content" :max-length="500" show-word-limit :auto-size="{ minRows: 3, maxRows: 6 }" placeholder="继续补充问题，或回复客服" @keydown="onReplyKeydown" />
          </a-form-item>
        </a-form>
        <a-space key="actions" wrap>
          <a-button v-if="ticket.status !== 3" type="primary" :loading="sending" :disabled="failed || loading" @click="sendReply">发送回复</a-button>
          <a-button :loading="loading" :disabled="sending" @click="load">刷新回复</a-button>
        </a-space>
      </template>
    </a-space>
  </a-spin>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { Reply, Ticket } from '@/apis/campus-sports/xingtu'
import { useResizeObserver } from '@vueuse/core'
import { nextTick, onMounted, reactive, ref, watch } from 'vue'
import { getTicket, replyTicket } from '@/apis/campus-sports/xingtu'
import { formatTime, showReceiptMessage } from '@/views/campus-sports/xingtu-sports/options'

const props = defineProps<{ ticketId: number, orderId: number }>()
const emit = defineEmits<{ (e: 'updated'): void, (e: 'loaded', ticket: Ticket): void, (e: 'busy-change', value: boolean): void }>()
const FormRef = ref<FormInstance>()
const ChatRef = ref<HTMLDivElement>()
const loading = ref(false)
const sending = ref(false)
const failed = ref(false)
const syncFailed = ref(false)
const ticket = ref<Ticket>()
const messages = ref<Reply[]>([])
const form = reactive({ content: '', request_id: crypto.randomUUID() })
const submittedContent = ref('')
const stayAtBottom = ref(true)
const statusLabels: Record<number, string> = { 0: '待核对', 1: '待处理', 2: '处理中', 3: '已关闭' }
const statusColors: Record<number, string> = { 0: 'orange', 1: 'orange', 2: 'arcoblue', 3: 'gray' }
const isMine = (message: Reply) => !message.is_source && !message.is_admin
const getSender = (message: Reply) => message.is_source ? '平台回复' : message.is_admin ? '管理员' : '我'
const validateContent = (value: string, callback: (error?: string) => void) => callback(value.trim() ? undefined : '请输入回复内容')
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
const load = async () => {
  const chat = ChatRef.value
  const atBottom = !chat || chat.scrollHeight - chat.scrollTop - chat.clientHeight < 48
  loading.value = true
  failed.value = false
  try {
    const res = await getTicket({ id: props.ticketId, order_id: props.orderId })
    if (res.data.ticket.order_id !== props.orderId || res.data.ticket.id !== props.ticketId) throw new Error('工单与订单不匹配')
    ticket.value = res.data.ticket
    messages.value = res.data.messages
    syncFailed.value = res.data.sync_failed
    emit('loaded', res.data.ticket)
    if (atBottom) await scrollToBottom()
  } catch {
    ticket.value = undefined
    messages.value = []
    failed.value = true
  } finally {
    loading.value = false
  }
}
const sendReply = async () => {
  if (sending.value || loading.value || failed.value || ticket.value?.status === 3 || await FormRef.value?.validate()) return
  sending.value = true
  try {
    const content = form.content.trim()
    if (submittedContent.value && submittedContent.value !== content) form.request_id = crypto.randomUUID()
    submittedContent.value = content
    const res = await replyTicket({ id: props.ticketId, content, request_id: form.request_id })
    showReceiptMessage(res.data)
    if (res.data.state !== 'rejected') {
      Object.assign(form, { content: '', request_id: crypto.randomUUID() })
      submittedContent.value = ''
    }
    await load()
    await scrollToBottom()
    emit('updated')
  } finally {
    sending.value = false
  }
}
const onReplyKeydown = (event: KeyboardEvent) => {
  if (event.key !== 'Enter' || event.shiftKey || event.isComposing) return
  event.preventDefault()
  return sendReply()
}
onMounted(load)
watch(sending, (value) => emit('busy-change', value), { flush: 'sync' })
</script>

<style scoped>
.ticket-content { width: 100%; }
.ticket-messages { display: flex; flex-direction: column; gap: 16px; max-height: min(360px, 40dvh); padding: 12px; overflow-y: auto; background: var(--color-fill-1); border-radius: var(--border-radius-medium); }
.message-row { display: flex; }
.is-mine { justify-content: flex-end; }
.message-body { min-width: 0; max-width: 90%; }
.message-bubble { background: var(--color-bg-2); }
.is-mine .message-bubble { background: var(--color-primary-light-1); }
.reply-text { overflow-wrap: anywhere; white-space: pre-wrap; }
</style>
