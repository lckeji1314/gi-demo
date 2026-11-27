<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <template #actions>
        <GiButton type="delete" :disabled="!selectedKeys.length" @click="onMulDelete"></GiButton>
      </template>

      <a-input
        v-model="queryParams.keyword"
        placeholder="学校 / 账号 / 科目"
        allow-clear
        class="gi-filter-item"
        @keyup.enter="search"
      >
        <template #prefix><icon-search /></template>
      </a-input>

      <template #operations>
        <GiButton type="search" @click="search"></GiButton>
        <GiButton type="reset" @click="reset"></GiButton>
      </template>
    </GiFilterBar>

    <GiTable
      v-model:selected-keys="selectedKeys"
      class="gi_table"
      row-key="oid"
      :loading="loading"
      :data="tableData"
      :pagination="pagination"
      :scroll="tableScroll" :virtual-list-props="virtualProps"
      :row-selection="{ type: 'checkbox', showCheckedAll: true }"
      @refresh="search"
    >
      <template #columns>
        <a-table-column v-if="isAdmin" title="UID" data-index="uid" :width="80" align="center" />
        <a-table-column title="平台" data-index="ptname" :width="120" ellipsis tooltip />
        <a-table-column title="学校" data-index="school" :width="180" ellipsis tooltip />
        <a-table-column title="账号" data-index="account" :width="140" ellipsis tooltip />
        <a-table-column title="密码" data-index="password" :width="120" ellipsis tooltip />
        <a-table-column title="科目" data-index="subject" :width="160" ellipsis tooltip />
        <a-table-column title="售价" :width="100" align="right">
          <template #cell="{ record }">
            <span class="price-text">¥{{ Number(record.price).toFixed(2) }}</span>
          </template>
        </a-table-column>
        <a-table-column title="创建时间" data-index="create_time" :width="170" align="center" />
        <a-table-column title="状态" data-index="status" :width="100" align="center">
          <template #cell="{ record }">
            <a-tag color="orange">{{ record.status || '待支付' }}</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="操作" :width="100" align="center" :fixed="fixed">
          <template #cell="{ record }">
            <a-dropdown trigger="click">
              <a-button type="primary" size="mini">
                操作 <IconDown />
              </a-button>
              <template #content>
                <a-doption v-throttle-click @click="onAudit(record)">
                  <IconCheck /> 通过
                </a-doption>
                <a-doption v-throttle-click @click="onDelete(record)">
                  <IconDelete /> 删除
                </a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
    </GiTable>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { UnpaidOrderItem } from '@/apis/mall/type'
import { Message, Modal } from '@arco-design/web-vue'
import { IconCheck, IconDelete, IconDown } from '@arco-design/web-vue/es/icon'
import { mallAPI } from '@/apis/mall'
import { useTable, useTableVirtual } from '@/hooks'

const { tableScroll, virtualProps } = useTableVirtual(1200)

defineOptions({ name: 'MallOrderList' })

// 从用户信息获取是否是管理员
const isAdmin = ref(true)

const queryParams = reactive({
  keyword: ''
})

const {
  loading,
  tableData,
  pagination,
  search,
  selectedKeys,
  handleDelete,
  fixed
} = useTable(
  (p) =>
    mallAPI.getUnpaidOrderList({
      keyword: queryParams.keyword || undefined,
      page: p.page,
      pageSize: p.pageSize
    }),
  {
    immediate: true,
    rowKey: 'oid',
    formatResult: (records: any[]) => records || []
  }
)

const reset = () => {
  queryParams.keyword = ''
  search()
}

const onDelete = (item: UnpaidOrderItem) => {
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除该订单「${item.oid}」吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: () => handleDelete(
      () => mallAPI.deleteUnpaidOrder({ oids: [item.oid] }),
      { showModal: false }
    )
  })
}

const onMulDelete = () => {
  if (!selectedKeys.value.length) return
  return handleDelete(
    () => mallAPI.deleteUnpaidOrder({ oids: selectedKeys.value as unknown as string[] }),
    {
      title: '确认删除',
      content: `确定要删除选中的 ${selectedKeys.value.length} 个订单吗？`,
      successTip: '批量删除成功！'
    }
  )
}

const onAudit = async (item: UnpaidOrderItem) => {
  Modal.confirm({
    title: '确认通过',
    content: `确定要通过该订单「${item.oid}」吗？将会扣除费用并设置下单成功！`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      try {
        await mallAPI.auditUnpaidOrder({ oids: [item.oid] })
        Message.success('审核通过')
        search()
      } catch {
        // 错误已在拦截器处理
      }
    }
  })
}
</script>

<style lang="scss" scoped>
.price-text {
  font-family: 'DIN Alternate', 'Helvetica Neue', Arial, sans-serif;
  font-size: 14px;
  font-weight: 700;
  color: rgb(var(--danger-6));
}
</style>
