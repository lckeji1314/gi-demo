<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">答辩PPT</h2>
      <p class="yy-subtitle">上传论文并选择模板，自动生成可编辑的演示大纲，一键生成答辩PPT。</p>
    </header>

    <div class="yy-layout">
      <!-- 左侧：操作区（3 步流程） -->
      <div class="yy-main">
        <section class="yy-section">
          <a-steps :current="stepIndex" size="small" class="yy-steps">
            <a-step title="上传文件" />
            <a-step title="编辑大纲" />
            <a-step title="生成完成" />
          </a-steps>
        </section>

        <!-- Step 1: 上传 + 选模板 -->
        <div v-show="step === 'upload'" class="yy-step">
          <section class="yy-section">
            <a-upload
              :auto-upload="false"
              :show-file-list="false"
              accept=".docx"
              :disabled="uploading"
              draggable
              class="yy-uploader"
              :class="{ 'has-file': !!file }"
              @change="onFile"
            >
              <template #upload-button>
                <div class="yy-dropzone">
                  <template v-if="!file">
                    <IconUpload :size="28" class="yy-dropzone-icon" />
                    <div class="yy-dropzone-title">将论文文件拖到此处，或点击上传</div>
                    <div class="yy-dropzone-tip">只支持 .docx 格式的 Word 文档（≤10MB）</div>
                  </template>
                  <template v-else>
                    <IconCheckCircle :size="28" class="yy-dropzone-icon is-success" />
                    <div class="yy-dropzone-title">{{ file.name }}</div>
                    <div class="yy-dropzone-tip">点击可更换文件</div>
                  </template>
                </div>
              </template>
            </a-upload>
          </section>

          <section class="yy-section">
            <div class="yy-section-head">
              <h3 class="yy-section-title">PPT 标题</h3>
            </div>
            <a-input v-model="uploadForm.title" placeholder="默认使用文件名" allow-clear />
          </section>

          <section class="yy-section">
            <div class="yy-section-head">
              <h3 class="yy-section-title">选择模板</h3>
            </div>
            <a-button long class="yy-tpl-select" @click="showTemplateModal = true">
              <span class="yy-tpl-select-left">
                <IconImage />
                {{ selectedTemplateLabel }}
              </span>
              <span class="yy-tpl-select-right">共 {{ templates.length }} 个模板</span>
            </a-button>
          </section>

          <section class="yy-section">
            <div class="yy-costbar">
              <div class="yy-cost">
                <span class="yy-cost-label">预估费用</span>
                <span class="yy-cost-amount">¥{{ pptPrice.toFixed(priceScale) }}</span>
              </div>
              <a-button
                type="primary"
                size="large"
                class="yy-submit"
                :loading="uploading"
                :disabled="!file || !uploadForm.templateId"
                @click="submitUpload"
              >
                {{ uploading ? (outlineMessage || '正在生成大纲...') : '上传并生成大纲' }}
              </a-button>
            </div>
          </section>
        </div>

        <!-- Step 2: 大纲预览/编辑（结构化树） -->
        <div v-show="step === 'outline'" class="yy-step">
          <section class="yy-section">
            <div class="yy-section-head">
              <h3 class="yy-section-title">
                <IconOrderedList />
                PPT 大纲
              </h3>
              <a-button v-if="!editingOutline" type="text" size="small" @click="editingOutline = true">
                <template #icon><IconEdit /></template>编辑大纲
              </a-button>
              <a-button v-else type="primary" size="small" @click="editingOutline = false">完成编辑</a-button>
            </div>

            <div class="yy-outline">
              <div
                v-for="(item, index) in outline"
                :key="item.id || index"
                class="yy-outline-row"
                :style="{ paddingLeft: `${item.level > 1 ? (item.level - 1) * 24 : 0}px` }"
              >
                <div class="yy-outline-number" :class="`is-level-${numberLevel(item.level)}`">
{{ item.number }}
</div>

                <div class="yy-outline-dot-wrap">
                  <div class="yy-outline-dot" :class="`is-level-${numberLevel(item.level)}`"></div>
                </div>

                <div class="yy-outline-text">
                  <a-input
                    v-if="editingOutline"
                    v-model="item.title"
                    size="small"
                    :class="`is-level-${numberLevel(item.level)}`"
                  />
                  <div v-else class="yy-outline-label" :class="`is-level-${numberLevel(item.level)}`">
{{ item.title }}
</div>
                </div>

                <a-button
                  v-if="editingOutline && item.level > 0"
                  type="text"
                  size="mini"
                  class="yy-outline-del"
                  @click="deleteOutlineItem(index)"
                >
                  <template #icon><IconClose /></template>
                </a-button>
              </div>
              <a-empty v-if="!outline.length" description="暂无大纲" />
            </div>
          </section>

          <section class="yy-section">
            <div class="yy-step-actions">
              <a-button @click="resetFlow">重新开始</a-button>
              <a-button type="primary" :loading="generating" @click="submitGenerate">
                {{ generating ? '生成中...' : '生成PPT' }}
              </a-button>
            </div>
          </section>
        </div>

        <!-- Step 3a: 生成中 -->
        <div v-show="step === 'generating'" class="yy-step">
          <section class="yy-section yy-state">
            <a-progress type="circle" :percent="progress / 100" />
            <h3 class="yy-state-title">正在生成PPT...</h3>
            <p class="yy-state-desc">{{ currentTask?.message || '请稍候，这可能需要 1-2 分钟' }}</p>
          </section>
        </div>

        <!-- Step 3b: 完成 -->
        <div v-show="step === 'completed'" class="yy-step">
          <Transition name="yy-reveal">
            <section v-show="step === 'completed'" class="yy-section yy-state">
              <div class="yy-state-icon">
                <IconCheck :size="32" />
              </div>
              <h3 class="yy-state-title">PPT 生成完成</h3>
              <p class="yy-state-desc">您的答辩PPT已经准备好了</p>
              <a-space>
                <a-button @click="resetFlow">生成新PPT</a-button>
                <a-button
                  type="primary"
                  :loading="downloading"
                  @click="download(currentTask!.taskId)"
                >
                  <template #icon><IconDownload /></template>下载 PPT
                </a-button>
              </a-space>
            </section>
          </Transition>
        </div>
      </div>

      <!-- 右侧：历史 -->
      <div class="yy-aside">
        <section class="yy-section">
          <div class="yy-section-head">
            <h3 class="yy-section-title">
              <IconHistory />
              生成记录
            </h3>
            <a-space>
              <span class="yy-expire-tip">下载链接24小时后过期</span>
              <a-button size="small" @click="fetchHistory">
                <template #icon><IconRefresh /></template>刷新
              </a-button>
            </a-space>
          </div>

          <a-empty v-if="!historyLoading && history.length === 0" description="暂无生成记录，上传论文并生成PPT后将显示在这里" />

          <a-spin v-else :loading="historyLoading" style="width: 100%">
            <div class="yy-tasks">
              <div v-for="record in history" :key="record.id" class="yy-task">
                <div class="yy-task-head">
                  <div class="yy-task-info">
                    <div class="yy-task-name">{{ record.title }}</div>
                    <div class="yy-task-time">{{ formatTime(record.create_time) }}</div>
                  </div>
                  <div class="yy-task-ops">
                    <a-tag :color="statusColor(record.status)" size="small">{{ statusText(record.status) }}</a-tag>
                    <template v-if="record.status === 'completed'">
                      <a-button
                        v-if="!record.download_expired"
                        type="primary"
                        size="mini"
                        @click="download(record.task_id)"
                      >
下载
</a-button>
                      <a-tag v-else color="gray" size="small">已过期</a-tag>
                    </template>
                  </div>
                </div>
                <span class="yy-task-price">¥{{ record.final_price }}</span>
              </div>

              <div class="yy-pager">
                <a-pagination
                  :total="historyTotal"
                  :current="historyPage"
                  :page-size="historyPageSize"
                  size="small"
                  simple
                  @change="onHistoryPage"
                />
              </div>
            </div>
          </a-spin>
        </section>
      </div>
    </div>

    <!-- 模板选择弹窗 -->
    <a-modal
      v-model:visible="showTemplateModal"
      title="选择PPT模板"
      :width="800"
      :mask-closable="false"
      :footer="false"
    >
      <a-spin :loading="templatesLoading" style="width: 100%">
        <a-empty v-if="!templatesLoading && templates.length === 0" description="暂无可用模板" />
        <div v-else class="yy-tpl-grid">
          <button
            v-for="tpl in sortedTemplates"
            :key="tplId(tpl)"
            type="button"
            class="yy-tpl-tile"
            :class="{ 'is-active': uploadForm.templateId === tplId(tpl) }"
            :aria-pressed="uploadForm.templateId === tplId(tpl)"
            @click="uploadForm.templateId = tplId(tpl)"
          >
            <div class="yy-tpl-thumb">
              <img v-if="tpl.preview" :src="tpl.preview" alt="">
              <IconImage v-else class="yy-tpl-thumb-placeholder" />
            </div>
            <div class="yy-tpl-tile-name">{{ tplLabel(tpl) }}</div>
          </button>
        </div>
      </a-spin>
      <template #footer>
        <div class="yy-tpl-modal-footer">
          <span>已选择：<b class="yy-hl">{{ selectedTemplateLabel }}</b></span>
          <a-space>
            <a-button @click="showTemplateModal = false">取消</a-button>
            <a-button type="primary" :disabled="!uploadForm.templateId" @click="showTemplateModal = false">确认选择</a-button>
          </a-space>
        </div>
      </template>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import type { FileItem } from '@arco-design/web-vue'
import type { YouyouPptHistoryRow, YouyouPptTemplate } from '@/apis/paper-service/youyou-ppt'
import { Message } from '@arco-design/web-vue'
import {
  IconCheck,
  IconCheckCircle,
  IconClose,
  IconDownload,
  IconEdit,
  IconHistory,
  IconImage,
  IconOrderedList,
  IconRefresh,
  IconUpload
} from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import {
  downloadYouyouPpt,
  generateYouyouPpt,
  getYouyouPptHistory,
  getYouyouPptStatus,
  getYouyouPptTemplates,
  updateYouyouPptOutline,
  uploadYouyouPpt
} from '@/apis/paper-service/youyou-ppt'
import { useDevice } from '@/hooks'
import { formatYouyouTime as formatTime } from './common/format'
import { usePollTask } from './common/usePollTask'

defineOptions({ name: 'PptModule' })

const { isMobile } = useDevice()

// 运行时价格配置（prices.ppt 已是最终单价）
const runtime = reactive<{ prices: Record<string, number> }>({
  prices: {}
})

const priceScale = ref(2)

const pptPrice = computed(() => {
  const unit = Number(runtime.prices?.ppt) || 0
  return unit > 0 ? unit : 0
})

// 步骤：upload → outline →（generating）→ completed。generating 归在「编辑大纲」步进下。
type Step = 'upload' | 'outline' | 'generating' | 'completed'
const step = ref<Step>('upload')
const stepIndex = computed(() => {
  switch (step.value) {
    case 'upload': return 0
    case 'outline':
    case 'generating': return 1
    case 'completed': return 2
    default: return 0
  }
})

// ============ 模板 ============
const templates = ref<YouyouPptTemplate[]>([])
const templatesLoading = ref(false)
const showTemplateModal = ref(false)

// 上传表单（templateId 在模板选择与标签计算中先行引用，故提前声明）。
const uploadForm = reactive<{ title: string, templateId: string }>({ title: '', templateId: '' })
const file = ref<File | null>(null)
const uploading = ref(false)
const outlineMessage = ref('')

function tplId(tpl: YouyouPptTemplate): string {
  return String(tpl.template_id ?? tpl.id ?? tpl.name ?? '')
}
function tplLabel(tpl: YouyouPptTemplate): string {
  const id = tplId(tpl)
  return `模板 ${id.replace('template_', '')}`
}
const sortedTemplates = computed(() => {
  return [...templates.value].sort((a, b) => {
    const na = Number.parseInt(tplId(a).replace('template_', ''), 10) || 0
    const nb = Number.parseInt(tplId(b).replace('template_', ''), 10) || 0
    return na - nb
  })
})
const selectedTemplateLabel = computed(() => {
  if (!uploadForm.templateId) return '点击选择模板'
  return `模板 ${uploadForm.templateId.replace('template_', '')}`
})

async function fetchTemplates() {
  templatesLoading.value = true
  try {
    const res = await getYouyouPptTemplates()
    templates.value = res.data?.templates || []
    if (templates.value.length && !uploadForm.templateId) {
      uploadForm.templateId = tplId(sortedTemplates.value[0])
    }
  } catch {
    /* 拦截器已提示 */
  } finally {
    templatesLoading.value = false
  }
}

onMounted(async () => {
  try {
    const res = await getYouyouRuntimeConfig()
    if (res.data) {
      Object.assign(runtime, res.data)
      priceScale.value = Number(res.data.scale) || 2
    }
  } catch {
    /* 拦截器已提示 */
  }
  fetchTemplates()
  fetchHistory()
})

// ============ Step 1：上传 ============
function onFile(_list: FileItem[], item: FileItem) {
  const f = item.file
  if (!f) return
  if (!f.name.toLowerCase().endsWith('.docx')) {
    Message.error('只支持 .docx 文档')
    return
  }
  if (f.size > 10 * 1024 * 1024) {
    Message.error('文件最大支持 10MB')
    return
  }
  file.value = f
  uploadForm.title = f.name.replace(/\.docx$/i, '')
}

const taskId = ref('')

async function submitUpload() {
  if (!file.value) {
    Message.warning('请先选择 .docx 文件')
    return
  }
  if (!uploadForm.templateId) {
    Message.warning('请选择模板')
    return
  }
  uploading.value = true
  outlineMessage.value = '正在生成大纲...'
  try {
    const title = uploadForm.title.trim() || file.value.name
    const res = await uploadYouyouPpt(file.value, title, uploadForm.templateId)
    const id = res.data?.task_id
    if (!id) {
      Message.error('未获取到任务ID')
      uploading.value = false
      return
    }
    taskId.value = id
    uploadForm.title = title
    // 镜像 vendor：大纲生成期间停留在上传步骤，按钮 loading；outline_ready 后才进入大纲步骤。
    fetchOutlineLoop()
    fetchHistory()
  } catch {
    uploading.value = false
  }
}

// ============ Step 2：大纲（轮询取回 outline_ready，结构化可编辑） ============
interface OutlineItem {
  id?: string | number
  number?: string
  title: string
  level: number
  [k: string]: any
}
const outline = ref<OutlineItem[]>([])
const editingOutline = ref(false)
const generating = ref(false)

// 大纲阶段需识别 outline_ready 这一非 completed/failed 终态，usePollTask 仅认 completed/failed，
// 故此处用轻量自有轮询（outline_ready / completed 取大纲，failed 提示并退回上传步骤）。
let outlineTimer: ReturnType<typeof setTimeout> | null = null
function fetchOutlineLoop(attempt = 0) {
  const tick = async () => {
    try {
      const res = await getYouyouPptStatus(taskId.value)
      const data = res.data as any
      const s = String(data?.status || '')
      outlineMessage.value = String(data?.message || '正在生成大纲...')
      if (s === 'outline_ready' || s === 'completed') {
        uploading.value = false
        applyOutline(data.outline)
        step.value = 'outline'
        return
      }
      if (s === 'failed') {
        uploading.value = false
        Message.error(data?.message || '大纲生成失败，请重试')
        return
      }
    } catch {
      /* 抖动忽略 */
    }
    if (attempt >= 200) {
      uploading.value = false
      Message.error('大纲生成超时，请重试')
      return
    }
    outlineTimer = setTimeout(() => fetchOutlineLoop(attempt + 1), 3000)
  }
  tick()
}

// 规范化上游大纲为结构化条目（number/title/level）。兼容字符串数组与对象数组。
function applyOutline(raw: any) {
  if (!Array.isArray(raw)) {
    outline.value = []
    return
  }
  outline.value = raw.map((o: any, i: number) => {
    if (typeof o === 'string') {
      return { id: i, number: String(i + 1), title: o, level: 1 }
    }
    return {
      id: o?.id ?? i,
      number: o?.number ?? String(i + 1),
      title: o?.title ?? '',
      level: Number(o?.level ?? 1)
    }
  })
}

// UI-only：将层级归一为 0/1/2 用于样式类名（≥2 统一按 2 处理），不影响业务数据。
function numberLevel(level: number) {
  if (level <= 0) return 0
  if (level === 1) return 1
  return 2
}

function deleteOutlineItem(index: number) {
  if (outline.value[index]?.level === 0) return
  outline.value.splice(index, 1)
}

// ============ Step 3：生成 + 轮询 + 下载 ============
interface CurrentTask { taskId: string, title: string, status: string, message?: string }
const history = ref<YouyouPptHistoryRow[]>([])
const historyTotal = ref(0)
const historyPage = ref(1)
const historyPageSize = 10
const historyLoading = ref(false)

let historyRequest = 0

const currentTask = ref<CurrentTask | null>(null)
const progress = ref(50)

const { start: startPoll } = usePollTask(async (id) => (await getYouyouPptStatus(id)).data)

function pollPresentation(id: string) {
  const finish = (status: 'completed' | 'failed', message?: string) => {
    const row = history.value.find((item) => item.task_id === id)
    if (row) row.status = status
    if (currentTask.value?.taskId === id) {
      currentTask.value.status = status
      if (status === 'completed') {
        step.value = 'completed'
        Message.success('PPT 生成完成')
      } else {
        Message.error(message || 'PPT 生成失败')
        step.value = 'outline'
      }
    }
    fetchHistory()
  }
  startPoll(
    id,
    () => finish('completed'),
    (data) => finish('failed', data.message),
    (data) => {
      if (currentTask.value?.taskId !== id) return
      progress.value = Number(data.progress) || progress.value
      currentTask.value.message = data.message
    }
  )
}

async function submitGenerate() {
  generating.value = true
  try {
    // 先保存（可能已编辑过的）结构化大纲，再生成。
    await updateYouyouPptOutline(taskId.value, outline.value)

    const res = await generateYouyouPpt(taskId.value, uploadForm.title)
    if (!res.data?.task_id) {
      Message.error('提交失败')
      generating.value = false
      return
    }
    currentTask.value = { taskId: taskId.value, title: uploadForm.title, status: 'generating_ppt', message: '正在生成PPT...' }
    progress.value = 50
    step.value = 'generating'
    Message.success('已提交，正在生成PPT')
    fetchHistory()
    pollPresentation(taskId.value)
  } catch {
    /* 拦截器已提示 */
  } finally {
    generating.value = false
  }
}

const downloading = ref(false)
async function download(id: string) {
  downloading.value = true
  try {
    await downloadYouyouPpt(id)
  } catch (e: any) {
    Message.error(e?.message || '下载失败')
  } finally {
    downloading.value = false
  }
}

function resetFlow() {
  if (outlineTimer) {
    clearTimeout(outlineTimer)
    outlineTimer = null
  }
  step.value = 'upload'
  file.value = null
  uploadForm.title = ''
  taskId.value = ''
  outline.value = []
  editingOutline.value = false
  currentTask.value = null
  outlineMessage.value = ''
}

// ============ 历史 ============
async function fetchHistory() {
  const request = ++historyRequest
  historyLoading.value = true
  try {
    const res = await getYouyouPptHistory({ page: historyPage.value, pageSize: historyPageSize })
    if (request !== historyRequest) return
    history.value = res.data?.records || []
    historyTotal.value = res.data?.total || 0
    for (const row of history.value) {
      if (!['completed', 'failed'].includes(row.status)) pollPresentation(row.task_id)
    }
  } catch {
    /* 拦截器已提示 */
  } finally {
    if (request === historyRequest) historyLoading.value = false
  }
}
function onHistoryPage(page: number) {
  historyPage.value = page
  fetchHistory()
}

// ============ 状态展示 ============
function statusText(s: string) {
  return ({
    pending: '排队中',
    processing: '处理中',
    generating_outline: '生成大纲中',
    uploaded: '生成大纲中',
    outline_ready: '大纲就绪',
    generating_ppt: '生成PPT中',
    completed: '已完成',
    failed: '失败'
  } as Record<string, string>)[s] || s
}
function statusColor(s: string) {
  return ({
    pending: 'gray',
    processing: 'arcoblue',
    generating_outline: 'orange',
    uploaded: 'orange',
    outline_ready: 'cyan',
    generating_ppt: 'orange',
    completed: 'green',
    failed: 'red'
  } as Record<string, string>)[s] || 'gray'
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

/* ---------- 两栏布局 ---------- */
.yy-layout {
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr);
  gap: 24px;
  align-items: start;
}

.yy-main,
.yy-aside {
  display: flex;
  flex-direction: column;
  gap: 24px;
  min-width: 0;
}

.yy-step {
  display: flex;
  flex-direction: column;
  gap: 24px;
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
  display: flex;
  gap: 8px;
  align-items: center;
  margin: 0;
  font-size: 1rem;
  font-weight: 600;
  color: var(--color-text-1);
}

/* ---------- 步骤条 ---------- */
.yy-steps {
  width: 100%;
}

/* ---------- 上传拖拽区 ---------- */
.yy-uploader {
  width: 100%;

  :deep(.arco-upload) {
    width: 100%;
  }

  :deep(.arco-upload-button) {
    width: 100%;
  }
}

.yy-dropzone {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
  width: 100%;
  padding: 32px 16px;
  text-align: center;
  background: var(--color-fill-1);
  border: 1px dashed var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.15s ease-out, background-color 0.15s ease-out;

  &:hover {
    background: var(--color-fill-2);
    border-color: rgb(var(--primary-5));
  }
}

.yy-uploader.has-file .yy-dropzone {
  background: rgb(var(--primary-1));
  border-color: rgb(var(--primary-6));
}

.yy-dropzone-icon {
  color: rgb(var(--primary-6));

  &.is-success {
    color: rgb(var(--success-6));
  }
}

.yy-dropzone-title {
  font-weight: 600;
  color: var(--color-text-1);
  word-break: break-all;
}

.yy-dropzone-tip {
  line-height: 1.6;
  color: var(--color-text-3);
}

/* ---------- 模板选择按钮 ---------- */
.yy-tpl-select {
  display: flex;
  align-items: center;
  justify-content: space-between;
  text-align: left;
}

.yy-tpl-select-left {
  display: flex;
  gap: 8px;
  align-items: center;
}

.yy-tpl-select-right {
  color: var(--color-text-3);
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

/* ---------- 大纲编辑 ---------- */
.yy-outline {
  max-height: 500px;
  padding: 20px;
  overflow-y: auto;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-outline-row {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  margin-bottom: 12px;

  &:last-child {
    margin-bottom: 0;
  }
}

.yy-outline-number {
  flex-shrink: 0;
  width: 60px;
  color: var(--color-text-3);
  text-align: right;

  &.is-level-0 {
    font-weight: 600;
    color: rgb(var(--primary-6));
  }

  &.is-level-1 {
    font-weight: 600;
    color: var(--color-text-2);
  }
}

.yy-outline-dot-wrap {
  flex-shrink: 0;
  padding-top: 6px;
}

.yy-outline-dot {
  width: 8px;
  height: 8px;
  background: transparent;
  border: 2px solid var(--color-border-3);
  border-radius: 50%;

  &.is-level-0 {
    background: rgb(var(--primary-6));
    border: none;
  }

  &.is-level-1 {
    background: var(--color-text-2);
    border: none;
  }
}

.yy-outline-text {
  flex: 1;
  min-width: 0;
}

.yy-outline-label {
  color: var(--color-text-2);

  &.is-level-0 {
    font-size: 1rem;
    font-weight: 600;
    color: var(--color-text-1);
  }

  &.is-level-1 {
    font-weight: 600;
  }
}

.yy-outline-text :deep(.arco-input-wrapper.is-level-0) input {
  font-size: 1rem;
  font-weight: 600;
}

.yy-outline-text :deep(.arco-input-wrapper.is-level-1) input {
  font-weight: 600;
}

.yy-outline-del {
  flex-shrink: 0;
  color: rgb(var(--danger-6));
}

/* ---------- 步骤操作栏 ---------- */
.yy-step-actions {
  display: flex;
  gap: 12px;

  > * {
    flex: 1;
  }
}

/* ---------- 居中状态（生成中/完成） ---------- */
.yy-state {
  align-items: center;
  padding: 48px 20px;
  text-align: center;
}

.yy-state-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 72px;
  height: 72px;
  margin-bottom: 8px;
  color: rgb(var(--success-6));
  background: rgb(var(--success-1));
  border-radius: 12px;
}

.yy-state-title {
  margin: 0;
  font-size: 1rem;
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-state-desc {
  margin: 0 0 12px;
  color: var(--color-text-3);
}

/* ---------- 历史任务 ---------- */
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
  align-items: flex-start;
  justify-content: space-between;
}

.yy-task-info {
  flex: 1;
  min-width: 0;
}

.yy-task-name {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 600;
  color: var(--color-text-1);
  white-space: nowrap;
}

.yy-task-time {
  margin-top: 4px;
  color: var(--color-text-3);
}

.yy-task-ops {
  display: flex;
  flex-shrink: 0;
  gap: 8px;
  align-items: center;
}

.yy-task-price {
  font-weight: 600;
  color: rgb(var(--danger-6));
}

.yy-expire-tip {
  color: var(--color-text-3);
}

.yy-pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}

/* ---------- 模板弹窗 ---------- */
.yy-tpl-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 16px;
  max-height: 500px;
  overflow-y: auto;
}

.yy-tpl-tile {
  padding: 0;
  overflow: hidden;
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

.yy-tpl-thumb {
  display: flex;
  align-items: center;
  justify-content: center;
  aspect-ratio: 16 / 9;
  background: var(--color-fill-2);
}

.yy-tpl-thumb img {
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
}

.yy-tpl-thumb-placeholder {
  font-size: 40px;
  color: var(--color-text-4);
}

.yy-tpl-tile-name {
  padding: 8px 12px;
  font-weight: 500;
  color: var(--color-text-2);
  text-align: center;
}

.yy-tpl-tile.is-active .yy-tpl-tile-name {
  color: rgb(var(--primary-6));
}

.yy-tpl-modal-footer {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-hl {
  color: rgb(var(--primary-6));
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
@media (width <= 768px) {
  .yy-layout {
    grid-template-columns: minmax(0, 1fr);
  }

  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }

  .yy-step-actions {
    flex-direction: column;
  }

  .yy-tpl-grid {
    grid-template-columns: repeat(2, 1fr);
  }
}

.yy-module.is-mobile {
  gap: 20px;

  .yy-layout {
    grid-template-columns: minmax(0, 1fr);
  }

  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }

  .yy-step-actions {
    flex-direction: column;
  }

  .yy-tpl-grid {
    grid-template-columns: repeat(2, 1fr);
  }
}

@media (prefers-reduced-motion: reduce) {
  .yy-dropzone,
  .yy-tpl-tile,
  .yy-reveal-enter-active {
    transition: none;
  }

  .yy-reveal-enter-from {
    opacity: 1;
    transform: none;
  }
}
</style>
