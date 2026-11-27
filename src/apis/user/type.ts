export interface UserInfo {
  uid: number
  id: string
  nickname: string
  avatar: string
  roles: string[]
  permissions: string[]
}

/** 用户完整资料（用于个人中心页面） */
export interface UserProfile {
  id: number // uid
  username: string // user
  name: string // name
  avatar: string // avatar
  balance: string // money
  level: string // addprice
  ipAddress: string // ip_address
  roles: string[]
  permissions: string[]
  twoFactorAuth: boolean // google2fa_secret != null
  inviteCode: string // yqm
  inviteLevel: string // yqprice
  bio: string // notice
  notice: string // 用户公告
  pushToken: string // tuisongtoken
  keyStatus: boolean // dock_key == 0 || dock_key == '' ? false : true
  dockUid: string // dock_uid 对接UID
  noticeSettings: string // tongzhi
  zxczJson: string // zxcz_json 代理充值配置
  lastOperationTime: string
  lastOperationIP: string
  // 安全场景验证设置（来自 2fayz 字段）
  securitySettings?: {
    loginVerify: boolean // 登录验证（强制开启）
    changePasswordVerify: boolean // 修改密码验证
    changeApiKeyVerify: boolean // 修改KEY验证
    changeIpVerify: boolean // 修改IP验证
  }
}

export interface Login {
  token: string
}

/** 登录设备/会话（与后端 SessionDTO 对齐） */
export interface DeviceSession {
  sid: string // 会话标识，登录时生成、跨 refresh 轮换保持稳定
  method: 'password' | 'passkey' // 登录方式
  ip: string
  rawUA: string // 原始 User-Agent，前端用 ua-parser-js 解析浏览器/系统
  loginAt: string
  lastSeenAt: string
  expiresAt: string // refresh token 绝对到期时间
  isCurrent: boolean // 是否为当前设备
}
