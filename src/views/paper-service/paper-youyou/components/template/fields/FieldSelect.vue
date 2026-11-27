<template>
  <div class="field-line">
    <label class="field-line-label" :style="{ width: `${labelWidth}px` }">{{ label }}</label>
    <a-select
      :model-value="modelValue"
      size="small"
      class="field-line-control"
      @update:model-value="(v) => emit('update:modelValue', v as string | number)"
    >
      <a-option v-for="opt in options" :key="String(opt.value)" :value="opt.value">{{ opt.label }}</a-option>
    </a-select>
  </div>
</template>

<script setup lang="ts">
import type { SelectOption } from '../templateConfig'

defineOptions({ name: 'FieldSelect' })

withDefaults(defineProps<{
  modelValue: string | number
  label: string
  options: SelectOption<any>[]
  labelWidth?: number
}>(), { labelWidth: 80 })

const emit = defineEmits<{ (e: 'update:modelValue', v: string | number): void }>()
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

.field-line-control {
  flex: 1;
}
</style>
