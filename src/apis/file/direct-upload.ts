import http from '@/utils/http'

export type DirectUploadKind = 'gallery' | 'avatar' | 'chat' | 'chatfile'

export interface UploadPresign {
  enabled: boolean
  uploadUrl?: string
  method?: string
  headers?: Record<string, string>
  url?: string
  filename?: string
  name?: string
  ext?: string
  size?: number
}

/** Requests short-lived upload URLs; null means S3 is disabled. */
export async function prepareDirectUploads(files: File[], kind: DirectUploadKind): Promise<UploadPresign[] | null> {
  if (files.length === 0) return []

  const request = (file: File) => http.post<UploadPresign>('/upload/presign', {
    kind,
    filename: file.name,
    contentType: file.type || 'application/octet-stream',
    size: file.size
  }, { silent: true })

  const first = (await request(files[0])).data
  if (!first.enabled) return null

  const rest = await Promise.all(files.slice(1).map(async (file) => (await request(file)).data))
  const presigns = [first, ...rest]
  if (presigns.some((item) => !item.enabled || !item.uploadUrl || !item.url)) {
    throw new Error('获取直传地址失败，请重试')
  }
  return presigns
}

/** Uploads only to the signed object URL, without site cookies or authorization. */
export async function putFileToStorage(file: File, presign: UploadPresign): Promise<void> {
  if (!presign.uploadUrl || !presign.method) throw new Error('直传地址无效')

  let response: Response
  try {
    response = await fetch(presign.uploadUrl, {
      method: presign.method,
      headers: presign.headers || {},
      body: file,
      credentials: 'omit'
    })
  } catch {
    throw new Error('无法直传存储桶，请检查桶 CORS 设置和网络连接')
  }
  if (!response.ok) throw new Error(`存储桶返回 HTTP ${response.status}`)
}
