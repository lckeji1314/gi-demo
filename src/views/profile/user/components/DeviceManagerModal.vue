<template>
  <a-modal
    :visible="visible"
    title="登录设备管理"
    :footer="false"
    :closable="!revokingId"
    :esc-to-close="!revokingId"
    :mask-closable="!revokingId"
    unmount-on-close
    :width="isMobile ? 'calc(100vw - 24px)' : '680px'"
    :modal-style="isMobile ? { maxWidth: '100vw' } : {}"
    :body-style="{ maxHeight: 'calc(100dvh - 120px)', overflow: 'hidden' }"
    @update:visible="emit('update:visible', $event)"
  >
    <div class="device-manager-toolbar">
      <div class="device-manager-summary">
        <strong>{{ summaryText }}</strong>
        <span>退出后该设备最多 15 分钟内失效，需重新登录</span>
      </div>
      <a-button
        status="danger"
        type="outline"
        :loading="revokingOthers"
        :disabled="otherCount === 0 || revokingId !== null"
        @click="confirmRevokeOthers"
      >
        <template #icon><IconPoweroff /></template>
        退出其它所有设备
      </a-button>
    </div>

    <a-spin :loading="loading" class="device-manager-body">
      <a-empty v-if="sessions.length === 0" description="暂无登录设备" class="device-manager-empty" />

      <div v-else class="device-session-list" role="list" aria-label="登录设备列表">
        <DeviceSessionItem
          v-for="item in sessions"
          :key="item.sid"
          :session="item"
          :revoking="revokingId === item.sid"
          :busy="revokingOthers || (revokingId !== null && revokingId !== item.sid)"
          @revoke="emit('revoke', $event)"
        />
      </div>
    </a-spin>
  </a-modal>
</template>

<script setup lang="ts">
import type { DeviceSession } from '@/apis/user'
import { Modal } from '@arco-design/web-vue'
import { IconPoweroff } from '@arco-design/web-vue/es/icon'
import { useMediaQuery } from '@vueuse/core'
import { computed } from 'vue'
import DeviceSessionItem from './DeviceSessionItem.vue'

interface Props {
  visible: boolean
  sessions: DeviceSession[]
  loading: boolean
  revokingId: string | null
  revokingOthers: boolean
}

const props = defineProps<Props>()

const emit = defineEmits<{
  (event: 'update:visible', value: boolean): void
  (event: 'revoke', session: DeviceSession): void
  (event: 'revoke-others'): void
}>()

const isMobile = useMediaQuery('(max-width: 768px)')

const otherCount = computed(() => props.sessions.filter((item) => !item.isCurrent).length)

const summaryText = computed(() => (otherCount.value ? `共 ${props.sessions.length} 台设备，其中 ${otherCount.value} 台可退出` : `共 ${props.sessions.length} 台设备`))

const confirmRevokeOthers = () => {
  Modal.confirm({
    title: '退出其它所有设备',
    content: `确定让另外 ${otherCount.value} 台设备退出登录吗？当前设备将保持登录。`,
    okText: '全部退出',
    cancelText: '取消',
    okButtonProps: { status: 'danger' },
    onOk: () => emit('revoke-others')
  })
}
</script>

<style lang="scss" scoped>
.device-manager-toolbar {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--color-border-2);
}

.device-manager-summary {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;

  strong {
    font-size: 15px;
    color: var(--color-text-1);
  }

  span {
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 12px;
    color: var(--color-text-3);
    white-space: nowrap;
  }
}

.device-manager-body {
  display: block;
  width: 100%;
}

.device-manager-empty {
  padding: 40px 0 24px;
}

.device-session-list {
  max-height: min(520px, calc(100dvh - 230px));
  overflow-y: auto;
  overscroll-behavior: contain;
}

@media (width <= 600px) {
  .device-manager-toolbar {
    flex-direction: column;
    align-items: stretch;
  }

  .device-manager-summary span {
    white-space: normal;
  }

  .device-session-list {
    max-height: min(520px, calc(100dvh - 270px));
  }
}
</style>
