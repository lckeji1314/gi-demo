<template>
  <a-tag class="sports-price-tag" :color="color" :size="size">
    <span v-if="label" class="sports-price-tag__label">{{ label }}: </span>
    <span v-if="currency">￥</span>{{ displayPrice }}
    <span v-if="unit" class="sports-price-tag__unit"> / {{ unit }}</span>
  </a-tag>
</template>

<script setup lang="ts">
import { computed } from 'vue'

defineOptions({ name: 'SportsPriceTag' })

const props = withDefaults(defineProps<{
  price?: string | number
  unit?: string
  label?: string
  color?: string
  size?: 'small' | 'medium' | 'large'
  currency?: boolean
}>(), {
  price: 0,
  unit: '',
  label: '',
  color: 'orange',
  size: 'small',
  currency: true
})

const displayPrice = computed(() => {
  const text = String(props.price ?? '').trim()
  return text || '0'
})
</script>

<style scoped>
.sports-price-tag {
  flex-shrink: 0;
  font-weight: 600;
  white-space: nowrap;
}

.sports-price-tag__label,
.sports-price-tag__unit {
  font-weight: 500;
}
</style>
