import type { SelectOptionData } from '@arco-design/web-vue'
import http from '@/utils/http'

/** 获取字典数据映射（页面加载使用） */
export function getDictData() {
  return http.get<Record<string, SelectOptionData[]>>('/common/dict/getDictData')
}
