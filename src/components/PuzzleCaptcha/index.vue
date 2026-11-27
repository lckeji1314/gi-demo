<template>
  <div class="puzzle-captcha-trigger">
    <button
      v-if="showTrigger"
      type="button"
      class="pc-trigger"
      :class="{ 'is-verified': verified }"
      :disabled="verified"
      @click="openCaptcha"
    >
      <span class="pc-trigger__icon">
        <IconCheckCircleFill v-if="verified" />
        <span v-else class="pc-trigger__box"></span>
      </span>
      <span class="pc-trigger__text">{{ triggerText }}</span>
      <IconLock v-if="!verified" class="pc-trigger__lock" />
    </button>

    <TurnstileCaptcha
      v-if="automaticRunning && challenge?.captchaType === 'turnstile'"
      :site-key="challenge.siteKey"
      :scene="scene"
      :verifying="verifying"
      :waiting="waiting"
      :run-id="runId"
      @verified="verifyTurnstile"
      @error="onTurnstileError"
      @close="closeCaptcha"
    />

    <a-modal
      v-model:visible="visible"
      title=""
      :width="342"
      :footer="false"
      :mask-closable="false"
      unmount-on-close
      class="pc-modal"
      @cancel="closeCaptcha"
      @close="cleanupTrace"
    >
      <div class="puzzle-captcha-shell" @mousedown.capture="onSlidePointerDown" @touchstart.capture="onSlidePointerDown">
        <div v-if="loading || !challenge" class="pc-load-state" role="status">
          <a-spin v-if="loading" />
          <template v-else>
            <p>{{ challengeError || '验证码加载失败，请重试' }}</p>
            <a-button @click="loadChallenge">重新加载</a-button>
          </template>
        </div>
        <GoCaptchaSlide v-else-if="captchaType === 'slide'" :data="slideData" :config="slideConfig" :events="slideEvents" />
        <GoCaptchaClick v-else-if="captchaType === 'click'" :data="clickData" :config="clickConfig" :events="clickEvents" />
        <GoCaptchaRotate v-else :data="rotateData" :config="rotateConfig" :events="rotateEvents" />
      </div>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import type { SlideConfig } from '@/components/GoCaptchaSlide/slide/meta/config'
import type { SlideData, SlidePoint } from '@/components/GoCaptchaSlide/slide/meta/data'
import type { SlideEvent } from '@/components/GoCaptchaSlide/slide/meta/event'
import { Message } from '@arco-design/web-vue'
import { IconCheckCircleFill, IconLock } from '@arco-design/web-vue/es/icon'
import { Click as GoCaptchaClick, Rotate as GoCaptchaRotate } from 'go-captcha-vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import GoCaptchaSlide from '@/components/GoCaptchaSlide/slide/index.vue'
import TurnstileCaptcha from '@/components/TurnstileCaptcha/index.vue'
import { useDictStore } from '@/stores/useDictStore'
import { fetchWithAuth } from '@/utils/http'
import 'go-captcha-vue/dist/style.css'
import '@/components/GoCaptchaSlide/gocaptcha.less'

interface ClickConfig {
  width?: number
  height?: number
  thumbWidth?: number
  thumbHeight?: number
  verticalPadding?: number
  horizontalPadding?: number
  showTheme?: boolean
  title?: string
  buttonText?: string
  iconSize?: number
  dotSize?: number
}

interface ClickData {
  image: string
  thumb: string
}

interface ClickDot {
  key: number
  index: number
  x: number
  y: number
}

interface ClickEvent {
  click?: (x: number, y: number) => void
  refresh?: () => void
  close?: () => void
  confirm?: (dots: ClickDot[], reset: () => void) => void
}

interface RotateConfig {
  width?: number
  height?: number
  size?: number
  verticalPadding?: number
  horizontalPadding?: number
  showTheme?: boolean
  title?: string
  iconSize?: number
  scope?: boolean
}

interface RotateData {
  angle: number
  image: string
  thumb: string
  thumbSize: number
}

interface RotateEvent {
  rotate?: (angle: number) => void
  refresh?: () => void
  close?: () => void
  confirm?: (angle: number, reset: () => void) => void
}

type Scene = 'login' | 'register' | 'forgotPassword'

interface PuzzleChallenge {
  captchaType?: 'slide'
  token: string
  bgImage: string
  piece: string
  pieceY: number
  width: number
  height: number
  pieceSize: number
}

interface ClickChallenge {
  captchaType: 'click'
  token: string
  image: string
  thumb: string
  width: number
  height: number
  thumbWidth: number
  thumbHeight: number
}

interface RotateChallenge {
  captchaType: 'rotate'
  token: string
  image: string
  thumb: string
  width: number
  height: number
  size: number
  thumbSize: number
}

interface TurnstileChallenge {
  captchaType: 'turnstile'
  siteKey: string
  token?: never
}

type CaptchaChallenge = PuzzleChallenge | ClickChallenge | RotateChallenge | TurnstileChallenge
type CaptchaType = 'slide' | 'click' | 'rotate' | 'turnstile'

interface TrackPoint {
  x: number
  y: number
  t: number
}

const props = withDefaults(defineProps<{
  modelValue?: string
  scene: Scene
  /** false 时不主动弹本地图形验证码（失败次数未达阈值）；turnstile 无感类型不受影响 */
  enabled?: boolean
}>(), {
  modelValue: '',
  enabled: true
})

const emit = defineEmits<{
  'update:modelValue': [value: string]
  'verified': [ticket: string]
}>()

const captchaWidth = 300
const captchaHeight = 150
const visible = ref(false)
const dictStore = useDictStore()
const automaticRunning = ref(false)
// 用户已提交、正在等 Turnstile 出 token；预热阶段为 false，不打扰用户
const waiting = ref(false)
// 递增一次 = 让 widget 重新执行一次（token 已被登录接口消费时用）
const runId = ref(0)
// 预热阶段拿到的 token 先暂存，提交时才去换 ticket（ticket 只有 2 分钟）
const automaticToken = ref('')
let tokenWaiter: ((token: string) => void) | undefined
const captchaType = ref<CaptchaType>('slide')
const challenge = ref<CaptchaChallenge>()
const loading = ref(false)
const challengeError = ref('')
const verifying = ref(false)
const verified = ref(false)
const dragging = ref(false)
const startTime = ref(0)
const startClientY = ref(0)
const lastClientY = ref(0)
const trackPoints = ref<TrackPoint[]>([])
let ticketTimer: ReturnType<typeof setTimeout> | undefined
let challengeVersion = 0
let disposed = false
let pendingVerification: { promise: Promise<string>, resolve: (ticket: string) => void } | undefined
const showTrigger = computed(() => props.enabled && captchaType.value !== 'turnstile' && Object.keys(dictStore.dictData).length > 0)

watch(() => dictStore.getDictOptions('captcha_type'), (options) => {
  if (!pendingVerification) captchaType.value = normalizeCaptchaType(options[0]?.value ?? options[0]?.label) || 'slide'
}, { immediate: true })

const slideChallenge = computed(() => {
  const current = challenge.value
  return current && (!current.captchaType || current.captchaType === 'slide') ? current : undefined
})

const clickChallenge = computed(() => {
  const current = challenge.value
  return current?.captchaType === 'click' ? current : undefined
})

const rotateChallenge = computed(() => {
  const current = challenge.value
  return current?.captchaType === 'rotate' ? current : undefined
})

const scale = computed(() => {
  if (!slideChallenge.value) return 1
  return captchaWidth / slideChallenge.value.width
})

const pieceSize = computed(() => {
  if (!slideChallenge.value) return 0
  return slideChallenge.value.pieceSize * scale.value
})

const slideData = computed<SlideData>(() => ({
  thumbX: 0,
  thumbY: slideChallenge.value ? slideChallenge.value.pieceY * scale.value : 0,
  thumbWidth: pieceSize.value,
  thumbHeight: pieceSize.value,
  image: slideChallenge.value?.bgImage || '',
  thumb: slideChallenge.value?.piece || ''
}))

const clickData = computed<ClickData>(() => ({
  image: clickChallenge.value?.image || '',
  thumb: clickChallenge.value?.thumb || ''
}))

const rotateData = computed<RotateData>(() => ({
  angle: 0,
  image: rotateChallenge.value?.image || '',
  thumb: rotateChallenge.value?.thumb || '',
  thumbSize: rotateChallenge.value?.thumbSize || 0
}))

const slideConfig: SlideConfig = {
  width: captchaWidth,
  height: captchaHeight,
  thumbWidth: 150,
  thumbHeight: 40,
  verticalPadding: 16,
  horizontalPadding: 12,
  showTheme: true,
  title: '请拖动滑块完成拼图',
  iconSize: 22,
  scope: true
}

const clickConfig: ClickConfig = {
  width: 300,
  height: 220,
  thumbWidth: 150,
  thumbHeight: 40,
  verticalPadding: 16,
  horizontalPadding: 12,
  showTheme: true,
  title: '请按提示依次点击',
  buttonText: '确认',
  iconSize: 22,
  dotSize: 24
}

const rotateConfig: RotateConfig = {
  width: 300,
  height: 260,
  size: 220,
  verticalPadding: 16,
  horizontalPadding: 12,
  showTheme: true,
  title: '请旋转图片完成验证',
  iconSize: 22,
  scope: true
}

const triggerText = computed(() => (verified.value ? '验证通过' : '点击按钮进行人机验证'))

function resetTicket() {
  clearTimeout(ticketTimer)
  verified.value = false
  emit('update:modelValue', '')
}

function getClientY(event: Event) {
  if (event instanceof TouchEvent) {
    return event.touches[0]?.clientY ?? event.changedTouches[0]?.clientY ?? null
  }
  if (event instanceof MouseEvent) return event.clientY
  return null
}

function onTraceMove(event: Event) {
  if (!dragging.value) return
  const clientY = getClientY(event)
  if (clientY !== null) lastClientY.value = clientY
}

function removeTraceListeners() {
  window.removeEventListener('mousemove', onTraceMove, true)
  window.removeEventListener('mouseup', onTraceEnd, true)
  window.removeEventListener('touchmove', onTraceMove, true)
  window.removeEventListener('touchend', onTraceEnd, true)
  window.removeEventListener('touchcancel', onTraceEnd, true)
}

function cleanupTrace() {
  removeTraceListeners()
  dragging.value = false
}

function onTraceEnd(event: Event) {
  const clientY = getClientY(event)
  if (clientY !== null) lastClientY.value = clientY
  cleanupTrace()
}

function onSlidePointerDown(event: Event) {
  if (captchaType.value !== 'slide') return
  const target = event.target
  if (!(target instanceof Element) || !target.closest('.gc-drag-block')) return

  if (loading.value || verifying.value || verified.value || !challenge.value) {
    event.preventDefault()
    event.stopPropagation()
    return
  }

  const clientY = getClientY(event)
  if (clientY === null) return

  cleanupTrace()
  dragging.value = true
  startTime.value = Date.now()
  startClientY.value = clientY
  lastClientY.value = clientY
  trackPoints.value = [{ x: 0, y: 0, t: 0 }]

  window.addEventListener('mousemove', onTraceMove, true)
  window.addEventListener('mouseup', onTraceEnd, true)
  window.addEventListener('touchmove', onTraceMove, { capture: true, passive: true })
  window.addEventListener('touchend', onTraceEnd, true)
  window.addEventListener('touchcancel', onTraceEnd, true)
}

function onSlideMove(x: number) {
  if (!dragging.value) return
  trackPoints.value.push({
    x: Math.round(x),
    y: Math.round(lastClientY.value - startClientY.value),
    t: Date.now() - startTime.value
  })
}

function onSlideConfirm(point: SlidePoint, reset: () => void) {
  trackPoints.value.push({
    x: Math.round(point.x),
    y: Math.round(lastClientY.value - startClientY.value),
    t: Date.now() - startTime.value
  })
  cleanupTrace()
  void verifySlide(point, reset)
}

function normalizeCaptchaType(value: unknown): CaptchaType | undefined {
  const normalized = String(value || '').trim().toLowerCase()
  return ['slide', 'click', 'rotate', 'turnstile'].includes(normalized) ? normalized as CaptchaType : undefined
}

let challengeRun: Promise<void> | undefined

// 预热与提交可能同时触发，共享同一个在途请求，避免重复拉取
function loadChallenge(): Promise<void> {
  if (!challengeRun) {
    challengeRun = fetchChallenge().finally(() => {
      challengeRun = undefined
    })
  }
  return challengeRun
}

async function fetchChallenge() {
  const version = ++challengeVersion
  loading.value = true
  challengeError.value = ''
  verifying.value = false
  cleanupTrace()
  trackPoints.value = []
  challenge.value = undefined
  resetTicket()

  try {
    const response = await fetchWithAuth(`${import.meta.env.VITE_API_PREFIX}/user/puzzle-captcha/new`, {
      autoRefresh: false,
      signal: AbortSignal.timeout(15000)
    })
    const body = await response.json()
    if (version !== challengeVersion || disposed) return
    if (!body.success) {
      throw new Error(body.message || '获取验证码失败')
    }
    const serverType = normalizeCaptchaType(body.data?.captchaType)
    if (!serverType || (serverType === 'turnstile' && !body.data?.siteKey)) {
      throw new Error('验证码配置异常，请联系管理员')
    }
    captchaType.value = serverType
    challenge.value = { ...body.data, captchaType: serverType } as CaptchaChallenge
    automaticRunning.value = serverType === 'turnstile'
    visible.value = !automaticRunning.value
  } catch (error) {
    if (version !== challengeVersion || disposed) return
    challengeError.value = error instanceof Error ? error.message : '获取验证码失败，请检查网络后重试'
    if (waiting.value) Message.error(challengeError.value)
    completeVerification('')
  } finally {
    if (version === challengeVersion) loading.value = false
  }
}

async function verifyCaptcha(payload: Record<string, unknown>, reset: () => void) {
  const currentChallenge = challenge.value
  if (!currentChallenge || verifying.value) return
  const version = challengeVersion

  verifying.value = true
  try {
    const response = await fetchWithAuth(`${import.meta.env.VITE_API_PREFIX}/user/puzzle-captcha/verify`, {
      autoRefresh: false,
      signal: AbortSignal.timeout(15000),
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        token: currentChallenge.token,
        captchaType: captchaType.value,
        scene: props.scene,
        ...payload
      })
    })
    const body = await response.json()
    if (version !== challengeVersion || disposed) return
    if (!body.success) {
      reset()
      Message.error(body.message || '验证失败')
      if (automaticRunning.value) {
        completeVerification('')
        return
      }
      await loadChallenge()
      return
    }

    const ticket = String(body.data?.ticket || '')
    if (!ticket) {
      reset()
      Message.error('验证失败')
      if (automaticRunning.value) {
        completeVerification('')
        return
      }
      await loadChallenge()
      return
    }

    verified.value = true
    emit('update:modelValue', ticket)
    emit('verified', ticket)
    const expiresIn = Number(body.data?.expiresIn)
    ticketTimer = setTimeout(resetTicket, (expiresIn > 0 ? expiresIn : 120) * 1000)
    completeVerification(ticket, captchaType.value === 'turnstile')
  } catch {
    if (version !== challengeVersion || disposed) return
    reset()
    Message.error('验证失败')
    if (automaticRunning.value) {
      completeVerification('')
      return
    }
    await loadChallenge()
  } finally {
    if (version === challengeVersion) verifying.value = false
  }
}

function verifyTurnstile(token: string) {
  const waiter = tokenWaiter
  tokenWaiter = undefined
  if (waiter) {
    waiter(token)
    return
  }
  // 预热阶段的 token 先留着，用户点登录时直接换票
  automaticToken.value = token
}

// 已有预热 token 时立即返回；等待超时由子组件按自动/人工验证阶段统一处理。
function waitForToken(): Promise<string> {
  // 验证已被取消/超时结束时直接返回，避免留下无人消费的 waiter
  if (!pendingVerification) return Promise.resolve('')
  if (automaticToken.value) {
    const token = automaticToken.value
    automaticToken.value = ''
    return Promise.resolve(token)
  }
  return new Promise<string>((resolve) => {
    tokenWaiter = resolve
  })
}

async function runAutomatic() {
  const pending = pendingVerification
  if (!pending) return
  waiting.value = true
  if (!challenge.value) await loadChallenge()
  // loadChallenge 失败时 completeVerification 已结束本次验证，不要再等 token
  if (pendingVerification !== pending || !waiting.value) return
  // 取消后挑战数据仍可复用，但必须重新挂载负责交互及超时的 widget。
  if (challenge.value?.captchaType === 'turnstile') automaticRunning.value = true
  const token = await waitForToken()
  // 取消或重新提交后，旧等待不能报超时或结束新的验证。
  if (pendingVerification !== pending || !waiting.value) return
  if (!token) {
    Message.error('安全验证超时，请重试')
    completeVerification('')
    return
  }
  verifyCaptcha({ token }, () => {})
}

function onTurnstileError(message: string) {
  if (!waiting.value) return
  Message.error(message)
  resetTicket()
  completeVerification('')
}

function completeVerification(ticket: string, keepAutomatic = false) {
  challengeVersion++
  loading.value = false
  verifying.value = false
  waiting.value = false
  if (!keepAutomatic) automaticRunning.value = false
  visible.value = false
  const pending = pendingVerification
  pendingVerification = undefined
  const pendingToken = tokenWaiter
  tokenWaiter = undefined
  pendingToken?.('')
  pending?.resolve(ticket)
}

function verify(): Promise<string> {
  // 未达到失败阈值时不打断用户；turnstile 属无感校验，仍需执行。
  if (!props.enabled && captchaType.value !== 'turnstile') return Promise.resolve('')
  if (pendingVerification) return pendingVerification.promise
  if (verified.value && props.modelValue) return Promise.resolve(props.modelValue)
  let resolve!: (ticket: string) => void
  const promise = new Promise<string>((done) => {
    resolve = done
  })
  pendingVerification = { promise, resolve }
  if (captchaType.value === 'turnstile') {
    void runAutomatic()
  } else {
    void loadChallenge()
  }
  return promise
}

function verifySlide(point: SlidePoint, reset: () => void) {
  const currentChallenge = slideChallenge.value
  if (!currentChallenge) return

  void verifyCaptcha({
    x: Math.round(point.x),
    y: currentChallenge.pieceY,
    track: trackPoints.value,
    duration: Date.now() - startTime.value,
    displayWidth: captchaWidth
  }, reset)
}

function verifyClick(dots: ClickDot[], reset: () => void) {
  void verifyCaptcha({
    dots: dots.map((dot) => ({ index: dot.index, x: Math.round(dot.x), y: Math.round(dot.y) }))
  }, reset)
}

function verifyRotate(angle: number, reset: () => void) {
  void verifyCaptcha({ angle: Math.round(angle) }, reset)
}

function closeCaptcha() {
  completeVerification('')
  resetTicket()
  cleanupTrace()
}

const slideEvents: SlideEvent = {
  move: onSlideMove,
  refresh: () => void loadChallenge(),
  close: closeCaptcha,
  confirm: onSlideConfirm
}

const clickEvents: ClickEvent = {
  refresh: () => void loadChallenge(),
  close: closeCaptcha,
  confirm: (dots, reset) => verifyClick(dots, reset)
}

const rotateEvents: RotateEvent = {
  refresh: () => void loadChallenge(),
  close: closeCaptcha,
  confirm: (angle, reset) => verifyRotate(angle, reset)
}

function openCaptcha() {
  if (verified.value) return
  void verify()
}

async function refresh() {
  const keepAutomatic = captchaType.value === 'turnstile' && automaticRunning.value
  completeVerification('', keepAutomatic)
  cleanupTrace()
  trackPoints.value = []
  resetTicket()
  if (keepAutomatic) {
    // 票据已被消费 / token 已失效：widget 不卸载，后台重新执行
    automaticToken.value = ''
    runId.value++
    return
  }
  challenge.value = undefined
}

// 登录页挂载后调用：提前拉 siteKey 并让 Turnstile 跑完无感挑战
async function prefetch() {
  if (captchaType.value !== 'turnstile') return
  if (challenge.value || challengeRun) return
  await loadChallenge()
}

watch(() => props.modelValue, (value) => {
  if (!value && verified.value) resetTicket()
})

onBeforeUnmount(() => {
  disposed = true
  completeVerification('')
  cleanupTrace()
  clearTimeout(ticketTimer)
})

defineExpose({ refresh, verify, prefetch, showTrigger })
</script>

<style lang="scss">
.pc-load-state {
  padding: 24px 12px;
  text-align: center;
}

.puzzle-captcha-trigger {
  width: 100%;
}

.pc-trigger {
  display: flex;
  gap: 10px;
  align-items: center;
  width: 100%;
  height: 40px;
  padding: 0 14px;
  cursor: pointer;
  background: var(--color-fill-2);
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
  transition: border-color 0.2s, background 0.2s;
}

.pc-trigger:hover {
  background: var(--color-fill-1);
  border-color: rgb(var(--primary-6));
}

.pc-trigger.is-verified {
  cursor: default;
  background: rgb(var(--success-6), 0.06);
  border-color: rgb(var(--success-6));
}

.pc-trigger__icon {
  display: inline-flex;
  align-items: center;
  font-size: 20px;
  color: rgb(var(--success-6));
}

.pc-trigger__box {
  display: block;
  width: 18px;
  height: 18px;
  border: 2px solid var(--color-text-3);
  border-radius: 4px;
}

.pc-trigger__text {
  flex: 1;
  font-size: 14px;
  color: var(--color-text-2);
  text-align: left;
}

.pc-trigger.is-verified .pc-trigger__text {
  color: rgb(var(--success-6));
}

.pc-trigger__lock {
  font-size: 16px;
  color: var(--color-text-3);
}

.puzzle-captcha-shell {
  display: flex;
  justify-content: center;
  width: 100%;
}

.pc-modal .arco-modal {
  padding: 0;
  background: transparent;
  box-shadow: none;
}

.pc-modal .arco-modal-header {
  display: none;
}

.pc-modal .arco-modal-body {
  padding: 0;
}
</style>
