<!--
  @file GiFilterBar 组件 - 列表页统一的「操作栏 + 筛选栏」容器
  @description 收敛各订单列表页重复手写的 .action-bar / .search-area 结构与响应式媒体查询。
    左侧放操作按钮（#actions 插槽），右侧放筛选项 + 搜索/重置（默认插槽）。
    移动端（≤768px）自动纵向堆叠、筛选项撑满整行，无需各页面各写一遍 @media。
  @example
    <GiFilterBar>
      <template #actions>
        <a-button type="primary">添加</a-button>
      </template>
      <a-select class="gi-filter-item" />
      <a-input class="gi-filter-item" />
      <template #more>
        <a-input class="gi-filter-item" />
      </template>
      <template #operations>
        <a-button type="primary" @click="search">搜索</a-button>
        <a-button @click="reset">重置</a-button>
      </template>
    </GiFilterBar>

    筛选项较多时放进 #more：手机端默认收起并显示「更多筛选」，桌面端始终展开。
    同页 GiTable 的工具图标（刷新/密度/列设置/全屏）会自动移到搜索按钮同排。
-->
<template>
  <div class="gi-filter-bar">
    <div v-if="$slots.actions" class="gi-filter-bar__actions">
      <slot name="actions" />
    </div>

    <div class="gi-filter-bar__search">
      <slot />
      <!-- 次要筛选项：手机端默认收起，避免筛选项过多把表格挤出首屏 -->
      <slot v-if="!isCollapsed" name="more" />
      <div v-if="$slots.operations" class="gi-filter-bar__operations">
        <slot name="operations" />
        <div v-if="$slots.more && isMobile" class="gi-filter-bar__toggle" @click="expanded = !expanded">
          <span>{{ expanded ? '收起筛选' : '更多筛选' }}</span>
          <IconUp v-if="expanded" />
          <IconDown v-else />
        </div>
      </div>
      <!-- GiTable 的工具图标组会 Teleport 到这里，与搜索按钮同排 -->
      <div :id="toolsAnchorId" class="gi-filter-bar__tools-anchor"></div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { IconDown, IconUp } from '@arco-design/web-vue/es/icon'
import { computed, ref, useSlots } from 'vue'
import { TABLE_TOOLS_ANCHOR_ID } from '@/components/GiTable/tools-anchor'
import { useDevice } from '@/hooks'

defineOptions({ name: 'GiFilterBar' })

const toolsAnchorId = TABLE_TOOLS_ANCHOR_ID

const slots = useSlots()
const { isMobile } = useDevice()
const expanded = ref(false)

/** 仅手机端折叠 #more 里的次要筛选项，桌面端始终展开 */
const isCollapsed = computed(() => Boolean(slots.more) && isMobile.value && !expanded.value)
</script>

<style lang="scss" scoped>
.gi-filter-bar {
  display: flex;
  flex-wrap: wrap;
  gap: $list-gap-sm;
  align-items: center;
  margin-bottom: $list-gap;

  &__actions,
  &__search,
  &__operations {
    display: flex;
    flex-wrap: wrap;
    gap: $list-gap-sm;
    align-items: center;
  }

  // 筛选项从左侧自然排布并吃掉剩余宽度，不做右对齐（否则左侧会空一大片）
  &__search {
    flex: 1 1 auto;
    min-width: 0;
  }

  &__actions {
    flex-shrink: 0;
  }

  &__operations {
    flex-shrink: 0;
  }

  // 折叠切换按钮：文字 + 箭头，弱化为次要操作
  &__toggle {
    display: flex;
    flex-shrink: 0;
    gap: 2px;
    align-items: center;
    font-size: 13px;
    color: rgb(var(--primary-6));
    cursor: pointer;
    user-select: none;
  }

  // 工具图标组：紧跟搜索按钮之后；空锚点不占位（未挂载 / 全屏时）
  &__tools-anchor {
    display: flex;
    flex-shrink: 0;
    align-items: center;

    &:empty {
      display: none;
    }
  }

  // 筛选控件弹性宽度：以 token 为基准伸缩填满整行，避免出现"短一截"的输入框
  :deep(.gi-filter-item) {
    flex: 1 1 $list-filter-width;
    min-width: $list-filter-width;
    max-width: $list-filter-max;
  }

  // 组合控件（类型下拉 + 关键词）天然更宽，统一在此放宽，页面不用再写 width
  :deep(.arco-input-group.gi-filter-item) {
    flex-grow: 1.5;
    max-width: none;
  }
}

// 窄屏：筛选项每行一个铺满整行，宽度一致；按钮各自平分一行
@media screen and (width <= 768px) {
  .gi-filter-bar {
    align-items: stretch;

    &__actions,
    &__search,
    &__operations {
      width: 100%;
    }

    // 手机端每行一个控件，避免两列挤压导致下拉/日期显示不全
    &__search {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
    }

    // 网格下清掉 PC 的伸缩与最大宽度约束，由列宽决定，杜绝"短一截"
    :deep(.gi-filter-item) {
      min-width: 0;
      max-width: none;
      width: 100%;
    }

    // 日期区间、关键词组合等较宽控件独占整行
    :deep(.gi-filter-item--wide),
    :deep(.arco-picker-range),
    :deep(.arco-input-group) {
      grid-column: 1 / -1;
    }

    &__operations {
      grid-column: 1 / -1;
      display: flex;
    }

    &__actions :deep(.arco-btn),
    &__operations :deep(.arco-btn) {
      flex: 1;
    }

    // 工具图标组独占一行并右对齐，图标间距收紧
    &__tools-anchor {
      grid-column: 1 / -1;
      justify-content: flex-end;
    }
  }
}
</style>
