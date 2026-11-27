import http from '@/utils/http'

// ================================
// 运动世界/小步点订单相关类型
// ================================

// 订单状态
export type OrderStatus = 0 | 1 | 2 | 3 | 4 | 5

// 订单状态映射
export const ORDER_STATUS_MAP: Record<OrderStatus, { label: string, color: string }> = {
  0: { label: '处理失败', color: 'red' },
  1: { label: '等待处理', color: 'arcoblue' },
  2: { label: '下单成功', color: 'green' },
  3: { label: '待补扣', color: 'orange' },
  4: { label: '退款成功', color: 'red' },
  5: { label: '申请退款', color: 'magenta' }
}

// 跑步类型
export type RunType = 0 | 1 | 2 | 3

// 跑步类型映射
export const RUN_TYPE_MAP: Record<RunType, { label: string, color: string }> = {
  0: { label: '运动世界晨跑', color: 'green' },
  1: { label: '运动世界课外跑', color: 'arcoblue' },
  2: { label: '小步点课外跑', color: 'orange' },
  3: { label: '小步点晨跑', color: 'purple' }
}

// 跑步周天选项
export const WEEK_OPTIONS = [
  { label: '周一', value: 1 },
  { label: '周二', value: 2 },
  { label: '周三', value: 3 },
  { label: '周四', value: 4 },
  { label: '周五', value: 5 },
  { label: '周六', value: 6 },
  { label: '周日', value: 7 }
]

// 学校配置
export interface SchoolConfig {
  school_name: string
  price1: string | number // 运动世界课外跑
  price2: string | number // 运动世界晨跑
  price3: string | number // 小步点课外跑
  price4: string | number // 小步点晨跑
}

// 配置响应
export interface YdsjConfigResponse {
  ydsj: SchoolConfig[]
  announcement?: string
  base_price?: string | number
}

// 订单项
export interface YdsjOrderItem {
  id: number
  yid?: string
  uid?: number
  user: string
  pass?: string
  school: string
  run_type: RunType
  is_run: 0 | 1
  distance: string
  start_hour: string
  start_minute: string
  end_hour: string
  end_minute: string
  run_week: number[]
  status: OrderStatus
  remarks: string
  fees: string
  real_fees?: string
  refund_money?: string
  remote_status?: OrderStatus | string
  status_text?: string
  status_content?: string
  upstream_order_status?: string
  status_updated_at?: string
  progress_updated_at?: string
  can_manage?: boolean
  addtime: string
  info?: string // 最近保存的进度；详情接口另行标记实时性
  tmp_info?: string // 最近保存的操作记录
}

// 订单列表响应（兼容 useTable 的分页格式）
export interface YdsjOrderListResponse {
  records: YdsjOrderItem[]
  total: number
}

// 订单列表参数
export interface YdsjOrderListParams {
  page?: number
  pageSize?: number
  type?: string // 1:订单ID, 2:账号, 3:密码, 4:UID
  keywords?: string
  status?: OrderStatus
}

export interface YdsjOrderResult {
  id?: number
  order_id?: number
  msg?: string
  pending?: boolean
  order_ids?: number[]
  count?: number
}

export interface YdsjOrderDetail {
  id: number
  user: string
  run_type: RunType
  status: OrderStatus
  status_text: string
  status_content: string
  upstream_order_status: string
  fresh: boolean
  receipt_source: 'local' | 'cache' | 'realtime'
  status_updated_at: string
  progress_fresh: boolean
  progress_order_id: number
  progress_info: string
  cached_progress_info: string
  progress_source: 'realtime' | 'cache' | 'history' | 'unavailable'
  progress_updated_at: string
  detail_format: 'text'
  info: string
  tmp_info: string
  run_week: number[]
  is_run: 0 | 1
  remote_status?: OrderStatus | string
  msg?: string
}

// 添加订单参数
export interface YdsjAddOrderParams {
  user: string
  pass: string
  school: string
  run_type: RunType
  distance: string
  start_hour: string
  start_minute: string
  end_hour: string
  end_minute: string
  run_week: number[]
  remarks?: string
}

// 编辑订单参数
export interface YdsjEditOrderParams {
  id: number
  pass?: string
  run_week?: number[]
  is_run?: 0 | 1
}

// ================================
// API 函数
// ================================

// 获取学校列表及四类跑步价格
export function getYdsjConfig() {
  return http.get<YdsjConfigResponse>('/killer_sports/config')
}

// 获取订单列表
export function getYdsjOrderList(params: YdsjOrderListParams) {
  return http.get<YdsjOrderListResponse>('/killer_sports/order/list', params)
}

// 添加订单
export function addYdsjOrder(data: YdsjAddOrderParams) {
  return http.post<YdsjOrderResult>('/killer_sports/order/add', data)
}

// 编辑订单
export function editYdsjOrder(data: YdsjEditOrderParams) {
  return http.post<YdsjOrderResult>('/killer_sports/order/edit', data)
}

// 同步订单
export function syncYdsjOrder(orderId: number) {
  return http.post<YdsjOrderDetail>('/killer_sports/order/sync', { order_id: orderId })
}

export function getYdsjOrderStatuses(ids: number[], includeProgress = false, signal?: AbortSignal) {
  return http.post<YdsjOrderDetail[]>('/killer_sports/order/status', { ids, include_progress: includeProgress }, { silent: true, signal })
}

export function getYdsjOrderDetail(id: number, signal?: AbortSignal) {
  return http.get<YdsjOrderDetail>('/killer_sports/order/detail', { id }, { signal, silent: true })
}

// 申请退款（ydsj 订单退款）
export function refundYdsjOrder(id: number) {
  return http.post<YdsjOrderResult>('/killer_sports/order/refund', { id })
}

// 获取公告/工具箱配置
export function getYdsjToolsConfig() {
  return http.get<{ announcement: string, basePrice: number }>('/killer_sports/tools_config')
}

// 查价结果
export interface PriceInfo {
  price: string // 课外跑价格
  priceMorning: string // 晨跑价格
}

// 查询价格
export function querySchoolPrice(schoolName: string) {
  return http.get<PriceInfo[]>('/killer_sports/query_price', { school: schoolName })
}
