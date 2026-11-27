<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <template #actions>
        <a-button v-throttle-click type="primary" @click="LtAddOrderModalRef?.add()">
          <template #icon><IconPlus /></template>添加订单
        </a-button>
        <a-button v-throttle-click type="outline" status="success" @click="toolsDrawerVisible = true">
          <template #icon><IconTool /></template>工具箱
        </a-button>
      </template>

      <a-select v-model="filterProject" placeholder="项目" allow-clear class="gi-filter-item">
        <a-option v-for="item in lightningList" :key="item.id" :value="item.id">{{ item.name }}</a-option>
      </a-select>
      <a-select v-model="filterStatus" placeholder="订单状态" allow-clear class="gi-filter-item">
        <a-option v-for="item in statusOptions" :key="item.value" :value="item.value">{{ item.label }}</a-option>
      </a-select>
      <a-select v-model="searchType" placeholder="选择类型" class="gi-filter-item">
        <a-option value="id" label="订单ID" />
        <a-option value="account" label="账号" />
        <a-option value="password" label="密码" />
        <a-option value="school" label="学校" />
        <a-option v-if="isAdmin" value="uid" label="UID" />
      </a-select>
      <a-input-group class="gi-filter-item search-input-group">
        <a-input v-model="searchValue" placeholder="输入搜索内容" allow-clear @press-enter="search" />
      </a-input-group>

      <template #operations>
        <a-button v-throttle-click type="primary" @click="search">搜索</a-button>
        <a-button v-throttle-click @click="resetSearch">重置</a-button>
      </template>
    </GiFilterBar>

    <GiTable
      class="gi_table"
      row-key="id"
      :data="tableData"
      :loading="loading"
      :pagination="pagination"
      :scroll="tableScroll" :virtual-list-props="virtualProps"
      @refresh="search"
    >
      <template #columns>
        <a-table-column title="ID" data-index="id" :width="80" align="center" />
        <a-table-column v-if="isAdmin" title="UID" data-index="uid" :width="80" align="center" />
        <a-table-column title="项目" :width="110" align="center">
          <template #cell="{ record }">
            <a-tag color="arcoblue">{{ getProjectName(record.platform) }}</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="学校" data-index="school" :width="180" :ellipsis="true" :tooltip="true" />
        <a-table-column title="账号信息" :width="160" :ellipsis="true">
          <template #cell="{ record }">
            <div>{{ record.user }}</div>
            <div>{{ record.pass }}</div>
          </template>
        </a-table-column>
        <a-table-column title="跑步类型" :width="100" align="center">
          <template #cell="{ record }">
            <a-tag :color="getRunTypeColor(record)">
              {{ getRunTypeText(record) }}
            </a-tag>
          </template>
        </a-table-column>
        <a-table-column title="公里数" data-index="distance" :width="80" align="center" />
        <a-table-column title="次数" data-index="num" :width="80" align="center" />
        <a-table-column title="跑步计划" data-index="runRule" :width="140" :ellipsis="true" :tooltip="true" />
        <a-table-column title="订单状态" :width="90" align="center">
          <template #cell="{ record }">
            <a-tag :color="getStatusColor(record.status)">{{ getStatusText(record.status) }}</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="跑步状态" :width="90" align="center">
          <template #cell="{ record }">
            <a-switch
              v-model="record.pause"
              :checked-value="1"
              :unchecked-value="0"
              :disabled="!canChangePause(record)"
              @change="(val: any) => changePause(record, val)"
            />
          </template>
        </a-table-column>
        <a-table-column title="订单金额" :width="100" align="center">
          <template #cell="{ record }">
            <span style=" font-weight: 500;color: rgb(var(--danger-6));">￥{{ record.fees || 0 }}</span>
          </template>
        </a-table-column>
        <a-table-column title="下单时间" :width="170" align="center">
          <template #cell="{ record }">{{ formatDate(record.createTime) }}</template>
        </a-table-column>
        <a-table-column title="操作" :width="110" align="center" fixed="right">
          <template #cell="{ record }">
            <a-dropdown trigger="click" @select="(val) => handleMenu(val as string, record)">
              <a-button type="primary" size="small">
                操作<IconDown style="margin-left: 4px;" />
              </a-button>
              <template #content>
                <a-doption value="log">查看日志</a-doption>
                <a-doption v-if="canDelay(record)" value="delay">延期跑步</a-doption>
                <a-doption v-if="canFeedback(record)" value="feedback">工单反馈</a-doption>
                <a-doption v-if="canRefund(record)" value="refund" style="color: rgb(var(--danger-6))">退款订单</a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
    </GiTable>

    <LtAddOrderModal
      ref="LtAddOrderModalRef"
      :lightning-list="lightningList"
      @success="search"
    />

    <LtLogModal
      v-model:visible="logDialogVisible"
      :sdxy-order-id="currentSdxyOrderId"
      :agg-order-id="currentAggOrderId"
    />

    <LtFeedbackModal
      v-model:visible="feedbackDialogVisible"
      :order-id="currentFeedbackOrderId"
      @success="search"
    />

    <LtToolsDrawer
      v-model:visible="toolsDrawerVisible"
      :list="lightningList"
      @add="LtAddOrderModalRef?.add($event)"
    />
  </GiPageLayout>
</template>

<script setup lang="ts">
import { Message, Modal } from '@arco-design/web-vue'
import { IconDown, IconPlus, IconTool } from '@arco-design/web-vue/es/icon'
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import { useTable, useTableVirtual } from '@/hooks'
import { hasPerm } from '@/utils/has'
import http from '@/utils/http'

defineOptions({ name: 'CampusSportsLightningSports' })

// 子组件按需加载
const LtAddOrderModal = defineAsyncComponent(() => import('./components/LtAddOrderModal.vue'))
const LtLogModal = defineAsyncComponent(() => import('./components/LtLogModal.vue'))
const LtFeedbackModal = defineAsyncComponent(() => import('./components/LtFeedbackModal.vue'))
const LtToolsDrawer = defineAsyncComponent(() => import('./components/LtToolsDrawer.vue'))

const isAdmin = ref(false)
const { tableScroll, virtualProps } = useTableVirtual(1100)

// 配置
const lightningList = ref<any[]>([])

const loadConfig = async () => {
  try {
    const res = await http.get('/lightning_order/config')
    if ((res as any).success) {
      const data = (res as any).data || {}
      lightningList.value = data.lightningList || []
    }
  } catch {
    // ignore
  }
}

// 搜索
const searchType = ref('id')
const searchValue = ref('')
const filterStatus = ref('')
const filterProject = ref('')

const statusOptions = [
  { label: '进行中', value: '1' },
  { label: '已完成', value: '2' },
  { label: '异常', value: '3' },
  { label: '需短信', value: '4' },
  { label: '已退款', value: '5' }
]

const queryParams = computed(() => {
  const params: Record<string, any> = {}
  if (searchValue.value) params[searchType.value] = searchValue.value
  if (filterStatus.value) params.status = filterStatus.value
  if (filterProject.value) params.project = filterProject.value
  return params
})

const { loading, tableData, pagination, search } = useTable(
  (p) => http.get('/lightning_order/list', { ...queryParams.value, ...p }),
  { immediate: true, rowKey: 'id' }
)

const resetSearch = () => {
  filterProject.value = ''
  filterStatus.value = ''
  searchType.value = 'id'
  searchValue.value = ''
  search()
}

// 弹窗状态
const LtAddOrderModalRef = ref<InstanceType<typeof LtAddOrderModal> | null>(null)
const logDialogVisible = ref(false)
const feedbackDialogVisible = ref(false)
const toolsDrawerVisible = ref(false)
const currentSdxyOrderId = ref('')
const currentAggOrderId = ref('')
const currentFeedbackOrderId = ref<number | string>('')

// 工具函数
const getStatusColor = (s: string | number) => ({ 1: 'blue', 2: 'green', 3: 'red', 4: 'orange', 5: 'gray' }[String(s)] || 'gray')
const getStatusText = (s: string | number) => ({ 1: '进行中', 2: '已完成', 3: '异常', 4: '需短信', 5: '已退款' }[String(s)] || '未知')
const getProjectName = (project: string) => lightningList.value.find((item) => item.id === project)?.name || project || '-'
const getRunTypeValue = (record: any) => String(record.runType ?? record.run_type ?? '')
const getRunTypeText = (record: any) => {
  const runType = getRunTypeValue(record)
  const platform = String(record.platform || '')
  if (record.runTypeDisplay || record.run_type_display) return record.runTypeDisplay || record.run_type_display
  if (platform === 'shandian_xbd') {
    if (runType === '1') return '学分跑'
    if (runType === '4') return '休闲跑'
  }
  if (platform === 'shandian_ydsj') {
    if (runType === '1') return '计分跑'
    if (runType === '4') return '自由跑'
  }
  if (runType === 'SUN' || runType === '阳光跑') return '阳光跑'
  if (runType === 'FREE' || runType === '自由跑') return '自由跑'
  return runType || '-'
}
const getRunTypeColor = (record: any) => {
  const runType = getRunTypeValue(record)
  if (runType === 'SUN' || runType === '1') return 'blue'
  if (runType === '4') return String(record.platform || '') === 'shandian_xbd' ? 'orange' : 'green'
  return 'green'
}
const canDelay = (record: any) => ['3', '4'].includes(String(record.status))
const canFeedback = (record: any) => String(record.status) !== '5'
const canRefund = (record: any) => !['2', '5'].includes(String(record.status))
const canChangePause = (record: any) => !['shandian_ydsj', 'shandian_xbd'].includes(String(record.platform || ''))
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
const handleMenu = (type: string, record: any) => {
  if (type === 'log') {
    currentSdxyOrderId.value = record.sdxyOrderId
    currentAggOrderId.value = record.aggOrderId
    logDialogVisible.value = true
  } else if (type === 'delay') {
    Modal.confirm({
      title: '确认操作',
      content: '确认要对该订单进行延期吗？',
      onOk: async () => {
        try {
          const res: any = await http.post('/lightning_order/delay_task', { agg_order_id: record.aggOrderId })
          Message.success(res.message || '延期成功')
          search()
        } catch { /* 拦截器处理 */ }
      }
    })
  } else if (type === 'feedback') {
    if (String(record.status) === '5') {
      Message.warning('订单已退款，无法反馈')
      return
    }
    currentFeedbackOrderId.value = record.id
    feedbackDialogVisible.value = true
  } else if (type === 'refund') {
    Modal.confirm({
      title: '操作警告',
      content: '您确认要退款该订单吗？退款后状态不可逆！',
      onOk: async () => {
        try {
          const res: any = await http.post('/lightning_order/refund', { agg_order_id: record.aggOrderId })
          Message.success(res.message || '退款成功')
          search()
        } catch { /* 拦截器处理 */ }
      }
    })
  }
}

const changePause = async (record: any, val: any) => {
  try {
    const res: any = await http.post('/lightning_order/change_status', { agg_order_id: record.aggOrderId, status: String(val) })
    Message.success(res.message || '状态修改成功')
  } catch {
    record.pause = record.pause === '1' ? '0' : '1'
  }
}

onMounted(() => {
  isAdmin.value = hasPerm('sports:lightning:admin')
  loadConfig()
})
</script>

<style lang="scss" scoped>
.action-left .arco-btn { font-weight: 500;
  border-radius: 6px; transition: all 0.2s ease;
  &:hover { box-shadow: 0 2px 8px rgb(0 0 0 / 12%); transform: translateY(-1px); }
}
</style>

<style>
@media screen and (width <= 768px) {
  .arco-picker-dropdown { min-width: 280px !important; max-width: 92vw !important; }
  .arco-picker-panel-wrapper, .arco-picker-body, .arco-picker-panel { display: flex !important; flex-direction: column !important; }
  .arco-picker-date-panel, .arco-picker-time-panel, .arco-picker-date { width: 100% !important; min-width: unset !important; }
  .arco-picker-cell { padding: 3px 0 !important; }
  .arco-picker-date-value { width: 30px !important; height: 30px !important; font-size: 14px !important; line-height: 30px !important; }
  .arco-picker-week-list-item { width: 30px !important; font-size: 13px !important; }
  .arco-picker-time-panel { border-top: 1px solid var(--color-border) !important; border-left: none !important; }
  .arco-timepicker-panel { box-sizing: border-box !important; display: flex !important; width: 100% !important; min-width: unset !important; }
  .arco-timepicker-list { flex: 1 !important; width: 33.33% !important; padding: 0 !important; margin: 0 !important; }
  .arco-timepicker-panel-column { height: 140px !important; }
  .arco-timepicker-cell { justify-content: center !important; height: 30px !important; padding: 0 !important; font-size: 13px !important; line-height: 30px !important; text-align: center !important; }
}
</style>
