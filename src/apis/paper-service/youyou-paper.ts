import type { AxiosRequestConfig } from 'axios'
import http, { fetchWithAuth } from '@/utils/http'

// ================================
// 优优 论文生成 API（试点）。不复用共享 youyou.ts，独立成文件。
// 后端路由组前缀 /youyou，见 handler_youyou_paper.go 顶部 ROUTES 声明。
// ================================

export interface YouyouPaperGenerateParams {
  title: string
  word_count: number
  subject_type?: string
  sub_category?: string
  major?: string
  requirements?: string
  custom_outline?: string
  enable_chart?: boolean
  enable_table?: boolean
  enable_appendix?: boolean
  enable_citation?: boolean
  custom_references?: string | null
  generate_task_book?: boolean
  generate_proposal?: boolean
  reduce_aigc?: boolean
  aigc_platform?: string | null
  template_config?: Record<string, any> | null
  template_id?: string
}

export interface YouyouPaperStatus {
  status: string
  filepath?: string
  task_book_path?: string
  proposal_path?: string
  download_expired?: boolean
  title?: string
  [k: string]: any
}

// 1. 生成题目（同步）。vendor 以专业方向 major 文本作为入参。
export function generateYouyouPaperTitles(data: { major: string, count: number }) {
  return http.post<{ titles: string[] }>('/youyou/paper/titles', data)
}

// 2. 生成大纲（同步）。vendor 把整份 paperForm 连同 outline_level / title_format 一并发送。
export interface YouyouPaperOutlineParams {
  title: string
  word_count: number
  subject_type?: string
  sub_category?: string
  major?: string
  requirements?: string
  outline_level?: number
  title_format?: string
}

export interface YouyouOutlineSection {
  section_title?: string
  title?: string
  section_desc?: string
  description?: string
  subsections?: YouyouOutlineSubsection[]
}
export interface YouyouOutlineSubsection {
  subsection_title?: string
  title?: string
  subsection_desc?: string
  description?: string
}
export interface YouyouOutlineChapter {
  chapter_title?: string
  title?: string
  chapter_desc?: string
  description?: string
  sections?: YouyouOutlineSection[]
}

export function generateYouyouPaperOutline(data: YouyouPaperOutlineParams) {
  return http.post<{ outline: string, chapters: YouyouOutlineChapter[] }>('/youyou/paper/outline', data)
}

// 3. 提交正文生成（异步，返回 task_id）
export function generateYouyouPaper(data: YouyouPaperGenerateParams) {
  return http.post<{ task_id: string }>('/youyou/paper/generate', data)
}

// 4. 查询任务状态（轮询）
export function getYouyouPaperStatus(taskId: string) {
  return http.get<YouyouPaperStatus>(`/youyou/paper/status/${encodeURIComponent(taskId)}`, undefined, { silent: true })
}

// 6. 解析开题报告文件（同步上传）。返回 title/word_count/subject_type/sub_category/outline/references。
export interface YouyouProposalParseResult {
  title?: string
  word_count?: number
  subject_type?: string
  sub_category?: string
  references?: string
  outline?: YouyouOutlineChapter[]
}

export function parseYouyouProposal(file: File) {
  const form = new FormData()
  form.append('file', file)
  return http.post<YouyouProposalParseResult>('/youyou/paper/parse-proposal', form, {
    headers: { 'Content-Type': 'multipart/form-data' },
    // 上游需 AI 解析 docx 内容，耗时常超默认 30s，单独放宽到 5 分钟。
    timeout: 5 * 60 * 1000
  })
}

// 5. 下载文件（二进制流，浏览器另存为）。fileType: ''(正文) | 'taskbook' | 'proposal'
export async function downloadYouyouPaper(taskId: string, fileType: '' | 'taskbook' | 'proposal' = '') {
  const query = fileType ? `?file_type=${fileType}` : ''
  const response = await fetchWithAuth(
    `${import.meta.env.VITE_API_PREFIX}/youyou/paper/download/${encodeURIComponent(taskId)}${query}`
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

// ================================
// 论文管理：按需生成任务书 / 开题报告（异步，后端扣费 + 轮询状态）。
// 路由前缀 /youyou/paper-management/{taskId}/...，与 vendor PaperManagement 行为一致。
// ================================

export interface YouyouGenerateResult {
  task_id: string
  /** true 表示后端已存在该文件、本次未扣费 */
  already?: boolean
  [k: string]: any
}

export interface YouyouDocStatus {
  has_task_book?: boolean
  has_proposal?: boolean
  generating?: boolean
  message?: string
  [k: string]: any
}

// 生成任务书（异步）。成功后用 getYouyouTaskbookStatus 轮询。
export function generateYouyouTaskbook(taskId: string) {
  return http.post<YouyouGenerateResult>(`/youyou/paper-management/${encodeURIComponent(taskId)}/generate-taskbook`)
}

// 生成开题报告（异步）。成功后用 getYouyouProposalStatus 轮询。
export function generateYouyouProposal(taskId: string) {
  return http.post<YouyouGenerateResult>(`/youyou/paper-management/${encodeURIComponent(taskId)}/generate-proposal`)
}

// 查询任务书生成状态（轮询）。has_task_book=true 表示完成。
export function getYouyouTaskbookStatus(taskId: string) {
  return http.get<YouyouDocStatus>(`/youyou/paper-management/${encodeURIComponent(taskId)}/taskbook-status`, undefined, { silent: true } as AxiosRequestConfig)
}

// 查询开题报告生成状态（轮询）。has_proposal=true 表示完成。
export function getYouyouProposalStatus(taskId: string) {
  return http.get<YouyouDocStatus>(`/youyou/paper-management/${encodeURIComponent(taskId)}/proposal-status`, undefined, { silent: true } as AxiosRequestConfig)
}
