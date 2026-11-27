import type { RouteRecordRaw } from 'vue-router'
import { computed } from 'vue'
import { eachTree } from 'xe-utils'
import { useRouteListener } from '@/hooks'
import { useRouteStore } from '@/stores'
import { filterTree } from '@/utils'
import { isExternal } from '@/utils/validate'

export interface MobileMenuItem {
  title: string
  path: string
  icon?: string
  children?: MobileMenuItem[]
  fullPath?: string
}

/**
 * 移动端菜单 Hooks
 * 从桌面端菜单逻辑中提取，专为移动端 Vant 组件适配
 */
export function useMobileMenu() {
  const router = useRouter()
  const routeStore = useRouteStore()
  const { listenerRouteChange } = useRouteListener()

  /**
   * 扁平化菜单列表（用于 Tabbar 导航）
   * 仅包含叶子节点（无子菜单的菜单项）
   */
  const flatMenuList = computed<MobileMenuItem[]>(() => {
    const cloneRoutes = JSON.parse(JSON.stringify(routeStore.routes)) as RouteRecordRaw[]
    const showMenuList = filterTree(
      cloneRoutes,
      (i) => i.meta?.hidden === false && (i.meta?.status === undefined || i.meta?.status === 1)
    ) as RouteRecordRaw[]

    const result: MobileMenuItem[] = []
    eachTree(showMenuList, (i) => {
      if (i.children && i.children.length > 0) {
        if (i.meta?.alwaysShow !== true) {
          i.children.forEach((child) => {
            if (!child.meta?.hidden) {
              result.push({
                title: String(child.meta?.title || i.meta?.title || ''),
                path: child.path,
                icon: String(child.meta?.icon || i.meta?.icon || ''),
                fullPath: child.path.startsWith('/') ? child.path : `${i.path}/${child.path}`
              })
            }
          })
        } else {
          i.children.forEach((child) => {
            if (!child.meta?.hidden) {
              result.push({
                title: String(child.meta?.title || i.meta?.title || ''),
                path: child.path,
                icon: String(child.meta?.icon || i.meta?.icon || ''),
                fullPath: child.path.startsWith('/') ? child.path : `${i.path}/${child.path}`
              })
            }
          })
        }
      } else {
        result.push({
          title: String(i.meta?.title || ''),
          path: i.path,
          icon: String(i.meta?.icon || ''),
          fullPath: i.path
        })
      }
    })
    return result
  })

  const selectedKeys = ref<string[]>([])

  function handleMenuItemClick(path: string) {
    if (isExternal(path)) {
      window.open(path)
      return
    }
    const fullPath = path.startsWith('/') ? path : `/${path}`
    selectedKeys.value = [fullPath]
    router.push({ path: fullPath })
  }

  listenerRouteChange(({ to }) => {
    if (to?.meta?.activeMenu) {
      selectedKeys.value = [to.meta.activeMenu]
      return
    }
    selectedKeys.value = [to.path]
  })

  return {
    flatMenuList,
    selectedKeys,
    handleMenuItemClick
  }
}
