<template>
  <div class="field-line">
    <label class="field-line-label" :style="{ width: `${labelWidth}px` }">行距</label>
    <a-select v-model="m.lineHeightType" size="small" class="lh-type" @change="onTypeChange">
      <a-option v-for="opt in options" :key="opt.value" :value="opt.value">{{ opt.label }}</a-option>
    </a-select>
    <template v-if="m.lineHeightType === 'multiple'">
      <a-input-number
        v-model="m.lineHeightMultiple"
        :min="0.5"
        :max="10"
        :step="0.5"
        size="small"
        class="lh-num"
      />
      <span class="lh-unit">倍</span>
    </template>
    <template v-else-if="m.lineHeightType === 'fixed' || m.lineHeightType === 'minimum'">
      <a-input-number
        v-model="m.lineHeightValue"
        :min="1"
        :max="100"
        :step="1"
        size="small"
        class="lh-num"
      />
      <span class="lh-unit">磅</span>
    </template>
  </div>
</template>

<script setup lang="ts">
import type { SelectOption } from '../templateConfig'
import { LINE_HEIGHT_TYPE_OPTIONS, syncLineHeight } from '../templateConfig'

defineOptions({ name: 'LineHeightField' })

// modelValue 为被编辑的格式节点（含 lineHeightType / lineHeightMultiple / lineHeightValue / lineHeight）。
// 直接对该对象做属性写入（保持与 vendor 行为一致）。
const props = withDefaults(defineProps<{
  modelValue: Record<string, any>
  options?: SelectOption[]
  labelWidth?: number
}>(), {
  options: () => LINE_HEIGHT_TYPE_OPTIONS,
  labelWidth: 80
})
const m = props.modelValue

// 摘要专用类型（single/1.5lines/double）不参与 lineHeight 数值同步，
// 仅在标准类型（1/1.5/2/multiple/fixed/minimum）时同步，与 vendor 一致。
function onTypeChange() {
  const t = props.modelValue.lineHeightType
  if (t === '1' || t === '1.5' || t === '2' || t === 'multiple' || t === 'fixed' || t === 'minimum') {
    syncLineHeight(props.modelValue)
  }
}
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

.lh-type {
  width: 120px;
}

.lh-num {
  width: 90px;
  margin-left: 8px;
}

.lh-unit {
  margin-left: 5px;
  font-size: 0.8125rem;
  color: var(--color-text-2);
}
</style>
