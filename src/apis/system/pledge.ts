import http from '@/utils/http'

// 用户端 - 带资格检查的规则
export interface PledgeRuleWithEligibility {
  recharge_days: number
  recharge_amount: string
  order_days: number
  order_count: number
  grant_days: number
  eligible: boolean // 是否满足条件
}

// 用户端 - 密价
export interface PledgeClassItem {
  id: number
  name: string
  fenlei: number
  rules: PledgeRuleWithEligibility[]
  is_pledged: boolean // 是否已开通
  expiring_soon: boolean // 已进入到期前 24 小时自动复核窗口
  expire_time: string // 过期时间，为空则未开通
  allow_direct_purchase: boolean
  purchase_options: PledgePurchaseOption[]
  entitlement_source: 0 | 1 | 2 // 0:资格开通 1:后台添加 2:余额直购
  can_auto_extend: boolean
}

export const pledgeClassAPI = {
  getList() {
    return http.get<PledgeClassItem[]>('/pledge/class/list')
  },

  pledge(config_id: number, rule_index: number) {
    return http.post('/pledge/class/pledge', { config_id, rule_index })
  },

  purchase(config_id: number, option_index: number, option: PledgePurchaseOption) {
    return http.post<PledgePurchaseResult>('/pledge/class/purchase', {
      config_id,
      option_index,
      expected_price: option.price,
      expected_days: option.days
    })
  }
}

// ================================
// 密价配置相关类型（管理端）
// ================================

// 单条密价规则：充值窗口期内充值阈值 或 单量窗口期内单量阈值 满足其一即授予 grant_days 天密价
export interface PledgeRule {
  recharge_days: number // 充值统计窗口期（天），0 表示不启用
  recharge_amount: string // 充值阈值（元），''/'0' 表示不启用
  order_days: number // 单量统计窗口期（天），0 表示不启用
  order_count: number // 单量阈值（order 表订单数），0 表示不启用
  grant_days: number // 满足其一时授予的密价天数
}

export interface PledgePurchaseOption {
  price: string
  days: number
}

export interface PledgePurchaseResult {
  expire_time: string
  paid_amount: string
  balance: string
  days: number
}

export interface PledgeConfigItem {
  id: number
  name: string
  fenlei: number
  fenlei_name?: string // 分类名称（列表 JOIN 返回，用于编辑回显）
  rules: PledgeRule[]
  discount_formula: string
  allow_direct_purchase: boolean
  purchase_options: PledgePurchaseOption[]
  status: 0 | 1
  created_at: string
}

export interface AddPledgeConfigParams {
  name: string
  fenlei: number
  rules: PledgeRule[]
  discount_formula: string
  allow_direct_purchase: boolean
  purchase_options: PledgePurchaseOption[]
  status: 0 | 1
}

export interface UpdatePledgeConfigParams extends AddPledgeConfigParams {
  id: number
}

export interface DeletePledgeConfigParams {
  ids: number[]
}

// ================================
// 密价订单相关类型
// ================================

export interface PledgeOrderItem {
  id: number
  uid: number
  username?: string
  cid: number
  class_name?: string
  config_id: number
  config_name?: string
  price: number
  start_time: string
  expire_time: string
  status: -2 | -1 | 0 // -2:配置失效 -1:已过期 0:正常
  is_manual: 0 | 1 | 2
  created_at: string
}

export interface AddPledgeOrderParams {
  uid: number
  config_id: number
  rule_index: number // 选中该配置 rules 数组的第几条，决定到期天数
}

export interface AddPledgeSingleOrderParams {
  uid: number
  cid: number
  days: number
  price: number
}

export interface DeletePledgeOrderParams {
  ids: number[]
}

// ================================
// 分类选项类型（仅配置管理页使用）
// ================================

export interface FenleiOptionItem {
  id: number
  name: string
}

// ================================
// 密价配置相关 API
// ================================

export const pledgeConfigAPI = {
  // 获取配置列表
  getList(params?: {
    name?: string
    fenlei?: number
    status?: number
    page?: number
    pageSize?: number
  }) {
    return http.get<{ records: PledgeConfigItem[], total: number }>('/system/pledge/config/getList', params)
  },

  // 新增配置
  add(params: AddPledgeConfigParams) {
    return http.post<{ id: number }>('/system/pledge/config/add', params)
  },

  // 更新配置
  update(params: UpdatePledgeConfigParams) {
    return http.post('/system/pledge/config/update', params)
  },

  // 删除配置
  delete(params: DeletePledgeConfigParams) {
    return http.post('/system/pledge/config/delete', params)
  }
}

// ================================
// 父级分类 API（仅配置管理页使用）
// ================================

export const fenleiAPI = {
  getOptions() {
    return http.get<FenleiOptionItem[]>('/system/pledge/config/fenlei/options')
  }
}

// ================================
// 密价订单相关 API
// ================================

export const pledgeOrderAPI = {
  // 获取订单列表
  getList(params?: {
    uid?: number
    config_id?: number
    status?: number
    is_manual?: number
    page?: number
    pageSize?: number
  }) {
    return http.get<{ records: PledgeOrderItem[], total: number }>('/system/pledge/order/list', params)
  },

  // 手动添加订单
  add(params: AddPledgeOrderParams) {
    return http.post<{ id: number }>('/system/pledge/order/add', params)
  },

  // 单独商品添加订单
  addSingle(params: AddPledgeSingleOrderParams) {
    return http.post<{ id: number }>('/system/pledge/order/add-single', params)
  },

  // 删除订单
  delete(params: DeletePledgeOrderParams) {
    return http.post('/system/pledge/order/delete', params)
  }
}
