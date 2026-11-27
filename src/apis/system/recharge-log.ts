import http from '@/utils/http'

export interface RechargeLogItem {
  id: number
  out_trade_no: string
  uid: number
  money: string
  name: string
  type: string
  status: number
  trade_no: string
  bonus_amount: string
  rule_desc: string
  created_at: string
  paid_at: string
}

export interface RechargeLogQuery {
  out_trade_no?: string
  uid?: string
  type?: string
  status?: string
  page?: number
  page_size?: number
}

export interface RechargeLogResponse {
  records: RechargeLogItem[]
  total: number
}

/** 获取充值日志列表 */
export const getRechargeLogList = (params: RechargeLogQuery) => {
  return http.get<RechargeLogResponse>('/system/recharge-log', params)
}

/** 手动回调（给用户到账） */
export const manualRechargeCallback = (outTradeNo: string) => {
  return http.post<{ success: boolean, message: string }>('/system/recharge-log/callback', { out_trade_no: outTradeNo })
}
