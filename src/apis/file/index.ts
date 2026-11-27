import type * as T from './type'
import http from '@/utils/http'
import { prepareDirectUploads, putFileToStorage } from './direct-upload'

export type * from './type'

/** 获取文件列表 */
export function getFileList(params: { fileType: string | number }) {
  return http.get<PageRes<T.FileItem[]>>('/file/getFileList', params)
}

// ================================
// 用户图库
// ================================

export interface GalleryItem {
  filename: string
  filePath: string
  fileSize: number
  createdAt: number
  isDefault?: boolean
}

export interface GalleryListRes {
  list: GalleryItem[]
  count: number
  used: number
  limit: number
}

/** 上传图库图片（错误不弹消息，由调用方按批量结果汇总提示） */
export function uploadGalleryImage(file: File) {
  return (async () => {
    const [presign] = await prepareDirectUploads([file], 'gallery') || []
    if (!presign) {
      const formData = new FormData()
      formData.append('file', file)
      return http.post<{ id: number, filename: string, path: string, size: number, count: number }>(
        '/gallery/upload',
        formData,
        { headers: { 'Content-Type': 'multipart/form-data' }, silent: true }
      )
    }

    await putFileToStorage(file, presign)
    return http.post<{ url: string, size: number }>('/gallery/upload/complete', { url: presign.url }, { silent: true })
  })()
}

/** 上传头像 */
export async function uploadAvatar(file: File) {
  const [presign] = await prepareDirectUploads([file], 'avatar') || []
  if (!presign) {
    const formData = new FormData()
    formData.append('file', file)
    return http.post<{ url: string }>(
      '/gallery/uploadAvatar',
      formData,
      { headers: { 'Content-Type': 'multipart/form-data' }, silent: true }
    )
  }

  await putFileToStorage(file, presign)
  return http.post<{ url: string }>('/gallery/uploadAvatar/complete', { url: presign.url }, { silent: true })
}

/** 获取图库列表 */
export function getGalleryList() {
  return http.get<GalleryListRes>('/gallery/list')
}

/** 删除图库图片 */
export function deleteGalleryImage(filename: string) {
  return http.post('/gallery/delete', { filename })
}
