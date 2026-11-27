/// <reference types="vite/client" />

/** 声明环境变量的类型 */
interface ImportMetaEnv {
  readonly VITE_API_PREFIX: string
  /** 后端服务地址，开发环境填写完整 URL（如 http://x.x.x.x:8080），生产环境填写相对路径（如 /api） */
  readonly VITE_API_BASE_URL: string
  readonly VITE_BASE: string
  /** WebSocket 专用地址（可选，不填则复用 VITE_API_BASE_URL） */
  readonly VITE_WS_URL?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
