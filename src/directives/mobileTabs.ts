import type { Directive } from 'vue'

interface MobileTabsElement extends HTMLElement {
  _mobileTabsCleanup?: () => void
}

const getTabsRoot = (el: HTMLElement): HTMLElement | null => {
  if (el.matches('.arco-tabs')) return el
  return el.querySelector<HTMLElement>('.arco-tabs')
}

const getScroller = (root: HTMLElement): HTMLElement | null => {
  return root.querySelector<HTMLElement>('.arco-tabs-nav-tab')
}

const isMobileViewport = () => typeof window !== 'undefined'
  && window.matchMedia('(max-width: 768px)').matches

/**
 * Arco keeps tab overflow in a translated list. On mobile we use native touch
 * scrolling, so restore the native position after Arco handles a tab click.
 */
const mobileTabs: Directive<HTMLElement> = {
  mounted(el: MobileTabsElement) {
    const root = getTabsRoot(el)
    if (!root) return

    const handleClick = (event: MouseEvent) => {
      if (!isMobileViewport()) return

      const target = event.target
      if (!(target instanceof Element)) return

      const tab = target.closest('.arco-tabs-tab')
      if (!tab || !root.contains(tab)) return
      if (tab.closest('.arco-tabs') !== root) return

      const scroller = getScroller(root)
      if (!scroller || scroller.scrollWidth <= scroller.clientWidth) return

      const scrollLeft = scroller.scrollLeft
      if (scrollLeft <= 0) return

      const restore = () => {
        if (!root.isConnected) return
        const currentScroller = getScroller(root)
        // Arco resets the native scroller to zero before applying its own
        // translated-list offset. Do not override an intentional scroll
        // performed by the page's active-tab positioning logic.
        if (!currentScroller || currentScroller.scrollLeft > 1) return

        const activeTab = root.querySelector<HTMLElement>('.arco-tabs-tab-active')
        const maxScrollLeft = Math.max(0, currentScroller.scrollWidth - currentScroller.clientWidth)
        let targetLeft = Math.min(scrollLeft, maxScrollLeft)

        if (activeTab) {
          const tabLeft = activeTab.offsetLeft
          const tabRight = tabLeft + activeTab.offsetWidth
          if (tabLeft < targetLeft) targetLeft = tabLeft
          else if (tabRight > targetLeft + currentScroller.clientWidth) targetLeft = tabRight - currentScroller.clientWidth
        }

        currentScroller.scrollLeft = Math.max(0, Math.min(targetLeft, maxScrollLeft))
      }

      // Arco resets scrollLeft before applying its translated-list offset.
      requestAnimationFrame(() => {
        restore()
        requestAnimationFrame(() => {
          restore()
          window.setTimeout(restore, 0)
        })
      })
    }

    root.addEventListener('click', handleClick, true)
    el._mobileTabsCleanup = () => root.removeEventListener('click', handleClick, true)
  },

  beforeUnmount(el: MobileTabsElement) {
    el._mobileTabsCleanup?.()
    delete el._mobileTabsCleanup
  }
}

export default mobileTabs
