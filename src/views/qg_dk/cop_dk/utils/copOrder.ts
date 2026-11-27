/**
 * COP 订单工具函数
 * 纯函数，无副作用，可被 tree-shaking
 */

function getDayOfWeek(timestamp: number): number {
  const date = new Date(timestamp)
  const weekdays = [7, 1, 2, 3, 4, 5, 6]
  return weekdays[date.getDay()] - 1
}

export function calcTrueDays(endTime: string, checkWeek: string[]): number {
  if (!checkWeek || checkWeek.length === 0) return 0
  const sorted = [...checkWeek].sort((a, b) => Number(a) - Number(b))
  const now = new Date().getTime()
  const end = new Date(`${endTime} 23:59:59`).getTime()
  if (end < now) return 0

  const nowWeekDay = getDayOfWeek(now)
  const weekEndStr = new Date(now + (6 - nowWeekDay) * 86400000).toISOString().split('T')[0]
  const weekEnd = new Date(`${weekEndStr} 23:59:59`).getTime()
  const nowWeekLast = sorted.filter((item) => Number(item) >= nowWeekDay)
  const endWeekDay = getDayOfWeek(end)

  if (end <= weekEnd) {
    const lastWeekLast = nowWeekLast.filter((item) => Number(item) <= endWeekDay)
    return lastWeekLast.length
  } else {
    const endWeekLast = sorted.filter((item) => Number(item) <= endWeekDay)
    const intDays = (end - (endWeekDay + 1) * 86400000 - weekEnd) / 7 / 86400000
    return nowWeekLast.length + intDays * sorted.length + endWeekLast.length
  }
}

export function getPlatformName(platform: string): string {
  const map: Record<string, string> = {
    zxjy: '职校家园',
    qzt: '黔职通',
    xyb: '校友帮',
    xxy: '习讯云&宁夏',
    xxt: '学习通',
    gxy: '工学云',
    hzj: '慧职教',
    gxzy: '广西职业',
    jxzhjy: '江西智慧教育',
    cxy: '成学云',
    bx: '博行'
  }
  return map[platform] || '未知'
}

export function getRunTypeLabel(runType: number, platform: string): string {
  if (platform !== 'xyb') return ''
  return { 1: '(抓包)', 2: '(账密1号)', 3: '(绑微1号)' }[runType] || ''
}

export function getWeekName(day: string | number): string {
  const names = ['周日', '周一', '周二', '周三', '周四', '周五', '周六']
  return names[Number(day)] || '-'
}

export function getOrderStatusColor(code: number): string {
  return code === 1 ? 'green' : 'orange'
}

export function getOrderStatusText(code: number): string {
  return code === 1 ? '运行中' : '未运行'
}

export function getFeedbackStatusTagType(status: number): string {
  return { 1: 'orange', 2: 'blue', 3: 'green', 4: 'purple' }[status] || 'gray'
}

export function getFeedbackStatusText(status: number): string {
  return { 1: '待处理', 2: '处理中', 3: '已回复', 4: '等待客服介入' }[status] || '未知'
}
