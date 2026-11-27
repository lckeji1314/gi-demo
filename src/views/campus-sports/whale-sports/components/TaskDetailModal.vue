<template>
  <a-modal
    :visible="visible"
    title="任务详情"
    :width="isMobileModal ? '100%' : '850px'"
    :style="isMobileModal ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobileModal ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :footer="false"
    @update:visible="(val) => emit('update:visible', val)"
  >
    <div class="task-filter">
      <a-space wrap>
        <a-range-picker
          v-model="dateRange"
          format="YYYY-MM-DD"
          value-format="YYYY-MM-DD"
          style="width: 260px;"
        />
        <a-button type="primary" size="small" @click="handleFilter">筛选</a-button>
        <a-button size="small" @click="handleResetFilter">重置</a-button>
      </a-space>
    </div>

    <a-table
      :data="localTaskData"
      :loading="localLoading"
      :pagination="{ ...paginationConfig, total: localTotal, current: currentPage }"
      size="small"
      :bordered="{ cell: true }"
      @page-change="handlePageChange"
    >
      <template #columns>
        <a-table-column title="任务ID" data-index="run_task_id" :width="80" align="center" />
        <a-table-column title="起始时间" :width="230" align="center">
          <template #cell="{ record }">
            <div v-if="!record.edit">{{ record.start_time }}</div>
            <div v-else style="display: flex; gap: 8px; align-items: center; justify-content: center;">
              <a-date-picker v-model="record.start_time" show-time format="YYYY-MM-DD HH:mm:ss" size="mini" />
              <a-button v-throttle-click type="text" size="mini" status="success" @click="saveTaskEdit(record)">
                <template #icon><IconCheck /></template>
              </a-button>
              <a-button type="text" size="mini" status="danger" @click="record.edit = false">
                <template #icon><IconClose /></template>
              </a-button>
            </div>
          </template>
        </a-table-column>
        <a-table-column title="结束时间" data-index="end_time" :width="160" align="center" />
        <a-table-column title="公里数" data-index="min_dis" :width="70" align="center" />
        <a-table-column title="状态" :width="90" align="center">
          <template #cell="{ record }">
            <div v-if="record.edit" style="display: flex; gap: 6px; justify-content: center;">
              <a-select v-model="record.status" size="mini" style="width: 100px;">
                <a-option v-for="item in taskStatusOptions" :key="item.value" :value="item.value" :label="item.label" />
              </a-select>
            </div>
            <template v-else>
              <a-tag v-if="isUnstartTask(record)" color="blue">未开始</a-tag>
              <a-tag v-else-if="isSuccessTask(record)" color="green">已完成</a-tag>
              <a-tag v-else-if="isRefundTask(record)" color="gray">已退款</a-tag>
              <a-tag v-else-if="isFailTask(record)" color="red">{{ record.status_display || '失败' }}</a-tag>
              <a-tag v-else color="orange">{{ record.status_display }}</a-tag>
            </template>
          </template>
        </a-table-column>
        <a-table-column title="上传时间" data-index="upload_at" :width="160" align="center" />
        <a-table-column title="信息" :width="100" data-index="info" :ellipsis="true">
          <template #cell="{ record }">
             <a-tooltip :content="record.info"><span>{{ record.info }}</span></a-tooltip>
          </template>
        </a-table-column>
        <a-table-column title="操作" :width="180" align="center" fixed="right">
          <template #cell="{ record }">
            <a-space v-if="canOperateTask(record)">
              <a-button v-throttle-click type="primary" size="mini" :disabled="record.edit" @click="startTaskEdit(record)">
                {{ isFailTask(record) ? '修改并激活' : '修改' }}
              </a-button>
              <a-button v-throttle-click type="outline" status="warning" size="mini" @click="delaySingleTask(record)">延期</a-button>
            </a-space>
          </template>
        </a-table-column>
      </template>
    </a-table>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { IconCheck, IconClose } from '@arco-design/web-vue/es/icon'
import { computed, ref, watch } from 'vue'
import http from '@/utils/http'

interface Props {
  visible: boolean
  taskData: any[]
  loading: boolean
  isMobileModal: boolean
  platform: string
  aggOrderId: string
  bdlpOrderId: string
  total: number
}

defineOptions({ name: 'TaskDetailModal' })

const props = withDefaults(defineProps<Props>(), {
  taskData: () => [],
  loading: false,
  isMobileModal: false,
  total: 0,
  aggOrderId: '',
  bdlpOrderId: ''
})

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'update:taskData', val: any[]): void
  (e: 'reload'): void
  (e: 'update:total', val: number): void
}>()

const localTaskData = ref<any[]>([...props.taskData])
const localLoading = ref(false)
const localTotal = ref(props.total)
const currentPage = ref(1)
const pageSize = ref(20)
const dateRange = ref<string[]>([])

const taskStatusOptions = [
  { value: 'UNSTART', label: '未开始' },
  { value: 'PREPARE', label: '准备中' },
  { value: 'SUCCESS', label: '成功' },
  { value: 'FAIL', label: '失败' },
  { value: 'REFUND', label: '退款' }
]

watch(() => props.taskData, (val) => {
  localTaskData.value = [...val]
}, { immediate: true, deep: true })

watch(() => props.total, (val) => {
  localTotal.value = val
}, { immediate: true })

watch(() => props.visible, (val) => {
  if (val) {
    currentPage.value = 1
    dateRange.value = []
  }
})

// 注意：首次加载数据由父组件 handleOpenTaskDetail 发起，这里只处理换页

const paginationConfig = computed(() => ({
  current: currentPage.value,
  pageSize: pageSize.value,
  showTotal: true,
  showPageSize: false,
  pageSizeOptions: [20] as number[]
}))

const fetchTaskDetail = async () => {
  if (!props.aggOrderId) return
  localLoading.value = true
  try {
    const params = new URLSearchParams({
      page_size: String(pageSize.value),
      page_num: String(currentPage.value),
      page: String(currentPage.value),
      agg_order_id: props.aggOrderId
    })
    if (['sdxy', 'ydsjxy'].includes(props.platform)) {
      params.set('bdlp_order_id', props.bdlpOrderId)
    }
    if (dateRange.value?.length === 2) {
      params.set('start_time', dateRange.value.join(','))
    }
    const res: any = await http.get(`/whale/${props.platform}/task_detail?${params.toString()}`)
    const list = res.data?.list || []
    localTaskData.value = list.map((item: any) => ({ ...item, edit: false }))
    emit('update:taskData', localTaskData.value)
    const totalVal = res.data?.total || res.data?.count || list.length
    localTotal.value = totalVal
    emit('update:total', totalVal)
  } catch {
  } finally {
    localLoading.value = false
  }
}

const handlePageChange = (page: number) => {
  currentPage.value = page
  fetchTaskDetail()
}

const handleFilter = () => {
  currentPage.value = 1
  fetchTaskDetail()
}

const handleResetFilter = () => {
  dateRange.value = []
  currentPage.value = 1
  fetchTaskDetail()
}

const taskStatusValue = (record: any) => String(record.status || record.status_display || '').toUpperCase()
const isUnstartTask = (record: any) => ['UNSTART', 'NOTSTART', 'WAIT', '未开始'].includes(taskStatusValue(record)) || record.status_display === '未开始'
const isSuccessTask = (record: any) => ['SUCCESS', 'OK', '成功', '已完成'].includes(taskStatusValue(record)) || record.status_display === '成功'
const isRefundTask = (record: any) => ['REFUND', '退款', '已退款'].includes(taskStatusValue(record)) || record.status_display === '退款'
const isFailTask = (record: any) => ['FAIL', '失败'].includes(taskStatusValue(record)) || record.status_display === '失败'
const canOperateTask = (record: any) => isUnstartTask(record) || isFailTask(record)

const startTaskEdit = (record: any) => {
  record.edit = true
  if (!record.status) {
    record.status = isFailTask(record) ? 'UNSTART' : (record.status || 'UNSTART')
  }
}

// 任务修改
const saveTaskEdit = async (record: any) => {
  try {
    const res: any = await http.post(`/whale/${props.platform}/edit_task`, {
      agg_order_id: props.aggOrderId,
      run_task_id: record.run_task_id,
      start_time: record.start_time,
      status: record.status
    })
    Message.success(res.message || '修改成功')
    record.edit = false
    fetchTaskDetail()
  } catch { /* 响应拦截器已统一处理错误消息 */ }
}

// 任务延期
const delaySingleTask = async (record: any) => {
  try {
    const res: any = await http.post(`/whale/${props.platform}/delay_task`, {
      agg_order_id: props.aggOrderId,
      bdlp_order_id: props.bdlpOrderId,
      run_task_id: record.run_task_id
    })
    Message.success(res.message || '延期成功')
    fetchTaskDetail()
    emit('reload')
  } catch { /* 响应拦截器已统一处理错误消息 */ }
}
</script>

<style scoped>
.task-filter {
  margin-bottom: 12px;
}
</style>
