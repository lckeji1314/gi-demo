<template>
  <a-modal
    :visible="visible"
    title="任务日志详情"
    :width="isMobile ? '100%' : '850px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :footer="false"
    @update:visible="emit('update:visible', $event)"
  >
    <a-table
      :data="logList"
      :loading="logLoading"
      :pagination="logPagination"
      size="small"
      :bordered="{ cell: true }"
      :scroll="{ x: '100%', minWidth: 700 }"
      @page-change="loadLogData"
      @page-size-change="(size) => { logPagination.pageSize = size; loadLogData(1) }"
    >
      <template #columns>
        <a-table-column title="状态" :width="100" align="center">
          <template #cell="{ record }">
            <a-tag v-if="record.status_display === '成功'" color="green">已完成</a-tag>
            <a-tag v-else-if="record.status_display === '未开始'" color="blue">等待跑步</a-tag>
            <a-tag v-else-if="record.status_display === '失败'" color="red">失败</a-tag>
            <a-tag v-else-if="record.status_display === '退款'" color="gray">已退款</a-tag>
            <a-tag v-else color="orange">{{ record.status_display }}</a-tag>
          </template>
        </a-table-column>

        <a-table-column title="跑步时间" :width="isMobile ? 260 : 300" align="center">
          <template #cell="{ record }">
            <div v-if="editingTaskId === record.run_task_id" style="display: flex; flex-wrap: wrap; gap: 8px; align-items: center; justify-content: center;">
              <a-date-picker v-model="editingStartTime" show-time format="YYYY-MM-DD HH:mm:ss" style="width: 180px" />
              <a-space :size="2">
                <a-button v-throttle-click type="text" status="success" size="small" @click="handleSaveTaskTime">保存</a-button>
                <a-button type="text" status="normal" size="small" @click="cancelEdit">取消</a-button>
              </a-space>
            </div>
            <span v-else>{{ record.start_time }}</span>
          </template>
        </a-table-column>

        <a-table-column title="操作" :width="90" align="center">
          <template #cell="{ record }">
            <a-button
              v-if="record.status !== 'SUCCESS' && record.status !== 'REFUND'"
              type="text" size="small"
              @click="startEdit(record)"
            >
              <template #icon><IconEdit /></template>修改
            </a-button>
          </template>
        </a-table-column>
        <a-table-column title="返回信息" data-index="info" :ellipsis="true">
          <template #cell="{ record }">
            <a-tooltip :content="record.info"><span>{{ record.info }}</span></a-tooltip>
          </template>
        </a-table-column>
      </template>
    </a-table>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { IconEdit } from '@arco-design/web-vue/es/icon'
import { reactive, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

const props = defineProps<{
  visible: boolean
  sdxyOrderId: string
  aggOrderId: string
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
}>()

const { isMobile } = useDevice()

const logList = ref<any[]>([])
const logLoading = ref(false)
const logPagination = reactive({
  current: 1,
  pageSize: 10,
  total: 0,
  showPageSize: true,
  pageSizeOptions: [10, 20, 50, 100]
})

const editingTaskId = ref('')
const editingStartTime = ref('')
const editingOrderId = ref('')

watch(() => props.visible, (val) => {
  if (val && (props.sdxyOrderId || props.aggOrderId)) {
    loadLogData(1)
  } else if (!val) {
    logList.value = []
    editingTaskId.value = ''
  }
})

async function loadLogData(page = 1) {
  logLoading.value = true
  logPagination.current = page
  try {
    const res: any = await http.get('/lightning_order/log', {
      sdxy_order_id: props.sdxyOrderId,
      agg_order_id: props.aggOrderId,
      page_num: logPagination.current,
      page_size: logPagination.pageSize
    })
    logList.value = res.data?.list || []
    logPagination.total = res.data?.total || 0
  } catch { /* 拦截器处理 */ } finally {
    logLoading.value = false
  }
}

function startEdit(row: any) {
  editingOrderId.value = row.order_id || props.sdxyOrderId
  editingTaskId.value = row.run_task_id
  editingStartTime.value = row.start_time
}

function cancelEdit() {
  editingTaskId.value = ''
  editingStartTime.value = ''
}

async function handleSaveTaskTime() {
  try {
    const res: any = await http.post('/lightning_order/change_task_time', {
      sdxy_order_id: editingOrderId.value,
      run_task_id: editingTaskId.value,
      start_time: editingStartTime.value
    })
    Message.success(res.message || '修改成功')
    cancelEdit()
    loadLogData(logPagination.current)
  } catch { /* 拦截器处理 */ }
}
</script>
