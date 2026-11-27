/** @file 用户状态管理模块 - 处理用户登录、权限和信息管理 */

import type { UserInfo } from '@/apis/user'
import { defineStore } from 'pinia'
import { computed, reactive, ref } from 'vue'
import { getPasskeyAuthOptions, getUserInfo as getUserInfoApi, login as loginApi, logout as logoutApi, verifyPasskeyAuth } from '@/apis/user'
import { resetRouter } from '@/router'
import { clearToken, getToken, setToken } from '@/utils/auth'
import { authenticateWithPasskey } from '@/utils/passkey'

/** 登录参数接口 */
interface LoginParams {
  username: string
  password: string
  captcha_ticket?: string
  login_ticket?: string
  code?: string
}

/** 用户 Store 的核心设置逻辑 - 管理用户相关的状态和操作 */
const storeSetup = () => {
  /** 用户基本信息 */
  const userInfo = reactive<Pick<UserInfo, 'nickname' | 'avatar'>>({
    nickname: '',
    avatar: ''
  })

  /** 用户昵称 */
  const name = computed(() => userInfo.nickname)

  /** 用户头像 */
  const avatar = computed(() => userInfo.avatar)

  /** 用户令牌 */
  const token = ref<string>(getToken() || '')

  /** 用户角色列表 */
  const roles = ref<string[]>([])

  /** 上次操作时间与IP（从 getUserInfo 获取） */
  const lastOperationTime = ref<string>('')
  const lastOperationIP = ref<string>('')

  /** 用户ID */
  const uid = ref<number>(0)

  /** 用户权限列表 */
  const permissions = ref<string[]>([])

  /** 重置用户令牌 - 清除令牌并重置路由权限标志 */
  const resetToken = () => {
    token.value = ''
    uid.value = 0
    roles.value = []
    permissions.value = []
    clearToken()
  }

  /**
   * 用户登录
   * @description 处理用户登录请求并保存令牌
   * @param {LoginParams} params - 登录参数
   * @throws {Error} 当登录失败时抛出错误
   */
  const applyAccessToken = (newToken: string) => {
    if (!newToken) throw new Error('登录响应缺少访问令牌')
    setToken(newToken)
    token.value = newToken
  }

  const login = async (params: LoginParams): Promise<void> => {
    // 失败直接向上抛：2FA 验证是正常业务分支（登录页弹窗处理），
    // 其他失败拦截器已弹 Message 提示，这里不再往控制台输出错误
    const res = await loginApi(params)
    const { accessToken: newToken } = res.data
    applyAccessToken(newToken)
  }

  /** 使用发现式 Passkey 完成无用户名登录 */
  const loginWithPasskey = async (): Promise<void> => {
    const optionsResponse = await getPasskeyAuthOptions()
    const sessionId = optionsResponse.data?.sessionId
    const options = optionsResponse.data?.options
    if (!sessionId || !options) throw new Error('无法获取通行密钥登录请求')
    const credential = await authenticateWithPasskey(options)
    const response = await verifyPasskeyAuth(sessionId, credential)
    applyAccessToken(response.data.accessToken)
  }

  /**
   * 用户退出
   * @description 处理用户退出请求并清除状态
   * @returns {Promise<boolean>} 退出是否成功
   */
  const logout = async (): Promise<boolean> => {
    let remoteSucceeded = true
    try {
      await logoutApi()
    } catch {
      remoteSucceeded = false
      console.error('退出接口调用失败，已清除本地登录状态')
    } finally {
      resetToken()
      resetRouter()
    }
    return remoteSucceeded
  }

  /**
   * 获取用户信息
   * @description 获取用户详细信息，包括角色和权限
   * @throws {Error} 当获取用户信息失败时抛出错误
   */
  const getInfo = async (): Promise<void> => {
    try {
      const res = await getUserInfoApi()
      const { nickname, avatar: userAvatar, roles: userRoles, permissions: userPermissions } = res.data
      const anyData = res.data as any
      lastOperationTime.value = anyData.lastOperationTime || anyData.lastOperationAt || ''
      lastOperationIP.value = anyData.lastOperationIP || anyData.lastOperationIp || ''
      uid.value = anyData.uid || 0

      // 更新用户基本信息
      userInfo.nickname = nickname
      userInfo.avatar = userAvatar

      // 更新用户角色和权限
      if (userRoles?.length) {
        roles.value = userRoles
        permissions.value = userPermissions || []
      }
    } catch (error) {
      console.error('获取用户信息失败:', error)
      throw error
    }
  }

  /**
   * 更新令牌（仅用于开发测试）
   * @description 用于模拟令牌过期场景
   * @param {string} value - 新的令牌值
   */
  const editToken = (value: string): void => {
    token.value = value
    setToken(value)
  }

  return {
    userInfo,
    name,
    avatar,
    token,
    uid,
    roles,
    permissions,
    lastOperationTime,
    lastOperationIP,
    login,
    loginWithPasskey,
    logout,
    getInfo,
    resetToken,
    editToken
  }
}

/**
 * 用户状态管理 Store
 * @description 创建用户相关的状态管理 store，使用 localStorage 进行持久化存储
 */
export const useUserStore = defineStore('user', storeSetup, {
  persist: {
    pick: ['token'],
    storage: localStorage
  }
})
