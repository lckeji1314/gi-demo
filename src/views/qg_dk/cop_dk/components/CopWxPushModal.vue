<template>
  <a-modal
    :open="modelValue"
    title="绑定微信通知"
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :mask-closable="false"
    :footer="false"
    @update:open="$emit('update:modelValue', $event)"
  >
    <div style="display: flex; flex-direction: column; gap: 16px; align-items: center;">
      <a-image v-if="wxpushImg" :src="wxpushImg" width="200" height="200" show-loader />
      <a-alert type="info">
        上方二维码是 wxpusher 推送，但现在我们更推荐
        <span style="font-weight: bold">showdoc</span>
        推送。
        <br />
        请关注 showdoc 公众号，并将专属推送地址填入下方。
      </a-alert>
      <a-input
        :model-value="wxpushUrl"
        placeholder="填写您的 showdoc 专属推送地址"
        style="width: 100%"
        @update:model-value="$emit('update:wxpushUrl', $event)"
      />
      <a-space justify="end" style="width: 100%">
        <a-button @click="handleClose">取消</a-button>
        <a-button type="primary" status="success" :loading="submitLoading" @click="handleSubmit">
          使用showdoc
        </a-button>
      </a-space>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { ref } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

defineOptions({ name: 'CopWxPushModal' })

const props = withDefaults(defineProps<Props>(), {
  wxpushImg: ''
})

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'update:wxpushUrl': [val: string]
  'success': []
}>()

interface Props {
  modelValue: boolean
  /** wxpusher 二维码图片 URL */
  wxpushImg: string
  /** showdoc 推送地址 */
  wxpushUrl: string
  /** 订单 ID */
  recordId: number
}

const { isMobile } = useDevice()

const submitLoading = ref(false)

async function handleSubmit() {
  submitLoading.value = true
  try {
    const res: any = await http.post('/cop_order/useShowDoc', {
      form: { id: props.recordId, wxpush: props.wxpushUrl }
    })
    Message.success(res.message || '操作成功')
    emit('update:modelValue', false)
    emit('success')
  } catch { /* empty */ } finally {
    submitLoading.value = false
  }
}

function handleClose() {
  emit('update:modelValue', false)
}
</script>
