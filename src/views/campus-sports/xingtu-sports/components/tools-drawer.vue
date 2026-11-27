<template>
  <a-drawer v-model:visible="visible" title="星途运动工具箱" :width="isMobile ? '100%' : 520" :footer="false">
    <a-space direction="vertical" fill :size="20">
      <a-alert>这里展示当前账号的项目单价及公告。下单时以费用确认中的报价为准。</a-alert>
      <SportsToolboxPanel v-for="project in projects" :key="project.id" :title="project.name"
        :enabled="Number.isFinite(Number(project.price)) && Number(project.price) > 0"
        :announcement="project.announcement"
        :price-items="[{ label: '订单单价', price: project.price, unit: billingLabels[project.billing_method] }]"
        @add="select(project.id)" />
      <a-empty v-if="!projects.length" description="暂无项目" />
    </a-space>
  </a-drawer>
</template>

<script setup lang="ts">
import type { Project } from '@/apis/campus-sports/xingtu'
import { ref } from 'vue'
import { useDevice } from '@/hooks'
import SportsToolboxPanel from '@/views/campus-sports/components/SportsToolboxPanel.vue'
import { billingLabels } from '@/views/campus-sports/xingtu-sports/options'

defineProps<{ projects: Project[] }>()
const emit = defineEmits<{ (e: 'add', projectId: string): void }>()
const { isMobile } = useDevice()
const visible = ref(false)
const open = () => {
  visible.value = true
}
const select = (projectId: string) => {
  visible.value = false
  emit('add', projectId)
}
defineExpose({ open })
</script>
