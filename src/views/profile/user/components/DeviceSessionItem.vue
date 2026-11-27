<template>
  <div class="device-session-row" role="listitem">
    <div class="device-session-icon" aria-hidden="true">
      <IconMobile v-if="deviceType === 'mobile'" />
      <IconComputer v-else-if="deviceType === 'tablet'" />
      <IconDesktop v-else />
    </div>

    <div class="device-session-content">
      <div class="device-session-heading">
        <span class="device-session-name">{{ deviceLabel }}</span>
        <a-tag v-if="session.isCurrent" size="small" color="green" class="square-tag">本机</a-tag>
      </div>
      <div class="device-session-meta">
        <span>{{ methodLabel }}</span>
        <span>IP：{{ session.ip || '未知' }}</span>
      </div>
      <div class="device-session-meta">
        <span>最近活跃：{{ formatTime(session.lastSeenAt) }}</span>
        <span>到期时间：{{ formatTime(session.expiresAt) }}</span>
      </div>
    </div>

    <div class="device-session-actions">
      <a-tooltip v-if="!session.isCurrent" :content="`退出「${deviceLabel}」`">
        <a-button
          type="text"
          status="danger"
          size="small"
          class="device-session-btn"
          :loading="revoking"
          :disabled="busy"
          :aria-label="`退出 ${deviceLabel}`"
          @click="confirmRevoke"
        >
          退出登录
        </a-button>
      </a-tooltip>
      <span v-else class="device-session-current-hint">当前设备</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { DeviceSession } from '@/apis/user'
import { Modal } from '@arco-design/web-vue'
import { IconComputer, IconDesktop, IconMobile } from '@arco-design/web-vue/es/icon'
import dayjs from 'dayjs'
import { UAParser } from 'ua-parser-js'
import { computed } from 'vue'

const props = defineProps<{
  session: DeviceSession
  revoking: boolean
  busy: boolean
}>()

const emit = defineEmits<{
  (event: 'revoke', session: DeviceSession): void
}>()

const ua = computed(() => UAParser(props.session.rawUA || ''))

// 设备类型来自 UA：mobile / tablet，其余（含 unknown）按桌面处理
const deviceType = computed(() => ua.value.device.type || '')

const browserLabel = computed(() => {
  const { name, version } = ua.value.browser
  if (!name) return ''
  return version ? `${name} ${version.split('.')[0]}` : name
})

const osLabel = computed(() => {
  const { name, version } = ua.value.os
  if (!name) return ''
  return version ? `${name} ${version}` : name
})

// 解析不出任何信息时退回原始 UA 的截断展示，避免只剩一个「未知设备」
const deviceLabel = computed(() => {
  const parts = [browserLabel.value, osLabel.value].filter(Boolean)
  if (parts.length) return parts.join(' · ')
  return props.session.rawUA ? props.session.rawUA.slice(0, 48) : '未知设备'
})

const methodMap: Record<string, string> = { password: '密码登录', passkey: '通行密钥' }
const methodLabel = computed(() => methodMap[props.session.method] || '密码登录')

const formatTime = (value?: string | null, emptyText = '--') => {
  if (!value) return emptyText
  const parsed = dayjs(value)
  return parsed.isValid() ? parsed.format('YYYY-MM-DD HH:mm:ss') : emptyText
}

const confirmRevoke = () => {
  Modal.confirm({
    title: '退出该设备',
    content: `确定让「${deviceLabel.value}」退出登录吗？该设备最多 15 分钟后将需要重新登录。`,
    okText: '确认退出',
    cancelText: '取消',
    okButtonProps: { status: 'danger' },
    onOk: () => emit('revoke', props.session)
  })
}
</script>

<style lang="scss" scoped>
.device-session-row {
  display: grid;
  grid-template-columns: 40px minmax(0, 1fr) auto;
  gap: 12px;
  align-items: center;
  min-height: 76px;
  padding: 14px 0;
  border-bottom: 1px solid var(--color-border-2);
}

.device-session-row:last-child {
  border-bottom: 0;
}

.device-session-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  font-size: 19px;
  color: rgb(var(--primary-6));
  background: rgb(var(--primary-6) / 9%);
  border-radius: 8px;
}

.device-session-content {
  min-width: 0;
}

.device-session-heading {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  margin-bottom: 6px;
}

.device-session-name {
  min-width: 0;
  font-size: 14px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--color-text-1);
  overflow-wrap: anywhere;
}

.device-session-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 3px 16px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--color-text-3);
}

.device-session-actions {
  display: flex;
  align-items: center;
}

.device-session-btn {
  min-width: 44px;
  height: 44px;
}

.device-session-current-hint {
  font-size: 12px;
  color: var(--color-text-3);
}

@media (width <= 600px) {
  .device-session-row {
    grid-template-columns: 40px minmax(0, 1fr);
    gap: 10px;
  }

  .device-session-actions {
    grid-column: 2;
    justify-content: flex-end;
  }

  .device-session-meta {
    flex-direction: column;
    gap: 2px;
  }
}
</style>
