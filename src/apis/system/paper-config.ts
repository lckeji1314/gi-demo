import http from '@/utils/http'

export interface PaperConfigItem {
  paper_6000_price?: number
  paper_8000_price?: number
  paper_10000_price?: number
  paper_12000_price?: number
  paper_15000_price?: number
  task_book_price?: number
  proposal_price?: number
  reduce_aigc_price?: number
  edit_paragraph_price?: number
  reduce重复率_price?: number
  reduce_aigc_rate_price?: number
  announcement?: string
}

export function getPaperConfig() {
  return http.get<PaperConfigItem>('/system/config/paper')
}

export function savePaperConfig(config: PaperConfigItem) {
  return http.post('/system/config/paper/save', { code: 'paper', config })
}
