<template>
  <div>
    <a-divider orientation="left">商品同步字段映射</a-divider>
    <div style="margin-bottom: 8px; font-size: 13px; color: var(--color-text-3);">
      填写上游接口返回的数组路径和各字段名，同步时按此遍历提取。
    </div>
    <a-form-item label="数组路径 (Array Path)" tooltip="商品数组在响应里的路径，如 data 或 list">
      <a-input v-model="config.arrayPath" placeholder="例如: data 或 list" />
    </a-form-item>
    <a-row :gutter="16">
      <a-col v-for="f in getclassFields" :key="f.key" :span="12">
        <a-form-item :label="f.label">
          <a-input v-model="config.map[f.key]" :placeholder="`上游返回的字段名，如 ${f.key}`" />
        </a-form-item>
      </a-col>
    </a-row>
  </div>
</template>

<script setup lang="ts">
type GetclassMap = Record<'cid' | 'sort' | 'name' | 'cost' | 'content' | 'remarks', string>

type GetclassConfig = {
  arrayPath: string
  map: GetclassMap
}

defineProps<{
  config: GetclassConfig
}>()

const getclassFields: { key: keyof GetclassMap, label: string }[] = [
  { key: 'cid', label: '商品ID (cid)' },
  { key: 'sort', label: '排序 (sort)' },
  { key: 'name', label: '名称 (name)' },
  { key: 'cost', label: '成本 (cost)' },
  { key: 'content', label: '说明 (content)' },
  { key: 'remarks', label: '备注 (remarks)' }
]
</script>
