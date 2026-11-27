<template>
  <div class="tpl-section">
    <!-- 预览 -->
    <div class="preview-box">
      <div class="space-tip top">
        标题段前间距: {{ refs.title.spaceBefore || 0 }}{{ refs.title.spaceBeforeUnit || '磅' }}
      </div>
      <div class="preview-text" :style="titleStyle">参考文献</div>
      <div class="space-tip bottom">
        标题段后间距: {{ refs.title.spaceAfter || 12 }}{{ refs.title.spaceAfterUnit || '磅' }}
      </div>
      <div class="space-tip top mt-16">
        内容段前间距: {{ refs.body.spaceBefore || 0 }}{{ refs.body.spaceBeforeUnit || '磅' }}
      </div>
      <div class="preview-text">
        <div v-for="(ref, i) in sampleRefs" :key="i" :style="refLineStyle(i)">{{ ref }}</div>
      </div>
      <div class="space-tip bottom">
        内容段后间距: {{ refs.body.spaceAfter || 0 }}{{ refs.body.spaceAfterUnit || '磅' }}
      </div>
    </div>

    <!-- 参考文献标题格式 -->
    <div class="sub-block">
      <h4>参考文献标题格式</h4>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="refs.title.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="refs.title.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="refs.title.alignment" label="对齐方式" :options="ALIGNMENT_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <StyleButtons :node="refs.title" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <SpaceField v-model:value="refs.title.spaceBefore" v-model:unit="refs.title.spaceBeforeUnit" label="段前间距" />
        </a-col>
        <a-col :span="12">
          <SpaceField v-model:value="refs.title.spaceAfter" v-model:unit="refs.title.spaceAfterUnit" label="段后间距" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <LineHeightField v-model="refs.title" />
        </a-col>
      </a-row>
    </div>

    <!-- 参考文献内容格式 -->
    <div class="sub-block">
      <h4>参考文献内容格式</h4>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="refs.body.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="refs.body.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="refs.body.alignment" label="对齐方式" :options="ALIGNMENT_WITH_JUSTIFY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <StyleButtons :node="refs.body" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <LineHeightField v-model="refs.body" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <SpaceField v-model:value="refs.body.spaceBefore" v-model:unit="refs.body.spaceBeforeUnit" label="段前间距" />
        </a-col>
        <a-col :span="12">
          <SpaceField v-model:value="refs.body.spaceAfter" v-model:unit="refs.body.spaceAfterUnit" label="段后间距" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <IndentField
            v-model:value="refs.body.hangingIndent"
            v-model:unit="refs.body.indentUnit"
            label="悬挂缩进"
            :step="0.5"
          />
          <div class="field-hint">悬挂缩进：首行不缩进，其余行缩进指定字符数</div>
        </a-col>
      </a-row>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { TemplateConfig } from './templateConfig'
import { computed } from 'vue'
import FieldSelect from './fields/FieldSelect.vue'
import IndentField from './fields/IndentField.vue'
import LineHeightField from './fields/LineHeightField.vue'
import SpaceField from './fields/SpaceField.vue'
import StyleButtons from './fields/StyleButtons.vue'
import {
  ALIGNMENT_OPTIONS,
  ALIGNMENT_WITH_JUSTIFY_OPTIONS,
  FONT_FAMILY_OPTIONS,
  FONT_SIZE_OPTIONS
} from './templateConfig'

defineOptions({ name: 'ReferencesSection' })

const props = defineProps<{ config: TemplateConfig }>()
const refs = computed(() => props.config.references)

const sampleRefs = [
  '[1] 刘明, 陈华. 基于深度学习的自然语言处理研究进展[J]. 计算机科学与技术, 2024, 48(3): 215-228.',
  '[2] Smith J, Brown K. Advances in Neural Network Architecture[C]. IEEE Conference on AI, 2024: 78-85.',
  '[3] 王晓东. 人工智能导论[M]. 上海: 复旦大学出版社, 2023.'
]

const titleStyle = computed(() => ({
  fontFamily: refs.value.title.fontFamily,
  fontSize: `${refs.value.title.fontSize}pt`,
  fontWeight: refs.value.title.bold ? 'bold' : 'normal',
  fontStyle: refs.value.title.italic ? 'italic' : 'normal',
  textDecoration: refs.value.title.underline ? 'underline' : 'none',
  textAlign: refs.value.title.alignment || 'center',
  lineHeight: refs.value.title.lineHeight || 1.5
}))

function refLineStyle(index: number) {
  const hang = refs.value.body.hangingIndent || 2
  return {
    fontFamily: refs.value.body.fontFamily,
    fontSize: `${refs.value.body.fontSize}pt`,
    fontWeight: refs.value.body.bold ? 'bold' : 'normal',
    fontStyle: refs.value.body.italic ? 'italic' : 'normal',
    textDecoration: refs.value.body.underline ? 'underline' : 'none',
    lineHeight: refs.value.body.lineHeight || 1.5,
    marginBottom: index < sampleRefs.length - 1 ? '8px' : '0',
    paddingLeft: `${hang}em`,
    textIndent: `-${hang}em`
  }
}
</script>

<style scoped lang="scss">
@use './section';

.field-hint {
  margin-top: -8px;
  margin-bottom: 14px;
  margin-left: 90px;
  font-size: 0.75rem;
  color: var(--color-text-3);
}
</style>
