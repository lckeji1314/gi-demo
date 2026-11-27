<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <a-input v-model="filters.out_trade_no" placeholder="订单号" allow-clear class="gi-filter-item" @press-enter="search" />
      <a-input v-model="filters.uid" placeholder="用户ID" allow-clear class="gi-filter-item" @press-enter="search" />
      <a-select v-model="filters.type" placeholder="支付类型" allow-clear class="gi-filter-item">
        <a-option value="alipay">支付宝</a-option>
        <a-option value="wxpay">微信</a-option>
        <a-option value="qqpay">QQ支付</a-option>
      </a-select>
      <a-select v-model="filters.status" placeholder="状态" allow-clear class="gi-filter-item">
        <a-option value="0">待支付</a-option>
        <a-option value="1">已支付</a-option>
        <a-option value="2">回调失败</a-option>
      </a-select>

      <template #operations>
        <a-button v-throttle-click type="primary" @click="search">搜索</a-button>
        <a-button v-throttle-click @click="resetSearch">重置</a-button>
      </template>
    </GiFilterBar>

    <!-- 表格区域 -->
    <GiTable
      class="gi_table"
      :columns="columns"
      :data="tableData"
      :loading="loading"
      :pagination="pagination"
      :scroll="tableScroll" :virtual-list-props="virtualProps"
      row-key="id"
      @refresh="search"
    >
      <template #status="{ record }">
        <a-tag :color="getStatusColor(record.status)">
          {{ getStatusText(record.status) }}
        </a-tag>
        <a-tag v-if="record.status === 1 && Number(record.bonus_amount) > 0" color="green" size="small">
          赠送{{ record.bonus_amount }}元
        </a-tag>
      </template>
      <template #type="{ record }">
        {{ getTypeText(record.type) }}
      </template>
      <template #money="{ record }">
        <span style=" font-weight: 600;color: rgb(var(--primary-6));">
          {{ Number(record.money).toFixed(2) }}元
        </span>
      </template>
      <template #bonus_amount="{ record }">
        <span v-if="Number(record.bonus_amount) > 0" style="color: rgb(var(--success-6));">
          +{{ Number(record.bonus_amount).toFixed(2) }}元
        </span>
        <span v-else>-</span>
      </template>
      <template #created_at="{ record }">
        {{ formatDate(record.created_at) }}
      </template>
      <template #paid_at="{ record }">
        {{ formatDate(record.paid_at) }}
      </template>
      <template #actions="{ record }">
        <a-button
          type="primary"
          size="mini"
          :loading="callbackLoading[record.out_trade_no]"
          :disabled="record.status === 1"
          @click="handleCallback(record)"
        >
          {{ record.status === 1 ? '已到账' : '手动到账' }}
        </a-button>
      </template>
    </GiTable>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { RechargeLogItem } from '@/apis/system/recharge-log'
import { Message, Modal } from '@arco-design/web-vue'
import { computed, reactive, ref } from 'vue'
import { getRechargeLogList, manualRechargeCallback } from '@/apis/system/recharge-log'
import type { TableColumnData } from '@arco-design/web-vue'
import { useTable, useTableVirtual } from '@/hooks'

defineOptions({ name: 'SystemRechargeLog' })

const { tableScroll, virtualProps } = useTableVirtual(1100)

// 搜索条件
const filters = reactive({
  out_trade_no: '',
  uid: '',
  type: '',
  status: ''
})

// 表格列定义
const columns: TableColumnData[] = [
  { title: '订单号', dataIndex: 'out_trade_no', width: 200, ellipsis: true },
  { title: '用户ID', dataIndex: 'uid', width: 90, align: 'center' },
  { title: '用户姓名', dataIndex: 'name', width: 100 },
  { title: '充值金额', dataIndex: 'money', width: 110, slotName: 'money' },
  { title: '赠送金额', dataIndex: 'bonus_amount', width: 100, slotName: 'bonus_amount' },
  { title: '支付类型', dataIndex: 'type', width: 100, slotName: 'type' },
  { title: '状态', dataIndex: 'status', width: 120, slotName: 'status' },
  { title: '交易号', dataIndex: 'trade_no', width: 180, ellipsis: true },
  { title: '规则描述', dataIndex: 'rule_desc', width: 150, ellipsis: true },
  { title: '创建时间', dataIndex: 'created_at', width: 170, slotName: 'created_at' },
  { title: '支付时间', dataIndex: 'paid_at', width: 170, slotName: 'paid_at' },
  { title: '操作', dataIndex: 'actions', width: 100, align: 'center', slotName: 'actions' }
]

// 回调loading状态
const callbackLoading = ref<Record<string, boolean>>({})

// 查询参数
const queryParams = computed(() => ({
  out_trade_no: filters.out_trade_no || undefined,
  uid: filters.uid || undefined,
  type: filters.type || undefined,
  status: filters.status || undefined
}))

// 使用 useTable 管理表格和分页
const { loading, tableData, pagination, search } = useTable(
  (p) => getRechargeLogList({ ...queryParams.value, page: p.page, page_size: p.pageSize }),
  { immediate: true, rowKey: 'id' }
)

// 重置搜索条件
const resetSearch = () => {
  filters.out_trade_no = ''
  filters.uid = ''
  filters.type = ''
  filters.status = ''
  search()
}

// 获取状态颜色
const getStatusColor = (status: number) => {
  const colorMap: Record<number, string> = {
    0: 'gray',
    1: 'green',
    2: 'red'
  }
  return colorMap[status] || 'gray'
}

// 获取状态文本
const getStatusText = (status: number) => {
  const textMap: Record<number, string> = {
    0: '待支付',
    1: '已支付',
    2: '回调失败'
  }
  return textMap[status] || '未知'
}

// 获取支付类型文本
const getTypeText = (type: string) => {
  const textMap: Record<string, string> = {
    alipay: '支付宝',
    wxpay: '微信',
    qqpay: 'QQ支付'
  }
  return textMap[type] || type
}

// 格式化日期
const formatDate = (dateStr: string) => {
  if (!dateStr) return '-'
  try {
    const d = new Date(dateStr)
    return Number.isNaN(d.getTime())
      ? dateStr
      : d.toLocaleString('zh-CN', {
          year: 'numeric',
          month: '2-digit',
          day: '2-digit',
          hour: '2-digit',
          minute: '2-digit',
          second: '2-digit',
          hour12: false
        }).replace(/\//g, '-')
  } catch {
    return dateStr
  }
}

// 回调到账
const handleCallback = async (record: RechargeLogItem) => {
  if (record.status === 1) {
    Message.warning('该订单已支付')
    return
  }

  Modal.warning({
    title: '确认充值',
    content: `确定要给用户 ${record.uid} 手动充值 ${record.money}元 吗？`,
    okText: '确认充值',
    cancelText: '取消',
    onOk: async () => {
      callbackLoading.value[record.out_trade_no] = true
      try {
        const res = await manualRechargeCallback(record.out_trade_no)
        Message.success(res.message || '充值成功')
        search()
      } catch (err: any) {
        console.error('充值失败', err)
      } finally {
        callbackLoading.value[record.out_trade_no] = false
      }
    }
  })
}
</script>
