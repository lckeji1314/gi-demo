import type * as T from './type'
import http from '@/utils/http'

export type * from './type'

/** 获取充值页面完整信息（包含自己和上级信息） */
export const getRechargeInfo = () => {
  return http.get<T.RechargeInfo>('/recharge/info')
}

/** 获取充值赠送规则详情 */
export const getBonusRules = (paymentMethod?: string) => {
  return http.get<T.BonusRules>('/recharge/bonus-rules', paymentMethod ? { paymentMethod } : undefined)
}

export const getRechargeOrders = (params: { page: number, pageSize: number }) => {
  return http.get<T.RechargeOrderList>('/recharge/orders', params)
}

export const repairRechargeOrder = (outTradeNo: string) => {
  return http.post<{ paid: boolean }>('/recharge/repair', { out_trade_no: outTradeNo })
}
