<template>
  <ToolsDrawer
    :visible="modelValue"
    :platform-list="platformList"
    :announcements="copAnnouncements"
    :prices="copPrices"
    @update:visible="emit('update:modelValue', $event)"
    @add="emit('add', $event)"
  />
</template>

<script setup lang="ts">
import { platformList as defaultPlatformList } from '../composables/useCopOrder'
import ToolsDrawer from './ToolsDrawer.vue'

defineOptions({ name: 'CopToolsDrawer' })

withDefaults(defineProps<{
  modelValue: boolean
  platformList?: typeof defaultPlatformList
  copAnnouncements?: string[]
  copPrices?: Record<string, number>
}>(), {
  platformList: () => defaultPlatformList,
  copAnnouncements: () => [],
  copPrices: () => ({})
})

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'add', platform: string): void
}>()
</script>
