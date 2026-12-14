<template>
  <GiPageLayout margin>
      <GiFilterBar>
        <a-select
          v-if="hasPerm('order:list:admin')"
          v-model="filters.dockstatus"
          placeholder="处理状态"
          allow-clear
          :options="dockStatusOptions"
          class="gi-filter-item"
        />
        <a-select
          v-model="filters.extra"
          placeholder="请选择商品"
          allow-search
          allow-clear
          :options="classOptions"
          :virtual-list-props="{ height: 240 }"
          class="gi-filter-item"
        />

        <template #more>
          <a-input v-if="hasPerm('order:list:admin')" v-model="filters.uid" allow-clear placeholder="UID" class="gi-filter-item" />
          <a-input v-model="filters.user" allow-clear placeholder="账号" class="gi-filter-item" />
          <a-input v-model="filters.ptname" allow-clear placeholder="商品名" class="gi-filter-item" />
          <a-input v-model="filters.status" allow-clear placeholder="订单状态" class="gi-filter-item" />
          <a-input :model-value="filters.oid" allow-clear placeholder="订单号" class="gi-filter-item" @update:model-value="(v) => (filters.oid = String(v ?? ''))" />
          <a-input v-model="filters.school" allow-clear placeholder="学校" class="gi-filter-item" />
          <a-input v-model="filters.kcname" allow-clear placeholder="课程" class="gi-filter-item" />
          <a-input v-model="filters.password" allow-clear placeholder="密码" class="gi-filter-item" />
          <a-date-picker v-model="filters.date" type="daterange" allow-clear class="gi-filter-item gi-filter-item--wide" />
        </template>

        <template #operations>
          <a-button v-throttle-click type="primary" @click="handleSearch">搜索</a-button>
          <a-button v-throttle-click @click="handleExport">导出</a-button>
        </template>
      </GiFilterBar>

          <GiTable
            v-model:selected-keys="selectedKeys"
            class="gi_table"
            :tools-in-filter-bar="false"
            :columns="columns"
            :data="orders"
            :pagination="pagination"
            :loading="loading"
            :row-selection="{ type: 'checkbox', showCheckedAll: true }"
            row-key="oid"
            :scroll="tableScroll"
            :virtual-list-props="virtualProps"
            style="margin-top: 12px;"
            @refresh="refresh"
          >
            <template #custom-title>
              <a-dropdown trigger="click">
                <a-button v-throttle-click type="primary" size="mini" :disabled="!selectedKeys.length">
                  <template #icon><IconApps /></template>
                  批量操作 <IconDown />
                </a-button>
                <template #content>
                  <a-doption v-throttle-click @click="handleBatchUpdateStatus">修改订单状态</a-doption>
                  <a-doption v-throttle-click @click="handleBatchUpdateDockStatus">修改处理状态</a-doption>
                  <a-doption v-throttle-click @click="handleBatchRewatch">批量补刷</a-doption>
                  <a-doption v-throttle-click @click="handleBatchSync">批量同步</a-doption>
                  <a-doption v-throttle-click @click="handleBatchImportBrush">批量导入补刷</a-doption>
                  <a-doption v-if="hasPerm('order:list:admin')" v-throttle-click @click="handleBatchDock">批量对接</a-doption>
                  <a-doption v-if="hasPerm('order:list:admin')" v-throttle-click @click="handleBatchRefund">批量退款</a-doption>
                  <a-doption v-throttle-click class="batch-delete-option" @click="handleBatchDelete">批量删除</a-doption>
                </template>
              </a-dropdown>
            </template>
            <template #actions="{ record }">
              <a-dropdown trigger="click">
                <a-button type="primary" size="mini">
                  操作 <IconDown />
                </a-button>
                <template #content>
                  <a-doption v-throttle-click @click="handleViewDetails(record)">
                    <IconEye /> 查看详情
                  </a-doption>
                  <a-doption :disabled="isUpdating(record.oid)" @click="handleUpdateProgress(record)">
                    <a-spin v-if="isUpdating(record.oid)" :size="14" />
                    <IconRefresh v-else />
                    更新进度
                  </a-doption>
                  <a-doption :disabled="isUpdating(`refresh_${record.oid}`)" @click="handleRewatchCourse(record)">
                    <a-spin v-if="isUpdating(`refresh_${record.oid}`)" :size="14" />
                    <IconCloud v-else />
                    订单补刷
                  </a-doption>
                  <a-doption v-if="Number(record.cid) === 22" v-throttle-click :disabled="isUpdating(`second_brush_${record.oid}`)" @click="handleConvertSecondBrush(record)">
                    <a-spin v-if="isUpdating(`second_brush_${record.oid}`)" :size="14" />
                    <IconRefresh v-else />
                    转为秒刷
                  </a-doption>
                  <a-doption v-throttle-click @click="handleFeedback(record)">
                    <IconMessage /> 售后反馈
                  </a-doption>
                  <a-doption v-if="record.can_modify_pwd" v-throttle-click @click="handleChangePassword(record)">
                    <IconLock /> 修改密码
                  </a-doption>
                  <a-doption v-if="record.can_pause_order" v-throttle-click @click="handlePauseOrder(record)">
                    <IconPause /> 暂停订单
                  </a-doption>
                  <a-doption v-if="record.set_cycle" v-throttle-click @click="handleResetField(record, 'cycle')">
                    <IconRefresh /> 重设周期
                  </a-doption>
                  <a-doption v-if="record.set_score" v-throttle-click @click="handleResetField(record, 'score')">
                    <IconEdit /> 重设分数
                  </a-doption>
                  <a-doption v-if="record.set_duration" v-throttle-click @click="handleResetField(record, 'duration')">
                    <IconClockCircle /> 重设时长
                  </a-doption>
                  <a-doption v-if="record.can_view_log" v-throttle-click @click="handleRunLog(record)">
                    <IconFile /> 查看日志
                  </a-doption>
                  <a-doption v-if="record.ptname?.includes('龙龙')" v-throttle-click @click="handleEditOrder(record)">
                    <IconEdit /> 订单修改
                  </a-doption>
                  <a-doption v-if="hasPerm('order:list:admin') && record.dockstatus === '2'" v-throttle-click @click="handleUpdateYid(record)">
                    <IconCheck /> 补录YID
                  </a-doption>
                </template>
              </a-dropdown>
            </template>
          </GiTable>

    <OrderDetailDrawer
      v-model:visible="detailVisible"
      :record="currentDetail"
    />

    <!-- 导出弹窗 -->
    <OrderExportModal
      v-model:visible="exportModalVisible"
      :orders="selectedOrdersForExport"
    />

    <!-- 售后反馈弹窗 -->
    <FeedbackModal
      v-model:visible="feedbackModalVisible"
      :record="currentFeedbackOrder"
      @success="refresh"
    />

    <!-- 订单日志弹窗 -->
    <OrderLogModal
      v-model:visible="logModalVisible"
      :record="currentLogOrder"
    />

    <!-- 订单修改弹窗（龙龙商品） -->
    <OrderEditModal ref="OrderEditModalRef" @success="refresh" />

    <!-- 重设周期/分数/时长（通用弹窗） -->
    <ResetFieldModal
      v-model:visible="resetFieldVisible"
      :record="currentResetOrder"
      :type="resetFieldType"
      @success="refresh"
    />

    <!-- 批量导入补刷弹窗 -->
    <BatchImportModal
      v-model:visible="batchImportVisible"
      @success="refresh"
    />
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { RemarkItem } from './types'
import { Input, Message, Modal, Progress, Select, Tag, Tooltip } from '@arco-design/web-vue'
import { IconApps, IconCheck, IconClockCircle, IconCloud, IconDown, IconEdit, IconEye, IconFile, IconLock, IconMessage, IconPause, IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, defineAsyncComponent, h, onMounted, reactive, ref } from 'vue'
import { batchDeleteOrders, batchProcessOrder, batchRefreshOrder, batchRefundOrder, batchSyncOrder, batchUpdateDockStatus, batchUpdateStatus, convertSecondBrush, getSimpleList, pauseOrder, processOrder, refreshOrder, updateOrderProgress, updatePassword, updateYidAndSuccess } from '@/apis/order/list'
import OrderExportModal from '@/components/OrderExportModal/index.vue'
import { useTable, useTableVirtual } from '@/hooks'
import { hasPerm } from '@/utils/has'
import http from '@/utils/http'
import { getDockStatusConfig, getProcessPercent, getStatusConfig } from './utils/status'

defineOptions({ name: 'OrderList' })
const OrderDetailDrawer = defineAsyncComponent(() => import('./components/OrderDetailDrawer.vue'))
const FeedbackModal = defineAsyncComponent(() => import('./components/FeedbackModal.vue'))
const OrderLogModal = defineAsyncComponent(() => import('./components/OrderLogModal.vue'))
const OrderEditModal = defineAsyncComponent(() => import('./components/OrderEditModal.vue'))
const ResetFieldModal = defineAsyncComponent(() => import('./components/ResetFieldModal.vue'))
const BatchImportModal = defineAsyncComponent(() => import('./components/BatchImportModal.vue'))

interface OrderItem {
  oid: string
  uid: number
  cid?: number
  ptname?: string
  school?: string
  user?: string
  pass?: string
  kcname?: string
  cost?: number
  addtime?: string
  status?: string
  dockstatus?: string
  process?: string | number
  remarks?: string
  remark_items?: RemarkItem[]
  kcid?: string
  examStartTime?: string
  examEndTime?: string
  can_modify_pwd?: number
  can_pause_order?: number
  can_view_log?: number
  set_cycle?: number
  set_score?: number
  set_duration?: number
}

const filters = reactive({
  oid: '',
  uid: '' as string | undefined,
  user: '',
  status: undefined as string | undefined,
  dockstatus: undefined as string | undefined,
  date: undefined as string | number | Date | undefined,
  ptname: '',
  school: '',
  kcname: '',
  password: '',
  extra: undefined as number | undefined
})
const dockStatusOptions = [
  { label: '等待处理', value: '0' },
  { label: '处理成功', value: '1' },
  { label: '处理失败', value: '2' },
  { label: '自营', value: '99' },
  { label: '取消', value: '4' }
]

function isFilled(v: any): boolean {
  return v !== undefined && v !== null && String(v).trim() !== ''
}

const {
  loading,
  tableData: orders,
  pagination,
  selectedKeys,
  search,
  refresh,
  handleDelete
} = useTable(
  (p) => {
    const params: any = { page: p.page, pageSize: p.pageSize }
    if (isFilled(filters.user)) params.user = String(filters.user).trim()
    if (isFilled(filters.ptname)) params.ptname = String(filters.ptname).trim()
    if (isFilled(filters.school)) params.school = String(filters.school).trim()
    if (isFilled(filters.kcname)) params.kcname = String(filters.kcname).trim()
    if (isFilled(filters.password)) params.password = String(filters.password).trim()
    if (isFilled(filters.oid)) params.oid = String(filters.oid).trim()
    if (isFilled(filters.uid)) params.uid = Number(filters.uid)
    if (isFilled(filters.status)) params.status = String(filters.status).trim()
    if (isFilled(filters.dockstatus)) params.dockstatus = filters.dockstatus
    if (filters.extra !== undefined) params.cid = filters.extra
    if (filters.date) {
      const toYMD = (d: any) => {
        if (typeof d === 'string') return d.split('T')[0]
        if (d?.format) return d.format('YYYY-MM-DD')
        if (d instanceof Date) {
          return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
        }
        return String(d)
      }
      if (Array.isArray(filters.date)) {
        if (filters.date[0]) params.startDate = toYMD(filters.date[0])
        if (filters.date[1]) params.endDate = toYMD(filters.date[1])
      } else {
        const val = toYMD(filters.date)
        params.startDate = val
        params.endDate = val
      }
    }
    return http.get<any>(`/order/list?${new URLSearchParams(params).toString()}`)
  },
  {
    immediate: true,
    rowKey: 'oid',
    formatResult: (data: any[]) => {
      return (data as any[]).map((r) => ({
        oid: String(r.oid),
        remark_items: r.remark_items,
        uid: r.uid,
        cid: r.cid,
        ptname: r.ptname,
        school: r.school,
        user: r.user,
        pass: r.pass,
        kcname: r.kcname,
        cost: r.cost,
        addtime: r.addtime,
        status: r.status,
        dockstatus: r.dockstatus,
        process: r.process,
        remarks: r.remarks,
        kcid: r.kcid || '',
        examStartTime: r.examStartTime || '',
        examEndTime: r.examEndTime || '',
        can_modify_pwd: r.can_modify_pwd,
        can_pause_order: r.can_pause_order,
        can_view_log: r.can_view_log,
        set_cycle: r.set_cycle,
        set_score: r.set_score,
        set_duration: r.set_duration
      }))
    }
  }
)

// 商品列表
interface ClassItem { cid: number, name: string }
const classList = ref<ClassItem[]>([])
const CLASS_CACHE_KEY = 'order_class_list'
const CLASS_CACHE_DURATION = 12 * 60 * 60 * 1000

async function fetchClassList() {
  const now = Date.now()
  const cached = localStorage.getItem(CLASS_CACHE_KEY)
  if (cached) {
    try {
      const { data, timestamp } = JSON.parse(cached)
      if (now - timestamp < CLASS_CACHE_DURATION) {
        classList.value = data
        return
      }
    } catch { /* 缓存损坏，重新获取 */ }
  }
  try {
    const res = await getSimpleList()
    classList.value = ((res?.data ?? []) as ClassItem[]).map((item) => ({ cid: item.cid, name: item.name }))
    localStorage.setItem(CLASS_CACHE_KEY, JSON.stringify({ data: classList.value, timestamp: now }))
  } catch {
    // ignore
  }
}

const classOptions = computed(() => classList.value.map((item) => ({ label: item.name, value: item.cid })))

onMounted(() => {
  fetchClassList()
})

// 弹窗状态
const processingIds = ref<Set<string>>(new Set())
const updateLoadingIds = ref<Set<string>>(new Set())

const detailVisible = ref(false)
const currentDetail = ref<OrderItem | null>(null)

const exportModalVisible = ref(false)
const selectedOrdersForExport = ref<OrderItem[]>([])

const feedbackModalVisible = ref(false)
const currentFeedbackOrder = ref<OrderItem | null>(null)

const logModalVisible = ref(false)
const currentLogOrder = ref<OrderItem | null>(null)
const OrderEditModalRef = ref<any>(null)

const resetFieldVisible = ref(false)
const currentResetOrder = ref<OrderItem | null>(null)
const resetFieldType = ref<'cycle' | 'score' | 'duration'>('cycle')

const batchImportVisible = ref(false)

// 工具函数
function setUpdateLoading(oid: string, isLoading: boolean) {
  if (isLoading) updateLoadingIds.value.add(String(oid))
  else updateLoadingIds.value.delete(String(oid))
}

function isUpdating(oid: string | number): boolean {
  return updateLoadingIds.value.has(String(oid))
}

function getProgressRatio(percent: number): number {
  return Math.min(1, Math.max(0, Number((percent / 100).toFixed(6))))
}

function formatProcessPercent(percent: number): string {
  return String(Number(percent.toFixed(2)))
}

// 表格列配置
const columns = computed(() => {
  const base: any[] = [
    { title: '操作', dataIndex: 'actions', slotName: 'actions', width: 90 },
    { title: '平台', dataIndex: 'ptname', width: 160, ellipsis: true, tooltip: true },
    { title: '学校', dataIndex: 'school', width: 100, ellipsis: true, tooltip: true },
    { title: '账号', dataIndex: 'user', width: 130, ellipsis: true, tooltip: true },
    { title: '密码', dataIndex: 'pass', width: 120, ellipsis: true, tooltip: true },
    { title: '课程名称', dataIndex: 'kcname', width: 180, ellipsis: true, tooltip: true },
    {
      title: '状态',
      dataIndex: 'status',
      width: 120,
      render: ({ record }: { record: OrderItem }) => {
        const config = getStatusConfig(record.status)
        return h('span', { class: 'order-status-cell' }, [
          h(Tooltip, { content: config.text, position: 'top', trigger: ['hover', 'focus', 'click'], contentStyle: { overflowWrap: 'anywhere' } }, {
            default: () => h(Tag, { color: config.color, class: 'order-status-tag', tabindex: 0, nowrap: true }, {
              default: () => config.text
            })
          })
        ])
      }
    },
    {
      title: '进度',
      dataIndex: 'process',
      width: 70,
      render: ({ record }: { record: OrderItem }) => {
        const percent = getProcessPercent(record.process, record.status)
        const percentText = `${formatProcessPercent(percent)}%`
        return h(Progress, {
          percent: getProgressRatio(percent),
          type: 'circle',
          width: 46,
          strokeWidth: 3,
          showText: true,
          color: percent === 100 ? 'rgb(var(--success-6))' : (percent === 0 ? 'rgb(var(--color-text-4))' : 'rgb(var(--primary-6))')
        }, {
          text: () => h('span', { style: 'font-size:11px;line-height:1;white-space:nowrap;' }, percentText)
        })
      }
    },
    {
      title: '详情',
      dataIndex: 'remarks',
      width: 200,
      render: ({ record }: { record: OrderItem }) => {
        const items = record?.remark_items ?? []
        const text = record?.remarks || ''
        const nodes: any[] = []

        // 下单备注在列表里只放一个标记：悬浮看全部 label/取值，点击开详情抽屉
        if (items.length) {
          nodes.push(h(Tooltip as any, { position: 'tl' }, {
            content: () => items.map((item) => h('div', { class: 'remark-tip-line' }, `${item.label}：${item.value}`)),
            default: () => h(Tag, {
              color: 'arcoblue',
              size: 'small',
              class: 'remark-tag',
              onClick: () => handleViewDetails(record)
            }, { default: () => `下单备注 ${items.length}` })
          }))
        }

        if (text) {
          if (text.length > 80) {
            nodes.push(h(Tooltip as any, { content: text, position: 'tl' }, {
              default: () => h('span', { class: 'remarks-cell' }, `${text.slice(0, 50)}...`)
            }))
          } else {
            nodes.push(h('span', { class: 'remarks-cell' }, text))
          }
        }

        if (!nodes.length) return h('span', { style: 'color: #999;' }, '-')
        return h('div', { class: 'detail-cell' }, nodes)
      }
    },
    { title: '下单时间', dataIndex: 'addtime', width: 120 },
    hasPerm('order:list:admin')
      ? {
          title: '处理状态',
          dataIndex: 'dockstatus',
          width: 120,
          render: ({ record }: { record: OrderItem }) => {
            const config = getDockStatusConfig(record.dockstatus)
            const isProcessable = record.dockstatus === '0' || record.dockstatus === '2'
            const isProcessing = processingIds.value.has(String(record.oid))
            return h(Tag, {
              color: config.color,
              class: isProcessable ? 'dockstatus-tag' : '',
              style: isProcessable ? 'cursor: pointer;' : '',
              onClick: () => isProcessable && !isProcessing && handleProcessOrder(record)
            }, { default: () => isProcessing ? '处理中...' : config.text })
          }
        }
      : null,
    { title: '花费', dataIndex: 'cost', width: 80 },
    hasPerm('order:list:admin') ? { title: 'UID', dataIndex: 'uid', width: 60 } : null
  ]
  return base.filter((col) => col !== null)
})

const { tableScroll, virtualProps } = useTableVirtual(1200)

// 搜索 & 筛选
function handleSearch() {
  search()
}

function handleExport() {
  if (!selectedKeys.value.length) {
    Message.warning('请先选择要导出的订单')
    return
  }
  selectedOrdersForExport.value = orders.value.filter((order) => selectedKeys.value.includes(String(order.oid)))
  exportModalVisible.value = true
}

// 行操作
function handleViewDetails(record: OrderItem) {
  currentDetail.value = record
  detailVisible.value = true
}

async function handleUpdateProgress(record: OrderItem) {
  const loadingKey = `progress_${record.oid}`
  setUpdateLoading(loadingKey, true)
  try {
    const res = await updateOrderProgress(record.oid)
    Message.success((res as any)?.message || '更新进度成功')
    refresh()
  } finally {
    setUpdateLoading(loadingKey, false)
  }
}

async function handleRewatchCourse(record: OrderItem) {
  const loadingKey = `refresh_${record.oid}`
  setUpdateLoading(loadingKey, true)
  try {
    const res = await refreshOrder(String(record.oid))
    Message.success((res as any)?.message || '补刷成功')
    refresh()
  } catch (err: any) {
    console.error('订单补刷失败', err)
  } finally {
    setUpdateLoading(loadingKey, false)
  }
}

function handleConvertSecondBrush(record: OrderItem) {
  const oid = String(record.oid)
  const loadingKey = `second_brush_${oid}`
  Modal.confirm({
    title: '转为秒刷',
    content: `确定要将订单 ${oid} 转为秒刷吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      setUpdateLoading(loadingKey, true)
      try {
        const res = await convertSecondBrush(oid)
        Message.success((res as any)?.message || '转为秒刷成功')
        refresh()
      } catch (err) {
        console.error('转为秒刷失败', err)
      } finally {
        setUpdateLoading(loadingKey, false)
      }
    }
  })
}

function handleFeedback(record: OrderItem) {
  currentFeedbackOrder.value = record
  feedbackModalVisible.value = true
}

function handleRunLog(record: OrderItem) {
  currentLogOrder.value = record
  logModalVisible.value = true
}

function handleEditOrder(record: OrderItem) {
  OrderEditModalRef.value?.edit(record)
}

function handleResetField(record: OrderItem, type: 'cycle' | 'score' | 'duration') {
  currentResetOrder.value = record
  resetFieldType.value = type
  resetFieldVisible.value = true
}

function handleChangePassword(record: OrderItem) {
  const oid = String(record.oid)
  const originalPassword = record.pass || ''
  const newPassword = ref('')
  Modal.confirm({
    title: '修改密码',
    content: () => h('div', [
      h(Input, {
        'modelValue': newPassword.value,
        'onUpdate:modelValue': (val: string) => (newPassword.value = val),
        'placeholder': '请输入新密码',
        'allowClear': true,
        'maxLength': 50,
        'style': 'width: 100%;'
      })
    ]),
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      const password = newPassword.value.trim()
      if (!password) {
        Message.warning('请输入新密码')
        return false
      }
      if (password === originalPassword) {
        Message.warning('新密码不能与原密码相同')
        return false
      }
      try {
        const res = await updatePassword(oid, password)
        // 拦截器已返回 response.data，success 在 res 顶层而非 res.data，
        // 原来的 res.data.success 恒为 undefined，成功提示永远不弹。
        if ((res as any)?.success) Message.success((res as any)?.message || '密码修改成功')
        refresh()
      } catch { /* 错误由拦截器处理 */ }
    }
  })
}

async function handlePauseOrder(record: OrderItem) {
  Modal.confirm({
    title: '暂停订单',
    content: '确定要暂停该订单吗？',
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      try {
        const res = await pauseOrder(String(record.oid))
        // 同上：success 在 res 顶层，原 res.data.success 恒为 undefined。
        if ((res as any)?.success) Message.success((res as any)?.message || '暂停成功')
        refresh()
      } catch (err: any) {
        console.error('暂停订单失败', err)
      }
    }
  })
}

async function handleProcessOrder(record: OrderItem) {
  const oid = String(record.oid)
  if (processingIds.value.has(oid)) return
  if (record.dockstatus !== '0' && record.dockstatus !== '2') {
    Message.warning('该订单当前状态无法处理')
    return
  }
  Modal.confirm({
    title: '确认处理',
    content: `确定要处理订单 ${oid} 吗？`,
    onOk: async () => {
      processingIds.value.add(oid)
      try {
        const res = await processOrder(oid)
        Message.success((res as any)?.message || '处理成功')
        refresh()
      } catch (err: any) {
        refresh()
        console.error('处理订单失败', err)
      } finally {
        processingIds.value.delete(oid)
      }
    }
  })
}

// 批量操作
function handleBatchDelete() {
  if (!selectedKeys.value.length) {
    Message.warning('请先选择订单')
    return
  }
  return handleDelete(
    () => batchDeleteOrders(selectedKeys.value),
    {
      title: '确认删除',
      content: `确定要删除选中的 ${selectedKeys.value.length} 个订单吗？`,
      successTip: '批量删除成功！'
    }
  )
}

function handleBatchUpdateStatus() {
  if (!selectedKeys.value.length) {
    Message.warning('请先选择订单')
    return
  }
  const newStatus = ref('')
  Modal.confirm({
    title: '批量修改订单状态',
    content: () => h('div', [
      h(Input, {
        'modelValue': newStatus.value,
        'onUpdate:modelValue': (val: string) => (newStatus.value = val),
        'placeholder': '例如：完成、进行中、已考试等',
        'allowClear': true,
        'maxLength': 50,
        'style': 'width: 100%;'
      })
    ]),
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      const status = newStatus.value.trim()
      if (!status) {
        Message.warning('请输入新的订单状态')
        return false
      }
      try {
        const res = await batchUpdateStatus(selectedKeys.value, status)
        Message.success((res as any)?.message || '修改成功')
        selectedKeys.value = []
        refresh()
      } catch (err: any) {
        console.error('批量修改状态失败', err)
      }
    }
  })
}

function handleBatchUpdateDockStatus() {
  if (!selectedKeys.value.length) {
    Message.warning('请先选择订单')
    return
  }
  const selectedDockStatus = ref('')
  Modal.confirm({
    title: '批量修改处理状态',
    content: () => h('div', [
      h(Select, {
        'modelValue': selectedDockStatus.value,
        'onUpdate:modelValue': (val: any) => (selectedDockStatus.value = val),
        'placeholder': '请选择处理状态',
        'style': 'width: 100%;',
        'options': dockStatusOptions
      })
    ]),
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      if (!selectedDockStatus.value) {
        Message.warning('请选择处理状态')
        return false
      }
      try {
        const res = await batchUpdateDockStatus(selectedKeys.value, Number(selectedDockStatus.value))
        Message.success((res as any)?.message || '修改成功')
        selectedKeys.value = []
        refresh()
      } catch (err: any) {
        console.error('批量修改处理状态失败', err)
      }
    }
  })
}

function handleBatchRewatch() {
  if (!selectedKeys.value.length) {
    Message.warning('请先选择订单')
    return
  }
  Modal.confirm({
    title: '批量补刷',
    content: `确定要对选中的 ${selectedKeys.value.length} 个订单执行补刷吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      try {
        const res = await batchRefreshOrder(selectedKeys.value)
        Message.success((res as any)?.message || `已提交 ${selectedKeys.value.length} 个补刷任务`)
        selectedKeys.value = []
        refresh()
      } catch (err: any) {
        refresh()
        console.error('批量补刷失败', err)
      }
    }
  })
}

function handleBatchSync() {
  if (!selectedKeys.value.length) {
    Message.warning('请先选择订单')
    return
  }
  Modal.confirm({
    title: '批量同步',
    content: `确定要对选中的 ${selectedKeys.value.length} 个订单执行同步吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      try {
        const res = await batchSyncOrder(selectedKeys.value)
        Message.success((res as any)?.message || `已提交 ${selectedKeys.value.length} 个同步任务`)
        selectedKeys.value = []
      } catch (err: any) {
        console.error('批量同步失败', err)
      }
    }
  })
}

function handleBatchImportBrush() {
  batchImportVisible.value = true
}

function handleBatchRefund() {
  if (!selectedKeys.value.length) {
    Message.warning('请先选择订单')
    return
  }
  Modal.confirm({
    title: '批量退款确认',
    content: `确定要退款选中的 ${selectedKeys.value.length} 个订单吗？系统将把订单金额退还至用户账户余额。`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      try {
        const res = await batchRefundOrder(selectedKeys.value)
        const { success_count: succeeded, fail_count: failed, details } = res.data
        const reason = details.find((item) => !item.success)?.message || '请核对订单状态'
        if (!succeeded) Message.error(`退款未完成，${reason}`)
        else if (failed) Message.warning(`已退款 ${succeeded} 笔，失败 ${failed} 笔。${reason}`)
        else Message.success(`已退款 ${succeeded} 笔`)
        selectedKeys.value = []
        refresh()
      } catch (err: any) {
        refresh()
        console.error('批量退款失败', err)
      }
    }
  })
}

function handleBatchDock() {
  if (!selectedKeys.value.length) {
    Message.warning('请先选择订单')
    return
  }
  Modal.confirm({
    title: '批量对接确认',
    content: `确定要重新对接选中的 ${selectedKeys.value.length} 个订单吗？将会重新下到源台！`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      try {
        const res = await batchProcessOrder(selectedKeys.value)
        Message.success((res as any)?.message || '批量对接成功')
        selectedKeys.value = []
        refresh()
      } catch (err: any) {
        refresh()
        console.error('批量对接失败', err)
      }
    }
  })
}

function handleUpdateYid(record: OrderItem) {
  const oid = String(record.oid)
  const yidValue = ref('')
  Modal.confirm({
    title: '补录YID',
    content: () => h('div', { style: 'display: flex; flex-direction: column; gap: 12px;' }, [
      h(
        'div',
        { style: 'padding: 12px; background: rgb(var(--warning-1)); border-radius: 4px; font-size: 13px; color: rgb(var(--warning-6));' },
        '⚠️ 此操作会将订单的 YID 写入并标记为处理成功，请确认订单确实已在源台完成！'
      ),
      h('div', { style: 'margin-top: 4px;' }, [
        h('div', { style: 'margin-bottom: 6px; font-size: 13px; color: rgb(var(--color-text-2));' }, `订单号：${oid}`),
        h(Input, {
          'modelValue': yidValue.value,
          'onUpdate:modelValue': (val: string) => (yidValue.value = val),
          'placeholder': '请输入源台订单YID',
          'allowClear': true,
          'maxLength': 100,
          'style': 'width: 100%;'
        })
      ])
    ]),
    okText: '确定补录',
    cancelText: '取消',
    onOk: async () => {
      const yid = yidValue.value.trim()
      if (!yid) {
        Message.warning('请输入YID')
        return false
      }
      try {
        const res = await updateYidAndSuccess(oid, yid)
        Message.success((res as any)?.message || '补录成功，订单已标记为处理成功')
        refresh()
      } catch { /* 错误由拦截器处理 */ }
    }
  })
}
</script>

<style scoped lang="scss">
.gi_table :deep(.gi-table__header) {
  flex-wrap: nowrap;
  align-items: center;
}

.gi_table :deep(.gi-table__header-left),
.gi_table :deep(.gi-table__header-right) {
  width: auto;
}

.detail-cell {
  display: flex;
  flex-direction: column;
  gap: 4px;
  align-items: flex-start;
}

:deep(.order-status-cell) {
  display: block;
  width: 100%;
  min-width: 0;
  max-width: 100%;
}

:deep(.order-status-tag) {
  display: inline-flex;
  min-width: 0;
  max-width: 100%;
}

:deep(.order-status-tag .arco-tag-text) {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.remark-tag {
  cursor: pointer;
}

.remark-tip-line {
  font-size: 12px;
  line-height: 1.6;
}

.remarks-cell {
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  white-space: nowrap;
  cursor: default;
}

.dockstatus-tag {
  transition: all 0.2s ease;
  &:hover { opacity: 0.85; transform: scale(1.05); }
  &:active { transform: scale(0.95); }
}

:deep(.arco-progress-circle-text) {
  font-size: 10px !important;
  font-weight: 500;
}
</style>
