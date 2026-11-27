import type { StatusConfig } from '../types'

export function getProcessPercent(processVal: string | number | undefined, statusVal: string | undefined): number {
  if (processVal === undefined || processVal === null || processVal === '') return 0
  const strVal = String(processVal).trim()
  const percentMatch = strVal.match(/(\d+(?:\.\d+)?)\s*%$/)
  if (percentMatch) {
    const num = Number.parseFloat(percentMatch[1])
    if (!Number.isNaN(num)) return Math.min(100, Math.max(0, num))
  }
  const numMatch = strVal.match(/^(\d+(?:\.\d+)?)$/)
  if (numMatch) {
    const num = Number.parseFloat(numMatch[1])
    if (!Number.isNaN(num)) return Math.min(100, Math.max(0, num))
  }
  if (statusVal) {
    if (['完成', '成功', '已结束'].includes(statusVal)) return 100
    if (['处理中', '进行中', '上号'].includes(statusVal)) return 50
    if (['异常', '失败', '错误'].includes(statusVal)) return 0
  }
  return 0
}

export function getStatusConfig(status: string | undefined): StatusConfig {
  if (!status) return { text: '-', color: 'gray' }
  const s = status
  const color = (() => {
    if (s.includes('异常') || s.includes('错误') || s.includes('失败') || s.includes('截止') || s.includes('暂无')) return 'red'
    if (s.includes('待') || s.includes('排队') || s.includes('补刷')) return 'orangered'
    if (s.includes('处理中') || s.includes('进行中') || s.includes('上号')) return 'blue'
    if (s.includes('暂停') || s.includes('停止') || s.includes('退款') || s.includes('取消')) return 'gray'
    if (s.includes('完成') || s.includes('已考试') || s.includes('成功')) return 'green'
    return 'gray'
  })()
  return { text: s, color }
}

export function getDockStatusConfig(status: string | undefined): StatusConfig {
  const statusMap: Record<string, StatusConfig> = {
    0: { text: '等待处理', color: 'orangered' },
    1: { text: '处理成功', color: 'green' },
    2: { text: '处理失败', color: 'red' },
    99: { text: '自营', color: 'blue' },
    4: { text: '取消', color: 'gray' }
  }
  if (!status) return { text: '-', color: 'gray' }
  return statusMap[status] || { text: status, color: 'gray' }
}
