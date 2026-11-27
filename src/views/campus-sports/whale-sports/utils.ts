/**
 * whale-sports 通用工具函数
 * 所有平台共享的工具函数，统一管理
 */

export const formatDate = (dateStr: string) => {
  if (!dateStr) return '-'
  try {
    const d = new Date(dateStr)
    return Number.isNaN(d.getTime()) ? dateStr : d.toLocaleString('zh-CN', { hour12: false }).replace(/\//g, '-')
  } catch { return dateStr }
}

export const getRunTypeName = (runType: string | number, platform: string) => {
  if (['keep', 'gd', 'ypsj'].includes(platform)) return String(runType) === '1' ? '自由跑' : '未知'
  if (platform === 'xbd') return String(runType) === '4' ? '休闲跑' : '学分跑'
  if (platform === 'bdlp') return runType === 'VAL' ? '有效跑' : '自由跑'
  if (platform === 'ydsjxy') return String(runType) === '4' ? '自由跑' : '计分跑'
  if (platform === 'sdxy') return String(runType) === 'FREE' ? '自由跑' : '阳光跑'
  if (platform === 'yyd') return ['valid', '1'].includes(String(runType)) ? '阳光跑' : '未知'
  const typeMap: Record<string, string> = { 4: '晨跑', 5: '长跑', 6: '重修', 2: '自由跑' }
  return typeMap[String(runType)] || '未知'
}

export const getRunTypeColor = (runType: string | number, platform: string) => {
  if (['keep', 'gd', 'ypsj'].includes(platform)) return String(runType) === '1' ? 'green' : 'gray'
  if (platform === 'xbd') return String(runType) === '4' ? 'green' : 'blue'
  if (platform === 'bdlp') return runType === 'VAL' ? 'blue' : 'green'
  if (platform === 'ydsjxy') return String(runType) === '4' ? 'orange' : 'blue'
  if (platform === 'sdxy') return String(runType) === 'FREE' ? 'orange' : 'blue'
  if (platform === 'yyd') return ['valid', '1'].includes(String(runType)) ? 'blue' : 'gray'
  const colorMap: Record<string, string> = { 4: 'orange', 5: 'purple', 6: 'red', 2: 'green' }
  return colorMap[String(runType)] || 'gray'
}

export const TASK_STATUS_LABEL: Record<string, string> = {
  NOTSTART: '未开始',
  WAIT: '未开始',
  SUCCESS: '已完成',
  OK: '已完成',
  REFUND: '已退款',
  FAIL: '失败'
}

export const getTaskStatusColor = (status: string) => {
  const map: Record<string, string> = {
    NOTSTART: 'blue',
    WAIT: 'blue',
    SUCCESS: 'green',
    OK: 'green',
    REFUND: 'gray',
    FAIL: 'orange'
  }
  return map[status] || 'orange'
}

export const getOrderStatusColor = (status: string) => {
  const map: Record<string, string> = {
    NORMAL: 'blue',
    END: 'green',
    REFUND: 'gray',
    FAIL: 'orange',
    WAITADD: 'purple',
    ADDING: 'cyan',
    WAITREFUND: 'magenta',
    REFUNDFAIL: 'red'
  }
  return map[status] || 'gray'
}

export const ORDER_STATUS_LABEL: Record<string, string> = {
  NORMAL: '正常',
  FAIL: '部分失败',
  END: '全部完成',
  REFUND: '已退款',
  WAITADD: '待处理',
  ADDING: '下单中',
  WAITREFUND: '待退款',
  REFUNDFAIL: '退款失败'
}

const PLATFORM_NAME_MAP: Record<string, string> = {
  sdxy: '闪动校园',
  ydsjxy: '运动世界校园'
}

export const getPlatformName = (platform: string, whaleList: any[] = []) =>
  whaleList.find((item) => item.code === platform)?.name || PLATFORM_NAME_MAP[platform] || platform

const PLATFORM_COLOR_MAP: Record<string, string> = {
  bdlp: 'arcoblue',
  ydsjxy: 'cyan',
  sdxy: 'red',
  keep: 'green',
  gd: 'green',
  ymty: 'orange',
  yyd: 'purple',
  ypsj: 'cyan',
  xbd: 'pinkpurple'
}

export const getPlatformColor = (platform: string, whaleList: any[] = []) =>
  whaleList.find((item) => item.code === platform)?.color || PLATFORM_COLOR_MAP[platform] || 'gray'

// 配速归一化：秒或分钟均可传入，小于 60 视为分钟并乘 60。
// 非幂等：0.5 -> 30 -> 1800，禁止对同一个值重复调用。
export const normalizeKeepPaceSec = (value: any, fallback: number) => {
  const num = Number(value)
  if (!Number.isFinite(num) || num <= 0) return fallback
  return Math.round(num < 60 ? num * 60 : num)
}

// 宽松布尔：数字非 0 为真（含 NaN），字符串仅认 '1'/'true'/'yes'/'on'。
// 承担上游脏数据兜底，不可替换为 Boolean(value) 或 !!value。
export const parseLooseBool = (value: any) => {
  if (typeof value === 'boolean') return value
  if (typeof value === 'number') return value !== 0
  const text = String(value ?? '').trim().toLowerCase()
  return ['1', 'true', 'yes', 'on'].includes(text)
}

// ============================================================
// 订单列表：按平台从 sub_order 取值（严格对齐源台 orderXxxFilter，不做扁平字段兜底）
// ============================================================

// 配速：秒 → "分:秒"（源台 formatSecSpeedToMin / changeCommonToSec）
const formatSecSpeedToMin = (value: any): string => {
  let sec = Number(value) || 0
  if (sec < 60) sec *= 60
  sec = Math.trunc(sec)
  return `${Math.floor(sec / 60)}:${Math.floor(sec % 60)}`
}

// bdlp 设备授权文案（源台 formatDeviceAuth）
const formatDeviceAuth = (device: any): string => {
  if (!device) return ''
  if (device.is_real_auth) {
    let t = ''
    if (String(device.ostype) === '1') t = '安卓'
    else if (String(device.ostype) === '2') t = '苹果'
    return `${t}已绑`
  }
  let n = ''
  if (device.pt === 2) n = 'I'
  else if (device.pt === 1) n = 'A'
  return `${n}未绑设备`
}

// 账号（源台 orderUkFilter）
export const getWhaleAccount = (record: any): string => {
  const s = record?.sub_order?.student
  if (!s) return '-'
  if (record.platform === 'bdlp') return s.uid ?? '-'
  if (record.platform === 'ydsjxy') return s.uk ?? s.uid ?? '-'
  if (record.platform === 'yyd') return s.number ?? '-'
  return s.phone ?? '-'
}

// 学校（源台 orderSchoolNameFilter）
export const getWhaleSchool = (record: any): string => {
  const sub = record?.sub_order
  if (!sub) return '-'
  const s = sub.student
  switch (record.platform) {
    case 'bdlp':
      return s?.school?.name ?? '-'
    case 'ydsjxy':
      return s?.default_zone?.name ?? s?.school?.name ?? '-'
    case 'sdxy':
      return s?.sub_school
        ? `${s.sub_school.school?.name ?? ''}${s.sub_school.name ?? ''}`
        : (s?.school?.name ?? s?.default_zone?.name ?? '-')
    case 'keep':
    case 'gd':
      return sub.zone ? sub.zone.name : '-'
    case 'ymty':
    case 'yyd':
      return s?.school ? s.school.name : '-'
    case 'ypsj':
      return s?.sub_school ? `${s.sub_school.school?.name ?? ''}${s.sub_school.name ?? ''}` : '-'
    case 'xbd':
      return s?.sub_school ? s.sub_school.name : '-'
    default:
      return '-'
  }
}

// 类型文案（源台 orderRunTypeFilter：keep/gd 固定"自由跑"，yyd 固定"阳光跑"，其余用 run_type_display）
export const getWhaleRunTypeText = (record: any): string => {
  if (record.platform === 'keep' || record.platform === 'gd') return '自由跑'
  if (record.platform === 'yyd') return '阳光跑'
  if (record.platform === 'sdxy' || record.platform === 'ydsjxy') {
    return record?.sub_order?.run_type_display ?? getRunTypeName(record?.sub_order?.run_type ?? record?.run_type, record.platform)
  }
  return record?.sub_order?.run_type_display ?? '-'
}

// 平台对应的 order_id（源台用 sub_order.{平台}_order_id，非写死 bdlp_order_id）
export const getWhaleOrderId = (record: any): string =>
  record?.sub_order?.[`${record.platform}_order_id`] ?? ''

// 信息列：返回片段数组 { text, strong, color }，由组件用 Arco 渲染（不用 v-html）
export interface WhaleInfoSeg { text: string, strong?: boolean, color?: string }

export const getWhaleInfoSegments = (record: any): WhaleInfoSeg[] => {
  const sub = record?.sub_order
  if (!sub) return [{ text: '-' }]
  const dis = Number(sub.dis ?? 0)
  const segs: WhaleInfoSeg[] = []
  switch (record.platform) {
    case 'bdlp': {
      segs.push({ text: `${dis.toFixed(1)}km` })
      const dev = sub.student?.device
      if (!dev) {
        segs.push({ text: '未授权', strong: true, color: 'red' })
      } else if (dev.is_expired) {
        segs.push({ text: `${dev.login_type_display}授权失效`, strong: true, color: 'red' })
      } else {
        segs.push({ text: `${dev.login_type_display}已授权` })
      }
      const auth = formatDeviceAuth(dev)
      if (auth) segs.push({ text: auth })
      return segs
    }
    case 'keep': {
      if (sub.is_accuracy_dis) segs.push({ text: '精确', strong: true, color: 'orange' })
      segs.push({ text: `${dis.toFixed(2)}km` })
      segs.push({ text: `${formatSecSpeedToMin(sub.min_minute)}~${formatSecSpeedToMin(sub.max_minute)}` })
      return segs
    }
    case 'gd': {
      const c = sub.customs ?? {}
      if (c.is_accuracy_dis) segs.push({ text: '精确', strong: true, color: 'orange' })
      segs.push({ text: `${dis.toFixed(2)}km` })
      segs.push({ text: `${formatSecSpeedToMin(c.min_minute)}~${formatSecSpeedToMin(c.max_minute)}` })
      return segs
    }
    case 'ymty':
    case 'xbd': {
      segs.push({ text: `${dis.toFixed(2)}km` })
      if (sub.repair) segs.push({ text: '补跑', strong: true, color: 'orange' })
      return segs
    }
    case 'ydsjxy': {
      segs.push({ text: `${dis.toFixed(2)}km` })
      if (sub.repair) segs.push({ text: '补跑', strong: true, color: 'orange' })
      return segs
    }
    case 'sdxy': {
      segs.push({ text: `${dis.toFixed(2)}km` })
      if (sub.student?.is_ban) segs.push({ text: '已封禁', strong: true, color: 'orange' })
      return segs
    }
    // yyd 业务无补跑；ypsj 仅显示公里
    case 'yyd':
    case 'ypsj':
    default:
      segs.push({ text: `${dis.toFixed(2)}km` })
      return segs
  }
}
