<!--
  @file Logo 组件
  @description 系统 Logo 组件，支持折叠状态和首页导航功能
-->
<template>
  <section class="system-logo" :class="{ collapsed: props.collapsed }" @click="handleHomeNavigation">
    <img class="logo" :src="thumbUrl(logoUrl, 128)" :alt="siteName" width="32" height="32" />
    <span v-if="!props.hideName" class="system-name gi_line_1">{{ siteName }}</span>
  </section>
</template>

<script setup lang="ts">
/** 组件名称 */
import { useDictStore } from '@/stores'
import { thumbUrl } from '@/utils/thumb'

defineOptions({ name: 'Logo' })

/** Props 默认值 */
const props = withDefaults(defineProps<Props>(), {
  collapsed: false,
  hideName: false
})

/** Props 类型定义 */
interface Props {
  /** 是否折叠状态 */
  collapsed?: boolean
  /** 是否隐藏名称 */
  hideName?: boolean
}

/** 路由实例 */
const router = useRouter()
const dictStore = useDictStore()

/** Logo 地址（从 logo 字典获取，默认走 /uploads/favicon.png） */
const logoUrl = computed(() => {
  const dictOptions = dictStore.getDictOptions('logo')
  if (dictOptions.length > 0 && dictOptions[0].value) {
    return String(dictOptions[0].value)
  }
  return '/uploads/favicon.png'
})

/** 网站名称（从 sitename 字典获取） */
const siteName = computed(() => {
  const dictOptions = dictStore.getDictOptions('sitename')
  if (dictOptions.length > 0) {
    return String(dictOptions[0].label || dictOptions[0].value || 'Admin Pro')
  }
  return 'Admin Pro'
})

/** 处理首页导航 */
const handleHomeNavigation = () => {
  router.push('/')
}
</script>

<style lang="scss" scoped>
.system-logo {
  box-sizing: border-box;
  display: flex;
  flex-shrink: 0;
  align-items: center;
  height: 56px;
  padding: 0 12px;
  font-size: 20px;
  line-height: 1;
  color: var(--color-text-1);
  cursor: pointer;
  user-select: none;
  transition: padding 0.2s;

  // 折叠状态样式
  &.collapsed {
    justify-content: center;
    padding: 0;

    .system-name {
      display: none;
    }
  }

  // Logo 图片样式
  .logo {
    flex-shrink: 0;
    width: 32px;
    height: 32px;
    overflow: hidden;
    border-radius: 6px;
    transition: all 0.2s;
  }

  // 系统名称样式
  .system-name {
    padding-left: 10px;
    white-space: nowrap;
    transition: color 0.3s;

    &:hover {
      color: $color-theme;
    }
  }
}
</style>
