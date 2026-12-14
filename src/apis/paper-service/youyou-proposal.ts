import type { AxiosRequestConfig } from 'axios'
import http, { fetchWithAuth } from '@/utils/http'

// ================================
// 优优 开题报告生成 API。镜像 youyou-taskbook.ts，独立成文件。
// 后端路由组前缀 /youyou，见 handler_youyou_proposal.go 顶部 ROUTES 声明。
// ================================

export interface YouyouProposalByTitleParams {
  title: string
  major?: string
  author_name?: string
  requirements?: string
}

export interface YouyouProposalStatus {
  status: string
  progress?: number
  message?: string
  filename?: string
  [k: string]: any
}

export interface YouyouProposalHistoryRow {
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
  // 前端运行时附加字段（轮询时填充，非后端返回）
  progress?: number
  message?: string
}

export interface YouyouProposalHistoryResult {
  records: YouyouProposalHistoryRow[]
  total: number
}

// 1. 按标题生成（异步，返回 task_id）
export function generateYouyouProposalByTitle(data: YouyouProposalByTitleParams) {
  return http.post<{ task_id: string }>('/youyou/proposal/generate-by-title', data)
}

// 2. 按文件生成（multipart file，异步，返回 task_id）
export function generateYouyouProposalByFile(file: File) {
  const form = new FormData()
  form.append('file', file)
  return http.post<{ task_id: string }>('/youyou/proposal/generate-by-file', form, {
    headers: { 'Content-Type': 'multipart/form-data' }
  })
}

// 3. 查询任务状态（轮询）
export function getYouyouProposalStatus(taskId: string) {
  return http.get<YouyouProposalStatus>(`/youyou/proposal/status/${encodeURIComponent(taskId)}`, undefined, { silent: true })
}

// 4. 历史列表（本地分页）
export function getYouyouProposalHistory(params: { page?: number, pageSize?: number }, config?: AxiosRequestConfig) {
  return http.get<YouyouProposalHistoryResult>('/youyou/proposal/history', params, config)
}

// 5. 删除任务（上游 DELETE + 本地删除）
export function deleteYouyouProposal(taskId: string) {
  return http.request({ url: `/youyou/proposal/task/${encodeURIComponent(taskId)}`, method: 'delete' })
}

// 6. 下载文件（二进制流，浏览器另存为）
export async function downloadYouyouProposal(taskId: string) {
  const response = await fetchWithAuth(
    `${import.meta.env.VITE_API_PREFIX}/youyou/proposal/download/${encodeURIComponent(taskId)}`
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
