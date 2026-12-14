import type { AxiosRequestConfig } from 'axios'
import http, { fetchWithAuth } from '@/utils/http'

// ================================
// 优优 智能降重 API（统一页：降重复率 / 降AIGC率 / 降重+降AIGC / 润色修改）。
// 镜像 youyou-paper.ts，独立成文件。后端路由组前缀 /youyou。
// 与上游 youyou_dedup.php 一致：
//   - 文本 + 非润色 → rewrite_text（同步，返回 rewritten）
//   - 文本 + 润色   → polish_text（同步，返回 polished）
//   - 文档 + 非润色 → rewrite_document（异步 task_id）+ rewrite 状态/下载
//   - 文档 + 润色   → polish_document（异步 task_id）+ polish 状态/下载
// 润色复用已有的 /youyou/polish/* 后端接口（润色是降重页的一个模式，不再单独成页）。
// 见 handler_youyou_dedup.go / handler_youyou_polish.go 顶部 ROUTES 声明。
// ================================

export type RewriteMode = 'duplicate' | 'aigc' | 'both' | 'polish'

export interface YouyouRewriteTextParams {
  text: string
  mode?: RewriteMode
  platform?: string
  language?: string
}

export interface YouyouRewriteTextResult {
  rewritten: string
  task_id: string
}

export interface YouyouPolishTextResult {
  polished: string
  task_id: string
  word_count: number
}

export interface YouyouRewriteStatus {
  status: string
  filepath?: string
  progress?: number
  message?: string
  [k: string]: any
}

export interface YouyouRewriteHistoryRow {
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

export interface YouyouRewriteHistoryResult {
  records: YouyouRewriteHistoryRow[]
  total: number
}

// 1a. 文本改写（同步，duplicate/aigc/both，返回 rewritten）
export function rewriteYouyouText(data: YouyouRewriteTextParams) {
  return http.post<YouyouRewriteTextResult>('/youyou/dedup/text', data)
}

// 1b. 文本润色（同步，polish 模式，返回 polished）
export function polishYouyouText(data: { text: string, requirements: string }) {
  return http.post<YouyouPolishTextResult>('/youyou/polish/text', data)
}

// 2a. 文档改写（异步上传，duplicate/aigc/both，返回 task_id）。word_count 由前端预解析后传入计费。
export function rewriteYouyouDocument(file: File, mode: RewriteMode, platform: string, wordCount: number, language = 'zh') {
  const form = new FormData()
  form.append('file', file)
  form.append('mode', mode)
  form.append('platform', platform)
  form.append('language', language)
  form.append('word_count', String(wordCount))
  return http.post<{ task_id: string }>('/youyou/dedup/document', form, {
    headers: { 'Content-Type': 'multipart/form-data' }
  })
}

// 2b. 文档润色（异步上传，polish 模式，返回 task_id）
export function polishYouyouDocument(file: File, requirements: string, wordCount: number) {
  const form = new FormData()
  form.append('file', file)
  form.append('requirements', requirements)
  if (wordCount > 0) form.append('word_count', String(wordCount))
  return http.post<{ task_id: string, word_count: number }>('/youyou/polish/document', form, {
    headers: { 'Content-Type': 'multipart/form-data' }
  })
}

// 3a. 查询文档改写任务状态（轮询）
export function getYouyouRewriteStatus(taskId: string) {
  return http.get<YouyouRewriteStatus>(`/youyou/dedup/status/${encodeURIComponent(taskId)}`, undefined, { silent: true })
}

// 3b. 查询文档润色任务状态（轮询）
export function getYouyouPolishStatus(taskId: string) {
  return http.get<YouyouRewriteStatus>(`/youyou/polish/status/${encodeURIComponent(taskId)}`, undefined, { silent: true })
}

// 4. 历史列表（本地分页，含文本/文档改写 + 文本/文档润色）
export function getYouyouRewriteHistory(params: { page?: number, pageSize?: number }, config?: AxiosRequestConfig) {
  return http.get<YouyouRewriteHistoryResult>('/youyou/dedup/history', params, config)
}

// 5a. 下载文档改写结果（二进制流，浏览器另存为）
export function downloadYouyouRewrite(taskId: string) {
  return downloadYouyouBinary(`/youyou/dedup/download/${encodeURIComponent(taskId)}`, taskId)
}

// 5b. 下载文档润色结果（二进制流，浏览器另存为）
export function downloadYouyouPolish(taskId: string) {
  return downloadYouyouBinary(`/youyou/polish/download/${encodeURIComponent(taskId)}`, taskId)
}

async function downloadYouyouBinary(path: string, taskId: string) {
  const response = await fetchWithAuth(`${import.meta.env.VITE_API_PREFIX}${path}`)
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
