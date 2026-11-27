<template>
  <div class="tpl-section">
    <div class="section-head">
      <h3>摘要格式设置</h3>
      <p>设置中英文摘要的格式</p>
    </div>

    <a-radio-group v-model="lang" type="button" size="small" class="mb-16">
      <a-radio value="chinese">中文摘要</a-radio>
      <a-radio value="english">英文摘要</a-radio>
    </a-radio-group>

    <!-- 预览 -->
    <div class="preview-box">
      <div v-if="cur.title.spaceBefore > 0" class="space-tip top">
        标题段前间距: {{ cur.title.spaceBefore }}{{ cur.title.spaceBeforeUnit || '磅' }}
      </div>
      <div class="preview-text" :style="titleStyle">{{ lang === 'chinese' ? '摘要' : 'Abstract' }}</div>
      <div class="space-tip bottom">
        标题段后间距: {{ cur.title.spaceAfter }}{{ cur.title.spaceAfterUnit || '磅' }}
      </div>
      <div v-if="cur.body.spaceBefore > 0" class="space-tip top mt-16">
        正文段前间距: {{ cur.body.spaceBefore }}{{ cur.body.spaceBeforeUnit || '磅' }}
      </div>
      <div class="preview-text" :style="bodyStyle">
        {{ lang === 'chinese'
          ? '这是中文摘要样式预览。本文通过对当前研究现状的分析，提出了一种新的研究方法，并通过实验验证了该方法的有效性。'
          : 'This is an English abstract preview. This paper analyzes the current research status and proposes a new research method.' }}
      </div>
      <div v-if="cur.body.spaceAfter > 0" class="space-tip bottom">
        正文段后间距: {{ cur.body.spaceAfter }}{{ cur.body.spaceAfterUnit || '磅' }}
      </div>
    </div>

    <!-- 摘要标题格式 -->
    <div class="sub-block">
      <h4>摘要标题格式</h4>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="cur.title.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="cur.title.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="cur.title.alignment" label="对齐方式" :options="ALIGNMENT_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <LineHeightField v-model="cur.title" :options="ABSTRACT_LINE_HEIGHT_TYPE_OPTIONS" />
        </a-col>
      </a-row>
      <div class="field-row">
        <label class="field-label">样式</label>
        <a-checkbox v-model="cur.title.bold">加粗</a-checkbox>
        <a-checkbox v-model="cur.title.italic">斜体</a-checkbox>
        <a-checkbox v-model="cur.title.underline">下划线</a-checkbox>
      </div>
      <a-row :gutter="16">
        <a-col :span="12">
          <SpaceField v-model:value="cur.title.spaceBefore" v-model:unit="cur.title.spaceBeforeUnit" label="段前间距" />
        </a-col>
        <a-col :span="12">
          <SpaceField v-model:value="cur.title.spaceAfter" v-model:unit="cur.title.spaceAfterUnit" label="段后间距" />
        </a-col>
      </a-row>
    </div>

    <!-- 摘要正文格式 -->
    <div class="sub-block">
      <h4>摘要正文格式</h4>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="cur.body.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="cur.body.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="cur.body.alignment" label="对齐方式" :options="ALIGNMENT_WITH_JUSTIFY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <LineHeightField v-model="cur.body" :options="ABSTRACT_LINE_HEIGHT_TYPE_OPTIONS" />
        </a-col>
      </a-row>
      <div class="field-row">
        <label class="field-label">样式</label>
        <a-checkbox v-model="cur.body.bold">加粗</a-checkbox>
        <a-checkbox v-model="cur.body.italic">斜体</a-checkbox>
        <a-checkbox v-model="cur.body.underline">下划线</a-checkbox>
      </div>
      <a-row :gutter="16">
        <a-col :span="12">
          <SpaceField v-model:value="cur.body.spaceBefore" v-model:unit="cur.body.spaceBeforeUnit" label="段前间距" />
        </a-col>
        <a-col :span="12">
          <SpaceField v-model:value="cur.body.spaceAfter" v-model:unit="cur.body.spaceAfterUnit" label="段后间距" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <IndentField
            v-model:value="cur.body.firstLineIndent"
            v-model:unit="cur.body.indentUnit"
            label="首行缩进"
          />
        </a-col>
      </a-row>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { TemplateConfig } from './templateConfig'
import { computed, ref } from 'vue'
import FieldSelect from './fields/FieldSelect.vue'
import IndentField from './fields/IndentField.vue'
import LineHeightField from './fields/LineHeightField.vue'
import SpaceField from './fields/SpaceField.vue'
import {
  ABSTRACT_LINE_HEIGHT_TYPE_OPTIONS,
  ALIGNMENT_OPTIONS,
  ALIGNMENT_WITH_JUSTIFY_OPTIONS,
  FONT_FAMILY_OPTIONS,
  FONT_SIZE_OPTIONS
} from './templateConfig'

defineOptions({ name: 'AbstractSection' })

const props = defineProps<{ config: TemplateConfig }>()

const lang = ref<'chinese' | 'english'>('chinese')
const cur = computed(() => props.config.abstract[lang.value])

function abstractLineHeight(node: Record<string, any>): number {
  if (node.lineHeightType === 'single') return 1
  if (node.lineHeightType === '1.5lines') return 1.5
  if (node.lineHeightType === 'double') return 2
  return node.lineHeightValue || 1.5
}

const titleStyle = computed(() => ({
  fontFamily: cur.value.title.fontFamily,
  fontSize: `${cur.value.title.fontSize}pt`,
  fontWeight: cur.value.title.bold ? 'bold' : 'normal',
  fontStyle: cur.value.title.italic ? 'italic' : 'normal',
  textDecoration: cur.value.title.underline ? 'underline' : 'none',
  textAlign: cur.value.title.alignment
}))

const bodyStyle = computed(() => ({
  fontFamily: cur.value.body.fontFamily,
  fontSize: `${cur.value.body.fontSize}pt`,
  fontWeight: cur.value.body.bold ? 'bold' : 'normal',
  fontStyle: cur.value.body.italic ? 'italic' : 'normal',
  textDecoration: cur.value.body.underline ? 'underline' : 'none',
  textAlign: cur.value.body.alignment,
  lineHeight: abstractLineHeight(cur.value.body),
  textIndent: cur.value.body.firstLineIndent > 0
    ? `${cur.value.body.firstLineIndent}${cur.value.body.indentUnit === '字符' ? 'em' : 'cm'}`
    : '0'
}))
</script>

<style scoped lang="scss">
@use './section';
</style>
