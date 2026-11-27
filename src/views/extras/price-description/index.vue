<template>
  <GiPageLayout margin>
    <GiFilterBar>
      <a-input
        v-model="queryParams.keyword"
        placeholder="请输入关键词搜索"
        allow-clear
        class="gi-filter-item"
        @press-enter="search"
      />
      <a-select
        v-model="queryParams.category_id"
        placeholder="请选择分类"
        allow-clear
        class="gi-filter-item"
      >
        <a-option v-for="item in categoryList" :key="item.id" :value="item.id">
          {{ item.name }}
        </a-option>
      </a-select>

      <template #operations>
        <a-button type="primary" @click="search">
          <template #icon><icon-search /></template>
          搜索
        </a-button>
        <a-button @click="reset">
          <template #icon><icon-refresh /></template>
          重置
        </a-button>
      </template>
    </GiFilterBar>

    <GiTable
      class="gi_table"
      row-key="id"
      :data="tableData"
      :pagination="pagination"
      :loading="loading"
      :scroll="tableScroll" :virtual-list-props="virtualProps"
      @refresh="search"
    >
      <template #columns>
        <a-table-column title="项目ID" data-index="id" :width="100" align="center" />
        <a-table-column title="分类ID" data-index="category_id" :width="100" align="center" />
        <a-table-column title="项目名称" :width="150">
          <template #cell="{ record }">
            <span v-if="record.is_pledge" class="gi-badge-gold">密价</span>
            {{ record.name }}
          </template>
        </a-table-column>
        <a-table-column title="项目说明" data-index="content" />
        <a-table-column title="我的价格" data-index="price" :width="120" align="right">
          <template #cell="{ record }">
            <span :class="{ 'text-danger': record.price < 0 }">
              {{ record.price?.toFixed(2) || '0.00' }}
            </span>
          </template>
        </a-table-column>
      </template>
    </GiTable>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { CategoryItem, PriceDescriptionParams } from '@/apis/extras'
import { onMounted } from 'vue'
import { getCategories, getPriceDescriptions } from '@/apis/extras'
import { useTable, useTableVirtual } from '@/hooks'

const { tableScroll, virtualProps } = useTableVirtual(1000)

defineOptions({ name: 'ExtrasPriceDescription' })

const queryParams = reactive({
  keyword: '',
  category_id: undefined as number | undefined
})

// 分类列表
const categoryList = ref<CategoryItem[]>([])

// 缓存 key 和过期时间（1小时）
const CATEGORIES_CACHE_KEY = 'price_description_categories'
const CATEGORIES_CACHE_DURATION = 60 * 60 * 1000 // 1小时

// 获取分类列表（带本地缓存）
const fetchCategories = async () => {
  const cached = localStorage.getItem(CATEGORIES_CACHE_KEY)
  if (cached) {
    try {
      const cacheData = JSON.parse(cached)
      if (cacheData.data && Array.isArray(cacheData.data) && cacheData.timestamp) {
        const now = Date.now()
        if (now - cacheData.timestamp < CATEGORIES_CACHE_DURATION) {
          categoryList.value = cacheData.data
          return
        }
      }
    } catch {
      // 解析失败，重新获取
    }
  }

  try {
    const res = await getCategories({ status: 1 })
    categoryList.value = (res.data as unknown as CategoryItem[]) || []
    localStorage.setItem(
      CATEGORIES_CACHE_KEY,
      JSON.stringify({ data: res.data || [], timestamp: Date.now() })
    )
  } catch {
    // 获取分类失败，拦截器会显示错误提示
  }
}

// 页面加载时获取分类
onMounted(() => {
  fetchCategories()
})

// 使用 useTable hook
const { loading, tableData, pagination, search } = useTable(
  (p) => {
    const params: PriceDescriptionParams = {
      keyword: queryParams.keyword || undefined,
      category_id: queryParams.category_id,
      ...p
    }
    if (!params.keyword) delete params.keyword
    if (!params.category_id) delete params.category_id
    return getPriceDescriptions(params)
  },
  { immediate: true, rowKey: 'id' }
)

// 重置
const reset = () => {
  queryParams.keyword = ''
  queryParams.category_id = undefined
  search()
}
</script>

<style lang="scss" scoped>
.text-danger {
  color: rgb(var(--red-6));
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
