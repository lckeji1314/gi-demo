import http, { fetchWithAuth } from '@/utils/http'

export type GraduationCategory = 'computer' | 'empirical'

export interface GraduationConfigParams {
  title: string
  category: GraduationCategory
  language: 'python' | 'java'
  client: 'web' | 'mp'
  word_count: number
  data_type?: string
}

export interface GraduationDimension {
  dim: string
  options: string[]
  multi?: boolean
  selected?: string
  selected_list?: string[]
}

export interface GraduationConfig {
  draft_id: string
  dimensions: GraduationDimension[]
  data_type?: string
  data_type_reason?: string
  client?: 'web' | 'mp'
}

export interface GraduationOutlineSection {
  title: string
  anchor?: string | null
  [key: string]: unknown
}

export interface GraduationOutlineChapter {
  title: string
  sections: GraduationOutlineSection[]
  [key: string]: unknown
}

export interface GraduationStatus {
  status?: string
  stage?: string
  detail?: string
  file_count?: number
  has_zip?: boolean
  paper_done?: boolean
  paper_status?: string
  paper_detail?: string
  paper_error?: string
  expired?: boolean
  download_expired?: boolean
  refunded?: boolean
}

export interface GraduationHistoryRow extends GraduationStatus {
  id: number
  draft_id?: string
  task_id: string
  order_id?: string
  title: string
  category?: GraduationCategory
  word_count?: number
  final_price: number | string
  create_time: string
}

export interface GraduationCase {
  available: boolean
  title: string
  total: number
  pages: string[]
}

const prefix = '/youyou/gradproject'
const generationOptions = { timeout: 5 * 60 * 1000, silent: true }

export function getGraduationConfig(data: GraduationConfigParams) {
  return http.post<GraduationConfig>(`${prefix}/config`, data, generationOptions)
}

export function generateGraduationDescription(draftId: string, dimensions: GraduationDimension[]) {
  return http.post<{ description: string }>(`${prefix}/description`, {
    draft_id: draftId,
    selections: dimensions.map(({ dim, selected, selected_list }) => ({ dim, selected, selected_list }))
  }, generationOptions)
}

export function getGraduationOutline(draftId: string) {
  return http.post<{ chapters: GraduationOutlineChapter[] }>(`${prefix}/outline/get`, { draft_id: draftId }, generationOptions)
}

export function saveGraduationOutline(draftId: string, chapters: GraduationOutlineChapter[]) {
  return http.post(`${prefix}/outline/save`, { draft_id: draftId, chapters }, generationOptions)
}

export function generateGraduationProject(data: {
  draft_id: string
  template_id?: string
  template_config?: Record<string, unknown>
}) {
  return http.post<{ task_id: string, order_id?: string, status?: string, stage?: string, detail?: string, charged?: boolean }>(`${prefix}/generate`, data, generationOptions)
}

export function getGraduationStatus(taskId: string) {
  return http.get<GraduationStatus>(`${prefix}/status/${encodeURIComponent(taskId)}`, undefined, { silent: true })
}

export function getGraduationHistory(params: { page: number, pageSize: number }) {
  return http.get<{ records: GraduationHistoryRow[], total: number }>(`${prefix}/history`, params, { silent: true })
}

export function getGraduationCase(category: GraduationCategory) {
  return http.get<GraduationCase>(`${prefix}/case`, { category }, { silent: true })
}

async function readBlob(response: Response) {
  if (!response.ok || response.headers.get('Content-Type')?.includes('application/json')) {
    const data = await response.json().catch(() => null)
    throw new Error(data?.message || data?.detail || '文件加载失败，请稍后重试')
  }
  return response.blob()
}

export async function getGraduationCaseImage(pageUrl: string, signal?: AbortSignal) {
  // Case assets use the local proxy; never attach account credentials to an upstream URL.
  const url = new URL(pageUrl, window.location.origin)
  const apiUrl = new URL(import.meta.env.VITE_API_PREFIX || '/', window.location.origin)
  const allowedPath = `${apiUrl.pathname.replace(/\/$/, '')}${prefix}/case/page`
  if (url.origin !== apiUrl.origin || url.pathname !== allowedPath) throw new Error('案例图片地址无效')
  const response = await fetchWithAuth(url.href, { signal })
  return URL.createObjectURL(await readBlob(response))
}

export async function downloadGraduationFile(taskId: string, type: 'zip' | 'paper') {
  const route = type === 'zip' ? 'download' : 'paper'
  const response = await fetchWithAuth(`${import.meta.env.VITE_API_PREFIX}${prefix}/${route}/${encodeURIComponent(taskId)}`)
  const blob = await readBlob(response)
  const disposition = response.headers.get('Content-Disposition') || ''
  const encodedName = disposition.match(/filename\*=UTF-8''([^;]+)/i)?.[1]
  let filename = disposition.match(/filename="?([^";]+)"?/i)?.[1] || `${taskId}.${type === 'zip' ? 'zip' : 'docx'}`
  if (encodedName) {
    try {
      filename = decodeURIComponent(encodedName)
    } catch {
      // Retain the ASCII filename when a server sends malformed encoded metadata.
    }
  }
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
