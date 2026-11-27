import { getBaseApi } from '@/apis/base'

export interface NoCourseSubmitItem {
  id: number
  name: string
  productCode: string
  price: string
  studentName: string
  studentId: string
  quantity: number
  category: string
  remark?: string
  status: 0 | 1
  urgent?: 0 | 1
  submitTime?: string
}

/** 无查提交模块（order 路径） */
export const baseAPI = getBaseApi<NoCourseSubmitItem>({ baseUrl: '/order/no-course-submit' })

export default baseAPI
