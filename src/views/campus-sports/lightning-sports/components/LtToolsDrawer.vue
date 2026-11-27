<template>
  <a-drawer
    :visible="visible"
    title="闪电运动工具箱"
    :width="isMobile ? '100%' : 520"
    :footer="false"
    @update:visible="emit('update:visible', $event)"
  >
    <a-space direction="vertical" fill :size="20">
      <a-alert>这里展示当前账号的项目单价及公告。下单金额以订单页面的价格核算为准。</a-alert>
      <SportsToolboxPanel
        v-for="item in list"
        :key="item.id"
        :title="item.name"
        :enabled="isAvailable(item)"
        :announcement="item.announcement"
        :price-items="[{ label: '基准单价', price: item.basePrice || 0, unit: priceUnit(item) }]"
        @add="select(item)"
      />
      <a-empty v-if="!list.length" description="暂无平台配置" />
    </a-space>
  </a-drawer>
</template>

<script setup lang="ts">
import { useDevice } from '@/hooks'
import SportsToolboxPanel from '../../components/SportsToolboxPanel.vue'

interface LightningItem {
  id: string
  name: string
  basePrice?: string | number
  announcement?: string
  enabled?: boolean
}

defineProps<{
  visible: boolean
  list: LightningItem[]
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'add', projectId: string): void
}>()

const { isMobile } = useDevice()

const isAvailable = (item: LightningItem) => item.enabled !== false && Number.isFinite(Number(item.basePrice)) && Number(item.basePrice) > 0
const priceUnit = (item: LightningItem) =>
  ['shandian_ydsj', 'shandian_xbd'].includes(item.id) || ['运动世界', '小步点'].includes(item.name) ? '公里' : '次'

const select = (item: LightningItem) => {
  if (!isAvailable(item)) return
  emit('update:visible', false)
  emit('add', item.id)
}
</script>
