import type { AxiosRequestConfig } from 'axios'
import http from '@/utils/http'

// ================================
// 优优 论文管理（论文列表）API。1:1 还原 vendor youyou_list.php 的 get_paper_list。
// 后端 handler_youyou_list.go（GET /youyou/paper/list），下载复用论文下载代理。
// ================================

export interface YouyouPaperListItem {
  id: number
  uid: number
  task_id: string
  service_type: string
  /** 派生：paper / rewrite / polish，决定下载文件命名 */
  task_type: 'paper' | 'rewrite' | 'polish'
  /** vendor 商品类型，如 paper_6000 / rewrite_duplicate / polish_document */
  product_type: string
  /** vendor 商品名称，如 论文6000字 */
  product_name: string
  title: string
  requirements: string
  word_count: number
  price: string
  final_price: string
  status: string
  filepath: string
  /** 正文文件是否存在（后端真实文件检测） */
  has_file: boolean
  /** 任务书文件是否存在 */
  has_task_book: boolean
  /** 开题报告文件是否存在 */
  has_proposal: boolean
  /** 是否降重（来自下单选项） */
  plagiarism_check: boolean
  /** 是否降低 AIGC（来自下单选项） */
  reduce_aigc: boolean
  with_taskbook: number
  with_proposal: number
  with_reduce_aigc: number
  download_expired: number
  taskbook_download_expired: number
  proposal_download_expired: number
  created_at: string
}

export interface YouyouPaperListResult {
  items: YouyouPaperListItem[]
  total: number
  total_pages: number
  current_page: number
}

export interface YouyouPaperListParams {
  page?: number
  page_size?: number
  product_type?: string
  title?: string
  status?: string
}

// 论文管理列表（本地分页 + 过滤）
export function getYouyouPaperList(params: YouyouPaperListParams, config?: AxiosRequestConfig) {
  return http.get<YouyouPaperListResult>('/youyou/paper/list', params, config)
}
