<template>
  <div class="sports-option-label">
    <span class="sports-option-label__name">{{ name }}</span>
    <SportsPriceTag
      :price="price"
      :unit="unit"
      :currency="currency"
      :color="color"
      size="small"
    />
  </div>
</template>

<script setup lang="ts">
import SportsPriceTag from './SportsPriceTag.vue'

defineOptions({ name: 'SportsOptionLabel' })

withDefaults(defineProps<{
  name: string
  price?: string | number
  unit?: string
  currency?: boolean
  color?: string
}>(), {
  price: 0,
  unit: '',
  currency: true,
  color: 'orange'
})
</script>

<style scoped>
.sports-option-label {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  min-width: 0;
}

.sports-option-label__name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
