<template>
  <a-modal
    :visible="visible"
    title="绑定微信通知"
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :footer="false"
    :mask-closable="false"
    @update:visible="emit('update:visible', $event)"
  >
    <div style="display: flex; flex-direction: column; gap: 16px; align-items: center;">
      <a-image :src="wxpushImg" width="200" height="200" show-loader />
      <a-alert type="info">上方二维码是 wxpusher 推送，但现在我们更推荐 <span style="font-weight: bold">showdoc</span> 推送。<br />请关注 showdoc 公众号，并将专属推送地址填入下方。</a-alert>
      <a-input v-model="localWxpush" placeholder="填写您的 showdoc 专属推送地址" style="width: 100%" />
      <a-space justify="end" style="width: 100%">
        <a-button v-throttle-click @click="emit('update:visible', false)">取消</a-button>
        <a-button v-throttle-click type="primary" status="success" :loading="loading" @click="handleSubmit">使用showdoc</a-button>
      </a-space>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

interface OrderItem {
  id: number
  wxpush?: string
}

const props = defineProps<{
  visible: boolean
  record: OrderItem | null
  wxpushImg: string
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const { isMobile } = useDevice()

const loading = ref(false)
const localWxpush = ref('')

watch(() => props.visible, (val) => {
  if (val && props.record) {
    const regex = /^https:\/\/push\.showdoc\.com\.cn\/server\/api\/push\/.+$/
    localWxpush.value = regex.test(props.record.wxpush || '') ? (props.record.wxpush || '') : ''
  }
})

async function handleSubmit() {
  if (!props.record) return
  loading.value = true
  try {
    const res: any = await http.post('/cop_order/useShowDoc', {
      form: { id: props.record.id, wxpush: localWxpush.value }
    })
    Message.success(res.message)
    emit('update:visible', false)
    emit('success')
  } finally {
    loading.value = false
  }
}
</script>
