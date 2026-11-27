<template>
  <div style="display:flex;gap:8px;align-items:center;margin-bottom:12px;">
    <a-input v-model="modelValue.key" placeholder="参数名" style="width: 160px;" />
    <a-select v-model="modelValue.source" :options="sourceOptions" style="width: 140px;" placeholder="来源" />

    <template v-if="modelValue.source === 'const'">
      <a-input v-model="modelValue.value" placeholder="填写固定值" style="flex: 1;" />
    </template>

    <template v-else-if="modelValue.source === 'ddremark'">
      <a-select v-model="modelValue.remarkMode" :options="remarkModeOptions" style="width: 120px;" />
      <a-input v-if="modelValue.remarkMode === 'extract'" v-model="modelValue.field" placeholder="输入要提取的字段名 (如: score)" style="flex: 1;" />
      <a-input v-if="modelValue.remarkMode === 'exclude'" v-model="modelValue.field" placeholder="排除字段 (如: city,remark)" style="flex: 1;" />
      <span v-if="modelValue.remarkMode === 'all'" style="flex: 1; font-size: 13px; color: var(--color-text-3);">发送完整的备注 JSON 字符串</span>
    </template>

    <template v-else>
      <a-select v-model="modelValue.field" :options="fieldOptions" style="flex: 1;" placeholder="选择对应字段" />
    </template>

    <a-button type="text" status="danger" @click="$emit('remove')">删除</a-button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

type TemplateValueSource = 'const' | 'huoyuan' | 'order' | 'input' | 'ddremark' | 'orderform'
type RemarkMode = 'all' | 'extract' | 'exclude'

type ParamRow = {
  key: string
  source: TemplateValueSource
  remarkMode?: RemarkMode
  field?: string
  value?: string
}

defineProps<{
  modelValue: ParamRow
  sourceOptions: Array<{ label: string, value: string }>
  fieldOptions: Array<{ label: string, value: string }>
}>()

defineEmits<{
  remove: []
}>()

const remarkModeOptions = [
  { label: '整体JSON', value: 'all' },
  { label: '提取字段', value: 'extract' },
  { label: '排除字段', value: 'exclude' }
]
</script>
