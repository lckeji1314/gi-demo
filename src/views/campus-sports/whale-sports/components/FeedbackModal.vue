<template>
  <a-modal
    :visible="visible"
    title="工单反馈"
    :width="isMobileModal ? '100%' : '500px'"
    :style="isMobileModal ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobileModal ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    @update:visible="(val) => emit('update:visible', val)"
  >
    <a-form :model="feedbackFormData" layout="vertical">
      <a-form-item label="问题类型">
        <a-input :model-value="type" disabled />
      </a-form-item>
      <a-form-item label="问题描述">
        <a-textarea v-model="feedbackFormData.content" :rows="4" placeholder="请详细描述您遇到的问题" />
      </a-form-item>
    </a-form>
    <template #footer>
      <a-button v-throttle-click @click="handleClose">取消</a-button>
      <a-button v-throttle-click type="primary" @click="submitFeedback">提交反馈</a-button>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { reactive, watch } from 'vue'
import http from '@/utils/http'

interface Props {
  visible: boolean
  isMobileModal: boolean
  orderId: string
  type: string
}

defineOptions({ name: 'FeedbackModal' })
const props = defineProps<Props>()
const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const feedbackFormData = reactive({
  content: ''
})

watch(() => props.type, (_val) => {
  feedbackFormData.content = ''
})

const handleClose = () => {
  emit('update:visible', false)
}

const submitFeedback = async () => {
  if (!feedbackFormData.content.trim()) {
    return Message.warning('请输入问题描述')
  }
  try {
    const res: any = await http.post('/whale/order/add_ticket', {
      order_id: props.orderId,
      title: props.type || '订单问题',
      content: feedbackFormData.content
    })
    Message.success(res.message || '反馈提交成功')
    feedbackFormData.content = ''
    emit('update:visible', false)
    emit('success')
  } catch {
    // 响应拦截器已统一处理错误消息
  }
}
</script>
