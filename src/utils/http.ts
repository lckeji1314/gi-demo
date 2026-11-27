import type { AxiosError, AxiosInstance, AxiosRequestConfig, AxiosResponse, InternalAxiosRequestConfig } from 'axios'
import { Message } from '@arco-design/web-vue'
import axios from 'axios'
import NProgress from 'nprogress'
import router from '@/router'
import { useUserStore } from '@/stores'
import { getToken, setToken } from '@/utils/auth'
import 'nprogress/nprogress.css'

NProgress.configure({ showSpinner: false })

interface CustomAxiosRequestConfig extends InternalAxiosRequestConfig {
  _retry?: boolean
  skipAuthRefresh?: boolean
}

declare module 'axios' {
  interface AxiosRequestConfig {
    /** 置 true 时拦截器不再自动弹错误消息，交由调用方自行处理（用于需要自定义提示文案的场景） */
    silent?: boolean
    /** 置 true 时 401 不触发刷新令牌（用于登录验证接口） */
    skipAuthRefresh?: boolean
  }
}

const StatusCodeMessage: Record<number, string> = {
  200: '服务器成功返回请求的数据',
  201: '新建或修改数据成功',
  202: '一个请求已经进入后台排队（异步任务）',
  204: '删除数据成功',
  400: '请求错误(400)',
  401: '登录状态已过期，请重新登录(401)',
  403: '拒绝访问(403)',
  404: '请求出错(404)',
  408: '请求超时(408)',
  500: '服务器错误(500)',
  501: '服务未实现(501)',
  502: '网络错误(502)',
  503: '服务不可用(503)',
  504: '网络超时(504)'
}

const http: AxiosInstance = axios.create({
  baseURL: import.meta.env.VITE_API_PREFIX,
  timeout: 30 * 1000,
  withCredentials: true
})

export { http }

// =================================================================
// 全局共享的 Token 刷新锁（单一数据源）
// 无论是 axios 还是 fetch，遇到 401 都会排队等待这个 Promise
// =================================================================
let refreshTokenPromise: Promise<string> | null = null

/** 全局统一的 Token 刷新执行器，供 axios 拦截器和 fetchWithAuth 共用 */
export const executeTokenRefresh = (): Promise<string> => {
  if (refreshTokenPromise === null) {
    refreshTokenPromise = axios
      .post('/user/refresh', {}, {
        baseURL: import.meta.env.VITE_API_PREFIX,
        withCredentials: true
      })
      .then(async (res) => {
        const newToken: string = res.data?.data?.accessToken
        if (!newToken) throw new Error('获取新 Token 失败')
        setToken(newToken)
        // 刷新成功后重连 WebSocket（动态引入打破循环依赖）
        const { useWsStore } = await import('@/stores/ws')
        const wsStore = useWsStore()
        if (wsStore.isConnected || wsStore.socket) {
          wsStore.disconnect()
          wsStore.connect()
        }
        return newToken
      })
      .catch((refreshErr) => {
        const userStore = useUserStore()
        userStore.resetToken()
        Message.error('登录状态已过期，请重新登录')
        const currentPath = router.currentRoute.value.fullPath
        const redirect = currentPath && currentPath !== '/login'
          ? `/login?redirect=${encodeURIComponent(currentPath)}`
          : '/login'
        setTimeout(() => {
          router.replace(redirect).catch(() => {
            window.location.href = redirect
          })
        }, 100)
        return Promise.reject(refreshErr)
      })
      .finally(() => {
        refreshTokenPromise = null
      })
  }
  return refreshTokenPromise
}

export class TwoFactorAuthRequiredError extends Error {
  loginTicket?: string

  constructor(message: string, loginTicket?: string) {
    super(message)
    this.name = 'TwoFactorAuthRequiredError'
    this.loginTicket = loginTicket
  }
}

http.interceptors.request.use(
  (config: CustomAxiosRequestConfig) => {
    NProgress.start()
    const token = getToken()
    if (token && config.headers) {
      config.headers.Authorization = `Bearer ${token}`
    }
    return config
  },
  (error) => {
    NProgress.done()
    return Promise.reject(error)
  }
)

http.interceptors.response.use(
  (response: AxiosResponse) => {
    NProgress.done()
    const { data } = response
    const config = response.config as CustomAxiosRequestConfig

    if (config.url?.includes('/login')) {
      if (data.code === 200 && data.success === true && data.data?.require2FA) {
        return Promise.reject(new TwoFactorAuthRequiredError(data.message || '需要两步验证', data.data?.loginTicket))
      }
      if (data.success === false) {
        Message.error(data.message || '登录失败')
      }
      return data
    }

    if (data.success === false) {
      if (!config.silent) Message.error(data.message || '请求失败')
      return Promise.reject(new Error(data.message || '请求失败'))
    }

    return response.data
  },

  async (error: AxiosError) => {
    NProgress.done()

    const response = error.response
    const data = response?.data as {
      data?: { require2FA?: boolean }
      message?: string
    } | undefined
    const status = response?.status
    const originalRequest = error.config as CustomAxiosRequestConfig

    if (status === 202 && data?.data?.require2FA) {
      return Promise.reject(new TwoFactorAuthRequiredError(data.message || '需要两步验证'))
    }

    // =================================================================
    // 核心：401 无感刷新（统一调用 executeTokenRefresh）
    // =================================================================
    if (status === 401 && originalRequest && !originalRequest._retry && !originalRequest.skipAuthRefresh) {
      originalRequest._retry = true

      // 防滞后 401：如果在等待刷新期间，其他请求已先刷新成功了，直接用新 token 重试
      const currentToken = getToken()
      const authHeader = originalRequest.headers?.Authorization as string | undefined
      const requestToken = authHeader?.replace('Bearer ', '')
      if (requestToken && currentToken && requestToken !== currentToken) {
        if (originalRequest.headers) {
          originalRequest.headers.Authorization = `Bearer ${currentToken}`
        }
        return http(originalRequest)
      }

      try {
        const newToken = await executeTokenRefresh()
        if (originalRequest.headers) {
          originalRequest.headers.Authorization = `Bearer ${newToken}`
        }
        return http(originalRequest)
      } catch (err) {
        return Promise.reject(err)
      }
    }

    if (status !== 401 && !originalRequest?.silent) {
      const msg = data?.message || (status ? undefined : error.message)
      const statusText = StatusCodeMessage[status as keyof typeof StatusCodeMessage] || '网络异常，请检查您的网络连接'
      Message.error(msg || statusText)
    }

    return Promise.reject(error)
  }
)

// =================================================================
// 封装统一的 fetchWithAuth，让所有原生 fetch 也能享受无感刷新
// =================================================================

interface FetchWithAuthOptions extends RequestInit {
  /** 是否在 401 时自动刷新并重试，默认 true */
  autoRefresh?: boolean
  /** 额外追加的 headers（Authorization 会自动注入，无需手动传） */
  extraHeaders?: Record<string, string>
}

/**
 * 支持 401 无感刷新的 fetch 封装
 * - 自动注入 Authorization header（从 localStorage 读取最新 token）
 * - 遇到 401 时调用全局 executeTokenRefresh，与 axios 共用同一把锁
 * - 刷新成功后自动重试，失败则抛出错误
 */
export const fetchWithAuth = async (
  url: string,
  options: FetchWithAuthOptions = {}
): Promise<Response> => {
  const { autoRefresh = true, extraHeaders, ...rest } = options

  const buildHeaders = () => {
    const headers = new Headers(rest.headers as HeadersInit)
    if (extraHeaders) {
      Object.entries(extraHeaders).forEach(([k, v]) => headers.set(k, v))
    }
    // 自动注入 token（从本地读取最新值，与 axios 行为一致）
    const token = getToken()
    if (token && !headers.has('Authorization')) {
      headers.set('Authorization', `Bearer ${token}`)
    }
    return headers
  }

  let response = await fetch(url, {
    ...rest,
    headers: buildHeaders(),
    credentials: rest.credentials ?? 'include'
  } as RequestInit)

  if (autoRefresh && response.status === 401) {
    try {
      // 等待全局刷新锁（可能已有其他请求在刷新，当前请求乖乖排队）
      await executeTokenRefresh()
      // 刷新成功，重试（此时 token 已更新，buildHeaders 会读到新值）
      response = await fetch(url, {
        ...rest,
        headers: buildHeaders(),
        credentials: rest.credentials ?? 'include'
      } as RequestInit)
    } catch {
      throw new Error('登录状态已过期')
    }
  }

  return response
}

const request = <T = unknown>(config: AxiosRequestConfig): Promise<ApiRes<T>> => {
  return http.request<T>(config).then((res: any) => res)
}

const get = <T = any>(url: string, params?: object, config?: AxiosRequestConfig): Promise<ApiRes<T>> => {
  return request({ method: 'get', url, params, ...config })
}

const post = <T = any>(url: string, data?: object, config?: AxiosRequestConfig): Promise<ApiRes<T>> => {
  return request({ method: 'post', url, data, ...config })
}

export default { get, post, request }
