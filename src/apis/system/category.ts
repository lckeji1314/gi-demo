import { getBaseApi } from '@/apis/base'

export interface LcStudyCategoryItem {
  id: number
  name: string
  sort?: number
  status?: 0 | 1
  can_modify_pwd?: 0 | 1
  can_view_log?: 0 | 1
  can_pause_order?: 0 | 1
  set_cycle?: 0 | 1
  set_score?: 0 | 1
  set_duration?: 0 | 1
}

/** 学习分类模块（system 路径） */
export const baseAPI = getBaseApi<LcStudyCategoryItem>({ baseUrl: '/system/category' })

export default baseAPI
