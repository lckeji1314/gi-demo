<template>
  <!-- 所有通过 addCollection 注册的 Iconify 图标（格式为 prefix:name，带冒号） -->
  <Icon v-if="rawIcon && rawIcon.includes(':')" :icon="rawIcon" :width="iconSize" :height="iconSize"></Icon>
  <component :is="resolvedIcon" v-else-if="resolvedIcon" :size="iconSize" />
  <GiSvgIcon v-else-if="rawIcon && !isArcoIconName" :name="rawIcon" :size="iconSize"></GiSvgIcon>
</template>

<script lang="ts" setup>
import type { Component } from 'vue'
import { Icon } from '@iconify/vue'
import { computed, shallowRef, watchEffect } from 'vue'
import GiSvgIcon from '@/components/GiSvgIcon/GiSvgIcon.vue'
import { resolveArcoIcon, toArcoIconName } from '@/utils/arcoIcons'

interface Props {
  icon?: string
  size?: number | string
}

const props = withDefaults(defineProps<Props>(), {
  icon: '',
  size: 18
})

const rawIcon = computed(() => props.icon || '')

const iconSize = computed(() => {
  const s = props.size
  if (typeof s === 'number') return s
  const n = Number.parseInt(s as string, 10)
  return Number.isNaN(n) ? 18 : n
})

/** 菜单图标名来自数据库，运行时才知道，Arco 图标库懒加载后解析 */
const isArcoIconName = computed(() => Boolean(toArcoIconName(rawIcon.value)))
const resolvedIcon = shallowRef<Component | null>(null)

watchEffect(() => {
  const name = rawIcon.value
  if (!name || name.includes(':') || !toArcoIconName(name)) {
    resolvedIcon.value = null
    return
  }
  resolveArcoIcon(name).then((comp) => {
    // 防止异步返回时 icon 已变化
    if (rawIcon.value === name) resolvedIcon.value = comp
  })
})
</script>

<style lang="scss" scoped></style>
