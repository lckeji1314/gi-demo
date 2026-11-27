import type { ChatMessage, ChatSession } from '@/apis/chat/type'
/**
 * @file 聊天记录 IndexedDB 缓存工具
 * @description 仅作为单纯的持久化层，所有数据修改由 Pinia (ws.ts) 内存层主导，防止双源冲突。
 */
import localforage from 'localforage'
import { toRaw } from 'vue'

const messageStore = localforage.createInstance({ name: 'gi-chat', storeName: 'messages' })
const sessionStore = localforage.createInstance({ name: 'gi-chat', storeName: 'sessions' })
const cacheKey = (ownerUid: number, key: string | number) => `${ownerUid}:${key}`

/** ================= 消息缓存 ================= */
export async function getCachedMessages(ownerUid: number, targetUid: number): Promise<ChatMessage[]> {
  if (ownerUid <= 0) return []
  try {
    return await messageStore.getItem<ChatMessage[]>(cacheKey(ownerUid, targetUid)) || []
  } catch { return [] }
}

export async function saveMessagesToCache(ownerUid: number, targetUid: number, messages: ChatMessage[]): Promise<void> {
  if (ownerUid <= 0) return
  try {
    // toRaw 瞬间剥离 Vue 响应式 Proxy，无任何性能开销
    await messageStore.setItem(cacheKey(ownerUid, targetUid), toRaw(messages))
  } catch { /* ignore */ }
}

/** ================= 会话缓存 ================= */
export async function getCachedSessions(ownerUid: number): Promise<ChatSession[]> {
  if (ownerUid <= 0) return []
  try {
    return await sessionStore.getItem<ChatSession[]>(cacheKey(ownerUid, 'session_list')) || []
  } catch { return [] }
}

export async function saveSessionsToCache(ownerUid: number, sessions: ChatSession[]): Promise<void> {
  if (ownerUid <= 0) return
  try {
    await sessionStore.setItem(cacheKey(ownerUid, 'session_list'), toRaw(sessions))
  } catch { /* ignore */ }
}

/** ================= 全局清理 ================= */
export async function clearAllChatCache(): Promise<void> {
  await Promise.all([messageStore.clear(), sessionStore.clear()])
}
