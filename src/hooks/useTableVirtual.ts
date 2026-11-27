import { computed } from 'vue'
import { useBreakpoint } from './useBreakpoint'

/**
 * 表格虚拟滚动 + 响应式滚动配置 Hook
 * @description 为 a-table 提供统一的 scroll 和 virtual-list-props 配置，
 *   桌面端表格体填满剩余空间，移动端固定 60vh 高度，同时开启虚拟滚动优化大数据量渲染性能。
 * @param minWidth - 表格最小宽度（px），用于触发横向滚动，默认 1200
 * @returns {{
 *   tableScroll: ComputedRef<object>,      // 传给 a-table 的 :scroll 属性
 *   virtualProps: ComputedRef<object>,      // 传给 a-table 的 :virtual-list-props 属性
 * }}
 * @example
 * const { tableScroll, virtualProps } = useTableVirtual(1400)
 *
 * <a-table :scroll="tableScroll" :virtual-list-props="virtualProps" ... />
 */
export function useTableVirtual(minWidth = 1200) {
  const { breakpoint } = useBreakpoint()
  const isMobile = computed(() => breakpoint.value === 'xs')

  /** 表格滚动配置：移动端 y 轴固定 60vh，桌面端填满父容器 */
  const tableScroll = computed(() => ({
    x: '100%',
    y: isMobile.value ? '85vh' : '100%',
    minWidth,
  }))

  /**
   * 虚拟滚动配置
   * - estimatedSize: 预估行高（px），大部分表格行高约 48-56px
   * - threshold: 数据量超过此值才启用虚拟滚动，20条以内直接渲染
   * - buffer: 视口外额外渲染的行数，提升快速滚动时的流畅度
   */
  const virtualProps = computed(() => ({
    estimatedSize: 48,
    threshold: 20,
    buffer: 20,
  }))

  return { tableScroll, virtualProps }
}
