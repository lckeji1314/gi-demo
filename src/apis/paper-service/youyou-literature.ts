import type { AxiosRequestConfig } from 'axios'
import http, { fetchWithAuth } from '@/utils/http'

// ================================
// 优优 文献综述 API。独立成文件，不复用共享 youyou.ts。
// 后端路由组前缀 /youyou，见 handler_youyou_literature.go 顶部 ROUTES 声明。
// 关键词/搜索同步透传(无计费)；生成异步(成功后按千字计费)；状态轮询(failed 自动退款)；下载二进制。
// ================================

export interface YouyouLiteratureItem {
  id?: string
  title?: string
  authors?: string | string[]
  journal?: string
  source?: string
  year?: string | number
  type?: string
  abstract?: string
  volume?: string
  issue?: string
  first_page?: string
  last_page?: string
  formatted_ref?: string
  isPasted?: boolean
  [k: string]: any
}

export interface YouyouLiteratureSearchResult {
  items?: YouyouLiteratureItem[]
  [k: string]: any
}

export interface YouyouLiteratureGenerateParams {
  title: string
  word_count: number
  selected_literature: YouyouLiteratureItem[]
}

export interface YouyouLiteratureStatus {
  status: string
  progress?: number
  message?: string
  download_url?: string
  content?: string
  references?: string
  [k: string]: any
}

export interface YouyouLiteratureHistoryRow {
  id: number
  uid: number
  service_type: string
  task_id: string
  title: string
  word_count: number
  final_price: string
  status: string
  download_url: string
  create_time: string
}

export interface YouyouLiteratureHistoryResult {
  records: YouyouLiteratureHistoryRow[]
  total: number
}

// 1. AI 生成关键词（同步）
export function generateYouyouLiteratureKeywords(data: { title: string }) {
  return http.post<{ keywords: string[] }>('/youyou/literature/keywords', data)
}

// 2. 搜索中文文献（同步）
export function searchYouyouLiterature(data: { keyword: string }) {
  return http.post<YouyouLiteratureSearchResult>('/youyou/literature/search', data)
}

// 3. 搜索英文文献（同步）
export function searchYouyouLiteratureEnglish(data: { title: string, keywords: string[], count?: number }) {
  return http.post<YouyouLiteratureSearchResult>('/youyou/literature/search-english', data)
}

// 4. 提交综述生成（异步，返回 task_id）
export function generateYouyouLiterature(data: YouyouLiteratureGenerateParams) {
  return http.post<{ task_id: string }>('/youyou/literature/generate', data)
}

// 5. 查询任务状态（轮询）
export function getYouyouLiteratureStatus(taskId: string, silent = false) {
  return http.get<YouyouLiteratureStatus>(`/youyou/literature/status/${encodeURIComponent(taskId)}`, undefined, { silent })
}

// 7. 历史列表（本地分页）
export function getYouyouLiteratureHistory(params: { page?: number, pageSize?: number }, config?: AxiosRequestConfig) {
  return http.get<YouyouLiteratureHistoryResult>('/youyou/literature/history', params, config)
}

// 8. 删除任务（上游 + 本地）。http 默认导出无 delete，走 request 指定 method。
export function deleteYouyouLiterature(taskId: string) {
  return http.request({ method: 'delete', url: `/youyou/literature/${encodeURIComponent(taskId)}` })
}

// 6. 下载结果（二进制流，浏览器另存为）
export async function downloadYouyouLiterature(taskId: string, title?: string) {
  const response = await fetchWithAuth(
    `${import.meta.env.VITE_API_PREFIX}/youyou/literature/download/${encodeURIComponent(taskId)}`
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
  const fallback = title ? `文献综述-${title}.docx` : `${taskId}.docx`
  const filename = getFilenameFromDisposition(response.headers.get('Content-Disposition')) || fallback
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
