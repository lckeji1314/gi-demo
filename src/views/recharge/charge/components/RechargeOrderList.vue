<template>
  <section class="recharge-orders" aria-labelledby="recharge-orders-title" :aria-busy="loading">
    <div class="orders-header">
      <h2 id="recharge-orders-title">我的充值订单</h2>
      <a-tooltip content="刷新订单">
        <a-button aria-label="刷新订单" :loading="loading" @click="refresh()">
          <template #icon><IconRefresh /></template>
        </a-button>
      </a-tooltip>
    </div>
    <a-alert v-if="loadFailed" type="error" class="orders-error">订单加载失败，请刷新重试</a-alert>
    <a-table
      row-key="out_trade_no"
      :columns="columns"
      :data="orders"
      :loading="loading"
      :pagination="false"
      :scroll="{ x: 1060 }"
      :bordered="false"
      size="medium"
    >
      <template #type="{ record }">{{ paymentLabels[record.type] || record.type }}</template>
      <template #money="{ record }">{{ Number(record.money).toFixed(2) }} 元</template>
      <template #paid_at="{ record }">{{ record.paid_at || '--' }}</template>
      <template #status="{ record }">
        <a-tag :color="record.status === 1 ? 'green' : record.status === 0 ? 'orange' : 'gray'">
          {{ statusLabel(record) }}
        </a-tag>
      </template>
      <template #actions="{ record }">
        <a-button
          v-if="record.can_repair && record.status === 0 && record.type.toLowerCase() !== 'usdt'"
          type="text"
          size="small"
          :loading="repairing.has(record.out_trade_no)"
          @click="repair(record)"
        >
          <template #icon><IconSync /></template>
          补单
        </a-button>
        <span v-else class="no-action">--</span>
      </template>
      <template #empty><a-empty description="暂无充值订单" /></template>
    </a-table>
    <div class="orders-pagination">
      <a-pagination
        :current="page"
        :page-size="pageSize"
        :total="total"
        :page-size-options="[10, 20, 50]"
        show-total
        show-page-size
        :simple="isMobile"
        @change="changePage"
        @page-size-change="changePageSize"
      />
    </div>
  </section>
</template>

<script setup lang="ts">
import type { TableColumnData } from '@arco-design/web-vue'
import type { RechargeOrder } from '@/apis/recharge'
import { Message } from '@arco-design/web-vue'
import { IconRefresh, IconSync } from '@arco-design/web-vue/es/icon'
import { useMediaQuery } from '@vueuse/core'
import { onMounted, ref } from 'vue'
import { getRechargeOrders, repairRechargeOrder } from '@/apis/recharge'

const emit = defineEmits<{ paid: [] }>()
const isMobile = useMediaQuery('(max-width: 640px)')
const orders = ref<RechargeOrder[]>([])
const loading = ref(false)
const loadFailed = ref(false)
const repairing = ref(new Set<string>())
const page = ref(1)
const pageSize = ref(10)
const total = ref(0)
let requestSequence = 0

const columns: TableColumnData[] = [
  { title: '系统订单号', dataIndex: 'out_trade_no', width: 230 },
  { title: '类型', slotName: 'type', width: 100 },
  { title: '金额', slotName: 'money', width: 120, align: 'right' },
  { title: '创建时间', dataIndex: 'created_at', width: 180 },
  { title: '支付时间', slotName: 'paid_at', width: 180 },
  { title: '支付状态', slotName: 'status', width: 140 },
  { title: '操作', slotName: 'actions', width: 110, fixed: 'right', align: 'center' }
]
const paymentLabels: Record<string, string> = {
  alipay: '支付宝',
  wxpay: '微信支付',
  wechat: '微信支付',
  qqpay: 'QQ钱包',
  qq: 'QQ钱包',
  usdt: 'USDT'
}

const statusLabel = (order: RechargeOrder) => {
  if (order.status === 1) return '已支付'
  if (order.status === 0) return '待支付'
  if (order.status === 2) return order.type.toLowerCase() === 'usdt' ? '已过期' : '已关闭'
  return '异常'
}

const refresh = async (resetPage = false) => {
  if (resetPage) page.value = 1
  const sequence = ++requestSequence
  loading.value = true
  loadFailed.value = false
  try {
    const res = await getRechargeOrders({ page: page.value, pageSize: pageSize.value })
    if (sequence !== requestSequence) return
    orders.value = res.data.records
    total.value = res.data.total
  } catch {
    if (sequence === requestSequence) loadFailed.value = true
  } finally {
    if (sequence === requestSequence) loading.value = false
  }
}

const changePage = (value: number) => {
  page.value = value
  refresh()
}

const changePageSize = (value: number) => {
  pageSize.value = value
  refresh(true)
}

const repair = async (order: RechargeOrder) => {
  if (!order.can_repair || order.status !== 0 || order.type.toLowerCase() === 'usdt' || repairing.value.has(order.out_trade_no)) return
  repairing.value.add(order.out_trade_no)
  try {
    const res = await repairRechargeOrder(order.out_trade_no)
    if (res.data.paid) {
      Message.success(res.message || '订单已到账')
      emit('paid')
    }
  } catch {
    // The shared HTTP interceptor displays the server's error message.
  } finally {
    await refresh()
    repairing.value.delete(order.out_trade_no)
  }
}

onMounted(() => refresh())
defineExpose({ refresh })
</script>

<style scoped lang="scss">
.recharge-orders {
  min-width: 0;
  margin-top: 24px;
  padding: 20px;
  background: var(--color-bg-2);
}

.orders-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;

  h2 {
    margin: 0;
    font-size: 16px;
    font-weight: 500;
    color: var(--color-text-1);
  }
}

.orders-error {
  margin-bottom: 12px;
}

.orders-pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}

.no-action {
  color: var(--color-text-3);
}

@media (width <= 640px) {
  .recharge-orders {
    margin-top: 8px;
    padding: 12px;
  }
}
</style>
