import type { DrillPlanItem, Order, OrderForm, Receipt, Service } from '@/apis/campus-sports/juzi'
import { Message } from '@arco-design/web-vue'
import dayjs from 'dayjs'

export const serviceDefinitions: { id: Service, name: string, billing: 'times' | 'distance', week: 'run' | 'rest', distance: boolean, fence: boolean, hint: string }[] = [
  { id: 'ttts', name: '天天跳绳', billing: 'times', week: 'rest', distance: true, fence: false, hint: '支持跑步与体育作业，每个非休息日执行一次。体育作业最多补前 7 天，历史日期按 1.5 倍计费。' },
  { id: 'tsn', name: '隐藏体适能', billing: 'distance', week: 'run', distance: true, fence: false, hint: '按公里计费：每公里单价 × 单次距离 × 购买次数。请选择学校支持的距离及执行星期。' },
  { id: 'tsn2', name: '体适能新', billing: 'distance', week: 'run', distance: true, fence: true, hint: '按公里计费：每公里单价 × 单次距离 × 购买次数。请选择学校支持的距离、校区和执行星期。' },
  { id: 'yyd', name: '云运动', billing: 'times', week: 'rest', distance: false, fence: false, hint: '按执行次数计费，请确认休息日及每周执行次数。' },
  { id: 'hqt', name: '红蜻蜓', billing: 'times', week: 'rest', distance: true, fence: true, hint: '历史日期补跑按 1.5 倍计费，最早可选 2026 年 2 月 1 日；西南林业大学不支持补跑。' }
]
export const weekOptions = ['周一', '周二', '周三', '周四', '周五', '周六', '周日'].map((label, index) => ({ label, value: String(index + 1) }))
export const modeOptions = [{ label: '跑步与作业', value: 'run_homework' }, { label: '仅跑步', value: 'run' }, { label: '仅体育作业', value: 'homework' }]
export const statusOptions = ['正常', '未登录', '待跑步', '跑步中', '已跑', '已完成', '已退款', '提交失败'].map((value) => ({ label: value, value }))
export const statusColors: Record<string, string> = { 正常: 'green', 未登录: 'orange', 待跑步: 'arcoblue', 跑步中: 'cyan', 已跑: 'green', 已完成: 'green', 已退款: 'gray', 提交失败: 'red' }
export const formatTime = (value?: string) => value ? dayjs(value).format('YYYY-MM-DD HH:mm') : '—'
export const daysText = (days?: string[]) => (days || []).map((day) => weekOptions[Number(day) - 1]?.label).filter(Boolean).join('、') || '无'
export const serviceName = (service: string) => serviceDefinitions.find((item) => item.id === service)?.name || service
export const billingUnit = (service: string) => serviceDefinitions.find((item) => item.id === service)?.billing === 'distance' ? '公里' : '次'
export const modeName = (mode?: string) => modeOptions.find((item) => item.value === mode)?.label || '—'
export const drillPlanText = (plan: DrillPlanItem[]) => plan.map((item) => `${item.name || item.key}（${item.grade}）`).join('、')
export const showReceipt = (receipt: Receipt) => {
  if (receipt.state === 'pending') Message.warning(receipt.message || '请求结果待核对，请同步订单后查看，避免重复提交')
  else if (receipt.state === 'rejected') Message.error(receipt.message || '请求未成功')
  else Message.success(receipt.message || '操作成功')
}
export const blankForm = (service: Service): OrderForm => ({ service, school: '', user: '', pass: '', sportNum: 1, startDate: dayjs().format('YYYY-MM-DD'), workMode: 'run_homework', distance: '1', fence: '', runWeekDay: ['1', '2', '3', '4', '5', '6', '7'], norunWeekDay: [], runWeekTimes: 5, speedRange: [6, 8], startTimeRange: '06:00~22:00' })
export const canManage = (order: Order) => order.can_manage && order.state === 'confirmed' && order.status !== '已退款' && !order.pending_operation
