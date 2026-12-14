import type { AxiosRequestConfig } from 'axios'
import http, { fetchWithAuth } from '@/utils/http'

// ================================
// 优优 实习日志 API（独立页面，对应 vendor youyou_log.php）。
// 异步提交 → 轮询状态 → 二进制下载 → 本地历史。
// 后端路由组前缀 /youyou，handler_youyou_internship.go 的 log 子类型处理器。
// ================================

export interface YouyouInternshipLogParams {
  company: string
  department?: string
  position: string
  mentor?: string
  start_date?: string
  end_date?: string
  log_count: number
  work_content?: string
}

export interface YouyouInternshipLogStatus {
  status: string
  filename?: string
  progress?: number
  message?: string
  download_expired?: boolean | number
  [k: string]: any
}

export interface YouyouInternshipLogHistoryRow {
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
  download_expired?: boolean | number
  create_time: string
}

export interface YouyouInternshipLogHistoryResult {
  records: YouyouInternshipLogHistoryRow[]
  total: number
}

export function generateYouyouInternshipLog(data: YouyouInternshipLogParams) {
  return http.post<{ task_id: string }>('/youyou/internship/log/generate', data)
}

export function getYouyouInternshipLogStatus(taskId: string) {
  return http.get<YouyouInternshipLogStatus>(`/youyou/internship/log/status/${encodeURIComponent(taskId)}`, undefined, { silent: true })
}

export function getYouyouInternshipLogHistory(params: { page?: number, pageSize?: number }, config?: AxiosRequestConfig) {
  return http.get<YouyouInternshipLogHistoryResult>('/youyou/internship/log/history', params, config)
}

// 下载文件（二进制流，浏览器另存为）。
export async function downloadYouyouInternshipLog(taskId: string) {
  const response = await fetchWithAuth(
    `${import.meta.env.VITE_API_PREFIX}/youyou/internship/log/download/${encodeURIComponent(taskId)}`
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
