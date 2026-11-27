<template>
  <Teleport to="body">
    <div
      class="turnstile-layer"
      :class="{ 'is-interactive': showInteractive }"
      :role="showInteractive ? 'dialog' : undefined"
      :aria-modal="showInteractive ? true : undefined"
      :aria-label="showInteractive ? '安全验证' : undefined"
      :aria-hidden="!showInteractive"
      :inert="!showInteractive"
      @keydown.esc.stop.prevent="emit('close')"
    >
      <div class="turnstile-captcha">
        <p v-if="showInteractive" class="turnstile-captcha__title">安全验证</p>
        <div ref="container" tabindex="-1" class="turnstile-captcha__widget"></div>
        <template v-if="showInteractive">
          <p role="status" aria-live="polite" class="turnstile-captcha__status">
            {{ verifying ? '正在确认验证结果…' : '请完成上方验证后继续' }}
          </p>
          <a-button type="text" long @click="emit('close')">取消</a-button>
        </template>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import type { TurnstileAPI } from '@/utils/turnstile'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { loadTurnstile } from '@/utils/turnstile'

const props = defineProps<{
  siteKey: string
  scene: 'login' | 'register' | 'forgotPassword'
  verifying: boolean
  /** 用户已提交、正在等待验证结果；仅此时展示交互浮层与错误提示 */
  waiting: boolean
  /** 递增即重新执行一次验证（预热的 token 已被消费时使用） */
  runId: number
}>()
const emit = defineEmits<{ verified: [token: string], error: [message: string], close: [] }>()
const container = ref<HTMLElement>()
const interactive = ref(false)
const showInteractive = computed(() => interactive.value && props.waiting)
let api: TurnstileAPI | undefined
let widgetId: string | undefined
let disposed = false
let generation = 0
let timeout: ReturnType<typeof setTimeout> | undefined
// 预热身阶段的超时放宽到 token 有效期内，用户还在输账号密码时不应判超时
const PREWARM_TTL_MS = 4 * 60 * 1000

function removeWidget() {
  if (widgetId !== undefined) api?.remove(widgetId)
  widgetId = undefined
}

function showError(message: string) {
  if (disposed) return
  clearTimeout(timeout)
  emit('error', message)
}

function armTimeout(milliseconds: number) {
  clearTimeout(timeout)
  timeout = setTimeout(() => showError('安全验证超时，请重新提交'), milliseconds)
}

// 静默重跑：预热阶段的失败、过期都不打扰用户，后台重新执行拿新 token
function restart() {
  if (disposed || widgetId === undefined) return
  clearTimeout(timeout)
  interactive.value = false
  try {
    api?.reset(widgetId)
    api?.execute(widgetId)
  } catch {
    // 引擎内部状态异常时忽略，用户提交时会重新初始化
  }
  armTimeout(PREWARM_TTL_MS)
}

async function initialize() {
  const version = ++generation
  armTimeout(props.waiting ? 30000 : PREWARM_TTL_MS)
  removeWidget()
  try {
    api = await loadTurnstile()
    if (disposed || version !== generation || !container.value) return
    widgetId = api.render(container.value, {
      'sitekey': props.siteKey,
      'action': props.scene,
      'theme': document.body.getAttribute('arco-theme') === 'dark' ? 'dark' : 'light',
      'size': 'flexible',
      'language': 'zh-CN',
      'retry': 'never',
      'appearance': 'interaction-only',
      'execution': 'execute',
      'response-field': false,
      'callback': (token) => {
        if (disposed || version !== generation) return
        clearTimeout(timeout)
        interactive.value = false
        emit('verified', token)
      },
      'before-interactive-callback': () => {
        if (disposed || version !== generation) return
        interactive.value = true
      },
      'after-interactive-callback': () => {
        if (disposed || version !== generation) return
        interactive.value = false
      },
      'unsupported-callback': () => { if (version === generation) showError('当前浏览器不支持安全验证，请更换浏览器后重试') },
      'error-callback': () => {
        if (version !== generation) return
        if (props.waiting) showError('安全验证未完成，请检查网络后重试')
        else restart()
      },
      'expired-callback': () => {
        if (version !== generation) return
        if (props.waiting) showError('安全验证已过期，请重新验证')
        else restart()
      },
      'timeout-callback': () => {
        if (version !== generation) return
        if (props.waiting) showError('安全验证超时，请重新验证')
        else restart()
      }
    })
    if (widgetId === undefined) throw new Error('Widget unavailable')
    api.execute(widgetId)
  } catch {
    showError('安全验证加载失败，请检查网络后重试')
  }
}

// 人工验证可能在预热时就已触发，计时和焦点从实际展示浮层时开始。
watch([() => props.waiting, interactive], ([isWaiting, isInteractive]) => {
  if (disposed) return
  armTimeout(isWaiting ? (isInteractive ? 120000 : 30000) : PREWARM_TTL_MS)
  if (!isWaiting || !isInteractive) return
  void nextTick(() => {
    if (!disposed && props.waiting && interactive.value) container.value?.focus()
  })
})

watch(() => props.runId, () => {
  if (disposed || widgetId === undefined) return
  restart()
})

onMounted(initialize)
onBeforeUnmount(() => {
  disposed = true
  clearTimeout(timeout)
  removeWidget()
})
</script>

<style scoped lang="scss">
.turnstile-layer {
  position: fixed;
  inset: 0;
  z-index: 1100;
  box-sizing: border-box;
  display: flex;
  visibility: hidden;
  align-items: center;
  justify-content: center;
  padding: 16px;
  pointer-events: none;
  opacity: 0;

  &.is-interactive {
    visibility: visible;
    pointer-events: auto;
    background: rgb(0 0 0 / 45%);
    opacity: 1;
  }
}

.is-interactive .turnstile-captcha {
  box-sizing: border-box;
  width: 100%;
  max-width: 342px;
  padding: 16px 12px;
  color: var(--color-text-1);
  background: var(--color-bg-popup);
  border-radius: 8px;
}

.turnstile-captcha {
  &__title {
    margin: 0 0 16px;
    font-size: 16px;
    font-weight: 600;
  }

  &__status {
    margin: 12px 0;
    font-size: 13px;
    color: var(--color-text-2);
  }
}

@media (width <= 360px) {
  .turnstile-layer {
    padding: 8px;
  }

  .is-interactive .turnstile-captcha {
    padding-right: 2px;
    padding-left: 2px;
  }
}
</style>
