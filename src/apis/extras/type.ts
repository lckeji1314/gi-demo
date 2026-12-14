/** 系统日志列表项 */
export interface SystemLogItem {
  id: number
  title: string
  content: string
  operation_time: string
  consume_amount: number
  remaining_amount: number
  uid: number
}

/** 系统日志查询参数 */
export interface SystemLogParams {
  page?: number
  pageSize?: number
  title?: string
  content?: string
  uid?: number
  operationTime?: string
}

/** 系统日志分页响应 */
export interface SystemLogResponse {
  records: SystemLogItem[]
  total: number
  page: number
  pageSize: number
}

/** 近期变动列表项 */
export type ProductDynamicType = 'new' | 'price_up' | 'price_down' | 'rename' | 'content' | 'offline'

export interface RecentUpdateItem {
  cid: number
  name: string
  change_type: ProductDynamicType
  category_id: number
  created_at: string
  old_value?: string
  new_value?: string
  user_price?: number
  is_pledge?: boolean
}

/** 项目动态查询参数 */
export interface RecentUpdateParams {
  page?: number
  pageSize?: number
  type?: ProductDynamicType | ''
}

/** 近期变动分页响应 */
export interface RecentUpdateResponse {
  records: RecentUpdateItem[]
  total: number
  page: number
  pageSize: number
}

/** 工单项 */
export interface TicketItem {
  id: string
  uid?: string
  order_id: string
  super_order_id?: string
  account: string
  password: string
  course_name: string
  order_status: string
  /** 仅管理员且订单与工单归属一致时返回。4 为本地取消或退款终态。 */
  order_dockstatus?: string
  remarks: string
  order_exists: boolean
  title: string
  content: string
  answer: string
  status: 0 | 1 // 0-待回复 1-已回复
  created_at: string
}

/** 工单列表查询参数 */
export interface TicketListParams {
  page?: number
  pageSize?: number
  status?: '' | '0' | '1' // ""-全部 "0"-待回复 "1"-已回复
  keyword?: string // 搜索标题/订单号/内容
}

/** 工单列表分页响应 */
export interface TicketListResponse {
  records: TicketItem[]
  total: number
  page: number
  pageSize: number
}

/** 回复工单请求 */
export interface ReplyTicketParams {
  id: string
  reply: string
}

/** 价格说明列表项 */
export interface PriceDescriptionItem {
  id: number
  category_id: number
  name: string
  content: string
  price: number
}

/** 价格说明查询参数 */
export interface PriceDescriptionParams {
  page?: number
  pageSize?: number
  keyword?: string
  category_id?: number
}

/** 价格说明分页响应 */
export interface PriceDescriptionResponse {
  records: PriceDescriptionItem[]
  total: number
  page: number
  pageSize: number
}

/** 对接插件列表项 */
export interface DockPluginItem {
  id: number
  name: string
  description: string
  updateTime: string
  originalName?: string
  fileName?: string
  fileSize?: number
  downloadUrl?: string
  updatedAt: string
}

/** 对接插件列表响应 */
export interface DockPluginResponse {
  records: DockPluginItem[]
  total: number
  canDownload: boolean
  downloadMessage: string
}

/** 分类列表项 */
export interface CategoryItem {
  id: number
  name: string
  status?: number
  sort?: number
}

/** 分类查询参数 */
export interface CategoryParams {
  status?: number
}

/** 分类列表响应 */
export type CategoryResponse = ApiRes<CategoryItem[]>
