import type { BalanceAdjustment } from '@/apis/system/user'

interface BalancePreview {
  error?: string
  after?: string
  adjustment?: BalanceAdjustment
}

// 与服务端 DECIMAL(10,4) 同精度。仅对万分位整数做加减，避免小数相减出现误差。
function balanceUnits(value: string) {
  if (!/^\d{1,6}(?:\.\d{1,4})?$/.test(value)) return null
  const [whole, fraction = ''] = value.split('.')
  return BigInt(whole + fraction.padEnd(4, '0'))
}

export function previewBalance(current: string, mode: BalanceAdjustment['mode'], input: string): BalancePreview {
  const amount = input.trim()
  if (!amount) return {}
  const before = balanceUnits(current)
  if (before === null) return { error: '当前余额异常，请重新打开用户详情' }
  const units = balanceUnits(amount)
  if (units === null) return { error: '请输入非负金额，最多 6 位整数、4 位小数' }
  if (mode !== 'set' && units === 0n) return { error: '加款或扣款金额必须大于 0' }
  const after = mode === 'set' ? units : (mode === 'add' ? before + units : before - units)
  if (after < 0n) return { error: '扣款金额不能超过当前余额' }
  if (after > 9999999999n) return { error: '调整后余额不能超过 999999.9999' }
  const digits = after.toString().padStart(5, '0')
  return {
    after: `${digits.slice(0, -4)}.${digits.slice(-4)}`,
    adjustment: before === after ? undefined : { mode, amount, expectedBalance: current }
  }
}
