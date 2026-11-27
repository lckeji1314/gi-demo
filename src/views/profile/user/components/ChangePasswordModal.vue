<template>
  <a-modal
    :visible="visible"
    title="修改密码"
    :footer="false"
    unmount-on-close
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100vw', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    @update:visible="emit('update:visible', $event)"
  >
    <a-form :model="passwordForm" :rules="passwordRules" layout="vertical" size="large">
      <a-form-item label="原密码" field="oldPassword">
        <a-input-password v-model="passwordForm.oldPassword" placeholder="请输入原密码" />
      </a-form-item>
      <a-form-item label="新密码" field="newPassword">
        <a-input-password v-model="passwordForm.newPassword" placeholder="请输入新密码" />
      </a-form-item>
      <a-form-item label="确认密码" field="confirmPassword">
        <a-input-password v-model="passwordForm.confirmPassword" placeholder="请再次输入新密码" />
      </a-form-item>
      <a-form-item style="margin-bottom: 0;">
        <a-space fill style=" justify-content: flex-end;width: 100%;">
          <a-button @click="emit('update:visible', false)">取消</a-button>
          <a-button type="primary" :loading="changingPassword" @click="changePassword">确认修改</a-button>
        </a-space>
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { useMediaQuery } from '@vueuse/core'
import { reactive, ref } from 'vue'
import { updatePassword } from '../api'

defineProps<{ visible: boolean }>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
  (e: 'require-2fa'): void
}>()

const isMobile = useMediaQuery('(max-width: 768px)')
const changingPassword = ref(false)
const passwordForm = reactive({ oldPassword: '', newPassword: '', confirmPassword: '' })

const passwordRules = {
  oldPassword: [{ required: true, message: '请输入原密码' }],
  newPassword: [
    { required: true, message: '请输入新密码' },
    {
      validator: (value: string, callback: (error?: string) => void) => {
        if (!value) {
          callback('请输入新密码')
          return
        }
        const errors: string[] = []
        if (value.length < 6) errors.push('不少于6位')
        if (!/[A-Z]/.test(value)) errors.push('大写')
        if (!/[a-z]/.test(value)) errors.push('小写')
        if (!/\d/.test(value)) errors.push('数字')
        if (!/[!@#$%^&*()_+\-=[\]{};':"\\|,.<>/?]/.test(value)) errors.push('特殊符号')
        if (errors.length > 0) {
          callback(`密码需包含：${errors.join('、')}`)
        } else {
          callback()
        }
      }
    }
  ],
  confirmPassword: [
    { required: true, message: '请确认新密码' },
    {
      validator: (value: string, callback: (error?: string) => void) => {
        if (value !== passwordForm.newPassword) {
          callback('两次密码输入不一致')
        } else {
          callback()
        }
      }
    }
  ]
}

const changePassword = async () => {
  if (passwordForm.newPassword !== passwordForm.confirmPassword) {
    Message.error('两次密码输入不一致')
    return
  }
  const pwd = passwordForm.newPassword
  const errors: string[] = []
  if (pwd.length < 6) errors.push('不少于6位')
  if (!/[A-Z]/.test(pwd)) errors.push('大写字母')
  if (!/[a-z]/.test(pwd)) errors.push('小写字母')
  if (!/\d/.test(pwd)) errors.push('数字')
  if (!/[!@#$%^&*()_+\-=[\]{};':"\\|,.<>/?]/.test(pwd)) errors.push('特殊符号')
  if (errors.length > 0) {
    Message.error(`新密码不符合要求，还缺少：${errors.join('、')}`)
    return
  }
  if (passwordForm.newPassword === passwordForm.oldPassword) {
    Message.error('新密码不能与原密码相同')
    return
  }

  changingPassword.value = true
  try {
    const res = await updatePassword({ oldPassword: passwordForm.oldPassword, newPassword: passwordForm.newPassword })
    if (!res.success) return
    if ((res.data as any)?.requireVerify2FA) {
      emit('update:visible', false)
      passwordForm.oldPassword = ''
      passwordForm.newPassword = ''
      passwordForm.confirmPassword = ''
      emit('require-2fa')
    } else {
      emit('update:visible', false)
      emit('success')
    }
  } finally {
    changingPassword.value = false
  }
}
</script>
