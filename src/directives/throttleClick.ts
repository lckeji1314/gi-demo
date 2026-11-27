import type { Directive, DirectiveBinding } from 'vue'

interface ThrottleEl extends HTMLElement {
  _throttleTimer?: ReturnType<typeof setTimeout>
  _throttleHandler?: (e: MouseEvent) => void
  _originalCursor?: string
}

/**
 * v-throttle-click 指令
 * 点击后在指定时间内禁止再次点击，并显示禁用样式
 * 用法：v-throttle-click 或 v-throttle-click="1500"（毫秒）
 */
const throttleClick: Directive = {
  mounted(el: ThrottleEl, binding: DirectiveBinding) {
    const delay = Number(binding.value) || 1000

    el._throttleHandler = (e: MouseEvent) => {
      if (el.dataset.throttling === 'true') {
        e.stopImmediatePropagation()
        e.preventDefault()
        return
      }

      el.dataset.throttling = 'true'
      el._originalCursor = el.style.cursor
      el.style.cursor = 'not-allowed'
      el.style.opacity = '0.6'
      el.style.pointerEvents = 'none'

      el._throttleTimer = setTimeout(() => {
        el.dataset.throttling = 'false'
        el.style.cursor = el._originalCursor || ''
        el.style.opacity = ''
        el.style.pointerEvents = ''
      }, delay)
    }

    el.addEventListener('click', el._throttleHandler, true)
  },

  beforeUnmount(el: ThrottleEl) {
    if (el._throttleHandler) {
      el.removeEventListener('click', el._throttleHandler, true)
    }
    if (el._throttleTimer) {
      clearTimeout(el._throttleTimer)
    }
  }
}

export default throttleClick
