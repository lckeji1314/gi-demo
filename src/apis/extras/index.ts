import type {
  CategoryParams,
  CategoryResponse,
  DockPluginResponse,
  PriceDescriptionItem,
  PriceDescriptionParams,
  PriceDescriptionResponse,
  RecentUpdateParams,
  RecentUpdateResponse,
  ReplyTicketParams,
  SystemLogParams,
  SystemLogResponse,
  TicketListParams,
  TicketListResponse
} from './type'
import http from '@/utils/http'

export type * from './type'

/** 获取系统日志列表 */
export const getSystemLogs = (params?: SystemLogParams) => {
  return http.get<SystemLogResponse>('/extras/logs/list', params)
}

/** 获取近期变动列表 */
export const getRecentUpdates = (params?: RecentUpdateParams) => {
  return http.get<RecentUpdateResponse>('/extras/recent-updates/list', params)
}

/** 获取价格说明列表 */
export const getPriceDescriptions = (params?: PriceDescriptionParams) => {
  return http.get<PriceDescriptionResponse>('/extras/price-description/list', params)
}

/** 导出价格说明数据 */
export const exportPriceDescriptions = (params?: PriceDescriptionParams) => {
  return http.get<{ records: PriceDescriptionItem[] }>('/extras/price-description/export', params)
}

/** 获取对接插件列表 */
export const getDockPlugins = () => {
  return http.get<DockPluginResponse>('/extras/plugins/list')
}

/** 下载对接插件 */
export const downloadDockPlugin = async (fileName: string, originalName?: string) => {
  if (!fileName.trim()) throw new Error('下载链接不可用，请刷新列表')
  const response = await fetch(`${import.meta.env.VITE_API_PREFIX}/extras/plugins/download/${encodeURIComponent(fileName)}`, { credentials: 'omit' })
  if (!response.ok) {
    let message = '下载失败'
    const contentType = response.headers.get('Content-Type') || ''
    if (contentType.includes('application/json')) {
      try {
        const data = await response.json()
        message = data?.message || message
      } catch {}
    }
    throw new Error(message)
  }

  const blob = await response.blob()
  const filename = getFilenameFromDisposition(response.headers.get('Content-Disposition')) || originalName || fileName
  const blobUrl = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = blobUrl
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(blobUrl)
}

function getFilenameFromDisposition(disposition: string | null) {
  if (!disposition) return ''
  const utf8Match = disposition.match(/filename\*=UTF-8''([^;]+)/i)
  if (utf8Match?.[1]) {
    try {
      return decodeURIComponent(utf8Match[1])
    } catch {
      return utf8Match[1]
    }
  }
  const fallbackMatch = disposition.match(/filename="?([^";]+)"?/i)
  return fallbackMatch?.[1] || ''
}

/** 获取分类列表 */
export const getCategories = (params?: CategoryParams) => {
  return http.get<CategoryResponse>('/order/categories', params)
}

/** 获取工单列表 */
export const getTicketList = (params?: TicketListParams) => {
  return http.get<TicketListResponse>('/extras/tickets/list', params)
}

/** 回复工单 */
export const replyTicket = (params: ReplyTicketParams, config?: { silent?: boolean }) => {
  return http.post('/extras/tickets/reply', params, config)
}

/** 删除工单（单个/批量共用） */
export const deleteTicket = (data: { ids: string[] }) => {
  return http.post('/extras/tickets/delete', data)
}
