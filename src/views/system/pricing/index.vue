<template>
  <GiPageLayout margin>
    <div class="pricing-page">
      <a-tabs v-model:active-key="activeTab" v-mobile-tabs class="gi-mobile-tabs" size="large">
        <a-tab-pane key="product" title="商品定价管理">
          <ProductRule></ProductRule>
        </a-tab-pane>
        <a-tab-pane key="category" title="分类定价规则">
          <CategoryRule></CategoryRule>
        </a-tab-pane>
      </a-tabs>
    </div>
  </GiPageLayout>
</template>

<script setup lang="ts">
import GiPageLayout from '@/components/GiPageLayout/GiPageLayout.vue'
import CategoryRule from './CategoryRule.vue'
import ProductRule from './ProductRule.vue'

defineOptions({ name: 'SystemPricing' })

const activeTab = ref('product')
</script>

<style lang="scss" scoped>
.pricing-page {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
}
</style>
