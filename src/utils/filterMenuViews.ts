import { isExternal } from './validate.ts'

interface MenuView {
  path: string
  component?: string
  redirect?: string
  children?: MenuView[]
}

function containsPath(menus: MenuView[], path: string): boolean {
  return menus.some((menu) => menu.path === path || containsPath(menu.children || [], path))
}

/** 排除已删除的本地页面及因此变空的目录，保留有效页面和外链。 */
export function filterMenuViews<T extends MenuView>(menus: T[], hasView: (view: string) => boolean): T[] {
  return menus.flatMap((item) => {
    const external = isExternal(item.path) || isExternal(item.component || '')
    const container = !item.component || item.component === 'Layout' || item.component === 'ParentView'
    if (!external && !container && !hasView(item.component!)) return []

    const children = item.children && filterMenuViews(item.children, hasView)
    if (!external && container && item.children?.length && !children?.length) return []

    let redirect = item.redirect
    if (redirect && containsPath(item.children || [], redirect) && !containsPath(children || [], redirect)) {
      redirect = children?.[0]?.path
    }

    return [{ ...item, children, redirect }]
  })
}
