/**
 * 聊天相关 API
 */
import type { ChatFileUploadResult, ChatImageUploadResult } from './type'
import { prepareDirectUploads, putFileToStorage } from '@/apis/file/direct-upload'
import http from '@/utils/http'

/**
 * 上传聊天图片
 * @param files 文件列表
 * @returns 上传结果
 */
export async function uploadChatImages(files: File[]) {
  const presigns = await prepareDirectUploads(files, 'chat')
  if (presigns === null) return uploadChatImagesViaServer(files)

  const results = await Promise.all(presigns.map(async (presign, index) => {
    try {
      await putFileToStorage(files[index], presign)
      return {
        index,
        url: presign.url || '',
        filename: presign.filename || files[index].name,
        ok: true
      }
    } catch (error) {
      return {
        index,
        url: '',
        filename: presign.filename || files[index].name,
        ok: false,
        err: error instanceof Error ? error.message : '上传失败'
      }
    }
  }))

  return {
    code: 200,
    success: true,
    message: '上传完成',
    data: { total: files.length, uploaded: results.filter((item) => item.ok).length, results }
  }
}

/** Legacy multipart uploader used when S3 is disabled. */
function uploadChatImagesViaServer(files: File[]) {
  const formData = new FormData()
  files.forEach((file) => {
    formData.append('files', file)
  })
  return http.post<ChatImageUploadResult>(
    '/chat/uploadImage',
    formData,
    { headers: { 'Content-Type': 'multipart/form-data' }, silent: true }
  )
}

/**
 * 上传聊天文件
 * @param files 文件列表
 * @returns 上传结果
 */
export async function uploadChatFiles(files: File[]) {
  const presigns = await prepareDirectUploads(files, 'chatfile')
  if (presigns === null) return uploadChatFilesViaServer(files)

  const results = await Promise.all(presigns.map(async (presign, index) => {
    try {
      await putFileToStorage(files[index], presign)
      return {
        index,
        url: presign.url || '',
        name: presign.name || files[index].name,
        size: presign.size ?? files[index].size,
        ext: presign.ext ?? '',
        ok: true
      }
    } catch (error) {
      return {
        index,
        url: '',
        name: presign.name || files[index].name,
        size: presign.size ?? files[index].size,
        ext: presign.ext ?? '',
        ok: false,
        err: error instanceof Error ? error.message : '上传失败'
      }
    }
  }))

  return {
    code: 200,
    success: true,
    message: '上传完成',
    data: { total: files.length, uploaded: results.filter((item) => item.ok).length, results }
  }
}

function uploadChatFilesViaServer(files: File[]) {
  const formData = new FormData()
  files.forEach((file) => {
    formData.append('files', file)
  })
  return http.post<ChatFileUploadResult>(
    '/chat/uploadFile',
    formData,
    { headers: { 'Content-Type': 'multipart/form-data' }, silent: true }
  )
}
