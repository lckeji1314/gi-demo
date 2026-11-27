<template>
  <a-modal
    :visible="visible"
    title="禁用双重验证 (2FA)"
    :footer="false"
    unmount-on-close
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100vw', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    @update:visible="emit('update:visible', $event)"
  >
    <a-alert type="warning" show-icon style="margin-bottom: 24px;">禁用2FA后，您的账户将失去双重保护，请谨慎操作</a-alert>
    <a-form :model="form" layout="vertical" size="large">
      <a-form-item label="动态验证码" required>
        <a-input v-model="form.code" placeholder="请输入当前验证码" :max-length="6" />
      </a-form-item>
      <a-form-item label="登录密码" required>
        <a-input-password v-model="form.password" placeholder="请输入当前密码确认身份" />
      </a-form-item>
      <a-form-item style="margin-bottom: 0;">
        <a-space style=" justify-content: flex-end;width: 100%;">
          <a-button @click="emit('update:visible', false)">取消</a-button>
          <a-button type="primary" status="danger" :loading="loading" @click="handleDisable">确认禁用</a-button>
        </a-space>
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { useMediaQuery } from '@vueuse/core'
import { reactive, ref } from 'vue'
import { disable2FA } from '../api'

defineProps<{ visible: boolean }>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const isMobile = useMediaQuery('(max-width: 768px)')
const loading = ref(false)
const form = reactive({ code: '', password: '' })

async function handleDisable() {
  if (!form.code) {
    Message.warning('请输入验证码')
    return
  }
  if (!form.password) {
    Message.warning('请输入当前密码')
    return
  }

  loading.value = true
  try {
    await disable2FA({ code: form.code, password: form.password })
    Message.success('2FA已禁用')
    form.code = ''
    form.password = ''
    emit('update:visible', false)
    emit('success')
  } finally {
    loading.value = false
  }
}
</script>
