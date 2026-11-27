import { computed, reactive, ref, watch } from 'vue'
import { useBreakpoint } from '@/hooks'

type Callback = () => void

type Options = {
  defaultPageSize: number
  pageSizeOptions?: number[]
}

/**
 * 分页管理 Hook
 * @description 提供分页状态管理的响应式 Hook，支持响应式断点，自动适配移动端显示
 * @param callback - 分页变化时的回调函数
 * @param options - 分页配置选项，默认每页显示 20 条，可选 pageSizeOptions 自定义每页条数选项
 * @returns  包含分页状态和操作方法的响应式对象
 * {{
 *   current: WritableComputedRef<number>, // 当前页码（可直接赋值，如 pagination.current = 1）
 *   pageSize: WritableComputedRef<number>, // 每页显示数量（可直接赋值）
 *   total: Ref<number>, // 总数据量
 *   pagination: Object, // 完整的分页配置对象（可传入 a-table）
 *   changeCurrent: (page: number) => void, // 改变当前页码
 *   changePageSize: (size: number) => void, // 改变每页显示数量
 *   setTotal: (value: number) => void // 设置总数据量
 * }}
 * @example
 * // 使用默认选项
 * const { pagination } = usePagination(() => { fetchData() })
 *
 * // 搜索时重置到第1页（直接赋值，触发回调）
 * pagination.current = 1
 *
 * // 自定义每页条数选项
 * const { pagination } = usePagination(() => { fetchData() }, {
 *   defaultPageSize: 20,
 *   pageSizeOptions: [20, 50, 100]
 * })
 */
export function usePagination(callback: Callback, options: Options = { defaultPageSize: 20 }) {
  // 获取响应式断点
  const { breakpoint } = useBreakpoint()

  // 内部响应式状态（仅内部修改）
  const currentRef = ref(1)
  const pageSizeRef = ref(options.defaultPageSize)
  const totalRef = ref(0)

  // force=true 表示同值也要触发回调：分页组件的 onChange 被 useTable.search() 用于强制刷新当前页
  function setCurrent(val: number, force = false) {
    if (!force && currentRef.value === val) return
    currentRef.value = val
    callback?.()
  }

  function setPageSize(val: number, force = false) {
    if (!force && pageSizeRef.value === val) return
    pageSizeRef.value = val
    currentRef.value = 1 // 切每页条数时重置到第1页
    callback?.()
  }

  // 可写的 computed ref：直接赋值 pagination.current = 1 即可触发回调
  const current = computed<number>({
    get: () => currentRef.value,
    set: (val: number) => setCurrent(val)
  })

  // 可写的 computed ref：直接赋值 pagination.pageSize = 50 即可触发回调
  const pageSize = computed<number>({
    get: () => pageSizeRef.value,
    set: (val: number) => setPageSize(val)
  })

  // 创建响应式分页配置对象（供 a-table 使用）
  const pagination = reactive({
    showPageSize: true,
    showTotal: true,
    get current() { return currentRef.value },
    set current(val: number) { setCurrent(val) },
    get pageSize() { return pageSizeRef.value },
    set pageSize(val: number) { setPageSize(val) },
    pageSizeOptions: options.pageSizeOptions || [20, 50, 100, 200, 500],
    get total() { return totalRef.value },
    simple: false,
    onChange: (page: number) => setCurrent(page, true),
    onPageSizeChange: (size: number) => setPageSize(size, true)
  })

  // 监听断点变化，自动适配移动端显示
  watch(
    () => breakpoint.value,
    () => {
      // 在 xs（移动端）断点下使用简单模式
      pagination.simple = ['xs'].includes(breakpoint.value)
      // 在 xs（移动端）断点下不显示总数据量
      pagination.showTotal = !['xs'].includes(breakpoint.value)
    },
    { immediate: true }
  )

  // 导出便捷方法
  const changeCurrent = pagination.onChange
  const changePageSize = pagination.onPageSizeChange

  /**
   * 设置总数据量
   * @param value - 新的总数据量
   */
  function setTotal(value: number) {
    totalRef.value = value
  }

  // 导出响应式引用
  const total = computed(() => totalRef.value)

  return {
    current,
    pageSize,
    total,
    pagination,
    changeCurrent,
    changePageSize,
    setTotal
  }
}
