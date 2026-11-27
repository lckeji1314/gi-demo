import { getBaseApi } from '@/apis/base'
import http from '@/utils/http'

export interface LcStudtClassItem {
  cid: number
  sort: number
  name: string
  getnoun: string
  noun: string
  price: string
  queryplat: string
  docking: string
  yunsuan: string
  content: string
  addtime: string
  status: number
  fenlei: string
  remarks: string
  nochake: number
  can_modify_pwd: number
  can_view_log: number
  can_pause_order: number
  set_cycle: number
  set_score: number
  set_duration: number
  // 前端表单辅助字段
  fenlei_id?: number
  queryplat_id?: string
  docking_id?: string
}

/** 网课商品模块（system 路径） */
export const baseAPI = getBaseApi<LcStudtClassItem>({ baseUrl: '/system/class' })

export interface ClassQuickUpdateItem {
  cid: number
  name?: string
  price?: string
  status?: 0 | 1
}

export const classAPI = {
  quickUpdate(items: ClassQuickUpdateItem[]) {
    return http.post<{ affected: number }>('/system/class/quickUpdate', { items })
  },
  toggleFields(params: { ids: number[], field: string, value: number }) {
    return http.post('/system/class/toggleFields', params)
  }
}

export default baseAPI
