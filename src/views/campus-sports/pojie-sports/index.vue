<template>
  <GiPageLayout margin class="pojie-surface">
    <GiFilterBar>
      <template #actions>
        <a-button v-throttle-click type="primary" :disabled="projectLoading || !projects.some((project) => project.enabled)" @click="OrderModalRef?.add(form.platform)"><template #icon><IconPlus /></template>添加订单</a-button>
        <a-button v-throttle-click type="outline" status="success" @click="ToolsDrawerRef?.open()"><template #icon><IconTool /></template>工具箱</a-button>
      </template>
      <a-input v-model="form.keyword" class="gi-filter-item" placeholder="搜索订单编号、账号或学校" allow-clear @press-enter="search"><template #prefix><IconSearch /></template></a-input>
      <a-input v-if="isAdmin" v-model="form.uid" class="gi-filter-item uid-filter" placeholder="用户 UID" allow-clear @press-enter="search" />
      <a-select v-model="form.platform" class="gi-filter-item" :options="projectOptions" placeholder="全部项目" allow-clear />
      <a-select v-model="form.status" class="gi-filter-item" :options="statusOptions" placeholder="全部状态" allow-clear />
      <template #operations><a-button type="primary" @click="search">查询</a-button><a-button @click="reset">重置</a-button></template>
    </GiFilterBar>
    <a-alert v-if="!projectLoading && !projectFailed && !projects.some((project) => project.enabled)" class="notice">破界运动暂未开通，请联系管理员在「货源管理」中设置破界货源，并在「运动配置」中启用项目、设置价格。</a-alert>
    <a-alert v-if="selectedAnnouncement" class="notice announcement">{{ selectedAnnouncement }}</a-alert>
    <GiTable row-key="id" :tools-in-filter-bar="false" :data="orders" :loading="loading" :pagination="pagination" :scroll="{ x: isAdmin ? 1220 : 1140 }" @page-change="changePage" @page-size-change="changePageSize" @refresh="loadOrders">
      <template #columns>
        <a-table-column v-if="isAdmin" title="UID" data-index="uid" :width="80" align="center" />
        <a-table-column title="账号" data-index="user" :width="180" />
        <a-table-column title="项目 / 学校" :width="190"><template #cell="{ record }"><a-space direction="vertical" :size="2"><span>{{ record.project_name }}</span><a-typography-text type="secondary">{{ record.school || '未设置学校' }}</a-typography-text></a-space></template></a-table-column>
        <a-table-column title="运动计划" :width="200"><template #cell="{ record }"><a-space direction="vertical" :size="2"><span>{{ record.rule }} · {{ record.distance }} km</span><a-typography-text type="secondary">{{ record.start_time }}～{{ record.end_time }} · {{ daysText(record.run_days) }}</a-typography-text></a-space></template></a-table-column>
        <a-table-column title="进度" :width="140"><template #cell="{ record }"><a-progress :percent="Math.min(1, record.done_times / Math.max(1, record.run_times))" :show-text="false" size="small" /><a-typography-text type="secondary">{{ record.done_times }} / {{ record.run_times }} 次</a-typography-text></template></a-table-column>
        <a-table-column title="状态" :width="130"><template #cell="{ record }"><a-tag v-if="record.state === 'pending'" color="orange">结果待核对</a-tag><a-tag v-else-if="record.state === 'rejected'" color="red">下单未成功</a-tag><a-tag v-else-if="['sending', 'acknowledged'].includes(record.refund_state)" color="orange">退款处理中</a-tag><a-tag v-else :color="statusColors[record.status]">{{ record.status || '待同步' }}</a-tag></template></a-table-column>
        <a-table-column title="金额" :width="110"><template #cell="{ record }">¥ {{ record.amount }}</template></a-table-column>
        <a-table-column title="下单时间" :width="160"><template #cell="{ record }">{{ formatTime(record.created_at) }}</template></a-table-column>
        <a-table-column title="操作" :width="100" fixed="right" align="center">
          <template #cell="{ record }">
            <a-dropdown trigger="click" @select="(action) => handleAction(String(action), record)">
              <a-button size="mini" type="primary" :loading="busyIds.has(record.id)" :aria-label="`订单 ${record.id} 操作`">操作 <IconDown /></a-button>
              <template #content>
                <a-doption value="detail">订单详情 / 日志</a-doption>
                <a-doption value="feedback" :disabled="record.state !== 'confirmed'">工单反馈</a-doption>
                <a-doption v-if="isOwnOrder(record)" value="sync" :disabled="record.state === 'rejected'">同步订单</a-doption>
                <a-doption v-if="isOwnOrder(record) && record.needs_face" value="face" :disabled="record.state !== 'confirmed'">人脸上传链接</a-doption>
                <a-doption v-if="isOwnOrder(record)" value="refund" :disabled="record.state !== 'confirmed' || ['sending', 'acknowledged', 'done'].includes(record.refund_state)">申请退款</a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
      <template #empty><a-empty description="暂无订单，可点击「添加订单」开始" /></template>
    </GiTable>
    <OrderModal ref="OrderModalRef" :projects="projects" @success="search" />
    <OrderDetailModal ref="DetailModalRef" @updated="updateOrder" />
    <FeedbackModal ref="FeedbackModalRef" @success="loadOrders" />
    <ToolsDrawer ref="ToolsDrawerRef" :projects="projects" @add="OrderModalRef?.add($event)" />
    <a-modal v-model:visible="faceVisible" title="人脸上传链接" width="calc(100% - 32px)" :modal-style="{ maxWidth: '520px' }" :footer="false">
      <a-space direction="vertical" fill :size="16"><a-alert>请本人通过专属链接完成人脸上传。</a-alert><a-link v-if="faceUrl" :href="faceUrl" target="_blank" rel="noopener noreferrer" class="face-link">{{ faceUrl }}</a-link><a-button v-if="faceUrl" long @click="copyFaceLink">复制链接</a-button></a-space>
    </a-modal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { Order, Project } from '@/apis/campus-sports/pojie'
import { Message, Modal } from '@arco-design/web-vue'
import { IconDown, IconPlus, IconSearch, IconTool } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { getFaceLink, getOrders, getProjects, refundOrder, syncOrder } from '@/apis/campus-sports/pojie'
import { useUserStore } from '@/stores'
import { hasRole } from '@/utils/has'
import FeedbackModal from './components/feedback-modal.vue'
import OrderDetailModal from './components/order-detail-modal.vue'
import OrderModal from './components/order-modal.vue'
import ToolsDrawer from './components/tools-drawer.vue'
import { daysText, formatTime, statusColors, statusOptions } from './options'
import './theme.scss'

defineOptions({ name: 'CampusSportsPojieSports' })
const OrderModalRef = ref<InstanceType<typeof OrderModal>>()
const DetailModalRef = ref<InstanceType<typeof OrderDetailModal>>()
const FeedbackModalRef = ref<InstanceType<typeof FeedbackModal>>()
const ToolsDrawerRef = ref<InstanceType<typeof ToolsDrawer>>()
const userStore = useUserStore()
const isAdmin = computed(() => hasRole('role_admin'))
const projects = ref<Project[]>([])
const orders = ref<Order[]>([])
const loading = ref(false)
const projectLoading = ref(true)
const projectFailed = ref(false)
const busyIds = reactive(new Set<number>())
const faceVisible = ref(false)
const faceUrl = ref('')
const form = reactive({ keyword: '', uid: '', platform: undefined as string | undefined, status: undefined as string | undefined })
const pagination = reactive({ current: 1, pageSize: 20, total: 0, showTotal: true, showPageSize: true })
const projectOptions = computed(() => projects.value.map((project) => ({ label: project.name, value: project.id })))
const selectedAnnouncement = computed(() => projects.value.find((project) => project.id === form.platform)?.announcement)
const isOwnOrder = (order: Order) => isAdmin.value || order.uid === userStore.uid
let requestVersion = 0
const loadOrders = async () => {
  const version = ++requestVersion
  loading.value = true
  try {
    const res = await getOrders({ ...form, uid: isAdmin.value ? form.uid.trim() || undefined : undefined, page: pagination.current, pageSize: pagination.pageSize })
    if (version !== requestVersion)
      return
    orders.value = res.data.records
    pagination.total = res.data.total
  } catch {
    return
  } finally {
    if (version === requestVersion)
      loading.value = false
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
  Object.assign(form, { keyword: '', uid: '', platform: undefined, status: undefined })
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
  if (index >= 0)
    orders.value.splice(index, 1, order)
}
const copyFaceLink = async () => {
  try {
    await navigator.clipboard.writeText(faceUrl.value)
    Message.success('链接已复制')
  } catch {
    Message.warning('复制失败，请长按或选中链接复制')
  }
}
const handleAction = async (action: string, order: Order) => {
  if (action === 'detail')
    return DetailModalRef.value?.open(order)
  if (action === 'feedback')
    return FeedbackModalRef.value?.open(order)
  if (!isOwnOrder(order) || busyIds.has(order.id))
    return
  if (action === 'refund') {
    Modal.warning({
      title: '确认申请退款',
      content: `将为订单 #${order.id} 申请退款。可退次数与金额以实际执行和服务方确认的结果为准。`,
      hideCancel: false,
      onBeforeOk: async () => {
        busyIds.add(order.id)
        try {
          const res = await refundOrder(order.id)
          updateOrder(res.data)
          Message.success(res.data.refund_state === 'done' ? '退款已完成' : '退款申请已受理，请同步订单查看结果')
          return true
        } finally {
          busyIds.delete(order.id)
        }
      }
    })
    return
  }
  busyIds.add(order.id)
  try {
    if (action === 'sync') {
      const res = await syncOrder(order.id)
      updateOrder(res.data)
      Message.success('订单已同步')
    } else if (action === 'face') {
      const res = await getFaceLink(order.id)
      let url: URL
      try {
        url = new URL(res.data.url)
      } catch {
        return Message.warning('未获取到可用的人脸上传链接')
      }
      if (!['http:', 'https:'].includes(url.protocol))
        return Message.warning('未获取到可用的人脸上传链接')
      faceUrl.value = url.href
      faceVisible.value = true
    }
  } finally {
    busyIds.delete(order.id)
  }
}
onMounted(() => {
  void loadOrders()
  void loadProjects()
})
</script>

<style scoped>
.notice { margin-bottom: 16px; }
.announcement, .face-link { overflow-wrap: anywhere; white-space: pre-wrap; }
.uid-filter { width: 130px; }
</style>
