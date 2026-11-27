<template>
  <div class="tpl-section">
    <!-- 预览 -->
    <div class="preview-box">
      <div class="space-tip top">
        标题段前间距: {{ ack.title.spaceBefore || 0 }}{{ ack.title.spaceBeforeUnit || '磅' }}
      </div>
      <div class="preview-text" :style="titleStyle">致谢</div>
      <div class="space-tip bottom">
        标题段后间距: {{ ack.title.spaceAfter || 12 }}{{ ack.title.spaceAfterUnit || '磅' }}
      </div>
      <div class="space-tip top mt-16">
        正文段前间距: {{ ack.body.spaceBefore || 0 }}{{ ack.body.spaceBeforeUnit || '磅' }}
      </div>
      <div class="preview-text" :style="bodyStyle">
        在此，我要向我的导师、家人和朋友表示诚挚的感谢。感谢他们在我研究过程中给予的支持与帮助，没有他们的鼓励与指导，本论文将难以完成。
      </div>
      <div class="space-tip bottom">
        正文段后间距: {{ ack.body.spaceAfter || 0 }}{{ ack.body.spaceAfterUnit || '磅' }}
      </div>
    </div>

    <!-- 致谢标题格式 -->
    <div class="sub-block">
      <h4>致谢标题格式</h4>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="ack.title.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="ack.title.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="ack.title.alignment" label="对齐方式" :options="ALIGNMENT_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <StyleButtons :node="ack.title" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <SpaceField v-model:value="ack.title.spaceBefore" v-model:unit="ack.title.spaceBeforeUnit" label="段前间距" />
        </a-col>
        <a-col :span="12">
          <SpaceField v-model:value="ack.title.spaceAfter" v-model:unit="ack.title.spaceAfterUnit" label="段后间距" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <LineHeightField v-model="ack.title" />
        </a-col>
      </a-row>
    </div>

    <!-- 致谢正文格式 -->
    <div class="sub-block">
      <h4>致谢正文格式</h4>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="ack.body.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="ack.body.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="ack.body.alignment" label="对齐方式" :options="ALIGNMENT_WITH_JUSTIFY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <StyleButtons :node="ack.body" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <LineHeightField v-model="ack.body" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <SpaceField v-model:value="ack.body.spaceBefore" v-model:unit="ack.body.spaceBeforeUnit" label="段前间距" />
        </a-col>
        <a-col :span="12">
          <SpaceField v-model:value="ack.body.spaceAfter" v-model:unit="ack.body.spaceAfterUnit" label="段后间距" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <IndentField v-model:value="ack.body.firstLineIndent" v-model:unit="ack.body.indentUnit" label="首行缩进" />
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

defineOptions({ name: 'AcknowledgementSection' })

const props = defineProps<{ config: TemplateConfig }>()
const ack = computed(() => props.config.acknowledgement)

const titleStyle = computed(() => ({
  fontFamily: ack.value.title.fontFamily,
  fontSize: `${ack.value.title.fontSize}pt`,
  fontWeight: ack.value.title.bold ? 'bold' : 'normal',
  fontStyle: ack.value.title.italic ? 'italic' : 'normal',
  textDecoration: ack.value.title.underline ? 'underline' : 'none',
  textAlign: ack.value.title.alignment || 'center',
  lineHeight: ack.value.title.lineHeight || 1.5
}))

const bodyStyle = computed(() => ({
  fontFamily: ack.value.body.fontFamily,
  fontSize: `${ack.value.body.fontSize}pt`,
  fontWeight: ack.value.body.bold ? 'bold' : 'normal',
  fontStyle: ack.value.body.italic ? 'italic' : 'normal',
  textDecoration: ack.value.body.underline ? 'underline' : 'none',
  textAlign: ack.value.body.alignment || 'justify',
  lineHeight: ack.value.body.lineHeight || 1.5,
  textIndent: `${ack.value.body.firstLineIndent || 2}em`
}))
</script>

<style scoped lang="scss">
@use './section';
</style>
