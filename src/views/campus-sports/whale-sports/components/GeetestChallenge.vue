<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'

type GeetestParams = Record<string, any>
type GeetestValidateResult = Record<string, any> | false

interface GeetestCaptcha {
  appendTo: (container: HTMLElement | string) => void
  onReady: (callback: () => void) => GeetestCaptcha
  onSuccess: (callback: () => void) => GeetestCaptcha
  onError: (callback: (error?: unknown) => void) => GeetestCaptcha
  getValidate: () => GeetestValidateResult
  destroy: () => void
}

type InitGeetest = (
  params: GeetestParams,
  callback: (captcha: GeetestCaptcha) => void
) => void

declare global {
  interface Window {
    initGeetest?: InitGeetest
  }
}

defineOptions({ name: 'GeetestChallenge' })
const props = defineProps<{
  params: GeetestParams
}>()
const emit = defineEmits<{
  success: [validate: GeetestValidateResult]
}>()
const GEETEST_SCRIPT_URL = 'https://static.geetest.com/static/tools/gt.js'
const GEETEST_LOAD_STATE = 'geetestV3LoadState'

let geetestScriptPromise: Promise<void> | null = null

const containerRef = ref<HTMLDivElement>()
const captchaRef = shallowRef<GeetestCaptcha>()
const loading = ref(true)
const errorMessage = ref('')

let unmounted = false

function loadGeetestScript(): Promise<void> {
  if (typeof window.initGeetest === 'function') return Promise.resolve()
  if (geetestScriptPromise) return geetestScriptPromise

  geetestScriptPromise = new Promise((resolve, reject) => {
    let existingScript = document.querySelector<HTMLScriptElement>(
      `script[src="${GEETEST_SCRIPT_URL}"]`
    )
    if (existingScript && ['error', 'loaded'].includes(existingScript.dataset[GEETEST_LOAD_STATE] || '')) {
      existingScript.remove()
      existingScript = null
    }
    const script = existingScript ?? document.createElement('script')

    function cleanup() {
      script.removeEventListener('load', handleLoad)
      script.removeEventListener('error', handleError)
    }

    function handleLoad() {
      cleanup()
      script.dataset[GEETEST_LOAD_STATE] = 'loaded'

      if (typeof window.initGeetest === 'function') {
        resolve()
        return
      }

      script.remove()
      geetestScriptPromise = null
      reject(new Error('极验客户端未正确初始化'))
    }

    function handleError() {
      cleanup()
      script.dataset[GEETEST_LOAD_STATE] = 'error'
      script.remove()
      geetestScriptPromise = null
      reject(new Error('极验客户端加载失败'))
    }

    script.addEventListener('load', handleLoad, { once: true })
    script.addEventListener('error', handleError, { once: true })

    if (!existingScript) {
      script.src = GEETEST_SCRIPT_URL
      script.async = true
      script.dataset[GEETEST_LOAD_STATE] = 'loading'
      document.head.appendChild(script)
    }
  })

  return geetestScriptPromise
}

function destroyCaptcha() {
  if (!captchaRef.value) return

  captchaRef.value.destroy()
  captchaRef.value = undefined
}

function showError(message: string) {
  if (unmounted) return

  loading.value = false
  errorMessage.value = message
  destroyCaptcha()
}

async function initializeGeetest() {
  loading.value = true
  errorMessage.value = ''

  try {
    await loadGeetestScript()

    if (unmounted) return
    if (!containerRef.value || typeof window.initGeetest !== 'function') {
      throw new Error('极验客户端不可用')
    }

    window.initGeetest(
      {
        offline: false,
        new_captcha: true,
        product: 'popup',
        ...props.params
      },
      (captcha) => {
        if (unmounted) {
          captcha.destroy()
          return
        }

        try {
          captchaRef.value = captcha
          captcha.appendTo(containerRef.value!)
          captcha.onReady(() => {
            if (!unmounted) loading.value = false
          })
          captcha.onSuccess(() => {
            if (!unmounted) emit('success', captcha.getValidate())
          })
          captcha.onError(() => {
            showError('验证码加载失败，请稍后重试')
          })
        } catch {
          showError('验证码初始化失败，请刷新页面后重试')
        }
      }
    )
  } catch {
    showError('验证码资源加载失败，请检查网络后重试')
  }
}

onMounted(initializeGeetest)

onBeforeUnmount(() => {
  unmounted = true
  destroyCaptcha()
})
</script>

<template>
  <div class="geetest-challenge">
    <div
      v-show="!errorMessage"
      class="geetest-challenge__stage"
      :aria-busy="loading"
    >
      <div ref="containerRef" class="geetest-challenge__container"></div>
      <div
        v-if="loading"
        class="geetest-challenge__loading"
        role="status"
        aria-live="polite"
      >
        <a-spin :size="20" />
        <span>验证码加载中...</span>
      </div>
    </div>

    <a-alert
      v-if="errorMessage"
      type="error"
      show-icon
      :closable="false"
      role="alert"
    >
      {{ errorMessage }}
    </a-alert>
  </div>
</template>

<style scoped lang="less">
.geetest-challenge {
  width: 100%;
}

.geetest-challenge__stage {
  position: relative;
  width: 100%;
  min-height: 44px;
}

.geetest-challenge__container {
  width: 100%;
  min-height: 44px;
}

.geetest-challenge__loading {
  position: absolute;
  inset: 0;
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: center;
  min-height: 44px;
  color: var(--color-text-2);
  background: var(--color-bg-2);
}

.geetest-challenge__container :deep(.geetest_holder) {
  margin: 0 auto;
}
</style>
