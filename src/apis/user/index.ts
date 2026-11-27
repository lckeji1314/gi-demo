import type * as T from './type'
import type { ListItem } from '@/apis/system/menu'
import type { PasskeyAssertionOptions, PasskeyAssertionResponse, PasskeyCreationOptions, PasskeyRegistrationResponse } from '@/utils/passkey'
import http from '@/utils/http'

export type * from './type'

/** 登录 */
export function login(data: {
  username: string
  password: string
  captcha_id?: string
  captcha_code?: string
  captcha_ticket?: string
  login_ticket?: string
  code?: string
}) {
  // http 拦截器对 /login 路由直接返回完整响应体
  // 即 { success, data: { accessToken }, message, code }
  // useUserStore 会从 res.data.accessToken 中取值并调用 setToken
  return http.post<{ accessToken: string }>('/user/login', data)
}

/** 查询当前登录是否需要先通过图形验证码（按失败次数触发） */
export function getLoginCaptchaRequirement(username: string) {
  return http.get<{ required: boolean, failures: number, threshold: number, automatic: boolean }>(
    '/user/login/captcha-required',
    { username },
    { silent: true, skipAuthRefresh: true, timeout: 5000 }
  )
}

/** 发现式 Passkey 登录选项（无需账号密码） */
export function getPasskeyStatus() {
  return http.get<{ enabled: boolean }>('/user/passkey/status', undefined, { silent: true, timeout: 3000 })
}

export function getPasskeyAuthOptions() {
  return http.post<{ sessionId: string, options: PasskeyAssertionOptions }>('/user/passkey/auth/options', {}, { silent: true, timeout: 8000 })
}

/** 提交 Passkey 断言并换取现有登录会话 */
export function verifyPasskeyAuth(sessionId: string, credential: PasskeyAssertionResponse) {
  return http.post<{ accessToken: string }>('/user/passkey/auth/verify', credential, {
    silent: true,
    skipAuthRefresh: true,
    timeout: 8000,
    headers: { 'X-Passkey-Session': sessionId }
  })
}

/** 获取当前账户的 Passkey 注册选项 */
export function getPasskeyRegisterOptions() {
  return http.post<{ sessionId: string, options: PasskeyCreationOptions }>('/user/passkey/register/options', {}, { silent: true, timeout: 8000 })
}

/** 保存新注册的 Passkey */
export function verifyPasskeyRegistration(sessionId: string, credential: PasskeyRegistrationResponse, deviceName?: string) {
  return http.post('/user/passkey/register/verify', credential, {
    silent: true,
    timeout: 8000,
    headers: {
      'X-Passkey-Session': sessionId,
      ...(deviceName ? { 'X-Passkey-Device-Name': encodeURIComponent(deviceName) } : {})
    }
  })
}

export interface PasskeyItem {
  id: number
  deviceName: string
  createdAt: string
  lastUsedAt?: string | null
  userVerified: boolean
  backupEligible: boolean
  backupState: boolean
}

/** 获取已绑定的 Passkey 列表 */
export function listPasskeys() {
  return http.get<PasskeyItem[]>('/user/passkey/list', undefined, { silent: true, timeout: 8000 })
}

/** 修改通行密钥显示名称 */
export function renamePasskey(id: number, deviceName: string) {
  return http.post('/user/passkey/rename', { id, deviceName }, { silent: true, timeout: 8000 })
}

/** 撤销当前账户的 Passkey */
export function revokePasskey(id: number) {
  return http.post('/user/passkey/revoke', { id }, { silent: true, timeout: 8000 })
}

/** 获取当前账号的登录设备/会话列表 */
export function listSessions() {
  return http.get<T.DeviceSession[]>('/user/sessions', undefined, { silent: true, timeout: 8000 })
}

/** 注销指定设备（不允许注销当前设备） */
export function revokeSession(sid: string) {
  return http.post('/user/sessions/revoke', { sid })
}

/** 一键注销除当前设备外的所有会话 */
export function revokeOtherSessions() {
  return http.post<{ revoked: number }>('/user/sessions/revoke-others')
}

/** 退出登录 */
export function logout() {
  return http.post('/user/logout')
}

/** 获取用户信息 */
export const getUserInfo = () => {
  return http.get<T.UserInfo>('/user/getUserInfo')
}

/** 注册 */
export function register(data: { nickname: string, username: string, password: string, inviteCode: string, captchaTicket?: string }) {
  return http.post('/user/register', data)
}

/** 忘记密码：下发验证码到用户绑定的推送通道 */
export function sendForgotPasswordCode(data: { username: string, captchaTicket: string }) {
  return http.post<{ resetTicket: string }>('/user/forgotPassword/send', data)
}

/** 忘记密码：校验验证码并重置密码 */
export function resetPasswordByCode(data: {
  resetTicket: string
  code: string
  newPassword: string
  totpCode?: string
}) {
  return http.post('/user/forgotPassword/reset', data)
}

/** 获取用户路由信息 */
export const getUserRoutes = () => {
  return http.get<ListItem[]>('/user/getUserRoutes')
}
