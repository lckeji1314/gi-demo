// 鲸鱼跑步平台配置
export interface PlatformConfig {
  code: string
  name: string
  needPassword: boolean
  needSchool: boolean
  supportRepair: boolean
  repairMultiplier?: number
  calcType: 'KM' | 'COUNT'
  runTypes: Array<{ value: string; label: string; disabled?: boolean }>
}

// 平台基础配置
export const PLATFORM_CONFIGS: Record<string, PlatformConfig> = {
  bdlp: {
    code: 'bdlp',
    name: '步道乐跑',
    needPassword: false,
    needSchool: false,
    supportRepair: false,
    calcType: 'KM',
    runTypes: [
      { value: 'VAL', label: '有效跑' },
      { value: 'FREE', label: '自由跑' }
    ]
  },
  yyd: {
    code: 'yyd',
    name: '运动世界',
    needPassword: true,
    needSchool: true,
    supportRepair: false,
    calcType: 'COUNT',
    runTypes: [{ value: 'valid', label: '阳光跑' }]
  },
  keep: {
    code: 'keep',
    name: 'Keep',
    needPassword: true,
    needSchool: false,
    supportRepair: false,
    calcType: 'COUNT',
    runTypes: [{ value: '1', label: '自由跑' }]
  },
  ymty: {
    code: 'ymty',
    name: '益米体育',
    needPassword: true,
    needSchool: false,
    supportRepair: true,
    repairMultiplier: 1.5,
    calcType: 'COUNT',
    runTypes: [
      { value: '4', label: '晨跑' },
      { value: '5', label: '长跑' },
      { value: '6', label: '重修' },
      { value: '2', label: '自由跑' }
    ]
  },
  xbd: {
    code: 'xbd',
    name: '小步道',
    needPassword: true,
    needSchool: false,
    supportRepair: true,
    repairMultiplier: 2,
    calcType: 'KM',
    runTypes: [
      { value: '1', label: '学分跑' },
      { value: '4', label: '休闲跑' }
    ]
  },
  sdxy: {
    code: 'sdxy',
    name: '闪动校园',
    needPassword: true,
    needSchool: false,
    supportRepair: false,
    calcType: 'KM',
    runTypes: [
      { value: 'SUN', label: '阳光跑' },
      { value: 'FREE', label: '自由跑' }
    ]
  },
  ydsjxy: {
    code: 'ydsjxy',
    name: '运动世界校园',
    needPassword: true,
    needSchool: false,
    supportRepair: true,
    repairMultiplier: 5,
    calcType: 'COUNT',
    runTypes: [
      { value: '1', label: '计分跑' },
      { value: '4', label: '自由跑' }
    ]
  },
  ypsj: {
    code: 'ypsj',
    name: '云跑世纪',
    needPassword: true,
    needSchool: false,
    supportRepair: false,
    calcType: 'COUNT',
    runTypes: [
      { value: '1', label: '阳光跑' },
      { value: '2', label: '自由跑' }
    ]
  },
  gd: {
    code: 'gd',
    name: '瓜大',
    needPassword: true,
    needSchool: false,
    supportRepair: false,
    calcType: 'COUNT',
    runTypes: [{ value: '1', label: '自由跑' }]
  }
}

// 平台颜色映射
export const PLATFORM_COLORS: Record<string, string> = {
  bdlp: 'arcoblue',
  yyd: 'green',
  keep: 'purple',
  ymty: 'orange',
  xbd: 'cyan',
  sdxy: 'pinkpurple',
  ydsjxy: 'blue',
  ypsj: 'lime',
  gd: 'magenta'
}

// 获取平台配置
export const getPlatformConfig = (code: string): PlatformConfig | undefined => PLATFORM_CONFIGS[code]

// 获取平台名称
export const getPlatformName = (code: string): string => PLATFORM_CONFIGS[code]?.name || code

// 获取平台颜色
export const getPlatformColor = (code: string): string => PLATFORM_COLORS[code] || 'gray'

// 检查平台是否需要密码
export const platformNeedPassword = (code: string): boolean => PLATFORM_CONFIGS[code]?.needPassword ?? true

// 检查平台是否支持补跑
export const platformSupportRepair = (code: string): boolean => PLATFORM_CONFIGS[code]?.supportRepair ?? false

// 获取补跑倍数
export const getRepairMultiplier = (code: string): number => PLATFORM_CONFIGS[code]?.repairMultiplier ?? 1
