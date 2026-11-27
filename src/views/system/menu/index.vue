<template>
  <GiPageLayout margin>
    <a-row justify="space-between">
      <a-space wrap>
        <GiButton type="add" @click="onAdd"></GiButton>
        <a-tooltip content="展开/折叠">
          <a-button type="primary" status="success" @click="onExpanded">
            <template #icon>
              <icon-list v-if="!isExpanded" />
              <icon-mind-mapping v-else />
            </template>
          </a-button>
        </a-tooltip>
        <a-tooltip content="查看数据结构">
          <GiCodeButton lang="javascript" :code="JSON.stringify(menuList, null, '\t')"></GiCodeButton>
        </a-tooltip>
      </a-space>

      <a-space wrap>
        <a-input-group>
          <a-select v-model="queryParams.status" :options="statusOptions" placeholder="菜单状态" style="width: 120px"></a-select>
          <a-input v-model="queryParams.name" placeholder="输入菜单名称搜索" allow-clear style="width: 250px"></a-input>
        </a-input-group>
        <GiButton type="search" @click="search"></GiButton>
        <GiButton type="reset" @click="reset"></GiButton>
      </a-space>
    </a-row>

    <GiTable ref="tableRef" class="gi_table" row-key="id" :data="menuList" :loading="loading"
      :scroll="tableScroll" :pagination="pagination" @refresh="search">
      <template #expand-icon="{ expanded }">
        <IconDown v-if="expanded" />
        <IconRight v-else />
      </template>
      <template #columns>
        <a-table-column title="菜单名称">
          <template #cell="{ record }">{{ record.title || '' }}</template>
        </a-table-column>
        <a-table-column title="类型" :width="80" align="center">
          <template #cell="{ record }">
            <a-tag v-if="record.type === 1" color="orangered">目录</a-tag>
            <a-tag v-if="record.type === 2" color="green">菜单</a-tag>
            <a-tag v-if="record.type === 3">按钮</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="排序" :width="80" align="center">
          <template #cell="{ record }">{{ record.sort || 0 }}</template>
        </a-table-column>
        <a-table-column title="路由路径" data-index="path"> </a-table-column>
        <a-table-column title="路由名称">
          <template #cell="{ record }">{{ transformPathToName(record.path) }}</template>
        </a-table-column>
        <a-table-column title="组件路径" data-index="component"> </a-table-column>
        <a-table-column title="权限标识" data-index="permission"> </a-table-column>
        <a-table-column title="菜单图标" data-index="icon" :width="100" align="center">
          <template #cell="{ record }">
            <!-- Prefer svgIcon, fallback to icon -->
            <MenuIcon :icon="record?.svgIcon || record?.icon"></MenuIcon>
          </template>
        </a-table-column>
        <a-table-column title="状态" :width="80" align="center">
          <template #cell="{ record }">
            <a-switch type="round" size="small" :model-value="record.status" :checked-value="1" :unchecked-value="0" />
          </template>
        </a-table-column>
        <a-table-column title="是否缓存" :width="100" align="center">
          <template #cell="{ record }">
            <a-tag v-if="record.keepAlive" color="green">是</a-tag>
            <a-tag v-else color="red">否</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="是否隐藏" :width="100" align="center">
          <template #cell="{ record }">
            <a-tag v-if="record.hidden" color="green">是</a-tag>
            <a-tag v-else color="red">否</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="是否外链" :width="100" align="center">
          <template #cell="{ record }">
            <a-tag v-if="isExternal(record.path)" color="green">是</a-tag>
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
                <a-doption v-if="[1, 2].includes(record.type)" v-throttle-click @click="onAddChild(record)">
                  <IconPlus /> 新增子级
                </a-doption>
                <a-doption v-throttle-click :disabled="record.disabled" @click="onDelete(record)">
                  <IconDelete /> 删除
                </a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
    </GiTable>

    <AddMenuModal ref="AddMenuModalRef" :menus="menuList" @save-success="search"></AddMenuModal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type * as T from '@/apis/system/menu'
import { Modal } from '@arco-design/web-vue'
import { IconDelete, IconDown, IconEdit, IconPlus } from '@arco-design/web-vue/es/icon'
import { computed } from 'vue'
import { baseAPI } from '@/apis/system/menu'
import { useTable, useTableVirtual } from '@/hooks'
import { useDict } from '@/hooks/app'
import MenuIcon from '@/layout/components/Menu/MenuIcon.vue'
import { transformPathToName } from '@/utils'
import { isExternal } from '@/utils/validate'
import AddMenuModal from './AddMenuModal.vue'

defineOptions({ name: 'SystemMenu' })

const { tableScroll, virtualProps } = useTableVirtual(1700)

const { data: options } = useDict({ code: 'status' })
// provide fallback options when dict is empty
const statusOptions = computed(() => {
  const o = (options as any)?.value || []
  const base = [{ label: '全部', value: '' }]
  if (!o || o.length === 0) {
    return base.concat([{ label: '启用', value: '1' }, { label: '禁用', value: '0' }])
  }
  return base.concat(o)
})
const AddMenuModalRef = useTemplateRef('AddMenuModalRef')

const tableRef = useTemplateRef('tableRef')
const isExpanded = ref(false)
const onExpanded = () => {
  isExpanded.value = !isExpanded.value
  tableRef.value?.tableRef?.expandAll(isExpanded.value)
}

const queryParams = reactive({ name: '', status: '' })

const {
  loading,
  tableData: menuList,
  pagination,
  search,
  fixed,
  handleDelete
} = useTable((p) => baseAPI.getList({ ...queryParams, ...p }), { immediate: true })

const reset = () => {
  queryParams.name = ''
  queryParams.status = ''
  search()
}

const onAdd = () => {
  AddMenuModalRef.value?.add()
}

const onAddChild = (item: T.ListItem) => {
  AddMenuModalRef.value?.add(item.id)
}

const onEdit = (item: T.ListItem) => {
  // pass cached record to modal to avoid extra API call
  AddMenuModalRef.value?.edit(item)
}

const onDelete = (item: T.ListItem) => {
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除菜单「${item.title}」吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      await handleDelete(() => baseAPI.delete({ ids: [item.id] }), { showModal: false })
    }
  })
}
</script>

<style lang="scss" scoped></style>
