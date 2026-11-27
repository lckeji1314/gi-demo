import http from '@/utils/http'

export interface YouyouRuntimeConfig {
  // prices 为真实单价(后端已乘用户费率并按全局精度 jg_price_scale 取整);
  // scale 为价格小数位。前端只按数量乘、并按 scale 显示。不返回费率/余额。
  prices: Record<string, number>
  scale: number
}

function fetchYouyouRuntimeConfig() {
  return http.get<YouyouRuntimeConfig>('/youyou/config')
}

let cachedConfig: ReturnType<typeof fetchYouyouRuntimeConfig> | null = null

// 配置一次性获取并缓存:各模块、多次 tab 切换共享同一结果,不重复请求 /youyou/config。
// 仅在请求失败时清缓存以便下次重试。
export function getYouyouRuntimeConfig() {
  if (!cachedConfig) {
    cachedConfig = fetchYouyouRuntimeConfig()
    cachedConfig.catch(() => {
      cachedConfig = null
    })
  }
  return cachedConfig
}
