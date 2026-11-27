<template>
  <div class="register">
    <!-- centered card -->
    <div class="register-card-wrap">
      <div class="register-card" role="main" aria-label="注册框">
        <a-form ref="formRef" :size="isMobile() ? 'large' : 'medium'" :model="form" :rules="rules"
          :label-col-style="{ display: 'none' }" :wrapper-col-style="{ flex: 1 }">
          <h3 class="register-card__title">创建账号 🚀</h3>

          <a-form-item field="nickname">
            <a-input v-model="form.nickname" placeholder="昵称" allow-clear>
              <template #prefix><IconUser :stroke-width="3" :style="{ fontSize: '20px' }" /></template>
            </a-input>
          </a-form-item>

          <a-form-item field="username">
            <a-input v-model="form.username" placeholder="账号（数字、字母、符号、文字任意组合，3-20位）" allow-clear autocomplete="username">
              <template #prefix><IconUser :stroke-width="3" :style="{ fontSize: '20px' }" /></template>
            </a-input>
          </a-form-item>

          <a-form-item field="password">
            <a-input-password v-model="form.password" placeholder="密码（不少于6位，包含数字、大小写字母、特殊符号）" allow-clear autocomplete="new-password">
              <template #prefix><IconLock :stroke-width="3" :style="{ fontSize: '20px' }" /></template>
            </a-input-password>
          </a-form-item>

          <!-- 本地图形验证码显示入口，Turnstile 在提交时自动执行 -->
          <a-form-item v-show="captchaRef?.showTrigger">
            <PuzzleCaptcha ref="captchaRef" v-model="form.captchaTicket" scene="register" />
          </a-form-item>

          <a-form-item field="inviteCode">
            <a-input v-model="form.inviteCode" placeholder="邀请码" allow-clear>
              <template #prefix><IconLink :stroke-width="3" :style="{ fontSize: '20px' }" /></template>
            </a-input>
          </a-form-item>

          <a-form-item field="agreement">
            <a-checkbox v-model="form.agreement">
              我已阅读并同意
              <a-button type="text" size="small" class="agreement-link" @click="showAgreement = true">《用户协议》</a-button>
            </a-checkbox>
          </a-form-item>

          <a-form-item>
            <a-space direction="vertical" fill class="w-full">
              <a-button type="primary" size="large" long :loading="loading" :disabled="!canRegister" aria-label="注册按钮" @click="register">
                <template #icon><IconUserAdd aria-hidden="true" /></template>
                注册账号
              </a-button>
              <a-button type="text" size="large" long class="login-btn" aria-label="返回登录" @click="onLogin">
                <template #icon><IconArrowLeft aria-hidden="true" /></template>
                返回登录
              </a-button>
            </a-space>
          </a-form-item>
        </a-form>
      </div>
    </div>

    <!-- 用户协议对话框 -->
    <UserAgreement v-model:visible="showAgreement" />

    <!-- 未勾选协议时的温馨提示 -->
    <a-modal
      v-model:visible="showAgreementConfirm"
      title="温馨提示"
      :width="isMobile() ? '90vw' : '400px'"
      ok-text="同意并继续"
      cancel-text="取消"
      @ok="handleAgreementConfirm"
    >
      <div class="agreement-confirm">
        注册前需要同意
        <a-button type="text" size="small" class="agreement-link" @click="showAgreement = true">《用户协议》</a-button>
        ，是否继续？
      </div>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import { Message } from '@arco-design/web-vue'
import { IconArrowLeft, IconLink, IconLock, IconUser, IconUserAdd } from '@arco-design/web-vue/es/icon'
import { computed, nextTick } from 'vue'
import { register as registerApi } from '@/apis/user'
import PuzzleCaptcha from '@/components/PuzzleCaptcha/index.vue'
import UserAgreement from '@/components/dialog/UserAgreement/index.vue'
import { useLoading } from '@/hooks'
import { useDictStore, useTabsStore, useUserStore } from '@/stores'
import { isMobile } from '@/utils'
import * as Regexp from '@/utils/regexp'

defineOptions({ name: 'Register' })
const router = useRouter()
const _userStore = useUserStore()
const _tabsStore = useTabsStore()
const dictStore = useDictStore()

const captchaRef = ref<InstanceType<typeof PuzzleCaptcha>>()
const refreshCaptcha = () => {
  form.captchaTicket = ''
  captchaRef.value?.refresh()
}

// 页面加载时获取验证码和字典数据
onMounted(async () => {
  refreshCaptcha()
  // 加载字典数据（用于获取 sitename）
  await dictStore.getDictData()
  // 用户填写注册信息时提前跑完 Turnstile 无感挑战，提交时只剩换票
  await nextTick()
  void captchaRef.value?.prefetch()
})

const form = reactive({
  nickname: '',
  username: '',
  password: '',
  inviteCode: '',
  captchaTicket: '',
  agreement: false
})

// Turnstile 随注册提交验证，不要求提前手动完成验证码。
const canRegister = computed(() => {
  if (!form.username || [...form.username].length < 3) return false
  if (!form.password || !Regexp.StrongPassword.test(form.password)) return false
  if (!form.inviteCode) return false
  if (captchaRef.value?.showTrigger && !form.captchaTicket) return false
  return true
})

const rules: FormInstance['rules'] = {
  nickname: [
    { required: true, message: '请输入昵称' },
    { min: 2, max: 20, message: '昵称长度在2到20个字符' }
  ],
  username: [
    { required: true, message: '请输入账号' },
    {
      validator: (value: string, callback: (error?: string) => void) => {
        const length = [...value].length
        if (length < 3 || length > 20) {
          callback('账号长度在3到20位')
        } else if (/\s/.test(value)) {
          callback('账号不能包含空格')
        } else {
          callback()
        }
      }
    }
  ],
  password: [
    { required: true, message: '请输入密码' },
    { min: 6, message: '密码不少于6位' },
    {
      validator: (value: string, callback: (error?: string) => void) => {
        if (!Regexp.StrongPassword.test(value)) {
          callback('密码必须包含数字、大小写字母和特殊符号')
        } else {
          callback()
        }
      }
    }
  ],
  inviteCode: [
    { required: true, message: '请输入邀请码' },
    {
      validator: (value: string, callback: (error?: string) => void) => {
        callback()
      }
    }
  ]
}

// 用户协议对话框
const showAgreement = ref(false)
// 未勾选协议时的确认提示
const showAgreementConfirm = ref(false)
// 注册加载
const { loading, setLoading } = useLoading()

const formRef = useTemplateRef('formRef')
const errorMessage = ref('')

const onLogin = () => {
  router.push({ path: '/login' })
}

// 弹窗中点击「同意并继续」：勾选协议并继续注册
const handleAgreementConfirm = () => {
  form.agreement = true
  showAgreementConfirm.value = false
  register()
}

// 点击注册
const register = async () => {
  if (loading.value) return
  try {
    // 未勾选用户协议时，先弹窗提示确认
    if (!form.agreement) {
      showAgreementConfirm.value = true
      return
    }

    // 如果前端基本校验未通过，直接提示并不调用接口
    if (!canRegister.value) {
      if (!form.username || form.username.length < 3) {
        return
      }
      if (!form.password || !Regexp.StrongPassword.test(form.password)) {
        return
      }
      if (!form.inviteCode) {
        return
      }
      if (captchaRef.value?.showTrigger && !form.captchaTicket) {
        return
      }
    }

    // 验证表单，若不通过直接返回（双保险）
    if (formRef.value) {
      const errors = await formRef.value.validate()
      if (errors) return
    }

    setLoading(true)
    const captchaTicket = await captchaRef.value?.verify()
    if (!captchaTicket) return
    form.captchaTicket = captchaTicket
    const payload = {
      nickname: form.nickname,
      username: form.username,
      password: form.password,
      inviteCode: form.inviteCode,
      captchaTicket
    }
    await registerApi(payload)
    router.push({ path: '/login' })
  } catch (error) {
    // 业务票据只能消费一次，提交失败后重新验证。
    refreshCaptcha()
    errorMessage.value = (error as any)?.message || '注册失败'
  } finally {
    setLoading(false)
  }
}
</script>

<style lang="scss" scoped>
.register {
  height: 100%;
  background-color: var(--color-bg-5);
}

.register-card-wrap {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  padding: 48px 16px;
}

.register-card {
  position: relative;
  width: 480px;
  max-width: calc(100% - 32px);
  padding: 40px;
  overflow: hidden;
  background: var(--color-bg-1);
  border: none;
  border-radius: 16px;

  /* 使用主题变量 / 与登录页一致的阴影，避免写死颜色 */
  box-shadow: 0 10px 30px rgb(16 24 40 / 8%);

  &::before {
    position: absolute;
    top: 0;
    right: 0;
    left: 0;
    height: 3px;
    content: '';
    background: linear-gradient(90deg, var(--color-primary-6), var(--color-primary-5));
    border-radius: 16px 16px 0 0;
  }

  .arco-form-item {
    margin-bottom: 20px;

    &:last-child {
      margin-bottom: 0;
    }
  }

  .arco-checkbox {
    .arco-checkbox-mask {
      border-radius: 4px;
    }

    &.arco-checkbox-checked .arco-checkbox-mask {
      background: var(--color-primary-6);
      border-color: var(--color-primary-6);
    }
  }

  .arco-btn {
    height: 44px;
    font-weight: 500;
    border-radius: 10px;
    transition: all 0.3s ease;

    &[type="primary"] {
      background: linear-gradient(135deg, var(--color-primary-6), var(--color-primary-5));
      border: none;
      box-shadow: 0 4px 12px rgb(22 93 255 / 25%);

      &:hover {
        box-shadow: 0 6px 16px rgb(22 93 255 / 35%);
        transform: translateY(-1px);
      }

      &:active {
        transform: translateY(0);
      }
    }

    &.login-btn {
      padding: 0;
      color: var(--color-text-2);
      background: transparent;

      /* 与登录页的注册按钮风格一致：无边框、使用主题文字色 */
      border: none;

      &:hover {
        color: var(--color-primary-6);
        background: transparent;
      }
    }
  }
}

.register-card__title {
  position: relative;
  margin: 0 0 24px;
  font-size: 24px;
  font-weight: 600;
  color: var(--color-text-1);
  text-align: center;

  &::after {
    position: absolute;
    bottom: -8px;
    left: 50%;
    width: 40px;
    height: 2px;
    content: '';
    background: linear-gradient(90deg, var(--color-primary-6), var(--color-primary-4));
    border-radius: 1px;
    transform: translateX(-50%);
  }
}

.login-btn,
.login-btn:hover {
  color: var(--color-text-2);
}

.agreement-link {
  position: relative;
  height: auto;
  padding: 0;
  font-size: inherit;
  font-weight: 500;
  color: var(--color-primary-6);
  text-decoration: none;
  transition: all 0.2s ease;

  &::after {
    position: absolute;
    bottom: -1px;
    left: 0;
    width: 0;
    height: 1px;
    content: '';
    background: var(--color-primary-6);
    transition: width 0.2s ease;
  }

  &:hover {
    color: var(--color-primary-5);

    &::after {
      width: 100%;
    }
  }
}

.agreement-confirm {
  font-size: 14px;
  line-height: 1.7;
  color: var(--color-text-2);
}

/* 验证码样式调整 */
.captcha-row {
  .captcha-box {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 100%;
    height: 32px;
    cursor: pointer;
    background: transparent;
  }

  .captcha-box img {
    width: 100%;
    height: 32px;
    object-fit: cover;
    background: #fff;
    border: 1px solid var(--color-border-2);
    border-radius: 4px;
  }

  .captcha-placeholder {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 100%;
    height: 32px;
    font-size: 12px;
    color: var(--color-text-3);
    background: var(--color-fill-1);
    border: 1px solid var(--color-border-2);
    border-radius: 4px;
  }
}

/* 响应式设计 */
@media (width <= 768px) {
  .register-card-wrap {
    padding: 32px 16px;
  }

  .register-card {
    padding: 32px 24px;
    border-radius: 14px;

    .arco-form-item {
      margin-bottom: 16px;

      .arco-input-wrapper,
      .arco-input-password-wrapper {
        .arco-input {
          padding: 10px 14px;
        }
      }
    }

    .arco-btn {
      height: 42px;
    }
  }

  .register-card__title {
    margin-bottom: 20px;
    font-size: 22px;
  }
}

@media (width <= 480px) {
  .register-card {
    padding: 28px 20px;
    border-radius: 12px;
  }

  .register-card__title {
    font-size: 20px;
  }
}

/* 优雅的入场动画 */
@keyframes fadeInUp {
  from {
    opacity: 0;
    transform: translateY(20px);
  }

  to {
    opacity: 1;
    transform: translateY(0);
  }
}

.register-card {
  animation: fadeInUp 0.5s ease-out;
}

.register-card .arco-form-item {
  animation: fadeInUp 0.5s ease-out;
}

.register-card .arco-form-item:nth-child(1) { animation-delay: 0.05s; }
.register-card .arco-form-item:nth-child(2) { animation-delay: 0.1s; }
.register-card .arco-form-item:nth-child(3) { animation-delay: 0.15s; }
.register-card .arco-form-item:nth-child(4) { animation-delay: 0.2s; }
.register-card .arco-form-item:nth-child(5) { animation-delay: 0.25s; }
.register-card .arco-form-item:nth-child(6) { animation-delay: 0.3s; }
</style>
