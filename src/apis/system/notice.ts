import { getBaseApi } from '@/apis/base'

export interface ListItem {
  id: number
  title: string
  content: string
  status: number
  is_top: number
  create_time?: string
  update_time?: string
}

/** 公告模块 */
export const baseAPI = getBaseApi<ListItem>({ baseUrl: '/system/notice' })
