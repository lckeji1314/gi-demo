// 下单备注的渲染项：后端已按商品备注配置把 ddremark 翻译成中文 label 与取值文字
export interface RemarkItem {
  label: string
  value: string
}

export interface OrderItem {
  oid: string
  uid: number
  cid?: number
  ptname?: string
  school?: string
  user?: string
  pass?: string
  kcname?: string
  cost?: number
  addtime?: string
  status?: string
  dockstatus?: string
  process?: string | number
  remarks?: string
  remark_items?: RemarkItem[]
  kcid?: string
  examStartTime?: string
  examEndTime?: string
  can_modify_pwd?: number
  can_pause_order?: number
  can_view_log?: number
  set_cycle?: number
  set_score?: number
  set_duration?: number
}

export interface OrderFilters {
  oid: string
  uid?: string
  user: string
  status?: string
  dockstatus?: string
  date?: any
  ptname: string
  school: string
  kcname: string
  password: string
  extra?: number
}

export interface OptionItem<T = string | number> {
  label: string
  value: T
}

export interface StatusConfig {
  text: string
  color: string
}

export type ResetFieldType = 'cycle' | 'score' | 'duration'

export interface PaginationLike {
  current: number
  pageSize: number
  total: number
  [key: string]: any
}
