<template>
  <a-modal
    :visible="visible"
    :title="title"
    :footer="false"
    :mask-closable="false"
    unmount-on-close
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100vw', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    @update:visible="emit('update:visible', $event)"
  >
    <a-alert type="info" show-icon style="margin-bottom: 24px;">为保障账户安全，请输入验证码完成身份验证</a-alert>
    <a-form :model="form" layout="vertical" size="large">
      <a-form-item label="动态验证码" required>
        <a-input v-model="form.code" placeholder="请输入6位验证码" :max-length="6" @press-enter="handleConfirm">
          <template #prefix><IconSafe /></template>
        </a-input>
      </a-form-item>
      <a-form-item style="margin-bottom: 0;">
        <a-space style=" justify-content: flex-end;width: 100%;">
          <a-button @click="handleClose">取消</a-button>
          <a-button type="primary" :loading="loading" @click="handleConfirm">确认验证</a-button>
        </a-space>
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { IconSafe } from '@arco-design/web-vue/es/icon'
import { useMediaQuery } from '@vueuse/core'
import { reactive, ref } from 'vue'
import { verify2FACode, verifyAndUpdate } from '../api'

interface VerifySuccessPayload {
  dockUid?: string
  dockKey?: string
  keyStatus?: boolean
}

const props = defineProps<{
  visible: boolean
  title: string
  action: string
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success', data?: VerifySuccessPayload): void
}>()

const isMobile = useMediaQuery('(max-width: 768px)')
const loading = ref(false)
const form = reactive({ code: '' })

function handleClose() {
  emit('update:visible', false)
  form.code = ''
  loading.value = false
}

async function handleConfirm() {
  if (!form.code || form.code.length !== 6) {
    Message.warning('请输入6位验证码')
    return
  }
  if (!props.action) {
    Message.error('验证状态异常，请重试')
    return
  }

  loading.value = true
  try {
    const pendingTypes = ['changePassword', 'changeUsername', 'changeApiKey', 'regenerateKey', 'changeIp']
    let successData: VerifySuccessPayload | undefined
    if (pendingTypes.includes(props.action)) {
      const res = await verifyAndUpdate({ code: form.code, action: props.action })
      if (!res.success) return
      successData = res.data as VerifySuccessPayload | undefined
    } else {
      const res = await verify2FACode({ code: form.code })
      if (!res.success) return
    }
    emit('update:visible', false)
    form.code = ''
    emit('success', successData)
  } finally {
    loading.value = false
  }
}
</script>
