<template>
  <a-modal
    :visible="visible"
    title="补报告进度"
    :width="isMobile ? '100%' : '600px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :footer="false"
    @update:visible="emit('update:visible', $event)"
  >
    <a-list :data="taskList" size="small">
      <template #item="{ item }">
        <a-list-item>
          <a-descriptions :column="isMobile ? 1 : 2" size="small" bordered>
            <a-descriptions-item label="类型">{{ item.taskData?.levelName || '未知' }}</a-descriptions-item>
            <a-descriptions-item label="状态">{{ ['', '待执行', '执行中', '已关闭'][item.code] }}</a-descriptions-item>
            <a-descriptions-item label="日期范围">{{ item.taskData?.startTime }} 至 {{ item.taskData?.endTime }}</a-descriptions-item>
            <a-descriptions-item label="运行日志" :span="isMobile ? 1 : 2">
              <span style="color: var(--color-text-3);">{{ item.taskMsg || '-' }}</span>
            </a-descriptions-item>
          </a-descriptions>
        </a-list-item>
      </template>
      <template #empty><a-empty description="暂无补报告记录" /></template>
    </a-list>
  </a-modal>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

interface OrderItem {
  id: number
}

const props = defineProps<{
  visible: boolean
  record: OrderItem | null
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
}>()

const { isMobile } = useDevice()

const taskList = ref<any[]>([])

watch(() => props.visible, (val) => {
  if (val && props.record) {
    loadTasks(props.record)
  } else if (!val) {
    taskList.value = []
  }
})

async function loadTasks(record: OrderItem) {
  try {
    const res: any = await http.get('/cop_order/getAsyncTask', { id: record.id })
    taskList.value = res.data?.filter((item: any) => item.taskName !== '').map((item: any) => {
      let parsedTaskData = item.taskData
      if (typeof item.taskData === 'string') {
        try {
          parsedTaskData = JSON.parse(item.taskData)
        } catch { /* ignore */ }
      }
      return { ...item, taskData: parsedTaskData }
    }) || []
  } catch { /* empty */ }
}
</script>
