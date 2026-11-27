/**
 * 聊天相关类型定义
 */

// 消息类型
export const MessageType = {
  Text: 1, // 文本
  Image: 2, // 图片
  File: 3, // 文件
  Voice: 4, // 语音
  System: 5 // 系统消息
} as const

// eslint-disable-next-line ts/no-redeclare
export type MessageType = (typeof MessageType)[keyof typeof MessageType]

/**
 * 聊天文件附件元信息
 */
export interface ChatFileMeta {
  url: string
  name: string
  size: number
  ext: string
}

/**
 * 聊天消息
 */
export interface ChatMessage {
  id: number
  msg_id: string
  sender_uid: number
  receiver_uid: number
  type: MessageType
  content: string
  images?: string[] // 图片 URL 列表
  files?: ChatFileMeta[] // 文件附件列表
  created_at: number
  sender_name?: string // 发送者名称
  sender_avatar?: string // 发送者头像
  is_mine?: boolean // 是否是我发的消息（前端计算）
  status?: 'uploading' | 'failed' | 'sent' // 本地发送态（乐观消息用，服务器不返回）
}

/**
 * 角色标签类型
 */
export type TargetRole = 'system_admin' | 'superior' | 'subordinate'

/**
 * 会话列表项
 */
export interface ChatSession {
  target_uid: number
  target_name: string
  target_avatar: string
  last_msg_content: string
  last_msg_time: number
  unread_count: number
  target_role?: TargetRole // 目标用户角色标签
}

/**
 * 聊天图片上传结果
 */
export interface ChatImageUploadResult {
  total: number
  uploaded: number
  results: Array<{
    index: number
    url: string
    filename: string
    ok: boolean
    err?: string
  }>
}

/**
 * 聊天文件上传结果
 */
export interface ChatFileUploadResult {
  total: number
  uploaded: number
  results: Array<ChatFileMeta & {
    index: number
    ok: boolean
    err?: string
  }>
}
