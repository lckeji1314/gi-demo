import type { AxiosRequestConfig } from 'axios'
import http, { fetchWithAuth } from '@/utils/http'

// ================================
// 优优 任务书生成 API。镜像 youyou-paper.ts，独立成文件。
// 后端路由组前缀 /youyou，见 handler_youyou_taskbook.go 顶部 ROUTES 声明。
// ================================

export interface YouyouTaskbookByTitleParams {
  title: string
  major?: string
  author_name?: string
  requirements?: string
}

export interface YouyouTaskbookStatus {
  status: string
  progress?: number
  message?: string
  filename?: string
  [k: string]: any
}

export interface YouyouTaskbookHistoryRow {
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

export interface YouyouTaskbookHistoryResult {
  records: YouyouTaskbookHistoryRow[]
  total: number
}

// 1. 按标题生成（异步，返回 task_id）
export function generateYouyouTaskbookByTitle(data: YouyouTaskbookByTitleParams) {
  return http.post<{ task_id: string }>('/youyou/taskbook/generate-by-title', data)
}

// 2. 按文件生成（multipart file，异步，返回 task_id）
export function generateYouyouTaskbookByFile(file: File) {
  const form = new FormData()
  form.append('file', file)
  return http.post<{ task_id: string }>('/youyou/taskbook/generate-by-file', form, {
    headers: { 'Content-Type': 'multipart/form-data' }
  })
}

// 3. 查询任务状态（轮询）
export function getYouyouTaskbookStatus(taskId: string) {
  return http.get<YouyouTaskbookStatus>(`/youyou/taskbook/status/${encodeURIComponent(taskId)}`, undefined, { silent: true })
}

// 4. 历史列表（本地分页）
export function getYouyouTaskbookHistory(params: { page?: number, pageSize?: number }, config?: AxiosRequestConfig) {
  return http.get<YouyouTaskbookHistoryResult>('/youyou/taskbook/history', params, config)
}

// 5. 删除任务（上游 DELETE + 本地删除）
export function deleteYouyouTaskbook(taskId: string) {
  return http.request({ url: `/youyou/taskbook/task/${encodeURIComponent(taskId)}`, method: 'delete' })
}

// 6. 下载文件（二进制流，浏览器另存为）
export async function downloadYouyouTaskbook(taskId: string) {
  const response = await fetchWithAuth(
    `${import.meta.env.VITE_API_PREFIX}/youyou/taskbook/download/${encodeURIComponent(taskId)}`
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
