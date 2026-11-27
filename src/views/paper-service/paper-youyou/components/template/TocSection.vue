<template>
  <div class="tpl-section">
    <div class="section-head">
      <h3>目录格式设置</h3>
      <p>设置目录标题和各级条目的格式</p>
    </div>

    <!-- 目录标题格式 -->
    <div class="block shaded">
      <div class="block-title">目录标题格式</div>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="toc.title.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="toc.title.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <LineHeightField v-model="toc.title" />
        </a-col>
        <a-col :span="12">
          <div class="field-line">
            <label class="line-label">加粗</label>
            <a-switch v-model="toc.title.bold" />
          </div>
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <SpaceField v-model:value="toc.title.spaceBefore" v-model:unit="toc.title.spaceBeforeUnit" label="段前间距" />
        </a-col>
        <a-col :span="12">
          <SpaceField v-model:value="toc.title.spaceAfter" v-model:unit="toc.title.spaceAfterUnit" label="段后间距" />
        </a-col>
      </a-row>
    </div>

    <!-- 各级条目格式 -->
    <div v-for="lvl in levels" :key="lvl.key" class="block">
      <div class="block-title">{{ lvl.label }}</div>
      <a-row :gutter="16">
        <a-col :span="8">
          <FieldSelect v-model="toc[lvl.key].fontFamily" label="字体" :label-width="50" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="8">
          <FieldSelect v-model="toc[lvl.key].fontSize" label="字号" :label-width="50" :options="FONT_SIZE_OPTIONS" />
        </a-col>
        <a-col :span="8">
          <div class="field-line">
            <label class="line-label sm">加粗</label>
            <a-switch v-model="toc[lvl.key].bold" />
          </div>
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="24">
          <LineHeightField v-model="toc[lvl.key]" :label-width="50" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <SpaceField
            v-model:value="toc[lvl.key].spaceBefore"
            v-model:unit="toc[lvl.key].spaceBeforeUnit"
            label="段前间距"
            :label-width="70"
          />
        </a-col>
        <a-col :span="12">
          <SpaceField
            v-model:value="toc[lvl.key].spaceAfter"
            v-model:unit="toc[lvl.key].spaceAfterUnit"
            label="段后间距"
            :label-width="70"
          />
        </a-col>
      </a-row>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { TemplateConfig } from './templateConfig'
import { computed } from 'vue'
import FieldSelect from './fields/FieldSelect.vue'
import LineHeightField from './fields/LineHeightField.vue'
import SpaceField from './fields/SpaceField.vue'
import { FONT_FAMILY_OPTIONS, FONT_SIZE_OPTIONS } from './templateConfig'

defineOptions({ name: 'TocSection' })

const props = defineProps<{ config: TemplateConfig }>()
const toc = computed(() => props.config.tableOfContents)

const levels = [
  { key: 'level1', label: '一级条目格式' },
  { key: 'level2', label: '二级条目格式' },
  { key: 'level3', label: '三级条目格式' }
] as const
</script>

<style scoped lang="scss">
@use './section';

.block {
  padding: 16px;
  margin-bottom: 18px;
  border: 1px solid var(--color-border-2);
  border-radius: 8px;

  &.shaded {
    background: var(--color-fill-1);
  }

  .block-title {
    margin-bottom: 14px;
    font-size: 0.9375rem;
    font-weight: 600;
    color: var(--color-text-1);
  }
}

.field-line {
  display: flex;
  align-items: center;
  margin-bottom: 14px;
}

.line-label {
  flex: none;
  width: 80px;
  margin-right: 10px;
  font-size: 0.8125rem;
  color: var(--color-text-2);
  text-align: right;

  &.sm {
    width: 50px;
  }
}
</style>
