import { getBaseApi } from '@/apis/base'
import http from '@/utils/http'

export interface ListItem {
  /** 用户 UID */
  id: number
  username: string
  nickname: string
  avatar: string
  /** 等级（addprice 字符串） */
  level: string
  /** 余额（money 字符串） */
  balance: string
  /** 订单数量 */
  orderCount?: number
  /** 仅管理员返回 */
  parentUid?: string
}

/** 用户模块 */
export const baseAPI = getBaseApi<ListItem>({ baseUrl: '/agent/user' })

export type AdminUserDetail = Record<
  | 'uid' | 'uuid' | 'user' | 'pass' | 'name' | 'avatar' | 'money' | 'money2' | 'addprice'
  | 'dock_uid' | 'dock_key' | 'ip_address' | 'yqm' | 'yqprice' | 'notice' | 'endtime' | 'active'
  | 'kuahu' | 'tuisongtoken' | 'tongzhi' | '2fayz' | 'storedomain' | 'paydata' | 'touristdata'
  | 'login_errors' | 'last_error_time' | 'google2fa_secret' | 'roles'
  | 'permissions' | 'zxcz_json',
  string
>

export interface DockCredentials { dockUid: string, dockKey: string }

export function getUserDetail(uid: number) {
  return http.get<AdminUserDetail>('/agent/user/getDetail', { uid })
}

export interface BalanceAdjustment {
  mode: 'add' | 'subtract' | 'set'
  amount: string
  expectedBalance: string
}

export function updateUser(params: {
  uid: number
  fields: Record<string, string>
  balanceAdjustment?: BalanceAdjustment
  password?: string
  dockAction?: 'enable' | 'reset' | 'disable'
}) {
  return http.post<(Partial<DockCredentials> & { money?: string }) | null>('/agent/user/update', params)
}

/** 代理给下级充值 */
export function recharge(params: { uid: string | number, amount: string | number }) {
  return http.post('/agent/user/recharge', params)
}

/** 代理给下级升级等级 */
export function upgrade(params: { uid: string | number, gradeId: number }) {
  return http.post('/agent/user/upgrade', params)
}

/** 查询当前用户是否有跨户充值权限 */
export function kuahuCheck() {
  return http.get<boolean>('/agent/user/kuahu/check')
}

/** 跨户充值（不限上下级，但不能给自己充值，按等级比例扣费） */
export function kuahuRecharge(params: { uid: string | number, amount: string | number }) {
  return http.post('/agent/user/kuahu/recharge', params)
}
