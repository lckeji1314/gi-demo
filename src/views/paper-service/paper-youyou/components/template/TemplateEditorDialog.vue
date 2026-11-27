<template>
  <a-modal
    :visible="visible"
    :title="form.id ? '编辑模板' : '新建模板'"
    :width="isMobile ? '96%' : 900"
    :top="isMobile ? 20 : 40"
    :body-style="{ maxHeight: '74vh', overflowY: 'auto' }"
    unmount-on-close
    :mask-closable="false"
    @update:visible="(v) => emit('update:visible', v)"
    @cancel="close"
  >
    <a-tabs v-model:active-key="activeTab" v-mobile-tabs class="gi-mobile-tabs" type="card-gutter" lazy-load>
      <!-- 封面设置 -->
      <a-tab-pane key="cover" title="封面设置">
        <div class="field-block">
          <label class="blk-label">模板名称</label>
          <a-input v-model="form.name" placeholder="请输入模板名称（以学校名称命名）" allow-clear />
        </div>

        <div class="field-block">
          <label class="blk-label">封面文档</label>
          <p class="blk-hint">上传封面 Word 文档（.docx 格式），系统将自动识别占位符位置</p>
          <div v-if="form.config.cover.originalFilename" class="uploaded-file">
            <span><IconCheckCircle class="ok-icon" /> 已上传: {{ form.config.cover.originalFilename }}</span>
            <a-button type="text" status="danger" size="small" :loading="coverDeleting" @click="onDeleteCover">
              删除
            </a-button>
          </div>
          <a-upload
            :auto-upload="false"
            :show-file-list="false"
            accept=".docx"
            :disabled="uploadingCover || !form.id"
            @change="onCoverChange"
          >
            <template #upload-button>
              <a-button type="primary" size="small" :loading="uploadingCover" :disabled="!form.id">
                <template #icon><IconUpload /></template>
                {{ uploadingCover ? '上传中...' : (form.config.cover.originalFilename ? '重新上传' : '上传封面文档') }}
              </a-button>
            </template>
          </a-upload>
          <p class="blk-hint mt-6">{{ form.id ? '仅支持 .docx 格式' : '请先保存模板后再上传封面' }}</p>
        </div>

        <a-divider />

        <div class="field-block">
          <label class="blk-label">自动解析格式</label>
          <p class="blk-hint">
            上传 Word 文档（.docx 格式），系统将自动解析页边距、标题格式、正文格式、页眉页脚等参数，并填充到下方各页中
          </p>
          <a-alert v-if="!form.id" type="warning" class="mb-10">请先保存模板后再使用此功能</a-alert>
          <a-upload
            :auto-upload="false"
            :show-file-list="false"
            accept=".docx"
            :disabled="parsing || !form.id"
            @change="onParseChange"
          >
            <template #upload-button>
              <a-button type="outline" status="success" size="small" :loading="parsing" :disabled="!form.id">
                <template #icon><IconScan /></template>
                {{ parsing ? '解析中...' : '上传文档并解析格式' }}
              </a-button>
            </template>
          </a-upload>
        </div>

        <a-divider />

        <div class="field-block">
          <label class="blk-label">前置内容顺序</label>
          <p class="blk-hint">设置目录和摘要在论文中的前后顺序</p>
          <a-radio-group v-model="form.config.additional.frontMatterOrder">
            <a-radio value="toc_abstract">目录 → 摘要 → 正文</a-radio>
            <a-radio value="abstract_toc">摘要 → 目录 → 正文</a-radio>
          </a-radio-group>
        </div>
      </a-tab-pane>

      <!-- 页边距 -->
      <a-tab-pane key="margins" title="页边距">
        <div class="field-block">
          <label class="blk-label">页边距预设</label>
          <a-select v-model="form.config.margins.preset" @change="(v) => onMarginPreset(v as string)">
            <a-option v-for="opt in MARGIN_PRESET_OPTIONS" :key="opt.value" :value="opt.value">{{ opt.label }}</a-option>
          </a-select>
        </div>
        <a-row :gutter="16">
          <a-col v-for="m in marginFields" :key="m.key" :span="12">
            <div class="field-block">
              <label class="blk-label">{{ m.label }}</label>
              <a-input-number
                v-model="form.config.margins[m.key]"
                :precision="2"
                :step="0.1"
                :min="0"
                class="w-full"
                @change="form.config.margins.preset = 'custom'"
              />
            </div>
          </a-col>
        </a-row>
      </a-tab-pane>

      <!-- 标题格式 -->
      <a-tab-pane key="headings" title="标题格式">
        <p class="hint-text">设置各级标题的格式</p>

        <div class="numbering-block">
          <div class="num-row">
            <label class="blk-label inline">标题编号格式</label>
            <a-select v-model="form.config.titleNumberingStyle" size="small" class="num-select">
              <a-option v-for="opt in TITLE_NUMBERING_OPTIONS" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </a-option>
            </a-select>
          </div>
          <div v-if="form.config.titleNumberingStyle === 'custom'" class="custom-num">
            <div v-for="(c, idx) in customLevels" :key="c.key" class="cn-item">
              <label>{{ c.label }}</label>
              <a-input
                v-model="form.config.customNumbering[c.key]"
                size="small"
                :placeholder="c.placeholder"
                class="cn-input"
              />
              <span v-if="idx < 0" class="cn-spacer"></span>
            </div>
          </div>
          <div class="num-preview">
            <div class="np-label">格式预览：</div>
            <div class="np-row">
              <span><span class="np-key">一级：</span>{{ previewNumber(1) }}</span>
              <span><span class="np-key">二级：</span>{{ previewNumber(2) }}</span>
              <span><span class="np-key">三级：</span>{{ previewNumber(3) }}</span>
            </div>
          </div>
        </div>

        <a-radio-group v-model="headingLevel" type="button" size="small" class="mb-16">
          <a-radio value="level1">一级标题</a-radio>
          <a-radio value="level2">二级标题</a-radio>
          <a-radio value="level3">三级标题</a-radio>
        </a-radio-group>

        <!-- 预览 -->
        <div class="heading-preview">
          <div class="space-tip top">段前间距: {{ heading.spaceBefore }}{{ heading.spaceBeforeUnit }}</div>
          <div class="preview-text" :style="headingStyle">{{ headingPreviewText }}</div>
          <div class="space-tip bottom">段后间距: {{ heading.spaceAfter }}{{ heading.spaceAfterUnit }}</div>
        </div>

        <a-row :gutter="16">
          <a-col :span="12">
            <FieldSelect v-model="heading.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
          </a-col>
          <a-col :span="12">
            <FieldSelect v-model="heading.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
          </a-col>
        </a-row>
        <a-row :gutter="16">
          <a-col :span="12">
            <FieldSelect v-model="heading.alignment" label="对齐方式" :options="ALIGNMENT_OPTIONS" />
          </a-col>
          <a-col :span="12">
            <LineHeightField v-model="heading" />
          </a-col>
        </a-row>
        <a-row :gutter="16">
          <a-col :span="12">
            <SpaceField v-model:value="heading.spaceBefore" v-model:unit="heading.spaceBeforeUnit" label="段前间距" />
          </a-col>
          <a-col :span="12">
            <SpaceField v-model:value="heading.spaceAfter" v-model:unit="heading.spaceAfterUnit" label="段后间距" />
          </a-col>
        </a-row>
        <a-row :gutter="16">
          <a-col :span="12">
            <IndentField v-model:value="heading.firstLineIndent" v-model:unit="heading.indentUnit" label="首行缩进" />
          </a-col>
          <a-col :span="12">
            <StyleButtons :node="heading" />
          </a-col>
        </a-row>
        <div v-if="headingLevel === 'level1'" class="field-line">
          <label class="line-label">段前分页</label>
          <a-switch v-model="heading.pageBreakBefore" />
          <span class="inline-hint">开启后，一级标题将始终从新页开始</span>
        </div>
      </a-tab-pane>

      <!-- 正文格式 -->
      <a-tab-pane key="body" title="正文格式">
        <div class="section-head">
          <h3>正文格式设置</h3>
          <p>设置正文的格式</p>
        </div>
        <div class="body-preview">
          <div class="ctx">这是上文内容用于展示预览间距效果。</div>
          <div v-if="body.spaceBefore > 0" class="space-tip top">
            段前间距: {{ body.spaceBefore }}{{ body.spaceBeforeUnit || '磅' }}
          </div>
          <div class="preview-text" :style="bodyStyle">
            这是正文内容样式。这是正文内容样式。这是正文内容样式。这是正文内容样式。这是正文内容样式。这是正文内容样式。这是正文内容样式。这是正文内容样式。
          </div>
          <div v-if="body.spaceAfter > 0" class="space-tip bottom">
            段后间距: {{ body.spaceAfter }}{{ body.spaceAfterUnit || '磅' }}
          </div>
          <div class="ctx">这是下文内容用于展示预览间距效果。</div>
        </div>

        <a-row :gutter="16">
          <a-col :span="12">
            <FieldSelect v-model="body.fontFamily" label="字体" :options="FONT_FAMILY_OPTIONS" />
          </a-col>
          <a-col :span="12">
            <FieldSelect v-model="body.fontSize" label="字号" :options="FONT_SIZE_OPTIONS" />
          </a-col>
        </a-row>
        <a-row :gutter="16">
          <a-col :span="12">
            <FieldSelect v-model="body.alignment" label="对齐方式" :options="ALIGNMENT_WITH_JUSTIFY_OPTIONS" />
          </a-col>
          <a-col :span="12">
            <LineHeightField v-model="body" />
          </a-col>
        </a-row>
        <a-row :gutter="16">
          <a-col :span="12">
            <SpaceField v-model:value="body.spaceBefore" v-model:unit="body.spaceBeforeUnit" label="段前间距" />
          </a-col>
          <a-col :span="12">
            <SpaceField v-model:value="body.spaceAfter" v-model:unit="body.spaceAfterUnit" label="段后间距" />
          </a-col>
        </a-row>
        <a-row :gutter="16">
          <a-col :span="12">
            <IndentField v-model:value="body.firstLineIndent" v-model:unit="body.indentUnit" label="首行缩进" />
          </a-col>
          <a-col :span="12">
            <StyleButtons :node="body" />
          </a-col>
        </a-row>
      </a-tab-pane>

      <a-tab-pane key="toc" title="目录格式">
        <TocSection :config="form.config" />
      </a-tab-pane>
      <a-tab-pane key="abstract" title="摘要格式">
        <AbstractSection :config="form.config" />
      </a-tab-pane>
      <a-tab-pane key="headerFooter" title="页眉页脚">
        <HeaderFooterSection :config="form.config" />
      </a-tab-pane>
      <a-tab-pane key="tableFigure" title="表格图表">
        <TableFigureSection :config="form.config" />
      </a-tab-pane>
      <a-tab-pane key="acknowledgement" title="致谢格式">
        <AcknowledgementSection :config="form.config" />
      </a-tab-pane>
      <a-tab-pane key="references" title="参考文献">
        <ReferencesSection :config="form.config" />
      </a-tab-pane>
    </a-tabs>

    <template #footer>
      <a-button @click="close">取消</a-button>
      <a-button type="primary" :loading="saving" @click="onSave">
        {{ form.id ? '保存修改' : '创建模板' }}
      </a-button>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import type { FileItem } from '@arco-design/web-vue'
import type { TemplateConfig } from './templateConfig'
import type { YouyouTemplate } from '@/apis/paper-service/youyou-template'
import { Message } from '@arco-design/web-vue'
import { IconCheckCircle, IconScan, IconUpload } from '@arco-design/web-vue/es/icon'
import { computed, reactive, ref, watch } from 'vue'
import {
  createYouyouTemplate,
  deleteYouyouTemplateCover,
  parseYouyouTemplateFormat,
  updateYouyouTemplate,
  uploadYouyouTemplateCover
} from '@/apis/paper-service/youyou-template'
import { useDevice } from '@/hooks'
import AbstractSection from './AbstractSection.vue'
import AcknowledgementSection from './AcknowledgementSection.vue'
import FieldSelect from './fields/FieldSelect.vue'
import IndentField from './fields/IndentField.vue'
import LineHeightField from './fields/LineHeightField.vue'
import SpaceField from './fields/SpaceField.vue'
import StyleButtons from './fields/StyleButtons.vue'
import HeaderFooterSection from './HeaderFooterSection.vue'
import ReferencesSection from './ReferencesSection.vue'
import TableFigureSection from './TableFigureSection.vue'
import {
  ALIGNMENT_OPTIONS,
  ALIGNMENT_WITH_JUSTIFY_OPTIONS,
  deepMergeOverride,
  ensureConfigComplete,
  FONT_FAMILY_OPTIONS,
  FONT_SIZE_OPTIONS,
  generateCustomPreview,
  getDefaultTemplateConfig,
  MARGIN_PRESET_OPTIONS,
  MARGIN_PRESETS,
  TITLE_NUMBERING_OPTIONS
} from './templateConfig'
import TocSection from './TocSection.vue'

defineOptions({ name: 'TemplateEditorDialog' })

const props = defineProps<{ visible: boolean, template: YouyouTemplate | null }>()
const emit = defineEmits<{
  (e: 'update:visible', v: boolean): void
  (e: 'saved'): void
}>()

const { isMobile } = useDevice()

const MAX_FILE_BYTES = 10 * 1024 * 1024
const activeTab = ref('cover')
const headingLevel = ref<'level1' | 'level2' | 'level3'>('level1')
const saving = ref(false)
const uploadingCover = ref(false)
const coverDeleting = ref(false)
const parsing = ref(false)

const form = reactive<{ id: string | null, name: string, config: TemplateConfig }>({
  id: null,
  name: '',
  config: getDefaultTemplateConfig()
})

// 打开时按 vendor openTemplateEditor 逻辑初始化
watch(
  () => props.visible,
  (v) => {
    if (!v) return
    activeTab.value = 'cover'
    headingLevel.value = 'level1'
    if (props.template) {
      form.id = props.template.id
      form.name = props.template.name || ''
      form.config = ensureConfigComplete(JSON.parse(JSON.stringify(props.template.config || {})))
    } else {
      form.id = null
      form.name = ''
      form.config = getDefaultTemplateConfig()
    }
  },
  { immediate: true }
)

const marginFields = [
  { key: 'top', label: '上边距 (cm)' },
  { key: 'bottom', label: '下边距 (cm)' },
  { key: 'left', label: '左边距 (cm)' },
  { key: 'right', label: '右边距 (cm)' }
] as const

const customLevels = [
  { key: 'level1', label: '一级标题：', placeholder: '如：第一章、A、' },
  { key: 'level2', label: '二级标题：', placeholder: '如：1.1、(a)' },
  { key: 'level3', label: '三级标题：', placeholder: '如：1.1.1、①' }
] as const

const heading = computed(() => form.config.headings[headingLevel.value])
const body = computed(() => form.config.body)

function lineHeightStyle(node: Record<string, any>): number | string {
  if (node.lineHeightType === 'fixed' || node.lineHeightType === 'minimum') {
    return `${node.lineHeightValue || 24}px`
  }
  if (node.lineHeightType === 'multiple') return node.lineHeightMultiple || 1.5
  return node.lineHeight || Number.parseFloat(node.lineHeightType) || 1.5
}

function indentStyle(node: Record<string, any>): string {
  if (!(node.firstLineIndent > 0)) return '0'
  const unit = node.indentUnit === '字符' ? 'em' : node.indentUnit === '厘米' ? 'cm' : 'pt'
  return `${node.firstLineIndent}${unit}`
}

const headingStyle = computed(() => ({
  fontFamily: heading.value.fontFamily,
  fontSize: `${heading.value.fontSize}pt`,
  fontWeight: heading.value.bold ? 'bold' : 'normal',
  fontStyle: heading.value.italic ? 'italic' : 'normal',
  textDecoration: heading.value.underline ? 'underline' : 'none',
  textAlign: heading.value.alignment,
  lineHeight: lineHeightStyle(heading.value),
  textIndent: indentStyle(heading.value)
}))

const bodyStyle = computed(() => ({
  fontFamily: body.value.fontFamily,
  fontSize: `${body.value.fontSize}pt`,
  fontWeight: body.value.bold ? 'bold' : 'normal',
  fontStyle: body.value.italic ? 'italic' : 'normal',
  textDecoration: body.value.underline ? 'underline' : 'none',
  textAlign: body.value.alignment,
  lineHeight: lineHeightStyle(body.value),
  textIndent: body.value.firstLineIndent > 0
    ? `${body.value.firstLineIndent}${body.value.indentUnit === '字符' ? 'em' : 'cm'}`
    : '0'
}))

// 标题编号格式预览（与 vendor 标题预览样例一致）
const numberingSamples: Record<string, [string, string, string]> = {
  chapter: ['第一章', '1.1', '1.1.1'],
  chinese: ['一、', '（一）', '1.'],
  number: ['1.', '1.1', '1.1.1'],
  number_chinese: ['1、', '1.1', '1.1.1']
}

function previewNumber(level: 1 | 2 | 3): string {
  const style = form.config.titleNumberingStyle
  if (style === 'custom') return generateCustomPreview(form.config, level)
  const sample = numberingSamples[style] || numberingSamples.chapter
  return sample[level - 1]
}

const headingPreviewText = computed(() => {
  const lv = headingLevel.value === 'level1' ? 1 : headingLevel.value === 'level2' ? 2 : 3
  return `${previewNumber(lv as 1 | 2 | 3)} 标题示例`
})

function onMarginPreset(preset: string) {
  const p = MARGIN_PRESETS[preset]
  if (p) Object.assign(form.config.margins, p)
}

function checkDocx(file: File): boolean {
  if (file.size > MAX_FILE_BYTES) {
    Message.error('文件最大支持 10MB')
    return false
  }
  if (!file.name.toLowerCase().endsWith('.docx')) {
    Message.error('只支持 .docx 格式的 Word 文档')
    return false
  }
  return true
}

async function onCoverChange(_list: FileItem[], item: FileItem) {
  const file = item.file
  if (!file || !checkDocx(file)) return
  if (!form.id) {
    Message.warning('请先保存模板后再上传封面')
    return
  }
  uploadingCover.value = true
  try {
    const res = await uploadYouyouTemplateCover(form.id, file)
    form.config.cover.originalFilename = res.data?.filename ?? file.name
    form.config.cover.documentPath = res.data?.path ?? null
    Message.success('封面上传成功')
  } catch {
    /* 拦截器已提示 */
  } finally {
    uploadingCover.value = false
  }
}

async function onDeleteCover() {
  if (!form.id) return
  coverDeleting.value = true
  try {
    await deleteYouyouTemplateCover(form.id)
    form.config.cover.originalFilename = null
    form.config.cover.documentPath = null
    Message.success('封面删除成功')
  } catch {
    /* 拦截器已提示 */
  } finally {
    coverDeleting.value = false
  }
}

async function onParseChange(_list: FileItem[], item: FileItem) {
  const file = item.file
  if (!file || !checkDocx(file)) return
  if (!form.id) {
    Message.warning('请先保存模板后再使用此功能')
    return
  }
  parsing.value = true
  try {
    const res = await parseYouyouTemplateFormat(form.id, file)
    const parsed = (res.data as any)?.config
    if (parsed) {
      const merged = deepMergeOverride(form.config, parsed)
      form.config = ensureConfigComplete(merged)
      Message.success('格式解析成功！已自动填充到各页')
    } else {
      Message.warning('解析完成，但未返回可用配置')
    }
  } catch {
    /* 拦截器已提示 */
  } finally {
    parsing.value = false
  }
}

async function onSave() {
  if (!form.name.trim()) {
    Message.error('请输入模板名称')
    return
  }
  saving.value = true
  try {
    if (form.id) {
      await updateYouyouTemplate(form.id, { name: form.name.trim(), config: form.config })
      Message.success('模板更新成功')
    } else {
      const res = await createYouyouTemplate({ name: form.name.trim(), config: form.config })
      form.id = res.data?.id ?? null
      Message.success('模板创建成功，现在可以上传封面或解析格式')
    }
    emit('saved')
  } catch {
    /* 拦截器已提示 */
  } finally {
    saving.value = false
  }
}

function close() {
  emit('update:visible', false)
}
</script>

<style scoped lang="scss">
.field-block {
  margin-bottom: 20px;

  .blk-label {
    display: block;
    margin-bottom: 8px;
    font-size: 0.875rem;
    font-weight: 500;
    color: var(--color-text-2);

    &.inline {
      display: inline-block;
      margin-bottom: 0;
      white-space: nowrap;
    }
  }

  .blk-hint {
    margin: 0 0 10px;
    font-size: 0.75rem;
    line-height: 1.6;
    color: var(--color-text-3);
  }
}

.w-full {
  width: 100%;
}

.mb-10 {
  margin-bottom: 10px;
}

.mb-16 {
  margin-bottom: 16px;
}

.mt-6 {
  margin-top: 6px;
}

.uploaded-file {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 10px 12px;
  margin-bottom: 10px;
  font-size: 0.875rem;
  color: var(--color-text-1);
  background: rgb(var(--primary-1));
  border: 1px solid var(--color-border-2);
  border-radius: 8px;

  .ok-icon {
    margin-right: 6px;
    color: rgb(var(--success-6));
  }
}

.hint-text {
  margin: 0 0 16px;
  font-size: 0.875rem;
  color: var(--color-text-2);
}

.section-head {
  margin-bottom: 16px;

  h3 {
    margin: 0 0 4px;
    font-size: 1rem;
    font-weight: 600;
    color: var(--color-text-1);
  }

  p {
    margin: 0;
    font-size: 0.8125rem;
    color: var(--color-text-3);
  }
}

.numbering-block {
  padding: 16px;
  margin-bottom: 20px;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;

  .num-row {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    align-items: center;
  }

  .num-select {
    width: 280px;
  }

  .custom-num {
    display: flex;
    flex-wrap: wrap;
    gap: 16px;
    margin-top: 12px;

    .cn-item {
      display: flex;
      gap: 6px;
      align-items: center;
      font-size: 0.75rem;
      color: var(--color-text-2);
    }

    .cn-input {
      width: 130px;
    }
  }

  .num-preview {
    padding: 10px 16px;
    margin-top: 12px;
    background: var(--color-bg-1);
    border: 1px solid var(--color-border-2);
    border-radius: 8px;

    .np-label {
      margin-bottom: 8px;
      font-size: 0.75rem;
      color: var(--color-text-3);
    }

    .np-row {
      display: flex;
      flex-wrap: wrap;
      gap: 30px;
      font-size: 0.8125rem;
      color: var(--color-text-1);
    }

    .np-key {
      color: var(--color-text-3);
    }
  }
}

.heading-preview,
.body-preview {
  padding: 16px;
  margin-bottom: 24px;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;

  .ctx {
    margin: 8px 0;
    font-size: 0.8125rem;
    color: var(--color-text-2);
  }
}

.preview-text {
  padding: 10px;
  margin: 8px 0;
  word-break: break-word;
  background: var(--color-bg-1);
  border: 1px dashed var(--color-border-2);
  border-radius: 6px;
}

.space-tip {
  font-size: 0.75rem;
  color: rgb(var(--primary-6));
  text-align: right;

  &.top {
    padding-top: 6px;
    border-top: 1px dashed rgb(var(--primary-6));
  }

  &.bottom {
    padding-bottom: 6px;
    border-bottom: 1px dashed rgb(var(--primary-6));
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

.inline-hint {
  margin-left: 10px;
  font-size: 0.75rem;
  color: var(--color-text-3);
}

@media (width <= 768px) {
  .numbering-block .num-select {
    width: 100%;
  }
}
</style>
