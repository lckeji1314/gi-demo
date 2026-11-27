import { getBaseApi } from '@/apis/base'

import http from '@/utils/http'

export interface ListItem {
  id: number
  addprice: number
  sort: number
  name: string
  money: number
  addkf: number
  xgkf: number
  status: number
}

/** 等级配置模块 */
export const baseAPI = getBaseApi<ListItem>({ baseUrl: '/system/grade' })

/** 专用：用户管理页面使用的仅返回上架等级 */
export function getLis(params?: object) {
  return http.get('/agent/user/getgradeList', params)
}
