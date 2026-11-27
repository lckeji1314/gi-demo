// 兼容 ISO(2026-06-21T15:05:56+08:00) 与 "2026-06-21 15:05:56"，统一本地可读格式。
// 仅在第一次解析失败后才把 - 换成 /，彻底无效返回原串；时区跟随运行环境。
export function formatYouyouTime(timeStr: string) {
  if (!timeStr) return ''
  let d = new Date(timeStr)
  if (Number.isNaN(d.getTime())) d = new Date(timeStr.replace(/-/g, '/'))
  return Number.isNaN(d.getTime()) ? timeStr : d.toLocaleString('zh-CN', { hour12: false })
}
