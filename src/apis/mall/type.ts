/**
 * @file 商城模块类型定义
 */

/** 商城基本信息（存储于 lc_study_user.touristdata JSON） */
export interface MallBasic {
  mall_name: string
  mall_notice: string
  /** 是否开启随机下单通知展示 0/1 */
  show_fake_orders: number
}

/** 易支付配置 + 支付通道开启（存储于 lc_study_user.paydata JSON） */
export interface MallPay {
  epay_url: string
  epay_pid: string
  epay_key: string
  pay_alipay: number
  pay_wxpay: number
  pay_qqpay: number
}

/** 商城配置完整响应结构（axios 拦截器返回的完整 data） */
export interface MallConfig {
  /** 基本信息（商城名称、域名、公告） */
  basic: MallBasic
  /** 易支付配置 + 支付通道 */
  pay: MallPay
  /** 接单商城可用的泛解析域名后缀列表（来自配置表 mall_domains） */
  mall_domains: string[]
  /** 当前商城完整域名 */
  store_domain: string
}

/** 商城配置保存请求体 */
export interface MallConfigSavePayload {
  basic: MallBasic
  pay: MallPay
  store_domain: string
}

// ========== 用户课程关联（lc_study_user_class）==========

/** 用户课程关联项 */
export interface UserClassItem {
  id: number
  uid: number
  cid: string
  sort: number
  sales: number
  agent_class_name: string
  agent_class_price: string
  agent_class_status: 0 | 1
  agent_class_content: string
  agent_class_image: string
  created_at?: string
  updated_at?: string
}

/** 课程列表查询参数 */
export interface UserClassListParams {
  uid?: number
  cid?: string
  keyword?: string
  status?: number
  page?: number
  pageSize?: number
}

/** 新增课程请求参数 */
export interface UserClassAddPayload {
  uid?: number
  cid: string
  sort: number
  sales?: number
  agent_class_name: string
  agent_class_price: string
  agent_class_status: 0 | 1
  agent_class_content: string
  agent_class_image: string
}

/** 更新课程请求参数 */
export interface UserClassUpdatePayload extends UserClassAddPayload {
  id: number
}

// ========== 未支付订单管理（type=1 且 dockstatus!=1）==========

/** 未支付订单项 */
export interface UnpaidOrderItem {
  oid: string
  uid: number | null
  ptname: string
  school: string
  account: string
  password: string
  subject: string
  price: string
  create_time: string
  status: string
}

/** 未支付订单列表查询参数 */
export interface UnpaidOrderListParams {
  keyword?: string
  page?: number
  pageSize?: number
}

/** 审核订单请求参数 */
export interface UnpaidOrderAuditPayload {
  oids: string[]
}

/** 删除订单请求参数 */
export interface UnpaidOrderDeletePayload {
  oids: string[]
}
