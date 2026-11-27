import http from '@/utils/http'

/**
 * 定时任务 task_key → 日志 task_type 映射。
 * 定时任务的标识与日志类型标识大多不同名，查日志时按此映射取对应 task_type 过滤。
 */
export const taskKeyToLogType: Record<string, string> = {
  order_submit: 'order_submit',
  order_sync: 'order_sync',
  batch_rewrite: 'batch_refresh',
  batch_sync: 'batch_sync',
  workorder_sync: 'workorder_sync',
  order_refund: 'auto_refund',
  clear_zero_agent: 'clear_zero_agent',
  leidian_sports: 'thunder_sync',
  jingyu_sports: 'whale_sync',
  shandian_sync: 'lightning_sync',
  xingtu_sync: 'xingtu_sync',
  pojie_sync: 'pojie_sync',
  juzi_sync: 'juzi_sync',
  pledge_price_sync: 'pledge_price_sync',
  pledge_expire_return: 'pledge_expiry_check',
  cop_sxdk_sync: 'cop_sync',
  killer_ydsj_sync: 'killer_ydsj_sync',
  killer_status_sync: 'killer_status_sync',
  killer_refund_sync: 'killer_refund_sync',
  pull_order_sync: 'pull_order_sync'
}

/** 定时任务配置项 */
export interface CronTaskItem {
  id?: number
  task_key: string
  task_name: string
  is_enabled: boolean
  last_run_time?: string
  cron_expression?: string
  description?: string
  manual?: boolean
  dock_config?: DockConfig
  order_sync_config?: OrderSyncConfig
  pull_order_sync_config?: PullOrderSyncConfig
}

/** 订单下发 Dock 配置 */
export interface DockConfig {
  dock_batch_size: number
  dock_concurrency: number
  dock_interval_sec: number
}

/** 订单同步配置 */
export interface OrderSyncConfig {
  sync_concurrency: number
  /**
   * 进行中订单的最小轮询间隔（秒）。控制上游请求速率的主旋钮：
   * 稳态上游速率 ≈ 活跃订单数 / 该值，与并发数无关。
   * 被上游风控/拉黑时优先调大它。
   */
  active_cooldown_sec: number
  /** 单次上游查询超时（秒）。模板里配了 TimeoutMs 时以模板为准 */
  request_timeout_sec: number
  /** 跳过这些货源的订单，仅作用于订单同步定时任务 */
  excluded_hids?: string[]
  /** 仅同步最近 N 天创建的订单，0 表示不限 */
  max_age_days?: number
  /** 响应包含任一关键词时停止该订单的自动同步 */
  excluded_response_keywords?: string[]
  /** 入队和同步后终止使用的订单状态关键词 */
  final_status_keywords?: string[]
  /** 每小时复查一次的状态关键词 */
  hourly_status_keywords?: string[]
}

/** 批量拉单同步配置 */
export interface PullOrderSyncConfig {
  /** 每页拉取条数 */
  page_size: number
  /** 单次运行最多翻几页 */
  max_pages_per_run: number
  /** 单次运行最长秒数 */
  max_run_seconds: number
  /** 水位回退秒数，防止边界漏单 */
  overlap_seconds: number
  /** 首次运行回补天数 */
  first_backfill_days: number
  /** 首次回补起点（Unix 秒），0 表示按最早订单与回补天数自动确定 */
  initial_timestamp: number
  /** 请求中时间水位的单位，配置与内部水位始终使用秒 */
  time_unit: 'seconds' | 'milliseconds'
  /** 限定货源 hid（逗号分割），留空表示全部已配置模板的货源 */
  hids?: string
}

/** 简易定时任务配置保存参数 */
export interface SaveCronTaskParams {
  task_key: string
  is_enabled: boolean
  cron_expression?: string
  dock_config?: DockConfig
  order_sync_config?: OrderSyncConfig
  pull_order_sync_config?: PullOrderSyncConfig
}

/** 商品同步任务项（原有结构兼容） */
export interface GoodsSyncTaskItem {
  id?: number
  interface_id: number
  interface_name?: string
  is_enabled: boolean
  last_run_time?: string
  cron_expression?: string
  config: GoodsSyncConfig
}

/** 商品同步配置（表单填充后各字段必然存在） */
export interface GoodsSyncConfig {
  sync: {
    price: boolean
    name: boolean
    content: boolean
    status: boolean
    autoAddNew: boolean
    newNameRule: SyncNameRule
  }
  priceFormula: string
  excludes: {
    updateCids: string
    addCids: string
    statusCids: string
  }
  categoryMappings: SyncCategoryMap[]
}

/** 定时任务列表响应 */
export interface CronTaskListResponse {
  data: CronTaskItem[]
}

export interface SyncNameReplace {
  from: string
  to: string
}

export interface SyncNameRule {
  type: 'fixed' | 'replace'
  fixedName?: string
  replaceRules?: SyncNameReplace[]
}

export interface SyncCategoryMap {
  sourceType: 'apiCategory' | 'nameKeyword'
  apiCategoryId?: string
  nameKeyword?: string
  targetCategory: string
  priceFormula?: string
}

// ================================
// 定时任务 CRUD（通用）
// ================================

export function getCronTaskList() {
  return http.get<CronTaskItem[]>('/system/cron-task/list')
}

export function saveCronTask(data: SaveCronTaskParams) {
  return http.post('/system/cron-task/save', data)
}

export function resetCronTaskState(taskKey: string) {
  return http.post('/system/cron-task/reset-state', { task_key: taskKey })
}

// ================================
// 商品同步任务 CRUD（原有，保留兼容）
// ================================

export function getSyncTaskList() {
  return http.get<GoodsSyncTaskItem[]>('/system/sync-task/list')
}

export function saveSyncTask(data: {
  interface_id: number
  is_enabled: boolean
  cron_expression: string
  config: GoodsSyncConfig
}) {
  return http.post('/system/sync-task/save', data)
}

export function deleteSyncTask(id: number) {
  return http.post('/system/sync-task/delete', { id })
}
