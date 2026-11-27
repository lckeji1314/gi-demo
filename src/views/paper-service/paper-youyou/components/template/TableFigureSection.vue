<template>
  <div class="tpl-section">
    <p class="hint-text">设置表格标题、图表标题和表格内容的格式</p>

    <!-- 预览 -->
    <div class="preview-box light">
      <div :style="tableTitleStyle">表 1 示例表格标题</div>
      <table class="preview-table">
        <thead>
          <tr :style="{ fontWeight: tf.tableContent.headerBold ? 'bold' : 'normal' }">
            <th v-for="c in ['列1', '列2', '列3']" :key="c" :style="tableCellStyle">{{ c }}</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td v-for="c in ['数据1', '数据2', '数据3']" :key="c" :style="tableCellStyle">{{ c }}</td>
          </tr>
        </tbody>
      </table>
      <div class="figure-mock">[图片区域]</div>
      <div :style="figureTitleStyle">图 1 示例图表标题</div>
    </div>

    <!-- 表格标题格式 -->
    <div class="block">
      <div class="block-title">表格标题格式</div>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="tf.tableTitle.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="tf.tableTitle.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="tf.tableTitle.alignment" label="对齐" :options="ALIGNMENT_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <div class="field-line">
            <label class="line-label">加粗</label>
            <a-switch v-model="tf.tableTitle.bold" />
          </div>
        </a-col>
      </a-row>
    </div>

    <!-- 表格内容格式 -->
    <div class="block">
      <div class="block-title">表格内容格式</div>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="tf.tableContent.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="tf.tableContent.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="tf.tableContent.alignment" label="对齐" :options="ALIGNMENT_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <div class="field-line">
            <label class="line-label">表头加粗</label>
            <a-switch v-model="tf.tableContent.headerBold" />
          </div>
        </a-col>
      </a-row>
    </div>

    <!-- 图表标题格式 -->
    <div class="block">
      <div class="block-title">图表标题格式</div>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="tf.figureTitle.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="tf.figureTitle.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="tf.figureTitle.alignment" label="对齐" :options="ALIGNMENT_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <div class="field-line">
            <label class="line-label">加粗</label>
            <a-switch v-model="tf.figureTitle.bold" />
          </div>
        </a-col>
      </a-row>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { TemplateConfig } from './templateConfig'
import { computed } from 'vue'
import FieldSelect from './fields/FieldSelect.vue'
import { ALIGNMENT_OPTIONS, FONT_FAMILY_OPTIONS, FONT_SIZE_OPTIONS } from './templateConfig'

defineOptions({ name: 'TableFigureSection' })

const props = defineProps<{ config: TemplateConfig }>()
const tf = computed(() => props.config.tableFigure)

const tableTitleStyle = computed(() => ({
  fontFamily: tf.value.tableTitle.fontFamily,
  fontSize: `${tf.value.tableTitle.fontSize}pt`,
  fontWeight: tf.value.tableTitle.bold ? 'bold' : 'normal',
  textAlign: tf.value.tableTitle.alignment
}))

const figureTitleStyle = computed(() => ({
  marginTop: '8px',
  fontFamily: tf.value.figureTitle.fontFamily,
  fontSize: `${tf.value.figureTitle.fontSize}pt`,
  fontWeight: tf.value.figureTitle.bold ? 'bold' : 'normal',
  textAlign: tf.value.figureTitle.alignment
}))

const tableCellStyle = computed(() => ({
  fontFamily: tf.value.tableContent.fontFamily,
  fontSize: `${tf.value.tableContent.fontSize}pt`,
  textAlign: tf.value.tableContent.alignment
}))
</script>

<style scoped lang="scss">
@use './section';

.hint-text {
  margin: 0 0 16px;
  font-size: 0.875rem;
  color: var(--color-text-2);
}

.preview-box.light {
  background: var(--color-bg-1);
  border: 1px dashed var(--color-border-2);
}

.preview-table {
  width: 100%;
  margin-top: 10px;
  font-size: 0.75rem;
  border-collapse: collapse;

  th,
  td {
    padding: 8px;
    border: 1px solid var(--color-border-2);
  }
}

.figure-mock {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 80px;
  margin-top: 20px;
  color: var(--color-text-3);
  background: var(--color-fill-2);
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
}

.block {
  margin-bottom: 22px;

  .block-title {
    padding-bottom: 8px;
    margin-bottom: 14px;
    font-size: 0.9375rem;
    font-weight: 600;
    color: var(--color-text-1);
    border-bottom: 1px solid var(--color-border-2);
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
}
</style>
