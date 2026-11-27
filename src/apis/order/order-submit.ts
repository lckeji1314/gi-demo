import { getBaseApi } from '@/apis/base'

export interface OrderSubmitItem {
  id: number
  orderNo: string
  orderType: string
  totalAmount: string
  studentName: string
  studentId: string
  contactPhone: string
  contactEmail?: string
  remark?: string
  status: 0 | 1
  urgent?: 0 | 1
  submitTime?: string
}

/** 订单提交模块（order 路径） */
export const baseAPI = getBaseApi<OrderSubmitItem>({ baseUrl: '/order/order-submit' })

export default baseAPI
