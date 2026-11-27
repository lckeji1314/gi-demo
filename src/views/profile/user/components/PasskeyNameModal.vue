<template>
  <a-modal
    :visible="visible"
    :title="mode === 'register' ? '绑定通行密钥' : '修改设备名称'"
    :footer="false"
    :closable="!loading"
    :esc-to-close="!loading"
    :mask-closable="!loading"
    unmount-on-close
    :width="isMobile ? 'calc(100vw - 24px)' : '440px'"
    :modal-style="isMobile ? { maxWidth: '100vw' } : {}"
    @update:visible="emit('update:visible', $event)"
  >
    <a-form :model="nameForm" layout="vertical">
      <a-form-item
        field="deviceName"
        label="设备名称"
        required
        :validate-status="nameError ? 'error' : undefined"
        :help="nameError || undefined"
      >
        <a-input
          ref="nameInputRef"
          v-model="nameForm.deviceName"
          placeholder="请输入设备名称"
          :max-length="100"
          :disabled="loading"
          aria-required="true"
          :aria-invalid="!!nameError"
          show-word-limit
          allow-clear
          @blur="validateName"
          @input="nameError = ''"
          @press-enter="submitName"
        />
      </a-form-item>

      <div class="passkey-name-actions">
        <a-button size="large" :disabled="loading" @click="emit('update:visible', false)">取消</a-button>
        <a-button type="primary" size="large" :loading="loading" @click="submitName">
          {{ mode === 'register' ? '确定并绑定' : '保存名称' }}
        </a-button>
      </div>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { useMediaQuery } from '@vueuse/core'
import { nextTick, reactive, ref, watch } from 'vue'

const props = defineProps<{
  visible: boolean
  mode: 'register' | 'rename'
  initialName: string
  loading: boolean
}>()

const emit = defineEmits<{
  (event: 'update:visible', value: boolean): void
  (event: 'confirm', name: string): void
}>()

const isMobile = useMediaQuery('(max-width: 768px)')
const nameInputRef = ref<{ focus?: () => void } | null>(null)
const nameForm = reactive({ deviceName: '' })
const nameError = ref('')

const validateName = () => {
  const value = nameForm.deviceName.trim()
  if (!value) {
    nameError.value = '请输入设备名称'
    return false
  }
  if ([...value].length > 100) {
    nameError.value = '设备名称不能超过 100 个字符'
    return false
  }
  nameError.value = ''
  return true
}

const submitName = () => {
  if (props.loading || !validateName()) return
  emit('confirm', nameForm.deviceName.trim())
}

watch(
  () => props.visible,
  (visible) => {
    if (!visible) return
    nameForm.deviceName = props.initialName
    nameError.value = ''
    void nextTick(() => nameInputRef.value?.focus?.())
  }
)
</script>

<style lang="scss" scoped>
.passkey-name-actions {
  display: flex;
  gap: 12px;
  justify-content: flex-end;
  padding-top: 8px;

  :deep(.arco-btn) {
    min-height: 44px;
  }
}

@media (width <= 480px) {
  .passkey-name-actions {
    :deep(.arco-btn) {
      flex: 1;
    }
  }
}
</style>
