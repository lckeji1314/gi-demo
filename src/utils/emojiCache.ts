/**
 * Emoji 图片缓存模块
 * 将 emoji 图片提前加载为 blob URL，避免重复网络请求
 */

const EMOJI_CODES = [
  '1f600.png',
  '1f603.png',
  '1f604.png',
  '1f60a.png',
  '1f60e.png',
  '1f60d.png',
  '1f618.png',
  '1f617.png',
  '1f619.png',
  '1f61a.png',
  '1f642.png',
  '1f643.png',
  '1f644.png',
  '1f621.png',
  '1f620.png',
  '1f61c.png',
  '1f61d.png',
  '1f61b.png',
  '1f61e.png',
  '1f61f.png',
  '1f622.png',
  '1f623.png',
  '1f624.png',
  '1f625.png',
  '1f626.png',
  '1f627.png',
  '1f628.png',
  '1f629.png',
  '1f62a.png',
  '1f62b.png',
  '1f62d.png',
  '1f630.png',
  '1f631.png',
  '1f632.png',
  '1f633.png',
  '1f634.png',
  '1f635.png',
  '1f636.png',
  '1f637.png',
  '1f638.png',
  '1f639.png',
  '1f63a.png',
  '1f63b.png',
  '1f63c.png',
  '1f63d.png',
  '1f63e.png',
  '1f63f.png',
  '1f640.png',
  '1f436.png',
  '1f431.png',
  '1f42d.png',
  '1f439.png',
  '1f430.png',
  '1f43a.png',
  '1f438.png',
  '1f435.png',
  '1f437.png',
  '1f43b.png',
  '1f43c.png',
  '1f434.png',
  '1f433.png',
  '1f42b.png',
  '1f418.png',
  '1f415.png',
  '1f414.png',
  '1f413.png',
  '1f423.png',
  '1f427.png',
  '1f426.png',
  '1f424.png',
  '1f425.png',
  '1f432.png',
  '1f34e.png',
  '1f34f.png',
  '1f34a.png',
  '1f34b.png',
  '1f34c.png',
  '1f34d.png',
  '1f347.png',
  '1f348.png',
  '1f349.png',
  '1f346.png',
  '1f345.png',
  '1f33d.png',
  '1f344.png',
  '1f35e.png',
  '1f356.png',
  '1f357.png',
  '1f35f.png',
  '1f355.png',
  '1f354.png',
  '1f35c.png',
  '1f35d.png',
  '1f366.png',
  '1f368.png',
  '1f367.png',
  '1f36a.png',
  '1f36b.png',
  '1f369.png',
  '1f36e.png',
  '1f36c.png',
  '1f3c0.png',
  '1f3c8.png',
  '1f3c6.png',
  '1f3c5.png',
  '1f3ae.png',
  '1f3b2.png',
  '1f3b1.png',
  '1f3af.png',
  '1f3b8.png',
  '1f3b5.png',
  '1f3b6.png',
  '1f3a3.png',
  '1f3a4.png',
  '1f3a7.png',
  '1f3a8.png',
  '1f3ac.png',
  '1f697.png',
  '1f699.png',
  '1f68c.png',
  '1f691.png',
  '1f692.png',
  '1f693.png',
  '1f683.png',
  '1f684.png',
  '1f685.png',
  '1f687.png',
  '1f6a2.png',
  '1f6a3.png',
  '1f6a4.png',
  '1f6a5.png',
  '1f6a7.png',
  '1f4f1.png',
  '1f4bb.png',
  '1f4a1.png',
  '1f4a2.png',
  '1f4a3.png',
  '1f4a4.png',
  '1f4a5.png',
  '1f4a6.png',
  '1f4a7.png',
  '1f4a8.png',
  '1f4a9.png',
  '1f4aa.png',
  '1f4ab.png',
  '1f4ac.png',
  '1f507.png',
  '1f508.png',
  '1f50a.png',
  '1f512.png',
  '1f513.png',
  '1f493.png',
  '1f49a.png',
  '1f499.png',
  '1f49c.png',
  '1f49b.png',
  '1f5a4.png',
  '1f44d.png',
  '1f44e.png',
  '1f44c.png',
  '1f44a.png',
  '1f91d.png',
  '1f44f.png',
  '1f64f.png',
  '1f44b.png',
  '1f91a.png',
  '1f919.png',
  '1f448.png',
  '1f449.png',
  '1f446.png',
  '1f447.png',
  '1f389.png',
  '1f38a.png',
  '1f388.png',
  '1f38c.png',
  '1f38d.png',
  '1f38e.png',
  '1f38f.png',
  '1f390.png',
  '1f391.png',
  '1f392.png',
  '1f393.png',
  '1f3a0.png',
  '1f3a1.png',
  '1f3a2.png',
  '1f319.png',
  '1f31e.png',
  '1f31f.png',
  '1f320.png',
  '1f30c.png',
  '1f308.png',
  '1f307.png',
  '1f30a.png',
  '1f30b.png',
  '1f300.png',
  '1f301.png',
  '1f302.png',
  '1f303.png',
  '1f304.png',
  '1f305.png',
  '1f306.png',
  '1f525.png',
  '1f49d.png',
  '1f49e.png',
  '1f49f.png',
  '1f4a0.png',
  '1f48e.png',
  '1f48f.png',
  '1f490.png',
  '1f491.png',
  '1f492.png',
  '1f495.png',
  '1f496.png',
  '1f497.png',
  '1f498.png',
  '1f91e.png',
  '1f91f.png',
  '1f918.png',
  '1f91b.png',
  '1f91c.png',
  '1f440.png',
  '1f442.png',
  '1f443.png',
  '1f444.png',
  '1f445.png',
  '1f004.png',
  '1f0cf.png',
  '1f3b4.png',
  '1f3c3.png',
  '1f3c4.png',
  '1f3ca.png',
  '26bd.png',
  '26be.png',
  '1f3be.png',
  '1f3bf.png',
  '1f3b9.png',
  '1f3b7.png',
  '1f3ba.png',
  '1f3bb.png',
  '1f3bc.png'
]

/** blob URL 缓存，key 为 code，value 为 blob URL（空字符串表示已失败） */
const blobCache = new Map<string, string>()

/**
 * 获取 emoji 图片 URL，优先返回已缓存的 blob URL
 * 加载失败或未缓存时回退到原 URL
 */
export const getEmojiBlobUrl = (code: string): string => {
  const blobUrl = blobCache.get(code)
  if (blobUrl && blobUrl !== '') return blobUrl
  return `/emoji/${code}`
}

/**
 * 预加载所有 emoji 图片为 blob URL 并缓存
 * 抽屉打开时调用一次，后续 getEmojiBlobUrl 直接返回缓存
 */
export const preloadEmojiImages = async () => {
  // 已全部缓存，直接返回
  if (blobCache.size === EMOJI_CODES.length) return

  const loadPromises = EMOJI_CODES.map(
    (code) =>
      new Promise<void>((resolve) => {
        // 已缓存（含失败的）跳过
        if (blobCache.has(code)) {
          resolve()
          return
        }
        const img = new Image()
        img.onload = () => {
          const canvas = document.createElement('canvas')
          canvas.width = img.naturalWidth || 32
          canvas.height = img.naturalHeight || 32
          const ctx = canvas.getContext('2d')
          if (!ctx) {
            blobCache.set(code, '')
            resolve()
            return
          }
          ctx.drawImage(img, 0, 0)
          // resolve 必须在 toBlob 回调内，确保 blob 完全生成
          canvas.toBlob((blob) => {
            blobCache.set(code, blob ? URL.createObjectURL(blob) : '')
            resolve()
          }, 'image/png')
        }
        img.onerror = () => {
          blobCache.set(code, '')
          resolve()
        }
        img.src = `/emoji/${code}`
      })
  )

  await Promise.all(loadPromises)
}

export { EMOJI_CODES }
