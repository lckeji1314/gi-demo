<template>
  <GiPageLayout margin>
    <div class="config-page">
      <div class="config-toolbar">
        <h2 class="config-title">系统配置</h2>
        <a-button v-throttle-click type="primary" :loading="saving" @click="handleSave">
          <template #icon><IconSave /></template>
          保存配置
        </a-button>
      </div>

      <SystemConfigForm ref="formRef" class="config-form" />
    </div>
  </GiPageLayout>
</template>

<script setup lang="ts">
import { IconSave } from '@arco-design/web-vue/es/icon'
import { useTemplateRef } from 'vue'
import GiPageLayout from '@/components/GiPageLayout/GiPageLayout.vue'
import SystemConfigForm from '@/views/system/config/SystemConfigForm.vue'

defineOptions({ name: 'SystemConfig' })

const formRef = useTemplateRef<{ saveConfigs: () => Promise<void> }>('formRef')
const saving = ref(false)

const handleSave = async () => {
  if (saving.value) return
  saving.value = true
  try {
    await formRef.value?.saveConfigs()
  } catch {
    // 错误已在子组件内处理
  } finally {
    saving.value = false
  }
}
</script>

<style lang="scss" scoped>
.config-page {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
  background-color: var(--color-bg-1);
}

.config-toolbar {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  padding: 2px 4px 12px;

  .config-title {
    margin: 0;
    font-size: 16px;
    font-weight: 600;
    line-height: 32px;
    color: var(--color-text-1);
  }
}

.config-form {
  flex: 1;
  min-height: 0;
}

@media (width <= 768px) {
  .config-toolbar {
    align-items: stretch;

    :deep(.arco-btn) {
      min-width: 112px;
    }
  }
}
</style>
