<template>
  <GiPageLayout margin>
  <a-row justify="space-between">
      <a-space wrap>
        <GiButton type="add" @click="onAdd"></GiButton>
        <GiButton type="delete" @click="onMulDelete"></GiButton>
      </a-space>
      <a-space wrap>
        <a-input-group>
          <a-select v-model="queryParams.status" :options="statusOptions" placeholder="状态" allow-clear style="width:120px"></a-select>
          <a-input v-model="queryParams.name" placeholder="等级名称/等级" allow-clear style="width:250px"></a-input>
        </a-input-group>
        <GiButton type="search" @click="search"></GiButton>
        <GiButton type="reset" @click="reset"></GiButton>
      </a-space>
    </a-row>

    <GiTable class="gi_table" row-key="id" :data="roleListRef" :loading="loading"
      :scroll="tableScroll" :virtual-list-props="virtualProps" :pagination="pagination"
      :row-selection="{ type: 'checkbox', showCheckedAll: true }" :selected-keys="selectedKeys" @select="select"
      @select-all="selectAll" @refresh="search">
      <template #columns>
        <!-- selection checkbox column is provided by row-selection -->
        <a-table-column title="等级" data-index="addprice" :width="120" align="center">
          <template #cell="{ record }">{{ Number(record.addprice).toFixed(2) }}</template>
        </a-table-column>
        <a-table-column title="名称" data-index="name" :width="150" ellipsis tooltip></a-table-column>
        <a-table-column title="开通扣费金额" data-index="money" :width="160" align="center">
          <template #cell="{ record }">{{ record.addkf === 1 ? Number(record.money).toFixed(2) : '-' }}</template>
        </a-table-column>
        <a-table-column title="修改扣费开关" :width="120" align="center">
          <template #cell="{ record }">
            <GiCellStatus :status="record.xgkf"></GiCellStatus>
          </template>
        </a-table-column>
        <a-table-column title="排序" data-index="sort" :width="100" align="center"></a-table-column>
        <a-table-column title="状态" :width="100" align="center">
          <template #cell="{ record }">
            <GiCellStatus :status="record.status"></GiCellStatus>
          </template>
        </a-table-column>
        <a-table-column title="操作" :width="90" align="center" :fixed="fixed">
          <template #cell="{ record }">
            <a-dropdown trigger="click">
              <a-button type="primary" size="mini">
                操作 <IconDown />
              </a-button>
              <template #content>
                <a-doption v-throttle-click @click="onEdit(record)">
                  <IconEdit /> 编辑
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
  <AddGradeModal ref="AddGradeModalRef" @save-success="search"></AddGradeModal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import { Message, Modal } from '@arco-design/web-vue'
import { IconDelete, IconDown, IconEdit } from '@arco-design/web-vue/es/icon'
import { watch } from 'vue'
import { baseAPI } from '@/apis/system/grade'
import { useTable, useTableVirtual } from '@/hooks'
import gradeCache from '@/utils/gradeCache'
import AddGradeModal from './AddGradeModal.vue'

defineOptions({ name: 'SystemGrade' })

const { tableScroll, virtualProps } = useTableVirtual(1200)
const AddGradeModalRef = useTemplateRef('AddGradeModalRef')
const loading = ref(false)
// 状态写死
const statusOptions = [
  { label: '启用', value: 1 },
  { label: '禁用', value: 0 }
]

const queryParams = reactive({
  name: '',
  status: ''
})

const {
  loading: _tableLoading,
  tableData: roleListRef,
  pagination,
  search,
  handleDelete,
  selectedKeys,
  select,
  selectAll,
  fixed
} = useTable((page) => {
  loading.value = true
  const params = {
    page: page.page,
    pageSize: page.pageSize,
    name: queryParams.name,
    status: queryParams.status
  }
  return baseAPI.getList(params).finally(() => {
    loading.value = false
  })
}, { immediate: true })

// populate cache whenever table data updates
watch(roleListRef, (val) => {
  if (Array.isArray(val)) {
    gradeCache.setMany(val)
  }
}, { immediate: true })

const reset = () => {
  queryParams.name = ''
  queryParams.status = ''
  search()
}

const onAdd = () => {
  AddGradeModalRef.value?.add()
}

const onEdit = (row: any) => {
  // pass cached record to modal to avoid extra API call
  AddGradeModalRef.value?.edit(row)
}

const onDelete = (row: any) => {
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除等级「${row.name}」吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      await handleDelete(() => baseAPI.delete({ ids: [row.id] }), { showModal: false })
    }
  })
}

const onMulDelete = async () => {
  if (!selectedKeys.value.length) {
    return Message.warning('请选择要删除的等级！')
  }
  // clear cache to avoid stale entries, table will be refreshed by handleDelete
  gradeCache.clear()
  return handleDelete(() => baseAPI.delete({ ids: selectedKeys.value as any[] }), { successTip: '批量删除成功！' })
}
</script>

<style lang="scss" scoped></style>
