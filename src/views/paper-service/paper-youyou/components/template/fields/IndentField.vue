<template>
  <div class="field-line">
    <label class="field-line-label" :style="{ width: `${labelWidth}px` }">{{ label }}</label>
    <a-input-number
      :model-value="value"
      :min="min"
      :max="max"
      :step="step"
      size="small"
      class="num"
      @update:model-value="(v) => emit('update:value', v ?? 0)"
    />
    <a-select
      :model-value="unit"
      size="small"
      class="unit"
      @update:model-value="(v) => emit('update:unit', v as string)"
    >
      <a-option v-for="opt in INDENT_UNIT_OPTIONS" :key="opt.value" :value="opt.value">{{ opt.label }}</a-option>
    </a-select>
  </div>
</template>

<script setup lang="ts">
import { INDENT_UNIT_OPTIONS } from '../templateConfig'

defineOptions({ name: 'IndentField' })

withDefaults(defineProps<{
  value: number
  unit: string
  label: string
  min?: number
  max?: number
  step?: number
  labelWidth?: number
}>(), { min: 0, max: 10, step: 1, labelWidth: 80 })

const emit = defineEmits<{
  (e: 'update:value', v: number): void
  (e: 'update:unit', v: string): void
}>()
</script>

<style scoped lang="scss">
.field-line {
  display: flex;
  align-items: center;
  margin-bottom: 14px;
}

.field-line-label {
  flex: none;
  margin-right: 10px;
  font-size: 0.8125rem;
  color: var(--color-text-2);
  text-align: right;
}

.num {
  width: 100px;
}

.unit {
  width: 80px;
  margin-left: 8px;
}
</style>
