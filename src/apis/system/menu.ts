import { getBaseApi } from '@/apis/base'

export interface ListItem {
  activeMenu: string
  alwaysShow: boolean
  breadcrumb: boolean
  children: ListItem[]
  component: string
  hidden: boolean
  icon: string
  svgIcon?: string
  id: string
  keepAlive: boolean
  parentId: string
  path: string
  permission: string
  redirect: string
  roles: string[]
  showInTabs: boolean
  sort: number
  status: Status
  title: string
  type: 1 | 2 | 3
  affix: boolean
  disabled?: boolean
}

/** 菜单模块 */
export type MenuDeleteParams = { ids: string[] }
export const baseAPI = getBaseApi<ListItem, { DeleteParams: { ids: string[] } }>({ baseUrl: '/system/menu' })
