import type { TableInstance } from '@arco-design/web-vue'
import { defineStore } from 'pinia'
import { ref } from 'vue'

/**
 * 表格外观偏好 Store
 * GiTable 的斑马纹 / 尺寸 / 边框原本是组件内的局部 ref，
 * 切换路由后组件销毁重建就会被重置，且各页面互不相通。
 * 这里集中存放并持久化，让用户设置一次全站生效。
 */
const storeSetup = () => {
  /** 斑马纹 */
  const stripe = ref(true)
  /** 表格尺寸 */
  const size = ref<TableInstance['size']>('medium')
  /** 单元格边框 */
  const bordered = ref(true)

  const setStripe = (val: boolean) => {
    stripe.value = val
  }

  const setSize = (val: TableInstance['size']) => {
    size.value = val
  }

  const setBordered = (val: boolean) => {
    bordered.value = val
  }

  return { stripe, size, bordered, setStripe, setSize, setBordered }
}

export const useTableStore = defineStore('table', storeSetup, { persist: true })
