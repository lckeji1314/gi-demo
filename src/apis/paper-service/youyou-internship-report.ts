import type { AxiosRequestConfig } from 'axios'
import http, { fetchWithAuth } from '@/utils/http'

// ================================
// 优优 实习报告 独立页 API。镜像 youyou-internship.ts 报告段：异步提交 → 轮询状态 → 二进制下载 → 历史。
// 后端路由：/youyou/internship/report/{generate,status,download,history}，见 handler_youyou_internship.go。
// ================================

export interface YouyouInternshipReportParams {
  company: string
  department?: string
  position: string
  mentor?: string
  start_date?: string
  end_date?: string
  work_content?: string
  word_count: 3000 | 5000
}

export interface YouyouInternshipReportStatus {
  status: string
  filename?: string
  progress?: number
  message?: string
  download_expired?: boolean | number
  [k: string]: any
}

export interface YouyouInternshipReportHistoryRow {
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

export interface YouyouInternshipReportHistoryResult {
  records: YouyouInternshipReportHistoryRow[]
  total: number
}

export function generateYouyouInternshipReport(data: YouyouInternshipReportParams) {
  return http.post<{ task_id: string }>('/youyou/internship/report/generate', data)
}

export function getYouyouInternshipReportStatus(taskId: string) {
  return http.get<YouyouInternshipReportStatus>(`/youyou/internship/report/status/${encodeURIComponent(taskId)}`, undefined, { silent: true })
}

export function getYouyouInternshipReportHistory(params: { page?: number, pageSize?: number }, config?: AxiosRequestConfig) {
  return http.get<YouyouInternshipReportHistoryResult>('/youyou/internship/report/history', params, config)
}

// 下载报告文档（二进制流，浏览器另存为）。
export async function downloadYouyouInternshipReport(taskId: string) {
  const response = await fetchWithAuth(
    `${import.meta.env.VITE_API_PREFIX}/youyou/internship/report/download/${encodeURIComponent(taskId)}`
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
