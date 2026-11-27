<template>
  <GiPageLayout margin>
    <a-row justify="space-between">
      <a-space wrap>
        <GiButton type="add" @click="onAdd"></GiButton>
        <GiButton type="delete" @click="onMulDelete"></GiButton>
      </a-space>

      <a-space wrap>
        <a-input-group>
          <a-select v-model="queryParams.status" :options="statusOptions" placeholder="接口状态" allow-clear style="width: 120px"></a-select>
          <a-input v-model="queryParams.name" placeholder="输入接口名称搜索" allow-clear style="width: 250px">
            <template #prefix><icon-search /></template>
          </a-input>
        </a-input-group>
        <GiButton type="search" @click="search"></GiButton>
        <GiButton type="reset" @click="reset"></GiButton>
      </a-space>
    </a-row>

    <GiTable ref="tableRef" v-model:selected-keys="selectedKeys" class="gi_table" row-key="hid" :data="deptList"
      :loading="loading" :scroll="tableScroll" :virtual-list-props="virtualProps"
      :pagination="pagination" :row-selection="{ type: 'checkbox', showCheckedAll: true }" @refresh="search">
      <template #columns>
        <a-table-column title="HID" data-index="hid" :width="100"></a-table-column>
        <a-table-column title="接口名称" data-index="name" :width="160"></a-table-column>
        <a-table-column title="平台类型" data-index="pt" :width="120"></a-table-column>
        <a-table-column title="接口地址" data-index="url" :width="200" :ellipsis="true"></a-table-column>
        <a-table-column title="用户名" data-index="user" :width="120"></a-table-column>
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

    <AddDeptModal ref="AddDeptModalRef" @save-success="search"></AddDeptModal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type * as T from '@/apis/system/dept'
import { Message, Modal } from '@arco-design/web-vue'
import { IconDelete, IconDown, IconEdit } from '@arco-design/web-vue/es/icon'
import { baseAPI } from '@/apis/system/dept'
import { useTable, useTableVirtual } from '@/hooks'
import AddDeptModal from './AddDeptModal.vue'

defineOptions({ name: 'SystemInterface' })

const { tableScroll, virtualProps } = useTableVirtual(1000)

// 接口状态前端写死（没有后端字典）
const statusOptions = [
  { label: '启用', value: 1 },
  { label: '禁用', value: 0 }
]
const AddDeptModalRef = useTemplateRef('AddDeptModalRef')
const tableRef = useTemplateRef('tableRef')

const queryParams = reactive({
  name: '',
  status: ''
})

const {
  loading,
  tableData: deptList,
  pagination,
  search,
  handleDelete,
  selectedKeys,
  fixed
} = useTable((p) => baseAPI.getList({ ...queryParams, ...p }), {
  immediate: true
})

const reset = () => {
  queryParams.name = ''
  queryParams.status = ''
  search()
}

const onAdd = () => {
  AddDeptModalRef.value?.add()
}

const onEdit = (item: T.ListItem) => {
  AddDeptModalRef.value?.edit(item)
}

const onDelete = (item: T.ListItem) => {
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除接口「${item.name}」吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      await handleDelete(() => baseAPI.delete({ ids: [String(item.hid)] } as any), { showModal: false })
    }
  })
}

// ensure header checkbox actually selects all visible non-disabled rows (fix dept page)
const _handleSelectAll = (checked: boolean) => {
  if (checked) {
    const arr = (deptList.value as any[]).filter((i) => !(i?.disabled ?? false))
    selectedKeys.value = arr.map((i) => i.hid)
  } else {
    selectedKeys.value = []
  }
}

const onMulDelete = async () => {
  if (!selectedKeys.value.length) {
    return Message.warning('请选择要删除的接口！')
  }
  return handleDelete(() => baseAPI.delete({ ids: (selectedKeys.value as any[]).map((k) => String(k)) } as any), { successTip: '批量删除成功！' })
}
</script>

<style lang="scss" scoped></style>
