import type { UserProfile } from '@/apis/user/type'
import http from '@/utils/http'

export {
  getPasskeyStatus,
  getPasskeyRegisterOptions,
  listPasskeys,
  listSessions,
  renamePasskey,
  revokeOtherSessions,
  revokePasskey,
  revokeSession,
  verifyPasskeyRegistration
} from '@/apis/user'

/** 获取用户完整资料（用于个人中心页面） */
export const getUserProfile = () => {
  return http.get<UserProfile>('/user/getUserProfile')
}

/** 更新用户资料 */
export function updateProfile(data: {
  name: string
  inviteCode: string
  inviteLevel: string
  bio: string
  pushToken: string
  ipAddress?: string
  noticeSettings?: string
  zxczJson?: string
  loginVerify?: boolean
  changePasswordVerify?: boolean
  changeApiKeyVerify?: boolean
  changeIpVerify?: boolean
  avatar?: string
}) {
  return http.post('/user/updateProfile', data)
}

/** 修改密码 */
export function updatePassword(data: { oldPassword: string, newPassword: string }) {
  return http.post('/user/updatePassword', data)
}

/** 修改账号 */
export function updateUsername(data: { newUsername: string, password: string }) {
  return http.post('/user/updateUsername', data)
}

/** 初始化2FA - 获取二维码和密钥 */
export function init2FA() {
  return http.post<{
    secret: string
    qrCodeUrl: string
    account: string
    issuer: string
    tempKey: string
    expireTime: number
  }>('/user/init2FA', {})
}

/** 验证并启用2FA */
export function verify2FA(data: { code: string, password: string, tempKey: string }) {
  return http.post('/user/verify2FA', data)
}

/** 禁用2FA */
export function disable2FA(data: { code: string, password: string }) {
  return http.post('/user/disable2FA', data)
}

/** 验证2FA验证码（用于二次验证场景） */
export function verify2FACode(data: { code: string }) {
  return http.post('/user/verify2FACode', data)
}

/** 验证2FA并执行待定操作（变更密码/账号/IP/KEY等，验证通过后自动执行） */
export function verifyAndUpdate(data: { code: string, action: string }) {
  return http.post('/user/verifyAndUpdate', data)
}

/** 密钥管理（开通/关闭/更换） */
export function toggleKey(data: { action: 'enable' | 'disable' | 'regenerate' }) {
  return http.post<{
    dockUid: string
    dockKey?: string
    keyStatus: boolean
  }>('/user/toggleKey', data)
}

/** 保存IP白名单（独立接口，后端强制2FA验证） */
export function updateIpWhitelist(data: { ipAddress: string }) {
  return http.post<{ requireVerify2FA?: boolean }>('/user/updateIpWhitelist', data)
}
