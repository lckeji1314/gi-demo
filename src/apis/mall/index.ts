/**
 * @file 用户商城 API 接口
 */

import type {
  MallConfig,
  UnpaidOrderAuditPayload,
  UnpaidOrderDeletePayload,
  UnpaidOrderItem,
  UnpaidOrderListParams,
  UserClassAddPayload,
  UserClassItem,
  UserClassListParams,
  UserClassUpdatePayload
} from './type'
import type { AxiosRequestConfig } from 'axios'
import http from '@/utils/http'

export const mallAPI = {
  // ========== 商城配置 ==========
  /** 获取商城配置 */
  getConfig() {
    return http.get<MallConfig>('/mall/config/get')
  },

  /** 保存商城配置 */
  saveConfig(data: Partial<MallConfig>, config?: AxiosRequestConfig) {
    return http.post('/mall/config/save', data, config)
  },

  // ========== 用户课程关联 ==========
  /** 获取课程列表（关联 lc_study_user_class + 缓存查 class 表的 name） */
  getUserClassList(params?: UserClassListParams) {
    return http.get<{ records: UserClassItem[], total: number }>('/mall/user_class/list', {
      keyword: params?.keyword || undefined,
      status: params?.status,
      page: params?.page,
      pageSize: params?.pageSize
    })
  },

  /** 新增课程 */
  addUserClass(data: UserClassAddPayload) {
    return http.post('/mall/user_class/add', data)
  },

  /** 更新课程 */
  updateUserClass(data: UserClassUpdatePayload) {
    return http.post('/mall/user_class/update', data)
  },

  /** 删除课程 */
  deleteUserClass(ids: number[]) {
    return http.post('/mall/user_class/delete', { ids })
  },

  // ========== 未支付订单管理（type=1 且 dockstatus!=1）==========
  /** 获取未支付订单列表 */
  getUnpaidOrderList(params?: UnpaidOrderListParams) {
    return http.get<{ records: UnpaidOrderItem[], total: number }>('/mall/unpaid_order/list', {
      keyword: params?.keyword || undefined,
      page: params?.page,
      pageSize: params?.pageSize
    })
  },

  /** 审核订单（通过/拒绝） */
  auditUnpaidOrder(data: UnpaidOrderAuditPayload) {
    return http.post('/mall/unpaid_order/audit', data)
  },

  /** 删除未支付订单 */
  deleteUnpaidOrder(data: UnpaidOrderDeletePayload) {
    return http.post('/mall/unpaid_order/delete', data)
  }
}
