import http from '@/utils/http'

export interface PricingProductItem {
  cid: number
  name: string
  fenlei: number
  fenlei_name: string
  class_price: string
  upstream_price?: string
  cost_source: 'upstream' | 'manual' | 'formula'
  cost_price: string
  activity_secret_price?: string
  stable_secret_price?: string
  join_secret: 0 | 1
  join_activity: 0 | 1
  manual_quote: 0 | 1
  fixed_price?: string
  activity_min_profit?: string
  stable_min_profit?: string
  activity_max_bonus?: string
  stable_max_bonus?: string
  secret_days?: number
  remark: string
  activity_profit?: string
  stable_profit?: string
  risk_level?: string
  risk_message?: string
}

export interface PricingPreviewRow {
  cid: number
  name: string
  fenlei: number
  cost_price: string
  old_activity_secret_price: string
  new_activity_secret_price: string
  old_stable_secret_price: string
  new_stable_secret_price: string
  activity_profit: string
  stable_profit: string
  risk_level: 'loss' | 'below_target' | 'ok' | 'manual' | 'excluded'
  risk_message: string
}

export interface PricingBatchRequest {
  scope: {
    fenlei_ids: number[]
    cid_ids: number[]
    cost_min?: string
    cost_max?: string
    keyword?: string
  }
  settings: {
    join_secret?: boolean
    join_activity?: boolean
    activity_target_profit: string
    stable_target_profit: string
    activity_max_bonus: string
    stable_max_bonus: string
    secret_days?: number
    manual_quote?: boolean
  }
}

export interface PricingCategoryRuleItem {
  id: number
  fenlei: number
  fenlei_name: string
  join_secret: 0 | 1
  join_activity: 0 | 1
  activity_target_profit: string
  stable_target_profit: string
  activity_max_bonus: string
  stable_max_bonus: string
  secret_days: number
  auto_generate_price: 0 | 1
  protected_category: 0 | 1
  remark: string
}

// 单商品覆盖提交体：join_* 为 boolean，对齐后端 PricingProductUpdateRequest 的 Go bool 字段
// （后端 JSON 无法把 0/1 解进 bool，必须传 true/false）。
export interface PricingProductUpdatePayload {
  cid: number
  cost_source?: 'upstream' | 'manual' | 'formula'
  cost_price?: string
  activity_secret_price?: string
  stable_secret_price?: string
  join_secret: boolean
  join_activity: boolean
  manual_quote: boolean
  fixed_price?: string
  activity_min_profit?: string
  stable_min_profit?: string
  activity_max_bonus?: string
  stable_max_bonus?: string
  secret_days?: number
  remark?: string
}

export const pricingProductAPI = {
  getList(params?: Record<string, any>) {
    return http.get<{ records: PricingProductItem[], total: number }>('/system/pricing/product/list', params)
  },
  update(data: PricingProductUpdatePayload) {
    return http.post('/system/pricing/product/update', data)
  },
  batchPreview(data: PricingBatchRequest) {
    return http.post<PricingPreviewRow[]>('/system/pricing/product/batch-preview', data)
  },
  batchApply(data: PricingBatchRequest) {
    return http.post<{ affected: number }>('/system/pricing/product/batch-apply', data)
  },
  importCost(data: { rows: { cid: number, cost_price: string, remark?: string }[] }) {
    return http.post<{ affected: number }>('/system/pricing/product/import-cost', data)
  },
  recomputeCost() {
    return http.post<{ affected: number }>('/system/pricing/product/recompute-cost', {})
  }
}

export interface PricingCategoryRuleSavePayload {
  fenlei: number
  join_secret: boolean
  join_activity: boolean
  activity_target_profit: string
  stable_target_profit: string
  activity_max_bonus: string
  stable_max_bonus: string
  secret_days: number
  auto_generate_price: boolean
  protected_category: boolean
  remark: string
}

export const pricingCategoryRuleAPI = {
  getList() {
    return http.get<{ records: PricingCategoryRuleItem[], total: number }>('/system/pricing/category-rule/list')
  },
  save(data: PricingCategoryRuleSavePayload) {
    return http.post('/system/pricing/category-rule/save', data)
  },
  applyPreview(data: { fenlei: number }) {
    return http.post<PricingPreviewRow[]>('/system/pricing/category-rule/apply-to-products-preview', data)
  },
  apply(data: { fenlei: number }) {
    return http.post<{ affected: number }>('/system/pricing/category-rule/apply-to-products', data)
  }
}
