export interface TurnstileOptions {
  'sitekey': string
  'action': string
  'theme': 'auto' | 'light' | 'dark'
  'size': 'flexible'
  'language': string
  'retry': 'never'
  'appearance': 'interaction-only'
  'execution': 'execute'
  'response-field': false
  'callback': (token: string) => void
  'error-callback': () => void
  'expired-callback': () => void
  'timeout-callback': () => void
  'before-interactive-callback': () => void
  'after-interactive-callback': () => void
  'unsupported-callback': () => void
}

export interface TurnstileAPI {
  render: (container: HTMLElement, options: TurnstileOptions) => string | undefined
  reset: (widgetId: string) => void
  execute: (widgetId: string) => void
  remove: (widgetId: string) => void
}

declare global {
  interface Window {
    turnstile?: TurnstileAPI
  }
}

const scriptURL = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
let scriptPromise: Promise<TurnstileAPI> | undefined

export function loadTurnstile(): Promise<TurnstileAPI> {
  if (window.turnstile) return Promise.resolve(window.turnstile)
  if (scriptPromise) return scriptPromise

  scriptPromise = new Promise<TurnstileAPI>((resolve, reject) => {
    const existing = document.querySelector<HTMLScriptElement>(`script[src="${scriptURL}"]`)
    const script = existing ?? document.createElement('script')
    const timer = window.setTimeout(() => fail(), 15000)

    function cleanup() {
      window.clearTimeout(timer)
      script.removeEventListener('load', loaded)
      script.removeEventListener('error', fail)
    }

    function fail() {
      cleanup()
      script.remove()
      reject(new Error('安全验证加载失败，请检查网络后重试'))
    }

    function loaded() {
      if (!window.turnstile) {
        fail()
        return
      }
      cleanup()
      resolve(window.turnstile)
    }

    script.addEventListener('load', loaded, { once: true })
    script.addEventListener('error', fail, { once: true })
    if (!existing) {
      script.src = scriptURL
      script.async = true
      script.defer = true
      document.head.appendChild(script)
    }
  }).catch((error: unknown) => {
    scriptPromise = undefined
    throw error
  })
  return scriptPromise
}
