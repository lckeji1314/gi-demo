<template>
  <div class="tpl-section">
    <!-- 预览 -->
    <div class="preview-box">
      <div class="page-mock">
        <div class="margin-tip top" :style="{ height: `${hf.header.topMargin || 1.5}cm` }">
          页眉上边距: {{ hf.header.topMargin || 1.5 }}cm
        </div>
        <div class="header-area">
          <div :style="headerStyle">{{ hf.header.content || '页眉内容' }}</div>
          <div v-if="hf.header.showUnderline" class="header-line" :style="headerLineStyle"></div>
        </div>
        <div class="page-content">页面内容区域</div>
        <div class="footer-area">
          {{ (hf.footer.pageNumberFormat || '第 {n} 页').replace('{n}', '1').replace('{total}', '10') }}
        </div>
        <div class="margin-tip bottom" :style="{ height: `${hf.footer.bottomMargin || 1.75}cm` }">
          页脚下边距: {{ hf.footer.bottomMargin || 1.75 }}cm
        </div>
      </div>
    </div>

    <!-- 页眉设置 -->
    <div class="sub-block">
      <h4>页眉设置</h4>
      <div class="full-field">
        <label class="field-label">页眉内容</label>
        <a-input v-model="hf.header.content" placeholder="请输入页眉内容" allow-clear />
      </div>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="hf.header.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <FieldSelect v-model="hf.header.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="hf.header.alignment" label="对齐方式" :options="ALIGNMENT_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <StyleButtons :node="hf.header" />
        </a-col>
      </a-row>
      <div class="field-row">
        <a-checkbox v-model="hf.header.showUnderline">显示页眉下划线</a-checkbox>
      </div>
      <a-row v-if="hf.header.showUnderline" :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="hf.header.lineStyle" label="线条样式" :options="LINE_STYLE_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <div class="field-line">
            <label class="line-label">线条粗细 (px)</label>
            <a-input-number v-model="hf.header.lineWidth" :min="0.5" :max="5" :step="0.5" size="small" class="grow" />
          </div>
        </a-col>
      </a-row>
      <a-row :gutter="16">
        <a-col :span="12">
          <div class="field-line">
            <label class="line-label">页眉上边距 (cm)</label>
            <a-input-number v-model="hf.header.topMargin" :min="0" :max="10" :step="0.1" size="small" class="grow" />
          </div>
        </a-col>
      </a-row>
    </div>

    <!-- 页脚设置 -->
    <div class="sub-block">
      <h4>页脚设置</h4>
      <a-row :gutter="16">
        <a-col :span="12">
          <FieldSelect v-model="hf.footer.pageNumberFormat" label="页码格式" :options="PAGE_NUMBER_FORMAT_OPTIONS" />
        </a-col>
        <a-col :span="12">
          <div class="field-line">
            <label class="line-label">页脚下边距 (cm)</label>
            <a-input-number v-model="hf.footer.bottomMargin" :min="0" :max="10" :step="0.1" size="small" class="grow" />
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
import StyleButtons from './fields/StyleButtons.vue'
import {
  ALIGNMENT_OPTIONS,
  FONT_FAMILY_OPTIONS,
  FONT_SIZE_OPTIONS,
  LINE_STYLE_OPTIONS,
  PAGE_NUMBER_FORMAT_OPTIONS
} from './templateConfig'

defineOptions({ name: 'HeaderFooterSection' })

const props = defineProps<{ config: TemplateConfig }>()
const hf = computed(() => props.config.headerFooter)

const headerStyle = computed(() => ({
  fontFamily: hf.value.header.fontFamily,
  fontSize: `${hf.value.header.fontSize}pt`,
  fontWeight: hf.value.header.bold ? 'bold' : 'normal',
  fontStyle: hf.value.header.italic ? 'italic' : 'normal',
  textDecoration: hf.value.header.underline ? 'underline' : 'none',
  textAlign: hf.value.header.alignment || 'center'
}))

const headerLineStyle = computed(() => ({
  marginTop: '5px',
  borderBottom: `${hf.value.header.lineWidth || 1}px ${hf.value.header.lineStyle || 'solid'} #000`
}))
</script>

<style scoped lang="scss">
@use './section';

.full-field {
  margin-bottom: 14px;

  .field-label {
    display: block;
    margin-bottom: 6px;
    font-size: 0.8125rem;
    color: var(--color-text-2);
  }
}

.field-line {
  display: flex;
  align-items: center;
  margin-bottom: 14px;
}

.line-label {
  flex: none;
  margin-right: 10px;
  font-size: 0.8125rem;
  color: var(--color-text-2);
}

.grow {
  flex: 1;
}

.page-mock {
  padding: 10px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 6px;

  .margin-tip {
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 0.75rem;
    color: var(--color-text-3);
    background: var(--color-fill-2);

    &.top {
      border-bottom: 1px dashed rgb(var(--primary-6));
    }

    &.bottom {
      border-top: 1px dashed rgb(var(--primary-6));
    }
  }

  .header-area {
    padding: 10px 0;
  }

  .page-content {
    padding: 20px;
    color: var(--color-text-3);
    text-align: center;
  }

  .footer-area {
    padding: 10px 0;
    font-family: SimSun, "宋体", STSong, serif;
    font-size: 10.5pt;
    text-align: center;
  }
}
</style>
