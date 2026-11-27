<template>
  <a-modal
    :visible="visible"
    title="对接信息"
    :footer="false"
    :mask-closable="false"
    unmount-on-close
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100vw', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    @update:visible="emit('update:visible', $event)"
  >
    <a-alert type="error" show-icon style="margin-bottom: 24px;">请立即复制并妥善保存对接信息，此信息仅显示一次，遗忘后请更换新密钥！</a-alert>
    <a-descriptions :column="1" size="large" bordered>
      <a-descriptions-item label="对接UID">
        <a-typography-text copyable class="mono">{{ dockUid || '暂无对接UID' }}</a-typography-text>
      </a-descriptions-item>
      <a-descriptions-item label="对接密钥">
        <a-typography-text copyable class="mono">{{ dockKey }}</a-typography-text>
      </a-descriptions-item>
    </a-descriptions>
    <div style=" margin-top: 24px;text-align: right;">
      <a-button type="primary" size="large" @click="emit('close')">我已保存</a-button>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { useMediaQuery } from '@vueuse/core'

defineProps<{
  visible: boolean
  dockUid: string
  dockKey: string
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'close'): void
}>()

const isMobile = useMediaQuery('(max-width: 768px)')
</script>

<style scoped>
.mono { font-family: 'PingFang SC', monospace; letter-spacing: 0.5px; }
</style>
