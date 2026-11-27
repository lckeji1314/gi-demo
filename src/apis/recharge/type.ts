/** 我的信息（从数据库 name, user, uid, avatar, money 字段获取） */
export interface MyRechargeInfo {
  name: string
  user: string
  uid: string // 后端返回字符串（SafeStr 转换）
  avatar: string
  money: string
}

/** 上级信息（从 uuid 对应的 uid 用户获取 avatar, name, notice, endtime） */
export interface SuperiorInfo {
  avatar: string
  name: string
  notice: string
  endtime: string
}

/** 充值页面完整信息 */
export interface RechargeInfo {
  myInfo: MyRechargeInfo
  superiorInfo: SuperiorInfo
  rechargeConfig: RechargeConfig
}

export interface RechargeOrder {
  out_trade_no: string
  type: string
  money: string
  created_at: string
  paid_at: string
  status: number
  can_repair: boolean
}

export interface RechargeOrderList {
  records: RechargeOrder[]
  total: number
}

export interface RechargeConfig {
  globalEnabled: boolean
  enabled: boolean
  source: 'system' | 'agent' | string
  ownerUid: number
  payMin: number
  paymentMethods: {
    wechat: boolean
    alipay: boolean
    qq: boolean
    usdt: boolean
  }
}

/** 普通阶梯赠送规则 */
export interface BonusNormalRule {
  minAmount: number
  maxAmount: number
  ratio: number
  desc: string
}

/** 星期特殊赠送规则 */
export interface BonusWeekdayRule {
  amount: number
  ratio: number
  desc: string
}

/** 日期范围特殊赠送规则 */
export interface BonusDateRule {
  startDate: string
  endDate: string
  amount: number
  ratio: number
  desc: string
}

/** 赠送规则完整信息 */
export interface BonusRules {
  bonus_normal_rules: BonusNormalRule[]
  bonus_weekday_switch: boolean
  bonus_weekdays: string[]
  bonus_weekday_rules: BonusWeekdayRule[]
  bonus_date_switch: boolean
  bonus_date_rules: BonusDateRule[]
}
