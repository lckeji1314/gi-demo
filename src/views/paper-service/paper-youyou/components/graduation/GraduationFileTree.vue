<script setup lang="ts">
import { IconFile, IconFolder } from '@arco-design/web-vue/es/icon'

export interface GraduationDeliveryNode {
  name: string
  children?: GraduationDeliveryNode[]
}

defineOptions({ name: 'GraduationFileTree' })
withDefaults(defineProps<{ nodes: GraduationDeliveryNode[], depth?: number }>(), { depth: 0 })
</script>

<template>
  <ul class="delivery-tree" :class="{ 'is-root': depth === 0 }" :role="depth === 0 ? 'tree' : 'group'">
    <li v-for="node in nodes" :key="node.name" role="treeitem" :aria-expanded="node.children ? true : undefined">
      <div class="tree-row" :class="{ 'is-folder': !!node.children }">
        <IconFolder v-if="node.children" class="tree-icon folder-icon" />
        <IconFile v-else class="tree-icon file-icon" />
        <span>{{ node.name }}</span>
      </div>
      <GraduationFileTree v-if="node.children" :nodes="node.children" :depth="depth + 1" />
    </li>
  </ul>
</template>

<style scoped lang="scss">
.delivery-tree {
  padding: 0;
  margin: 0 0 0 9px;
  list-style: none;
  border-left: 1px solid var(--color-border-2);

  &.is-root {
    margin-left: 0;
    border-left: 0;
  }
}

.tree-row {
  display: flex;
  gap: 8px;
  align-items: center;
  min-height: 30px;
  padding-left: 12px;
  font-size: 13px;
  line-height: 1.5;
  color: var(--color-text-2);
  overflow-wrap: anywhere;

  &.is-folder {
    font-weight: 600;
    color: var(--color-text-1);
  }
}

.tree-icon {
  flex: none;
  font-size: 15px;
}

.folder-icon {
  color: rgb(var(--primary-6));
}

.file-icon {
  color: var(--color-text-3);
}
</style>
