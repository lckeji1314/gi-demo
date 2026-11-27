<template>
  <div class="panel-content">
    <a-alert type="warning" show-icon style="margin-bottom: 24px;">
      对接前请配置 IP 白名单，多个 IP 使用英文逗号分隔。
    </a-alert>

    <div class="section-title">对接信息</div>
    <a-form-item label="接口地址" class="api-form-item">
      <a-input :model-value="baseUrl" readonly>
        <template #append>
          <a-button type="text" class="copy-btn" @click="emit('copy-url')">
            <IconCopy /> 复制
          </a-button>
        </template>
      </a-input>
    </a-form-item>
    <a-form-item label="IP白名单" class="api-form-item">
      <a-input
        :model-value="ipAddress"
        placeholder="例如：192.168.1.1,10.0.0.1，不再对接可清空"
        allow-clear
        @update:model-value="(val) => emit('update:ipAddress', val)"
      />
    </a-form-item>
    <a-form-item>
      <a-space wrap>
        <a-button type="primary" :class="{ 'submit-btn': isMobile }" @click="emit('save-whitelist')">
          保存IP白名单
        </a-button>
        <a-tag :color="ipAddress ? 'green' : 'red'" class="square-tag">
          {{ ipAddress ? '已生效' : '未配置' }}
        </a-tag>
      </a-space>
    </a-form-item>

    <div class="section-title" style="margin-top: 40px;">密钥管理</div>
    <a-descriptions
      :column="1"
      size="large"
      :label-style="{ width: isMobile ? '80px' : '100px', color: 'var(--color-text-3)' }"
    >
      <a-descriptions-item label="服务状态">
        <a-tag :color="keyStatus ? 'green' : 'red'" size="medium" class="square-tag">
          {{ keyStatus ? '已开通' : '未开通' }}
        </a-tag>
      </a-descriptions-item>
      <a-descriptions-item label="服务操作">
        <a-space wrap>
          <template v-if="keyStatus">
            <a-button type="primary" @click="emit('regenerate-key')">更换密钥</a-button>
            <a-button status="danger" type="outline" @click="emit('toggle-key', false)">关闭服务</a-button>
          </template>
          <template v-else>
            <a-button type="primary" @click="emit('toggle-key', true)">立即开启服务</a-button>
          </template>
        </a-space>
      </a-descriptions-item>
    </a-descriptions>
  </div>
</template>

<script setup lang="ts">
import { IconCopy } from '@arco-design/web-vue/es/icon'

interface Props {
  baseUrl: string
  ipAddress: string
  keyStatus: boolean
  isMobile: boolean
}

defineProps<Props>()

const emit = defineEmits<{
  'copy-url': []
  'update:ipAddress': [value: string]
  'save-whitelist': []
  'regenerate-key': []
  'toggle-key': [enable: boolean]
}>()
</script>

<style scoped>
.panel-content {
  padding: 24px;
}

.section-title {
  margin-bottom: 24px;
  font-size: 16px;
  font-weight: 600;
  color: var(--color-text-1);
}

.api-form-item {
  margin-bottom: 16px;
}

.copy-btn {
  display: flex;
  gap: 4px;
  align-items: center;
}

.submit-btn {
  width: 100%;
}

@media screen and (width <= 768px) {
  .panel-content {
    padding: 16px;
  }
}
</style>
