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

    <GiTable ref="tableRef" v-model:selected-keys="selectedKeys" class="gi_table" row-key="id" :data="tableData"
      :loading="loading" :pagination="pagination" :scroll="tableScroll" :virtual-list-props="virtualProps"
      :row-selection="{ type: 'checkbox', showCheckedAll: true }" @refresh="search">
      <template #columns>
        <a-table-column title="ID" data-index="id" :width="80"></a-table-column>
        <a-table-column title="名称" data-index="name" :width="150"></a-table-column>
        <a-table-column title="排序" data-index="sort" :width="120" align="center"></a-table-column>
        <a-table-column title="状态" :width="100" align="center">
          <template #cell="{ record }">
            <GiCellStatus :status="Number(record.status) === 1 ? 1 : 0" />
          </template>
        </a-table-column>
        <a-table-column v-if="!isMobile" title="操作" :width="90" align="center" fixed="right">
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
        <a-table-column v-else title="操作" :width="90" align="center">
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

    <a-modal v-model:visible="visible" :title="modalTitle" width="calc(100% - 20px)" :mask-closable="false"
      :modal-style="{ maxWidth: '600px' }" :body-style="{ maxHeight: '70vh', overflow: 'auto' }" @before-ok="save" @close="close">
      <a-form ref="formRef" :model="form" :rules="rules" size="medium" auto-label-width>
        <template v-if="isMobile">
          <a-form-item field="name" label="名称" required>
            <a-input v-model="form.name" placeholder="请输入名称" allow-clear />
          </a-form-item>
          <a-form-item field="sort" label="排序" required>
            <a-input-number v-model="form.sort" :min="0" :precision="0" style="width:100%" />
          </a-form-item>
          <a-form-item field="status" label="状态" required>
            <a-switch v-model="form.status" :checked-value="1" :unchecked-value="0" />
          </a-form-item>
          <a-divider orientation="left" style="margin:8px 0;">功能配置（新增/更新商品时自动继承到本分类商品）</a-divider>
          <a-form-item v-for="f in categoryConfigFields" :key="f.key" :label="f.label">
            <a-switch v-model="form[f.key]" :checked-value="1" :unchecked-value="0" />
          </a-form-item>
        </template>
        <template v-else>
          <a-row :gutter="12">
            <a-col :span="24">
              <a-form-item field="name" label="名称" required>
                <a-input v-model="form.name" placeholder="请输入名称" allow-clear />
              </a-form-item>
            </a-col>
          </a-row>
          <a-row :gutter="12" style="margin-top:8px;">
            <a-col :span="12">
              <a-form-item field="sort" label="排序" required>
                <a-input-number v-model="form.sort" :min="0" :precision="0" />
              </a-form-item>
            </a-col>
            <a-col :span="12">
              <a-form-item field="status" label="状态" required>
                <a-switch v-model="form.status" :checked-value="1" :unchecked-value="0" />
              </a-form-item>
            </a-col>
          </a-row>
          <a-divider orientation="left" style="margin:8px 0;">功能配置（新增/更新商品时自动继承到本分类商品）</a-divider>
          <a-row :gutter="12">
            <a-col v-for="f in categoryConfigFields" :key="f.key" :span="8">
              <a-form-item :label="f.label">
                <a-switch v-model="form[f.key]" :checked-value="1" :unchecked-value="0" />
              </a-form-item>
            </a-col>
          </a-row>
        </template>
      </a-form>
    </a-modal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { LcStudyCategoryItem } from '@/apis/system/category'
import { Message, Modal } from '@arco-design/web-vue'
import { IconDelete, IconDown, IconEdit } from '@arco-design/web-vue/es/icon'
import { computed, ref } from 'vue'
import { baseAPI } from '@/apis/system/category'
import { useDevice, useResetReactive, useTable, useTableVirtual } from '@/hooks'

defineOptions({ name: 'SystemCategory' })

const { tableScroll, virtualProps } = useTableVirtual(600)

const queryParams = reactive({
  name: '',
  status: ''
})

const statusOptions = computed(() => [
  { label: '上架', value: 1 },
  { label: '下架', value: 0 }
])

const { loading, tableData, pagination, selectedKeys, search, getTableData, handleDelete } = useTable(
  (p) => baseAPI.getList({ ...queryParams, ...p }),
  { immediate: true, rowKey: 'id' }
)

const tableRef = useTemplateRef('tableRef')
const formRef = useTemplateRef('formRef')

const { isMobile } = useDevice()

const visible = ref(false)
const [form, resetForm] = useResetReactive<Partial<LcStudyCategoryItem>>({
  id: undefined,
  sort: 0,
  name: '',
  status: 1,
  can_modify_pwd: 0,
  can_view_log: 0,
  can_pause_order: 0,
  set_cycle: 0,
  set_score: 0,
  set_duration: 0
})

const isEdit = computed(() => !!form.id)
const modalTitle = computed(() => (isEdit.value ? '编辑分类' : '新增分类'))

const rules: Record<string, any> = {
  name: [{ required: true, message: '请输入名称' }],
  status: [{ required: true, message: '请选择状态' }]
}

// 分类级功能开关：新增/更新商品时自动继承到该分类下的商品
const categoryConfigFields: { key: keyof LcStudyCategoryItem, label: string }[] = [
  { key: 'can_modify_pwd', label: '改密' },
  { key: 'can_view_log', label: '日志' },
  { key: 'can_pause_order', label: '暂停' },
  { key: 'set_cycle', label: '周期' },
  { key: 'set_score', label: '分数' },
  { key: 'set_duration', label: '时长' }
]

function reset() {
  queryParams.name = ''
  queryParams.status = ''
  search()
}

function onAdd() {
  resetForm()
  visible.value = true
}

function onEdit(item: LcStudyCategoryItem) {
  resetForm()
  Object.assign(form, item)
  visible.value = true
}

async function save() {
  if (!formRef.value) return false
  const errors = await formRef.value.validate()
  if (errors) return false

  try {
    const submitData = { ...form, sort: Math.round(form.sort ?? 0) }
    const wasEdit = isEdit.value
    let res
    if (wasEdit) {
      res = await baseAPI.update(submitData as any)
    } else {
      res = await baseAPI.add(submitData as any)
    }
    visible.value = false
    getTableData()
    if (res?.message) {
      Message.success(res.message)
    } else {
      Message.success(wasEdit ? '编辑成功' : '新增成功')
    }
    return true
  } catch {
    return false
  }
}

function close() {
  formRef.value?.resetFields?.()
  resetForm()
}

function onDelete(item: LcStudyCategoryItem) {
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除分类「${item.name}」吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      await handleDelete(() => baseAPI.delete({ ids: [Number(item.id)] }), { showModal: false })
    }
  })
}

function onMulDelete() {
  if (!selectedKeys.value.length) {
    return Message.warning('请选择删除项！')
  }
  return handleDelete(() => baseAPI.delete({ ids: (selectedKeys.value as any[]).map((k) => Number(k)) }), { successTip: '批量删除成功！' })
}
</script>

<style lang="scss" scoped></style>
