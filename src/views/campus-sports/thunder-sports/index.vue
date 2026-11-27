<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <template #actions>
        <a-button v-throttle-click type="primary" @click="TdAddOrderModalRef?.add()">
          <template #icon><IconPlus /></template>添加订单
        </a-button>
        <a-button v-throttle-click type="outline" status="success" @click="toolsDrawerVisible = true">
          <template #icon><IconTool /></template>工具箱
        </a-button>
      </template>

      <a-select v-model="searchPlatform" placeholder="选择平台" allow-clear class="gi-filter-item">
        <a-option value="1" label="步道乐跑" />
        <a-option value="2" label="步道人脸跑" />
        <a-option value="3" label="步道自由跑" />
        <a-option value="4" label="乐健体育" />
        <a-option value="5" label="步道无感抓拍" />
        <a-option value="6" label="步道微信小程序" />
      </a-select>

      <a-select v-model="searchStatus" placeholder="订单状态" allow-clear class="gi-filter-item status-select">
        <a-option value="-2" label="运行异常" />
        <a-option value="1" label="正常" />
        <a-option value="-1" label="授权过期" />
        <a-option value="0" label="待运行" />
        <a-option value="2" label="已完成" />
      </a-select>

      <a-input-group class="gi-filter-item search-input-group">
        <a-select v-model="searchType" placeholder="类型" style="width:100px">
          <a-option value="id" label="订单ID" />
          <a-option value="user_uid" label="账号" />
          <a-option value="zone_name" label="跑区" />
          <a-option v-if="isAdmin" value="user_id" label="UID" />
        </a-select>
        <a-input v-model="searchValue" placeholder="输入搜索内容" allow-clear @press-enter="search" />
      </a-input-group>

      <template #operations>
        <a-button v-throttle-click type="primary" @click="search">搜索</a-button>
        <a-button v-throttle-click @click="resetSearch">重置</a-button>
      </template>
    </GiFilterBar>

    <GiTable class="gi_table" row-key="id" :data="tableData" :loading="loading" :scroll="tableScroll" :virtual-list-props="virtualProps" :pagination="pagination" @page-change="(p) => pagination.current = p" @refresh="search">
      <template #columns>
        <a-table-column title="ID" data-index="id" :width="80" align="center" />
        <a-table-column v-if="isAdmin" title="UID" data-index="user_id" :width="80" align="center" />
        <a-table-column title="平台" :width="110" align="center">
          <template #cell="{ record }">
            <a-tag v-if="record.platform_id === 1" color="green">步道乐跑</a-tag>
            <a-tag v-else-if="record.platform_id === 2" color="cyan">步道人脸跑</a-tag>
            <a-tag v-else-if="record.platform_id === 3" color="orange">步道自由跑</a-tag>
            <a-tag v-else-if="record.platform_id === 4" color="arcoblue">乐健体育</a-tag>
            <a-tag v-else-if="record.platform_id === 5" color="purple">步道无感抓拍</a-tag>
            <a-tag v-else-if="record.platform_id === 6" color="magenta">步道微信小程序</a-tag>
            <a-tag v-else color="gray">未知</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="账号" data-index="user_uid" :width="140" align="center">
          <template #cell="{ record }">
            <a-tooltip :content="record.user_uid"><span>{{ record.user_uid }}</span></a-tooltip>
          </template>
        </a-table-column>
        <a-table-column title="跑区" :width="200" :ellipsis="true">
          <template #cell="{ record }">
            <a-tooltip :content="record.zone_name || '-'"><div class="cell-main">{{ record.zone_name || '-' }}</div></a-tooltip>
          </template>
        </a-table-column>
        <a-table-column title="跑步指标" :width="110" align="center">
          <template #cell="{ record }">
            <div class="cell-main">{{ record.run_distance }} KM/次</div>
            <div class="cell-sub">共 {{ record.run_count }} 次</div>
          </template>
        </a-table-column>
        <a-table-column title="订单状态" :width="100" align="center">
          <template #cell="{ record }">
            <a-tag v-if="record.order_status === -2" color="red">运行异常</a-tag>
            <a-tag v-else-if="record.order_status === -1" color="orange">授权过期</a-tag>
            <a-tag v-else-if="record.order_status === 0" color="blue">待运行</a-tag>
            <a-tag v-else-if="record.order_status === 1" color="green">正常</a-tag>
            <a-tag v-else-if="record.order_status === 2" color="arcoblue">已完成</a-tag>
            <a-tag v-else color="gray">未知</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="下单时间" data-index="create_time" :width="170" align="center" />
        <a-table-column title="操作" :width="110" align="center" fixed="right">
          <template #cell="{ record }">
            <a-dropdown trigger="click" @select="(val) => handleAction(val as string, record)">
              <a-button type="primary" size="small">操作<IconDown style="margin-left: 4px;" /></a-button>
              <template #content>
                <a-doption value="logs">查看日志</a-doption>
                <a-doption value="batch_time">批量修改</a-doption>
                <a-doption value="refund" style="color: rgb(var(--danger-6))">申请退款</a-doption>
                <a-doption value="auth_link">获取成绩</a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
    </GiTable>

    <TdToolsDrawer v-model:visible="toolsDrawerVisible" :list="leidianList" @add="TdAddOrderModalRef?.add($event)" />
    <TdAddOrderModal ref="TdAddOrderModalRef" :leidian-list="leidianList" @success="search" />
    <TdLogModal v-model:visible="logDialogVisible" :source-order-id="currentSourceOrderId" />
    <TdBatchEditTimeModal v-model:visible="batchEditVisible" :source-order-id="currentSourceOrderId" @success="search" />
    <TdAuthLinkModal v-model:visible="authLinkVisible" :msg="authLinkMsg" />
  </GiPageLayout>
</template>

<script setup lang="ts">
import { Message, Modal } from '@arco-design/web-vue'
import { IconDown, IconPlus, IconTool } from '@arco-design/web-vue/es/icon'
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import { useTable, useTableVirtual } from '@/hooks'

import { hasPerm } from '@/utils/has'
import http from '@/utils/http'

defineOptions({ name: 'CampusSportsThunderSports' })

const TdToolsDrawer = defineAsyncComponent(() => import('./components/TdToolsDrawer.vue'))
const TdAddOrderModal = defineAsyncComponent(() => import('./components/TdAddOrderModal.vue'))
const TdLogModal = defineAsyncComponent(() => import('./components/TdLogModal.vue'))
const TdBatchEditTimeModal = defineAsyncComponent(() => import('./components/TdBatchEditTimeModal.vue'))
const TdAuthLinkModal = defineAsyncComponent(() => import('./components/TdAuthLinkModal.vue'))

const isAdmin = ref(false)
const { tableScroll, virtualProps } = useTableVirtual(1100)

// 配置
const leidianList = ref<any[]>([])
const loadSysConfig = async () => {
  try {
    const res: any = await http.get('/thunder/config')
    if (res.success && res.data) leidianList.value = res.data.leidianList || []
  } catch { /* 拦截器处理 */ }
}

// 搜索
const searchPlatform = ref('')
const searchStatus = ref('')
const searchType = ref('id')
const searchValue = ref('')
const queryParams = computed(() => {
  const params: Record<string, any> = {}
  const typeMap: Record<string, string> = { id: 'id', user_uid: 'uid', user_id: 'user_id', zone_name: 'zone_name' }
  if (searchValue.value) params[typeMap[searchType.value] || searchType.value] = searchValue.value
  if (searchPlatform.value) params.platform_id = searchPlatform.value
  if (searchStatus.value) params.status = searchStatus.value
  return params
})

const { loading, tableData, pagination, search } = useTable(
  (p) => http.get('/thunder/order/list', { ...queryParams.value, ...p }),
  { immediate: true, rowKey: 'id' }
)

const resetSearch = () => {
  searchPlatform.value = ''
  searchStatus.value = ''
  searchType.value = 'id'
  searchValue.value = ''
  search()
}

// 弹窗状态
const toolsDrawerVisible = ref(false)
const TdAddOrderModalRef = ref<InstanceType<typeof TdAddOrderModal> | null>(null)
const logDialogVisible = ref(false)
const batchEditVisible = ref(false)
const authLinkVisible = ref(false)
const currentSourceOrderId = ref('')
const authLinkMsg = ref('')
const refundPending = ref<Record<string, boolean>>({})

const getAuthLink = async (record: any) => {
  try {
    const res: any = await http.post('/thunder/order/auth_link', { order_id: record.source_order_id })
    if (res.success && res.data) {
      authLinkMsg.value = res.data.msg || res.data
      authLinkVisible.value = true
    }
  } catch { /* 拦截器处理 */ }
}

const handleRefund = (record: any) => {
  const orderId = String(record.source_order_id)
  if (refundPending.value[orderId]) return Message.info('退款正在处理中，请稍候')
  Modal.confirm({
    title: '申请退款',
    content: '您确认要退款该订单吗？退款后状态不可逆！',
    onOk: async () => {
      try {
        refundPending.value[orderId] = true
        const res: any = await http.post('/thunder/order/refund', { order_id: orderId })
        Message.success(res.message || '退款成功')
        search()
      } catch { /* 拦截器处理 */ } finally { refundPending.value[orderId] = false }
    }
  })
}

// 操作
const handleAction = (type: string, record: any) => {
  if (type === 'logs') {
    currentSourceOrderId.value = record.source_order_id
    logDialogVisible.value = true
  } else if (type === 'batch_time') {
    currentSourceOrderId.value = record.source_order_id
    batchEditVisible.value = true
  } else if (type === 'auth_link') {
    getAuthLink(record)
  } else if (type === 'refund') {
    handleRefund(record)
  }
}

onMounted(() => {
  isAdmin.value = hasPerm('sports:thunder:admin')
  loadSysConfig()
})
</script>

<style scoped>
/* 操作栏/筛选栏布局与响应式已收敛到 GiFilterBar 组件，此处仅保留本页特有样式 */
.cell-main { font-weight: 500; line-height: 1.3; color: var(--color-text-1); }
.cell-sub { font-size: 12px; line-height: 1.3; color: var(--color-text-3); }
</style>
