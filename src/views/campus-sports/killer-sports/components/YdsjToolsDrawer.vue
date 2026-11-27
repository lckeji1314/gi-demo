<template>
  <a-drawer
    :visible="visible"
    title="杀手运动工具箱"
    :width="isMobileDrawer ? '100%' : '520px'"
    :footer="false"
    @update:visible="(val) => emit('update:visible', val)"
  >
    <a-space direction="vertical" fill :size="20">
      <a-alert>查看平台公告，输入学校全称查询价格。下单时以费用确认中的报价为准。</a-alert>
      <SportsToolboxPanel
        title="杀手运动"
        :announcement="announcement"
        :price-items="priceItems"
        :meta-items="priceItems.length ? [] : [{ label: '价格说明', value: '请查询学校对应的跑步单价' }]"
        @add="handleAdd"
      >
        <section class="query-price-box">
          <div class="query-price-title">
            <IconSearch aria-hidden="true" />
            <label for="killer-toolbox-school">学校查价</label>
          </div>
          <div class="query-price-form">
            <a-input
              id="killer-toolbox-school"
              v-model="querySchool"
              placeholder="请输入学校全称"
              allow-clear
              @press-enter="handleQueryPrice"
            />
            <a-button type="primary" :loading="queryLoading" @click="handleQueryPrice">
              查询
            </a-button>
          </div>
          <a-alert v-if="queryError" type="error" class="query-error">{{ queryError }}</a-alert>
        </section>
      </SportsToolboxPanel>
    </a-space>
  </a-drawer>
</template>

<script setup lang="ts">
import type { PriceInfo } from '@/apis/campus-sports/ydsj'
import { IconSearch } from '@arco-design/web-vue/es/icon'
import { computed, ref } from 'vue'
import { querySchoolPrice } from '@/apis/campus-sports/ydsj'
import SportsToolboxPanel from '../../components/SportsToolboxPanel.vue'

interface Props {
  visible: boolean
  announcement?: string
  basePrice?: number
  isMobileDrawer?: boolean
}

defineOptions({ name: 'YdsjToolsDrawer' })

withDefaults(defineProps<Props>(), {
  announcement: '',
  basePrice: 0,
  isMobileDrawer: false
})

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'add'): void
}>()

const querySchool = ref('')
const queryLoading = ref(false)
const priceResult = ref<PriceInfo | null>(null)
const queryError = ref('')

const priceItems = computed(() => {
  if (priceResult.value) {
    return [
      { label: '课外跑价格', price: priceResult.value.price, unit: '公里' },
      { label: '晨跑价格', price: priceResult.value.priceMorning, unit: '公里' }
    ]
  }
  return []
})

const handleAdd = () => {
  emit('update:visible', false)
  emit('add')
}

const handleQueryPrice = async () => {
  const school = querySchool.value.trim()
  if (!school) {
    queryError.value = '请输入学校名称'
    return
  }

  queryLoading.value = true
  queryError.value = ''
  priceResult.value = null

  try {
    const res = await querySchoolPrice(school)
    const data = res?.data || res
    if (data && data.length > 0) {
      priceResult.value = data[0]
    } else {
      queryError.value = '未找到该学校的定价'
    }
  } catch {
    queryError.value = '查询失败，请稍后重试'
  } finally {
    queryLoading.value = false
  }
}
</script>

<style scoped>
.query-price-box {
  padding: 14px 16px;
  margin-bottom: 16px;
  background: var(--color-fill-2);
  border-radius: 8px;
}

.query-price-title {
  display: flex;
  gap: 6px;
  align-items: center;
  margin-bottom: 12px;
  font-size: 15px;
  font-weight: 600;
  color: var(--color-text-1);
}

.query-price-form {
  display: flex;
  gap: 8px;
}

.query-price-form :deep(.arco-input-wrapper) {
  flex: 1;
  min-width: 0;
}

.query-error {
  margin-top: 12px;
}

@media (width <= 640px) {
  .query-price-form {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
