<template>
  <GiPageLayout margin class="ticket-page">
    <GiFilterBar class="ticket-filters">
      <div class="gi-filter-item ticket-filter ticket-filter--status">
        <span id="ticket-status-label" class="ticket-filter__label">工单状态</span>
        <a-select v-model="queryParams.status" aria-labelledby="ticket-status-label" placeholder="全部状态" allow-clear>
          <a-option value="">全部状态</a-option>
          <a-option value="0">待回复</a-option>
          <a-option value="1">已回复</a-option>
        </a-select>
      </div>
      <div class="gi-filter-item ticket-filter ticket-filter--keyword">
        <label for="ticket-keyword" class="ticket-filter__label">关键词</label>
        <a-input
          v-model="queryParams.keyword"
          :input-attrs="{ id: 'ticket-keyword' }"
          placeholder="搜索标题、订单号或内容"
          allow-clear
          @press-enter="doSearch"
        >
          <template #prefix><IconSearch aria-hidden="true" /></template>
        </a-input>
      </div>
      <template #operations>
        <a-button v-throttle-click type="primary" :loading="loading" @click="doSearch">搜索</a-button>
        <a-button v-throttle-click @click="reset">重置</a-button>
      </template>
    </GiFilterBar>

    <div v-if="selectedKeys.length" class="ticket-selection">
      <span>已选择 <strong>{{ selectedKeys.length }}</strong> 条工单</span>
      <a-space>
        <a-button type="text" @click="selectedKeys = []">取消选择</a-button>
        <a-button v-throttle-click status="danger" @click="handleBatchDelete">
          <template #icon><IconDelete aria-hidden="true" /></template>
          批量删除
        </a-button>
      </a-space>
    </div>

    <GiTable
      v-model:selected-keys="selectedKeys"
      class="ticket-table"
      row-key="id"
      :data="tableData"
      :pagination="pagination"
      :loading="loading"
      :scroll="tableScroll"
      :virtual-list-props="virtualProps"
      :row-selection="{ type: 'checkbox', showCheckedAll: true }"
      @refresh="refresh"
    >
      <template #columns>
        <a-table-column title="订单号" data-index="order_id" :width="180" ellipsis tooltip>
          <template #cell="{ record }"><span class="ticket-mono">{{ record.order_id || '—' }}</span></template>
        </a-table-column>
        <a-table-column title="订单信息" data-index="order_info" :width="340">
          <template #cell="{ record }">
            <dl class="ticket-order-info">
              <div><dt>账号</dt><dd :title="record.account" class="ticket-mono">{{ record.account || '—' }}</dd></div>
              <div><dt>密码</dt><dd :title="record.password" class="ticket-mono">{{ record.password || '—' }}</dd></div>
              <div><dt>课程</dt><dd :title="record.course_name">{{ record.course_name || '—' }}</dd></div>
            </dl>
          </template>
        </a-table-column>
        <a-table-column title="工单标题" data-index="title" :width="200" ellipsis tooltip />
        <a-table-column title="工单状态" data-index="status" :width="100" align="center">
          <template #cell="{ record }">
            <a-tag :color="record.status === 0 ? 'orange' : 'green'" class="ticket-status">
              <template #icon>
                <IconClockCircle v-if="record.status === 0" aria-hidden="true" />
                <IconCheckCircle v-else aria-hidden="true" />
              </template>
              {{ record.status === 0 ? '待回复' : '已回复' }}
            </a-tag>
          </template>
        </a-table-column>
        <a-table-column v-if="isAdmin" title="UID" data-index="uid" :width="90" align="center" />
        <a-table-column v-if="isAdmin" title="源台ID" data-index="super_order_id" :width="160" ellipsis tooltip>
          <template #cell="{ record }"><span class="ticket-mono">{{ record.super_order_id || '—' }}</span></template>
        </a-table-column>
        <a-table-column title="提交时间" data-index="created_at" :width="180" align="center" />
        <a-table-column title="操作" :width="100" :fixed="fixed" align="center">
          <template #cell="{ record }">
            <a-dropdown trigger="click">
              <a-button type="primary" size="mini">操作 <IconDown aria-hidden="true" /></a-button>
              <template #content>
                <a-doption v-throttle-click @click="handleDetail(record)">
                  <IconEye aria-hidden="true" /> 详情
                </a-doption>
                <a-doption v-if="isAdmin" :disabled="!canOperateOrder(record)" @click="handleOrderAction(record, 'refund')">
                  <IconUndo aria-hidden="true" /> 退款
                </a-doption>
                <a-doption v-if="isAdmin" :disabled="!canOperateOrder(record)" @click="handleOrderAction(record, 'refresh')">
                  <IconRefresh aria-hidden="true" /> 补刷
                </a-doption>
                <a-doption v-throttle-click @click="onDelete(record.id)">
                  <IconDelete aria-hidden="true" /> 删除
                </a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
      <template #empty>
        <a-empty description="暂无工单反馈">
          <template #image><IconMessage /></template>
        </a-empty>
      </template>
    </GiTable>

    <TicketDetailModal
      v-model:visible="detailVisible"
      :record="currentRecord"
      :is-admin="isAdmin"
      :refund-disabled="!currentRecord || !canOperateOrder(currentRecord)"
      :refresh-disabled="!currentRecord || !canOperateOrder(currentRecord)"
      @order-action="(action) => currentRecord && handleOrderAction(currentRecord, action)"
      @replied="refresh"
    />
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { TicketItem, TicketListParams } from '@/apis/extras'
import { Message, Modal } from '@arco-design/web-vue'
import { IconCheckCircle, IconClockCircle, IconDelete, IconDown, IconEye, IconMessage, IconRefresh, IconSearch, IconUndo } from '@arco-design/web-vue/es/icon'
import { computed, reactive, ref } from 'vue'
import { deleteTicket, getTicketList, replyTicket } from '@/apis/extras'
import { batchRefundOrder, refreshOrder } from '@/apis/order/list'
import { useTable, useTableVirtual } from '@/hooks'
import { hasRole } from '@/utils/has'
import TicketDetailModal from './components/TicketDetailModal.vue'

defineOptions({ name: 'ExtrasTicket' })

const { tableScroll, virtualProps: baseVirtualProps } = useTableVirtual(1190)
const virtualProps = computed(() => ({ ...baseVirtualProps.value, estimatedSize: 88 }))
const isAdmin = computed(() => hasRole('role_admin'))
const queryParams = reactive<TicketListParams>({ status: '', keyword: '' })
const detailVisible = ref(false)
const currentTicketId = ref('')
const orderActionLoading = ref(false)

const { loading, tableData, pagination, selectedKeys, search: doSearch, refresh, getTableData, handleDelete, fixed } = useTable<TicketItem>(
  (p) => {
    const params: TicketListParams = { ...queryParams, ...p }
    if (params.status === '') delete params.status
    if (!params.keyword) delete params.keyword
    return getTicketList(params)
  },
  { immediate: true, rowKey: 'id' }
)
const currentRecord = computed(() => tableData.value.find((record) => record.id === currentTicketId.value) || null)

const reset = () => {
  queryParams.status = ''
  queryParams.keyword = ''
  doSearch()
}

const handleDetail = (record: TicketItem) => {
  currentTicketId.value = record.id
  detailVisible.value = true
}

const canOperateOrder = (record: TicketItem) => isAdmin.value && record.order_exists && !orderActionLoading.value
  && record.order_status !== '已退款'

const handleOrderAction = (record: TicketItem, action: 'refund' | 'refresh') => {
  if (!canOperateOrder(record)) return
  const isRefund = action === 'refund'
  Modal.confirm({
    title: isRefund ? '确认退款' : '确认补刷',
    content: isRefund
      ? `确定退款订单 ${record.order_id} 吗？订单金额将退还至用户账户余额。`
      : `确定对订单 ${record.order_id} 执行补刷吗？`,
    okText: isRefund ? '退款' : '补刷',
    cancelText: '取消',
    okButtonProps: { status: isRefund ? 'danger' : 'normal' },
    maskClosable: false,
    onBeforeOk: async () => {
      if (!canOperateOrder(record)) return false
      orderActionLoading.value = true
      try {
        if (isRefund) {
          const res = await batchRefundOrder([record.order_id])
          const result = res.data.details[0]
          if (!result?.success) {
            Message.error(result?.message || '退款失败')
            return false
          }
          let ticketReplied = false
          try {
            await replyTicket({ id: record.id, reply: '管理员已退款' }, { silent: true })
            record.answer = '管理员已退款'
            record.status = 1
            record.order_status = '已退款'
            ticketReplied = true
            Message.success('退款成功，工单已回复')
          } catch {
            Message.warning('订单已退款，但工单回复失败，请在详情中补充回复')
          }
          try {
            await getTableData()
            if (ticketReplied && queryParams.status === '0' && currentTicketId.value === record.id) detailVisible.value = false
          } catch {
            Message.warning('退款已完成，列表刷新失败，请手动刷新')
          }
          return true
        } else {
          const res = await refreshOrder(record.order_id)
          Message.success(res.message || '补刷成功')
        }
        await getTableData()
        return true
      } catch {
        return false
      } finally {
        orderActionLoading.value = false
      }
    }
  })
}

const onDelete = (id: string) => {
  Modal.confirm({
    title: '确认删除工单',
    content: '删除后将无法查看该工单的反馈和回复，确定删除吗？',
    okText: '删除',
    cancelText: '取消',
    okButtonProps: { status: 'danger' },
    onBeforeOk: () => handleDelete(() => deleteTicket({ ids: [id] }), { showModal: false })
  })
}

const handleBatchDelete = () => {
  if (!selectedKeys.value.length) return
  return handleDelete(() => deleteTicket({ ids: selectedKeys.value as string[] }), {
    title: '确认批量删除',
    content: `确定要删除选中的 ${selectedKeys.value.length} 条工单吗？删除后将无法恢复。`,
    successTip: '批量删除成功'
  })
}
</script>

<style lang="scss" scoped>
.ticket-page {
  min-width: 0;
}

.ticket-filters {
  flex-shrink: 0;

  :deep(.ticket-filter--status) {
    flex: 0 1 230px;
    max-width: 260px;
  }

  :deep(.ticket-filter--keyword) {
    flex: 1 1 320px;
    max-width: 460px;
  }
}

.ticket-filter {
  display: flex;
  gap: 12px;
  align-items: center;

  &__label {
    flex-shrink: 0;
    font-size: 13px;
    color: var(--color-text-2);
  }
}

.ticket-selection {
  display: flex;
  flex-shrink: 0;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  margin-bottom: $list-gap;
  background: var(--color-primary-light-1);
  border-radius: 8px;

  strong {
    color: rgb(var(--primary-6));
  }
}

.ticket-table {
  min-height: 240px;

  :deep(.arco-table-th) {
    color: var(--color-text-2);
    background: var(--color-fill-1);
  }

  // 深色填充色带透明度，固定列使用不透明底色，避免横向滚动时文字重叠。
  :deep(.arco-table .arco-table-th.arco-table-col-fixed-left),
  :deep(.arco-table .arco-table-td.arco-table-col-fixed-left),
  :deep(.arco-table .arco-table-th.arco-table-col-fixed-right),
  :deep(.arco-table .arco-table-td.arco-table-col-fixed-right) {
    background-color: var(--color-bg-2);
  }

  :deep(.arco-btn:focus-visible) {
    outline: 2px solid rgb(var(--primary-6));
    outline-offset: 2px;
  }
}

.ticket-mono {
  font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
  font-size: 13px;
}

.ticket-order-info {
  display: grid;
  gap: 2px;
  margin: 0;
  font-size: 13px;
  line-height: 1.6;

  > div {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr);
    gap: 8px;
  }

  dt {
    color: var(--color-text-2);
  }

  dd {
    min-width: 0;
    margin: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.ticket-status {
  border-radius: 6px;
}

@media (width <= 768px) {
  .ticket-filters {
    :deep(.ticket-filter) {
      max-width: none;
    }
  }

  .ticket-filter__label {
    width: 56px;
  }
}
</style>
