<template>
  <a-modal
    :visible="visible"
    title="修改账号"
    :footer="false"
    unmount-on-close
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100vw', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    @update:visible="emit('update:visible', $event)"
  >
    <a-form :model="usernameForm" :rules="usernameRules" layout="vertical" size="large">
      <a-form-item label="当前账号">
        <a-input :model-value="currentUsername" readonly disabled />
      </a-form-item>
      <a-form-item label="新账号" field="newUsername">
        <a-input v-model="usernameForm.newUsername" placeholder="请输入新账号" allow-clear />
      </a-form-item>
      <a-form-item label="登录密码" field="password">
        <a-input-password v-model="usernameForm.password" placeholder="请输入当前密码确认身份" />
      </a-form-item>
      <a-form-item style="margin-bottom: 0;">
        <a-space fill style=" justify-content: flex-end;width: 100%;">
          <a-button @click="emit('update:visible', false)">取消</a-button>
          <a-button type="primary" :loading="changingUsername" @click="changeUsername">确认修改</a-button>
        </a-space>
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { useMediaQuery } from '@vueuse/core'
import { reactive, ref } from 'vue'
import { updateUsername } from '../api'

const props = defineProps<{
  visible: boolean
  currentUsername: string
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
  (e: 'require-2fa'): void
}>()

const isMobile = useMediaQuery('(max-width: 768px)')
const changingUsername = ref(false)
const usernameForm = reactive({ newUsername: '', password: '' })
const usernameRules = {
  newUsername: [
    { required: true, message: '请输入新账号' },
    { min: 3, max: 20, message: '账号长度3-20位' }
  ],
  password: [{ required: true, message: '请输入当前密码' }]
}

const changeUsername = async () => {
  if (!usernameForm.newUsername) {
    Message.warning('请输入新账号')
    return
  }
  if (!usernameForm.password) {
    Message.warning('请输入当前密码')
    return
  }
  if (usernameForm.newUsername === props.currentUsername) {
    Message.warning('新账号不能与当前账号相同')
    return
  }

  changingUsername.value = true
  try {
    const res = await updateUsername({ newUsername: usernameForm.newUsername, password: usernameForm.password })
    if (!res.success) return
    if ((res.data as any)?.requireVerify2FA) {
      emit('update:visible', false)
      usernameForm.newUsername = ''
      usernameForm.password = ''
      emit('require-2fa')
    } else {
      emit('update:visible', false)
      emit('success')
    }
  } finally {
    changingUsername.value = false
  }
}
</script>
