<template>
  <a-modal :visible="visible" title="成绩/授权信息" :width="isMobile ? '100%' : '450px'" :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}" :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}" ok-text="点击复制" @ok="copy" @update:visible="emit('update:visible', $event)">
    <div style=" padding: 12px; line-height: 1.6;word-break: break-all; background: var(--color-fill-2); border-radius: 4px;">
      {{ msg }}
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { useDevice } from '@/hooks'

const props = defineProps<{ visible: boolean, msg: string }>()
const emit = defineEmits<{ (e: 'update:visible', val: boolean): void }>()

const { isMobile } = useDevice()

function copy() {
  navigator.clipboard.writeText(props.msg)
    .then(() => {
      Message.success('复制成功')
      emit('update:visible', false)
    })
    .catch(() => {
      Message.error('复制失败，请手动选取复制')
    })
}
</script>
