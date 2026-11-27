/**
 * 为后端 /uploads/ 图片追加 ?thumb=N 参数，请求服务端按需生成的缩略图。
 * 仅处理本站（相对或绝对）/uploads/ 路径；blob:、data:、其他外链原样返回。
 * 后端生成失败时会自动回退原图，因此该函数总是安全的。
 */
export type ThumbSize = 64 | 128 | 256 | 512

export function thumbUrl(url: string | undefined | null, size: ThumbSize): string {
  if (!url) return ''
  if (url.startsWith('blob:') || url.startsWith('data:')) return url

  const isRelative = url.startsWith('/')
  const appOrigin = typeof window === 'undefined' ? undefined : window.location.origin
  if (!isRelative && !appOrigin) return url

  try {
    const parsed = new URL(url, appOrigin ?? 'http://local')
    if (parsed.pathname.startsWith('/uploads/') && (isRelative || parsed.origin === appOrigin)) {
      parsed.searchParams.set('thumb', String(size))
      return isRelative ? `${parsed.pathname}${parsed.search}${parsed.hash}` : parsed.toString()
    }
  } catch {
    return url
  }

  return url
}
