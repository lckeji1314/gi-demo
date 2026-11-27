<template>
  <a-split v-model:size="size" class="gi-page-layout" :class="getClass" min="1px" max="600px" :disabled="!slots.left">
    <template #first>
      <div v-if="slots.left" class="gi-page-layout__left" :style="props.leftStyle">
        <slot name="left"></slot>
      </div>
    </template>
    <template #second>
      <div v-if="slots.header" class="gi-page-layout__header" :style="props.headerStyle">
        <slot name="header"></slot>
      </div>
      <div class="gi-page-layout__body" :style="props.bodyStyle">
        <slot></slot>
      </div>
    </template>
    <template v-if="slots.left" #resize-trigger-icon>
      <SplitButton :collapsed="parseInt(size) < 20" @click="handleClick"></SplitButton>
    </template>
  </a-split>
</template>

<script setup lang='ts'>
import type { PageLayoutProps as Props } from './type'
import SplitButton from './SplitButton.vue'

defineOptions({ name: 'GiPageLayout' })

const props = withDefaults(defineProps<Props>(), {
  size: '270px',
  margin: false,
  inner: false,
  headerBordered: true,
  leftStyle: () => ({}),
  headerStyle: () => ({}),
  bodyStyle: () => ({}),
  collapsed: false
})

/** 组件插槽定义 */
defineSlots<{
  header: () => void
  left: () => void
  default: () => void
}>()

const slots = useSlots()
const size = ref(props.collapsed ? '0px' : props.size)
const collapsing = ref(false)

watch(
  () => [props.collapsed, props.size] as const,
  ([collapsed, sz]) => {
    size.value = collapsed ? '0px' : sz
  }
)

const getClass = computed(() => {
  return {
    'gi-page-layout--disabled': !slots.left,
    'gi-page-layout--has-left': !!slots.left,
    'gi-page-layout--margin': props.margin,
    'gi-page-layout--inner': props.inner,
    'gi-page-layout--has-header': slots.header,
    'gi-page-layout--header-bordered': props.headerBordered,
    'gi-page-layout--collapsing': collapsing.value
  }
})

function handleClick() {
  collapsing.value = true
  setTimeout(() => {
    collapsing.value = false
  }, 300)
  size.value = Number.parseInt(size.value) > 20 ? '0px' : props.size
}
</script>

<style lang='scss' scoped>
:deep(.arco-split-pane) {
  display: flex;
  flex-direction: column;
  height: 100%;
  overflow: hidden;

  @media (width <= 768px) {
    height: auto;
    min-height: 100%;
    overflow: hidden auto;
  }
}

:deep(.arco-split-trigger) {
  position: relative;
}

:deep(.arco-split-trigger-icon-wrapper) {
  position: absolute;
  top: 50%;
  left: 50%;
  z-index: 9;
  width: 16px;
  height: 100%;
  user-select: none;
  background-color: transparent;
  transform: translate(-50%, -50%);

  .arco-split-trigger-icon {
    display: none;
  }

  &:hover,
  &:active {
    &::before {
      width: 2px;
      background-color: var(--color-primary-light-2);
    }
  }

  &::before {
    position: absolute;
    top: 0;
    left: 50%;
    width: 1px;
    height: 100%;
    content: '';
    background-color: var(--color-border-2);
    transform: translateX(-50%);
  }
}

.gi-page-layout {
  box-sizing: border-box;
  display: flex;
  flex: 1;
  width: auto;
  height: 100%;
  overflow: hidden;
  background-color: var(--color-bg-1);

  @media (width <= 768px) {
    height: auto;
    min-height: 100%;
    overflow-x: hidden;
  }
}

.gi-page-layout--margin {
  margin: $margin;
}

.gi-page-layout--inner {
  .gi-page-layout__header {
    padding: 0;
  }

  .gi-page-layout__body {
    padding-right: 0;
    padding-bottom: 0;
    padding-left: 0;
  }
}

.gi-page-layout--header-bordered {
  .gi-page-layout__header {
    border-bottom: 1px solid var(--color-border);
  }
}

.gi-page-layout--disabled {
  :deep(> .arco-split-pane-first) {
    display: none;
  }
}

.gi-page-layout--collapsing {
  :deep(> .arco-split-pane-first) {
    transition: flex-basis 0.3s;
  }
}

.gi-page-layout__left {
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  height: 100%;
  padding: $padding;
  overflow: hidden;
}

.gi-page-layout__header {
  box-sizing: border-box;
  padding: $padding;
  padding-bottom: 0;
}

/* 在 <style scoped> 中找到 .gi-page-layout__body 的媒体查询部分修改如下： */
.gi-page-layout__body {
  box-sizing: border-box;
  display: flex;
  flex: 1;
  flex-direction: column;
  padding: $padding;

  /* 纵向 auto 兜底：内容若未自行管理高度（如 tabs 包裹的表格），页面可滚动到分页，而不是被裁掉 */
  overflow: hidden auto;

  @media (width <= 768px) {
    flex: none;
    min-height: 0;

    /* ✨核心修改：增加底部安全边距，确保滚动到底部不被遮挡 */
    padding-bottom: calc(#{$padding} + env(safe-area-inset-bottom) + 20px);
    overflow-x: hidden;
  }
}

@media (width <= 768px) {
  .gi-page-layout--disabled {
    :deep(> .arco-split-pane-second) {
      overflow-x: hidden;
    }
  }

  /* 窄屏：与 props.collapsed / UA 无关，强制单栏主内容（避免桌面 UA + 窄视口仍显示侧栏） */
  .gi-page-layout--has-left {
    :deep(.arco-split-pane-first) {
      display: none !important;
    }

    :deep(.arco-split-trigger) {
      display: none !important;
    }

    :deep(.arco-split-pane-second) {
      flex: 1 1 auto !important;
      width: 100% !important;
      min-width: 0 !important;
      max-width: 100% !important;
    }
  }
}
</style>
