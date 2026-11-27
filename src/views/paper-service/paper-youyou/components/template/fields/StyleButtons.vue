<template>
  <div class="field-line">
    <label class="field-line-label" :style="{ width: `${labelWidth}px` }">样式</label>
    <a-space>
      <a-button
        size="small"
        :type="n.bold ? 'primary' : 'secondary'"
        class="bold"
        @click="n.bold = !n.bold"
      >
        粗体
      </a-button>
      <a-button
        size="small"
        :type="n.italic ? 'primary' : 'secondary'"
        class="italic"
        @click="n.italic = !n.italic"
      >
        斜体
      </a-button>
      <a-button
        size="small"
        :type="n.underline ? 'primary' : 'secondary'"
        class="underline"
        @click="n.underline = !n.underline"
      >
        下划线
      </a-button>
    </a-space>
  </div>
</template>

<script setup lang="ts">
defineOptions({ name: 'StyleButtons' })

// node 为被编辑节点（含 bold/italic/underline）。按引用就地编辑——同一响应式对象由 TemplateEditorDialog 持有。
const props = withDefaults(defineProps<{ node: Record<string, any>, labelWidth?: number }>(), { labelWidth: 80 })
const n = props.node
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

.bold {
  font-weight: bold;
}

.italic {
  font-style: italic;
}

.underline {
  text-decoration: underline;
}
</style>
