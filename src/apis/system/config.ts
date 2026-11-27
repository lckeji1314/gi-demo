import http from '@/utils/http'

export interface ConfigItem {
  configKey: string
  configValue: string
  configured?: boolean
}

export function getPublicCustomAssets() {
  return http.get<ConfigItem[]>('/system/config/public')
}

export function getConfigList() {
  return http.get<ConfigItem[]>('/system/config/getList')
}

export function updateConfigBatch(items: ConfigItem[]) {
  return http.post('/system/config/updateBatch', items) // 注意：去掉了大括号
}

/** 存储桶运行状态（不含密钥明文） */
export interface S3StorageStatus {
  enabled: boolean
  bucket: string
  region: string
  endpoint: string
  publicUrl: string
  pathStyle: boolean
  prefix: string
  secretConfigured: boolean
}

export function getS3Status() {
  return http.get<S3StorageStatus>('/system/config/s3/status')
}

export function testS3Connection() {
  return http.post('/system/config/s3/test')
}
