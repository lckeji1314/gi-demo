<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <template #actions>
        <GiButton type="add" :disabled="quickEditing" @click="onAdd" />
        <GiButton type="delete" :disabled="quickEditing" @click="onMulDelete" />
        <a-button type="outline" size="small" :disabled="quickEditing || loading || !!statusSaving.size" @click="quickEditing = true">
          <template #icon><IconEdit /></template>
          快捷编辑
        </a-button>
        <a-dropdown trigger="click" position="bl" :popup-max-height="360" @select="onBatchSelect">
          <a-button type="outline" size="small" :disabled="quickEditing || !selectedKeys.length">
            批量设置
            <IconDown style="margin-left: 4px;" />
          </a-button>
          <template #content>
            <a-doption value="status_1">上架（已选商品）</a-doption>
            <a-doption value="status_0">下架（已选商品）</a-doption>
            <a-divider style="margin: 0;" />
            <a-doption value="can_modify_pwd_1">改密 · 开启</a-doption>
            <a-doption value="can_modify_pwd_0">改密 · 关闭</a-doption>
            <a-doption value="can_view_log_1">日志 · 开启</a-doption>
            <a-doption value="can_view_log_0">日志 · 关闭</a-doption>
            <a-doption value="can_pause_order_1">暂停订单 · 开启</a-doption>
            <a-doption value="can_pause_order_0">暂停订单 · 关闭</a-doption>
            <a-doption value="set_cycle_1">设置周期 · 开启</a-doption>
            <a-doption value="set_cycle_0">设置周期 · 关闭</a-doption>
            <a-doption value="set_score_1">设置分数 · 开启</a-doption>
            <a-doption value="set_score_0">设置分数 · 关闭</a-doption>
            <a-doption value="set_duration_1">设置时长 · 开启</a-doption>
            <a-doption value="set_duration_0">设置时长 · 关闭</a-doption>
          </template>
        </a-dropdown>
      </template>

      <a-select v-model="queryParams.status" :options="statusOptions" placeholder="请选择状态" allow-clear class="gi-filter-item" />
      <a-select v-model="queryParams.fenlei_id" :options="categoryOptions" placeholder="选择分类" allow-clear class="gi-filter-item" />
      <a-input v-model="queryParams.name" placeholder="输入商品名称搜索" allow-clear class="gi-filter-item name-input">
        <template #prefix><icon-search /></template>
      </a-input>

      <template #operations>
        <GiButton type="search" :disabled="quickSaving" @click="refreshSearch" />
        <GiButton type="reset" :disabled="quickSaving" @click="reset" />
      </template>
    </GiFilterBar>

    <ClassQuickEditBar v-if="quickEditing" :selected-count="selectedRows.length" :dirty-count="dirtyCount"
      :selected-dirty-count="selectedDirtyCount" :saving="quickSaving" :loading="loading"
      @apply="applyQuickBatch" @save-selected="saveQuickChanges(selectedKeys.map(Number))"
      @save-all="saveQuickChanges()" @discard="discardQuickChanges" @exit="quickEditing = false" />

    <GiTable ref="tableRef" v-model:selected-keys="selectedKeys" class="gi_table system-class-table" row-key="cid" :data="tableData"
      :loading="loading || quickSaving" :scroll="tableScroll" :virtual-list-props="virtualProps"
      :pagination="quickPagination" :row-selection="{ type: 'checkbox', showCheckedAll: true, onlyCurrent: true }" @refresh="refreshSearch">
      <template #columns>
        <a-table-column title="CID" data-index="cid" :width="100" :ellipsis="true" :tooltip="true" />
        <a-table-column title="名称" data-index="name" :width="260">
          <template #cell="{ record }">
            <div v-if="quickEditing" class="quick-edit-cell">
              <a-input :model-value="quickValue(record, 'name')" :input-attrs="{ 'aria-label': `商品 ${record.cid} 名称` }"
                :disabled="quickSaving" :error="!!quickErrors[record.cid]?.name"
                @input="setQuickValue(record, 'name', $event)" @press-enter="saveQuickChanges([record.cid])" />
              <span v-if="quickErrors[record.cid]?.name" class="quick-edit-cell__error" role="alert">{{ quickErrors[record.cid].name }}</span>
            </div>
            <button v-else type="button" class="quick-edit-trigger" :title="record.name" :aria-label="`快捷编辑商品 ${record.cid} 名称`" @click="startQuickEdit(record.cid, 'name')">
              <span>{{ record.name }}</span><IconEdit aria-hidden="true" />
            </button>
          </template>
        </a-table-column>
        <a-table-column title="价格" :width="quickEditing ? 160 : 110" align="right">
          <template #cell="{ record }">
            <div v-if="quickEditing" class="quick-edit-cell">
              <a-input :model-value="quickValue(record, 'price')" :input-attrs="{ 'aria-label': `商品 ${record.cid} 价格`, 'inputmode': 'decimal' }"
                :disabled="quickSaving" :error="!!quickErrors[record.cid]?.price"
                @input="setQuickValue(record, 'price', $event)" @press-enter="saveQuickChanges([record.cid])" />
              <span v-if="quickErrors[record.cid]?.price" class="quick-edit-cell__error" role="alert">{{ quickErrors[record.cid].price }}</span>
            </div>
            <button v-else type="button" class="quick-edit-trigger quick-edit-trigger--price" :aria-label="`快捷编辑商品 ${record.cid} 价格`" @click="startQuickEdit(record.cid, 'price')">
              <span>{{ formatPrice(record.price) }}</span><IconEdit aria-hidden="true" />
            </button>
          </template>
        </a-table-column>
        <a-table-column title="查询平台" :width="140" :ellipsis="true" :tooltip="true">
          <template #cell="{ record }">{{ resolveHuoyuanLabel(record.queryplat) }}</template>
        </a-table-column>
        <a-table-column title="对接平台" :width="140" :ellipsis="true" :tooltip="true">
          <template #cell="{ record }">{{ resolveHuoyuanLabel(record.docking) }}</template>
        </a-table-column>
        <a-table-column title="状态" :width="90" align="center">
          <template #cell="{ record }">
            <a-switch :model-value="quickEditing ? quickValue(record, 'status') : Number(record.status)" :checked-value="1" :unchecked-value="0"
              :aria-label="`商品 ${record.cid} 上架状态`" :disabled="quickSaving || statusSaving.has(record.cid)"
              :loading="statusSaving.has(record.cid)" checked-text="上架" unchecked-text="下架"
              @change="changeQuickStatus(record, $event)" />
          </template>
        </a-table-column>
        <a-table-column title="订单功能" :width="200" align="center">
          <template #cell="{ record }">
            <div class="system-class-table__perm">
              <a-tooltip v-for="item in permSwitchMeta" :key="item.field" :content="item.tip">
                <a-switch
                  size="small"
                  class="system-class-table__perm-switch"
                  :disabled="quickEditing"
                  :model-value="Number((record as any)[item.field]) === 1"
                  @change="(v: string | number | boolean) => onToggle(record, item.field, v === true || v === 1 || v === '1' ? 1 : 0)"
                />
              </a-tooltip>
            </div>
          </template>
        </a-table-column>
        <a-table-column title="添加时间" data-index="addtime" :width="168" :ellipsis="true" :tooltip="true" />
        <a-table-column title="操作" :width="quickEditing ? 130 : 90" align="center" :fixed="fixedRight">
          <template #cell="{ record }">
            <div v-if="quickEditing" class="quick-edit-row-actions">
              <span v-if="rowIsDirty(record.cid)" class="quick-edit-row-actions__pending">待保存</span>
              <a-space :size="0">
                <a-button type="text" size="small" :disabled="quickSaving || !rowIsDirty(record.cid)" @click="saveQuickChanges([record.cid])">保存</a-button>
                <a-button type="text" size="small" :disabled="quickSaving || !rowIsDirty(record.cid)" @click="resetQuickRow(record.cid)">撤销</a-button>
              </a-space>
            </div>
            <a-dropdown v-else trigger="click">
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
      :modal-style="{ maxWidth: '720px' }" :body-style="{ maxHeight: '70vh', overflowY: 'auto' }"
      @before-ok="save" @close="close">
      <a-form ref="formRef" :model="form" :rules="rules" size="medium" auto-label-width>
        <a-row>
          <a-col :span="24">
            <a-form-item field="name" label="名称" required>
              <a-input v-model="form.name" placeholder="请输入商品名称" allow-clear />
            </a-form-item>
          </a-col>
        </a-row>
        <a-row :gutter="12">
          <a-col :span="isMobile ? 24 : 12">
            <a-form-item field="price" label="价格" required>
              <a-input v-model="form.price" placeholder="" />
            </a-form-item>
          </a-col>
          <a-col :span="isMobile ? 24 : 12">
            <a-form-item field="sort" label="排序" required>
              <a-input-number v-model="form.sort" :precision="4" :step="1" placeholder="支持正数、负数、小数，越大越靠前" />
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="12" style="margin-top:8px;">
          <a-col :span="isMobile ? 24 : 12">
            <a-form-item field="getnoun" label="查询参数" required>
              <a-input v-model="form.getnoun" placeholder="" />
            </a-form-item>
          </a-col>
          <a-col :span="isMobile ? 24 : 12">
            <a-form-item field="noun" label="对接参数" required>
              <a-input v-model="form.noun" placeholder="" />
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="12" style="margin-top:8px;">
          <a-col :span="isMobile ? 24 : 12">
            <a-form-item field="queryplat_id" label="查询平台" required>
              <a-select v-model="form.queryplat_id" placeholder="请选择查询平台" allow-clear>
                <a-option v-for="item in huoyuanOptions" :key="item.value" :value="item.value">{{ item.label }}</a-option>
              </a-select>
            </a-form-item>
          </a-col>
          <a-col :span="isMobile ? 24 : 12">
            <a-form-item field="docking_id" label="对接平台" required>
              <a-select v-model="form.docking_id" placeholder="请选择对接平台" allow-clear>
                <a-option v-for="item in huoyuanOptions" :key="item.value" :value="item.value">{{ item.label }}</a-option>
              </a-select>
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="12" style="margin-top:8px;">
          <a-col :span="isMobile ? 24 : 12">
            <a-form-item field="yunsuan" label="费率运算" required>
              <a-select v-model="form.yunsuan" placeholder="请选择" allow-clear>
                <a-option value="*">*</a-option>
                <a-option value="+">+</a-option>
              </a-select>
            </a-form-item>
          </a-col>
          <a-col :span="isMobile ? 24 : 12">
            <a-form-item field="fenlei_id" label="分类" required>
              <a-select v-model="form.fenlei_id" placeholder="请选择分类" allow-clear>
                <a-option v-for="item in categoryOptions" :key="item.value" :value="item.value">{{ item.label }}</a-option>
              </a-select>
            </a-form-item>
          </a-col>
        </a-row>

        <a-row style="margin-top:8px;">
          <a-col :span="24">
            <a-form-item field="content" label="说明" required>
              <a-textarea v-model="form.content" :auto-size="{ minRows: 3, maxRows: 6 }" />
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="12" style="margin-top:8px;">
          <a-col :span="isMobile ? 24 : 12">
            <a-form-item field="status" label="状态" required>
              <a-switch v-model="form.status" :checked-value="1" :unchecked-value="0" />
            </a-form-item>
          </a-col>
          <a-col :span="isMobile ? 24 : 12">
            <a-form-item field="nochake" label="无查课" required>
              <a-switch v-model="form.nochake" :checked-value="1" :unchecked-value="0" />
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="12" style="margin-top:8px;">
          <a-col :span="isMobile ? 24 : 8">
            <a-form-item field="can_modify_pwd" label="允许改密">
              <a-switch v-model="form.can_modify_pwd" :checked-value="1" :unchecked-value="0" />
            </a-form-item>
          </a-col>
          <a-col :span="isMobile ? 24 : 8">
            <a-form-item field="can_view_log" label="允许查日志">
              <a-switch v-model="form.can_view_log" :checked-value="1" :unchecked-value="0" />
            </a-form-item>
          </a-col>
          <a-col :span="isMobile ? 24 : 8">
            <a-form-item field="can_pause_order" label="允许暂停">
              <a-switch v-model="form.can_pause_order" :checked-value="1" :unchecked-value="0" />
            </a-form-item>
          </a-col>
        </a-row>

        <a-row :gutter="12" style="margin-top:8px;">
          <a-col :span="isMobile ? 24 : 8">
            <a-form-item field="set_cycle" label="允许设置周期">
              <a-switch v-model="form.set_cycle" :checked-value="1" :unchecked-value="0" />
            </a-form-item>
          </a-col>
          <a-col :span="isMobile ? 24 : 8">
            <a-form-item field="set_score" label="允许设置分数">
              <a-switch v-model="form.set_score" :checked-value="1" :unchecked-value="0" />
            </a-form-item>
          </a-col>
          <a-col :span="isMobile ? 24 : 8">
            <a-form-item field="set_duration" label="允许设置时长">
              <a-switch v-model="form.set_duration" :checked-value="1" :unchecked-value="0" />
            </a-form-item>
          </a-col>
        </a-row>

        <a-row style="margin-top:8px;">
          <a-col :span="24">
            <a-form-item label="备注" field="remarks">
              <a-textarea v-model="form.remarks" placeholder="备注" :auto-size="{ minRows: 2, maxRows: 4 }" />
            </a-form-item>
          </a-col>
        </a-row>
      </a-form>
    </a-modal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { LcStudtClassItem } from '@/apis/system/class'
import { Message, Modal } from '@arco-design/web-vue'
import { IconDelete, IconDown, IconEdit } from '@arco-design/web-vue/es/icon'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import categoryAPI from '@/apis/system/category'
import { baseAPI, classAPI } from '@/apis/system/class'
import { useDevice, useResetReactive, useTable, useTableVirtual } from '@/hooks'
import http from '@/utils/http'
import ClassQuickEditBar from './ClassQuickEditBar.vue'
import { useClassQuickEdit } from './useClassQuickEdit'

defineOptions({ name: 'SystemClass' })

const { tableScroll, virtualProps } = useTableVirtual(1330)

/** 列表行内开关与批量菜单字段名一致 */
const permSwitchMeta = [
  { field: 'can_modify_pwd' as const, tip: '修改密码' },
  { field: 'can_view_log' as const, tip: '查看日志' },
  { field: 'can_pause_order' as const, tip: '暂停订单' },
  { field: 'set_cycle' as const, tip: '设置周期' },
  { field: 'set_score' as const, tip: '设置分数' },
  { field: 'set_duration' as const, tip: '设置时长' }
]

function formatPrice(v: unknown) {
  if (v === undefined || v === null || v === '') return '—'
  const text = String(v).trim()
  if (!/^\d+(?:\.\d+)?$/.test(text)) return text
  const [integer, fraction = ''] = text.split('.')
  return `${integer}.${fraction.replace(/0+$/, '').padEnd(2, '0')}`
}

interface HuoyuanItem {
  hid: string
  pt: string
  name: string
}

const huoyuanOptions = ref<{ label: string, value: string }[]>([])

function resolveHuoyuanLabel(raw: unknown) {
  if (raw === undefined || raw === null || raw === '') return '—'
  const s = String(raw)
  const byVal = huoyuanOptions.value.find((h) => String(h.value) === s)
  if (byVal) return byVal.label
  const byLabel = huoyuanOptions.value.find((h) => h.label === s)
  if (byLabel) return byLabel.label
  return s
}

const statusOptions = computed(() => [
  { label: '上架', value: 1 },
  { label: '下架', value: 0 }
])

// 分类列表
const categoryOptions = ref<{ label: string, value: number }[]>([])

async function fetchCategoryList() {
  try {
    const res = await categoryAPI.getList({ page: 1, size: 9999 })
    categoryOptions.value = (res?.data?.records || []).map((item: any) => ({
      label: item.name,
      value: item.id
    }))
  } catch {
    // ignore
  }
}

async function fetchHuoyuanList() {
  try {
    const res: any = await http.get('/system/interface/getList')
    huoyuanOptions.value = (res?.data?.records || []).map((item: HuoyuanItem) => ({
      label: item.name || item.pt,
      value: item.hid
    }))
  } catch {
    // ignore
  }
}

onMounted(() => {
  fetchCategoryList()
  fetchHuoyuanList()
})

const queryParams = reactive({
  name: '',
  status: '',
  fenlei_id: ''
})

const { loading, tableData, pagination, selectedKeys, search, getTableData, handleDelete } = useTable(
  (p) => baseAPI.getList({ ...queryParams, ...p }),
  { immediate: true, rowKey: 'cid' }
)

const {
  quickEditing,
  quickSaving,
  dirtyCount,
  selectedDirtyCount,
  selectedRows,
  quickErrors,
  quickValue,
  setQuickValue,
  rowIsDirty,
  resetQuickRow,
  discardQuickChanges,
  applyQuickBatch,
  saveQuickChanges
} = useClassQuickEdit(tableData, selectedKeys, getTableData)

const statusSaving = reactive(new Set<number>())
const quickPagination = computed(() => ({ ...pagination, disabled: quickSaving.value }))

// Selection is scoped to the visible page; drafts remain available across pages and searches.
watch(tableData, (rows) => {
  const currentIds = new Set(rows.map((row) => row.cid))
  selectedKeys.value = selectedKeys.value.filter((cid) => currentIds.has(Number(cid)))
})

async function startQuickEdit(cid: number, field: 'name' | 'price') {
  if (loading.value || statusSaving.size) return
  quickEditing.value = true
  await nextTick()
  const label = `商品 ${cid} ${field === 'name' ? '名称' : '价格'}`
  document.querySelector<HTMLInputElement>(`input[aria-label="${label}"]`)?.focus()
}

function refreshSearch() {
  if (!quickSaving.value) search()
}

async function changeQuickStatus(record: LcStudtClassItem, value: string | number | boolean) {
  const status = value === 1 || value === true || value === '1' ? 1 : 0
  if (quickEditing.value) {
    setQuickValue(record, 'status', status)
    return
  }
  if (statusSaving.has(record.cid)) return
  statusSaving.add(record.cid)
  try {
    await classAPI.quickUpdate([{ cid: record.cid, status }])
    record.status = status
    Message.success(status === 1 ? '商品已上架' : '商品已下架')
    await getTableData()
  } catch {
    // Keep the original status when saving fails; the HTTP client reports the error.
  } finally {
    statusSaving.delete(record.cid)
  }
}

function beforeUnload(event: BeforeUnloadEvent) {
  if (!dirtyCount.value && !quickSaving.value) return
  event.preventDefault()
  event.returnValue = ''
}

onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
onBeforeRouteLeave(() => {
  if (quickSaving.value) {
    Message.warning('正在保存，请稍候')
    return false
  }
  if (!dirtyCount.value) return true
  return new Promise<boolean>((resolve) => {
    Modal.confirm({
      title: '还有未保存的修改',
      content: `${dirtyCount.value} 项商品尚未保存，离开将丢弃这些修改。`,
      okText: '丢弃并离开',
      cancelText: '继续编辑',
      onOk: () => {
        discardQuickChanges()
        resolve(true)
      },
      onCancel: () => resolve(false)
    })
  })
})

const { isMobile } = useDevice()
const fixedRight = computed(() => (isMobile.value ? undefined : 'right'))

const tableRef = useTemplateRef('tableRef')
const formRef = useTemplateRef('formRef')

const visible = ref(false)
const [form, resetForm] = useResetReactive<Partial<LcStudtClassItem>>({
  cid: undefined,
  sort: 0,
  name: '',
  getnoun: '',
  noun: '',
  price: '',
  queryplat: '',
  docking: '',
  yunsuan: '*',
  content: '',
  addtime: new Date().toISOString().slice(0, 19).replace('T', ' '),
  status: 1,
  fenlei: '',
  fenlei_id: undefined,
  queryplat_id: undefined,
  docking_id: undefined,
  remarks: '',
  nochake: 0,
  can_modify_pwd: 0,
  can_view_log: 0,
  can_pause_order: 0,
  set_cycle: 0,
  set_score: 0,
  set_duration: 0
})

const isEdit = computed(() => !!form.cid)
const modalTitle = computed(() => (isEdit.value ? '编辑商品' : '新增商品'))

const rules: Record<string, any> = {
  name: [{ required: true, message: '请输入名称' }],
  price: [{ required: true, message: '请输入价格' }],
  queryplat_id: [{ required: true, message: '请选择查询平台' }],
  docking_id: [{ required: true, message: '请选择对接平台' }],
  content: [{ required: true, message: '请填写说明' }],
  yunsuan: [{ required: true, message: 'yunsuan 是必填项' }],
  fenlei_id: [{ required: true, message: '请选择分类' }],
  status: [{ required: true, message: '请选择状态' }],
  nochake: [{ required: true, message: '请选择无查课' }]
}

function reset() {
  if (quickSaving.value) return
  queryParams.name = ''
  queryParams.status = ''
  queryParams.fenlei_id = ''
  search()
}

function onAdd() {
  resetForm()
  form.addtime = new Date().toISOString().slice(0, 19).replace('T', ' ')
  visible.value = true
}

function onEdit(item: LcStudtClassItem) {
  resetForm()
  Object.assign(form, item)
  form.yunsuan = (item.yunsuan ?? form.yunsuan ?? '*')
  // 回填 fenlei：后端存的是 name，按 label 匹配 id
  const cat = categoryOptions.value.find((c) => c.label === item.fenlei)
  form.fenlei_id = cat ? cat.value : (Number(item.fenlei) || undefined)
  // 回填 queryplat/docking：后端存的是 name 字符串，按 label 匹配 hid
  const qp = huoyuanOptions.value.find((h) => h.label === item.queryplat || String(h.value) === String(item.queryplat))
  form.queryplat_id = qp ? qp.value : (item.queryplat || undefined)
  const dk = huoyuanOptions.value.find((h) => h.label === item.docking || String(h.value) === String(item.docking))
  form.docking_id = dk ? dk.value : (item.docking || undefined)
  visible.value = true
}

async function save() {
  if (!formRef.value) return false
  const errors = await formRef.value.validate()
  if (errors) return false

  try {
    // 将 ID 字段映射回后端需要的字符串名称
    const submitData: any = { ...form }
    if (form.fenlei_id !== undefined) {
      const cat = categoryOptions.value.find((c) => c.value === form.fenlei_id)
      submitData.fenlei = cat ? cat.label : String(form.fenlei_id)
    }
    if (form.queryplat_id !== undefined) {
      const qp = huoyuanOptions.value.find((h) => h.value === form.queryplat_id)
      submitData.queryplat = qp ? qp.label : String(form.queryplat_id)
    }
    if (form.docking_id !== undefined) {
      const dk = huoyuanOptions.value.find((h) => h.value === form.docking_id)
      submitData.docking = dk ? dk.label : String(form.docking_id)
    }

    const wasEdit = isEdit.value
    let res
    if (wasEdit) {
      res = await baseAPI.update(submitData)
    } else {
      res = await baseAPI.add(submitData)
    }

    visible.value = false
    if (res && res.message) {
      Message.success(res.message)
    } else {
      Message.success(wasEdit ? '编辑成功' : '新增成功')
    }
    getTableData()
    return true
  } catch {
    return false
  }
}

function close() {
  formRef.value?.resetFields?.()
  resetForm()
}

function onDelete(item: LcStudtClassItem) {
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除商品「${item.name}」吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      await handleDelete(() => baseAPI.delete({ ids: [String(item.cid)] } as any), { showModal: false })
    }
  })
}

function onMulDelete() {
  if (!selectedKeys.value.length) {
    return Message.warning('请选择删除项！')
  }
  return handleDelete(() => baseAPI.delete({ ids: (selectedKeys.value as any[]).map((k) => String(k)) } as any), { successTip: '批量删除成功！' })
}

function onBatchSelect(key: string | number | Record<string, any> | undefined) {
  onBatchToggle(String(key ?? ''))
}

function onBatchToggle(key: string) {
  if (!key) return
  if (!selectedKeys.value.length) {
    return Message.warning('请先勾选要设置的商品！')
  }
  const lastSep = key.lastIndexOf('_')
  const field = key.substring(0, lastSep)
  const value = Number(key.substring(lastSep + 1))
  classAPI.toggleFields({ ids: selectedKeys.value as number[], field: field as any, value: value as 0 | 1 })
    .then((res: any) => {
      Message.success(res?.message || '设置成功')
      getTableData()
    })
    .catch(() => {})
}

function onToggle(record: LcStudtClassItem, field: string, value: 0 | 1) {
  classAPI.toggleFields({ ids: [record.cid], field: field as any, value })
    .then((res: any) => {
      Message.success(res?.message || '设置成功')
      const row = tableData.value.find((r) => r.cid === record.cid)
      if (row) (row as any)[field] = value
    })
    .catch(() => {})
}
</script>

<style lang="scss" scoped>
.system-class-table {
  :deep(.arco-table-cell) {
    vertical-align: middle;
  }
}

.system-class-table__perm {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 10px;
  align-items: center;
  justify-content: center;
  max-width: 196px;
  padding: 6px 4px;
  margin: 0 auto;
}

.system-class-table__perm-switch {
  flex: 0 0 auto;
}

.quick-edit-trigger {
  display: flex;
  gap: 8px;
  align-items: center;
  width: 100%;
  min-height: 32px;
  padding: 0;
  font: inherit;
  color: var(--color-text-1);
  text-align: left;
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: var(--border-radius-small);

  span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .arco-icon {
    flex: none;
    color: var(--color-text-3);
  }

  &:hover,
  &:focus-visible {
    color: rgb(var(--primary-6));
    background: var(--color-fill-2);
  }
}

.quick-edit-trigger--price {
  justify-content: flex-end;
}

.quick-edit-cell {
  padding: 4px 0;
  text-align: left;
}

.quick-edit-cell__error {
  display: block;
  margin-top: 4px;
  font-size: 12px;
  color: rgb(var(--danger-6));
  white-space: normal;
}

.quick-edit-row-actions {
  display: flex;
  flex-direction: column;
  align-items: center;
}

.quick-edit-row-actions__pending {
  font-size: 12px;
  color: rgb(var(--orange-6));
}
</style>
