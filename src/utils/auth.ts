/**
 * Access Token 本地存储工具
 *
 * 架构说明：
 *   Access Token  — JWT，存 localStorage，通过 Authorization: Bearer 发送。
 *   Refresh Token — UUID，由后端写入 HttpOnly Secure Cookie，JS 层不可读写，
 *                   无感刷新时由浏览器自动携带，此文件无需任何 refresh_token 操作。
 */

const TOKEN_KEY = 'token'

/**
 * 检查用户是否已登录（localStorage 中存在 Access Token）
 */
const isLogin = () => {
  return !!localStorage.getItem(TOKEN_KEY)
}

/**
 * 获取 Access Token
 */
const getToken = () => {
  return localStorage.getItem(TOKEN_KEY)
}

/**
 * 保存 Access Token（登录成功或无感刷新后调用）
 */
const setToken = (token: string) => {
  localStorage.setItem(TOKEN_KEY, token)
}

/**
 * 清除 Access Token（主动登出或刷新失败时调用）
 * Refresh Token 由后端通过 MaxAge: -1 的 Set-Cookie 清除，前端无需干预
 */
const clearToken = () => {
  localStorage.removeItem(TOKEN_KEY)
}

export { clearToken, getToken, isLogin, setToken }
