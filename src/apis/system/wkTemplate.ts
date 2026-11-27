import { getBaseApi } from '@/apis/base'
// dryrun: use project's http helper to include auth/credentials
import http from '@/utils/http'

export interface WkTplItem {
  id: number
  hid: string
  action: string
  method: string
  path: string
  encode: string
  timeout_ms?: number
  enabled?: boolean
  params_json?: string
  headers_json?: string
  resp_map_json?: string
}

export const baseAPI = getBaseApi<WkTplItem>({ baseUrl: '/system/wk/tpl' })
export function dryrun(params: { id: number, huoyuan_id?: number, input?: Record<string, any> }) {
  return http.post('/system/wk/tpl/dryrun', params)
}
