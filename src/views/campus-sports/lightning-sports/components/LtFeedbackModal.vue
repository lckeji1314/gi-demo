<template>
  <a-modal
    :visible="visible"
    title="工单反馈"
    :width="isMobile ? '100%' : '500px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    @update:visible="emit('update:visible', $event)"
  >
    <a-form :model="form" layout="vertical">
      <a-form-item label="反馈类型">
        <a-input v-model="form.title" disabled />
      </a-form-item>
      <a-form-item label="反馈内容" required>
        <a-textarea v-model="form.content" :rows="4" placeholder="请详细描述您遇到的问题" />
      </a-form-item>
    </a-form>
    <template #footer>
      <a-button v-throttle-click @click="emit('update:visible', false)">取消</a-button>
      <a-button v-throttle-click type="primary" :loading="loading" @click="submit">提交反馈</a-button>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { reactive, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

const props = defineProps<{
  visible: boolean
  orderId: number | string
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const { isMobile } = useDevice()

const loading = ref(false)
const form = reactive({ title: '闪电订单问题', content: '' })

watch(() => props.visible, (val) => {
  if (val) form.content = ''
})

async function submit() {
  if (!form.content.trim()) {
    return Message.warning('请输入反馈内容')
  }
  loading.value = true
  try {
    const res: any = await http.post('/lightning_order/add_ticket', {
      order_id: Number(props.orderId),
      title: form.title || '订单问题',
      content: form.content
    })
    Message.success(res.message || '操作成功')
    emit('update:visible', false)
    emit('success')
  } catch { /* 拦截器处理 */ } finally {
    loading.value = false
  }
}
</script>
