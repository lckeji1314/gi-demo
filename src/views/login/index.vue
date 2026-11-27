<template>
  <div class="login">
    <!-- centered card -->
    <div class="login-card-wrap">
      <div class="login-card" role="main" aria-label="登录框">
        <a-form ref="formRef" :size="isMobile() ? 'large' : 'medium'" :model="form" :rules="rules"
          :label-col-style="{ display: 'none' }" :wrapper-col-style="{ flex: 1 }">
          <h3 class="login-card__title">欢迎回来 👋</h3>

          <a-form-item field="username">
            <a-input v-model="form.username" placeholder="账号" allow-clear autocomplete="username">
              <template #prefix><IconUser :stroke-width="3" :style="{ fontSize: '20px' }" /></template>
            </a-input>
          </a-form-item>

          <a-form-item field="password">
            <a-input-password v-model="form.password" placeholder="密码" allow-clear autocomplete="current-password">
              <template #prefix><IconLock :stroke-width="3" :style="{ fontSize: '20px' }" /></template>
            </a-input-password>
          </a-form-item>

          <!-- 本地图形验证码显示入口，Turnstile 在提交时自动执行 -->
          <a-form-item v-show="!captchaRequirementLoading && captchaRef?.showTrigger">
            <PuzzleCaptcha ref="captchaRef" v-model="form.captchaTicket" :enabled="captchaRequired" scene="login" />
          </a-form-item>

          <a-form-item field="agreement">
            <a-checkbox v-model="form.agreement">
              我已阅读并同意
              <a-button type="text" size="small" class="agreement-link" @click="showAgreement = true">《用户协议》</a-button>
            </a-checkbox>
          </a-form-item>

          <a-form-item class="login-submit">
            <a-space direction="vertical" fill class="w-full">
              <a-button type="primary" size="large" long :loading="loading" :disabled="!canLogin || passkeyLoading" aria-label="登录按钮" @click="login">
                <template #icon><IconImport aria-hidden="true" /></template>
                登录
              </a-button>
              <a-button
                v-if="passkeySupported"
                type="outline"
                size="large"
                long
                :loading="passkeyLoading"
                :disabled="loading"
                aria-label="使用通行密钥登录"
                @click="loginByPasskey"
              >
                <template #icon><IconSafe /></template>
                使用通行密钥登录
              </a-button>
            </a-space>
          </a-form-item>
        </a-form>

        <div class="login-assistance" role="group" aria-label="账号帮助">
          <RouterLink
            :to="{ path: '/forgot-password', query: router.currentRoute.value.query }"
            class="login-assistance__action"
          >
            <IconUnlock aria-hidden="true" />
            <span>找回密码</span>
          </RouterLink>
          <template v-if="allowRegister">
            <span class="login-assistance__divider" aria-hidden="true"></span>
            <a-button type="text" class="login-assistance__action" @click="onRegister">
              <IconUserAdd aria-hidden="true" />
              <span>注册账号</span>
            </a-button>
          </template>
        </div>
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
        登录前需要同意
        <a-button type="text" size="small" class="agreement-link" @click="showAgreement = true">《用户协议》</a-button>
        ，是否继续？
      </div>
    </a-modal>

    <!-- 2FA二次验证弹窗 -->
    <a-modal
      v-model:visible="show2FAModal"
      title="请输入验证码"
      :footer="false"
      :mask-closable="false"
      unmount-on-close
      :width="400"
    >
      <a-alert type="info" :closable="false" style="margin-bottom: 16px;">
        为保障账户安全，请输入验证码完成身份验证
      </a-alert>

      <a-form :model="twoFAForm" :label-col="{ span: 6 }" :wrapper-col="{ span: 18 }" size="medium">
        <a-form-item label="验证码" required>
          <a-input
            v-model="twoFAForm.code"
            placeholder="请输入6位验证码"
            :max-length="6"
            show-word-limit
            @press-enter="handle2FAConfirm"
          >
            <template #prefix><IconSafe :stroke-width="3" :style="{ fontSize: '20px' }" /></template>
          </a-input>
        </a-form-item>
        <a-form-item :wrapper-col="{ offset: 6, span: 18 }">
          <a-space>
            <a-button type="primary" :loading="twoFALoading" @click="handle2FAConfirm">
              确认验证
            </a-button>
            <a-button @click="close2FAModal">取消</a-button>
          </a-space>
        </a-form-item>
      </a-form>
    </a-modal>

    <!-- 用户协议已移除（仅在注册页保留） -->
  </div>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import { Message } from '@arco-design/web-vue'
import { IconImport, IconLock, IconSafe, IconUnlock, IconUser, IconUserAdd } from '@arco-design/web-vue/es/icon'
import { computed, nextTick, onBeforeUnmount, onMounted, watch } from 'vue'
import { getLoginCaptchaRequirement, getPasskeyStatus } from '@/apis/user'
import UserAgreement from '@/components/dialog/UserAgreement/index.vue'
import PuzzleCaptcha from '@/components/PuzzleCaptcha/index.vue'
import { useLoading } from '@/hooks'
import { useDictStore, useTabsStore, useUserStore } from '@/stores'
import { isMobile } from '@/utils'
import { isPasskeySupported } from '@/utils/passkey'

defineOptions({ name: 'Login' })
const router = useRouter()
const userStore = useUserStore()
const tabsStore = useTabsStore()
const dictStore = useDictStore()

// 是否允许注册（根据字典 agent_invite_reg 的值决定）
const allowRegister = computed(() => {
  const dictOptions = dictStore.getDictOptions('agent_invite_reg')
  if (dictOptions.length === 0) return false
  // 取第一个选项的 value，如果为 "1" 则允许注册，为 "0" 则不允许
  return dictOptions[0].value === '1'
})

const form = reactive({
  username: '',
  password: '',
  captchaTicket: '',
  agreement: false
})

const captchaRef = ref<InstanceType<typeof PuzzleCaptcha>>()
// 等待后端判定时暂不显示图形验证码；查询失败则要求验证。
const captchaRequired = ref(true)
const captchaRequirementLoading = ref(true)
let captchaRequirementRequestId = 0
let captchaRequirementTimer: ReturnType<typeof setTimeout> | undefined
const refreshCaptcha = () => {
  form.captchaTicket = ''
  captchaRef.value?.refresh()
}

// 空账号也查询 IP 失败计数；只采纳当前账号的最新请求结果。
const refreshCaptchaRequirement = async () => {
  clearTimeout(captchaRequirementTimer)
  const requestId = ++captchaRequirementRequestId
  const username = form.username
  const isCurrentRequest = () => requestId === captchaRequirementRequestId && username === form.username
  captchaRequirementLoading.value = true
  try {
    const res = await getLoginCaptchaRequirement(username)
    if (!isCurrentRequest()) return
    captchaRequired.value = typeof res.data?.required === 'boolean' ? res.data.required : true
    if (!captchaRequired.value && !res.data.automatic) refreshCaptcha()
  } catch {
    if (isCurrentRequest()) captchaRequired.value = true
  } finally {
    if (isCurrentRequest()) captchaRequirementLoading.value = false
  }
}

watch(() => form.username, () => {
  // 立即作废旧结果，连续输入只在停顿后查询，避免请求和票据串到其他账号。
  ++captchaRequirementRequestId
  captchaRequirementLoading.value = true
  // 自动验证的预热不绑定账号，保留它；仅清理手动挑战或已生成的票据。
  if (captchaRef.value?.showTrigger || form.captchaTicket) refreshCaptcha()
  clearTimeout(captchaRequirementTimer)
  captchaRequirementTimer = setTimeout(() => void refreshCaptchaRequirement(), 300)
}, { flush: 'sync' })

onBeforeUnmount(() => {
  ++captchaRequirementRequestId
  clearTimeout(captchaRequirementTimer)
})

// 2FA二次验证表单
const twoFAForm = reactive({
  code: ''
})

// 2FA弹窗状态
const show2FAModal = ref(false)
const twoFALoading = ref(false)
const loginTicket = ref('')

// 用户协议对话框
const showAgreement = ref(false)
// 未勾选协议时的确认提示
const showAgreementConfirm = ref(false)
const pendingLoginAction = ref<'password' | 'passkey'>('password')
const passkeySupported = ref(false)
const passkeyLoading = ref(false)

const rules: FormInstance['rules'] = {
  username: [{ required: true, message: '请输入账号' }],
  password: [
    { required: true, message: '请输入密码' }
  ]
}

// 只记住账号；密码交给浏览器密码管理器
const REMEMBER_USERNAME_KEY = '__REMEMBER_USER__'

// Turnstile 随登录提交验证，不要求提前手动完成验证码。
const canLogin = computed(() => {
  if (captchaRequirementLoading.value) return false
  if (!form.username || form.username.length < 3) return false
  if (!form.password) return false
  if (captchaRef.value?.showTrigger && !form.captchaTicket) return false
  return true
})

// 页面加载时获取验证码和字典数据
onMounted(async () => {
  passkeySupported.value = isPasskeySupported()
  if (passkeySupported.value) {
    void getPasskeyStatus().then((status) => {
      passkeySupported.value = status.data?.enabled === true
    }).catch(() => {
      passkeySupported.value = false
    })
  }
  refreshCaptcha()
  // 加载字典数据（用于判断是否显示注册按钮）
  await dictStore.getDictData()

  // 回填上次登录的账号（不含密码），并清理旧版本残留的加密密码
  localStorage.removeItem('__REMEMBER_PWD__')
  const savedUsername = localStorage.getItem(REMEMBER_USERNAME_KEY)
  if (savedUsername) form.username = savedUsername
  await refreshCaptchaRequirement()
  // 用户还在输账号密码时，提前跑完 Turnstile 的无感挑战，点击登录时只剩换票
  await nextTick()
  void captchaRef.value?.prefetch()
})

const handleRememberUsername = () => {
  if (form.username) localStorage.setItem(REMEMBER_USERNAME_KEY, form.username)
}

// 用户协议对话框
// showAgreement removed from login page
// 登录加载
const { loading, setLoading } = useLoading()

const formRef = useTemplateRef('formRef')

const onRegister = () => {
  router.push({ path: '/register' })
}

// 点击登录
const login = async () => {
  if (loading.value || passkeyLoading.value) return
  try {
    // 未勾选用户协议时，先弹窗提示确认
    if (!form.agreement) {
      pendingLoginAction.value = 'password'
      showAgreementConfirm.value = true
      return
    }

    // 验证表单，若不通过直接返回
    if (formRef.value) {
      const errors = await formRef.value.validate()
      if (errors) return
    }

    setLoading(true)
    const username = form.username
    const password = form.password
    await refreshCaptchaRequirement()
    await nextTick()
    if (captchaRequirementLoading.value || username !== form.username || password !== form.password) return
    // 门控关闭时 verify() 返回空串，表示本次登录不需要验证码
    const captchaTicket = (await captchaRef.value?.verify()) ?? ''
    if (username !== form.username || password !== form.password) return
    if (captchaRequired.value && !captchaTicket) return
    form.captchaTicket = captchaTicket
    // 调用 userStore.login，后端返回 JWT 存储到 token
    const payload = {
      username,
      password,
      captcha_ticket: captchaTicket
    }
    await userStore.login(payload)
    tabsStore.reset()
    handleRememberUsername()
    const { redirect, ...othersQuery } = router.currentRoute.value.query
    router.push({
      path: (redirect as string) || '/',
      query: {
        ...othersQuery
      }
    })
    // success notification handled by response interceptor / centralized handler
  } catch (error: unknown) {
    // 检查是否需要2FA验证码，放弃 instanceof，改用 name 判断，防止原型链断裂
    if ((error as any)?.name === 'TwoFactorAuthRequiredError') {
      loginTicket.value = (error as any)?.loginTicket || ''
      show2FAModal.value = true
      twoFAForm.code = ''
      setTimeout(() => {
        const codeInput = document.querySelector('input[placeholder="请输入6位验证码"]') as HTMLInputElement
        if (codeInput) {
          codeInput.focus()
        }
      }, 100)
    } else {
      // 登录失败（验证码错误、用户名密码错误等），刷新验证码并重新判定是否需要验证
      refreshCaptcha()
      form.captchaTicket = ''
      void refreshCaptchaRequirement()
    }
  } finally {
    setLoading(false)
  }
}

// 一键发现式 Passkey 登录：不要求用户名、密码或图片验证码。
const loginByPasskey = async () => {
  if (!form.agreement) {
    pendingLoginAction.value = 'passkey'
    showAgreementConfirm.value = true
    return
  }

  passkeyLoading.value = true
  try {
    await userStore.loginWithPasskey()
    tabsStore.reset()
    const { redirect, ...othersQuery } = router.currentRoute.value.query
    router.push({
      path: (redirect as string) || '/',
      query: { ...othersQuery }
    })
  } catch (error: any) {
    const errorName = error?.name || error?.cause?.name
    if (errorName === 'NotAllowedError' || errorName === 'AbortError') {
      Message.info('已取消通行密钥验证')
    } else {
      const message = error?.response?.data?.message || error?.message || '通行密钥登录失败，请使用其他方式登录'
      Message.error(message)
    }
  } finally {
    passkeyLoading.value = false
  }
}

// 弹窗中点击「同意并继续」：勾选协议并继续登录
const handleAgreementConfirm = () => {
  form.agreement = true
  showAgreementConfirm.value = false
  if (pendingLoginAction.value === 'passkey') {
    loginByPasskey()
  } else {
    login()
  }
}

// 关闭2FA弹窗
const close2FAModal = () => {
  show2FAModal.value = false
  twoFAForm.code = ''
}

// 确认2FA验证（此时图片验证码已通过，需要继续验证2FA）
const handle2FAConfirm = async () => {
  if (!twoFAForm.code || twoFAForm.code.length !== 6) {
    Message.error('请输入6位验证码')
    return
  }

  twoFALoading.value = true
  try {
    const payload = {
      username: form.username,
      password: form.password,
      login_ticket: loginTicket.value,
      code: twoFAForm.code
    }
    await userStore.login(payload)
    tabsStore.reset()
    handleRememberUsername()
    const { redirect, ...othersQuery } = router.currentRoute.value.query
    router.push({
      path: (redirect as string) || '/',
      query: {
        ...othersQuery
      }
    })
    // 登录成功，关闭弹窗
    close2FAModal()
  } catch {
    close2FAModal()
    // 清空验证码
    form.captchaTicket = ''
    // 刷新验证码（用户重新登录时需要）
    refreshCaptcha()
    void refreshCaptchaRequirement()
    // 失败由响应拦截器统一处理
  } finally {
    twoFALoading.value = false
  }
}
</script>

<style lang="scss" scoped>
.login {
  height: 100%;
  background-color: var(--color-bg-5);
}

.login-card-wrap {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  padding: 48px 16px;
}

.login-card {
  width: 480px;
  max-width: calc(100% - 32px);
  padding: 36px;

  /* 使用主题变量以响应主题切换 */
  background: var(--color-bg-1);
  border: none;
  border-radius: 12px;
  box-shadow: 0 10px 30px rgb(16 24 40 / 8%);
}

.login-card__title {
  margin: 0 0 18px;
  font-size: 22px;
  font-weight: 600;
  color: var(--color-text-1);
  text-align: center;
}

.login-submit {
  margin-bottom: 0;
}

.login-assistance {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: center;
  margin-top: 12px;

  &__action {
    display: inline-flex;
    gap: 8px;
    align-items: center;
    justify-content: center;
    height: 44px;
    padding: 0 8px;
    font-size: 13px;
    font-weight: 400;
    color: var(--color-text-2);
    text-decoration: none;
    background: transparent;
    border-radius: 6px;
    transition: color 0.16s ease, background-color 0.16s ease;

    :deep(.arco-icon) {
      font-size: 14px;
    }

    &:hover,
    &:focus-visible {
      color: rgb(var(--primary-6));
      background-color: var(--color-fill-2);
    }

    &:focus-visible {
      outline: 2px solid rgb(var(--primary-6));
      outline-offset: 2px;
    }

    &:active {
      background-color: var(--color-fill-3);
    }
  }

  &__divider {
    flex-shrink: 0;
    width: 1px;
    height: 12px;
    background-color: var(--color-border-3);
  }
}

@media (prefers-reduced-motion: reduce) {
  .login-assistance__action {
    transition: none;
  }
}

.agreement-link {
  height: auto;
  padding: 0;
  font-size: inherit;
  color: var(--color-primary-6);

  &:hover {
    color: var(--color-primary-5);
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
    color: var(--color-text-2);
    border: 1px solid var(--color-border-2);
    border-radius: 4px;
  }
}

.captcha-fullrow {
  align-items: center;

  .arco-col {
    display: flex;
    align-items: center;
  }

  /* 让输入框占满可用宽度，图片靠右 */
  .arco-col:first-child {
    padding-right: 8px;
  }

  .arco-col:last-child {
    justify-content: flex-end;
  }
}

@media (width <= 480px) {
  .captcha-row {
    a-col {
      display: block;
      width: 100% !important;
      margin-bottom: 8px;
    }

    .captcha-box img {
      width: 100%;
      height: 32px;
    }
  }
}
</style>
