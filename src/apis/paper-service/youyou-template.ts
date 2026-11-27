import http from '@/utils/http'

// ================================
// 优优 模板管理 API（纯 CRUD 透传，无计费）。独立成文件，不复用共享 youyou.ts。
// 后端路由组前缀 /youyou，见 handler_youyou_template.go 顶部 ROUTES 声明。
// 模板 ID 为字符串（上游 template-xxx 格式）。PUT/DELETE 经 http.request 发送。
// ================================

export interface YouyouTemplateConfig {
  [k: string]: any
}

export interface YouyouTemplate {
  id: string
  name: string
  isPublic: boolean
  isReadOnly: boolean
  userId: string | number | null
  config: YouyouTemplateConfig
  previewImage?: string
  cover_path?: string
  cover_filename?: string
  createdAt?: string
  updatedAt?: string
  source?: string
  [k: string]: any
}

export interface YouyouTemplateListResult {
  items: YouyouTemplate[]
}

export interface YouyouTemplateListParams {
  is_public?: boolean | string
  user_id?: string | number
  search?: string
}

export interface YouyouTemplateSavePayload {
  name: string
  config: YouyouTemplateConfig
  isPublic?: boolean
}

// 1. 列表
export function getYouyouTemplateList(params?: YouyouTemplateListParams) {
  return http.get<YouyouTemplateListResult>('/youyou/templates/list', params)
}

// 3. 新建（返回 { id }）
export function createYouyouTemplate(data: YouyouTemplateSavePayload) {
  return http.post<{ id: string }>('/youyou/templates/create', data)
}

// 4. 更新
export function updateYouyouTemplate(id: string, data: Partial<YouyouTemplateSavePayload>) {
  return http.request({ url: `/youyou/templates/${encodeURIComponent(id)}`, method: 'put', data })
}

// 5. 删除
export function deleteYouyouTemplate(id: string) {
  return http.request({ url: `/youyou/templates/${encodeURIComponent(id)}`, method: 'delete' })
}

// 6. 上传封面（multipart，.docx ≤ 10MB）
export function uploadYouyouTemplateCover(id: string, file: File) {
  const form = new FormData()
  form.append('file', file)
  return http.post<{ path?: string, filename?: string }>(
    `/youyou/templates/${encodeURIComponent(id)}/upload-cover`,
    form,
    { headers: { 'Content-Type': 'multipart/form-data' } }
  )
}

// 7. 删除封面
export function deleteYouyouTemplateCover(id: string) {
  return http.request({ url: `/youyou/templates/${encodeURIComponent(id)}/cover`, method: 'delete' })
}

// 8. 解析格式（multipart，.docx ≤ 10MB，解析后回写模板 config）
export function parseYouyouTemplateFormat(id: string, file: File) {
  const form = new FormData()
  form.append('file', file)
  return http.post(
    `/youyou/templates/${encodeURIComponent(id)}/parse-format`,
    form,
    {
      headers: { 'Content-Type': 'multipart/form-data' },
      // 上游需 AI 解析 docx 格式，耗时常超默认 30s，放宽到 5 分钟。
      timeout: 5 * 60 * 1000
    }
  )
}
