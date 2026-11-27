<script setup lang="ts">
import type { AxiosError } from 'axios'
import { Message } from '@arco-design/web-vue'
import { IconArrowLeft, IconArrowRight, IconCheck, IconCheckCircle, IconEye, IconEyeInvisible, IconMessage, IconSafe } from '@arco-design/web-vue/es/icon'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { resetPasswordByCode, sendForgotPasswordCode } from '@/apis/user'
import PuzzleCaptcha from '@/components/PuzzleCaptcha/index.vue'
import { useDictStore } from '@/stores/useDictStore'
import { Code_6, StrongPassword } from '@/utils/regexp'

defineOptions({ name: 'ForgotPassword' })

type Stage = 'account' | 'reset' | 'success'
type Field = 'username' | 'code' | 'password' | 'confirmation' | 'totp'

const route = useRoute()
const dictStore = useDictStore()
const stage = ref<Stage>('account')
const pageRef = ref<HTMLElement>()
const headingRef = ref<HTMLHeadingElement>()
const formRef = ref<HTMLFormElement>()
const captchaRef = ref<InstanceType<typeof PuzzleCaptcha>>()
const username = ref('')
const sentUsername = ref('')
const captchaTicket = ref('')
const resetTicket = ref('')
const code = ref('')
const password = ref('')
const confirmation = ref('')
const totp = ref('')
const sending = ref(false)
const resetting = ref(false)
const require2FA = ref(false)
const showPassword = ref(false)
const helpOpen = ref(false)
const errors = reactive<Partial<Record<Field, string>>>({})
const now = ref(Date.now())
const resendAvailableAt = ref(0)
let countdownTimer: ReturnType<typeof setInterval> | undefined
let disposed = false

const busy = computed(() => sending.value || resetting.value)
const countdown = computed(() => Math.max(0, Math.ceil((resendAvailableAt.value - now.value) / 1000)))
const loginLocation = computed(() => ({ path: '/login', query: route.query }))
const title = computed(() => ({ account: '找回密码', reset: '设置新密码', success: '密码已更新' })[stage.value])
const passwordRules = computed(() => [
  { label: '至少 6 位', valid: password.value.length >= 6 },
  { label: '大小写字母', valid: /[a-z]/.test(password.value) && /[A-Z]/.test(password.value) },
  { label: '数字和符号', valid: /\d/.test(password.value) && /[^A-Z0-9\s]/i.test(password.value) }
])

const clearErrors = () => {
  for (const field of Object.keys(errors) as Field[]) delete errors[field]
}

const clearPasswordFields = () => {
  password.value = ''
  confirmation.value = ''
  totp.value = ''
  showPassword.value = false
}

const startCountdown = () => {
  clearInterval(countdownTimer)
  now.value = Date.now()
  resendAvailableAt.value = now.value + 60_000
  countdownTimer = setInterval(() => {
    now.value = Date.now()
    if (countdown.value === 0) clearInterval(countdownTimer)
  }, 1000)
}

const validate = (field: Field) => {
  delete errors[field]
  if (field === 'username' && !username.value.trim()) errors.username = '请输入你的登录账号'
  if (field === 'code' && !Code_6.test(code.value.trim())) errors.code = '请输入 6 位数字验证码'
  if (field === 'password' && !StrongPassword.test(password.value)) {
    errors.password = '密码需包含大小写字母、数字及特殊符号，且不少于 6 位'
  }
  if (field === 'confirmation' && (!confirmation.value || confirmation.value !== password.value)) {
    errors.confirmation = '两次输入的密码不一致'
  }
  if (field === 'totp' && require2FA.value && !Code_6.test(totp.value.trim())) errors.totp = '请输入验证器中的 6 位动态码'
}

const focusError = async () => {
  await nextTick()
  formRef.value?.querySelector<HTMLInputElement>('[aria-invalid="true"]')?.focus()
}

const sendCode = async (resend = false) => {
  if (busy.value || (resend && countdown.value > 0)) return
  validate('username')
  if (errors.username) {
    await focusError()
    return
  }

  sending.value = true
  let usedTicket = false
  let sent = false
  try {
    // 每次发送（包括重发）都通过现有验证组件获取一次性票据。
    const ticket = await captchaRef.value?.verify()
    if (!ticket || disposed) return
    usedTicket = true
    const account = username.value.trim()
    const response = await sendForgotPasswordCode({ username: account, captchaTicket: ticket })
    if (disposed) return
    if (!response.data?.resetTicket) {
      Message.error('暂时无法发送验证码，请稍后重试')
      return
    }
    resetTicket.value = response.data.resetTicket
    sentUsername.value = account
    code.value = ''
    totp.value = ''
    require2FA.value = false
    clearErrors()
    startCountdown()
    stage.value = 'reset'
    sent = true
    if (resend) {
      Message.info('若账号支持找回，验证码已发送至绑定的推送通道')
    }
  } catch {
    // 服务端错误由统一拦截器提示，当前输入保留以便重试。
  } finally {
    if (!disposed) {
      if (usedTicket) {
        captchaTicket.value = ''
        await captchaRef.value?.refresh()
      }
      sending.value = false
      if (resend && sent) {
        await nextTick()
        formRef.value?.querySelector<HTMLInputElement>('#recovery-code')?.focus()
      }
    }
  }
}

const submitReset = async () => {
  if (busy.value || !resetTicket.value) return
  clearErrors()
  const fields: Field[] = ['code', 'password', 'confirmation', 'totp']
  fields.forEach(validate)
  if (Object.keys(errors).length) {
    await focusError()
    return
  }

  resetting.value = true
  try {
    await resetPasswordByCode({
      resetTicket: resetTicket.value,
      code: code.value.trim(),
      newPassword: password.value,
      totpCode: require2FA.value ? totp.value.trim() : undefined
    })
    if (disposed) return
    clearPasswordFields()
    resetTicket.value = ''
    code.value = ''
    clearInterval(countdownTimer)
    stage.value = 'success'
  } catch (error) {
    if (disposed) return
    const response = (error as AxiosError<ApiRes<{ require2FA?: boolean }>>)?.response?.data
    if (response?.data?.require2FA) {
      require2FA.value = true
      errors.totp = response.message || '请输入验证器中的 6 位动态码'
      resetting.value = false
      await focusError()
    }
  } finally {
    if (!disposed) resetting.value = false
  }
}

const submit = () => {
  if (stage.value === 'account') void sendCode()
  else if (stage.value === 'reset') void submitReset()
}

const backToAccount = () => {
  if (busy.value) return
  clearPasswordFields()
  resetTicket.value = ''
  code.value = ''
  require2FA.value = false
  captchaTicket.value = ''
  void captchaRef.value?.refresh()
  stage.value = 'account'
}

watch(stage, async () => {
  clearErrors()
  helpOpen.value = false
  await nextTick()
  headingRef.value?.focus({ preventScroll: true })
  pageRef.value?.scrollTo({ top: 0, behavior: 'instant' })
})

onMounted(async () => {
  headingRef.value?.focus({ preventScroll: true })
  // 验证码类型来自字典，未加载时组件会误判为本地滑块、不显示验证码入口
  try {
    await dictStore.getDictData()
  } catch {
    // 字典失败不阻断找回流程，提交时仍会通过 verify() 兜底取码
  }
  // 用户填写账号时提前跑完 Turnstile 无感挑战，提交时只剩换票
  await nextTick()
  void captchaRef.value?.prefetch()
})
onBeforeUnmount(() => {
  disposed = true
  clearInterval(countdownTimer)
  clearPasswordFields()
  resetTicket.value = ''
  captchaTicket.value = ''
  code.value = ''
})
</script>

<template>
  <div ref="pageRef" class="recovery-page">
    <main class="recovery-main" aria-labelledby="recovery-title">
      <div class="recovery-flow">
        <section class="recovery-card" :class="{ 'is-success': stage === 'success' }">
          <button v-if="stage === 'reset'" type="button" class="back-link form-back" :disabled="busy" @click="backToAccount">
            <IconArrowLeft aria-hidden="true" /> 修改账号
          </button>
          <div v-else class="form-symbol" :class="{ 'success-symbol': stage === 'success' }" aria-hidden="true">
            <IconCheck v-if="stage === 'success'" />
            <IconSafe v-else />
          </div>
          <header class="form-intro">
            <h1 id="recovery-title" ref="headingRef" tabindex="-1">{{ title }}</h1>
            <p v-if="stage === 'account'">输入登录账号，重新设置你的密码。</p>
            <p v-else-if="stage === 'reset'">验证你的身份，为账号设置一个新密码。</p>
            <p v-else>现在可以使用新密码登录了。</p>
          </header>

          <template v-if="stage === 'success'">
            <div class="success-account"><IconCheckCircle aria-hidden="true" /><span>{{ sentUsername }}</span></div>
            <RouterLink :to="loginLocation" class="primary-button">返回登录 <IconArrowRight aria-hidden="true" /></RouterLink>
            <p class="success-note">请妥善保管新密码，避免与其他网站重复使用。</p>
          </template>

          <form v-else ref="formRef" novalidate :aria-busy="busy" @submit.prevent="submit">
            <div v-if="stage === 'account'" class="field">
              <label for="recovery-username">登录账号</label>
              <input id="recovery-username" v-model="username" name="username" autocomplete="username" placeholder="请输入登录账号" :disabled="sending" :aria-invalid="Boolean(errors.username)" :aria-describedby="errors.username ? 'username-error' : undefined" @blur="validate('username')" @input="delete errors.username" />
              <p v-if="errors.username" id="username-error" class="field-error" role="alert">{{ errors.username }}</p>
            </div>

            <!-- 保持验证组件挂载，重发时也通过 verify() 重新验证；自动验证按配置隐藏入口。 -->
            <div v-show="stage === 'account' && captchaRef?.showTrigger" class="field verification-field">
              <span class="field-label">安全验证</span>
              <PuzzleCaptcha ref="captchaRef" v-model="captchaTicket" scene="forgotPassword" />
            </div>

            <p v-if="stage === 'account'" class="delivery-note"><IconMessage aria-hidden="true" /><span>验证码将发送至账号绑定的推送通道。</span></p>

            <template v-else>
              <div class="delivery-receipt"><IconMessage aria-hidden="true" /><div><strong>{{ sentUsername }}</strong><p>若账号支持找回，验证码已发送至绑定的推送通道，5 分钟内有效。</p></div></div>
              <div class="field">
                <div class="field-label-row"><label for="recovery-code">验证码</label><button type="button" class="text-button resend-button" :disabled="countdown > 0 || busy" @click="sendCode(true)">{{ sending ? '正在发送…' : countdown > 0 ? `${countdown} 秒后重发` : '重新发送' }}</button></div>
                <input id="recovery-code" v-model="code" class="code-input" name="code" inputmode="numeric" autocomplete="one-time-code" maxlength="6" placeholder="6 位数字验证码" :disabled="busy" :aria-invalid="Boolean(errors.code)" :aria-describedby="errors.code ? 'code-error' : undefined" @blur="validate('code')" @input="delete errors.code" />
                <p v-if="errors.code" id="code-error" class="field-error" role="alert">{{ errors.code }}</p>
              </div>
              <div class="field">
                <label for="recovery-password">新密码</label>
                <div class="password-field"><input id="recovery-password" v-model="password" :type="showPassword ? 'text' : 'password'" name="new-password" autocomplete="new-password" placeholder="设置一个新的密码" :disabled="busy" :aria-invalid="Boolean(errors.password)" :aria-describedby="errors.password ? 'password-requirements password-error' : 'password-requirements'" @blur="validate('password')" @input="delete errors.password" /><button type="button" class="password-toggle" :aria-label="showPassword ? '隐藏密码' : '显示密码'" :aria-pressed="showPassword" @click="showPassword = !showPassword"><IconEyeInvisible v-if="showPassword" aria-hidden="true" /><IconEye v-else aria-hidden="true" /></button></div>
                <ul id="password-requirements" class="password-requirements"><li v-for="rule in passwordRules" :key="rule.label" :class="{ fulfilled: rule.valid }"><IconCheck aria-hidden="true" />{{ rule.label }}</li></ul>
                <p v-if="errors.password" id="password-error" class="field-error" role="alert">{{ errors.password }}</p>
              </div>
              <div class="field">
                <label for="recovery-confirmation">确认新密码</label>
                <input id="recovery-confirmation" v-model="confirmation" :type="showPassword ? 'text' : 'password'" name="confirm-password" autocomplete="new-password" placeholder="再次输入新密码" :disabled="busy" :aria-invalid="Boolean(errors.confirmation)" :aria-describedby="errors.confirmation ? 'confirmation-error' : undefined" @blur="validate('confirmation')" @input="delete errors.confirmation" />
                <p v-if="errors.confirmation" id="confirmation-error" class="field-error" role="alert">{{ errors.confirmation }}</p>
              </div>
              <div v-if="require2FA" class="field">
                <label for="recovery-totp">验证器动态码</label>
                <input id="recovery-totp" v-model="totp" name="totp" inputmode="numeric" maxlength="6" autocomplete="one-time-code" placeholder="请输入验证器中的 6 位动态码" :disabled="busy" :aria-invalid="Boolean(errors.totp)" :aria-describedby="errors.totp ? 'totp-error' : undefined" @blur="validate('totp')" @input="delete errors.totp" />
                <p v-if="errors.totp" id="totp-error" class="field-error" role="alert">{{ errors.totp }}</p>
              </div>
            </template>
            <button type="submit" class="primary-button" :disabled="busy">
              <span v-if="busy" class="spinner" aria-hidden="true"></span>
              {{ stage === 'account' ? (sending ? '正在验证并发送…' : '发送验证码') : (resetting ? '正在保存…' : '保存新密码') }}
              <IconArrowRight v-if="!busy" aria-hidden="true" />
            </button>
          </form>

          <div v-if="stage !== 'success'" class="recovery-help"><span>{{ stage === 'account' ? '没有绑定推送通道？' : '没有收到验证码？' }}</span><button type="button" class="text-button" :aria-expanded="helpOpen" aria-controls="recovery-help-content" @click="helpOpen = !helpOpen">查看帮助</button></div>
          <div v-if="helpOpen" id="recovery-help-content" class="help-content"><strong>联系你的上级协助找回</strong><p>请先检查账号绑定的推送通道。未绑定通道或仍未收到验证码时，可联系上级管理员核实身份后处理。</p></div>
          <RouterLink v-if="stage !== 'success'" :to="loginLocation" class="back-link page-back"><IconArrowLeft aria-hidden="true" /> 返回登录</RouterLink>
        </section>
      </div>
    </main>
  </div>
</template>

<style lang="scss" scoped>
.recovery-page {
  --recovery-surface: var(--color-bg-1);
  --recovery-soft: #f6f8fb;
  --recovery-text: var(--color-text-1);
  --recovery-secondary: #606b7c;
  --recovery-muted: #647084;
  --recovery-line: #e5e9ef;
  --recovery-input-line: #cdd4de;
  --recovery-primary: rgb(var(--primary-6));
  --recovery-primary-hover: rgb(var(--primary-7));
  --recovery-primary-soft: rgb(var(--primary-6), 0.07);
  --recovery-success: #177450;
  --recovery-success-soft: #edf8f1;
  --recovery-error: #bd3737;

  height: 100dvh;
  min-height: 100dvh;
  overflow: auto;
  color: var(--recovery-text);
  overflow-wrap: anywhere;
  background-color: var(--color-bg-5);

  &, * { box-sizing: border-box; }
  button, input { font-family: inherit; }
  button, a { -webkit-tap-highlight-color: transparent; }
  button { cursor: pointer; }
  button:disabled { cursor: default; }
  a { text-decoration: none; }
  button, a, input { transition: color 160ms ease, border-color 160ms ease, background-color 160ms ease, box-shadow 160ms ease; }
  button:focus-visible, a:focus-visible { outline: 2px solid var(--recovery-primary); outline-offset: 3px; }
  input:focus { outline: none; border-color: var(--recovery-primary); box-shadow: 0 0 0 3px var(--recovery-primary-soft); }
  :deep(.arco-icon) { flex-shrink: 0; }
}

body[arco-theme="dark"] .recovery-page {
  --recovery-soft: #242c39;
  --recovery-secondary: #b0bacb;
  --recovery-muted: #99a6ba;
  --recovery-line: #323d50;
  --recovery-input-line: #526077;
  --recovery-success: #8bd6b2;
  --recovery-success-soft: #1d3c31;
  --recovery-error: #faa;
}

.recovery-main { box-sizing: content-box; display: flex; align-items: center; justify-content: center; min-height: 100vh; padding: 48px 16px; }
.recovery-flow { width: 552px; max-width: 100%; animation: recovery-enter 0.5s ease-out; }
.recovery-card { padding: 36px 36px 28px; background: var(--recovery-surface); border: 1px solid var(--recovery-line); border-radius: 16px; box-shadow: 0 12px 44px rgb(25 45 80 / 5%), 0 2px 8px rgb(25 45 80 / 2%); }
.form-symbol { display: inline-grid; place-items: center; width: 44px; height: 44px; margin-bottom: 22px; font-size: 24px; color: var(--recovery-primary); background: var(--recovery-primary-soft); border: 1px solid rgb(var(--primary-6), 0.1); border-radius: 12px; }
.form-intro { margin-bottom: 30px; }
.form-intro h1 { margin: 0; font-size: 26px; font-weight: 600; line-height: 1.4; letter-spacing: -0.7px; outline: none; }
.form-intro p { margin: 10px 0 0; font-size: 13px; line-height: 1.8; color: var(--recovery-secondary); }
.field { margin-bottom: 22px; }
.field label, .field-label { display: block; margin-bottom: 9px; font-size: 13px; font-weight: 500; color: var(--recovery-text); }
.field input { display: block; width: 100%; min-width: 0; height: 46px; padding: 0 13px; font-size: 14px; color: var(--recovery-text); background: var(--recovery-surface); border: 1px solid var(--recovery-input-line); border-radius: 7px; }
.field input::placeholder { color: var(--recovery-muted); }
.field input[aria-invalid="true"] { border-color: var(--recovery-error); }
.field input:disabled { color: var(--recovery-secondary); background: var(--recovery-soft); }
.field-error { margin: 7px 0 0; font-size: 12px; line-height: 1.6; color: var(--recovery-error); }
.verification-field { margin-bottom: 18px; }
.verification-field :deep(.pc-trigger) { height: 48px; background: var(--recovery-soft); border-color: var(--recovery-line); border-radius: 7px; }
.verification-field :deep(.pc-trigger__text) { font-size: 13px; color: var(--recovery-secondary); }
.verification-field :deep(.pc-trigger.is-verified) { background: var(--recovery-success-soft); border-color: var(--recovery-success); }
.verification-field :deep(.pc-trigger.is-verified .pc-trigger__text) { color: var(--recovery-success); }
.delivery-note { display: flex; gap: 7px; align-items: flex-start; margin: 0 0 23px; font-size: 12px; line-height: 1.8; color: var(--recovery-secondary); }
.delivery-note :deep(.arco-icon) { margin-top: 3px; font-size: 15px; color: var(--recovery-muted); }
.primary-button { display: flex; gap: 10px; align-items: center; justify-content: center; width: 100%; min-height: 46px; padding: 12px 18px; font-size: 14px; font-weight: 500; color: #fff; background: var(--recovery-primary); border: 1px solid transparent; border-radius: 8px; }
.primary-button:hover:not(:disabled) { color: #fff; background: var(--recovery-primary-hover); }
.primary-button:disabled { opacity: 0.65; }
.primary-button :deep(.arco-icon) { font-size: 16px; }
.back-link { display: inline-flex; gap: 8px; align-items: center; justify-content: center; min-height: 44px; padding: 0 4px; font-size: 13px; color: var(--recovery-secondary); background: none; border: 0; border-radius: 4px; }
.back-link:hover:not(:disabled) { color: var(--recovery-primary); }
.form-back { margin: -10px 0 18px -4px; }
.page-back { display: flex; width: fit-content; margin: 14px auto 0; }
.text-button { display: inline-flex; align-items: center; justify-content: center; min-height: 36px; padding: 0; font-size: 13px; font-weight: 500; color: var(--recovery-primary); background: none; border: 0; border-radius: 3px; }
.text-button:hover:not(:disabled) { text-decoration: underline; text-underline-offset: 4px; }
.text-button:disabled { color: var(--recovery-muted); }
.recovery-help { display: flex; flex-wrap: wrap; gap: 0 5px; align-items: center; justify-content: center; margin-top: 18px; font-size: 12px; line-height: 1.8; color: var(--recovery-secondary); }
.help-content { padding: 14px 16px; margin-top: 8px; font-size: 12px; line-height: 1.8; background: var(--recovery-soft); border-radius: 8px; }
.help-content strong { font-weight: 500; }
.help-content p { margin: 4px 0 0; color: var(--recovery-secondary); }
.delivery-receipt { display: flex; gap: 11px; padding: 14px; margin: -7px 0 24px; background: var(--recovery-soft); border: 1px solid var(--recovery-line); border-radius: 8px; }
.delivery-receipt > :deep(.arco-icon) { margin-top: 3px; font-size: 18px; color: var(--recovery-secondary); }
.delivery-receipt > div { min-width: 0; }
.delivery-receipt strong { display: block; overflow: hidden; text-overflow: ellipsis; font-size: 13px; font-weight: 500; white-space: nowrap; }
.delivery-receipt p { margin: 5px 0 0; font-size: 12px; line-height: 1.7; color: var(--recovery-secondary); }
.field-label-row { display: flex; align-items: center; justify-content: space-between; min-height: 34px; margin-bottom: 4px; }
.field-label-row label { margin: 0; }
.resend-button { min-height: 32px; font-size: 12px; }
.code-input { font-variant-numeric: tabular-nums; }
.password-field { position: relative; }
.password-field input { padding-right: 46px; }
.password-toggle { position: absolute; top: 1px; right: 1px; display: grid; place-items: center; width: 44px; height: 44px; padding: 0; font-size: 17px; color: var(--recovery-secondary); background: transparent; border: none; border-radius: 6px; }
.password-toggle:hover { color: var(--recovery-primary); background: var(--recovery-soft); }
.password-requirements { display: flex; flex-wrap: wrap; gap: 5px 11px; padding: 0; margin: 9px 0 0; list-style: none; }
.password-requirements li { display: flex; gap: 4px; align-items: center; font-size: 11px; line-height: 1.6; color: var(--recovery-secondary); }
.password-requirements li.fulfilled { color: var(--recovery-success); }
.password-requirements :deep(.arco-icon) { font-size: 12px; }
.is-success { padding-top: 49px; padding-bottom: 34px; text-align: center; }
.success-symbol { width: 56px; height: 56px; margin-bottom: 22px; font-size: 28px; color: var(--recovery-success); background: var(--recovery-success-soft); border-color: transparent; border-radius: 50%; }
.success-account { display: flex; gap: 7px; align-items: center; justify-content: center; padding: 13px; margin-bottom: 28px; font-size: 13px; color: var(--recovery-secondary); background: var(--recovery-soft); border-radius: 8px; }
.success-account :deep(.arco-icon) { color: var(--recovery-success); }
.success-note { margin: 19px 0 0; font-size: 12px; line-height: 1.8; color: var(--recovery-secondary); }
.spinner { display: inline-block; width: 16px; height: 16px; border: 2px solid currentcolor; border-right-color: transparent; border-radius: 50%; animation: recovery-spin 800ms linear infinite; }

@keyframes recovery-spin { to { transform: rotate(360deg); } }

@keyframes recovery-enter {
  from { opacity: 0; transform: translateY(20px); }
  to { opacity: 1; transform: translateY(0); }
}

@media (width <= 520px) {
  .recovery-card { padding: 28px 24px 22px; border-radius: 13px; }
  .form-intro h1 { font-size: 25px; }
  .form-symbol { margin-bottom: 20px; }
  .field { margin-bottom: 20px; }
  .field input { font-size: 16px; }
  .field input::placeholder { font-size: 14px; }
  .recovery-help { margin-top: 16px; }
}

@media (pointer: coarse) {
  .text-button { min-height: 44px; }
}

@media (prefers-reduced-motion: reduce) {
  .recovery-flow { animation: none; }
  .recovery-page button, .recovery-page a, .recovery-page input { transition: none; }
  .spinner { animation: none; }
}
</style>
