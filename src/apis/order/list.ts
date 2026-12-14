import { getBaseApi } from '@/apis/base'
import http from '@/utils/http'

export interface OrderItem {
  oid: string
  uid: number
  cid?: number
  ptname?: string
  school?: string
  user?: string
  pass?: string
  kcname?: string
  cost?: string
  addtime?: string
  status?: string
  dockstatus?: string
  process?: string | number
  remarks?: string
  kcid?: string
  examStartTime?: string
  examEndTime?: string
}

/** 订单列表模块 */
export const baseAPI = getBaseApi<OrderItem>({ baseUrl: '/order/list' })

// 处理单个订单
export function processOrder(oid: string | number) {
  return http.post<boolean>(`/order/list/process`, { oid })
}

// 批量处理订单
export function batchProcessOrder(oids: (string | number)[]) {
  return http.post<boolean>(`/order/list/batchProcess`, { oids })
}

// 更新进度
export function updateOrderProgress(oid: string | number) {
  return http.post<boolean>(`/order/list/updateProgress`, { oid })
}

// 批量更新进度
export function batchUpdateProgress(oids: (string | number)[]) {
  return http.post<boolean>(`/order/list/batchUpdateProgress`, { oids })
}

// 订单补刷
export function refreshOrder(oid: string | number) {
  return http.post<boolean>(`/order/list/refresh`, { oid })
}

// 转为秒刷（仅 cid=22 的订单）
export function convertSecondBrush(oid: string | number) {
  return http.post(`/order/list/convertSecondBrush`, { oid })
}

// 售后反馈
export interface FeedbackParams {
  oid: string | number
  title: string
  content: string
  images?: string[]
}

export function submitFeedback(params: FeedbackParams) {
  return http.post<boolean>(`/order/list/feedback`, params)
}

// 暂停订单
export function pauseOrder(oid: string | number) {
  return http.post(`/order/list/pause`, { oid })
}

// 修改密码
export function updatePassword(oid: string | number, newPassword: string) {
  return http.post(`/order/list/updatePassword`, { oid, password: newPassword })
}

// 查询订单日志
export interface LogItem {
  id: string
  uid: string
  oid: string
  type: string
  text: string
  addtime: string
}

export function queryLog(oid: string | number) {
  return http.post(`/order/list/queryLog`, { oid })
}

// 重设周期
export function resetCycle(oid: string | number, cycle: string | number) {
  return http.post('/order/list/resetCycle', { oid, cycle })
}

// 重设分数
export function resetScore(oid: string | number, score: string | number) {
  return http.post('/order/list/resetScore', { oid, score })
}

// 重设时长
export function resetDuration(oid: string | number, duration: string | number) {
  return http.post('/order/list/resetDuration', { oid, duration })
}

// 批量补刷订单
export function batchRefreshOrder(oids: (string | number)[]) {
  return http.post<{ total: number, submitted: boolean }>(`/order/list/batch_refresh`, { oids })
}

// 批量导入补刷
export interface BatchImportRefreshResult {
  total: number
  success_count: number
  fail_count: number
  submitted: boolean
  details: Array<{
    school: string
    user: string
    pass: string
    kcname: string
    oid: string
    found: boolean
    reason: string
  }>
}

export function batchImportRefresh(mode: string, rows: string[][]) {
  return http.post<BatchImportRefreshResult>(`/order/list/batchImportRefresh`, { mode, rows })
}

// 批量同步订单
export function batchSyncOrder(oids: (string | number)[]) {
  return http.post<{ total: number, submitted: boolean }>(`/order/list/batch_sync`, { oids })
}

// 批量退款（仅管理员）
export interface BatchRefundResult {
  total: number
  success_count: number
  fail_count: number
  details: Array<{ oid: string, success: boolean, message: string }>
}

export function batchRefundOrder(oids: (string | number)[], ticketId?: string) {
  return http.post<BatchRefundResult>(`/order/list/batchRefund`, { oids: oids.map(String), ticket_id: ticketId })
}

// ==================== 龙龙订单修改 ====================

// 商品可修改备注项的结构
export interface RemarkField {
  type: string
  label: string
  value: string
  options?: string[]
  multiple?: boolean
  required?: boolean
}

// 改单弹窗初始化信息
export interface OrderEditInfo {
  cid: number
  yid: string
  ddremark: Record<string, any>
  remarks: string
  can_modify_pwd?: number
}

// 获取改单弹窗所需信息（商品备注结构 + 当前 ddremark + yid + 是否可改密）
export function getOrderEditInfo(oid: string) {
  return http.get<OrderEditInfo>(`/order/list/orderEditInfo`, { oid })
}

// 改单参数：remarks/city/config 缺省或 null=不改，""=清空；password 空=不改
export interface EditOrderParams {
  oid: string
  remarks?: string | null
  city?: string | null
  config?: string | null
  password?: string
  autoReorder: boolean
}

export function editOrder(params: EditOrderParams) {
  return http.post(`/order/list/editOrder`, params)
}

// 补录 yid 并设置订单为成功
export function updateYidAndSuccess(oid: string, yid: string) {
  return http.post(`/order/list/updateYidAndSuccess`, { oid, yid })
}

// 获取简化商品列表（用于筛选）
export function getSimpleList() {
  return http.get<Array<{ cid: number, name: string }>>('/order/list/simpleList')
}

// 批量删除订单
export function batchDeleteOrders(oids: (string | number)[]) {
  return http.post<boolean>('/order/list/batchDelete', { oids })
}

// 批量修改订单状态
export function batchUpdateStatus(oids: (string | number)[], status: string) {
  return http.post('/order/list/updateStatus', { oids, status })
}

// 批量修改处理状态
export function batchUpdateDockStatus(oids: (string | number)[], dockstatus: number) {
  return http.post('/order/list/updateDockStatus', { oids, dockstatus })
}

export default baseAPI
