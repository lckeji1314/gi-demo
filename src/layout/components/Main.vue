<!--
  @file Main 组件
  @description 主内容区组件，支持路由切换动画、页面缓存和组件重载功能
-->
<template>
  <a-layout class="main">
    <router-view v-slot="{ Component, route }">
      <transition :name="appStore.transitionName" mode="out-in" appear>
        <keep-alive :include="includeList">
          <component :is="Component" v-if="Component && tabsStore.reloadFlag" :key="route.path" />
        </keep-alive>
      </transition>
    </router-view>
  </a-layout>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useAppStore, useTabsStore } from '@/stores'

/** 组件名称 */
defineOptions({ name: 'AppMain' })

/** 状态管理 */
const appStore = useAppStore()
const tabsStore = useTabsStore()

// ensure keep-alive include list contains only valid strings (guard persisted nulls)
const includeList = computed(() => (tabsStore.cacheList || []).filter((n): n is string => typeof n === 'string' && !!n))
</script>

<style lang="scss" scoped>
.main {
  position: relative;
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
  overflow: hidden;

  @media (width <= 768px) {
    overflow-y: auto;
    -webkit-overflow-scrolling: touch;
  }
}
</style>
