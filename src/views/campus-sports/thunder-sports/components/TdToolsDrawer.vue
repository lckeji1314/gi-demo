<template>
  <a-drawer
    :visible="visible"
    title="雷电运动工具箱"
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
        :price-items="[{ label: '基准单价', price: item.price || 0, unit: '公里' }]"
        :meta-items="item.id === 'leidian_lejian' ? [] : [{ label: '计费说明', value: '步道系列单次超过 2 公里时，最高按 2 公里计费' }]"
        :links="item.urls || []"
        @add="select(item)"
      />
      <a-empty v-if="!list.length" description="暂无平台配置" />
    </a-space>
  </a-drawer>
</template>

<script setup lang="ts">
import { useDevice } from '@/hooks'
import SportsToolboxPanel from '../../components/SportsToolboxPanel.vue'

interface SportsConfigUrl {
  name: string
  url: string
}

interface ThunderItem {
  id: string
  name: string
  price?: string | number
  announcement?: string
  urls?: SportsConfigUrl[]
  enabled?: boolean
}

defineProps<{
  visible: boolean
  list: ThunderItem[]
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'add', projectId: string): void
}>()

const { isMobile } = useDevice()

const isAvailable = (item: ThunderItem) => item.enabled !== false && Number.isFinite(Number(item.price)) && Number(item.price) > 0

const select = (item: ThunderItem) => {
  if (!isAvailable(item)) return
  emit('update:visible', false)
  emit('add', item.id)
}
</script>
