<script setup lang="ts">
import type { QuickEditErrors, QuickEditField, QuickEditValues } from './quickEdit'
import type { ClassQuickUpdateItem } from '@/apis/system/class'
import { computed, reactive, ref } from 'vue'
import { validateQuickPatch } from './quickEdit'

const props = defineProps<{
  selectedCount: number
  dirtyCount: number
  selectedDirtyCount: number
  saving: boolean
  loading: boolean
}>()
const emit = defineEmits<{
  'apply': [values: Omit<ClassQuickUpdateItem, 'cid'>]
  'save-selected': []
  'save-all': []
  'discard': []
  'exit': []
}>()

const fields = reactive<Record<QuickEditField, boolean>>({ name: false, price: false, status: false })
const values = reactive<QuickEditValues>({ name: '', price: '', status: 1 })
const errors = ref<QuickEditErrors>({})
const hasFields = computed(() => Object.values(fields).some(Boolean))
const disabled = computed(() => props.saving || props.loading)

function apply() {
  const patch: Omit<ClassQuickUpdateItem, 'cid'> = {}
  if (fields.name) patch.name = values.name.trim()
  if (fields.price) patch.price = values.price.trim()
  if (fields.status) patch.status = values.status
  errors.value = validateQuickPatch(patch)
  if (disabled.value || !props.selectedCount || !hasFields.value || Object.keys(errors.value).length) return
  emit('apply', patch)
}
</script>

<template>
  <section class="quick-edit-bar" aria-label="商品快捷编辑">
    <div class="quick-edit-bar__header">
      <div class="quick-edit-bar__summary" role="status">
        <strong>快捷编辑</strong>
        <span>已选 {{ selectedCount }} 项</span>
        <a-tag v-if="dirtyCount" color="orange">{{ dirtyCount }} 项待保存（含其他页）</a-tag>
      </div>
      <a-space wrap>
        <a-button size="small" :disabled="disabled || !dirtyCount" @click="emit('discard')">撤销全部</a-button>
        <a-button size="small" :disabled="disabled || !!dirtyCount" @click="emit('exit')">退出编辑</a-button>
        <a-button size="small" :disabled="disabled || !selectedDirtyCount" @click="emit('save-selected')">
          保存所选（{{ selectedDirtyCount }}）
        </a-button>
        <a-button type="primary" size="small" :loading="saving" :disabled="disabled || !dirtyCount" @click="emit('save-all')">
          保存全部（{{ dirtyCount }}）
        </a-button>
      </a-space>
    </div>
    <p class="quick-edit-bar__hint">直接在表格中修改，按 Enter 保存当前行。也可勾选商品和下方字段，统一填入后保存。</p>
    <div class="quick-edit-bar__fields">
      <div class="quick-edit-bar__field">
        <a-checkbox v-model="fields.name" :disabled="disabled">统一名称</a-checkbox>
        <a-input v-model="values.name" :input-attrs="{ 'aria-label': '统一商品名称' }" placeholder="输入统一名称" :disabled="disabled || !fields.name"
          :error="fields.name && !!errors.name" @input="errors.name = undefined" @press-enter="apply" />
        <span v-if="fields.name && errors.name" class="quick-edit-bar__error" role="alert">{{ errors.name }}</span>
      </div>
      <div class="quick-edit-bar__field">
        <a-checkbox v-model="fields.price" :disabled="disabled">统一价格</a-checkbox>
        <a-input v-model="values.price" :input-attrs="{ 'aria-label': '统一商品价格', 'inputmode': 'decimal' }" placeholder="输入统一价格" :disabled="disabled || !fields.price"
          :error="fields.price && !!errors.price" @input="errors.price = undefined" @press-enter="apply" />
        <span v-if="fields.price && errors.price" class="quick-edit-bar__error" role="alert">{{ errors.price }}</span>
      </div>
      <div class="quick-edit-bar__field">
        <a-checkbox v-model="fields.status" :disabled="disabled">统一状态</a-checkbox>
        <a-select v-model="values.status" aria-label="统一商品状态" :disabled="disabled || !fields.status"
          :options="[{ label: '上架', value: 1 }, { label: '下架', value: 0 }]" />
      </div>
      <a-button class="quick-edit-bar__apply" type="outline" :disabled="disabled || !selectedCount || !hasFields" @click="apply">
        填入所选 {{ selectedCount }} 项
      </a-button>
    </div>
  </section>
</template>

<style lang="scss" scoped>
.quick-edit-bar {
  flex: none;
  padding: 16px;
  margin-bottom: 12px;
  color: var(--color-text-1);
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: var(--border-radius-medium);
}

.quick-edit-bar__header,
.quick-edit-bar__summary {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: center;
}

.quick-edit-bar__header {
  justify-content: space-between;
}

.quick-edit-bar__hint {
  margin: 10px 0 12px;
  color: var(--color-text-2);
}

.quick-edit-bar__fields {
  display: grid;
  grid-template-columns: minmax(160px, 2fr) minmax(130px, 1fr) minmax(110px, 1fr) auto;
  gap: 12px;
  align-items: start;
}

.quick-edit-bar__field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.quick-edit-bar__apply {
  margin-top: 26px;
}

.quick-edit-bar__error {
  font-size: 12px;
  color: rgb(var(--danger-6));
}

@media (width <= 768px) {
  .quick-edit-bar__fields {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (width <= 480px) {
  .quick-edit-bar__fields {
    grid-template-columns: minmax(0, 1fr);
  }

  .quick-edit-bar__apply {
    margin-top: 0;
  }
}
</style>
