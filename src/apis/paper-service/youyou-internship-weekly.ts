import type { AxiosRequestConfig } from 'axios'
import http, { fetchWithAuth } from '@/utils/http'

// ================================
// 优优 实习周志（standalone）API。1:1 还原 youyou_weekly.php：
// 异步提交 generate → 轮询 status → 二进制 download → 本地 history。
// 复用 handler_youyou_internship.go 的 weekly 处理器（service_type = internship_weekly），
// 计费 weekly_count × 单价 × addprice。后端路由组前缀 /youyou。
// ================================

export interface YouyouWeeklyParams {
  company: string
  department?: string
  position: string
  mentor?: string
  start_date: string
  end_date: string
  weekly_count: number
  work_content?: string
}

export interface YouyouWeeklyStatus {
  status: string
  filename?: string
  progress?: number
  message?: string
  download_expired?: boolean | number
  [k: string]: any
}

export interface YouyouWeeklyHistoryRow {
  id: number
  uid: number
  service_type: string
  task_id: string
  title: string
  word_count: number
  final_price: string
  status: string
  download_url: string
  ext_json: Record<string, any> | null
  create_time: string
}

export interface YouyouWeeklyHistoryResult {
  records: YouyouWeeklyHistoryRow[]
  total: number
}

export function generateYouyouWeekly(data: YouyouWeeklyParams) {
  return http.post<{ task_id: string }>('/youyou/internship/weekly/generate', data)
}

export function getYouyouWeeklyStatus(taskId: string) {
  return http.get<YouyouWeeklyStatus>(`/youyou/internship/weekly/status/${encodeURIComponent(taskId)}`, undefined, { silent: true })
}

export function getYouyouWeeklyHistory(params: { page?: number, pageSize?: number }, config?: AxiosRequestConfig) {
  return http.get<YouyouWeeklyHistoryResult>('/youyou/internship/weekly/history', params, config)
}

// 下载文件（二进制流，浏览器另存为）。
export async function downloadYouyouWeekly(taskId: string) {
  const response = await fetchWithAuth(
    `${import.meta.env.VITE_API_PREFIX}/youyou/internship/weekly/download/${encodeURIComponent(taskId)}`
  )
  if (!response.ok) {
    let message = '下载失败'
    const contentType = response.headers.get('Content-Type') || ''
    if (contentType.includes('application/json')) {
      try {
        const data = await response.json()
        message = data?.message || message
      } catch {
        /* ignore */
      }
    }
    throw new Error(message)
  }

  const blob = await response.blob()
  const filename = getFilenameFromDisposition(response.headers.get('Content-Disposition')) || `${taskId}.docx`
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
  const asciiMatch = disposition.match(/filename="?([^";]+)"?/i)
  return asciiMatch?.[1] || ''
}
