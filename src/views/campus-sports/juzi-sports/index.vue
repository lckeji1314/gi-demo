<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <template #actions>
        <a-button v-throttle-click type="primary" :disabled="projectLoading || !projects.some((project) => project.enabled)" @click="OrderModalRef?.add(form.service)"><template #icon><IconPlus /></template>添加订单</a-button>
        <a-button v-throttle-click type="outline" status="success" @click="ToolsDrawerRef?.open()"><template #icon><IconTool /></template>工具箱</a-button>
      </template>
      <a-input v-model="form.keyword" class="gi-filter-item" placeholder="搜索订单编号、账号或学校" allow-clear @press-enter="search"><template #prefix><IconSearch /></template></a-input>
      <a-input v-if="isAdmin" v-model="form.uid" class="gi-filter-item uid-filter" placeholder="用户 UID" allow-clear @press-enter="search" />
      <a-select v-model="form.service" class="gi-filter-item" :options="projectOptions" placeholder="全部项目" allow-clear />
      <a-select v-model="form.status" class="gi-filter-item" :options="statusOptions" placeholder="全部状态" allow-clear />
      <template #operations><a-button type="primary" @click="search">查询</a-button><a-button @click="reset">重置</a-button><a-button :loading="refreshing" :disabled="loading" @click="refreshOrders">刷新列表</a-button></template>
    </GiFilterBar>
    <a-alert v-if="!projectLoading && !projectFailed && !projects.some((project) => project.enabled)" class="notice">橘子运动暂未开通，请联系管理员在「货源管理」中设置橘子货源，并在「运动配置」中启用项目、设置价格。</a-alert>
    <a-alert v-if="selectedAnnouncement" class="notice announcement">{{ selectedAnnouncement }}</a-alert>
    <GiTable row-key="id" :tools-in-filter-bar="false" :data="orders" :loading="loading || refreshing" :pagination="pagination" :scroll="{ x: isAdmin ? 1250 : 1170 }" @page-change="changePage" @page-size-change="changePageSize" @refresh="refreshOrders">
      <template #columns>
        <a-table-column v-if="isAdmin" title="UID" data-index="uid" :width="80" align="center" />
        <a-table-column title="账号" :width="180"><template #cell="{ record }"><a-space direction="vertical" :size="2"><span>{{ record.user }}</span><a-typography-text type="secondary">#{{ record.id }}</a-typography-text></a-space></template></a-table-column>
        <a-table-column title="项目 / 学校" :width="190"><template #cell="{ record }"><a-space direction="vertical" :size="2"><span>{{ record.service_name || serviceName(record.service) }}</span><a-typography-text type="secondary">{{ record.school || (record.service === 'ttts' ? '学校自动识别中' : '—') }}</a-typography-text></a-space></template></a-table-column>
        <a-table-column title="运动计划" :width="200"><template #cell="{ record }"><a-space direction="vertical" :size="2"><span>{{ record.service === 'ttts' ? modeName(record.workMode) : record.fence || '校园运动' }}<template v-if="Number(record.distance) > 0"> · {{ record.distance }} km</template></span><a-typography-text type="secondary">{{ record.startDate }} · {{ record.startTimeRange }}</a-typography-text><a-typography-text v-if="record.drillPlan?.length" type="secondary">{{ drillPlanText(record.drillPlan) }}</a-typography-text></a-space></template></a-table-column>
        <a-table-column title="进度" :width="130"><template #cell="{ record }"><a-progress :percent="Math.min(1, record.finished / Math.max(1, record.quantity))" :show-text="false" size="small" /><a-typography-text type="secondary">{{ record.finished }} / {{ record.quantity }} 次</a-typography-text></template></a-table-column>
        <a-table-column title="订单 / 执行状态" :width="160"><template #cell="{ record }"><a-space direction="vertical" :size="4"><a-tag v-if="record.state === 'pending' || record.pending_operation" color="orange">{{ pendingLabel(record) }}</a-tag><a-tag v-else-if="record.state === 'rejected'" color="red">下单未成功</a-tag><a-tag v-else :color="statusColors[record.status]">{{ record.status || '待同步' }}</a-tag><a-typography-text type="secondary">{{ record.today_status || '执行情况待更新' }}</a-typography-text></a-space></template></a-table-column>
        <a-table-column title="金额" :width="110"><template #cell="{ record }">¥ {{ record.amount }}</template></a-table-column>
        <a-table-column title="下单时间" :width="160"><template #cell="{ record }">{{ formatTime(record.created_at) }}</template></a-table-column>
        <a-table-column title="操作" :width="100" fixed="right" align="center">
          <template #cell="{ record }">
            <a-dropdown trigger="click" @select="(action) => handleAction(String(action), record)">
              <a-button size="mini" type="primary" :loading="busyIds.has(record.id)" :aria-label="`订单 ${record.id} 操作`">操作 <IconDown /></a-button>
              <template #content>
                <a-doption value="detail">订单详情 / 执行记录</a-doption>
                <a-doption value="sync" :disabled="record.state === 'rejected'">同步订单</a-doption>
                <a-doption v-if="record.can_manage && (record.state === 'pending' || record.pending_operation)" value="recover">恢复原请求</a-doption>
                <a-doption v-if="record.can_manage && record.service === 'ttts'" value="renew" :disabled="!canManage(record) || !record.can_renew">续费</a-doption>
                <a-doption v-if="record.can_manage" value="password" :disabled="!canManage(record) || (record.service === 'ttts' && !record.school)">更新密码</a-doption>
                <a-doption v-if="record.can_manage" value="unlogged" :disabled="!canChangeStatus(record)">设为未登录</a-doption>
                <a-doption v-if="record.can_manage" value="waiting" :disabled="!canChangeStatus(record)">设为待跑步</a-doption>
                <a-doption v-if="record.service === 'hqt' && record.school === '西南林业大学'" value="face" :disabled="record.state !== 'confirmed'">刷脸记录</a-doption>
                <a-doption v-if="record.can_manage" value="refund" :disabled="!canChangeStatus(record)">申请退款</a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
      <template #empty><a-empty description="暂无订单，可点击「添加订单」开始" /></template>
    </GiTable>
    <OrderModal ref="OrderModalRef" :projects="projects" @success="search" />
    <OrderDetailModal ref="DetailModalRef" @updated="updateOrder" />
    <OrderActionModal ref="ActionModalRef" @updated="updateOrder" @refresh="loadOrders" />
    <ToolsDrawer ref="ToolsDrawerRef" :projects="projects" @add="OrderModalRef?.add($event)" />
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { Order, Project, Service } from '@/apis/campus-sports/juzi'
import { Message, Modal } from '@arco-design/web-vue'
import { IconDown, IconPlus, IconSearch, IconTool } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { getOrders, getProjects, operationError, recoverOrder, refundOrder, syncOrder, updateStatus } from '@/apis/campus-sports/juzi'
import { hasRole } from '@/utils/has'
import OrderActionModal from './components/order-action-modal.vue'
import OrderDetailModal from './components/order-detail-modal.vue'
import OrderModal from './components/order-modal.vue'
import ToolsDrawer from './components/tools-drawer.vue'
import { canManage, drillPlanText, formatTime, modeName, serviceName, statusColors, statusOptions } from './options'

defineOptions({ name: 'CampusSportsJuziSports' })
const OrderModalRef = ref<InstanceType<typeof OrderModal>>()
const DetailModalRef = ref<InstanceType<typeof OrderDetailModal>>()
const ActionModalRef = ref<InstanceType<typeof OrderActionModal>>()
const ToolsDrawerRef = ref<InstanceType<typeof ToolsDrawer>>()
const isAdmin = computed(() => hasRole('role_admin'))
const projects = ref<Project[]>([])
const orders = ref<Order[]>([])
const loading = ref(false)
const refreshing = ref(false)
const loadFailed = ref(false)
const projectLoading = ref(true)
const projectFailed = ref(false)
const busyIds = reactive(new Set<number>())
const refundRequests = new Map<number, string>()
const form = reactive({ keyword: '', uid: '', service: undefined as Service | undefined, status: undefined as string | undefined })
const pagination = reactive({ current: 1, pageSize: 20, total: 0, showTotal: true, showPageSize: true })
const projectOptions = computed(() => projects.value.map((project) => ({ label: project.name, value: project.id })))
const selectedAnnouncement = computed(() => projects.value.find((project) => project.id === form.service)?.announcement)
let requestVersion = 0
const pendingLabel = (order: Order) => order.pending_operation?.kind === 'renew' ? '续费待核对' : order.pending_operation?.kind === 'refund' ? '退款待核对' : '结果待核对'
const canChangeStatus = (order: Order) => canManage(order) && order.finished < order.quantity && order.today_status !== '跑步中'
const loadOrders = async () => {
  const version = ++requestVersion
  loading.value = true
  loadFailed.value = false
  try {
    const response = await getOrders({ ...form, uid: isAdmin.value ? form.uid.trim() || undefined : undefined, page: pagination.current, pageSize: pagination.pageSize })
    if (version !== requestVersion) return
    orders.value = response.data.records
    pagination.total = response.data.total
  } catch {
    if (version === requestVersion) loadFailed.value = true
  } finally {
    if (version === requestVersion) loading.value = false
  }
}
const loadProjects = async () => {
  projectLoading.value = true
  projectFailed.value = false
  try {
    projects.value = (await getProjects()).data
  } catch {
    projectFailed.value = true
  } finally {
    projectLoading.value = false
  }
}
const search = () => {
  pagination.current = 1
  return loadOrders()
}
const reset = () => {
  Object.assign(form, { keyword: '', uid: '', service: undefined, status: undefined })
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
const updateOrder = (order: Order) => {
  const index = orders.value.findIndex((item) => item.id === order.id)
  if (index >= 0) orders.value.splice(index, 1, order)
}
const refreshOrders = async () => {
  if (refreshing.value || loading.value) return
  refreshing.value = true
  const targets = orders.value.filter((order) => order.state === 'confirmed' && order.status !== '已退款' && !busyIds.has(order.id))
  let next = 0
  let failures = 0
  const worker = async () => {
    while (next < targets.length) {
      const order = targets[next++]
      busyIds.add(order.id)
      try {
        updateOrder((await syncOrder(order.id)).data)
      } catch {
        failures++
      } finally {
        busyIds.delete(order.id)
      }
    }
  }
  try {
    await Promise.all(Array.from({ length: Math.min(3, targets.length) }, worker))
    await loadOrders()
    if (failures) Message.warning(`列表已刷新，${failures} 笔订单同步失败，请稍后重试；其他订单已继续处理`)
    else if (!loadFailed.value) Message.success('列表已刷新，当前页订单进度及退款回执已核对')
  } finally {
    refreshing.value = false
  }
}
const runAction = async (order: Order, action: () => Promise<{ data: Order }>, message: string) => {
  if (busyIds.has(order.id)) return
  busyIds.add(order.id)
  try {
    const response = await action()
    updateOrder(response.data)
    if (response.data.pending_operation || response.data.state === 'pending') Message.warning('操作结果待核对，请稍后恢复原请求')
    else Message.success(message)
    return true
  } finally { busyIds.delete(order.id) }
}
const handleAction = (action: string, order: Order) => {
  if (action === 'detail' || action === 'face') return DetailModalRef.value?.open(order, action === 'face')
  if (busyIds.has(order.id)) return
  if (action === 'sync') return runAction(order, () => syncOrder(order.id), '订单已同步')
  if (!order.can_manage) return
  if (action === 'recover') return runAction(order, () => recoverOrder(order.id, order.pending_operation?.requestId), '原请求已核对')
  if (action === 'renew' || action === 'password') return ActionModalRef.value?.open(order, action)
  if (action === 'refund') {
    Modal.warning({ title: '确认申请退款', content: `将为订单 #${order.id} 申请退回未完成部分。可退次数与金额以上游回执和原扣款记录为准。`, hideCancel: false, onBeforeOk: async () => {
      if (!refundRequests.has(order.id)) refundRequests.set(order.id, crypto.randomUUID())
      try {
        return await runAction(order, () => refundOrder(order.id, refundRequests.get(order.id)!), '退款申请已处理')
      } catch (error) {
        if (operationError(error).rejected) refundRequests.delete(order.id)
        void loadOrders()
        return false
      }
    } })
  } else if (action === 'unlogged' || action === 'waiting') {
    const status = action === 'unlogged' ? '未登录' : '待跑步'
    Modal.warning({ title: `确认设为${status}`, content: `将更新订单 #${order.id} 的执行状态，上游会跳过正在执行或已完成的记录。`, hideCancel: false, onBeforeOk: () => runAction(order, () => updateStatus(order.id, status), '执行状态已更新') })
  }
}
onMounted(() => {
  void loadOrders()
  void loadProjects()
})
</script>

<style scoped>
.notice { margin-bottom: 16px; }
.announcement { overflow-wrap: anywhere; white-space: pre-wrap; }
.uid-filter { width: 130px; }
</style>
