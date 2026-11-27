import { onBeforeUnmount, ref } from 'vue'

const WATERMARK_ID = 'gi-admin-watermark'

export function useWatermark() {
  let observer: MutationObserver | null = null
  const isShow = ref(false)

  const isBrowser = typeof document !== 'undefined'

  const createWatermarkUrl = (text: string): string => {
    if (!isBrowser) return ''
    const canvas = document.createElement('canvas')
    canvas.width = 200
    canvas.height = 120
    const ctx = canvas.getContext('2d')
    if (ctx) {
      ctx.rotate((-15 * Math.PI) / 180)
      ctx.font = '16px "Microsoft YaHei", "PingFang SC", sans-serif'
      const isDark = document.body.getAttribute('arco-theme') === 'dark'
      ctx.fillStyle = isDark ? 'rgba(220, 220, 220, 0.55)' : 'rgba(120, 120, 120, 0.55)'
      ctx.textAlign = 'left'
      ctx.textBaseline = 'middle'
      ctx.fillText(text, 5, 60)
    }
    return canvas.toDataURL('image/png')
  }

  const setWatermark = (text: string) => {
    if (!isBrowser) return
    isShow.value = true
    let div = document.getElementById(WATERMARK_ID)
    const url = createWatermarkUrl(text)

    if (!div) {
      div = document.createElement('div')
      div.id = WATERMARK_ID
      div.style.pointerEvents = 'none'
      div.style.top = '0'
      div.style.left = '0'
      div.style.position = 'fixed'
      div.style.zIndex = '9999'
      div.style.width = '100%'
      div.style.height = '100%'
      document.body.appendChild(div)
    }
    div.style.backgroundImage = `url(${url})`
    div.style.backgroundRepeat = 'repeat'
    div.style.backgroundPosition = 'left top'

    if (!observer) {
      observer = new MutationObserver((mutations) => {
        if (!isShow.value) return
        const isRemoved = mutations.some((m) =>
          Array.from(m.removedNodes).some((node) => (node as HTMLElement).id === WATERMARK_ID)
        )
        const isThemeChanged = mutations.some(
          (m) => m.target === document.body && m.attributeName === 'arco-theme'
        )
        const isModified = mutations.some((m) => m.target === div)
        if (isRemoved || isModified || isThemeChanged) {
          observer?.disconnect()
          observer = null
          setWatermark(text)
        }
      })
      observer.observe(document.body, {
        childList: true,
        attributes: true,
        attributeFilter: ['arco-theme'],
        subtree: true
      })
    }
  }

  const clearWatermark = () => {
    if (!isBrowser) return
    isShow.value = false
    const div = document.getElementById(WATERMARK_ID)
    if (div) document.body.removeChild(div)
    if (observer) {
      observer.disconnect()
      observer = null
    }
  }

  onBeforeUnmount(() => {
    clearWatermark()
  })

  return { setWatermark, clearWatermark }
}
