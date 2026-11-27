<template>
  <GiPageLayout margin>
    <a-row justify="space-between">
      <a-space wrap>
        <GiButton type="add" @click="onAdd"></GiButton>
        <GiButton type="delete" @click="onMulDelete"></GiButton>
      </a-space>

      <a-space wrap>
        <a-input-group>
          <a-select v-model="queryParams.status" :options="statusOptions" placeholder="公告状态" allow-clear style="width: 120px"></a-select>
          <a-input v-model="queryParams.title" placeholder="输入公告标题搜索" allow-clear style="width: 250px"></a-input>
        </a-input-group>
        <GiButton type="search" @click="search"></GiButton>
        <GiButton type="reset" @click="reset"></GiButton>
      </a-space>
    </a-row>

    <GiTable v-model:selected-keys="selectedKeys" class="gi_table" row-key="id" :loading="loading" :data="noticeList"
      :scroll="tableScroll" :virtual-list-props="virtualProps"
      :pagination="pagination" :row-selection="{ type: 'checkbox', showCheckedAll: true }" @refresh="search">
      <template #columns>
        <a-table-column title="公告标题" data-index="title">
          <template #cell="{ record }">
            <div class="notice-title">
              <a-tag v-if="record.is_top === 1" color="orange">置顶</a-tag>
              {{ record.title || '' }}
            </div>
          </template>
        </a-table-column>
        <a-table-column title="内容预览" :width="300">
          <template #cell="{ record }">
            <div class="content-preview">
              {{ truncateText(record.content || '', 50) }}
            </div>
          </template>
        </a-table-column>
        <a-table-column title="状态" :width="100" align="center">
          <template #cell="{ record }">
            <GiCellStatus :status="record.status"></GiCellStatus>
          </template>
        </a-table-column>
        <a-table-column title="置顶" :width="100" align="center">
          <template #cell="{ record }">
            <a-tag v-if="record.is_top === 1" color="green">是</a-tag>
            <a-tag v-else color="red">否</a-tag>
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

    <AddNoticeModal ref="AddNoticeModalRef" @save-success="search"></AddNoticeModal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { ListItem } from '@/apis/system/notice'
import { Message, Modal } from '@arco-design/web-vue'
import { IconDelete, IconDown, IconEdit } from '@arco-design/web-vue/es/icon'
import { baseAPI } from '@/apis/system/notice'
import { useTable, useTableVirtual } from '@/hooks'
import AddNoticeModal from './AddNoticeModal.vue'

defineOptions({ name: 'SystemNotice' })

const { tableScroll, virtualProps } = useTableVirtual(1200)

const statusOptions = [
  { label: '草稿', value: 0 },
  { label: '发布', value: 1 }
]

const queryParams = reactive({
  title: '',
  status: undefined as number | undefined
})

const { tableData, pagination, loading, search, fixed, selectedKeys, handleDelete } = useTable(
  (p) => baseAPI.getList({ ...queryParams, ...p }),
  { immediate: true }
)

const reset = () => {
  queryParams.title = ''
  queryParams.status = undefined
  search()
}

const noticeList = computed(() => tableData.value)

const truncateText = (text: string, maxLength: number) => (text.length <= maxLength ? text : `${text.substring(0, maxLength)}...`)

const AddNoticeModalRef = useTemplateRef('AddNoticeModalRef')
const openModal = (record?: ListItem) => AddNoticeModalRef.value?.open(record)
const onAdd = () => openModal()
const onEdit = (record: ListItem) => openModal(record)

const onDelete = (record: ListItem) => {
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除公告「${record.title}」吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: () => handleDelete(() => baseAPI.delete({ ids: [record.id] }), { showModal: false })
  })
}

const onMulDelete = () => {
  if (selectedKeys.value.length === 0) {
    Message.warning('请选择要删除的公告')
    return
  }

  const ids = (selectedKeys.value || []).map((v: any) => Number(v)).filter((n: number) => !Number.isNaN(n))
  return handleDelete(() => baseAPI.delete({ ids }), {
    title: '确认删除',
    content: `确定要删除选中的 ${selectedKeys.value.length} 条数据吗？`,
    successTip: '批量删除成功！'
  })
}
</script>

<style lang="scss" scoped>
.notice-title {
  display: flex;
  gap: 8px;
  align-items: center;
}

.content-preview {
  line-height: 1.4;
  color: var(--color-text-2);
}
</style>
