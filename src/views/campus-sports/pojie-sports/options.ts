import type { AccountInfo, Fence, OrderForm, Plan, Receipt } from '@/apis/campus-sports/pojie'
import { Message } from '@arco-design/web-vue'
import dayjs from 'dayjs'

export const platformDefinitions = [
  { id: 'hqt', name: '红蜻蜓', account: '学号', rules: ['计分跑', '自由跑'], hint: '填写数字学校代码后查询账号。查询不会影响手机端登录；配速单位为 m/s，留空使用默认值。' },
  { id: 'joyrunworld', name: '悦跑世界', account: '手机号', rules: ['计分跑', '自由跑'], hint: '查询账号后选择计划与围栏。需要人脸时，请先由本人在 App 内完成人脸采集。' },
  { id: 'sd', name: '闪动校园', account: '手机号', rules: ['计分跑', '自由跑'], hint: '查询会使手机端退出登录一次。每个账号每天执行一趟；需要人脸时，可在订单操作中获取上传链接。' },
  { id: 'sportworld', name: '运动世界', account: '手机号', rules: ['计分跑', '自由跑', '定点跑', '操场跑'], hint: '请确认跑步类型与围栏，时间窗口建议大于 6 小时。' },
  { id: 'xiaobu', name: '小步点', account: '手机号', rules: ['学分跑', '休闲跑'], hint: '学分跑按学校时段执行，休闲跑全天可跑。补跑仅支持过去 3 天内且只能一趟。' },
  { id: 'youma', name: '宥马运动', account: '手机号', rules: ['晨跑', '长跑', '重修', '自由跑'], hint: '查询账号后选择跑区。补跑仅支持过去 3 天内且只能一趟。' },
  { id: 'yzyun', name: '云运动', account: '学号', rules: ['计分跑', '自由跑'], hint: '先选择学校再查询账号。查询或下单会使手机端退出登录一次；需要人脸时可从订单获取上传链接。' }
]
export const statusOptions = ['已提交', '待跑步', '等待人脸上传', '执行中', '已完成', '已驳回', '已退款', '待审核'].map((value) => ({ label: value, value }))
export const statusColors: Record<string, string> = { 已提交: 'blue', 待跑步: 'arcoblue', 等待人脸上传: 'orange', 执行中: 'cyan', 已完成: 'green', 已驳回: 'red', 已退款: 'gray', 待审核: 'orange' }
export const weekOptions = ['周一', '周二', '周三', '周四', '周五', '周六', '周日'].map((label, index) => ({ label, value: index + 1 }))
export const formatTime = (value?: string) => value ? dayjs(value).format('YYYY-MM-DD HH:mm') : '—'
export const daysText = (days?: number[]) => days?.length === 7 ? '每天' : (days || []).map((day) => weekOptions[day - 1]?.label).filter(Boolean).join('、') || '—'
export const showReceipt = (receipt: Receipt) => {
  if (receipt.state === 'pending') Message.warning(receipt.message || '请求已受理，结果待核对，请同步订单后查看')
  else if (receipt.state === 'rejected') Message.error(receipt.message || '请求未成功')
  else Message.success(receipt.message || '操作成功')
}
export const blankForm = (platform: string): OrderForm => {
  const definition = platformDefinitions.find((item) => item.id === platform)
  const defaults: Record<string, [number, number, string, string]> = {
    hqt: [1.5, 1, '00:00', '23:59'],
    joyrunworld: [2, 7, '06:00', '22:00'],
    sd: [3, 1, '06:20', '07:20'],
    sportworld: [1, 1, '08:00', '22:00'],
    xiaobu: [3, 7, '06:00', '23:00'],
    youma: [2, 7, '06:00', '22:00'],
    yzyun: [2, 5, '06:20', '07:20']
  }
  const [distance, runTimes, start, end] = defaults[platform] || [2, 1, '06:20', '07:20']
  return { platform, user: '', pass: '', school: platform === 'xiaobu' ? '小步点' : '', school_id: '', schoolno: '', campus_id: '', ra_id: '', plan_code: '', fence: '', fence_code: '', origin_lat: '', origin_lng: '', use_face: false, distance, run_times: runTimes, start_date: dayjs().format('YYYY-MM-DD'), start_time: start, end_time: end, run_days: platform === 'sd' ? [1, 2, 3, 4, 5] : [1, 2, 3, 4, 5, 6, 7], rule: definition?.rules[0] || '计分跑', pace: '' }
}
const recordOf = (value: unknown): Record<string, unknown> => value && typeof value === 'object' ? value as Record<string, unknown> : {}
export const normalizePlans = (info: AccountInfo): Plan[] => (info.plans || info.plan_list || []).map((value) => {
  const item = recordOf(value)
  const code = String(typeof value === 'string' ? value : item.code || item.plan_code || item.id || '')
  return { code, name: String(item.name || item.planName || item.title || code), start_time: String(item.start_time || item.startTime || ''), end_time: String(item.end_time || item.endTime || '') }
}).filter((item) => item.code)
export const normalizeFences = (info: AccountInfo, platform: string): Fence[] => (info.fences || []).map((value) => {
  const item = recordOf(value)
  const code = String(item.fence_code || item.fenceCode || '')
  const name = String(typeof value === 'string' || typeof value === 'number' ? value : item.name || item.fence || item.label || item.fenceName || item.fence_name || item.value || code)
  const origin = recordOf(item.suggest_origin)
  const disabled = item.open === false
  return { value: platform === 'sd' && code ? code : name, label: `${item.sub_school_name && item.sub_school_name !== name ? `${item.sub_school_name} · ` : ''}${name}${disabled ? '（未开放）' : ''}`, fence_code: code, lat: String(item.lat ?? origin.lat ?? ''), lng: String(item.lng ?? origin.lng ?? ''), disabled }
}).filter((item) => item.value)
