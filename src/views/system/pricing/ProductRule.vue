<template>
  <div class="product-rule">
    <GiFilterBar>
      <template #actions>
        <a-button type="primary" @click="batchPriceVisible = true">批量生成价格</a-button>
        <a-button @click="importCostVisible = true">导入成本</a-button>
        <a-button @click="onRecompute">重算成本</a-button>
      </template>

      <a-input v-model="query.name" placeholder="商品名称" allow-clear class="gi-filter-item" @press-enter="search"></a-input>
      <a-input-number v-model="query.cid" placeholder="商品ID" allow-clear :precision="0" class="gi-filter-item" @press-enter="search"></a-input-number>
      <a-select
        v-model="query.fenlei"
        :options="fenleiOptions"
        placeholder="分类"
        allow-clear
        class="gi-filter-item"
      ></a-select>
      <a-select
        v-model="query.join_secret"
        :options="yesNoOptions"
        placeholder="进密价"
        allow-clear
        class="gi-filter-item"
      ></a-select>
      <a-select
        v-model="query.join_activity"
        :options="yesNoOptions"
        placeholder="进活动"
        allow-clear
        class="gi-filter-item"
      ></a-select>

      <template #operations>
        <a-button type="primary" @click="search">查询</a-button>
        <a-button @click="onReset">重置</a-button>
      </template>
    </GiFilterBar>

    <!-- 数据表格 -->
    <GiTable
      class="gi_table"
      row-key="cid"
      :data="tableData"
      :loading="loading"
      :pagination="pagination"
      @refresh="search"
    >
      <template #columns>
        <a-table-column title="商品ID" data-index="cid" :width="90" align="center"></a-table-column>
        <a-table-column title="商品名称" data-index="name" :width="180" ellipsis tooltip></a-table-column>
        <a-table-column title="分类" data-index="fenlei_name" :width="120" align="center"></a-table-column>
        <a-table-column title="成本价" data-index="cost_price" :width="100" align="center"></a-table-column>
        <a-table-column title="活动密价" data-index="activity_secret_price" :width="100" align="center">
          <template #cell="{ record }">
            {{ record.activity_secret_price || '-' }}
          </template>
        </a-table-column>
        <a-table-column title="稳定密价" data-index="stable_secret_price" :width="100" align="center">
          <template #cell="{ record }">
            {{ record.stable_secret_price || '-' }}
          </template>
        </a-table-column>
        <a-table-column title="进密价" :width="90" align="center">
          <template #cell="{ record }">
            <a-tag :color="record.join_secret ? 'green' : 'gray'">{{ record.join_secret ? '是' : '否' }}</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="进活动" :width="90" align="center">
          <template #cell="{ record }">
            <a-tag :color="record.join_activity ? 'green' : 'gray'">{{ record.join_activity ? '是' : '否' }}</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="手动报价" :width="90" align="center">
          <template #cell="{ record }">
            <a-tag :color="record.manual_quote ? 'blue' : 'gray'">{{ record.manual_quote ? '是' : '否' }}</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="风险" :width="120" align="center">
          <template #cell="{ record }">
            <a-tag v-if="record.risk_message" :color="riskColor(record.risk_level)">{{ record.risk_message }}</a-tag>
            <span v-else>-</span>
          </template>
        </a-table-column>
        <a-table-column title="操作" :width="90" align="center" fixed="right">
          <template #cell="{ record }">
            <a-button type="primary" size="mini" @click="openOverride(record)">设置</a-button>
          </template>
        </a-table-column>
      </template>
    </GiTable>

    <!-- 弹窗 -->
    <BatchPriceModal v-model:visible="batchPriceVisible" :fenlei-options="fenleiOptions" @success="search"></BatchPriceModal>
    <ImportCostModal v-model:visible="importCostVisible" @success="search"></ImportCostModal>
    <ProductOverrideModal v-model:visible="overrideVisible" :record="currentRecord" @success="search"></ProductOverrideModal>
  </div>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { fenleiAPI } from '@/apis/system/pledge'
import type { PricingProductItem } from '@/apis/system/pricing'
import { pricingProductAPI } from '@/apis/system/pricing'
import { useTable } from '@/hooks'
import BatchPriceModal from './components/BatchPriceModal.vue'
import ImportCostModal from './components/ImportCostModal.vue'
import ProductOverrideModal from './components/ProductOverrideModal.vue'

defineOptions({ name: 'PricingProductRule' })

const fenleiOptions = ref<{ label: string; value: number }[]>([])

const yesNoOptions = [
  { label: '是', value: 1 },
  { label: '否', value: 0 }
]

const query = reactive({
  name: '',
  cid: undefined as number | undefined,
  fenlei: undefined as number | undefined,
  join_secret: undefined as number | undefined,
  join_activity: undefined as number | undefined
})

const { loading, tableData, pagination, search } = useTable(
  (page) => pricingProductAPI.getList({ ...query, page: page.page, pageSize: page.pageSize }),
  { immediate: true, rowKey: 'cid' }
)

const onReset = () => {
  query.name = ''
  query.cid = undefined
  query.fenlei = undefined
  query.join_secret = undefined
  query.join_activity = undefined
  search()
}

const onRecompute = async () => {
  try {
    await pricingProductAPI.recomputeCost()
    Message.success('重算成本成功')
    search()
  } catch {
    // ignore
  }
}

const batchPriceVisible = ref(false)
const importCostVisible = ref(false)
const overrideVisible = ref(false)
const currentRecord = ref<PricingProductItem | undefined>(undefined)

const openOverride = (record: PricingProductItem) => {
  currentRecord.value = record
  overrideVisible.value = true
}

const riskColor = (level?: string): string => {
  if (level === 'loss') return 'red'
  if (level === 'below_target') return 'orange'
  if (level === 'ok') return 'green'
  return 'gray'
}

onMounted(async () => {
  try {
    const res = await fenleiAPI.getOptions()
    if (res.data) {
      fenleiOptions.value = res.data.map((item) => ({
        label: item.name,
        value: item.id
      }))
    }
  } catch {
    // ignore
  }
})
</script>

