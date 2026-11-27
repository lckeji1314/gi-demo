import http from '@/utils/http'

export interface PluginItem {
  id: number
  name: string
  description: string
  updateTime: string
  originalName: string
  fileName: string
  filePath: string
  downloadUrl: string
  fileSize: number
  createdAt: string
  updatedAt: string
}

export interface PluginListParams {
  page?: number
  pageSize?: number
  name?: string
}

export interface UpdatePluginParams {
  id: number
  name: string
  description: string
  updateTime: string
  file?: File
}

export function getPluginList(params?: PluginListParams) {
  return http.get<PageRes<PluginItem[]>>('/system/plugin/getList', params)
}

export function uploadPlugin(data: FormData) {
  return http.post<PluginItem>('/system/plugin/upload', data, {
    headers: { 'Content-Type': 'multipart/form-data' }
  })
}

export function updatePlugin(data: UpdatePluginParams) {
  if (data.file) {
    const formData = new FormData()
    formData.append('id', String(data.id))
    formData.append('name', data.name)
    formData.append('description', data.description)
    formData.append('updateTime', data.updateTime)
    formData.append('file', data.file)
    return http.post('/system/plugin/update', formData, { timeout: 5 * 60 * 1000 })
  }
  return http.post('/system/plugin/update', data)
}

export function deletePlugin(ids: number[]) {
  return http.post('/system/plugin/delete', { ids })
}

export async function downloadAdminPlugin(fileName: string, originalName?: string) {
  if (!fileName.trim()) throw new Error('下载链接不可用，请刷新列表')
  const response = await fetch(`${import.meta.env.VITE_API_PREFIX}/system/plugin/download/${encodeURIComponent(fileName)}`, { credentials: 'omit' })
  if (!response.ok) {
    let message = '下载失败'
    const contentType = response.headers.get('Content-Type') || ''
    if (contentType.includes('application/json')) {
      try {
        const data = await response.json()
        message = data?.message || message
      } catch {}
    }
    throw new Error(message)
  }

  const blob = await response.blob()
  const filename = getFilenameFromDisposition(response.headers.get('Content-Disposition')) || originalName || fileName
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
  const fallbackMatch = disposition.match(/filename="?([^";]+)"?/i)
  return fallbackMatch?.[1] || ''
}
