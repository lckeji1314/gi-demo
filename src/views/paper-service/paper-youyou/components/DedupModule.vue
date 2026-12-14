<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">智能降重</h2>
      <p class="yy-subtitle">智能改写与润色，有效降低论文重复率与 AIGC 痕迹，支持文本与全文文档处理。</p>
    </header>

    <!-- 模式选择 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">选择模式</h3>
      </div>
      <div class="yy-tiles">
        <button
          v-for="m in rewriteModes"
          :key="m.id"
          type="button"
          class="yy-tile"
          :class="{ 'is-active': form.mode === m.id }"
          :aria-pressed="form.mode === m.id"
          @click="form.mode = m.id"
        >
          <span class="yy-tile-head">
            <span class="yy-tile-label">{{ m.label }}</span>
          </span>
          <span class="yy-tile-desc">{{ m.description }}</span>
        </button>
      </div>
    </section>

    <!-- 语言 + 平台选择（降AIGC / 双降） -->
    <section v-if="form.mode === 'aigc' || form.mode === 'both'" class="yy-section yy-field-section">
      <div class="yy-field-row">
        <span class="yy-field-label">语言</span>
        <a-radio-group v-model="form.language" type="button" @change="onLanguageChange">
          <a-radio value="zh">中文</a-radio>
          <a-radio value="en">英文</a-radio>
        </a-radio-group>
      </div>
      <div class="yy-field-row">
        <span class="yy-field-label">检测平台</span>
        <a-radio-group v-if="form.language === 'zh'" v-model="form.platform" type="button">
          <a-radio value="cnki">知网</a-radio>
          <a-radio value="vip">维普</a-radio>
          <a-radio value="other">格子达学校版</a-radio>
          <a-radio value="paperyy">其他平台</a-radio>
        </a-radio-group>
        <a-radio-group v-else v-model="form.platform" type="button">
          <a-radio value="gptzero">GPTZero/Turnitin</a-radio>
        </a-radio-group>
      </div>
    </section>

    <!-- 润色模式：修改要求 -->
    <section v-if="form.mode === 'polish'" class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">修改要求</h3>
      </div>
      <div class="yy-quick">
        <a-button
          v-for="btn in polishQuickButtons"
          :key="btn"
          size="small"
          :type="polishRequirements === btn ? 'primary' : 'secondary'"
          @click="polishRequirements = btn"
        >
          {{ btn }}
        </a-button>
      </div>
      <a-textarea
        v-model="polishRequirements"
        :auto-size="{ minRows: 3, maxRows: 5 }"
        placeholder="输入您的具体修改要求，如：改得更学术、简化语言、增强逻辑性、修正语法错误等"
      />
    </section>

    <!-- 输入区域：文本 / 文档 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">{{ getModeLabel(form.mode) }}</h3>
        <a-radio-group v-model="inputMode" type="button" size="small">
          <a-radio value="text">文本</a-radio>
          <a-radio value="document">文档</a-radio>
        </a-radio-group>
      </div>

      <!-- 文本输入 -->
      <div v-if="inputMode === 'text'" class="yy-input-text">
        <a-textarea
          v-model="form.text"
          :auto-size="{ minRows: 10, maxRows: 18 }"
          placeholder="输入或粘贴文档（100-3000 个字符）"
          show-word-limit
          :max-length="3000"
        />
        <div class="yy-input-meta">
          <span v-if="textLen >= 100" class="yy-meta-hint">已输入 {{ textLen }} 字</span>
          <span v-else class="yy-meta-hint">至少需要 100 字</span>
          <a-button size="small" :disabled="!form.text" @click="form.text = ''">清空</a-button>
        </div>
      </div>

      <!-- 文档上传 -->
      <div v-else class="yy-input-doc">
        <a-upload
          v-if="!docFile"
          :auto-upload="false"
          :show-file-list="false"
          accept=".docx"
          :disabled="docParsing"
          draggable
          @change="onDocFile"
        >
          <template #upload-button>
            <div class="yy-dropzone" :class="{ 'is-busy': docParsing }">
              <IconUpload :size="28" class="yy-dropzone-icon" />
              <div class="yy-dropzone-title">{{ docTitle }}</div>
              <div class="yy-dropzone-tip">点击或拖拽上传 · 仅支持 DOCX 格式（DOC 请先在 Word 中转换为 DOCX）</div>
              <a-button type="primary" :loading="docParsing">选择文件</a-button>
            </div>
          </template>
        </a-upload>

        <div v-else class="yy-file-card">
          <div class="yy-file-head">
            <div class="yy-file-info">
              <div class="yy-file-icon"><IconFile :size="20" /></div>
              <div class="yy-file-meta">
                <div class="yy-file-name">{{ docFile.name }}</div>
                <div class="yy-file-size">{{ (docFile.size / 1024).toFixed(1) }} KB</div>
              </div>
            </div>
            <a-button type="text" status="normal" @click="clearDocFile">
              <template #icon><IconClose /></template>
            </a-button>
          </div>
          <div v-if="docWordCount" class="yy-file-stats">
            <div class="yy-file-stat">
              <div class="yy-file-stat-label">字数</div>
              <div class="yy-file-stat-value">{{ docWordCount.toLocaleString() }}</div>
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
          <span class="yy-cost-amount">¥{{ price.toFixed(priceScale) }}</span>
        </div>
        <a-button
          v-if="inputMode === 'text'"
          type="primary"
          size="large"
          class="yy-submit"
          :loading="textSubmitting"
          :disabled="textLen < 100 || textLen > 3000"
          @click="submitText"
        >
          一键生成
        </a-button>
        <a-button
          v-else
          type="primary"
          size="large"
          class="yy-submit"
          :loading="docSubmitting"
          :disabled="!docFile"
          @click="submitDoc"
        >
          开始处理
        </a-button>
      </div>
    </section>

    <!-- 文本结果 -->
    <Transition name="yy-reveal">
      <section v-if="inputMode === 'text' && rewriteResult" class="yy-section">
        <div class="yy-section-head">
          <h3 class="yy-section-title">处理结果</h3>
          <a-button size="small" @click="copyResult">
            <template #icon><IconCopy /></template>复制
          </a-button>
        </div>
        <div class="yy-result">{{ rewriteResult }}</div>
      </section>
    </Transition>

    <!-- 文档任务 -->
    <Transition name="yy-reveal">
      <section v-if="tasks.length > 0" class="yy-section">
        <div class="yy-section-head">
          <h3 class="yy-section-title">处理任务</h3>
        </div>
        <div class="yy-tasks">
          <div v-for="task in tasks" :key="`${task.mode}:${task.taskId}`" class="yy-task">
            <div class="yy-task-head">
              <span class="yy-task-name">{{ task.title }}</span>
              <a-tag :color="statusColor(taskStatusKey(task))" size="small">{{ statusText(taskStatusKey(task)) }}</a-tag>
            </div>
            <div class="yy-task-mode">
              模式：{{ getModeLabel(task.mode) }}
              <span v-if="task.platform"> · 平台：{{ getPlatformLabel(task.platform) }}</span>
            </div>
            <a-progress
              :percent="task.progress / 100"
              :status="task.status === 'completed' ? 'success' : (task.status === 'failed' ? 'danger' : 'normal')"
            />
            <div class="yy-task-foot">
              <span class="yy-task-msg">{{ task.message }}</span>
              <a-button
                v-if="task.status === 'completed'"
                type="primary"
                size="small"
                @click="downloadTask(task)"
              >
                <template #icon><IconDownload /></template>下载
              </a-button>
            </div>
          </div>
        </div>
      </section>
    </Transition>

    <!-- 历史记录 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">历史记录</h3>
      </div>
      <a-table
        class="gi_table"
        row-key="id"
        :data="history"
        :loading="historyLoading"
        :pagination="false"
        :bordered="{ cell: true }"
        :scroll="{ x: '100%' }"
      >
        <template #empty>
          <a-empty description="暂无历史记录，提交首个改写任务后将显示在这里" />
        </template>
        <template #columns>
          <a-table-column title="内容" data-index="title" ellipsis tooltip :width="200" />
          <a-table-column title="类型" :width="110" align="center">
            <template #cell="{ record }">
              <a-tag :color="historyTypeColor(record.service_type)">{{ historyTypeText(record.service_type) }}</a-tag>
            </template>
          </a-table-column>
          <a-table-column title="费用" :width="100" align="center">
            <template #cell="{ record }">
              <span class="yy-price">¥{{ record.final_price }}</span>
            </template>
          </a-table-column>
          <a-table-column title="状态" :width="100" align="center">
            <template #cell="{ record }">
              <a-tag :color="statusColor(record.status)">{{ statusText(record.status) }}</a-tag>
            </template>
          </a-table-column>
          <a-table-column title="操作" :width="100" align="center">
            <template #cell="{ record }">
              <a-button
                v-if="isDocumentService(record.service_type) && record.status === 'completed'"
                type="text"
                size="small"
                @click="downloadHistory(record)"
              >
                <template #icon><IconDownload /></template>下载
              </a-button>
              <span v-else class="yy-muted">-</span>
            </template>
          </a-table-column>
        </template>
      </a-table>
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
    </section>
  </div>
</template>

<script setup lang="ts">
import type { FileItem } from '@arco-design/web-vue'
import type { RewriteMode, YouyouRewriteHistoryRow } from '@/apis/paper-service/youyou-dedup'
import { Message } from '@arco-design/web-vue'
import {
  IconClose,
  IconCopy,
  IconDownload,
  IconFile,
  IconUpload
} from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import {
  downloadYouyouPolish,
  downloadYouyouRewrite,
  getYouyouPolishStatus,
  getYouyouRewriteHistory,
  getYouyouRewriteStatus,
  polishYouyouDocument,
  polishYouyouText,
  rewriteYouyouDocument,
  rewriteYouyouText
} from '@/apis/paper-service/youyou-dedup'
import { useDevice } from '@/hooks'
import { usePollTask } from './common/usePollTask'

defineOptions({ name: 'DedupModule' })

const { isMobile } = useDevice()

// UI-only：输入方式切换（文本 / 文档），不影响任何业务逻辑或定价。
const inputMode = ref<'text' | 'document'>('text')

const rewriteModes: { id: RewriteMode, label: string, description: string }[] = [
  { id: 'duplicate', label: '降重复率', description: '智能分析文本并提供多样化的改写建议，有效降低文章重复率(注意可能增加AI率)' },
  { id: 'aigc', label: '降AIGC率', description: '优化文本内容，降低AI生成痕迹，使文章更具人文特色(修改不大，对重复率基本没有影响)' },
  { id: 'both', label: '降重+降AIGC', description: '同时降低文章重复率和AI生成痕迹，省去自己先降重再降AI的麻烦(需要2倍点数)' },
  { id: 'polish', label: '润色修改', description: '根据您的修改要求智能润色论文，支持改得更学术、简化语言、增强逻辑性等' }
]

const polishQuickButtons = ['改得更学术', '简化语言', '增强逻辑性', '修正语法', '更加正式']

const form = reactive<{ mode: RewriteMode, language: string, platform: string, text: string }>({
  mode: 'duplicate',
  language: 'zh',
  platform: 'cnki',
  text: ''
})
const polishRequirements = ref('')
const rewriteResult = ref('')

// 语言切换：英文 → 平台强制 gptzero（GPTZero/Turnitin）；中文 → 恢复默认 cnki（与源台一致）。
function onLanguageChange() {
  form.platform = form.language === 'en' ? 'gptzero' : 'cnki'
}

// 运行时价格配置（prices.rewrite_text / rewrite_document / polish_text / polish_document，均为最终单价）
const runtime = reactive<{ prices: Record<string, number> }>({
  prices: {}
})
// 价格小数位数（jg_price_scale，默认 2）。
const priceScale = ref(2)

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
  fetchHistory()
})

// ============ 标签 / 价格 ============
function getModeLabel(mode: string) {
  return ({ duplicate: '降重复率', aigc: '降AIGC率', both: '降重+降AIGC', polish: '润色修改' } as Record<string, string>)[mode] || mode
}
function getPlatformLabel(platform: string) {
  return ({ cnki: '知网', vip: '维普', other: '格子达学校版', paperyy: '其他平台', gptzero: 'GPTZero/Turnitin' } as Record<string, string>)[platform] || platform
}

const docTitle = computed(() => {
  const langLabel = form.language === 'en' ? '英文' : '中文'
  switch (form.mode) {
    case 'aigc':
      return `一键全文降AIGC(${langLabel})(${getPlatformLabel(form.platform)})`
    case 'both':
      return `一键全文降重+降AIGC(${langLabel})(${getPlatformLabel(form.platform)})`
    case 'polish':
      return `一键全文润色(${langLabel})`
    default:
      return `一键全文降重(${langLabel})`
  }
})

const docFile = ref<File | null>(null)
const docWordCount = ref(0)
const docParsing = ref(false)
const docSubmitting = ref(false)

// 镜像后端：(字数/1000)×单价；polish 用 polish 单价；both ×2；文本/文档用不同单价。单价已为最终价。
function calcPrice(wordCount: number, isDocument: boolean) {
  if (!wordCount) return 0
  let unit: number
  if (form.mode === 'polish') {
    unit = Number(isDocument ? runtime.prices?.polish_document : runtime.prices?.polish_text) || 0
  } else {
    unit = Number(isDocument ? runtime.prices?.rewrite_document : runtime.prices?.rewrite_text) || 0
  }
  let price = (wordCount / 1000) * unit
  if (form.mode === 'both') price *= 2
  return price > 0 ? price : 0
}

const textLen = computed(() => Array.from(form.text.trim()).length)
const textPrice = computed(() => calcPrice(textLen.value, false))
const docPrice = computed(() => calcPrice(docWordCount.value, true))
// UI-only：根据当前输入方式选择展示的预估费用，复用既有 textPrice / docPrice 计算。
const price = computed(() => (inputMode.value === 'text' ? textPrice.value : docPrice.value))

// ============ 文本（同步） ============
const textSubmitting = ref(false)

async function submitText() {
  const text = form.text.trim()
  const isPolish = form.mode === 'polish'
  if (textLen.value < 100) {
    Message.warning('文本内容不能少于100字')
    return
  }
  if (textLen.value > 3000) {
    Message.warning('文本内容不能超过3000字')
    return
  }
  if (isPolish && polishRequirements.value.trim().length < 2) {
    Message.warning('请输入修改要求')
    return
  }
  textSubmitting.value = true
  try {
    if (isPolish) {
      const res = await polishYouyouText({ text, requirements: polishRequirements.value.trim() })
      rewriteResult.value = res.data?.polished || ''
      Message.success('润色成功')
    } else {
      const res = await rewriteYouyouText({ text, mode: form.mode, platform: form.platform, language: form.language })
      rewriteResult.value = res.data?.rewritten || ''
      Message.success('改写成功')
    }
    fetchHistory()
  } catch {
    /* 拦截器已提示 */
  } finally {
    textSubmitting.value = false
  }
}

function copyResult() {
  if (!rewriteResult.value) return
  navigator.clipboard?.writeText(rewriteResult.value)
    .then(() => Message.success('已复制到剪贴板'))
    .catch(() => Message.error('复制失败'))
}

// ============ 文档（异步） ============
interface RewriteTask {
  taskId: string
  title: string
  mode: RewriteMode
  platform?: string
  status: string
  progress: number
  message: string
}
const history = ref<YouyouRewriteHistoryRow[]>([])
const historyTotal = ref(0)
const historyPage = ref(1)
const historyPageSize = 10
const historyLoading = ref(false)

let historyRequest = 0

const tasks = ref<RewriteTask[]>([])

const { start: startRewritePoll } = usePollTask(async (taskId: string) => {
  const res = await getYouyouRewriteStatus(taskId)
  return res.data as { status: string, [k: string]: any }
})
const { start: startPolishPoll } = usePollTask(async (taskId: string) => {
  const res = await getYouyouPolishStatus(taskId)
  return res.data as { status: string, [k: string]: any }
})

async function onDocFile(_list: FileItem[], item: FileItem) {
  const file = item.file
  if (!file) return
  if (!file.name.toLowerCase().endsWith('.docx')) {
    Message.error('只支持 .docx 文档')
    return
  }
  if (file.size > 30 * 1024 * 1024) {
    Message.error('文件最大支持 30MB')
    return
  }
  docParsing.value = true
  try {
    const count = await countDocxWords(file)
    if (count <= 0) {
      Message.error('无法解析文档字数，请用 Word 另存为标准 DOCX 后重试')
      return
    }
    docFile.value = file
    docWordCount.value = count
  } catch {
    Message.error('文档解析失败，请确认是标准 DOCX 文件')
  } finally {
    docParsing.value = false
  }
}

function clearDocFile() {
  docFile.value = null
  docWordCount.value = 0
}

async function submitDoc() {
  if (!docFile.value) {
    Message.warning('请选择要处理的文档')
    return
  }
  const { mode, platform } = form
  const file = docFile.value
  const isPolish = mode === 'polish'
  if (isPolish && polishRequirements.value.trim().length < 2) {
    Message.warning('请输入修改要求')
    return
  }
  docSubmitting.value = true
  try {
    let taskId = ''
    if (isPolish) {
      const res = await polishYouyouDocument(file, polishRequirements.value.trim(), docWordCount.value)
      taskId = res.data?.task_id || ''
    } else {
      const res = await rewriteYouyouDocument(file, mode, platform, docWordCount.value, form.language)
      taskId = res.data?.task_id || ''
    }
    if (!taskId) {
      Message.error('未获取到任务ID')
      return
    }
    const task = reactive<RewriteTask>({
      taskId,
      title: file.name,
      mode,
      platform: mode === 'aigc' || mode === 'both' ? platform : undefined,
      status: 'processing',
      progress: 0,
      message: isPolish ? '正在润色中...' : '正在改写中...'
    })
    tasks.value.unshift(task)
    Message.success('任务已提交')
    clearDocFile()
    startTaskPoll(taskId, isPolish, task)
    fetchHistory()
  } catch {
    /* 拦截器已提示 */
  } finally {
    docSubmitting.value = false
  }
}

function startTaskPoll(taskId: string, isPolish: boolean, task?: RewriteTask) {
  const poll = isPolish ? startPolishPoll : startRewritePoll
  const finish = (status: 'completed' | 'failed', message: string) => {
    if (task) {
      task.status = status
      task.progress = 100
      task.message = message
    }
    const service = isPolish ? 'polish_document' : 'rewrite_document'
    const row = history.value.find((r) => r.service_type === service && r.task_id === taskId)
    if (row) row.status = status
    fetchHistory()
  }
  poll(
    taskId,
    (data) => finish('completed', data.message || (isPolish ? '润色完成' : '改写完成')),
    (data) => finish('failed', data.message || '任务失败'),
    (data) => {
      if (!task) return
      task.status = data.status
      if (data.progress !== undefined) task.progress = Number(data.progress) || 0
      if (data.message) task.message = data.message
    }
  )
}

function downloadTask(task: RewriteTask) {
  const fn = task.mode === 'polish' ? downloadYouyouPolish : downloadYouyouRewrite
  fn(task.taskId).catch((e: any) => Message.error(e?.message || '下载失败'))
}

// ============ 历史 ============
async function fetchHistory() {
  const request = ++historyRequest
  historyLoading.value = true
  try {
    const res = await getYouyouRewriteHistory({ page: historyPage.value, pageSize: historyPageSize })
    if (request !== historyRequest) return
    history.value = res.data?.records || []
    historyTotal.value = res.data?.total || 0
    for (const row of history.value) {
      if (isDocumentService(row.service_type) && !['completed', 'failed'].includes(row.status)) {
        startTaskPoll(row.task_id, row.service_type === 'polish_document')
      }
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

function isDocumentService(serviceType: string) {
  return serviceType === 'rewrite_document' || serviceType === 'polish_document'
}

function downloadHistory(record: YouyouRewriteHistoryRow) {
  const fn = record.service_type === 'polish_document' ? downloadYouyouPolish : downloadYouyouRewrite
  fn(record.task_id).catch((e: any) => Message.error(e?.message || '下载失败'))
}

function historyTypeText(serviceType: string) {
  return ({
    rewrite_text: '文本改写',
    rewrite_document: '文档改写',
    polish_text: '文本润色',
    polish_document: '文档润色'
  } as Record<string, string>)[serviceType] || serviceType
}
function historyTypeColor(serviceType: string) {
  return serviceType.startsWith('polish') ? 'purple' : 'arcoblue'
}

// ============ 状态展示 ============
function taskStatusKey(task: RewriteTask) {
  return task.status === 'completed' ? 'completed' : (task.status === 'failed' ? 'failed' : 'processing')
}
function statusText(s: string) {
  return ({ pending: '排队中', queued: '排队中', processing: '处理中', completed: '已完成', failed: '失败' } as Record<string, string>)[s] || s
}
function statusColor(s: string) {
  return ({ pending: 'gray', queued: 'gray', processing: 'orange', completed: 'green', failed: 'red' } as Record<string, string>)[s] || 'gray'
}

// ============ DOCX 字数解析（与源台一致：中文字符 + 英文/数字词）============
// docx 是 zip，用原生 DecompressionStream(deflate-raw) 解出所有 word/*.xml 后统计字数。
// 口径对齐源台 Rewrite 页：遍历全部 word/*.xml（正文 + 页眉/页脚 + 脚注/尾注），
// 同时统计 <w:t>（正文）与 <m:t>（公式）文本，否则字数会比源台偏少。
async function countDocxWords(file: File): Promise<number> {
  const buf = new Uint8Array(await file.arrayBuffer())
  const xml = await extractWordXml(buf)
  if (!xml) return 0
  // <w:t> 与 <m:t> 一并取，保留文档顺序。
  const texts = [...xml.matchAll(/<(?:w|m):t[^>]*>([^<]*)<\/(?:w|m):t>/g)].map((m) => m[1]).join('')
  // 中文字符范围与源台一致：U+4E00-9FFF 汉字 + U+3000-303F CJK 标点 + U+FF00-FFEF 全角符号。
  const cjk = /[\u4E00-\u9FFF\u3000-\u303F\uFF00-\uFFEF]/g
  const chinese = texts.match(cjk)?.length || 0
  // 去掉中文后，剩余按英文/数字词计数（与源台 [a-zA-Z0-9]+ 一致）。
  const words = texts.replace(cjk, ' ').match(/[a-z0-9]+/gi)?.length || 0
  return chinese + words
}

// 遍历 zip 本地文件头，解压所有 word/*.xml 并拼接（method 0=stored，8=deflate-raw）。
async function extractWordXml(buf: Uint8Array): Promise<string> {
  const td = new TextDecoder()
  const dv = new DataView(buf.buffer, buf.byteOffset, buf.byteLength)
  let offset = 0
  let out = ''
  while (offset + 30 <= buf.length) {
    if (dv.getUint32(offset, true) !== 0x04034B50) break // 'PK\x03\x04'
    const method = dv.getUint16(offset + 8, true)
    const compSize = dv.getUint32(offset + 18, true)
    const nameLen = dv.getUint16(offset + 26, true)
    const extraLen = dv.getUint16(offset + 28, true)
    const nameStart = offset + 30
    const name = td.decode(buf.subarray(nameStart, nameStart + nameLen))
    const dataStart = nameStart + nameLen + extraLen
    if (name.startsWith('word/') && name.endsWith('.xml')) {
      const data = buf.subarray(dataStart, dataStart + compSize)
      out += method === 0 ? td.decode(data) : await inflateRaw(data)
    }
    offset = dataStart + compSize
  }
  return out
}

async function inflateRaw(data: Uint8Array): Promise<string> {
  const ds = new DecompressionStream('deflate-raw')
  const stream = new Response(data as BodyInit).body!.pipeThrough(ds)
  const out = await new Response(stream).arrayBuffer()
  return new TextDecoder().decode(out)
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

/* ---------- 模式磁贴 ---------- */
.yy-tiles {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 12px;
}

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

.yy-tile-head {
  display: flex;
  gap: 8px;
  align-items: center;
}

.yy-tile-label {
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-tile-desc {
  line-height: 1.6;
  color: var(--color-text-3);
}

/* ---------- 字段行 ---------- */
.yy-field-row {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
}

/* 语言 + 检测平台：电脑端同一行并排（屏幕够宽），窄屏回落为两行 */
.yy-field-section {
  flex-flow: row wrap;
  gap: 12px 32px;
  align-items: center;
}

.yy-field-label {
  font-weight: 500;
  color: var(--color-text-2);
}

/* ---------- 润色快捷 ---------- */
.yy-quick {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

/* ---------- 文本输入 ---------- */
.yy-input-text {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.yy-input-meta {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-meta-hint {
  color: var(--color-text-3);
}

/* ---------- 文档上传 ---------- */
.yy-input-doc :deep(.arco-upload) {
  width: 100%;
}

.yy-input-doc :deep(.arco-upload-list) {
  display: none;
}

.yy-dropzone {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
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

  &.is-busy {
    pointer-events: none;
    opacity: 0.7;
  }
}

.yy-dropzone-icon {
  color: rgb(var(--primary-6));
}

.yy-dropzone-title {
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-dropzone-tip {
  margin-bottom: 4px;
  line-height: 1.6;
  color: var(--color-text-3);
}

.yy-file-card {
  padding: 16px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-file-head {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-file-info {
  display: flex;
  gap: 12px;
  align-items: center;
  min-width: 0;
}

.yy-file-icon {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  color: rgb(var(--primary-6));
  background: var(--color-fill-2);
  border-radius: 8px;
}

.yy-file-meta {
  min-width: 0;
}

.yy-file-name {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 500;
  color: var(--color-text-1);
  white-space: nowrap;
}

.yy-file-size {
  color: var(--color-text-3);
}

.yy-file-stats {
  display: flex;
  gap: 32px;
  padding-top: 12px;
  margin-top: 12px;
  border-top: 1px solid var(--color-border-1);
}

.yy-file-stat-label {
  margin-bottom: 4px;
  color: var(--color-text-3);
}

.yy-file-stat-value {
  font-size: 1rem;
  font-weight: 600;
  color: var(--color-text-1);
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

/* ---------- 文本结果 ---------- */
.yy-result {
  padding: 20px;
  line-height: 1.7;
  color: var(--color-text-1);
  overflow-wrap: break-word;
  white-space: pre-wrap;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

/* ---------- 文档任务 ---------- */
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

.yy-task-mode {
  color: var(--color-text-3);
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

/* ---------- 历史表格 ---------- */
.gi_table :deep(.arco-table-th) {
  font-weight: 600;
  background: var(--color-fill-2);
}

.yy-price {
  font-weight: 600;
  color: rgb(var(--danger-6));
}

.yy-muted {
  color: var(--color-text-4);
}

.yy-pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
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

  .yy-field-section {
    flex-direction: column;
    gap: 12px;
  }

  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }
}

@media (width <= 768px) {
  .yy-field-section {
    flex-direction: column;
    gap: 12px;
  }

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
  .yy-dropzone,
  .yy-reveal-enter-active {
    transition: none;
  }

  .yy-reveal-enter-from {
    opacity: 1;
    transform: none;
  }
}
</style>
