<template>
  <GiTable
    class="gi_table"
    row-key="id"
    :data="safeTableData"
    :loading="loading"
    :scroll="tableScroll" :virtual-list-props="virtualProps"
    :pagination="pagination"
    @page-change="(p) => emit('page-change', p)"
    @refresh="emit('refresh')"
  >
    <template #columns>
      <a-table-column title="ID" data-index="id" :width="80" align="center" />
      <a-table-column v-if="isAdmin" title="UID" data-index="uid" :width="80" align="center" />

      <a-table-column title="平台" :width="160" align="center">
        <template #cell="{ record }">
          <a-tag
            class="platform-tag"
            :color="getPlatformColor(record.platform, whaleList)"
            :title="getPlatformName(record.platform, whaleList)"
          >
            {{ getPlatformName(record.platform, whaleList) }}
          </a-tag>
        </template>
      </a-table-column>

      <a-table-column title="账号信息" :width="180" :ellipsis="true">
        <template #cell="{ record }">
          <a-tooltip :content="`账号: ${getWhaleAccount(record)}\n密码: ${record.pass || '-'}`">
            <div style="font-weight: 500;">{{ getWhaleAccount(record) }}</div>
            <div v-if="record.pass" style="font-weight: 500;">
              {{ record.pass }}
            </div>
          </a-tooltip>
        </template>
      </a-table-column>

      <a-table-column title="学校" :width="200" :ellipsis="true">
        <template #cell="{ record }">
          <a-tooltip :content="getWhaleSchool(record)">
            <span>{{ getWhaleSchool(record) }}</span>
          </a-tooltip>
        </template>
      </a-table-column>

      <a-table-column title="类型" :width="90" align="center">
        <template #cell="{ record }">
          <a-tag :color="getRunTypeColor(record.run_type, record.platform)">
            {{ getWhaleRunTypeText(record) }}
          </a-tag>
        </template>
      </a-table-column>

      <a-table-column title="信息" :width="200">
        <template #cell="{ record }">
          <div class="whale-info-cell">
            <template v-for="(seg, idx) in getWhaleInfoSegments(record)" :key="idx">
              <a-tag v-if="seg.strong" size="small" :color="seg.color || 'orange'">{{ seg.text }}</a-tag>
              <span v-else>{{ seg.text }}</span>
            </template>
          </div>
        </template>
      </a-table-column>

      <a-table-column title="次数" data-index="num" :width="80" align="center" />

      <a-table-column title="价格" :width="90" align="center">
        <template #cell="{ record }">
          <div style=" font-weight: 600;color: #f53f3f;">¥{{ record.price || 0 }}</div>
        </template>
      </a-table-column>

      <a-table-column title="订单状态" :width="100" align="center">
        <template #cell="{ record }">
          <a-tag :color="getOrderStatusColor(record.status_display)">
            {{ ORDER_STATUS_LABEL[record.status_display] || record.status_display || '-' }}
          </a-tag>
        </template>
      </a-table-column>

      <a-table-column title="跑步状态" :width="90" align="center">
        <template #cell="{ record }">
          <a-switch
            v-model="record.pause"
            :checked-value="1"
            :unchecked-value="0"
            @change="(val: any) => changePause(record, val)"
          />
        </template>
      </a-table-column>

      <a-table-column title="下单时间" :width="170" align="center">
        <template #cell="{ record }">{{ formatDate(record.addtime) }}</template>
      </a-table-column>

      <a-table-column title="操作" :width="120" align="center" fixed="right">
        <template #cell="{ record }">
          <a-dropdown trigger="click" @select="(val) => handleMenu(val as string, record)">
            <a-button v-throttle-click type="primary" size="small">
              操作<IconDown style="margin-left: 4px;" />
            </a-button>
            <template #content>
              <a-doption value="detail">任务详情</a-doption>
              <a-doption v-if="record.status_display === 'NORMAL'" value="edit">编辑订单</a-doption>
              <a-doption v-if="record.status_display === 'FAIL'" value="fast_delay">一键延期</a-doption>
              <a-doption v-if="record.status_display !== 'END' && record.status_display !== 'REFUND'" value="sync">同步进度</a-doption>
              <a-doption v-if="record.status_display !== 'END' && record.status_display !== 'REFUND'" value="feedback">工单反馈</a-doption>
              <a-doption v-if="record.status_display !== 'END' && record.status_display !== 'REFUND'" value="refund" style="color: rgb(var(--danger-6))">申请退款</a-doption>
            </template>
          </a-dropdown>
        </template>
      </a-table-column>
    </template>
  </GiTable>
</template>

<script setup lang="ts">
import { Message, Modal } from '@arco-design/web-vue'
import { IconDown } from '@arco-design/web-vue/es/icon'
import { computed } from 'vue'
import { useTableVirtual } from '@/hooks'
import http from '@/utils/http'
import { formatDate, getOrderStatusColor, getPlatformColor, getPlatformName, getRunTypeColor, getWhaleAccount, getWhaleInfoSegments, getWhaleRunTypeText, getWhaleSchool, ORDER_STATUS_LABEL } from '../utils'

interface Props {
  tableData?: any[] | null
  loading?: boolean
  pagination?: any
  isAdmin?: boolean
  whaleList?: any[]
}

defineOptions({ name: 'WhaleTable' })

const props = withDefaults(defineProps<Props>(), {
  tableData: null,
  loading: false,
  pagination: () => ({}),
  isAdmin: false,
  whaleList: () => []
})

const emit = defineEmits<{
  (e: 'refresh'): void
  (e: 'open-edit', record: any): void
  (e: 'open-task-detail', record: any): void
  (e: 'open-feedback', record: any): void
  (e: 'page-change', page: number): void
}>()

const { tableScroll, virtualProps } = useTableVirtual(1300)

const safeTableData = computed(() => {
  if (Array.isArray(props.tableData)) return props.tableData
  return []
})

// ========================
// API 操作（统一 /whale 前缀）
// ========================
// 变更跑步状态
const changePause = async (record: any, val: any) => {
  try {
    const res: any = await http.post('/whale/change_status', {
      agg_order_id: record.agg_order_id,
      pause: val === 0
    })
    Message.success(res.message || '状态修改成功')
  } catch {
    // revert optimistic update via emit instead of mutating prop directly
    emit('refresh')
  }
}

// 快捷菜单
const handleMenu = (type: string, record: any) => {
  if (type === 'detail') {
    emit('open-task-detail', record)
  } else if (type === 'edit') {
    emit('open-edit', record)
  } else if (type === 'sync') {
    Modal.confirm({
      title: '同步订单',
      content: '确认同步该订单的最新状态吗？',
      onOk: async () => {
        try {
          const res: any = await http.post('/whale/sync_order', { agg_order_id: record.agg_order_id })
          Message.success(res.message || '同步成功')
          emit('refresh')
        } catch { /* 响应拦截器已统一处理错误消息 */ }
      }
    })
  } else if (type === 'fast_delay') {
    Modal.confirm({
      title: '一键延期',
      content: '确认要对该订单进行一键延期吗？',
      onOk: async () => {
        try {
          const res: any = await http.post(`/whale/${record.platform}/fast_delay`, { agg_order_id: record.agg_order_id })
          Message.success(res.message || '延期成功')
          emit('refresh')
        } catch { /* 响应拦截器已统一处理错误消息 */ }
      }
    })
  } else if (type === 'refund') {
    Modal.confirm({
      title: '申请退款',
      content: '您确认要申请退款吗？退款后状态不可逆！',
      onOk: async () => {
        try {
          const res: any = await http.post(`/whale/${record.platform}/refund`, { id: record.id, agg_order_id: record.agg_order_id })
          Message.success(res.message || '退款成功')
          emit('refresh')
        } catch { /* 响应拦截器已统一处理错误消息 */ }
      }
    })
  } else if (type === 'feedback') {
    emit('open-feedback', record)
  }
}
</script>

<style scoped>
.platform-tag {
  max-width: 100%;
  white-space: nowrap;
}

.whale-info-cell {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  align-items: center;
  line-height: 1.6;
}
</style>
