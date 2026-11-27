<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <template #actions>
        <GiButton type="add" @click="onAdd"></GiButton>
        <GiButton type="delete" @click="onMulDelete"></GiButton>
      </template>

      <a-select v-model="queryParams.status" :options="statusOptions" placeholder="状态" allow-clear class="gi-filter-item"></a-select>
      <a-input v-model="queryParams.keyword" placeholder="搜索商品名称" allow-clear class="gi-filter-item keyword-input">
        <template #prefix><icon-search /></template>
      </a-input>

      <template #operations>
        <GiButton type="search" @click="search"></GiButton>
        <GiButton type="reset" @click="reset"></GiButton>
      </template>
    </GiFilterBar>

    <GiTable
      ref="tableRef"
      v-model:selected-keys="selectedKeys"
      class="gi_table"
      row-key="id"
      :data="tableData"
      :loading="loading"
      :scroll="tableScroll" :virtual-list-props="virtualProps"
      :pagination="pagination"
      :row-selection="{ type: 'checkbox', showCheckedAll: true }"
      @refresh="search"
    >
      <template #columns>
        <a-table-column title="排序" data-index="sort" :width="80" align="center" />
        <a-table-column title="名称" :width="220">
          <template #cell="{ record }">
            <div class="gi-h-scroll" style="max-width: 210px;">
              <a-space direction="vertical" :size="0">
                <span class="gi-ellipsis" :title="record.agent_class_name">{{ record.agent_class_name || '-' }}</span>
                <a-image
                  v-if="record.agent_class_image"
                  :src="thumbUrl(record.agent_class_image, 128)"
                  :alt="record.agent_class_name"
                  width="48"
                  height="48"
                  fit="cover"
                  style=" margin-top: 4px;border-radius: 4px;"
                  :preview-popup-height="300"
                  :preview-props="{ src: record.agent_class_image }"
                />
              </a-space>
            </div>
          </template>
        </a-table-column>
        <a-table-column title="原商品" :width="200">
          <template #cell="{ record }">
            <div class="gi-h-scroll" style="max-width: 190px;" :title="productMap.get(String(record.cid))?.name">
              <span v-if="productMap.get(String(record.cid))?.is_pledge" class="gi-badge-gold">密价</span>
              {{ productMap.get(String(record.cid))?.name || '-' }}
            </div>
          </template>
        </a-table-column>
        <a-table-column title="售价" :width="120" align="right">
          <template #cell="{ record }">
            <a-typography-text style="font-family: 'DIN Alternate', sans-serif; font-weight: bold; color: rgb(var(--danger-6));">
              ¥{{ Number(record.agent_class_price).toFixed(2) }}
            </a-typography-text>
          </template>
        </a-table-column>
        <a-table-column title="销量" data-index="sales" :width="80" align="center" />
        <a-table-column title="状态" :width="90" align="center">
          <template #cell="{ record }">
            <GiCellStatus :status="Number(record.agent_class_status) === 1 ? 1 : 0"></GiCellStatus>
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

    <AddProductModal ref="AddProductModalRef" :products="productList" @save-success="search"></AddProductModal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { UserClassItem } from '@/apis/mall/type'
import { Modal } from '@arco-design/web-vue'
import { IconDelete, IconDown, IconEdit } from '@arco-design/web-vue/es/icon'
import { mallAPI } from '@/apis/mall'
import { useTable, useTableVirtual } from '@/hooks'
import { thumbUrl } from '@/utils/thumb'

const { tableScroll, virtualProps } = useTableVirtual(1000)
import http from '@/utils/http'
import AddProductModal from './AddProductModal.vue'

defineOptions({ name: 'MallProduct' })

const AddProductModalRef = useTemplateRef('AddProductModalRef')
const tableRef = useTemplateRef('tableRef')

// 商品列表（从 /order/products?categoryId=all 获取）
interface ProductItem {
  cid: number
  name: string
  is_pledge?: boolean
  price: string
  content: string
  fenlei: string
}

const productList = ref<ProductItem[]>([])
const productMap = computed(() => {
  const m = new Map<string, ProductItem>()
  for (const p of productList.value) {
    m.set(String(p.cid), p)
  }
  return m
})

const statusOptions = [
  { label: '启用', value: 1 },
  { label: '禁用', value: 0 }
]

const queryParams = reactive({
  keyword: '',
  status: undefined as number | undefined
})

const {
  loading,
  tableData,
  pagination,
  search,
  handleDelete,
  selectedKeys,
  fixed
} = useTable(
  (p) =>
    mallAPI.getUserClassList({
      keyword: queryParams.keyword || undefined,
      status: queryParams.status,
      page: p.page,
      pageSize: p.pageSize
    }),
  {
    immediate: true,
    rowKey: 'id',
    formatResult: (records: any[]) => records || []
  }
)

async function fetchProductList() {
  try {
    const res: any = await http.get('/order/products', { categoryId: 'all' })
    if (res?.success && Array.isArray(res.data)) {
      productList.value = res.data.map((p: any) => ({
        cid: Number(p.cid),
        name: String(p.name || ''),
        is_pledge: !!p.is_pledge,
        price: String(p.price || '0'),
        content: String(p.content || ''),
        fenlei: String(p.fenlei || '')
      }))
    }
  } catch {
    // ignore
  }
}

onMounted(() => {
  fetchProductList()
})

const reset = () => {
  queryParams.keyword = ''
  queryParams.status = undefined
  search()
}

const onAdd = () => {
  AddProductModalRef.value?.add()
}

const onEdit = (item: UserClassItem) => {
  AddProductModalRef.value?.edit(item)
}

const onDelete = (item: UserClassItem) => {
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除商品「${item.agent_class_name}」吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      await handleDelete(() => mallAPI.deleteUserClass([item.id]), { showModal: false })
    }
  })
}

const onMulDelete = async () => {
  if (!selectedKeys.value.length) return
  return handleDelete(() => mallAPI.deleteUserClass(selectedKeys.value as number[]), { successTip: '批量删除成功！' })
}
</script>

<style lang="scss" scoped>
.gi-ellipsis {
  display: inline-block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 黑金尊贵风徽章 */
.gi-badge-gold {
  display: inline-block;
  padding: 1px 6px;
  margin-right: 6px;
  font-size: 12px;
  font-weight: bold;
  line-height: 1.4;
  vertical-align: middle;
  color: #fff;
  text-shadow: 0 1px 1px rgb(0 0 0 / 10%);
  background: linear-gradient(135deg, #F9D423 0%, #FF4E50 100%);
  border-radius: 4px;
  box-shadow: 0 2px 4px rgb(255 78 80 / 20%);
}
</style>
