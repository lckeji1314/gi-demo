<template>
  <a-modal
    :visible="visible"
    title="绑定双重验证 (2FA)"
    :footer="false"
    unmount-on-close
    :width="isMobile ? '100%' : '460px'"
    :style="isMobile ? { maxWidth: '100vw', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    @update:visible="emit('update:visible', $event)"
  >
    <a-steps :current="step" size="small" style="margin-bottom: 24px;">
      <a-step description="打开验证器扫码">获取验证码</a-step>
      <a-step description="输入6位动态码">验证绑定</a-step>
    </a-steps>

    <template v-if="step === 1 && setupData">
      <a-alert type="info" show-icon style="margin-bottom: 16px;">请使用 Google Authenticator 或 Authy 扫描下方二维码</a-alert>
      <div style=" margin: 24px 0;text-align: center;">
        <img :src="`https://api.qrserver.com/v1/create-qr-code/?size=180x180&data=${encodeURIComponent(setupData.qrCodeUrl)}`" alt="两步验证二维码" width="196" height="196" style=" padding: 8px; background: white; border: 1px solid var(--color-border-2);border-radius: 8px;" />
      </div>
      <a-divider>或手动输入密钥</a-divider>
      <a-input-search :model-value="setupData.secret" readonly button-text="复制" search-button class="mono" @search="copySecret" />
      <div style=" margin-top: 24px;text-align: center;">
        <a-space size="large">
          <a-button :loading="loading" @click="fetchSetupData">刷新二维码</a-button>
          <a-button type="primary" @click="step = 2">我已完成扫描</a-button>
        </a-space>
        <div style=" margin-top: 12px; font-size: 12px;color: var(--color-text-3);">验证码将在 {{ Math.floor((setupData.expireTime || 600) / 60) }} 分钟后过期</div>
      </div>
    </template>

    <template v-if="step === 2 && setupData">
      <a-form :model="form" layout="vertical" size="large">
        <a-form-item label="动态验证码" required>
          <a-input v-model="form.code" placeholder="请输入6位验证码" :max-length="6" />
        </a-form-item>
        <a-form-item label="登录密码" required>
          <a-input-password v-model="form.password" placeholder="请输入当前密码确认身份" />
        </a-form-item>
        <a-form-item style="margin-bottom: 0;">
          <a-space style=" justify-content: flex-end;width: 100%;">
            <a-button @click="step = 1">返回</a-button>
            <a-button type="primary" :loading="loading" @click="handleVerify">确认绑定</a-button>
          </a-space>
        </a-form-item>
      </a-form>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { useMediaQuery } from '@vueuse/core'
import { reactive, ref, watch } from 'vue'
import { init2FA, verify2FA } from '../api'

const props = defineProps<{ visible: boolean }>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const isMobile = useMediaQuery('(max-width: 768px)')
const loading = ref(false)
const step = ref(1)
const setupData = ref<{ secret: string, qrCodeUrl: string, account: string, issuer: string, tempKey: string, expireTime: number } | null>(null)
const form = reactive({ code: '', password: '' })

watch(() => props.visible, async (val) => {
  if (val) {
    step.value = 1
    form.code = ''
    form.password = ''
    await fetchSetupData()
  }
})

async function fetchSetupData() {
  loading.value = true
  try {
    const res = await init2FA()
    setupData.value = res.data
  } finally {
    loading.value = false
  }
}

async function handleVerify() {
  if (!form.code) {
    Message.warning('请输入验证码')
    return
  }
  if (!form.password) {
    Message.warning('请输入当前密码')
    return
  }
  if (!setupData.value) {
    Message.error('2FA设置信息已过期，请重新获取')
    return
  }
  loading.value = true
  try {
    await verify2FA({ code: form.code, password: form.password, tempKey: setupData.value.tempKey })
    Message.success('2FA绑定成功')
    emit('update:visible', false)
    emit('success')
  } finally {
    loading.value = false
  }
}

function copySecret() {
  if (setupData.value?.secret) {
    navigator.clipboard.writeText(setupData.value.secret).then(() => {
      Message.success('密钥已复制到剪贴板')
    })
  }
}
</script>

<style scoped>
.mono { font-family: 'PingFang SC', monospace; letter-spacing: 0.5px; }
</style>
