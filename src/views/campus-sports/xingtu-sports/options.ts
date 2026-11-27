import type { Activation, OrderForm, Project, Receipt } from '@/apis/campus-sports/xingtu'
import { Message } from '@arco-design/web-vue'
import dayjs from 'dayjs'

export const statusMap: Record<number, { label: string, color: string }> = {
  1: { label: '正常', color: 'green' },
  2: { label: '密码错误', color: 'red' },
  3: { label: '进行中', color: 'arcoblue' },
  4: { label: '今日已完成', color: 'cyan' },
  5: { label: '异常', color: 'red' },
  6: { label: '人脸异常', color: 'orange' },
  7: { label: '已结束', color: 'gray' },
  8: { label: '已删除', color: 'gray' }
}
export const statusOptions = Object.entries(statusMap).map(([value, item]) => ({ value: Number(value), label: item.label }))
export const billingLabels: Record<number, string> = { 1: '公里', 2: '次', 3: '学期' }
export const weekOptions = ['周一', '周二', '周三', '周四', '周五', '周六', '周日'].map((label, i) => ({ label, value: i + 1 }))
export const getInitForm = (): OrderForm => ({
  project_id: '',
  account: '',
  password: '',
  school: '',
  identity_info: '',
  device_info: '',
  plan_name: '',
  distance: 2,
  count: 1,
  pace: 6,
  start_date: dayjs().format('YYYY-MM-DD'),
  run_days: [1, 2, 3, 4, 5, 6, 7],
  run_time_slot: '',
  template_id: '',
  template_name: '',
  calories: 0,
  cadence: 0,
  heart_rate: 0,
  elevation_gain: 0
})
export const formatTime = (value?: string | number) => {
  if (!value) return '—'
  const text = String(value)
  const time = /^\d{10}$/.test(text) ? Number(text) * 1000 : /^\d{13}$/.test(text) ? Number(text) : value
  return dayjs(time).isValid() ? dayjs(time).format('YYYY-MM-DD HH:mm:ss') : '—'
}
const receiptMessageTypes: Record<string, 'success' | 'error' | 'info'> = { confirmed: 'success', rejected: 'error', pending: 'info' }
export const showReceiptMessage = ({ state, message }: Receipt) => Message[receiptMessageTypes[state] || 'info'](message)

export const showActivationMessage = (activation: Activation) => {
  if (activation.pending) return Message.info('开通结果待核对，请联系管理员核对原开通记录')
  if (!activation.required) return Message.success('当前账号无需开通')
  if (activation.activated) return Message.success('开通成功')
  return Message.warning('账号尚未开通，请重新查询状态')
}

const getPricePrecision = (value: string) => value.split('.')[1]?.length || 0
export const sumPrices = (values: string[]) => {
  const precision = Math.max(0, ...values.map(getPricePrecision))
  const total = values.reduce((sum, value) => {
    const [integer, fraction = ''] = value.split('.')
    return sum + BigInt(integer + fraction.padEnd(precision, '0'))
  }, 0n).toString().padStart(precision + 1, '0')
  return precision ? `${total.slice(0, -precision)}.${total.slice(-precision)}` : total
}

export const estimateOrderPrice = (project: Project, form: Pick<OrderForm, 'distance' | 'count'>): string | undefined => {
  if (!/^\d+(?:\.\d{1,6})?$/.test(project.price) || !Number.isInteger(form.count) || form.count < 1 || form.count > 100000) return undefined
  const scale = getPricePrecision(project.price)
  const unit = BigInt(project.price.replace('.', ''))
  if (unit <= 0n) return undefined
  let amount = unit
  if (project.billing_method !== 3) amount *= BigInt(form.count)
  if (project.billing_method === 1) {
    const distance = String(form.distance)
    if (!/^\d+(?:\.\d{1,2})?$/.test(distance) || form.distance <= 0 || form.distance > 1000) return undefined
    const divisor = 10n ** BigInt(getPricePrecision(distance))
    amount = (amount * BigInt(distance.replace('.', '')) + divisor / 2n) / divisor
  } else if (project.billing_method !== 2 && project.billing_method !== 3) {
    return undefined
  }
  if (amount <= 0n || amount * 100n > 9999999999n * 10n ** BigInt(scale)) return undefined
  const digits = amount.toString().padStart(scale + 1, '0')
  return scale ? `${digits.slice(0, -scale)}.${digits.slice(-scale)}` : digits
}
