<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <template #actions>
        <a-button v-throttle-click type="primary" @click="OrderModalRef?.add()"><template #icon><IconPlus /></template>添加订单</a-button>
        <a-button v-throttle-click type="outline" status="success" @click="ToolsDrawerRef?.open()"><template #icon><IconTool /></template>工具箱</a-button>
        <a-button v-throttle-click @click="BatchOrderModalRef?.add()">批量下单</a-button>
      </template>
      <a-input v-model="form.keyword" class="gi-filter-item" placeholder="搜索订单编号、账号或学校" allow-clear @press-enter="search">
        <template #prefix><IconSearch /></template>
      </a-input>
      <a-input v-if="isAdmin" v-model="form.uid" class="gi-filter-item xingtu-uid-filter" placeholder="用户 UID" allow-clear @press-enter="search" />
      <a-select v-model="form.project_id" class="gi-filter-item" :options="projectOptions" placeholder="全部项目" allow-clear />
      <a-select v-model="form.status" class="gi-filter-item" :options="statusOptions" placeholder="全部状态" allow-clear />
      <template #operations>
        <a-button type="primary" @click="search">查询</a-button>
        <a-button @click="reset">重置</a-button>
      </template>
    </GiFilterBar>
    <GiTable row-key="id" :data="orders" :loading="loading" :pagination="pagination" :scroll="tableScroll"
      @page-change="changePage" @page-size-change="changePageSize" @refresh="loadOrders">
      <template #columns>
        <a-table-column v-if="isAdmin" title="UID" data-index="uid" :width="80" align="center" />
        <a-table-column title="账号 / 学校" :width="180">
          <template #cell="{ record }">
            <a-space direction="vertical" :size="2">
              <span>{{ record.account }}</span>
              <a-typography-text type="secondary">{{ record.school || '未设置学校' }}</a-typography-text>
            </a-space>
          </template>
        </a-table-column>
        <a-table-column title="项目 / 计划" :width="170">
          <template #cell="{ record }">
            <a-space direction="vertical" :size="2">
              <span>{{ record.project_name }}</span>
              <a-typography-text type="secondary">{{ record.plan_name || `按${billingLabels[record.billing_method]}计费` }}</a-typography-text>
            </a-space>
          </template>
        </a-table-column>
        <a-table-column title="状态" :width="120">
          <template #cell="{ record }">
            <a-tag v-if="record.state === 'pending'" color="orange">结果待核对</a-tag>
            <a-tag v-else-if="record.state === 'rejected'" color="red">下单未成功</a-tag>
            <a-tag v-else :color="statusMap[record.status]?.color">{{ statusMap[record.status]?.label || '待同步' }}</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="跑步进度" :width="150">
          <template #cell="{ record }">
            <a-progress :percent="Math.min(1, record.complete_count / Math.max(1, record.count))" :show-text="false" size="small" />
            <a-typography-text type="secondary">{{ record.complete_count }} / {{ record.count }} 次 · {{ record.distance }} km</a-typography-text>
          </template>
        </a-table-column>
        <a-table-column title="金额" :width="100">
          <template #cell="{ record }">¥ {{ record.amount }}</template>
        </a-table-column>
        <a-table-column title="下单时间" :width="180">
          <template #cell="{ record }">{{ formatTime(record.created_at) }}</template>
        </a-table-column>
        <a-table-column title="操作" :width="90" align="center" fixed="right">
          <template #cell="{ record }">
            <a-dropdown trigger="click" @select="(action) => handleAction(String(action), record)">
              <a-button type="primary" size="mini">操作 <IconDown /></a-button>
              <template #content>
                <a-doption value="detail">订单详情</a-doption>
                <a-doption v-if="isOwnOrder(record)" value="feedback" :disabled="record.state !== 'confirmed' && !record.ticket_count">工单反馈</a-doption>
                <a-doption v-if="canManageOrder(record)" value="sync">同步订单</a-doption>
                <a-doption v-if="canManageOrder(record)" value="edit" :disabled="record.state !== 'confirmed' || record.status === 8">编辑订单</a-doption>
                <a-doption v-if="canManageOrder(record)" value="delete" :disabled="record.state !== 'confirmed' || record.status === 8">删除订单</a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
      <template #empty><a-empty description="暂无订单" /></template>
    </GiTable>
    <OrderModal ref="OrderModalRef" :projects="projects" @success="search" />
    <BatchOrderModal ref="BatchOrderModalRef" :projects="projects" @success="search" />
    <OrderDetailModal ref="OrderDetailModalRef" :read-only="detailReadOnly" @updated="updateOrder" />
    <EditModal ref="EditModalRef" :projects="projects" @success="loadOrders" @updated="updateOrder" />
    <FeedbackModal ref="FeedbackModalRef" @success="loadOrders" />
    <ToolsDrawer ref="ToolsDrawerRef" :projects="projects" @add="OrderModalRef?.add($event)" />
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { Order, Project } from '@/apis/campus-sports/xingtu'
import { Message, Modal } from '@arco-design/web-vue'
import { IconDown, IconPlus, IconSearch, IconTool } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { deleteOrder, getOrders, getProjects, syncOrder } from '@/apis/campus-sports/xingtu'
import { useUserStore } from '@/stores'
import { hasRole } from '@/utils/has'
import BatchOrderModal from './components/batch-order-modal.vue'
import EditModal from './components/edit-modal.vue'
import FeedbackModal from './components/feedback-modal.vue'
import OrderDetailModal from './components/order-detail-modal.vue'
import OrderModal from './components/order-modal.vue'
import ToolsDrawer from './components/tools-drawer.vue'
import { billingLabels, formatTime, showReceiptMessage, statusMap, statusOptions } from './options'

defineOptions({ name: 'CampusSportsXingtuSports' })
const OrderModalRef = ref<InstanceType<typeof OrderModal>>()
const BatchOrderModalRef = ref<InstanceType<typeof BatchOrderModal>>()
const OrderDetailModalRef = ref<InstanceType<typeof OrderDetailModal>>()
const EditModalRef = ref<InstanceType<typeof EditModal>>()
const FeedbackModalRef = ref<InstanceType<typeof FeedbackModal>>()
const ToolsDrawerRef = ref<InstanceType<typeof ToolsDrawer>>()
const userStore = useUserStore()
const projects = ref<Project[]>([])
const orders = ref<Order[]>([])
const loading = ref(false)
const detailReadOnly = ref(false)
const isAdmin = computed(() => hasRole('role_admin'))
const form = reactive({ keyword: '', uid: '', project_id: undefined as string | undefined, status: undefined as number | undefined })
const pagination = reactive({ current: 1, pageSize: 20, total: 0, showTotal: true, showPageSize: true })
const projectOptions = computed(() => projects.value.map((p) => ({ label: p.name, value: p.id })))
const tableScroll = computed(() => ({ x: isAdmin.value ? 1070 : 990 }))
const isOwnOrder = (order: Order) => order.uid === userStore.uid
const canManageOrder = (order: Order) => isAdmin.value || isOwnOrder(order)
let requestVersion = 0
const loadOrders = async () => {
  const version = ++requestVersion
  loading.value = true
  try {
    const res = await getOrders({ ...form, uid: isAdmin.value ? form.uid.trim() || undefined : undefined, page: pagination.current, pageSize: pagination.pageSize })
    if (version !== requestVersion) return
    orders.value = res.data.records
    pagination.total = res.data.total
  } catch {
    return
  } finally {
    if (version === requestVersion) loading.value = false
  }
}
const search = () => {
  pagination.current = 1
  return loadOrders()
}
const reset = () => {
  Object.assign(form, { keyword: '', uid: '', project_id: undefined, status: undefined })
  return search()
}
const changePage = (page: number) => {
  pagination.current = page
  return loadOrders()
}
const changePageSize = (size: number) => {
  pagination.pageSize = size
  return search()
}
const loadProjects = async () => {
  projects.value = (await getProjects()).data
}
const updateOrder = (order: Order) => {
  const index = orders.value.findIndex((item) => item.id === order.id)
  if (index >= 0) orders.value.splice(index, 1, order)
}
const handleAction = async (action: string, order: Order) => {
  if (action === 'detail') {
    detailReadOnly.value = !canManageOrder(order)
    return OrderDetailModalRef.value?.open(order)
  }
  if (action === 'feedback') return isOwnOrder(order) ? FeedbackModalRef.value?.open(order) : undefined
  if (!canManageOrder(order)) return
  if (action === 'edit') return EditModalRef.value?.edit(order)
  if (action === 'sync') {
    await syncOrder(order.id)
    Message.success('订单已同步')
    return loadOrders()
  }
  if (action !== 'delete') return
  Modal.warning({
    title: '确认删除订单',
    content: order.billing_method === 3 ? '学期订单删除后不退款，是否继续？' : '删除后停止执行，退款以上游确认的结果为准。是否继续？',
    hideCancel: false,
    onBeforeOk: async () => {
      const res = await deleteOrder(order.id)
      showReceiptMessage({ ...res.data, message: res.data.message || '删除请求已处理' })
      await loadOrders()
      return true
    }
  })
}
onMounted(() => {
  void loadOrders()
  void loadProjects()
})
</script>

<style scoped>
.xingtu-uid-filter { width: 130px; }
</style>
