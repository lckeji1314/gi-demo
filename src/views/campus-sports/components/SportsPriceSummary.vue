<template>
  <div class="sports-price-summary">
    <div class="sports-price-summary__main">
      <span v-if="label" class="sports-price-summary__label">{{ label }}</span>
      <span class="sports-price-summary__value">￥{{ amount }}</span>
    </div>
    <div v-if="detail" class="sports-price-summary__detail">{{ detail }}</div>
    <slot></slot>
  </div>
</template>

<script setup lang="ts">
defineOptions({ name: 'SportsPriceSummary' })

withDefaults(defineProps<{
  amount: string | number
  label?: string
  detail?: string
}>(), {
  label: '预计总价',
  detail: ''
})
</script>

<style scoped>
.sports-price-summary {
  width: 100%;
  min-width: 0;
  padding: 10px 12px;
  background: rgb(var(--danger-6), 0.06);
  border: 1px solid rgb(var(--danger-6), 0.18);
  border-radius: 8px;
}

.sports-price-summary__main {
  display: flex;
  gap: 12px;
  align-items: baseline;
  justify-content: space-between;
}

.sports-price-summary__label {
  font-size: 14px;
  color: var(--color-text-2);
}

.sports-price-summary__value {
  font-size: 22px;
  font-weight: 700;
  line-height: 1.2;
  color: rgb(var(--danger-6));
  white-space: nowrap;
}

.sports-price-summary__detail {
  margin-top: 4px;
  font-size: 12px;
  color: var(--color-text-3);
  text-align: right;
}

@media (width <= 640px) {
  .sports-price-summary__main {
    flex-direction: column;
    gap: 4px;
    align-items: flex-start;
  }

  .sports-price-summary__detail {
    text-align: left;
  }
}
</style>
