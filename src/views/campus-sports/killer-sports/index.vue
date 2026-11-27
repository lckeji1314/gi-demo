<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <template #actions>
        <a-button v-throttle-click type="primary" @click="openAddDialog">
          <template #icon><IconPlus /></template>添加订单
        </a-button>
        <a-button v-throttle-click type="outline" status="success" @click="toolsDrawerVisible = true">
          <template #icon><IconTool /></template>工具箱
        </a-button>
        <a-button :loading="statusLoading" :disabled="loading || !tableData.length" @click="refreshStatuses(true)">刷新本页状态与进度</a-button>
      </template>

      <a-select v-model="filterStatus" placeholder="订单状态" allow-clear class="gi-filter-item">
        <a-option v-for="item in statusOptions" :key="item.value" :value="item.value">
          {{ item.label }}
        </a-option>
      </a-select>

      <a-input-group class="gi-filter-item">
        <a-select v-model="searchType" placeholder="选择类型" style="width: 100px;">
          <a-option value="1" label="订单ID" />
          <a-option value="2" label="账号" />
          <a-option value="3" label="密码" />
          <a-option v-if="isAdmin" value="4" label="UID" />
        </a-select>
        <a-input v-model="searchValue" placeholder="输入搜索内容" allow-clear @press-enter="search" />
      </a-input-group>

      <template #operations>
        <a-button v-throttle-click type="primary" @click="search">搜索</a-button>
        <a-button v-throttle-click @click="resetSearch">重置</a-button>
      </template>
    </GiFilterBar>

    <!-- 订单表格 -->
    <GiTable
      class="gi_table"
      row-key="id"
      :data="tableData"
      :loading="loading"
      :pagination="pagination"
      :scroll="tableScroll"
      :virtual-list-props="virtualProps"
      @page-change="handlePageChange"
      @refresh="search"
    >
      <template #columns>
        <a-table-column title="ID" data-index="id" :width="80" align="center" />
        <a-table-column v-if="isAdmin" title="UID" data-index="uid" :width="60" align="center" />
        <a-table-column title="账号信息" :width="130">
          <template #cell="{ record }">
            <div style="font-weight: 500;">{{ record.user }}</div>
          </template>
        </a-table-column>
        <a-table-column title="学校" data-index="school" :width="120" :ellipsis="true" :tooltip="true" />
        <a-table-column title="跑步类型" :width="140" align="center">
          <template #cell="{ record }">
            <a-tag :color="RUN_TYPE_MAP[record.run_type]?.color">
              {{ RUN_TYPE_MAP[record.run_type]?.label }}
            </a-tag>
          </template>
        </a-table-column>
        <a-table-column title="跑步状态" :width="90" align="center">
          <template #cell="{ record }">
            <a-tag :color="record.is_run === 1 ? 'green' : 'red'">
              {{ record.is_run === 1 ? '开启' : '关闭' }}
            </a-tag>
          </template>
        </a-table-column>
        <a-table-column title="公里数" :width="90" align="center">
          <template #cell="{ record }">
            <span>{{ record.distance }} KM</span>
          </template>
        </a-table-column>
        <a-table-column title="时间范围" :width="100" align="center">
          <template #cell="{ record }">
            {{ record.start_hour }}:{{ record.start_minute?.padStart(2, '0') }} -
            {{ record.end_hour }}:{{ record.end_minute?.padStart(2, '0') }}
          </template>
        </a-table-column>
        <a-table-column title="跑步周期" :width="140" align="center">
          <template #cell="{ record }">
            <span v-if="record.run_week?.includes(1)">周一</span>
            <span v-if="record.run_week?.includes(2)">周二</span>
            <span v-if="record.run_week?.includes(3)">周三</span>
            <span v-if="record.run_week?.includes(4)">周四</span>
            <span v-if="record.run_week?.includes(5)">周五</span>
            <span v-if="record.run_week?.includes(6)">周六</span>
            <span v-if="record.run_week?.includes(7)">周日</span>
          </template>
        </a-table-column>
        <a-table-column title="订单状态" :width="100" align="center">
          <template #cell="{ record }">
            <a-tooltip :content="record.status_text || ORDER_STATUS_MAP[record.status]?.label || '--'" :trigger="['hover', 'focus', 'click']" position="top" :content-style="{ overflowWrap: 'anywhere' }">
              <a-tag
                :color="ORDER_STATUS_MAP[record.status]?.color"
                class="killer-status-tag"
                tabindex="0"
                :aria-label="record.status_text || ORDER_STATUS_MAP[record.status]?.label || '--'"
                nowrap
              >
                {{ record.status_text || ORDER_STATUS_MAP[record.status]?.label || '--' }}
              </a-tag>
            </a-tooltip>
          </template>
        </a-table-column>
        <a-table-column title="状态说明" :width="240" :ellipsis="true" :tooltip="true">
          <template #cell="{ record }">{{ record.status_content || record.remarks || '--' }}</template>
        </a-table-column>
        <a-table-column title="预扣/实际" :width="110" align="center">
          <template #cell="{ record }">
            <div>{{ record.fees }}</div>
            <div>{{ record.real_fees || '--' }}</div>
          </template>
        </a-table-column>
        <a-table-column title="下单时间" :width="170" align="center">
          <template #cell="{ record }">
            <span>{{ formatDate(record.addtime) }}</span>
          </template>
        </a-table-column>
        <a-table-column title="操作" :width="120" align="center" fixed="right">
          <template #cell="{ record }">
            <a-dropdown trigger="click" @select="(val) => handleMenu(val as string, record)">
              <a-button type="primary" size="small">
                操作<IconDown style="margin-left: 4px;" />
              </a-button>
              <template #content>
                <a-doption value="detail">订单详情</a-doption>
                <a-doption value="sync">{{ record.status === 2 ? '同步跑步进度' : '刷新订单状态' }}</a-doption>
                <a-doption v-if="canManage(record)" value="edit">修改订单</a-doption>
                <a-doption
                  v-if="canManage(record)"
                  value="refund"
                  style="color: rgb(var(--danger-6))"
                >
                  申请退款
                </a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
    </GiTable>

    <!-- 工具箱抽屉 -->
    <YdsjToolsDrawer
      v-model:visible="toolsDrawerVisible"
      :announcement="toolsConfig.announcement"
      :base-price="toolsConfig.basePrice"
      :is-mobile-drawer="isMobile"
      @add="openAddDialog"
    />

    <!-- 添加订单弹窗 -->
    <YdsjAddOrderModal
      ref="YdsjAddOrderModalRef"
      :school-list="schoolList"
      :is-mobile-modal="isMobile"
      @success="handleAddSuccess"
    />

    <!-- 编辑订单弹窗 -->
    <YdsjEditOrderModal
      ref="YdsjEditOrderModalRef"
      :is-mobile-modal="isMobile"
      @success="handleEditSuccess"
    />
    <YdsjOrderDetailModal
      v-model:visible="detailDialogVisible"
      :order-data="currentDetailOrder"
      :is-mobile-modal="isMobile"
      @loaded="applyOrderView"
    />
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { OrderStatus, SchoolConfig, YdsjOrderDetail, YdsjOrderItem, YdsjOrderListParams } from '@/apis/campus-sports/ydsj'
import { Message, Modal } from '@arco-design/web-vue'
import { IconDown, IconPlus, IconTool } from '@arco-design/web-vue/es/icon'
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  getYdsjConfig,

  getYdsjOrderList,
  getYdsjOrderStatuses,
  ORDER_STATUS_MAP,
  refundYdsjOrder,
  RUN_TYPE_MAP,
  syncYdsjOrder

} from '@/apis/campus-sports/ydsj'
import { useDevice, useTable, useTableVirtual } from '@/hooks'
import { hasPerm } from '@/utils/has'

defineOptions({ name: 'CampusSportsKillerSports' })

// 子组件按需加载
const YdsjToolsDrawer = defineAsyncComponent(() => import('./components/YdsjToolsDrawer.vue'))
const YdsjAddOrderModal = defineAsyncComponent(() => import('./components/YdsjAddOrderModal.vue'))
const YdsjEditOrderModal = defineAsyncComponent(() => import('./components/YdsjEditOrderModal.vue'))
const YdsjOrderDetailModal = defineAsyncComponent(() => import('./components/YdsjOrderDetailModal.vue'))

// 响应式与权限
const isAdmin = ref(false)
const { isMobile } = useDevice()
const { tableScroll, virtualProps } = useTableVirtual(1400)

// 配置数据
const schoolList = ref<SchoolConfig[]>([])
const toolsConfig = reactive({ announcement: '', basePrice: 0 })

// 搜索相关
const searchType = ref('1')
const searchValue = ref('')
const filterStatus = ref<OrderStatus>()

const statusOptions = computed(() =>
  Object.entries(ORDER_STATUS_MAP).map(([value, item]) => ({
    label: item.label,
    value: Number(value)
  }))
)

const queryParams = computed(() => {
  const params: YdsjOrderListParams = {}
  if (searchValue.value) {
    params.type = searchType.value
    params.keywords = searchValue.value
  }
  if (filterStatus.value !== undefined) {
    params.status = filterStatus.value
  }
  return params
})

const { loading, tableData, pagination, search } = useTable(
  (p) => getYdsjOrderList({ ...queryParams.value, ...p }),
  { immediate: true, rowKey: 'id' }
)

const statusLoading = ref(false)
let statusController: AbortController | undefined
let statusGeneration = 0
function applyOrderView(view: YdsjOrderDetail) {
  const row = tableData.value.find((item) => item.id === view.id)
  if (!row) return
  Object.assign(row, {
    status: view.status,
    status_text: view.status_text,
    status_content: view.status_content,
    upstream_order_status: view.upstream_order_status,
    status_updated_at: view.status_updated_at,
    is_run: view.is_run,
    remote_status: view.remote_status,
    run_week: view.run_week,
    progress_updated_at: view.progress_updated_at
  })
}
async function refreshStatuses(includeProgress = false) {
  statusController?.abort()
  const generation = ++statusGeneration
  const rows = tableData.value
  if (!rows.length || loading.value) {
    statusLoading.value = false
    return
  }
  statusController = new AbortController()
  statusLoading.value = true
  try {
    for (let offset = 0; offset < rows.length; offset += 100) {
      const response = await getYdsjOrderStatuses(rows.slice(offset, offset + 100).map((row) => row.id), includeProgress, statusController.signal)
      if (generation !== statusGeneration || rows !== tableData.value) return
      for (const view of response.data) {
        applyOrderView(view)
      }
    }
  } catch {
    if (generation === statusGeneration) Message.warning('实时状态暂未获取成功，当前保留本地或缓存记录。')
  } finally {
    if (generation === statusGeneration) statusLoading.value = false
  }
}
watch([tableData, loading], () => refreshStatuses())
onBeforeUnmount(() => {
  ++statusGeneration
  statusController?.abort()
})

const resetSearch = () => {
  filterStatus.value = undefined
  searchType.value = '1'
  searchValue.value = ''
  search()
}

const handlePageChange = () => {
  search()
}

// 弹窗状态
const YdsjAddOrderModalRef = ref<InstanceType<typeof YdsjAddOrderModal> | null>(null)
const YdsjEditOrderModalRef = ref<InstanceType<typeof YdsjEditOrderModal> | null>(null)
const toolsDrawerVisible = ref(false)
const detailDialogVisible = ref(false)
const currentDetailOrder = ref<YdsjOrderItem | null>(null)

// 打开添加弹窗
const openAddDialog = () => {
  YdsjAddOrderModalRef.value?.add()
}

// 添加成功
const handleAddSuccess = () => {
  search()
}

// 编辑成功
const handleEditSuccess = () => {
  search()
}

// 工具函数
const formatDate = (dateStr: string) => {
  if (!dateStr) return '-'
  try {
    const d = new Date(dateStr)
    return Number.isNaN(d.getTime()) ? dateStr : d.toLocaleString('zh-CN', { hour12: false }).replace(/\//g, '-')
  } catch {
    return dateStr
  }
}

// 操作菜单
const canManage = (record: YdsjOrderItem) => record.status === 2 && record.can_manage !== false

const handleMenu = (type: string, record: YdsjOrderItem) => {
  if (type === 'detail') {
    currentDetailOrder.value = record
    detailDialogVisible.value = true
    return
  }
  if (type === 'sync') {
    handleSync(record)
    return
  }
  if (!canManage(record)) {
    Message.warning('当前订单状态不可操作，请刷新后重试')
    return
  }
  if (type === 'edit') {
    YdsjEditOrderModalRef.value?.edit(record)
  } else if (type === 'refund') {
    handleRefund(record)
  }
}

// 同步订单
async function handleSync(record: YdsjOrderItem) {
  try {
    const res = await syncYdsjOrder(record.id)
    applyOrderView(res.data)
    Message.success(res.data?.msg || res.message || '同步请求已提交，回执确认后更新')
    search()
  } catch {
    // 统一处理
  }
}

// 申请退款
function handleRefund(record: YdsjOrderItem) {
  Modal.confirm({
    title: '确认退款',
    content: `将申请退回账号 ${record.user} 的全部${RUN_TYPE_MAP[record.run_type].label}关联订单，金额以上游结算为准。确认申请退款？`,
    onOk: async () => {
      ++statusGeneration
      statusController?.abort()
      try {
        const res = await refundYdsjOrder(record.id)
        Message.success(res.data?.msg || res.message || '整组退款申请已提交，请关注订单状态')
        search()
      } catch {
        // 统一处理
      }
    }
  })
}

// 加载配置
const loadConfig = async () => {
  try {
    // 加载学校和价格配置
    const { data } = await getYdsjConfig()
    schoolList.value = data.ydsj || []
    toolsConfig.announcement = data.announcement || ''
    toolsConfig.basePrice = Number(data.base_price) || 0
  } catch {
    // ignore
  }
}

onMounted(() => {
  isAdmin.value = hasPerm('sports:ydsj:admin')
  loadConfig()
})
</script>

<style scoped lang="scss">
.killer-status-tag {
  display: inline-flex;
  min-width: 0;
  max-width: 100%;
}

:deep(.killer-status-tag .arco-tag-text) {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
