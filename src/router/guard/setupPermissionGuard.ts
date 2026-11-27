/** @file 路由权限守卫模块 - 处理路由访问权限和动态路由加载 */

import type { RouteLocationNormalized, Router } from 'vue-router'
import { Message } from '@arco-design/web-vue'
import axios from 'axios'
import { useRouteStore, useUserStore } from '@/stores'
import { getToken } from '@/utils/auth'
import { isHttp } from '@/utils/validate'

/** 免登录白名单路径 */
const whiteList = ['/login', '/register', '/forgot-password']

/** 错误页面路径（无需权限检查，避免重定向循环） */
const errorPages = ['/403', '/404', '/500']

/** 是否已生成动态路由 */
let isDynamicRoutesGenerated = false

/**
 * 处理动态路由加载
 * @param router - 路由实例
 * @param to - 目标路由
 */
async function handleDynamicRoutes(
  router: Router,
  to: RouteLocationNormalized
): Promise<{ path: string, query?: any, replace: boolean }> {
  const userStore = useUserStore()
  const routeStore = useRouteStore()

  try {
    // 并行获取用户信息和路由权限，减少等待时间
    await Promise.all([
      userStore.getInfo(),
      routeStore.generateRoutes()
    ])

    // 动态添加可访问路由
    routeStore.asyncRoutes.forEach((route) => {
      if (!isHttp(route.path)) {
        router.addRoute(route)
      }
    })

    // 标记动态路由已生成
    isDynamicRoutesGenerated = true

    // 确保路由添加完成后返回目标路由（只保留 path 和 query，防止内部属性导致问题）
    return { path: to.path, query: to.query, replace: true }
  } catch (error) {
    // 发生错误时重置用户状态并跳转登录页
    userStore.resetToken()
    const isAxiosError = axios.isAxiosError(error)
    const isRetried401 = isAxiosError
      && error.response?.status === 401
      && Boolean((error.config as (typeof error.config & { _retry?: boolean }) | undefined)?._retry)
    if (isRetried401) {
      // 重试后仍为 401 时，响应拦截器不会再次提示。
      Message.error(error.response?.data?.message || '登录状态已过期，请重新登录')
    } else if (!isAxiosError) {
      // 普通 Axios 错误已由响应拦截器提示；这里只提示本地路由处理错误。
      Message.error(error instanceof Error ? error.message : '路由守卫过程发生错误')
    }
    return { path: `/login`, query: { redirect: to.path }, replace: true }
  }
}

/**
 * 初始化路由守卫
 * @param router - 路由实例
 */
export const setupPermissionGuard = (router: Router): void => {
  router.beforeEach(async (to, _from, next) => {
    const token = getToken()
    const userStore = useUserStore()

    // 已登录状态
    if (token) {
      if (to.path === '/login' || to.path === '/forgot-password') {
        // 已登录时访问登录页，强制踢回首页，避免用户看到登录页产生困惑
        next({ path: '/', replace: true })
        return
      }

      // 只在首次访问或路由未生成时处理动态路由
      if (!isDynamicRoutesGenerated) {
        try {
          const redirectRoute = await handleDynamicRoutes(router, to)
          next(redirectRoute)
        } catch {
          // 如果出错，清空角色信息并重定向到登录页
          userStore.resetToken()
          // 重置路由生成标志
          isDynamicRoutesGenerated = false
          next(`/login?redirect=${to.path}`)
        }
        return
      }

      // 错误页面直接放行，无需权限检查（避免 /403 自身 hidden=true 触发循环）
      if (errorPages.includes(to.path)) {
        next()
        return
      }

      // 在允许访问前，额外检查路由是否被隐藏或禁用（后端可能标记 meta）
      const routeMeta = to.meta || {}
      if (routeMeta.hidden === true || routeMeta.status === 0) {
        next({ path: '/403', replace: true })
        return
      }
      // 正常访问
      next()
      return
    }

    // 未登录状态时重置路由生成标志
    isDynamicRoutesGenerated = false

    if (whiteList.includes(to.path)) {
      // 白名单路径直接访问
      next()
      return
    }

    // 其他路径重定向到登录页
    next('/login')
  })
}
