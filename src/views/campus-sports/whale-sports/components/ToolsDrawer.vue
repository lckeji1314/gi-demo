<template>
  <a-drawer
    :visible="visible"
    title="鲸鱼运动工具箱"
    :width="isMobileDrawer ? '100%' : 520"
    :footer="false"
    @update:visible="(val) => emit('update:visible', val)"
  >
    <a-space direction="vertical" fill :size="20">
      <a-alert>这里展示当前账号的项目单价及公告。下单金额以订单页面的价格核算为准。</a-alert>
      <SportsToolboxPanel
        v-for="item in whaleList"
        :key="item.code"
        :title="item.name"
        :enabled="isAvailable(item)"
        :announcement="item.announcement"
        :price-items="[{ label: '基准单价', price: item.basePrice || 0, unit: item.calcType === 'KM' ? '公里' : '次' }]"
        :meta-items="[
          { label: '项目代码', value: item.code },
          { label: '计费方式', value: item.calcType === 'KM' ? '按公里' : '按次' },
        ]"
        @add="select(item)"
      />
      <a-empty v-if="!whaleList.length" description="暂无平台配置" />
    </a-space>
  </a-drawer>
</template>

<script setup lang="ts">
import SportsToolboxPanel from '../../components/SportsToolboxPanel.vue'

interface WhaleListItem {
  id?: string
  code: string
  name: string
  basePrice?: string | number
  calcType?: 'TS' | 'KM'
  needPassword?: boolean
  announcement?: string
  color?: string
  enabled?: boolean
}

interface Props {
  visible: boolean
  whaleList?: WhaleListItem[]
  isMobileDrawer?: boolean
}

defineOptions({ name: 'ToolsDrawer' })

withDefaults(defineProps<Props>(), {
  whaleList: () => [],
  isMobileDrawer: false
})

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'add', platform: string): void
}>()

const isAvailable = (item: WhaleListItem) => item.enabled !== false && Number.isFinite(Number(item.basePrice)) && Number(item.basePrice) > 0

const select = (item: WhaleListItem) => {
  if (!isAvailable(item)) return
  emit('update:visible', false)
  emit('add', item.code)
}
</script>
