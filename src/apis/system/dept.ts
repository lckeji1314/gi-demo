import { getBaseApi } from '@/apis/base'

/**
 * 货源接口 - 列表项（与后端 getInterfaceListHandler 返回字段完全对应）
 */
export interface ListItem {
  /** 货源 ID（后端 DB int64，JSON 序列化为数字） */
  hid: number
  /** 平台 */
  pt: string
  /** 名称 */
  name: string
  /** URL（加密后返回 "[已加密]" 或 "[明文]"） */
  url: string
  /** 账号（加密后返回 "[已加密]" 或 "[明文]"） */
  user: string
  /** 密码（加密后返回 "[已加密]" 或 "[明文]"） */
  pass: string
  /** 状态：1 */
  status: number
  iv?: string
}

/** 部门模块 (接口管理) */
export const baseAPI = getBaseApi<ListItem>({ baseUrl: '/system/interface' })
