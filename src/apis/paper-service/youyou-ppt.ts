import type { AxiosRequestConfig } from 'axios'
import http, { fetchWithAuth } from '@/utils/http'

// ================================
// 优优 答辩PPT API。不复用共享 youyou.ts，独立成文件。
// 后端路由组前缀 /youyou，见 handler_youyou_ppt.go 顶部 ROUTES 声明。
// 三步流程：上传出大纲 → 更新大纲(可选) → 生成PPT(计费) → 轮询 → 下载。
// ================================

export interface YouyouPptTemplate {
  id?: string | number
  template_id?: string
  name?: string
  preview?: string
  [k: string]: any
}

export interface YouyouPptStatus {
  status: string
  progress?: number
  message?: string
  outline?: any[]
  download_url?: string
  filepath?: string
  [k: string]: any
}

export interface YouyouPptHistoryRow {
  id: number
  uid: number
  service_type: string
  task_id: string
  title: string
  final_price: string
  status: string
  download_url: string
  ext_json: Record<string, any> | null
  create_time: string
  download_expired?: boolean
}

export interface YouyouPptHistoryResult {
  records: YouyouPptHistoryRow[]
  total: number
}

// 1. 模板列表
export function getYouyouPptTemplates() {
  return http.get<{ templates: YouyouPptTemplate[] }>('/youyou/ppt/templates')
}

// 2. 上传文件出大纲（multipart，异步，返回 task_id；大纲经轮询取回）
export function uploadYouyouPpt(file: File, title: string, templateId: string) {
  const form = new FormData()
  form.append('file', file)
  form.append('title', title)
  form.append('template_id', templateId)
  return http.post<{ task_id: string }>('/youyou/ppt/upload', form, {
    headers: { 'Content-Type': 'multipart/form-data' }
  })
}

// 3. 更新大纲（可选）
export function updateYouyouPptOutline(taskId: string, outline: any[]) {
  return http.post('/youyou/ppt/update-outline', { task_id: taskId, outline })
}

// 4. 生成PPT（计费步骤，返回 task_id）
export function generateYouyouPpt(taskId: string, title?: string) {
  return http.post<{ task_id: string }>('/youyou/ppt/generate', { task_id: taskId, title })
}

// 5. 查询任务状态（轮询）
export function getYouyouPptStatus(taskId: string) {
  return http.get<YouyouPptStatus>(`/youyou/ppt/status/${encodeURIComponent(taskId)}`, undefined, { silent: true })
}

// 7. 历史列表（本地分页）
export function getYouyouPptHistory(params: { page?: number, pageSize?: number }, config?: AxiosRequestConfig) {
  return http.get<YouyouPptHistoryResult>('/youyou/ppt/history', params, config)
}

// 6. 下载 .pptx（二进制流，浏览器另存为）。后端为 POST，故 fetchWithAuth 用 POST。
export async function downloadYouyouPpt(taskId: string) {
  const response = await fetchWithAuth(
    `${import.meta.env.VITE_API_PREFIX}/youyou/ppt/download/${encodeURIComponent(taskId)}`,
    { method: 'POST' }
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
  const filename = getFilenameFromDisposition(response.headers.get('Content-Disposition')) || `${taskId}.pptx`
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
