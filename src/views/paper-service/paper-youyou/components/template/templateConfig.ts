// ================================
// 优优 模板编辑器 — 配置数据模型 / 常量 / 工具
// 1:1 还原自 vendor template_editor.js（TemplateEditorMixin）。
// config 的键名、嵌套、默认值必须与上游一致，否则上游不接受。
// ================================

export interface SelectOption<T = string> {
  label: string
  value: T
}

// 字体（与 vendor fontFamilyOptions 完全一致）
export const FONT_FAMILY_OPTIONS: SelectOption[] = [
  { label: '黑体', value: 'SimHei, 黑体, "Microsoft YaHei", sans-serif' },
  { label: '宋体', value: 'SimSun, 宋体, STSong, serif' },
  { label: '楷体', value: 'KaiTi, 楷体, STKaiti, serif' },
  { label: '隶书', value: 'LiSu, 隶书, STLiti, serif' },
  { label: '仿宋', value: 'FangSong, 仿宋, STFangsong, serif' },
  { label: '仿宋_GB2312', value: 'FangSong_GB2312, 仿宋_GB2312, FangSong, serif' },
  { label: '方正小标宋简体', value: 'FZXiaoBiaoSong-B05S, 方正小标宋简体, serif' },
  { label: 'Times New Roman', value: 'Times New Roman, serif' },
  { label: 'Arial', value: 'Arial, sans-serif' },
  { label: 'Calibri (正文)', value: 'Calibri, sans-serif' }
]

// 字号（与 vendor fontSizeOptions 完全一致）
export const FONT_SIZE_OPTIONS: SelectOption<number>[] = [
  { value: 42, label: '初号 (42)' },
  { value: 36, label: '小初 (36)' },
  { value: 26, label: '一号 (26)' },
  { value: 24, label: '小一 (24)' },
  { value: 22, label: '二号 (22)' },
  { value: 18, label: '小二 (18)' },
  { value: 16, label: '三号 (16)' },
  { value: 15, label: '小三 (15)' },
  { value: 14, label: '四号 (14)' },
  { value: 12, label: '小四 (12)' },
  { value: 10.5, label: '五号 (10.5)' },
  { value: 9, label: '小五 (9)' },
  { value: 7.5, label: '六号 (7.5)' },
  { value: 6.5, label: '小六 (6.5)' }
]

// 间距单位
export const SPACE_UNIT_OPTIONS: SelectOption[] = [
  { label: '磅', value: '磅' },
  { label: '行', value: '行' },
  { label: '厘米', value: '厘米' }
]

// 缩进单位（首行缩进）
export const INDENT_UNIT_OPTIONS: SelectOption[] = [
  { label: '字符', value: '字符' },
  { label: '厘米', value: '厘米' }
]

// 标题/正文/目录/致谢/参考文献 行距类型（值为 '1' / '1.5' / '2' / multiple / fixed / minimum）
export const LINE_HEIGHT_TYPE_OPTIONS: SelectOption[] = [
  { label: '单倍行距', value: '1' },
  { label: '1.5倍行距', value: '1.5' },
  { label: '2倍行距', value: '2' },
  { label: '多倍行距', value: 'multiple' },
  { label: '固定值', value: 'fixed' },
  { label: '最小值', value: 'minimum' }
]

// 摘要专用行距类型（值为 single / 1.5lines / double / multiple / fixed / minimum）
export const ABSTRACT_LINE_HEIGHT_TYPE_OPTIONS: SelectOption[] = [
  { label: '单倍行距', value: 'single' },
  { label: '1.5倍行距', value: '1.5lines' },
  { label: '2倍行距', value: 'double' },
  { label: '多倍行距', value: 'multiple' },
  { label: '固定值', value: 'fixed' },
  { label: '最小值', value: 'minimum' }
]

export const ALIGNMENT_OPTIONS: SelectOption[] = [
  { label: '左对齐', value: 'left' },
  { label: '居中', value: 'center' },
  { label: '右对齐', value: 'right' }
]

// 含两端对齐（正文/摘要正文/致谢正文/参考文献正文）
export const ALIGNMENT_WITH_JUSTIFY_OPTIONS: SelectOption[] = [
  ...ALIGNMENT_OPTIONS,
  { label: '两端对齐', value: 'justify' }
]

export const LINE_STYLE_OPTIONS: SelectOption[] = [
  { label: '实线', value: 'solid' },
  { label: '虚线', value: 'dashed' },
  { label: '点线', value: 'dotted' },
  { label: '双线', value: 'double' }
]

export const PAGE_NUMBER_FORMAT_OPTIONS: SelectOption[] = [
  { label: '第 1 页', value: '第 {n} 页' },
  { label: '- 1 -', value: '- {n} -' },
  { label: '1', value: '{n}' },
  { label: '第 1 页 共 X 页', value: '第 {n} 页 共 {total} 页' },
  { label: '1 / X', value: '{n} / {total}' }
]

export const TITLE_NUMBERING_OPTIONS: SelectOption[] = [
  { label: '第一章 / 1.1 / 1.1.1（章节格式）', value: 'chapter' },
  { label: '一、/ （一）/ 1.（中文数字）', value: 'chinese' },
  { label: '1. / 1.1 / 1.1.1（阿拉伯数字）', value: 'number' },
  { label: '1、/ 1.1 / 1.1.1（数字顿号）', value: 'number_chinese' },
  { label: '自定义格式', value: 'custom' }
]

export const MARGIN_PRESET_OPTIONS: SelectOption[] = [
  { label: '普通（2.54cm）', value: 'normal' },
  { label: '窄（1.27cm）', value: 'narrow' },
  { label: '适中（上下2.54cm，左右1.91cm）', value: 'moderate' },
  { label: '宽（上下2.54cm，左右5.08cm）', value: 'wide' },
  { label: '自定义', value: 'custom' }
]

// 页边距预设值（与 vendor applyMarginPreset 一致）
export const MARGIN_PRESETS: Record<string, { top: number, bottom: number, left: number, right: number } | null> = {
  normal: { top: 2.54, bottom: 2.54, left: 2.54, right: 2.54 },
  narrow: { top: 1.27, bottom: 1.27, left: 1.27, right: 1.27 },
  moderate: { top: 2.54, bottom: 2.54, left: 1.91, right: 1.91 },
  wide: { top: 2.54, bottom: 2.54, left: 5.08, right: 5.08 },
  custom: null
}

export interface TemplateConfig {
  [k: string]: any
}

// 默认模板配置（1:1 还原自 vendor getDefaultTemplateConfig）
export function getDefaultTemplateConfig(): TemplateConfig {
  return {
    cover: {
      documentPath: null,
      screenshotPath: null,
      originalFilename: null,
      placeholders: { title: '[题目位置]', name: '[姓名位置]', major: '[专业位置]' }
    },
    margins: { preset: 'normal', top: 2.54, bottom: 2.54, left: 2.54, right: 2.54 },
    titleNumberingStyle: 'chapter',
    customNumbering: { level1: '', level2: '', level3: '' },
    headings: {
      level1: { fontFamily: 'SimHei, 黑体, "Microsoft YaHei", sans-serif', fontSize: 18, bold: true, italic: false, underline: false, color: '#000000', alignment: 'center', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5', lineHeightValue: 24, lineHeightMultiple: 1.5, spaceBefore: 12, spaceAfter: 6, spaceBeforeUnit: '磅', spaceAfterUnit: '磅', firstLineIndent: 0, indentUnit: '字符', pageBreakBefore: true },
      level2: { fontFamily: 'SimHei, 黑体, "Microsoft YaHei", sans-serif', fontSize: 16, bold: true, italic: false, underline: false, color: '#000000', alignment: 'left', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5', lineHeightValue: 24, lineHeightMultiple: 1.5, spaceBefore: 6, spaceAfter: 6, spaceBeforeUnit: '磅', spaceAfterUnit: '磅', firstLineIndent: 0, indentUnit: '字符', pageBreakBefore: false },
      level3: { fontFamily: 'SimHei, 黑体, "Microsoft YaHei", sans-serif', fontSize: 14, bold: true, italic: false, underline: false, color: '#000000', alignment: 'left', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5', lineHeightValue: 24, lineHeightMultiple: 1.5, spaceBefore: 0, spaceAfter: 0, spaceBeforeUnit: '磅', spaceAfterUnit: '磅', firstLineIndent: 0, indentUnit: '字符', pageBreakBefore: false }
    },
    body: { fontFamily: 'SimSun, 宋体, STSong, serif', fontSize: 12, bold: false, italic: false, underline: false, color: '#000000', alignment: 'justify', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5', lineHeightValue: 24, lineHeightMultiple: 1.5, spaceBefore: 0, spaceAfter: 0, spaceBeforeUnit: '磅', spaceAfterUnit: '磅', firstLineIndent: 2, indentUnit: '字符' },
    abstract: {
      chinese: {
        title: { fontFamily: 'SimHei, 黑体, "Microsoft YaHei", sans-serif', fontSize: 16, bold: true, italic: false, underline: false, alignment: 'center', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5lines', lineHeightValue: 24, spaceBefore: 0, spaceAfter: 12, spaceBeforeUnit: '磅', spaceAfterUnit: '磅' },
        body: { fontFamily: 'SimSun, 宋体, STSong, serif', fontSize: 12, bold: false, italic: false, underline: false, alignment: 'justify', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5lines', lineHeightValue: 24, spaceBefore: 0, spaceAfter: 0, spaceBeforeUnit: '磅', spaceAfterUnit: '磅', firstLineIndent: 2, indentUnit: '字符' }
      },
      english: {
        title: { fontFamily: 'Times New Roman, serif', fontSize: 16, bold: true, italic: false, underline: false, alignment: 'center', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5lines', lineHeightValue: 24, spaceBefore: 0, spaceAfter: 12, spaceBeforeUnit: '磅', spaceAfterUnit: '磅' },
        body: { fontFamily: 'Times New Roman, serif', fontSize: 12, bold: false, italic: false, underline: false, alignment: 'justify', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5lines', lineHeightValue: 24, spaceBefore: 0, spaceAfter: 0, spaceBeforeUnit: '磅', spaceAfterUnit: '磅', firstLineIndent: 0, indentUnit: '字符' }
      }
    },
    headerFooter: {
      header: { content: '毕业论文', fontFamily: 'SimSun, 宋体, STSong, serif', fontSize: 10.5, bold: false, italic: false, underline: false, alignment: 'center', showUnderline: true, lineStyle: 'solid', lineWidth: 1, topMargin: 1.5 },
      footer: { showPageNumber: true, pageNumberFormat: '第 {n} 页', alignment: 'center', bottomMargin: 1.75, fontFamily: 'SimSun, 宋体, STSong, serif', fontSize: 10.5 }
    },
    acknowledgement: {
      title: { fontFamily: 'SimHei, 黑体, "Microsoft YaHei", sans-serif', fontSize: 18, bold: true, italic: false, underline: false, alignment: 'center', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5', spaceBefore: 0, spaceAfter: 12, spaceBeforeUnit: '磅', spaceAfterUnit: '磅' },
      body: { fontFamily: 'SimSun, 宋体, STSong, serif', fontSize: 12, bold: false, italic: false, underline: false, alignment: 'justify', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5', spaceBefore: 0, spaceAfter: 0, spaceBeforeUnit: '磅', spaceAfterUnit: '磅', firstLineIndent: 2, indentUnit: '字符' }
    },
    references: {
      title: { fontFamily: 'SimHei, 黑体, "Microsoft YaHei", sans-serif', fontSize: 18, bold: true, italic: false, underline: false, alignment: 'center', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5', spaceBefore: 0, spaceAfter: 12, spaceBeforeUnit: '磅', spaceAfterUnit: '磅' },
      body: { fontFamily: 'SimSun, 宋体, STSong, serif', fontSize: 10.5, bold: false, italic: false, underline: false, alignment: 'left', lineHeight: 1.5, lineSpacing: 1.5, lineHeightType: '1.5', spaceBefore: 0, spaceAfter: 0, spaceBeforeUnit: '磅', spaceAfterUnit: '磅', hangingIndent: 2, indentUnit: '字符' }
    },
    tableFigure: {
      tableTitle: { fontFamily: 'SimHei, 黑体, "Microsoft YaHei", sans-serif', fontSize: 10.5, bold: true, alignment: 'center' },
      figureTitle: { fontFamily: 'SimHei, 黑体, "Microsoft YaHei", sans-serif', fontSize: 10.5, bold: true, alignment: 'center' },
      tableContent: { fontFamily: 'SimSun, 宋体, STSong, serif', fontSize: 10.5, alignment: 'center', headerBold: true }
    },
    additional: {
      autoNumbering: true,
      toc: true,
      tocDepth: 3,
      customRules: '',
      frontMatterOrder: 'toc_abstract',
      frontMatterPageNumber: 'roman'
    },
    tableOfContents: {
      title: { fontFamily: 'SimHei, 黑体, "Microsoft YaHei", sans-serif', fontSize: 18, bold: true, lineHeightType: '1.5', lineSpacing: 1.5, lineHeightMultiple: 1.5, lineHeightValue: 24, spaceBefore: 0, spaceAfter: 12, spaceBeforeUnit: '磅', spaceAfterUnit: '磅' },
      level1: { fontFamily: 'SimSun, 宋体, STSong, serif', fontSize: 12, bold: false, lineHeightType: '1.5', lineSpacing: 1.5, lineHeightMultiple: 1.5, lineHeightValue: 24, indent: 0, spaceBefore: 0, spaceAfter: 0, spaceBeforeUnit: '磅', spaceAfterUnit: '磅' },
      level2: { fontFamily: 'SimSun, 宋体, STSong, serif', fontSize: 12, bold: false, lineHeightType: '1.5', lineSpacing: 1.5, lineHeightMultiple: 1.5, lineHeightValue: 24, indent: 2, spaceBefore: 0, spaceAfter: 0, spaceBeforeUnit: '磅', spaceAfterUnit: '磅' },
      level3: { fontFamily: 'SimSun, 宋体, STSong, serif', fontSize: 12, bold: false, lineHeightType: '1.5', lineSpacing: 1.5, lineHeightMultiple: 1.5, lineHeightValue: 24, indent: 4, spaceBefore: 0, spaceAfter: 0, spaceBeforeUnit: '磅', spaceAfterUnit: '磅' }
    }
  }
}

function isPlainObject(v: unknown): v is Record<string, any> {
  return Boolean(v) && typeof v === 'object' && !Array.isArray(v)
}

// 深度合并（默认值优先级低）：仅当目标值为空时才用默认值填充。
// 1:1 还原 vendor deepMerge(target=config, source=default)。
export function deepMergeDefault(target: Record<string, any>, source: Record<string, any>): Record<string, any> {
  const result: Record<string, any> = { ...target }
  for (const key in source) {
    if (!Object.prototype.hasOwnProperty.call(source, key)) continue
    const sourceVal = source[key]
    if (isPlainObject(sourceVal)) {
      result[key] = deepMergeDefault(isPlainObject(target[key]) ? target[key] : {}, sourceVal)
    } else if (target[key] === undefined || target[key] === null || target[key] === '') {
      result[key] = sourceVal
    }
  }
  return result
}

// 深度合并（新值优先级高）：source（解析结果）覆盖 target（原配置）。
// 1:1 还原 vendor deepMergeConfig。
export function deepMergeOverride(target: Record<string, any> | null, source: Record<string, any> | null): Record<string, any> {
  if (!source) return target || {}
  if (!target) return source
  const result: Record<string, any> = { ...target }
  for (const key in source) {
    if (!Object.prototype.hasOwnProperty.call(source, key)) continue
    const sourceVal = source[key]
    if (isPlainObject(sourceVal)) {
      result[key] = deepMergeOverride(isPlainObject(target[key]) ? target[key] : {}, sourceVal)
    } else if (sourceVal !== undefined && sourceVal !== null) {
      result[key] = sourceVal
    }
  }
  return result
}

// 确保配置完整（用默认值填充缺失字段），并补齐旧模板可能缺少的关键字段。
export function ensureConfigComplete(config: Record<string, any> | null | undefined): TemplateConfig {
  const merged = deepMergeDefault(config || {}, getDefaultTemplateConfig())
  if (!merged.titleNumberingStyle) merged.titleNumberingStyle = 'chapter'
  if (!merged.customNumbering) merged.customNumbering = { level1: '', level2: '', level3: '' }
  return merged
}

// 生成自定义编号预览（1:1 还原 vendor generateCustomPreview）。
export function generateCustomPreview(config: TemplateConfig, level: number): string {
  const custom = config?.customNumbering || {}
  const template: string = custom[`level${level}`] || ''
  if (!template) return level === 1 ? '一级' : level === 2 ? '二级' : '三级'

  const circledNums = ['①', '②', '③', '④', '⑤', '⑥', '⑦', '⑧', '⑨', '⑩']

  if (/^[①②③④⑤⑥⑦⑧⑨⑩]/.test(template)) return circledNums[0]
  if (/^第[一二三四五六七八九十]+章节/.test(template)) return '第一章节'
  if (/^第[一二三四五六七八九十]+小节/.test(template)) return '第一小节'
  if (/^第[一二三四五六七八九十]+章/.test(template)) return '第一章'
  if (/^第\d+章/.test(template)) return '第1章'
  if (/^[一二三四五六七八九十]+[、．.]/.test(template)) return `一${template.match(/[、．.]/)![0]}`
  if (/^[（(][一二三四五六七八九十]+[）)]/.test(template)) return '（一）'
  if (/^\d+\.\d+\.\d+/.test(template)) return '1.1.1'
  if (/^\d+\.\d+/.test(template)) return '1.1'
  if (/^\d+[.、]/.test(template)) return `1${template.match(/[.、]/)![0]}`
  if (/^\d+[）)]/.test(template)) return `1${template.match(/[）)]/)![0]}`
  if (/^[A-Z][.、]?/.test(template)) return `A${template.length > 1 ? template[1] : ''}`
  if (/^[a-z][.、)）]?/.test(template)) return `a${template.length > 1 ? template[1] : ''}`
  return template
}

// 行距类型变化时同步 lineHeight 数值（1:1 还原 vendor handleLineHeightChange）。
export function syncLineHeight(node: Record<string, any>) {
  const t = node.lineHeightType
  if (t === '1' || t === '1.5' || t === '2') {
    node.lineHeight = Number.parseFloat(t)
  } else if (t === 'multiple') {
    node.lineHeight = node.lineHeightMultiple || 1.5
  } else if (t === 'fixed' || t === 'minimum') {
    node.lineHeight = node.lineHeightValue || 24
  }
}
