<template>
  <a-drawer v-model:visible="visible" title="橘子运动工具箱" :width="isMobile ? '100%' : 520" :footer="false">
    <a-space direction="vertical" fill :size="20">
      <a-alert>这里展示当前账号的项目单价及公告。下单时以费用确认中的报价为准。</a-alert>
      <SportsToolboxPanel v-for="project in projects" :key="project.id" :title="project.name" :enabled="project.enabled"
        :announcement="project.announcement" :price-items="[{ label: '订单单价', price: project.price, unit: billingUnit(project.id) }]" @add="select(project.id)" />
      <a-empty v-if="!projects.length" description="暂未获取到项目，请刷新页面重试" />
    </a-space>
  </a-drawer>
</template>

<script setup lang="ts">
import type { Project, Service } from '@/apis/campus-sports/juzi'
import { ref } from 'vue'
import { useDevice } from '@/hooks'
import SportsToolboxPanel from '@/views/campus-sports/components/SportsToolboxPanel.vue'
import { billingUnit } from '../options'

defineProps<{ projects: Project[] }>()
const emit = defineEmits<{ (e: 'add', service: Service): void }>()
const { isMobile } = useDevice()
const visible = ref(false)
const open = () => {
  visible.value = true
}
const select = (service: Service) => {
  visible.value = false
  emit('add', service)
}
defineExpose({ open })
</script>
