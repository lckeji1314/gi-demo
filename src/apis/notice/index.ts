import http from '@/utils/http'

export interface NoticeItem {
  id?: number
  title: string
  content: string
  status?: number
  is_top?: number
  created_at?: string  // 后端返回的格式化时间字符串，格式为 "YYYY-MM-DD HH:mm:ss"
  meta?: Record<string, any>
}

/** 获取前台公告列表 */
export function getNoticeList(page = 1, limit = 20): Promise<NoticeItem[]> {
  return http.get(`/notice/list?page=${page}&limit=${limit}`).then((res: any) => {
    const data = res.data || []
    return (data || []).map((it: any) => ({
      id: it.id,
      title: it.noticeTitle || it.notice_title || it.title || '',
      content: it.noticeContent || it.notice_content || it.content || '',
      status: it.status,
      is_top: it.isTop || it.is_top || 0,
      created_at: it.created_at || '',  // 后端已格式化，直接透传
      meta: it.meta || {}
    }))
  })
}
