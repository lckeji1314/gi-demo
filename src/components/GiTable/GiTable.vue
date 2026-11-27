<!--
  @file GiTable 组件
  @description 增强型表格组件，支持全屏、列设置、斑马纹、边框等功能
-->
<template>
  <div class="gi-table" :class="{ 'gi-table--fullscreen': isFullscreen }">
    <!-- 表格头部区域：工具组移到筛选栏且无标题/额外内容时整块不渲染，避免留白条 -->
    <div v-if="showHeader" class="gi-table__header">
      <!-- 左侧标题/操作区域 -->
      <div class="gi-table__header-left">
        <slot name="custom-title">
          <div v-if="props.title" class="gi-table__title">{{ props.title }}</div>
        </slot>
      </div>

      <!-- 右侧工具栏：工具组未移走时落在这里 -->
      <div class="gi-table__header-right">
        <slot name="custom-extra"></slot>
        <div :id="localToolsAnchorId" class="gi-table__tools-slot"></div>
      </div>
    </div>

    <!-- 表格操作按钮组：挂载完成前保持 disabled（锚点尚未入文档，提前解析会崩溃）；
         挂载后有 GiFilterBar 则移到筛选栏与搜索按钮同排，否则落到表格头部锚点 -->
    <Teleport :to="toolsTarget" :disabled="!toolsTarget">
      <div class="gi-table__tools">
        <!-- 斑马纹开关 -->
        <a-tooltip content="斑马纹">
          <a-switch v-model="stripe" size="small" type="round" />
        </a-tooltip>

        <!-- 刷新按钮 -->
        <a-tooltip content="刷新">
          <a-button size="mini" class="gi_hover_btn" aria-label="刷新表格" @click="handleRefresh">
            <template #icon><icon-refresh :size="18" /></template>
          </a-button>
        </a-tooltip>

        <!-- 全屏按钮 -->
        <a-tooltip content="全屏">
          <a-button size="mini" class="gi_hover_btn" :aria-label="isFullscreen ? '退出全屏' : '表格全屏'" @click="toggleFullscreen">
            <template #icon>
              <icon-fullscreen v-if="!isFullscreen" :size="18" />
              <icon-fullscreen-exit v-else :size="18" />
            </template>
          </a-button>
        </a-tooltip>

        <!-- 边框显示按钮 -->
        <a-tooltip content="显示边框">
          <a-button size="mini" class="gi_hover_btn" aria-label="切换表格边框" @click="toggleBorder">
            <template #icon>
              <IconBorders />
            </template>
          </a-button>
        </a-tooltip>

        <!-- 表格尺寸设置 -->
        <a-dropdown @select="handleSizeChange">
          <a-tooltip content="表格尺寸">
            <a-button size="mini" class="gi_hover_btn" aria-label="表格尺寸">
              <template #icon>
                <IconTableSize />
              </template>
            </a-button>
          </a-tooltip>
          <template #content>
            <a-doption v-for="item in TABLE_SIZE_OPTIONS" :key="item.value" :value="item.value"
              :active="item.value === size">
              {{ item.label }}
            </a-doption>
          </template>
        </a-dropdown>

        <!-- 列设置按钮 -->
        <a-popover v-if="showSettingColumnBtn" trigger="click" position="br"
          :content-style="{ minWidth: '120px', padding: '6px 8px 10px' }">
          <a-button type="primary" size="mini" aria-label="列设置">
            <template #icon><icon-settings /></template>
          </a-button>
          <template #content>
            <!-- 列拖拽排序区域 -->
            <div class="gi-table__draggable">
              <VueDraggable v-model="settingColumnList" :animation="150">
                <div v-for="item in settingColumnList" :key="item.key" class="gi-table__draggable-item">
                  <div class="gi-table__draggable-item-move">
                    <icon-drag-dot-vertical />
                  </div>
                  <a-checkbox v-model:model-value="item.show" :disabled="item.disabled">
                    {{ item.title }}
                  </a-checkbox>
                </div>
              </VueDraggable>
            </div>
            <a-divider :margin="6" />
            <a-row justify="center">
              <a-button type="primary" size="mini" long @click="resetSettingColumns">
                <template #icon><icon-refresh /></template>
                <template #default>重置</template>
              </a-button>
            </a-row>
          </template>
        </a-popover>
      </div>
    </Teleport>

    <!-- 表格主体区域 -->
    <div class="gi-table__container">
      <a-table ref="tableRef" v-bind="tableProps" :stripe="stripe" :size="size" :bordered="{ cell: isBordered }"
        :columns="visibleColumns" :data="data">
        <!-- #columns 插槽单独处理：按列设置过滤 + 排序后再渲染，插槽写法才能支持列设置 -->
        <template v-if="slots.columns" #columns>
          <component :is="entry.vnode" v-for="entry in orderedSlotColumns" :key="entry.key" />
        </template>
        <template v-for="key in passthroughSlotKeys" :key="key" #[key]="scope">
          <!-- only bind scope when it's a plain object; guard against arrays/primitives to avoid invalid attribute names -->
          <slot :key="key" :name="key" v-bind="(scope && typeof scope === 'object' && !Array.isArray(scope)) ? scope : {}" />
        </template>
      </a-table>
    </div>
  </div>
</template>

<script setup lang="ts" generic="T extends TableData">
import type { DropdownInstance, TableColumnData, TableData, TableInstance } from '@arco-design/web-vue'
import type { VNode } from 'vue'
import type { TableProps } from './type'
import { omit } from 'lodash-es'
import { cloneVNode, computed, Fragment, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { VueDraggable } from 'vue-draggable-plus'
import IconBorders from '@/components/icons/IconBorders.vue'
import IconTableSize from '@/components/icons/IconTableSize.vue'
import { useTableStore } from '@/stores/useTableStore'
import { TABLE_TOOLS_ANCHOR_ID } from './tools-anchor'

defineOptions({ name: 'GiTable' })

// Props 默认值
const props = withDefaults(defineProps<Props>(), {
  title: '',
  toolsInFilterBar: true,
  disabledColumnKeys: () => [],
  data: () => []
})

/** Emits 类型定义 */
const emit = defineEmits<{
  (e: 'refresh'): void
}>()

/** Slots 类型定义 */
defineSlots<{
  'th': (props: { column: TableColumnData }) => void
  'thead': () => void
  'empty': (props: { column: TableColumnData }) => void
  'summary-cell': (props: { column: TableColumnData, record: T, rowIndex: number }) => void
  'pagination-right': () => void
  'pagination-left': () => void
  'td': (props: { column: TableColumnData, record: T, rowIndex: number }) => void
  'tr': (props: { record: T, rowIndex: number }) => void
  'tbody': () => void
  'drag-handle-icon': () => void
  'footer': () => void
  'expand-row': (props: { record: T }) => void
  'expand-icon': (props: { record: T, expanded?: boolean }) => void
  'columns': () => void
  'custom-title': () => void
  'custom-extra': () => void
  [propsName: string]: (props: { key: string, record: T, column: TableColumnData, rowIndex: number }) => void
}>()

/** Props 类型定义 */
interface Props extends TableProps {
  /** 表格标题 */
  title?: string
  /** 将工具栏移到筛选栏 */
  toolsInFilterBar?: boolean
  /** 禁止控制显示隐藏的列 */
  disabledColumnKeys?: string[]
  /** 表格数据 */
  data?: T[]
}

const slots = useSlots()
const attrs = useAttrs()

/** 表格属性计算 */
const tableProps = computed(() => {
  // style 只应作用于组件根节点（Vue 自动继承），不能再透传给内层 a-table，否则 margin 会被应用两次产生大空隙
  return { ...omit(attrs, ['style']), ...omit(props, ['title', 'toolsInFilterBar', 'disabledColumnKeys']) }
})

/** 组件状态 */
const tableRef = useTemplateRef('tableRef')
const tableStore = useTableStore()
const isFullscreen = ref(false)

// 斑马纹/尺寸/边框走全局持久化 store，切换路由后保持用户选择
const stripe = computed({
  get: () => tableStore.stripe,
  set: (val) => tableStore.setStripe(val)
})
const size = computed(() => tableStore.size)
const isBordered = computed(() => tableStore.bordered)

/** 表格尺寸选项 */
const TABLE_SIZE_OPTIONS = [
  { label: '迷你', value: 'mini' },
  { label: '小型', value: 'small' },
  { label: '中等', value: 'medium' },
  { label: '大型', value: 'large' }
] as const

/** 处理表格尺寸变更 */
const handleSizeChange: DropdownInstance['onSelect'] = (value) => {
  if (value) {
    tableStore.setSize(value as TableInstance['size'])
  }
}

/** 处理表格刷新 */
const handleRefresh = () => {
  emit('refresh')
}

/** 切换全屏状态 */
const toggleFullscreen = () => {
  isFullscreen.value = !isFullscreen.value
}

/** 切换边框显示 */
const toggleBorder = () => {
  tableStore.setBordered(!tableStore.bordered)
}

/**
 * #columns 插槽里的 a-table-column 节点。
 * 绝大多数页面用插槽而非 columns prop 声明列，这里把插槽 VNode 摊平，
 * 让列设置（显隐 + 拖拽排序）对两种写法都生效。
 */
const slotColumnVNodes = computed(() => {
  if (!slots.columns) return []
  const flatten = (nodes: VNode[]): VNode[] => nodes.flatMap((node) => {
    // v-for / template 会包一层 Fragment，需要递归摊平
    if (node.type === Fragment && Array.isArray(node.children)) {
      return flatten(node.children as VNode[])
    }
    const name = (node.type as { name?: string })?.name
    return name === 'TableColumn' ? [node] : []
  })
  return flatten(slots.columns() ?? [])
})

/** 取列的稳定标识：优先 dataIndex，其次标题 */
const getColumnKey = (vnode: VNode): string => {
  const p = (vnode.props ?? {}) as { 'dataIndex'?: string, 'data-index'?: string, 'title'?: string }
  return p.dataIndex || p['data-index'] || p.title || ''
}

/** 键 + 节点的配对列表：重名/无名列追加序号后缀，保证键唯一，避免 Map 吞列 */
const slotColumnEntries = computed(() => {
  const seen = new Map<string, number>()
  return slotColumnVNodes.value.map((vnode) => {
    const base = getColumnKey(vnode)
    const count = seen.get(base) ?? 0
    seen.set(base, count + 1)
    return { key: count === 0 && base ? base : `${base}#${count}`, vnode }
  })
})

/** 列设置相关逻辑 */
const showSettingColumnBtn = computed(() => {
  const columns = props.columns as TableColumnData[] | undefined
  return Boolean(columns?.length) || slotColumnVNodes.value.length > 0
})

/** 列设置项类型 */
interface SettingColumnItem {
  /** 列标题 */
  title: string
  /** 列标识 */
  key: string
  /** 是否显示 */
  show: boolean
  /** 是否禁用 */
  disabled: boolean
}

const settingColumnList = ref<SettingColumnItem[]>([])

/** 重置列设置：插槽写法与 columns prop 写法统一成同一份配置列表 */
const resetSettingColumns = () => {
  const fromSlot = slotColumnEntries.value
  if (fromSlot.length) {
    settingColumnList.value = fromSlot.map(({ key, vnode }) => ({
      key,
      title: (vnode.props as { title?: string })?.title ?? '',
      show: true,
      disabled: props.disabledColumnKeys.includes(key)
    }))
    return
  }

  if (!props.columns) {
    settingColumnList.value = []
    return
  }

  const columns = props.columns as TableColumnData[]
  settingColumnList.value = columns.map((column) => {
    const key = column.dataIndex || (typeof column.title === 'string' ? column.title : '')
    return {
      key,
      title: typeof column.title === 'string' ? column.title : '',
      show: true,
      disabled: props.disabledColumnKeys.includes(key)
    }
  })
}

/**
 * 监听列来源变化，重置列设置。
 * 只比较 key 列表，避免 VNode 每次渲染都是新对象导致无限重置、把用户的选择冲掉。
 */
watch(
  () => [
    (props.columns as TableColumnData[] | undefined)?.map((c) => c.dataIndex ?? c.title).join('|'),
    slotColumnEntries.value.map((e) => e.key).join('|')
  ].join('#'),
  () => resetSettingColumns(),
  { immediate: true }
)

/** 本表格头部的兜底锚点：同页可能有多个 GiTable，用 useId 保证 id 唯一 */
const localToolsAnchorId = `gi-table-tools-${useId()}`

/**
 * 工具组的 Teleport 目标：
 * - 页面有 GiFilterBar 且锚点未被占用 → 移到筛选栏，与搜索按钮同排
 * - 否则 / 全屏时 → 回落到表格自身头部锚点
 * 关键约束：初次挂载时整棵页面子树尚未插入 document，querySelector 解析不到
 * 同页锚点（Vue 会在后续 patch 时因 target=null 崩溃），因此挂载前必须保持
 * disabled，onMounted 后（锚点已入 document）再启用。
 * 同页可能有多个 GiTable（如 physical-mall 两个表格），用 data-owner 抢占标记
 * 保证只有第一个表格入驻筛选栏，其余留在自身头部。
 */
const isMounted = ref(false)
const filterBarAnchorReady = ref(false)

const toolsInFilterBar = computed(() => isMounted.value && !isFullscreen.value && filterBarAnchorReady.value)

const toolsTarget = computed<string | null>(() => {
  if (!isMounted.value) return null
  return toolsInFilterBar.value ? `#${TABLE_TOOLS_ANCHOR_ID}` : `#${localToolsAnchorId}`
})

onMounted(() => {
  const anchor = document.getElementById(TABLE_TOOLS_ANCHOR_ID)
  if (props.toolsInFilterBar && anchor && !anchor.dataset.owner) {
    anchor.dataset.owner = localToolsAnchorId
    filterBarAnchorReady.value = true
  }
  isMounted.value = true
})

onBeforeUnmount(() => {
  const anchor = document.getElementById(TABLE_TOOLS_ANCHOR_ID)
  if (anchor?.dataset.owner === localToolsAnchorId) {
    delete anchor.dataset.owner
  }
})

/** 头部无标题、无额外内容且工具组已移走时不渲染，消除表格上方的空白条 */
const showHeader = computed(() => {
  if (!toolsInFilterBar.value) return true
  return Boolean(props.title || slots['custom-title'] || slots['custom-extra'])
})

/** 透传给 a-table 的插槽：columns 由本组件接管过滤排序，不能再原样透传 */
const passthroughSlotKeys = computed(() => Object.keys(slots).filter((key) => key !== 'columns'))

/** 插槽列按用户设置过滤 + 排序后的渲染列表 */
const orderedSlotColumns = computed(() => {
  const entries = slotColumnEntries.value
  if (!entries.length) return []

  const map = new Map(entries.map(({ key, vnode }) => [key, vnode]))
  // cloneVNode：VNode 不能跨渲染复用，克隆后再挂载，避免复用同一对象导致的更新异常
  const ordered = settingColumnList.value
    .filter((item) => item.show)
    .map((item) => {
      const vnode = map.get(item.key)
      return vnode ? { key: item.key, vnode: cloneVNode(vnode) } : undefined
    })
    .filter(Boolean) as { key: string, vnode: VNode }[]

  // 设置列表尚未初始化时回退为原始顺序，避免首帧空表
  return ordered.length || settingColumnList.value.length ? ordered : entries
})

/** 计算显示的列 */
const visibleColumns = computed(() => {
  if (!props.columns) return []

  const columns = props.columns as TableColumnData[]
  const columnMap = new Map(
    columns.map((col) => [
      col.dataIndex || (typeof col.title === 'string' ? col.title : ''),
      col
    ])
  )

  // 按照设置列表的顺序返回可见列
  return settingColumnList.value
    .filter((item) => item.show)
    .map((item) => columnMap.get(item.key))
    .filter(Boolean) as TableColumnData[]
})

defineExpose({ tableRef })
</script>

<style lang="scss" scoped>
.gi-table {
  display: flex;
  flex: 1;
  flex-direction: column;
  overflow: hidden;
  background: var(--color-bg-1);

  &--fullscreen {
    position: fixed;
    inset: 0;
    z-index: 1001;
    padding: $padding;
  }

  &__header {
    display: flex;
    flex-wrap: wrap;
    gap: $list-gap-sm;
    align-items: center;
    justify-content: space-between;
    margin-bottom: $list-gap-sm;
  }

  // 工具组未移到筛选栏时的落点，空时不占位
  &__tools-slot {
    display: flex;
    align-items: center;

    &:empty {
      display: none;
    }
  }

  &__header-left,
  &__header-right {
    display: flex;
    flex-wrap: wrap;
    gap: $list-gap-sm;
    align-items: center;
    min-width: 0;
  }

  &__header-left:empty {
    display: none;
  }

  &__header-right {
    margin-left: auto;
  }

  // 图标按钮组：比操作按钮更紧凑，视觉上归为一组
  &__tools {
    display: flex;
    flex-shrink: 0;
    gap: $list-gap-sm;
    align-items: center;
  }

  &__container {
    max-height: 100%;
    overflow: hidden;
  }

  &__title {
    font-size: 18px;
    font-weight: 500;
    line-height: 1.5;
    color: var(--color-text-1);
  }

  &__draggable {
    box-sizing: border-box;
    max-height: 250px;
    padding: 1px 0;
    overflow: hidden auto;
  }

  &__draggable-item {
    display: flex;
    align-items: center;
    cursor: pointer;

    &:hover {
      background-color: var(--color-fill-2);
    }

    &-move {
      padding: 0 2px;
      cursor: move;
    }

    :deep(.arco-checkbox) {
      width: 100%;
      font-size: 12px;

      .arco-checkbox-icon {
        width: 14px;
        height: 14px;
      }
    }
  }

  @media (width <= 768px) {
    flex: none;
    min-height: 50vh;
    overflow-x: hidden;

    &__container {
      max-height: none;
      overflow-x: hidden;
    }

    // 移动端：操作区占满整行，图标工具组右对齐单独一行
    &__header {
      align-items: stretch;
    }

    &__header-left {
      width: 100%;

      :deep(.arco-btn) {
        flex: 1;
      }
    }

    &__header-right {
      width: 100%;
      margin-left: 0;
    }

    &__tools {
      margin-left: auto;
    }
  }
}
</style>
