<template>
  <a-drawer
    :visible="visible"
    title="平台工具箱"
    :width="isMobile ? '100%' : '520px'"
    :footer="false"
    @update:visible="emit('update:visible', $event)"
  >
    <a-space direction="vertical" fill :size="20">
      <a-alert>查看平台公告与价格，选择对应平台即可添加订单。</a-alert>

      <CopAnnouncement :announcements="announcements" />

      <SportsToolboxPanel
        v-for="item in platformList"
        :key="item.value"
        :title="item.label"
        :enabled="hasPrice(item.value)"
        :price-items="hasPrice(item.value) ? [{ label: '当前单价', price: prices[item.value], unit: '天' }] : []"
        :meta-items="hasPrice(item.value) ? [] : [{ label: '价格说明', value: '暂无价格配置' }]"
        @add="handleAdd(item.value)"
      />
    </a-space>
  </a-drawer>
</template>

<script setup lang="ts">
import { useDevice } from '@/hooks'
import SportsToolboxPanel from '@/views/campus-sports/components/SportsToolboxPanel.vue'
import { platformList as defaultPlatformList } from '../composables/useCopOrder'
import CopAnnouncement from './CopAnnouncement.vue'

const props = withDefaults(defineProps<{
  visible: boolean
  announcements: string[]
  prices: Record<string, number>
  platformList?: typeof defaultPlatformList
}>(), {
  platformList: () => defaultPlatformList
})

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'add', platform: string): void
}>()

const { isMobile } = useDevice()

function hasPrice(platform: string) {
  const price = props.prices[platform]
  return price !== undefined && price !== null && String(price).trim() !== '' && Number.isFinite(Number(price)) && Number(price) >= 0
}

function handleAdd(platform: string) {
  emit('update:visible', false)
  emit('add', platform)
}
</script>
