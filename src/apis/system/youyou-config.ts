import http from '@/utils/http'

export interface YouyouConfigItem {
  paper?: number
  taskbook?: number
  proposal?: number
  reduce_aigc?: number
  rewrite_text?: number
  rewrite_document?: number
  polish_text?: number
  polish_document?: number
  internship_log?: number
  internship_weekly?: number
  internship_report_3000?: number
  internship_report_5000?: number
  format?: number
  literature_review?: number
  ppt?: number
  graduation_project?: number | null
}

export function getYouyouConfig() {
  return http.get<string>('/system/config/youyou')
}

export function saveYouyouConfig(config: YouyouConfigItem) {
  return http.post('/system/config/youyou/save', { code: 'youyou', config })
}
