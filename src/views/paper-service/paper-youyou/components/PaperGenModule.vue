<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">论文下单</h2>
      <p class="yy-subtitle">填写论文标题与设置，智能生成大纲并下单，支持任务书、开题报告与降 AIGC 等附加文档。</p>
    </header>

    <!-- 论文设置 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">论文设置</h3>
      </div>
      <a-form :model="form" layout="vertical">
        <a-row :gutter="16">
          <!-- 论文标题 + 生成题目 -->
          <a-col :xs="24" :md="14">
            <a-form-item label="论文标题" required>
              <a-input-group class="w-full">
                <a-input v-model="form.title" placeholder="请输入论文标题" allow-clear class="title-input" />
                <a-button type="primary" :loading="titleLoading" @click="genTitles">
                  {{ titleLoading ? '生成中...' : '生成题目' }}
                </a-button>
              </a-input-group>
            </a-form-item>
          </a-col>

          <!-- 专业方向 -->
          <a-col :xs="24" :md="10">
            <a-form-item>
              <template #label>
                <span class="yy-label-with-tip">
                  专业方向
                  <a-tooltip content="不选择则自动识别学科类型">
                    <IconInfoCircle class="yy-tip-icon" />
                  </a-tooltip>
                </span>
              </template>
              <a-auto-complete
                v-model="majorSearchText"
                :data="majorOptions"
                placeholder="搜索专业（如：学前教育、临床医学）"
                allow-clear
                class="w-full"
                @search="onMajorSearch"
                @select="onMajorSelect"
              >
                <template #option="{ data }">
                  <div class="major-option">
                    <span class="major-label">{{ data.label }}</span>
                    <span class="major-category">{{ data.categoryName }}</span>
                  </div>
                </template>
              </a-auto-complete>
            </a-form-item>
          </a-col>
        </a-row>

        <!-- 论文字数 -->
        <a-row :gutter="16">
          <a-col :xs="24" :md="10">
            <a-form-item label="论文字数" required>
              <a-select v-model="form.word_count" placeholder="选择论文字数" class="w-full">
                <a-option v-for="w in wordCountOptions" :key="w" :value="w">{{ w }} 字</a-option>
              </a-select>
            </a-form-item>
          </a-col>
        </a-row>

        <!-- 特殊要求 -->
        <a-form-item label="特殊要求">
          <a-textarea
            v-model="form.requirements"
            :auto-size="{ minRows: 4, maxRows: 8 }"
            placeholder="请输入论文的特殊要求（选填）"
          />
        </a-form-item>

        <!-- 排版模板（选填） -->
        <a-form-item label="排版模板（选填）">
          <div class="yy-tpl-pick">
            <button
              type="button"
              class="yy-tile yy-tpl-tile"
              :class="{ 'is-active': !!selectedTemplate }"
              :aria-pressed="!!selectedTemplate"
              @click="templateDialogVisible = true"
            >
              <span class="yy-tile-head">
                <IconApps class="yy-tile-icon" />
                <span class="yy-tile-label">{{ selectedTemplate ? selectedTemplate.name : '选择排版模板' }}</span>
              </span>
              <span class="yy-tile-desc yy-ellipsis">
                {{ selectedTemplate ? '已选择自定义模板，可点击更换' : '不选择则使用通用标准排版' }}
              </span>
            </button>
            <a-button v-if="selectedTemplate" type="text" status="danger" size="small" @click="clearTemplate">
              <template #icon><IconDelete /></template>清除
            </a-button>
          </div>
        </a-form-item>

        <!-- 上传开题报告 -->
        <a-form-item>
          <template #label>
            <span class="yy-label-with-tip">
              上传开题报告（可选）
              <a-tooltip content="上传开题报告后，系统将自动解析并填充论文标题、大纲等信息">
                <IconInfoCircle class="yy-tip-icon" />
              </a-tooltip>
            </span>
          </template>
          <a-upload
            :auto-upload="false"
            :show-file-list="false"
            accept=".docx"
            :disabled="proposalParsing"
            @change="onProposalFile"
          >
            <template #upload-button>
              <a-button :loading="proposalParsing">
                <template #icon><IconUpload /></template>
                {{ proposalParsing ? '正在解析...' : (proposalFileName || '点击上传开题报告 (.docx)') }}
              </a-button>
            </template>
          </a-upload>
          <div v-if="proposalFileName && !proposalParsing" class="proposal-done">
            <span class="ok"><IconCheckCircle /> 已上传: {{ proposalFileName }}</span>
            <a-link status="danger" @click="clearProposalFile">清除</a-link>
          </div>
          <div v-if="proposalError" class="proposal-error">{{ proposalError }}</div>
        </a-form-item>

        <a-row :gutter="16">
          <!-- 论文内容选项 -->
          <a-col :xs="24" :md="12">
            <a-form-item label="论文内容选项">
              <div class="yy-toggle-group">
                <div class="yy-toggle-row">
                  <span class="yy-toggle-label">生成图表</span>
                  <a-switch v-model="form.enable_chart" />
                </div>
                <div class="yy-toggle-row">
                  <span class="yy-toggle-label">生成表格</span>
                  <a-switch v-model="form.enable_table" />
                </div>
                <div class="yy-toggle-row">
                  <span class="yy-toggle-label">生成问卷调查表（问卷类附录）</span>
                  <a-switch v-model="form.enable_appendix" />
                </div>
                <div class="yy-toggle-row">
                  <span class="yy-toggle-label">
                    精准标注
                    <span class="yy-toggle-sub">（正文角标引用参考文献，可能会降低质量）</span>
                  </span>
                  <a-switch v-model="form.enable_citation" />
                </div>
              </div>
            </a-form-item>
          </a-col>

          <!-- 附加文档 -->
          <a-col :xs="24" :md="12">
            <a-form-item label="附加文档">
              <div class="yy-toggle-group">
                <div class="yy-toggle-row">
                  <span class="yy-toggle-label">生成任务书 <span class="yy-addon-price">(+¥{{ addonDisplay(prices.taskbook) }})</span></span>
                  <a-switch v-model="form.generate_task_book" />
                </div>
                <div class="yy-toggle-row">
                  <span class="yy-toggle-label">生成开题报告 <span class="yy-addon-price">(+¥{{ addonDisplay(prices.proposal) }})</span></span>
                  <a-switch v-model="form.generate_proposal" />
                </div>
                <div class="yy-toggle-row">
                  <span class="yy-toggle-label">降AIGC <span class="yy-addon-price">(+¥{{ addonDisplay(prices.reduce_aigc) }})</span></span>
                  <a-switch v-model="form.reduce_aigc" />
                </div>
                <!-- 降AIGC 开启后选择检测平台（必选其一，默认知网） -->
                <div v-if="form.reduce_aigc" class="yy-platform-row">
                  <span class="yy-platform-label">检测平台</span>
                  <a-radio-group v-model="form.aigc_platform" type="button" size="small">
                    <a-radio value="cnki">知网</a-radio>
                    <a-radio value="vip">维普</a-radio>
                    <a-radio value="other">格子达</a-radio>
                    <a-radio value="paperyy">其他平台</a-radio>
                  </a-radio-group>
                </div>
              </div>
            </a-form-item>
          </a-col>
        </a-row>

        <!-- 参考文献（可选，可编辑/清空） -->
        <a-form-item>
          <template #label>
            <span class="yy-label-with-tip">
              参考文献（可选）
              <a-tooltip content="粘贴自定义参考文献，生成时将按此引用；留空则由系统自动生成">
                <IconInfoCircle class="yy-tip-icon" />
              </a-tooltip>
            </span>
          </template>
          <a-textarea
            v-model="form.custom_references"
            :auto-size="{ minRows: 3, maxRows: 8 }"
            placeholder="每行一条参考文献，例如：&#10;[1] 张三. 论文标题[J]. 期刊名, 2024, 12(3): 45-50.&#10;留空则由系统自动生成参考文献"
            allow-clear
          />
        </a-form-item>
      </a-form>
    </section>

    <!-- 论文大纲 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">论文大纲</h3>
        <div class="yy-section-actions">
          <span v-if="outlineGenerated" class="yy-meta-hint">可编辑修改</span>
          <a-button type="primary" size="small" :loading="outlineLoading" @click="openOutlineLevelModal">
            {{ outlineLoading ? '正在生成大纲...' : '生成大纲' }}
          </a-button>
        </div>
      </div>

      <div class="yy-outline-panel">
        <div v-if="!outlineGenerated" class="outline-empty">
          <a-spin v-if="outlineLoading" tip="正在生成大纲，请耐心等待...">
            <div class="spin-placeholder" />
          </a-spin>
          <a-empty v-else description="暂无大纲数据，请先生成大纲" />
        </div>

        <div v-else class="outline-tree">
          <div class="tree-toolbar">
            <a-button type="primary" size="small" @click="addChapter">
              <template #icon><IconPlus /></template>添加章节
            </a-button>
          </div>

          <div v-for="(chapter, cIndex) in outlineChapters" :key="cIndex" class="chapter-block">
            <a-row :gutter="8" align="center">
              <a-col flex="auto">
                <a-input v-model="chapter.chapter_title" size="small" placeholder="章节标题">
                  <template #prepend>{{ chapterNumber(cIndex) }}</template>
                </a-input>
              </a-col>
              <a-col flex="40px" class="row-actions">
                <a-button type="primary" status="danger" size="mini" shape="circle" @click="removeChapter(cIndex)">
                  <template #icon><IconDelete /></template>
                </a-button>
              </a-col>
            </a-row>

            <div class="section-list">
              <div v-for="(section, sIndex) in chapter.sections" :key="sIndex" class="section-block">
                <a-row :gutter="8" align="center">
                  <a-col flex="auto">
                    <a-input v-model="section.section_title" size="mini" placeholder="小节标题">
                      <template #prepend>{{ sectionNumber(cIndex, sIndex) }}</template>
                    </a-input>
                  </a-col>
                  <a-col flex="76px" class="row-actions">
                    <a-button type="primary" size="mini" shape="circle" title="添加三级标题" @click="addSubsection(cIndex, sIndex)">
                      <template #icon><IconPlus /></template>
                    </a-button>
                    <a-button type="primary" status="danger" size="mini" shape="circle" @click="removeSection(cIndex, sIndex)">
                      <template #icon><IconMinus /></template>
                    </a-button>
                  </a-col>
                </a-row>

                <div v-if="section.subsections && section.subsections.length" class="subsection-list">
                  <a-row
                    v-for="(sub, subIndex) in section.subsections"
                    :key="subIndex"
                    :gutter="8"
                    align="center"
                    class="subsection-row"
                  >
                    <a-col flex="auto">
                      <a-input v-model="sub.subsection_title" size="mini" placeholder="三级标题">
                        <template #prepend>{{ subsectionNumber(cIndex, sIndex, subIndex) }}</template>
                      </a-input>
                    </a-col>
                    <a-col flex="40px" class="row-actions">
                      <a-button type="primary" status="danger" size="mini" shape="circle" @click="removeSubsection(cIndex, sIndex, subIndex)">
                        <template #icon><IconMinus /></template>
                      </a-button>
                    </a-col>
                  </a-row>
                </div>
              </div>
              <a-link @click="addSection(cIndex)"><IconPlus /> 添加小节</a-link>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- 费用 + 提交 -->
    <section class="yy-section">
      <div class="yy-costbar">
        <div class="yy-cost">
          <span class="yy-cost-label">预估费用</span>
          <span class="yy-cost-amount">¥{{ estimatedPrice.toFixed(priceScale) }}</span>
        </div>
        <a-space>
          <a-button @click="resetForm">重置</a-button>
          <a-button type="primary" size="large" class="yy-submit" :loading="submitting" @click="submit">提交订单</a-button>
        </a-space>
      </div>
    </section>

    <!-- 生成任务 -->
    <Transition name="yy-reveal">
      <section v-if="tasks.length" class="yy-section">
        <div class="yy-section-head">
          <h3 class="yy-section-title">生成任务</h3>
        </div>
        <div class="yy-tasks">
          <div v-for="task in tasks" :key="task.task_id" class="yy-task">
            <div class="yy-task-head">
              <span class="yy-task-name">{{ task.title }}</span>
              <a-tag :color="taskTagColor(task.status)" size="small">{{ taskTagText(task.status) }}</a-tag>
            </div>
            <a-progress
              :percent="task.status === 'completed' || task.status === 'failed' ? 1 : (task.progress || 0) / 100"
              :status="task.status === 'completed' ? 'success' : (task.status === 'failed' ? 'danger' : 'normal')"
            />
            <div class="yy-task-foot">
              <span class="yy-task-msg">
                <span v-if="task.status === 'failed'" class="text-danger">{{ task.error_msg || '生成失败' }}</span>
                <span v-else-if="task.status !== 'completed'">生成中...</span>
              </span>
              <a-space v-if="task.status === 'completed'" wrap>
                <a-button type="primary" size="small" @click="download(task, '')">
                  <template #icon><IconDownload /></template>下载正文
                </a-button>
                <a-button v-if="task.with_taskbook" size="small" @click="download(task, 'taskbook')">
                  下载任务书
                </a-button>
                <a-button v-if="task.with_proposal" size="small" @click="download(task, 'proposal')">
                  下载开题报告
                </a-button>
              </a-space>
            </div>
          </div>
        </div>
      </section>
    </Transition>

    <!-- 选择论文题目弹窗 -->
    <a-modal v-model:visible="showTitleModal" title="选择论文题目" :footer="false" width="600px">
      <div v-if="titleSuggestions.length">
        <p class="modal-tip">点击选择一个题目：</p>
        <div
          v-for="(t, i) in titleSuggestions"
          :key="i"
          class="title-card"
          @click="selectTitle(t)"
        >
          <span class="title-index">{{ i + 1 }}.</span>
          <span>{{ t }}</span>
        </div>
      </div>
      <a-empty v-else description="暂无题目" />
      <div class="modal-footer">
        <a-button @click="showTitleModal = false">取消</a-button>
        <a-button type="primary" :loading="titleLoading" @click="genTitles">换一批</a-button>
      </div>
    </a-modal>

    <!-- 选择大纲级别弹窗 -->
    <a-modal v-model:visible="showOutlineLevelModal" title="选择大纲级别" :footer="false" width="420px">
      <p class="modal-tip">选择生成的大纲层级深度：</p>
      <div class="level-list">
        <button type="button" class="level-card" @click="generateOutline(2)">
          <span class="level-badge">2级</span>
          <div class="level-text">
            <div class="level-title">二级标题</div>
            <div class="level-desc">章 → 节（如：第一章 → 1.1）</div>
          </div>
        </button>
        <button type="button" class="level-card" @click="generateOutline(3)">
          <span class="level-badge">3级</span>
          <div class="level-text">
            <div class="level-title">三级标题</div>
            <div class="level-desc">章 → 节 → 小节（如：第一章 → 1.1 → 1.1.1）</div>
          </div>
        </button>
      </div>
      <div class="level-note">三级标题适合长篇论文，结构更详细</div>
    </a-modal>

    <!-- 排版模板选择 / 管理对话框 -->
    <TemplatePickerDialog
      v-model:visible="templateDialogVisible"
      :selected-id="selectedTemplate ? String(selectedTemplate.id) : ''"
      @pick="onTemplatePick"
    />
  </div>
</template>

<script setup lang="ts">
import type { FileItem } from '@arco-design/web-vue'
import type {
  YouyouOutlineChapter,
  YouyouPaperGenerateParams
} from '@/apis/paper-service/youyou-paper'
import type { YouyouTemplate } from '@/apis/paper-service/youyou-template'
import { Message } from '@arco-design/web-vue'
import {
  IconApps,
  IconCheckCircle,
  IconDelete,
  IconDownload,
  IconInfoCircle,
  IconMinus,
  IconPlus,
  IconUpload
} from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import {
  downloadYouyouPaper,
  generateYouyouPaper,
  generateYouyouPaperOutline,
  generateYouyouPaperTitles,
  getYouyouPaperStatus,
  parseYouyouProposal
} from '@/apis/paper-service/youyou-paper'
import { useDevice } from '@/hooks'
import { usePollTask } from './common/usePollTask'
import { allMajors, findMajorLabel } from './common/youyouMajors'
import TemplatePickerDialog from './template/TemplatePickerDialog.vue'

defineOptions({ name: 'PaperGenModule' })

const { isMobile } = useDevice()

const wordCountOptions = [3000, 5000, 6000, 8000, 10000, 12000, 15000, 20000]

// 表单字段与 vendor paperForm 1:1（含默认值：图表/表格默认开，附录/精准标注默认关，字数默认 6000）。
const form = reactive({
  title: '',
  subject_type: 'auto',
  sub_category: '',
  word_count: 3000,
  major: '',
  requirements: '',
  custom_outline: '',
  enable_chart: true,
  enable_table: true,
  enable_appendix: false,
  enable_citation: false,
  custom_references: '',
  generate_task_book: false,
  generate_proposal: false,
  reduce_aigc: false,
  aigc_platform: 'cnki'
})

// 运行时价格配置（prices.paper/taskbook/proposal/reduce_aigc，均为最终单价）。
const prices = reactive<Record<string, number>>({})
// 价格小数位数（jg_price_scale，默认 2）。
const priceScale = ref(2)

onMounted(async () => {
  try {
    const res = await getYouyouRuntimeConfig()
    if (res.data) {
      Object.assign(prices, res.data.prices || {})
      priceScale.value = Number(res.data.scale) || 2
    }
  } catch {
    /* 拦截器已提示 */
  }
})

// 加价项展示价，单价已为最终价。
function addonDisplay(base: number | undefined) {
  return (Number(base) || 0).toFixed(priceScale.value)
}

// ============ 排版模板（选填，透传 template_id 给上游） ============
const selectedTemplate = ref<YouyouTemplate | null>(null)
const templateDialogVisible = ref(false)

function onTemplatePick(t: YouyouTemplate) {
  selectedTemplate.value = t
  Message.success(`已选择模板：${t.name}`)
}

function clearTemplate() {
  selectedTemplate.value = null
}

// 价格测算：镜像后端公式 (字数/1000)*paper + 任务书/开题/降AIGC，单价已为最终价。
const estimatedPrice = computed(() => {
  let total = (Number(form.word_count) / 1000) * (Number(prices.paper) || 0)
  if (form.generate_task_book) total += Number(prices.taskbook) || 0
  if (form.generate_proposal) total += Number(prices.proposal) || 0
  if (form.reduce_aigc) total += Number(prices.reduce_aigc) || 0
  return total > 0 ? total : 0
})

// ============ 专业方向自动补全 ============
const majorSearchText = ref('')
const majorOptions = ref(allMajors.map((m) => ({ ...m, value: m.label })))

function onMajorSearch(keyword: string) {
  const kw = keyword.trim().toLowerCase()
  const matched = kw ? allMajors.filter((m) => m.searchText.includes(kw)) : allMajors
  majorOptions.value = matched.map((m) => ({ ...m, value: m.label }))
}

function onMajorSelect(value: string | number | Record<string, any> | undefined) {
  const label = String(value)
  const item = allMajors.find((m) => m.label === label)
  if (item) {
    form.subject_type = item.category
    form.sub_category = item.value
    majorSearchText.value = item.label
  }
}

// ============ 生成题目 ============
const titleLoading = ref(false)
const titleSuggestions = ref<string[]>([])
const showTitleModal = ref(false)

async function genTitles() {
  const major = majorSearchText.value.trim()
  if (!major) {
    Message.warning('请先选择或输入专业方向')
    return
  }
  titleLoading.value = true
  try {
    const res: any = await generateYouyouPaperTitles({ major, count: 5 })
    titleSuggestions.value = res.data?.titles || []
    showTitleModal.value = true
  } catch {
    /* 拦截器已提示 */
  } finally {
    titleLoading.value = false
  }
}

function selectTitle(t: string) {
  form.title = t
  showTitleModal.value = false
  titleSuggestions.value = []
  Message.success('题目已选择')
}

// ============ 大纲（结构化树，与 vendor outlineChapters 一致） ============
interface OutlineSubsection { subsection_title: string, subsection_desc: string }
interface OutlineSection { section_title: string, section_desc: string, subsections: OutlineSubsection[] }
interface OutlineChapter { chapter_title: string, chapter_desc: string, sections: OutlineSection[] }

const outlineChapters = ref<OutlineChapter[]>([])
const outlineGenerated = ref(false)
const outlineLoading = ref(false)
const showOutlineLevelModal = ref(false)

// 去除标题中的原始编号（与 vendor stripNumbering 一致）。
function stripNumbering(title: string): string {
  if (!title) return ''
  return title
    .replace(/^第[一二三四五六七八九十\d]+章\s*/, '')
    .replace(/^第[一二三四五六七八九十\d]+节\s*/, '')
    .replace(/^第[一二三四五六七八九十\d]+小节\s*/, '')
    .replace(/^[一二三四五六七八九十]+[、．.]\s*/, '')
    .replace(/^（[一二三四五六七八九十]+）\s*/, '')
    .replace(/^\([一二三四五六七八九十]+\)\s*/, '')
    .replace(/^\d+[.、]\s*/, '')
    .replace(/^\d+\.\d+[.、]?\s*/, '')
    .replace(/^\d+\.\d+\.\d+[.、]?\s*/, '')
    .replace(/^[A-Z][.、\s]\s*/, '')
    .replace(/^[a-z][.、)\s]\s*/, '')
    .trim()
}

function mapChaptersFromOutline(chapters: YouyouOutlineChapter[]): OutlineChapter[] {
  return chapters.map((ch) => ({
    chapter_title: stripNumbering(ch.chapter_title || ch.title || ''),
    chapter_desc: ch.chapter_desc || ch.description || '',
    sections: (ch.sections || []).map((s) => ({
      section_title: stripNumbering(s.section_title || s.title || ''),
      section_desc: s.section_desc || s.description || '',
      subsections: (s.subsections || []).map((sub) => ({
        subsection_title: stripNumbering(sub.subsection_title || sub.title || ''),
        subsection_desc: sub.subsection_desc || sub.description || ''
      }))
    }))
  }))
}

function openOutlineLevelModal() {
  if (!form.title.trim()) {
    Message.error('请先输入论文标题')
    return
  }
  showOutlineLevelModal.value = true
}

async function generateOutline(level: number) {
  showOutlineLevelModal.value = false
  if (!form.title.trim()) {
    Message.error('请输入论文标题')
    return
  }
  outlineLoading.value = true
  try {
    const res: any = await generateYouyouPaperOutline({
      title: form.title.trim(),
      word_count: Number(form.word_count),
      subject_type: form.subject_type,
      sub_category: form.sub_category,
      major: majorSearchText.value.trim(),
      requirements: form.requirements,
      outline_level: level,
      title_format: 'chapter'
    })
    form.custom_outline = res.data?.outline || ''
    outlineChapters.value = mapChaptersFromOutline(res.data?.chapters || [])
    outlineGenerated.value = true
    Message.success('大纲生成成功')
  } catch {
    /* 拦截器已提示 */
  } finally {
    outlineLoading.value = false
  }
}

// ============ 大纲编号显示（chapter 风格，与 vendor 默认模板一致） ============
const chineseNums = ['一', '二', '三', '四', '五', '六', '七', '八', '九', '十']

function chapterNumber(index: number) {
  const num = index + 1
  return num <= 10 ? `第${chineseNums[num - 1]}章` : `第${num}章`
}
function sectionNumber(cIndex: number, sIndex: number) {
  return `${cIndex + 1}.${sIndex + 1}`
}
function subsectionNumber(cIndex: number, sIndex: number, subIndex: number) {
  return `${cIndex + 1}.${sIndex + 1}.${subIndex + 1}`
}

// ============ 大纲树编辑 ============
function addChapter() {
  outlineChapters.value.push({
    chapter_title: '新章节',
    chapter_desc: '',
    sections: [{ section_title: '新小节', section_desc: '', subsections: [] }]
  })
}
function removeChapter(index: number) {
  outlineChapters.value.splice(index, 1)
}
function addSection(cIndex: number) {
  outlineChapters.value[cIndex].sections.push({ section_title: '新小节', section_desc: '', subsections: [] })
}
function removeSection(cIndex: number, sIndex: number) {
  if (outlineChapters.value[cIndex].sections.length <= 1) {
    Message.warning('每个章节至少需要一个小节')
    return
  }
  outlineChapters.value[cIndex].sections.splice(sIndex, 1)
}
function addSubsection(cIndex: number, sIndex: number) {
  outlineChapters.value[cIndex].sections[sIndex].subsections.push({ subsection_title: '新三级标题', subsection_desc: '' })
}
function removeSubsection(cIndex: number, sIndex: number, subIndex: number) {
  outlineChapters.value[cIndex].sections[sIndex].subsections.splice(subIndex, 1)
}

// 将结构化大纲序列化为 custom_outline 文本（chapter 编号风格，与 vendor submitPaper 一致）。
function hasNumberPrefix(title: string) {
  if (!title) return false
  return /^(?:第[一二三四五六七八九十\d]+章|[一二三四五六七八九十]+[、\s]|\d+[.、\s]|（[一二三四五六七八九十]+）|\([一二三四五六七八九十]+\))/.test(title.trim())
}
function buildOutlineText(): string {
  let text = ''
  outlineChapters.value.forEach((chapter, cIndex) => {
    let chapterTitle = chapter.chapter_title || ''
    if (!hasNumberPrefix(chapterTitle)) chapterTitle = `${chapterNumber(cIndex)} ${chapterTitle}`
    text += `${chapterTitle}\n`
    chapter.sections.forEach((section, sIndex) => {
      let sectionTitle = section.section_title || ''
      if (!hasNumberPrefix(sectionTitle)) sectionTitle = `${sectionNumber(cIndex, sIndex)} ${sectionTitle}`
      text += `${sectionTitle}\n`
      section.subsections.forEach((sub, subIndex) => {
        let subTitle = sub.subsection_title || ''
        if (!hasNumberPrefix(subTitle)) subTitle = `${subsectionNumber(cIndex, sIndex, subIndex)} ${subTitle}`
        text += `${subTitle}\n`
      })
    })
    text += '\n'
  })
  return text.trim()
}

// ============ 解析开题报告 ============
const proposalParsing = ref(false)
const proposalFileName = ref('')
const proposalError = ref('')

async function onProposalFile(_list: FileItem[], item: FileItem) {
  const file = item.file
  if (!file) return
  if (!file.name.endsWith('.docx')) {
    proposalError.value = '请上传 .docx 格式的开题报告'
    return
  }
  if (file.size > 10 * 1024 * 1024) {
    proposalError.value = '文件大小不能超过10MB'
    return
  }
  proposalParsing.value = true
  proposalError.value = ''
  form.custom_references = ''
  try {
    const res: any = await parseYouyouProposal(file)
    const data = res.data || {}
    if (data.title) form.title = data.title
    if (data.word_count) form.word_count = data.word_count
    if (data.subject_type) {
      form.subject_type = data.subject_type
      if (data.sub_category) {
        form.sub_category = data.sub_category
        const label = findMajorLabel(data.subject_type, data.sub_category)
        if (label) majorSearchText.value = label
      }
    }
    if (Array.isArray(data.outline) && data.outline.length) {
      outlineChapters.value = mapChaptersFromOutline(data.outline)
      outlineGenerated.value = true
    }
    if (data.references) form.custom_references = data.references
    proposalFileName.value = file.name
    Message.success('开题报告解析成功')
  } catch (e: any) {
    proposalError.value = e?.message || '解析失败，请重试'
  } finally {
    proposalParsing.value = false
  }
}

function clearProposalFile() {
  proposalFileName.value = ''
  proposalError.value = ''
  form.custom_references = ''
}

// ============ 提交 + 轮询任务表 ============
interface PaperTask {
  task_id: string
  title: string
  status: string
  progress: number
  with_taskbook: number
  with_proposal: number
  error_msg?: string
}
const submitting = ref(false)
const tasks = ref<PaperTask[]>([])

const { start: startPoll } = usePollTask(async (taskId: string) => {
  const res = await getYouyouPaperStatus(taskId)
  return res.data as { status: string, [k: string]: any }
})

function setTaskField(taskId: string, patch: Partial<PaperTask>) {
  const idx = tasks.value.findIndex((t) => t.task_id === taskId)
  if (idx !== -1) tasks.value[idx] = { ...tasks.value[idx], ...patch }
}

async function submit() {
  if (!form.title.trim()) {
    Message.error('请输入论文标题')
    return
  }
  // 有编辑过的大纲则序列化为 custom_outline 文本（与 vendor submitPaper 一致）。
  if (outlineChapters.value.length) form.custom_outline = buildOutlineText()

  submitting.value = true
  try {
    const payload: YouyouPaperGenerateParams = {
      title: form.title,
      word_count: Number(form.word_count),
      subject_type: form.subject_type,
      sub_category: form.sub_category,
      major: majorSearchText.value.trim(),
      requirements: form.requirements,
      custom_outline: form.custom_outline,
      enable_chart: form.enable_chart,
      enable_table: form.enable_table,
      enable_appendix: form.enable_appendix,
      enable_citation: form.enable_citation,
      custom_references: form.custom_references || null,
      generate_task_book: form.generate_task_book,
      generate_proposal: form.generate_proposal,
      reduce_aigc: form.reduce_aigc,
      // 降AIGC 开启时才传检测平台（与源台一致），否则 null。
      aigc_platform: form.reduce_aigc ? form.aigc_platform : null
    }
    if (selectedTemplate.value) payload.template_id = String(selectedTemplate.value.id)
    const res: any = await generateYouyouPaper(payload)
    const taskId = res.data?.task_id
    if (!taskId) {
      Message.error('未获取到任务ID')
      return
    }
    Message.success('任务已提交')
    tasks.value.unshift({
      task_id: taskId,
      title: payload.title,
      status: 'pending',
      progress: 0,
      with_taskbook: payload.generate_task_book ? 1 : 0,
      with_proposal: payload.generate_proposal ? 1 : 0
    })
    startPoll(
      taskId,
      (data) => {
        setTaskField(taskId, { status: 'completed', progress: 100 })
        Message.success(`论文【${data.title || payload.title}】生成完成！`)
      },
      (data) => {
        setTaskField(taskId, { status: 'failed', progress: 100, error_msg: data?.message })
        Message.error(`论文【${payload.title}】生成失败`)
      },
      (data) => {
        setTaskField(taskId, {
          status: data?.status || 'processing',
          progress: Number(data?.progress) || 0
        })
      }
    )
  } catch {
    /* 拦截器已提示 */
  } finally {
    submitting.value = false
  }
}

function resetForm() {
  Object.assign(form, {
    title: '',
    subject_type: 'auto',
    sub_category: '',
    word_count: 3000,
    major: '',
    requirements: '',
    custom_outline: '',
    enable_chart: true,
    enable_table: true,
    enable_appendix: false,
    enable_citation: false,
    custom_references: '',
    generate_task_book: false,
    generate_proposal: false,
    reduce_aigc: false,
    aigc_platform: 'cnki'
  })
  majorSearchText.value = ''
  outlineChapters.value = []
  outlineGenerated.value = false
  clearProposalFile()
}

// UI-only：任务状态标签文案 / 颜色，复用现有 task.status，不影响业务逻辑。
function taskTagText(status: string) {
  return ({ pending: '排队中', queued: '排队中', processing: '生成中', completed: '已完成', failed: '失败' } as Record<string, string>)[status] || '生成中'
}
function taskTagColor(status: string) {
  return ({ pending: 'gray', queued: 'gray', processing: 'orange', completed: 'green', failed: 'red' } as Record<string, string>)[status] || 'orange'
}

// ============ 下载 ============
async function download(task: PaperTask, fileType: '' | 'taskbook' | 'proposal') {
  try {
    await downloadYouyouPaper(task.task_id, fileType)
  } catch (e: any) {
    Message.error(e?.message || '下载失败')
  }
}
</script>

<style scoped lang="scss">
.yy-module {
  display: flex;
  flex-direction: column;
  gap: 24px;
  width: 100%;
  max-width: 1100px;
  margin: 0 auto;
}

/* ---------- 模块标题 ---------- */
.yy-header {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.yy-title {
  margin: 0;
  font-size: 1.375rem;
  font-weight: 600;
  line-height: 1.4;
  color: var(--color-text-1);
}

.yy-subtitle {
  margin: 0;
  line-height: 1.6;
  color: var(--color-text-3);
}

/* ---------- 区块 ---------- */
.yy-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.yy-section-head {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-section-title {
  margin: 0;
  font-size: 1rem;
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-section-actions {
  display: flex;
  gap: 12px;
  align-items: center;
}

.yy-meta-hint {
  color: var(--color-text-3);
}

/* ---------- 表单字段 ---------- */
.w-full {
  width: 100%;
}

.title-input {
  flex: 1;
}

.yy-label-with-tip {
  display: inline-flex;
  gap: 4px;
  align-items: center;
}

.yy-tip-icon {
  color: var(--color-text-3);
  cursor: help;
  transition: color 0.15s ease-out;

  &:hover {
    color: rgb(var(--primary-6));
  }
}

/* ---------- 排版模板选择 ---------- */
.yy-tpl-pick {
  display: flex;
  gap: 12px;
  align-items: center;
  width: 100%;
}

.yy-tpl-tile {
  flex: 1;
  min-width: 0;
}

.yy-tile-head {
  display: flex;
  gap: 8px;
  align-items: center;
}

.yy-tile-icon {
  color: rgb(var(--primary-6));
}

.yy-tile-desc {
  line-height: 1.6;
  color: var(--color-text-3);
}

.yy-ellipsis {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.major-option {
  display: flex;
  gap: 8px;
  align-items: center;

  .major-label {
    font-weight: 600;
    color: var(--color-text-1);
  }

  .major-category {
    color: var(--color-text-3);
  }
}

/* ---------- 排版模板磁贴 ---------- */
.yy-tile {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  text-align: left;
  cursor: pointer;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.15s ease-out, background-color 0.15s ease-out;

  &:hover {
    border-color: rgb(var(--primary-4));
  }

  &:focus-visible {
    outline: 2px solid rgb(var(--primary-6));
    outline-offset: 2px;
  }

  &.is-active {
    background: rgb(var(--primary-1));
    border-color: rgb(var(--primary-6));
  }
}

.yy-tile-label {
  font-weight: 600;
  color: var(--color-text-1);
}

/* ---------- 开关组 ---------- */
.yy-toggle-group {
  display: flex;
  flex-direction: column;
  width: 100%;
}

.yy-toggle-row {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  min-height: 44px;
  padding: 6px 0;
}

.yy-platform-row {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  padding: 6px 0 2px;
}

.yy-platform-label {
  color: var(--color-text-3);
}

.yy-toggle-label {
  color: var(--color-text-2);
}

.yy-toggle-sub {
  color: var(--color-text-3);
}

.yy-addon-price {
  color: rgb(var(--danger-6));
}

/* ---------- 上传开题报告 ---------- */
.proposal-done {
  display: flex;
  gap: 10px;
  align-items: center;
  margin-top: 5px;

  .ok {
    color: rgb(var(--success-6));
  }
}

.proposal-error {
  margin-top: 5px;
  color: rgb(var(--danger-6));
}

/* ---------- 大纲面板 ---------- */
.yy-outline-panel {
  padding: 16px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 12px;
}

.outline-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 240px;
}

.spin-placeholder {
  width: 100px;
  height: 60px;
}

.tree-toolbar {
  margin-bottom: 15px;
}

.chapter-block {
  padding: 15px;
  margin-bottom: 12px;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;

  &:last-child {
    margin-bottom: 0;
  }
}

.row-actions {
  display: flex;
  gap: 6px;
  justify-content: flex-end;
}

.section-list {
  margin-top: 12px;
  margin-left: 28px;
}

.section-block {
  margin-bottom: 12px;
}

.subsection-list {
  margin-top: 8px;
  margin-left: 24px;
}

.subsection-row {
  margin-bottom: 6px;
}

/* ---------- 费用 + 提交 ---------- */
.yy-costbar {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  padding: 16px 20px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 12px;
}

.yy-cost {
  display: flex;
  gap: 10px;
  align-items: baseline;
}

.yy-cost-label {
  color: var(--color-text-3);
}

.yy-cost-amount {
  font-size: 1.5rem;
  font-weight: 600;
  line-height: 1.2;
  color: rgb(var(--danger-6));
}

.yy-submit {
  min-width: 140px;
}

/* ---------- 生成任务 ---------- */
.yy-tasks {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.yy-task {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-task-head {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-task-name {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 600;
  color: var(--color-text-1);
  white-space: nowrap;
}

.yy-task-foot {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-task-msg {
  color: var(--color-text-2);
}

.text-danger {
  color: rgb(var(--danger-6));
}

/* ---------- 弹窗 ---------- */
.modal-tip {
  margin-bottom: 15px;
  color: var(--color-text-3);
}

.title-card {
  display: flex;
  gap: 10px;
  padding: 12px 15px;
  margin-bottom: 10px;
  cursor: pointer;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.15s ease-out, background-color 0.15s ease-out;

  &:hover {
    background-color: rgb(var(--primary-1));
    border-color: rgb(var(--primary-6));
  }

  .title-index {
    font-weight: 600;
    color: rgb(var(--primary-6));
  }
}

.modal-footer {
  display: flex;
  gap: 10px;
  justify-content: flex-end;
  margin-top: 16px;
}

.level-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.level-card {
  display: flex;
  gap: 15px;
  align-items: center;
  width: 100%;
  padding: 15px;
  text-align: left;
  cursor: pointer;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.15s ease-out, background-color 0.15s ease-out;

  &:hover {
    background-color: rgb(var(--primary-1));
    border-color: rgb(var(--primary-6));
  }

  &:focus-visible {
    outline: 2px solid rgb(var(--primary-6));
    outline-offset: 2px;
  }
}

.level-badge {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  font-weight: 600;
  color: rgb(var(--primary-6));
  background: var(--color-fill-2);
  border-radius: 8px;
}

.level-text {
  min-width: 0;
}

.level-title {
  font-weight: 600;
  color: var(--color-text-1);
}

.level-desc {
  margin-top: 4px;
  color: var(--color-text-3);
}

.level-note {
  padding: 10px;
  margin-top: 15px;
  color: var(--color-text-3);
  text-align: center;
  background: var(--color-fill-1);
  border-radius: 8px;
}

/* ---------- 揭示动画 ---------- */
.yy-reveal-enter-active {
  transition: opacity 0.25s ease-out, transform 0.25s ease-out;
}

.yy-reveal-enter-from {
  opacity: 0;
  transform: translateY(8px);
}

/* ---------- 响应式 ---------- */
.yy-module.is-mobile {
  gap: 20px;

  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }
}

@media (width <= 768px) {
  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }
}

@media (prefers-reduced-motion: reduce) {
  .yy-tile,
  .title-card,
  .level-card,
  .yy-reveal-enter-active {
    transition: none;
  }

  .yy-reveal-enter-from {
    opacity: 1;
    transform: none;
  }
}
</style>
