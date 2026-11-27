// 图标选择器组件类型定义
export interface IconSelectorProps {
  /** 图标类型：arco（Arco Design）、iconify（Iconify图标库）、custom（自定义SVG） */
  type?: 'arco' | 'iconify' | 'custom'
  /** 绑定值 */
  modelValue?: string
  /** 是否启用复制功能 */
  enableCopy?: boolean
  /** 图标库选择（仅在 type 为 iconify 时有效） */
  iconCollection?: string
}

/** 图标库配置 */
export interface IconCollection {
  /** 图标库名称 */
  name: string
  /** 图标库标识 */
  value: string
  /** 图标库显示名称 */
  label: string
  /** 图标数量预估 */
  iconCount: number
}

/** 支持的图标库列表 */
export const ICON_COLLECTIONS: IconCollection[] = [
  { name: 'icon-park-outline', value: 'icon-park-outline', label: 'IconPark 线框风格', iconCount: 3000 },
  { name: 'icon-park-solid', value: 'icon-park-solid', label: 'IconPark 实心风格', iconCount: 1500 },
  { name: 'heroicons-outline', value: 'heroicons-outline', label: 'Heroicons 线框风格', iconCount: 200 },
  { name: 'lucide', value: 'lucide', label: 'Lucide', iconCount: 1000 },
  { name: 'tabler', value: 'tabler', label: 'Tabler Icons', iconCount: 3000 },
  { name: 'material-symbols', value: 'material-symbols', label: 'Material Symbols', iconCount: 2000 },
  { name: 'mdi', value: 'mdi', label: 'Material Design Icons', iconCount: 7000 },
  { name: 'ant-design', value: 'ant-design', label: 'Ant Design Icons', iconCount: 1000 },
  { name: 'ion', value: 'ion', label: 'Ion Icons', iconCount: 1300 },
  { name: 'ph', value: 'ph', label: 'Phosphor Icons', iconCount: 5000 },
  { name: 'bi', value: 'bi', label: 'Bootstrap Icons', iconCount: 1800 },
  { name: 'fa-solid', value: 'fa-solid', label: 'Font Awesome 实体', iconCount: 1000 },
  { name: 'fa-regular', value: 'fa-regular', label: 'Font Awesome 常规', iconCount: 150 },
  { name: 'fa-brands', value: 'fa-brands', label: 'Font Awesome 品牌', iconCount: 500 },
  { name: 'ri', value: 'ri', label: 'Remix Icon', iconCount: 2500 }
]
