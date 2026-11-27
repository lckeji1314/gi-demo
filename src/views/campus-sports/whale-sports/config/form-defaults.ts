import type { PlatformConfig } from './platforms'

// 表单数据接口
export interface WhaleOrderForm {
  platform: string
  phone: string
  password: string
  pass?: string
  user_account?: string
  school_id?: string
  school_name?: string
  zone_name?: string
  student_id?: string
  is_auth?: number
  is_term_out?: number
  is_term_before?: number
  term_start?: string
  run_type: string
  repair: 0 | 1
  count: number
  start_date?: string
  end_date?: string
  min_sec: number
  max_sec: number
  precise_mode?: 0 | 1
  time_slots?: string[]
  is_jrxy?: 0 | 1
  jrxy_school_name?: string
  code?: string
  pic_code?: string
  gt_valid_uuid?: string
  zone_list?: any[]
  [key: string]: any
}

// 获取平台默认表单值
export const getPlatformDefaultForm = (platformCode: string): Partial<WhaleOrderForm> => {
  const base: Partial<WhaleOrderForm> = {
    platform: platformCode,
    phone: '',
    password: '',
    run_type: '',
    repair: 0,
    count: 1,
    min_sec: 0,
    max_sec: 0,
    precise_mode: 0
  }

  switch (platformCode) {
    case 'bdlp':
      return {
        ...base,
        run_type: 'VAL',
        is_jrxy: 0,
        jrxy_school_name: ''
      }
    case 'yyd':
      return {
        ...base,
        run_type: 'valid',
        school_id: '',
        school_name: ''
      }
    case 'keep':
    case 'gd':
      return {
        ...base,
        run_type: '1',
        code: ''
      }
    case 'ymty':
      return {
        ...base,
        run_type: '4',
        pic_code: ''
      }
    case 'xbd':
      return {
        ...base,
        run_type: '1'
      }
    case 'sdxy':
      return {
        ...base,
        run_type: 'SUN'
      }
    case 'ydsjxy':
      return {
        ...base,
        run_type: '1',
        gt_valid_uuid: ''
      }
    case 'ypsj':
      return {
        ...base,
        run_type: '1'
      }
    default:
      return base
  }
}

// 重置表单到初始状态
export const resetFormToDefaults = (form: WhaleOrderForm, platformCode?: string) => {
  const defaults = getPlatformDefaultForm(platformCode || form.platform)
  Object.keys(form).forEach((key) => {
    delete form[key]
  })
  Object.assign(form, defaults)
}

// 清空查询相关字段
export const clearUserInfo = (form: WhaleOrderForm) => {
  form.student_id = undefined
  form.user_account = undefined
  form.school_name = undefined
  form.zone_name = undefined
  form.is_auth = undefined
  form.is_term_out = undefined
  form.is_term_before = undefined
  form.term_start = undefined
  form.zone_list = undefined
}
