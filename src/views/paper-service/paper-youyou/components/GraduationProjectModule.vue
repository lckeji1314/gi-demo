<script setup lang="ts">
import type {
  GraduationConfig,
  GraduationConfigParams,
  GraduationDimension,
  GraduationHistoryRow,
  GraduationOutlineChapter
} from '@/apis/paper-service/youyou-graduation'
import type { YouyouTemplate } from '@/apis/paper-service/youyou-template'
import { Message } from '@arco-design/web-vue'
import {
  IconApps,
  IconArrowLeft,
  IconArrowRight,
  IconCode,
  IconDelete,
  IconEye,
  IconFile,
  IconPlus,
  IconSave
} from '@arco-design/web-vue/es/icon'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import {
  generateGraduationDescription,
  generateGraduationProject,
  getGraduationConfig,
  getGraduationOutline,
  saveGraduationOutline
} from '@/apis/paper-service/youyou-graduation'
import { useDevice } from '@/hooks'
import GraduationCaseDialog from './graduation/GraduationCaseDialog.vue'
import GraduationHistory from './graduation/GraduationHistory.vue'
import TemplatePickerDialog from './template/TemplatePickerDialog.vue'

defineOptions({ name: 'GraduationProjectModule' })

const { isMobile } = useDevice()
const view = ref('create')
const step = ref(1)
const form = reactive<GraduationConfigParams>({ title: '', category: 'computer', language: 'python', client: 'web', word_count: 8000 })
const wordCounts = [5000, 8000, 10000, 15000, 20000]
const config = ref<GraduationConfig | null>(null)
const dimensions = ref<GraduationDimension[]>([])
const description = ref('')
const chapters = ref<GraduationOutlineChapter[]>([])
const busy = ref('')
const error = ref('')
const titleTouched = ref(false)
const submitted = ref(false)
const selectedTemplate = ref<YouyouTemplate | null>(null)
const templateVisible = ref(false)
const caseVisible = ref(false)
const confirmVisible = ref(false)
const price = ref(0)
const priceScale = ref(2)
const priceLoading = ref(false)
const priceError = ref('')
const newTask = ref<GraduationHistoryRow | null>(null)
let disposed = false
let requestVersion = 0

const languageDimension = '后端语言'
const clientDimension = '前端/客户端'

const titleError = computed(() => {
  const length = Array.from(form.title.trim()).length
  return titleTouched.value && (length < 5 || length > 50) ? '请输入 5 至 50 字的毕设题目' : ''
})
const priceReady = computed(() => Number.isFinite(price.value) && price.value > 0)
const priceDisplay = computed(() => priceReady.value ? price.value.toFixed(priceScale.value) : '--')
const outlineCount = computed(() => chapters.value.reduce((count, chapter) => count + chapter.sections.length, 0))
const anchorLabels: Record<string, string> = {
  arch: '架构图',
  db: '表结构',
  ui: '系统截图',
  route: '技术路线图',
  model: '概念模型图',
  questionnaire: '量表题项',
  sample: '描述统计',
  reliability: '信效度检验',
  corr: '相关矩阵',
  diff: '差异分析',
  reg: '回归结果',
  sem: '结构方程',
  med: '中介效应',
  mod: '调节效应',
  hyp: '假设检验',
  variables: '变量定义',
  hetero: '异质性分析',
  robust: '稳健性检验'
}

function invalidateContent() {
  description.value = ''
  chapters.value = []
  step.value = 1
  error.value = ''
  confirmVisible.value = false
}

function invalidateDraft() {
  requestVersion++
  busy.value = ''
  config.value = null
  dimensions.value = []
  submitted.value = false
  invalidateContent()
}

watch(() => [form.title, form.category, form.word_count], invalidateDraft, { flush: 'sync' })
watch(dimensions, invalidateContent, { deep: true, flush: 'sync' })

function inferLanguage(title: string): 'python' | 'java' {
  return /spring\s*boot|spring\s*cloud|ssm\b|mybatis|\bjava\b|jsp|servlet|spring\s*mvc/i.test(title)
    ? 'java'
    : 'python'
}

function inferClient(title: string): 'web' | 'mp' {
  return /小程序/.test(title) ? 'mp' : 'web'
}

function languageFromOption(option: string): 'python' | 'java' | null {
  const value = option.trim().toLowerCase()
  if (value === 'python') return 'python'
  if (value === 'java') return 'java'
  return null
}

function clientFromOption(option: string): 'web' | 'mp' {
  return option.startsWith('微信小程序') ? 'mp' : 'web'
}

function applyGeneratedConfig(data: GraduationConfig, previous: GraduationDimension[]) {
  const nextDimensions = data.dimensions.map((item) => {
    let selected = item.selected || (!item.multi && item.options.length === 1 ? item.options[0] : undefined)
    let selectedList = [...(item.selected_list || [])]
    const old = previous.find((entry) => entry.dim === item.dim)
    if (old && item.dim !== languageDimension && item.dim !== clientDimension) {
      if (item.multi) selectedList = (old.selected_list || []).filter((option) => item.options.includes(option))
      else if (old.selected && item.options.includes(old.selected)) selected = old.selected
    }
    return { ...item, selected, selected_list: selectedList }
  })
  const language = nextDimensions.find((item) => item.dim === languageDimension)?.selected
  const client = nextDimensions.find((item) => item.dim === clientDimension)?.selected
  const resolvedLanguage = language ? languageFromOption(language) : null
  if (resolvedLanguage) form.language = resolvedLanguage
  form.client = data.client || (client ? clientFromOption(client) : form.client)
  config.value = data
  dimensions.value = nextDimensions
}

async function loadPrice() {
  if (priceLoading.value) return
  priceLoading.value = true
  priceError.value = ''
  try {
    const res = await getYouyouRuntimeConfig()
    if (disposed) return
    price.value = Number(res.data?.prices?.graduation_project) || 0
    const scale = Number(res.data?.scale)
    priceScale.value = Number.isFinite(scale) ? Math.max(0, Math.min(6, Math.trunc(scale))) : 2
  } catch (err) {
    if (!disposed) priceError.value = err instanceof Error ? err.message : '价格加载失败'
  } finally {
    if (!disposed) priceLoading.value = false
  }
}

async function runAction(name: string, action: (isCurrent: () => boolean) => Promise<void>) {
  if (busy.value) return
  const version = ++requestVersion
  const isCurrent = () => !disposed && version === requestVersion
  busy.value = name
  error.value = ''
  try {
    await action(isCurrent)
  } catch (err) {
    if (isCurrent()) error.value = err instanceof Error ? err.message : '请求失败，请稍后重试'
  } finally {
    if (isCurrent()) busy.value = ''
  }
}

async function createConfig(
  language = config.value ? form.language : inferLanguage(form.title),
  client = config.value ? form.client : inferClient(form.title)
) {
  titleTouched.value = true
  if (titleError.value) return
  await runAction('config', async (isCurrent) => {
    const previous = dimensions.value
    const res = await getGraduationConfig({
      title: form.title.trim(),
      category: form.category,
      word_count: form.word_count,
      language,
      client
    })
    if (!isCurrent()) return
    if (!res.data?.draft_id || !Array.isArray(res.data.dimensions)) throw new Error('未返回有效配置，请重新生成')
    applyGeneratedConfig(res.data, previous)
  })
}

function onDimensionChange(dimension: GraduationDimension, rawValue: string | number | boolean) {
  const value = String(rawValue)
  if (dimension.dim === languageDimension) {
    const language = languageFromOption(value)
    if (language && language !== form.language) createConfig(language, form.client)
    return
  }
  if (dimension.dim === clientDimension) {
    const client = clientFromOption(value)
    if (client !== form.client) createConfig(form.language, client)
    return
  }
  dimension.selected = value
}

async function nextDescription() {
  if (!config.value || busy.value) return
  const missing = dimensions.value.find((item) => !item.multi && !item.selected)
  if (missing) {
    error.value = `请选择${missing.dim}`
    return
  }
  if (description.value) {
    step.value = 2
    return
  }
  await runAction('description', async (isCurrent) => {
    const res = await generateGraduationDescription(config.value!.draft_id, dimensions.value)
    if (!isCurrent()) return
    if (!res.data?.description) throw new Error('未返回毕设描述，请重试')
    description.value = res.data.description
    chapters.value = []
    step.value = 2
  })
}

async function nextOutline() {
  if (!config.value || busy.value) return
  if (chapters.value.length) {
    step.value = 3
    return
  }
  await runAction('outline', async (isCurrent) => {
    const res = await getGraduationOutline(config.value!.draft_id)
    if (!isCurrent()) return
    if (!Array.isArray(res.data?.chapters) || !res.data.chapters.length) throw new Error('未返回论文大纲，请重试')
    chapters.value = res.data.chapters.map((chapter) => ({
      ...chapter,
      sections: (chapter.sections || []).map((section) => ({ ...section }))
    }))
    step.value = 3
  })
}

function validChapters() {
  if (chapters.value.length < 4 || chapters.value.length > 30) {
    error.value = '论文大纲需要 4 至 30 章'
    return null
  }
  if (chapters.value.some((chapter) => !chapter.title.trim() || chapter.sections.some((section) => !section.title.trim()))) {
    error.value = '请填写所有章节和小节的标题'
    return null
  }
  return chapters.value.map((chapter) => ({
    ...chapter,
    title: chapter.title.trim(),
    sections: chapter.sections.map((section) => ({ ...section, title: section.title.trim() }))
  }))
}

async function saveOutline() {
  const value = validChapters()
  if (!value || !config.value) return
  await runAction('save', async (isCurrent) => {
    await saveGraduationOutline(config.value!.draft_id, value)
    if (!isCurrent()) return
    chapters.value = value
    Message.success('大纲已保存')
  })
}

function openConfirmation() {
  error.value = ''
  if (!priceReady.value) {
    error.value = '请先配置毕业设计价格'
    return
  }
  if (validChapters() && config.value && !submitted.value) confirmVisible.value = true
}

async function submitProject() {
  if (!config.value || submitted.value || !priceReady.value || busy.value) return
  const value = validChapters()
  if (!value) {
    confirmVisible.value = false
    return
  }
  await runAction('submit', async (isCurrent) => {
    const draftId = config.value!.draft_id
    await saveGraduationOutline(draftId, value)
    if (!isCurrent()) return
    const res = await generateGraduationProject({
      draft_id: draftId,
      template_id: selectedTemplate.value?.id || 'template-default-001',
      template_config: selectedTemplate.value?.config
    })
    if (!isCurrent()) return
    if (!res.data?.task_id) throw new Error('未返回任务编号，请先刷新历史记录核对订单')
    submitted.value = true
    confirmVisible.value = false
    newTask.value = {
      id: 0,
      draft_id: draftId,
      task_id: res.data.task_id,
      order_id: res.data.order_id,
      title: form.title.trim(),
      category: form.category,
      word_count: form.word_count,
      final_price: res.data.charged === false ? 0 : price.value,
      status: res.data.status || res.data.stage || 'pending',
      stage: res.data.stage || 'pending',
      detail: res.data.detail,
      create_time: new Date().toLocaleString('zh-CN', { hour12: false })
    }
    view.value = 'history'
    Message.success('毕业设计任务已提交')
  })
}

function resetForm() {
  invalidateDraft()
  form.title = ''
  selectedTemplate.value = null
  titleTouched.value = false
  view.value = 'create'
}

function addChapter() {
  if (chapters.value.length < 30) chapters.value.push({ title: '新章节', sections: [{ title: '新小节', anchor: null }] })
}

function removeChapter(index: number) {
  if (chapters.value.length > 4) chapters.value.splice(index, 1)
}

function removeSection(chapterIndex: number, sectionIndex: number) {
  const sections = chapters.value[chapterIndex].sections
  sections.splice(sectionIndex, 1)
}

onMounted(loadPrice)
onBeforeUnmount(() => {
  disposed = true
  requestVersion++
})
</script>

<template>
  <div class="graduation-module" :class="{ 'is-mobile': isMobile }">
    <header class="grad-header">
      <h2>毕业设计</h2>
      <a-button @click="caseVisible = true"><template #icon><IconEye /></template>交付案例</a-button>
    </header>

    <a-tabs v-model:active-key="view" class="grad-tabs">
      <a-tab-pane key="create" title="新建毕设" />
      <a-tab-pane key="history" title="生成记录" />
    </a-tabs>

    <div v-show="view === 'create'">
      <a-alert v-if="submitted" type="success" class="grad-alert">
        本次毕业设计已提交
        <template #action><a-link @click="resetForm">新建毕设</a-link></template>
      </a-alert>
      <a-steps :current="step" :small="isMobile" class="grad-steps" :label-placement="isMobile ? 'vertical' : 'horizontal'">
        <a-step title="毕设配置" />
        <a-step title="毕设描述" />
        <a-step title="论文大纲" />
      </a-steps>

      <section v-show="step === 1" class="grad-section">
        <a-form :model="form" layout="vertical" :disabled="!!busy || submitted">
          <a-form-item label="毕设类型" field="category" required>
            <a-radio-group v-model="form.category" type="button">
              <a-radio value="computer"><IconCode /> 计算机类</a-radio>
              <a-radio value="empirical"><IconFile /> 实证分析类</a-radio>
            </a-radio-group>
          </a-form-item>
          <a-form-item label="毕设题目" field="title" required :error="titleError">
            <a-input
              v-model="form.title"
              :max-length="50"
              show-word-limit
              allow-clear
              aria-label="毕设题目"
              :placeholder="form.category === 'computer' ? '例如：基于 Django 的图书借阅管理系统' : '例如：社交媒体使用对大学生学习投入的影响研究'"
              @blur="titleTouched = true"
            />
          </a-form-item>
          <div class="grad-form-grid">
            <a-form-item label="论文字数" field="word_count" required>
              <a-select v-model="form.word_count" aria-label="论文字数">
                <a-option v-for="count in wordCounts" :key="count" :value="count">{{ count.toLocaleString() }} 字</a-option>
              </a-select>
            </a-form-item>
          </div>
        </a-form>
        <div class="config-action">
          <a-button :type="config ? 'outline' : 'primary'" :loading="busy === 'config'" :disabled="!!busy || submitted" @click="createConfig()">
            <template #icon><IconApps v-if="config" /><IconPlus v-else /></template>
            {{ config ? '更新项目配置' : '生成毕设配置' }}
          </a-button>
        </div>

        <div v-if="config" class="dimension-section">
          <div class="section-heading"><h3>项目配置</h3><a-tag color="green">已生成</a-tag></div>
          <p v-if="config.data_type_reason" class="data-type-reason">{{ config.data_type_reason }}</p>
          <a-form :model="{}" layout="vertical" :disabled="!!busy || submitted">
            <a-form-item v-for="dimension in dimensions" :key="dimension.dim" :label="dimension.dim" :required="!dimension.multi">
              <a-checkbox-group v-if="dimension.multi" v-model="dimension.selected_list" :aria-label="dimension.dim" class="dimension-options">
                <a-checkbox v-for="option in dimension.options" :key="option" :value="option">{{ option }}</a-checkbox>
              </a-checkbox-group>
              <a-radio-group v-else :model-value="dimension.selected" :aria-label="dimension.dim" class="dimension-options" @change="onDimensionChange(dimension, $event)">
                <a-radio v-for="option in dimension.options" :key="option" :value="option">{{ option }}</a-radio>
              </a-radio-group>
            </a-form-item>
          </a-form>
        </div>
      </section>

      <section v-show="step === 2" class="grad-section">
        <div class="section-heading"><h3>毕设描述</h3><a-tag>已确认配置</a-tag></div>
        <div class="draft-summary">
          <strong>{{ form.title }}</strong>
          <span>{{ form.category === 'computer' ? '计算机类' : '实证分析类' }} · {{ form.word_count.toLocaleString() }} 字</span>
        </div>
        <a-textarea :model-value="description" readonly aria-label="毕设描述" :auto-size="{ minRows: 14, maxRows: 28 }" class="description-content" />
      </section>

      <section v-show="step === 3" class="grad-section">
        <div class="section-heading outline-heading">
          <div><h3>论文大纲</h3><span class="muted">{{ chapters.length }} 章 · {{ outlineCount }} 节</span></div>
          <a-space wrap>
            <a-button :disabled="!!busy || submitted || chapters.length >= 30" @click="addChapter"><template #icon><IconPlus /></template>添加章节</a-button>
            <a-button :loading="busy === 'save'" :disabled="!!busy || submitted" @click="saveOutline"><template #icon><IconSave /></template>保存大纲</a-button>
          </a-space>
        </div>
        <div class="outline-editor">
          <div v-for="(chapter, chapterIndex) in chapters" :key="chapterIndex" class="outline-chapter">
            <div class="outline-row chapter-row">
              <span class="chapter-number">{{ String(chapterIndex + 1).padStart(2, '0') }}</span>
              <a-input v-model="chapter.title" :max-length="200" :disabled="!!busy || submitted" :aria-label="`第 ${chapterIndex + 1} 章标题`" placeholder="章节标题" />
              <a-popconfirm :content="chapter.sections.some((section) => section.anchor) ? '本章包含图表关联，删除后会影响论文内容，确认删除？' : '确认删除本章及全部小节？'" @ok="removeChapter(chapterIndex)">
                <a-tooltip :content="chapters.length <= 4 ? '至少保留 4 章' : '删除章节'">
                  <a-button type="text" status="danger" :disabled="chapters.length <= 4 || !!busy || submitted" :aria-label="`删除第 ${chapterIndex + 1} 章`"><template #icon><IconDelete /></template></a-button>
                </a-tooltip>
              </a-popconfirm>
            </div>
            <div class="outline-sections">
              <div v-for="(section, sectionIndex) in chapter.sections" :key="sectionIndex" class="outline-row section-row">
                <span class="section-number">{{ chapterIndex + 1 }}.{{ sectionIndex + 1 }}</span>
                <div class="section-title-input">
                  <a-input v-model="section.title" :max-length="200" :disabled="!!busy || submitted" :aria-label="`第 ${chapterIndex + 1}.${sectionIndex + 1} 节标题`" placeholder="小节标题" />
                  <a-tag v-if="section.anchor" color="orange" size="small">{{ anchorLabels[section.anchor] || '关联图表' }}</a-tag>
                </div>
                <a-popconfirm :content="section.anchor ? '该小节已关联生成图表，确认删除？' : '确认删除本小节？'" @ok="removeSection(chapterIndex, sectionIndex)">
                  <a-tooltip content="删除小节">
                    <a-button type="text" status="danger" :disabled="!!busy || submitted" :aria-label="`删除第 ${chapterIndex + 1}.${sectionIndex + 1} 节`"><template #icon><IconDelete /></template></a-button>
                  </a-tooltip>
                </a-popconfirm>
              </div>
              <a-button type="text" :disabled="!!busy || submitted || chapter.sections.length >= 50" @click="chapter.sections.push({ title: '新小节', anchor: null })"><template #icon><IconPlus /></template>添加小节</a-button>
            </div>
          </div>
        </div>
        <div class="template-section">
          <h3>论文排版模板</h3>
          <div class="template-selection">
            <span>{{ selectedTemplate?.name || '通用标准模板' }}</span>
            <a-space>
              <a-button :disabled="!!busy || submitted" @click="templateVisible = true"><template #icon><IconApps /></template>{{ selectedTemplate ? '更换模板' : '选择模板' }}</a-button>
              <a-tooltip v-if="selectedTemplate" content="恢复通用模板">
                <a-button :disabled="!!busy || submitted" aria-label="恢复通用模板" @click="selectedTemplate = null"><template #icon><IconDelete /></template></a-button>
              </a-tooltip>
            </a-space>
          </div>
        </div>
      </section>

      <a-alert v-if="error" type="error" class="grad-alert" role="alert">{{ error }}</a-alert>
      <a-alert v-if="priceError" type="warning" class="grad-alert">
        {{ priceError }}
        <template #action><a-link @click="loadPrice">重新加载价格</a-link></template>
      </a-alert>
      <div class="grad-footer">
        <div class="price-summary">
          <span class="muted">毕业设计费用</span>
          <strong>{{ priceLoading ? '加载中' : `¥ ${priceDisplay}` }}</strong>
          <span v-if="!priceLoading && !priceReady && !priceError" class="price-unavailable">请先配置毕业设计价格</span>
        </div>
        <div class="step-actions">
          <a-button v-if="step > 1" :disabled="!!busy || submitted" @click="step--; error = ''"><template #icon><IconArrowLeft /></template>上一步</a-button>
          <a-button v-if="step === 1" type="primary" :loading="busy === 'description'" :disabled="!config || !!busy || submitted" @click="nextDescription">生成毕设描述<IconArrowRight /></a-button>
          <a-button v-else-if="step === 2" type="primary" :loading="busy === 'outline'" :disabled="!!busy || submitted" @click="nextOutline">生成论文大纲<IconArrowRight /></a-button>
          <a-button v-else type="primary" :disabled="!!busy || !priceReady || priceLoading || submitted" @click="openConfirmation">确认生成</a-button>
        </div>
      </div>
    </div>

    <GraduationHistory v-show="view === 'history'" :new-task="newTask" :price-scale="priceScale" />

    <a-modal
      v-model:visible="confirmVisible"
      title="确认毕业设计订单"
      :width="isMobile ? '94%' : 480"
      :mask-closable="!busy"
      :closable="!busy"
      :esc-to-close="!busy"
      :footer="false"
    >
      <dl class="confirm-details">
        <dt>毕设题目</dt><dd>{{ form.title }}</dd>
        <dt>毕设类型</dt><dd>{{ form.category === 'computer' ? '计算机类' : '实证分析类' }}</dd>
        <dt>论文字数</dt><dd>{{ form.word_count.toLocaleString() }} 字</dd>
        <dt>排版模板</dt><dd>{{ selectedTemplate?.name || '通用标准模板' }}</dd>
        <dt>支付方式</dt><dd>账户余额</dd>
        <dt>实付费用</dt><dd class="confirm-price">¥ {{ priceDisplay }}</dd>
      </dl>
      <a-alert v-if="error" type="error" class="grad-alert">{{ error }}</a-alert>
      <div class="confirm-actions">
        <a-button :disabled="!!busy" @click="confirmVisible = false">取消</a-button>
        <a-button type="primary" :loading="busy === 'submit'" :disabled="!priceReady || submitted" @click="submitProject">确认支付并生成</a-button>
      </div>
    </a-modal>
    <TemplatePickerDialog v-model:visible="templateVisible" :selected-id="selectedTemplate?.id || ''" @pick="selectedTemplate = $event" />
    <GraduationCaseDialog v-model:visible="caseVisible" :category="form.category" />
  </div>
</template>

<style scoped lang="scss">
.graduation-module {
  width: 100%;
  max-width: 1160px;
  margin: 0 auto;
  color: var(--color-text-1);
}

.grad-header,
.section-heading,
.template-selection,
.grad-footer,
.step-actions,
.confirm-actions {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.grad-header {
  flex-wrap: wrap;
  margin-bottom: 16px;
}

h2,
h3 {
  margin: 0;
  font-weight: 600;
  color: var(--color-text-1);
}

h2 {
  font-size: 20px;
}

h3 {
  font-size: 15px;
}

.grad-tabs {
  margin-bottom: 24px;

  :deep(.arco-tabs-content) {
    padding: 0;
  }
}

.grad-steps {
  max-width: 850px;
  margin: 0 auto 32px;
}

.grad-section {
  padding-bottom: 24px;
}

.grad-form-grid {
  max-width: 360px;
}

.config-action {
  display: flex;
  justify-content: flex-end;
}

.dimension-section {
  padding-top: 24px;
  margin-top: 24px;
  border-top: 1px solid var(--color-border-2);
}

.section-heading {
  justify-content: flex-start;
  margin-bottom: 20px;
}

.data-type-reason {
  padding-left: 12px;
  margin: 0 0 20px;
  line-height: 1.7;
  color: var(--color-text-2);
  border-left: 3px solid rgb(var(--primary-4));
}

.dimension-options {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 24px;
  width: 100%;

  :deep(.arco-checkbox),
  :deep(.arco-radio) {
    max-width: 100%;
    margin-right: 0;
    line-height: 1.6;
  }

  :deep(.arco-checkbox-label),
  :deep(.arco-radio-label) {
    overflow-wrap: anywhere;
    white-space: normal;
  }
}

.draft-summary {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 0 0 20px;
  line-height: 1.7;
  overflow-wrap: anywhere;

  span {
    color: var(--color-text-3);
  }
}

.description-content :deep(textarea) {
  line-height: 1.85;
}

.outline-heading {
  flex-wrap: wrap;
  justify-content: space-between;

  > div:first-child {
    display: flex;
    gap: 12px;
    align-items: center;
  }
}

.outline-chapter {
  padding: 20px 0;
  border-top: 1px solid var(--color-border-2);
}

.outline-row {
  display: flex;
  gap: 12px;
  align-items: center;
  min-width: 0;

  > .arco-input-wrapper,
  > .section-title-input {
    flex: 1;
    min-width: 0;
  }
}

.chapter-number {
  flex: 0 0 32px;
  font-size: 16px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  color: rgb(var(--primary-6));
}

.outline-sections {
  padding-top: 12px;
  padding-left: 44px;
}

.section-row {
  margin-bottom: 12px;
}

.section-number {
  flex: 0 0 34px;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--color-text-3);
}

.section-title-input {
  display: flex;
  gap: 8px;
  align-items: center;

  .arco-input-wrapper {
    flex: 1;
    min-width: 0;
  }
}

.template-section {
  padding-top: 24px;
  border-top: 1px solid var(--color-border-2);

  h3 {
    margin-bottom: 16px;
  }
}

.template-selection {
  gap: 24px;
  justify-content: flex-start;

  > span {
    min-width: 0;
    overflow-wrap: anywhere;
  }
}

.grad-alert {
  margin-bottom: 20px;
}

.grad-footer {
  flex-wrap: wrap;
  gap: 20px;
  padding: 20px 0 0;
  border-top: 1px solid var(--color-border-2);
}

.price-summary {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: baseline;

  strong {
    font-size: 22px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    color: rgb(var(--primary-6));
  }
}

.muted {
  font-size: 12px;
  color: var(--color-text-3);
}

.price-unavailable {
  width: 100%;
  font-size: 12px;
  color: var(--color-text-2);
}

.step-actions {
  flex-wrap: wrap;
}

.confirm-details {
  display: grid;
  grid-template-columns: 80px minmax(0, 1fr);
  gap: 18px 16px;
  margin: 0 0 24px;
  line-height: 1.6;

  dt {
    color: var(--color-text-3);
  }

  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
}

.confirm-price {
  font-size: 20px;
  font-weight: 600;
  color: rgb(var(--primary-6));
}

.confirm-actions {
  flex-wrap: wrap;
  justify-content: flex-end;
}

@media (width <= 767px) {
  .grad-header {
    gap: 8px;
  }

  h2 {
    font-size: 18px;
  }

  .grad-steps {
    margin-bottom: 24px;

    :deep(.arco-steps-item) {
      flex: 1;
      min-width: 0;
      margin-right: 0;
    }

    :deep(.arco-steps-item-content) {
      width: 100%;
    }

    :deep(.arco-steps-item-node) {
      margin-left: calc(50% - 10px);
    }

    :deep(.arco-steps-item-tail) {
      left: calc(50% + 18px);
    }

    :deep(.arco-steps-item:last-child .arco-steps-item-tail) {
      display: none;
    }
  }

  .outline-row {
    gap: 8px;
  }

  .outline-sections {
    padding-left: 8px;
  }

  .section-number {
    flex-basis: 28px;
  }

  .section-title-input {
    flex-wrap: wrap;

    .arco-input-wrapper {
      flex-basis: 100%;
    }
  }

  .template-selection {
    flex-wrap: wrap;
    gap: 12px;
  }
}
</style>
