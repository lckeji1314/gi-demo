<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <template #actions>
        <a-button v-throttle-click type="primary" @click="openAddDialog()">
          <template #icon><IconPlus /></template>添加订单
        </a-button>
        <a-button v-throttle-click type="outline" status="success" @click="toolsDrawerVisible = true">
          <template #icon><IconTool /></template>工具箱
        </a-button>
      </template>

      <a-select
        v-model="filterPlatform"
        v-memo="[filterPlatform, whaleListFilterOptions]"
        :options="whaleListFilterOptions"
        placeholder="筛选平台"
        allow-clear
        class="gi-filter-item"
      />

      <a-select
        v-model="filterStatus"
        v-memo="[filterStatus]"
        :options="statusOptions"
        placeholder="订单状态"
        allow-clear
        class="gi-filter-item"
      />

      <a-input-group class="gi-filter-item">
        <a-select
          v-model="searchType"
          v-memo="[searchType, isAdmin]"
          :options="searchTypeOptions"
          placeholder="选择类型"
          style="width: 100px;"
        />
        <a-input v-model="searchValue" placeholder="输入搜索内容" allow-clear @press-enter="search" />
      </a-input-group>

      <template #operations>
        <a-button v-throttle-click type="primary" @click="search">搜索</a-button>
        <a-button v-throttle-click @click="resetSearch">重置</a-button>
      </template>
    </GiFilterBar>

    <WhaleTable
      :table-data="tableData"
      :loading="loading"
      :pagination="pagination"
      :is-admin="isAdmin"
      :whale-list="whaleList"
      @refresh="search"
      @open-edit="handleOpenEdit"
      @open-task-detail="handleOpenTaskDetail"
      @open-feedback="handleOpenFeedback"
    />

    <!-- 平台工具箱抽屉 -->
    <ToolsDrawer
      v-model:visible="toolsDrawerVisible"
      :whale-list="whaleList"
      :is-mobile-drawer="isMobile"
      @add="openAddDialog"
    />

    <!-- 新增/编辑订单弹窗 -->
    <AddOrderModal
      ref="addOrderModalRef"
      :whale-list="whaleList"
      :choice-configs="choiceConfigs"
      :wait-for-choice-configs="waitForChoiceConfigs"
      :is-mobile-modal="isMobile"
      :is-admin="isAdmin"
      @success="handleAddSuccess"
    />

    <!-- 任务详情弹窗 -->
    <TaskDetailModal
      v-model:visible="taskDialogVisible"
      :task-data="taskData"
      :loading="taskLoading"
      :is-mobile-modal="isMobile"
      :platform="currentPlatform"
      :agg-order-id="currentAggOrderId"
      :bdlp-order-id="currentBdlpOrderId"
      :total="taskTotal"
      @reload="handleReloadTaskDetail"
      @update:task-data="(val) => taskData = val"
    />

    <!-- 工单反馈弹窗 -->
    <FeedbackModal
      v-model:visible="feedbackDialogVisible"
      :is-mobile-modal="isMobile"
      :order-id="feedbackForm.order_id"
      :type="feedbackForm.type"
      @success="search"
    />
  </GiPageLayout>
</template>

<script setup lang="ts">
import { IconPlus, IconTool } from '@arco-design/web-vue/es/icon'
import { computed, defineAsyncComponent, onMounted, reactive, ref } from 'vue'
import { useDevice, useTable } from '@/hooks'
import { hasPerm } from '@/utils/has'
import http from '@/utils/http'
import WhaleTable from './components/WhaleTable.vue'
import { getPlatformName, getWhaleOrderId } from './utils'

defineOptions({ name: 'CampusSportsWhaleSports' })
const ToolsDrawer = defineAsyncComponent(() => import('./components/ToolsDrawer.vue'))
const AddOrderModal = defineAsyncComponent(() => import('./components/AddOrderModal.vue'))
const TaskDetailModal = defineAsyncComponent(() => import('./components/TaskDetailModal.vue'))
const FeedbackModal = defineAsyncComponent(() => import('./components/FeedbackModal.vue'))

// ========================
// 响应式与权限
// ========================
const isAdmin = ref(false)
const { isMobile } = useDevice()

// ========================
// 配置加载
// ========================
const whaleList = ref<any[]>([])
const choiceConfigs = ref<Record<string, any>>({})
const toolsDrawerVisible = ref(false)

const loadConfig = async () => {
  try {
    const res: any = await http.get('/whale/config')
    if (res.success && Array.isArray(res.data)) {
      whaleList.value = res.data
    }
  } catch {
    // ignore
  }
}

const loadChoiceConfigs = async () => {
  try {
    const res: any = await http.get('/whale/choice/const')
    if (res.success && res.data && typeof res.data === 'object' && !Array.isArray(res.data)) {
      choiceConfigs.value = res.data
    }
  } catch {
    // 请求错误由统一拦截器提示
  }
}

let choiceConfigRequest: Promise<void> | undefined
const waitForChoiceConfigs = () => (choiceConfigRequest ??= loadChoiceConfigs())

onMounted(() => {
  isAdmin.value = hasPerm('sports:bdlp:admin')
  loadConfig()
  waitForChoiceConfigs()
})

// 平台过滤选项
const whaleListFilterOptions = computed(() =>
  whaleList.value.map((item: any) => ({ value: item.code, label: item.name }))
)

// ========================
// 搜索相关
// ========================
const searchType = ref('id')
const searchValue = ref('')
const filterPlatform = ref('')
const filterStatus = ref('')

const statusOptions = [
  { label: '正常', value: 'NORMAL' },
  { label: '部分失败', value: 'FAIL' },
  { label: '全部完成', value: 'END' },
  { label: '已退款', value: 'REFUND' },
  { label: '待处理', value: 'WAITADD' },
  { label: '下单中', value: 'ADDING' },
  { label: '待退款', value: 'WAITREFUND' },
  { label: '退款失败', value: 'REFUNDFAIL' }
]

const searchTypeOptions = computed(() => [
  { value: 'id', label: '订单ID' },
  { value: 'account', label: '账号' },
  { value: 'password', label: '密码' },
  { value: 'school', label: '学校' },
  ...(isAdmin.value ? [{ value: 'uid', label: 'UID' }] : [])
])

const queryParams = computed(() => {
  const params: Record<string, any> = {}
  if (searchValue.value) {
    const typeMap: Record<string, string> = {
      id: '1',
      account: '2',
      password: '3',
      school: '5',
      uid: '4'
    }
    params.keywords = searchValue.value
    params.type = typeMap[searchType.value] || ''
  }
  if (filterPlatform.value) {
    params.platform = filterPlatform.value
  }
  if (filterStatus.value) {
    params.status = filterStatus.value
  }
  return params
})

const { loading, tableData, pagination, search } = useTable(
  (p) => http.get('/whale/order/list', { ...queryParams.value, ...p }),
  { immediate: true, rowKey: 'id' }
)

const resetSearch = () => {
  filterPlatform.value = ''
  filterStatus.value = ''
  searchType.value = 'id'
  searchValue.value = ''
  search()
}

// ========================
// 弹窗状态
// ========================
const addOrderModalRef = ref<InstanceType<typeof AddOrderModal> | null>(null)

// ========================
// 任务详情
// ========================
const taskDialogVisible = ref(false)
const taskData = ref<any[]>([])
const taskLoading = ref(false)
const taskTotal = ref(0)
const currentPlatform = ref('bdlp')
const currentAggOrderId = ref('')
const currentBdlpOrderId = ref('')

// ========================
// 工单反馈
// ========================
const feedbackDialogVisible = ref(false)
const feedbackForm = reactive({ order_id: '', type: '', content: '' })

// ========================
// 弹窗操作
// ========================
const openAddDialog = (platform?: string) => {
  addOrderModalRef.value?.add(platform)
}

const handleOpenEdit = (record: any) => {
  addOrderModalRef.value?.edit(record)
}

const handleAddSuccess = () => {
  search()
}

const handleOpenTaskDetail = async (record: any) => {
  currentPlatform.value = record.platform
  currentAggOrderId.value = record.agg_order_id
  currentBdlpOrderId.value = getWhaleOrderId(record)
  taskDialogVisible.value = true
  taskLoading.value = true
  const params = new URLSearchParams({
    page_size: '20',
    page_num: '1',
    page: '1',
    agg_order_id: record.agg_order_id
  })
  if (['sdxy', 'ydsjxy'].includes(record.platform)) {
    params.set('bdlp_order_id', currentBdlpOrderId.value)
  }
  try {
    const res: any = await http.get(`/whale/${record.platform}/task_detail?${params.toString()}`)
    taskData.value = (res.data?.list || []).map((item: any) => ({ ...item, edit: false }))
    taskTotal.value = res.data?.total || res.data?.count || taskData.value.length
  } catch {
  } finally {
    taskLoading.value = false
  }
}

const handleReloadTaskDetail = () => {
  if (currentAggOrderId.value) {
    taskLoading.value = true
    const params = new URLSearchParams({
      page_size: '20',
      page_num: '1',
      page: '1',
      agg_order_id: currentAggOrderId.value
    })
    if (['sdxy', 'ydsjxy'].includes(currentPlatform.value)) {
      params.set('bdlp_order_id', currentBdlpOrderId.value)
    }
    http.get(`/whale/${currentPlatform.value}/task_detail?${params.toString()}`).then((res: any) => {
      taskData.value = (res.data?.list || []).map((item: any) => ({ ...item, edit: false }))
      taskTotal.value = res.data?.total || res.data?.count || taskData.value.length
    }).catch(() => {}).finally(() => { taskLoading.value = false })
  }
}

const handleOpenFeedback = (record: any) => {
  feedbackForm.order_id = record.agg_order_id || record.id
  feedbackForm.type = `${getPlatformName(record.platform, whaleList.value)}订单问题`
  feedbackDialogVisible.value = true
}
</script>

<style lang="scss" scoped>
// 窄屏下弹窗表单内的控件铺满，列表筛选区由 GiFilterBar 统一处理
@media screen and (width <= 768px) {
  :deep(.arco-form-item) {
    margin-bottom: 12px;
  }

  :deep(.arco-divider-horizontal) {
    margin: 16px 0;
  }

  :deep(.arco-select-view-tag) {
    padding: 2px 4px;
  }
}
</style>
