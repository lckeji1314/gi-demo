<script setup lang="ts">
import { Message, Modal } from '@arco-design/web-vue'
import {
  IconDown,
  IconPlus,
  IconRefresh,
  IconTool
} from '@arco-design/web-vue/es/icon'
import { defineAsyncComponent, onMounted, reactive, ref } from 'vue'
import { useTable, useTableVirtual } from '@/hooks'
import { hasPerm } from '@/utils/has'
import http from '@/utils/http'
import { getRunTypeLabel, getOrderStatusColor as getStatusColor, getOrderStatusText as getStatusText, getWeekName } from './utils/copOrder'

defineOptions({ name: 'QgDkCopDk' })

// 虚拟滚动
const { tableScroll, virtualProps } = useTableVirtual(1400)

// 子组件按需加载
const ToolsDrawer = defineAsyncComponent(() => import('./components/ToolsDrawer.vue'))
const CopOrderModal = defineAsyncComponent(() => import('./components/CopOrderModal.vue'))
const BuPapersModal = defineAsyncComponent(() => import('./components/BuPapersModal.vue'))
const BindWxModal = defineAsyncComponent(() => import('./components/BindWxModal.vue'))
const WxPushModal = defineAsyncComponent(() => import('./components/WxPushModal.vue'))
const FeedbackModal = defineAsyncComponent(() => import('./components/FeedbackModal.vue'))
const OrderLogModal = defineAsyncComponent(() => import('./components/OrderLogModal.vue'))
const AsyncTaskModal = defineAsyncComponent(() => import('./components/AsyncTaskModal.vue'))

// 移动端检测

// 权限判断
const isAdmin = ref(false)

// 响应式状态
const queryParams = reactive({
  searchType: 'phone',
  searchValue: '',
  platform: ''
})

// 配置相关
const copAnnouncements = ref<string[]>([])
const copPrices = ref<Record<string, number>>({})
const userAddprice = ref(1)
const toolsDrawerVisible = ref(false)

const loadCopConfig = async () => {
  try {
    const res: any = await http.get('/cop_order/config')
    if (res.success && res.data) {
      copAnnouncements.value = res.data.announcement ? [res.data.announcement] : []
      copPrices.value = res.data.prices || {}
      userAddprice.value = res.data.addprice || 1
    }
  } catch {}
}

const loadCopNotice = async () => {
  try {
    const res: any = await http.get('/cop_order/getNotice')
    const notices = res.data.map((item: any) => item.content).filter((content: string) => content)
    copAnnouncements.value = [...copAnnouncements.value, ...notices]
  } catch {}
}

onMounted(() => {
  Promise.all([loadCopConfig(), loadCopNotice()])
})

// 平台列表
const platformList = [
  { value: 'zxjy', label: '职校家园' },
  { value: 'qzt', label: '黔职通' },
  { value: 'gxy', label: '工学云' },
  { value: 'xyb', label: '校友帮' },
  { value: 'xxy', label: '习迅云&宁夏' },
  { value: 'xxt', label: '学习通' },
  { value: 'hzj', label: '慧职教' },
  { value: 'gxzy', label: '广西职业' },
  { value: 'jxzhjy', label: '江西智慧教育' },
  { value: 'cxy', label: '成学云' },
  { value: 'bx', label: '博行' }
]

// 表格 hook
const { loading, tableData: tableList, pagination, getTableData: _getTableData, search, handleDelete } = useTable(
  (async (p) => {
    const res: any = await http.get('/cop_order/list', {
      page: p?.page || 1,
      pageSize: p?.pageSize || 20,
      phone: queryParams.searchType === 'phone' ? queryParams.searchValue : '',
      password: queryParams.searchType === 'password' ? queryParams.searchValue : '',
      uid: queryParams.searchType === 'uid' ? queryParams.searchValue : '',
      platform: queryParams.platform,
      id: queryParams.searchType === 'id' ? Number(queryParams.searchValue) || undefined : undefined
    })
    return { data: { records: res.data?.list || [], total: res.data?.total || 0 } }
  }) as any,
  { immediate: true, rowKey: 'id' }
)

const resetSearch = () => {
  queryParams.platform = ''
  queryParams.searchType = 'phone'
  queryParams.searchValue = ''
  search()
}

// 批量操作
const multipleSelection = ref<any[]>([])
const batchType = ref('')
const batchLoading = ref(false)
const batchList = [
  { value: 'batchNowCheck', label: '批量立即打卡' },
  { value: 'batchOpenOrder', label: '批量启动订单' },
  { value: 'batchCloseOrder', label: '批量暂停订单' },
  { value: 'batchOpenHoliday', label: '批量绑定法定节假日' },
  { value: 'batchCloseHoliday', label: '批量解绑法定节假日' },
  { value: 'batchDelOrder', label: '批量删除订单' }
]

// 弹窗状态 & 当前记录
const copOrderModalRef = ref<any>(null)
const price = ref(0)

const bDialogVisible = ref(false)
const bindWxDialogVisible = ref(false)
const wxpushDialogVisible = ref(false)
const feedbackDialogVisible = ref(false)
const logDialogVisible = ref(false)
const asyncTaskDialogVisible = ref(false)

const currentRecord = ref<any>(null)
const bindWxRecord = ref<any>(null)
const wxpushRecord = ref<any>(null)
const wxpushImg = ref('')

// 工具函数
function getPlatformName(platform: string) {
  const map: Record<string, string> = {
    zxjy: '职校家园',
    qzt: '黔职通',
    xyb: '校友帮',
    xxy: '习迅云&宁夏',
    xxt: '学习通',
    gxy: '工学云',
    hzj: '慧职教',
    gxzy: '广西职业',
    jxzhjy: '江西智慧教育',
    cxy: '成学云',
    bx: '博行'
  }
  return map[platform] || '未知'
}

async function loadData() {
  await search()
}

// 打开添加弹窗
function openAddDialog(platform?: string) {
  copOrderModalRef.value?.openForAdd(platform)
}

// 菜单操作处理
async function handleMenu(type: string, record: any) {
  switch (type) {
    case 'log':
      currentRecord.value = record
      logDialogVisible.value = true
      break
    case 'nowCheck':
      await nowCheck(record)
      break
    case 'edit':
      await editOrder(record)
      break
    case 'delete':
      Modal.confirm({
        title: '确认删除',
        content: `确定要删除订单「${record.phone}」吗？此操作不可逆！`,
        okText: '确定',
        cancelText: '取消',
        onOk: () => handleDelete(
          () => http.post('/cop_order/delete', { ...record }),
          { showModal: false }
        )
      })
      break
    case 'buPapers':
      currentRecord.value = record
      bDialogVisible.value = true
      break
    case 'getAsyncTask':
      currentRecord.value = record
      asyncTaskDialogVisible.value = true
      break
    case 'bingWx':
      await openBindWx(record)
      break
    case 'showErWeiMa':
      await showWxPush(record)
      break
    case 'getCommentList':
      currentRecord.value = record
      feedbackDialogVisible.value = true
      break
    case 'changeCheckCode':
      await changeCheckCode(record)
      break
  }
}

async function nowCheck(record: any) {
  Modal.confirm({
    title: '立即打卡提示',
    content: `账号：${record.phone}，现在要立即打卡么？打卡成功将会扣除该项目一天的余额`,
    onOk: async () => {
      try {
        const res: any = await http.post('/cop_order/nowCheck', { ...record })
        Message.success(res.message)
        loadData()
      } catch { /* empty */ }
    }
  })
}

async function editOrder(record: any) {
  try {
    const res: any = await http.post('/cop_order/querySourceOrder', { form: record })
    const editData = { ...res.data, id: record.id, sxdk_id: res.data?.sxdk_id ?? res.data?.id }
    price.value = copPrices.value[record.platform] || 0
    copOrderModalRef.value?.openForEdit(editData, record.platform)
  } catch { /* empty */ }
}

async function openBindWx(record: any) {
  try {
    const res: any = await http.post('/cop_order/querySourceOrder', { form: record })
    const data = res.data
    price.value = copPrices.value[record.platform] || 0
    bindWxRecord.value = {
      id: record.id,
      phone: data.phone,
      platform: record.platform,
      end_time: data.end_time,
      check_week: data.check_week
    }
    bindWxDialogVisible.value = true
  } catch { /* empty */ }
}

async function showWxPush(record: any) {
  try {
    const res: any = await http.post('/cop_order/getWxPush', { ...record })
    wxpushImg.value = res.data?.url || ''
    wxpushRecord.value = {
      id: record.id,
      wxpush: record.wxpush
    }
  } catch { /* empty */ }
  wxpushDialogVisible.value = true
}

async function changeCheckCode(record: any) {
  try {
    const res: any = await http.post('/cop_order/changeStatus', { ...record, code: record.code === 1 ? 2 : 1 })
    Message.success(res.message)
    loadData()
  } catch { /* empty */ }
}

async function updateOrder() {
  try {
    const res: any = await http.post('/cop_order/updataOrder')
    Message.success(res.message)
    loadData()
  } catch { /* empty */ }
}

async function batchExecute() {
  if (multipleSelection.value.length === 0) {
    return Message.warning('请先选择订单')
  }
  if (!batchType.value) {
    return Message.warning('请选择操作类型')
  }
  // 批量立即打卡涉及逐单扣费，前端循环逐个调 nowCheck（后端不支持批量扣费）
  if (batchType.value === 'batchNowCheck') {
    return batchNowCheck()
  }
  batchLoading.value = true
  try {
    const params = { ids: multipleSelection.value, action_type: batchType.value }
    const res: any = await http.post('/cop_order/batchOperation', params)
    if (res.message.includes('失败: 0 个')) {
      Message.success(res.message)
    } else {
      Message.warning(res.message)
    }
    multipleSelection.value = []
    loadData()
  } catch {
    // 拦截器报错会自己提示
  } finally {
    batchLoading.value = false
  }
}

function batchNowCheck() {
  const ids = [...multipleSelection.value]
  Modal.confirm({
    title: '批量立即打卡提示',
    content: `已选择 ${ids.length} 个订单，立即打卡将逐个扣除对应项目一天的余额，确认继续？`,
    onOk: async () => {
      batchLoading.value = true
      let successCount = 0
      let failCount = 0
      try {
        for (const id of ids) {
          try {
            await http.post('/cop_order/nowCheck', { id }, { silent: true })
            successCount++
          } catch {
            failCount++
          }
        }
        const msg = `批量执行完毕！成功: ${successCount} 个，失败: ${failCount} 个`
        if (failCount === 0) {
          Message.success(msg)
        } else {
          Message.warning(msg)
        }
        multipleSelection.value = []
        loadData()
      } finally {
        batchLoading.value = false
      }
    }
  })
}

const initialized = ref(false)
onMounted(() => {
  if (initialized.value) return
  initialized.value = true
  isAdmin.value = hasPerm('cop:dk:admin')
})
</script>

<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <template #actions>
        <a-button v-throttle-click type="primary" @click="openAddDialog()">
          <template #icon><IconPlus /></template>添加订单
        </a-button>
        <a-button v-if="isAdmin" v-throttle-click type="outline" status="danger" @click="updateOrder">
          <template #icon><IconRefresh /></template>拉取进度
        </a-button>
        <a-button v-throttle-click type="outline" status="success" @click="toolsDrawerVisible = true">
          <template #icon><IconTool /></template>工具箱
        </a-button>
      </template>

      <a-select v-model="queryParams.platform" placeholder="选择平台" allow-clear class="gi-filter-item">
        <a-option v-for="item in platformList" :key="item.value" :value="item.value" :label="item.label" />
      </a-select>
      <a-select v-model="queryParams.searchType" placeholder="选择类型" class="gi-filter-item">
        <a-option value="phone" label="账号" />
        <a-option value="password" label="密码" />
        <a-option value="id" label="ID" />
        <a-option v-if="isAdmin" value="uid" label="UID" />
      </a-select>
      <a-input-group class="gi-filter-item search-input-group">
        <a-input v-model="queryParams.searchValue" placeholder="输入搜索内容" allow-clear @press-enter="loadData" />
      </a-input-group>

      <template #operations>
        <a-button v-throttle-click type="primary" @click="loadData">搜索</a-button>
        <a-button v-throttle-click @click="resetSearch">重置</a-button>
      </template>
    </GiFilterBar>

    <div v-if="multipleSelection.length > 0" class="batch-bar" :style="{ marginBottom: '16px' }">
      <a-space wrap>
        <span>已选择 <span style=" font-weight: bold;color: rgb(var(--primary-6));">{{ multipleSelection.length }}</span> 条</span>
        <a-select v-model="batchType" placeholder="选择批量操作" style="width: 180px" allow-clear>
          <a-option v-for="item in batchList" :key="item.value" :value="item.value" :label="item.label" />
        </a-select>
        <a-button type="primary" status="warning" :loading="batchLoading" @click="batchExecute">执行</a-button>
      </a-space>
    </div>

    <GiTable
      v-model:selected-keys="multipleSelection"
      class="gi_table"
      row-key="id"
      :data="tableList"
      :loading="loading"
      :scroll="tableScroll" :virtual-list-props="virtualProps"
      :pagination="pagination"
      :row-selection="{ type: 'checkbox', showCheckedAll: true, onlyCurrent: false }"
      @refresh="search"
    >
      <template #columns>
        <a-table-column title="ID" data-index="id" :width="70" align="center" />
        <a-table-column v-if="isAdmin" title="UID" data-index="uid" :width="70" align="center" />

        <a-table-column title="平台" :width="140">
          <template #cell="{ record }">
            <a-tag color="arcoblue">{{ getPlatformName(record.platform) }}</a-tag>
            <div style=" margin-top: 4px;font-size: 12px; color: var(--color-text-3);">
              {{ getRunTypeLabel(record.runType, record.platform) }}
            </div>
          </template>
        </a-table-column>

        <a-table-column title="账号" :width="140">
          <template #cell="{ record }">
            <div>{{ record.phone }}</div>
            <div v-if="record.password" class="text-gray" style="margin-top: 2px;">密: {{ record.password }}</div>
          </template>
        </a-table-column>

        <a-table-column title="姓名" data-index="name" :width="80" />

        <a-table-column title="打卡地址" :width="200" :ellipsis="true" :tooltip="true">
          <template #cell="{ record }">{{ record.address || record.addressOld || '-' }}</template>
        </a-table-column>

        <a-table-column title="状态" :width="90" align="center">
          <template #cell="{ record }">
            <a-tag :color="getStatusColor(record.code)">{{ getStatusText(record.code) }}</a-tag>
          </template>
        </a-table-column>

        <a-table-column title="微信推送" :width="90" align="center">
          <template #cell="{ record }">
            <a-tag v-if="record.wxpush" color="green">已开启</a-tag>
            <a-tag v-else color="orange">未开启</a-tag>
          </template>
        </a-table-column>

        <a-table-column title="上班时间" :width="100">
          <template #cell="{ record }">{{ record.check_time || record.up_check_time || '-' }}</template>
        </a-table-column>

        <a-table-column title="下班时间" data-index="down_check_time" :width="100" />

        <a-table-column title="打卡周期" :width="180">
          <template #cell="{ record }">
            <a-space wrap size="mini">
              <a-tag v-for="day in (record.check_week || '').split(',')" :key="day" size="small" color="blue">
                {{ getWeekName(day) }}
              </a-tag>
            </a-space>
          </template>
        </a-table-column>

        <a-table-column title="报告" :width="140">
          <template #cell="{ record }">
            <a-space wrap size="mini">
              <a-tag v-if="record.day_paper === 1" color="green" size="small">日报</a-tag>
              <a-tag v-if="record.week_paper === 1" color="green" size="small">周报</a-tag>
              <a-tag v-if="record.month_paper === 1" color="green" size="small">月报</a-tag>
            </a-space>
            <span v-if="!record.day_paper && !record.week_paper && !record.month_paper">-</span>
          </template>
        </a-table-column>

        <a-table-column title="到期时间" data-index="end_time" :width="110" />
        <a-table-column title="创建时间" data-index="create_time" :width="160" />

        <a-table-column title="操作" :width="100" align="center" fixed="right">
          <template #cell="{ record }">
            <a-dropdown trigger="click" @select="(val) => handleMenu(val as string, record)">
              <a-button type="primary" size="small">
                操作<IconDown style="margin-left: 4px;" />
              </a-button>
              <template #content>
                <a-doption value="nowCheck">立即打卡</a-doption>
                <a-doption value="log">查看日志</a-doption>
                <a-doption value="buPapers">补报告</a-doption>
                <a-doption value="getAsyncTask">补报告进度</a-doption>
                <a-doption value="changeCheckCode">{{ record.code === 1 ? '暂停' : '启动' }}</a-doption>
                <a-doption v-if="record.platform === 'xyb' && record.runType === 2" value="bingWx">升级绑微</a-doption>
                <a-doption value="showErWeiMa">微信推送</a-doption>
                <a-doption value="getCommentList">问题反馈</a-doption>
                <a-doption value="edit">编辑</a-doption>
                <a-doption value="delete" style="color: rgb(var(--danger-6))">删除</a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
    </GiTable>

    <ToolsDrawer
      v-model:visible="toolsDrawerVisible"
      :announcements="copAnnouncements"
      :prices="copPrices"
      @add="openAddDialog"
    />

    <CopOrderModal
      ref="copOrderModalRef"
      :cop-prices="copPrices"
      @success="loadData"
    />

    <BuPapersModal
      v-model:visible="bDialogVisible"
      :record="currentRecord"
      @success="loadData"
    />

    <BindWxModal
      v-model:visible="bindWxDialogVisible"
      :record="bindWxRecord"
      :price="price"
      @success="loadData"
    />

    <WxPushModal
      v-model:visible="wxpushDialogVisible"
      :record="wxpushRecord"
      :wxpush-img="wxpushImg"
      @success="loadData"
    />

    <FeedbackModal
      v-model:visible="feedbackDialogVisible"
      :record="currentRecord"
    />

    <OrderLogModal
      v-model:visible="logDialogVisible"
      :record="currentRecord"
    />

    <AsyncTaskModal
      v-model:visible="asyncTaskDialogVisible"
      :record="currentRecord"
    />
  </GiPageLayout>
</template>

<style lang="scss" scoped>
/* 操作栏/筛选栏布局与响应式已收敛到 GiFilterBar 组件 */
.action-left .arco-btn {
  font-weight: 500;
  border-radius: 6px;
  transition: all 0.2s ease;
  &:hover { box-shadow: 0 2px 8px rgb(0 0 0 / 12%); transform: translateY(-1px); }
}
</style>

<style>
@media screen and (width <= 768px) {
  .arco-picker-dropdown {
    min-width: 280px !important;
    max-width: 92vw !important;
  }

  .arco-picker-panel-wrapper,
  .arco-picker-body,
  .arco-picker-panel {
    display: flex !important;
    flex-direction: column !important;
  }

  .arco-picker-date-panel,
  .arco-picker-time-panel,
  .arco-picker-date {
    width: 100% !important;
    min-width: unset !important;
  }

  .arco-picker-cell {
    padding: 3px 0 !important;
  }

  .arco-picker-date-value {
    width: 30px !important;
    height: 30px !important;
    font-size: 14px !important;
    line-height: 30px !important;
  }

  .arco-picker-week-list-item {
    width: 30px !important;
    font-size: 13px !important;
  }

  .arco-picker-time-panel {
    border-top: 1px solid var(--color-border) !important;
    border-left: none !important;
  }

  .arco-timepicker-panel {
    box-sizing: border-box !important;
    display: flex !important;
    width: 100% !important;
    min-width: unset !important;
  }

  .arco-timepicker-list {
    flex: 1 !important;
    width: 33.33% !important;
    padding: 0 !important;
    margin: 0 !important;
  }

  .arco-timepicker-panel-column {
    height: 140px !important;
  }

  .arco-timepicker-cell {
    justify-content: center !important;
    height: 30px !important;
    padding: 0 !important;
    font-size: 13px !important;
    line-height: 30px !important;
    text-align: center !important;
  }
}
</style>
