<template>
  <a-modal
    :visible="visible"
    title="通行密钥管理"
    :footer="false"
    :closable="!adding && revokingId === null"
    :esc-to-close="!adding && revokingId === null"
    :mask-closable="!adding && revokingId === null"
    unmount-on-close
    :width="isMobile ? 'calc(100vw - 24px)' : '620px'"
    :modal-style="isMobile ? { maxWidth: '100vw' } : {}"
    :body-style="{ maxHeight: 'calc(100dvh - 120px)', overflow: 'hidden' }"
    @update:visible="emit('update:visible', $event)"
  >
    <div class="passkey-manager-toolbar">
      <div class="passkey-manager-summary">
        <strong>{{ passkeys.length }} 个已绑定</strong>
        <span>添加时默认名称：{{ currentDeviceName }}</span>
      </div>
      <a-button type="primary" :loading="adding" :disabled="!supported || revokingId !== null" @click="emit('add')">
        <template #icon><IconPlus /></template>
        添加通行密钥
      </a-button>
    </div>

    <a-empty v-if="passkeys.length === 0" description="暂无已绑定的通行密钥" class="passkey-empty" />

    <div v-else class="passkey-device-list" role="list" aria-label="已绑定的通行密钥">
      <div v-for="item in passkeys" :key="item.id" class="passkey-device-row" role="listitem">
        <div class="passkey-device-icon" aria-hidden="true">
          <IconMobile v-if="isMobileDevice(item.deviceName)" />
          <IconDesktop v-else />
        </div>

        <div class="passkey-device-content">
          <div class="passkey-device-heading">
            <span class="passkey-device-name">{{ displayDeviceName(item.deviceName) }}</span>
            <a-tag v-if="item.backupEligible" size="small" color="arcoblue" class="square-tag">可同步</a-tag>
          </div>
          <div class="passkey-device-meta">
            <span>最近使用：{{ formatPasskeyTime(item.lastUsedAt, '尚未使用') }}</span>
            <span>绑定时间：{{ formatPasskeyTime(item.createdAt) }}</span>
          </div>
        </div>

        <div class="passkey-device-actions">
          <a-tooltip :content="`修改 ${displayDeviceName(item.deviceName)} 的名称`">
            <a-button
              type="text"
              shape="circle"
              class="passkey-action-btn"
              :disabled="adding || revokingId !== null"
              :aria-label="`修改 ${displayDeviceName(item.deviceName)} 的名称`"
              @click="emit('rename', item)"
            >
              <IconEdit />
            </a-button>
          </a-tooltip>
          <a-tooltip :content="`撤销 ${displayDeviceName(item.deviceName)}`">
            <a-button
              type="text"
              status="danger"
              shape="circle"
              class="passkey-action-btn"
              :loading="revokingId === item.id"
              :disabled="adding || (revokingId !== null && revokingId !== item.id)"
              :aria-label="`撤销 ${displayDeviceName(item.deviceName)}`"
              @click="confirmRevoke(item)"
            >
              <IconDelete />
            </a-button>
          </a-tooltip>
        </div>
      </div>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import type { PasskeyItem } from '@/apis/user'
import { Modal } from '@arco-design/web-vue'
import { IconDelete, IconDesktop, IconEdit, IconMobile, IconPlus } from '@arco-design/web-vue/es/icon'
import { useMediaQuery } from '@vueuse/core'
import dayjs from 'dayjs'

defineProps<{
  visible: boolean
  passkeys: PasskeyItem[]
  currentDeviceName: string
  supported: boolean
  adding: boolean
  revokingId: number | null
}>()

const emit = defineEmits<{
  (event: 'update:visible', value: boolean): void
  (event: 'add'): void
  (event: 'rename', item: PasskeyItem): void
  (event: 'revoke', item: PasskeyItem): void
}>()

const isMobile = useMediaQuery('(max-width: 768px)')

const displayDeviceName = (name?: string) => name?.trim() || '我的设备（Chrome浏览器）'

const isMobileDevice = (name?: string) => /手机|平板/.test(displayDeviceName(name))

const formatPasskeyTime = (value?: string | null, emptyText = '--') => {
  if (!value) return emptyText
  const parsed = dayjs(value)
  return parsed.isValid() ? parsed.format('YYYY-MM-DD HH:mm:ss') : emptyText
}

const confirmRevoke = (item: PasskeyItem) => {
  const name = displayDeviceName(item.deviceName)
  Modal.confirm({
    title: '撤销通行密钥',
    content: `确定撤销「${name}」吗？撤销后将不能再用它登录。`,
    okText: '确认撤销',
    cancelText: '取消',
    okButtonProps: { status: 'danger' },
    onOk: () => emit('revoke', item)
  })
}
</script>

<style lang="scss" scoped>
.passkey-manager-toolbar {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--color-border-2);
}

.passkey-manager-summary {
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

.passkey-empty {
  padding: 40px 0 24px;
}

.passkey-device-list {
  max-height: min(520px, calc(100dvh - 230px));
  overflow-y: auto;
  overscroll-behavior: contain;
}

.passkey-device-row {
  display: grid;
  grid-template-columns: 40px minmax(0, 1fr) auto;
  gap: 12px;
  align-items: center;
  min-height: 76px;
  padding: 14px 0;
  border-bottom: 1px solid var(--color-border-2);
}

.passkey-device-row:last-child {
  border-bottom: 0;
}

.passkey-device-icon {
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

.passkey-device-content {
  min-width: 0;
}

.passkey-device-heading {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  margin-bottom: 6px;
}

.passkey-device-name {
  min-width: 0;
  font-size: 14px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--color-text-1);
  overflow-wrap: anywhere;
}

.passkey-device-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 3px 16px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--color-text-3);
}

.passkey-device-actions {
  display: flex;
  gap: 4px;
  align-items: center;
}

.passkey-action-btn {
  width: 44px;
  height: 44px;
}

@media (width <= 600px) {
  .passkey-manager-toolbar {
    flex-direction: column;
    align-items: stretch;
  }

  .passkey-manager-summary span {
    white-space: normal;
  }

  .passkey-device-list {
    max-height: min(520px, calc(100dvh - 270px));
  }

  .passkey-device-row {
    grid-template-columns: 40px minmax(0, 1fr);
    gap: 10px;
  }

  .passkey-device-actions {
    grid-column: 2;
    justify-content: flex-end;
  }

  .passkey-device-meta {
    flex-direction: column;
    gap: 2px;
  }
}
</style>
