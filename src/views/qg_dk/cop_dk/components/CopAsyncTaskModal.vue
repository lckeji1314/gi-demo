<template>
  <a-modal
    :open="modelValue"
    title="补报告进度"
    :width="isMobile ? '100%' : '600px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :footer="false"
    @update:open="$emit('update:modelValue', $event)"
  >
    <a-list :data="asyncTaskList" size="small">
      <template #item="{ item }">
        <a-list-item>
          <a-descriptions :column="isMobile ? 1 : 2" size="small" bordered>
            <a-descriptions-item label="类型">
              {{ item.taskData?.levelName || '未知' }}
            </a-descriptions-item>
            <a-descriptions-item label="状态">
              {{ ['', '待执行', '执行中', '已关闭'][item.code] }}
            </a-descriptions-item>
            <a-descriptions-item label="日期范围">
              {{ item.taskData?.startTime }} 至 {{ item.taskData?.endTime }}
            </a-descriptions-item>
            <a-descriptions-item label="运行日志" :span="isMobile ? 1 : 2">
              <span style="color: var(--color-text-3);">{{ item.taskMsg || '-' }}</span>
            </a-descriptions-item>
          </a-descriptions>
        </a-list-item>
      </template>
      <template #empty>
        <a-empty description="暂无补报告记录" />
      </template>
    </a-list>
  </a-modal>
</template>

<script setup lang="ts">
import { useDevice } from '@/hooks'

defineOptions({ name: 'CopAsyncTaskModal' })

const _props = withDefaults(defineProps<Props>(), {
  asyncTaskList: () => []
})

const _emit = defineEmits<{
  'update:modelValue': [val: boolean]
}>()

interface Props {
  modelValue: boolean
  asyncTaskList: any[]
}

const { isMobile } = useDevice()
</script>
