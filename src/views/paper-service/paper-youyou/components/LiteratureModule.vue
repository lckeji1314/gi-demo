<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">文献综述</h2>
      <p class="yy-subtitle">输入论文标题，自动检索中英文学术文献，按需选择后一键生成规范的文献综述。</p>
    </header>

    <!-- 步骤指示器 -->
    <section class="yy-section">
      <a-steps :current="step" label-placement="vertical" class="yy-steps">
        <a-step>输入标题</a-step>
        <a-step>选择文献</a-step>
        <a-step>查看结果</a-step>
      </a-steps>
    </section>

    <!-- Step 1: 输入标题 -->
    <template v-if="step === 1">
      <section class="yy-section">
        <div class="yy-section-head">
          <h3 class="yy-section-title">输入论文标题</h3>
        </div>
        <a-input
          v-model="form.title"
          size="large"
          placeholder="请输入您的论文标题，例如：人工智能在教育领域的应用研究"
          allow-clear
        />
        <p class="yy-meta-hint">系统将根据标题自动搜索相关学术文献</p>
      </section>

      <section class="yy-section">
        <div class="yy-section-head">
          <h3 class="yy-section-title">综述字数</h3>
        </div>
        <div class="yy-tiles">
          <button
            v-for="count in wordCountOptions"
            :key="count"
            type="button"
            class="yy-tile"
            :class="{ 'is-active': form.word_count === count }"
            :aria-pressed="form.word_count === count"
            @click="form.word_count = count"
          >
            <span class="yy-tile-label">{{ count }}字</span>
          </button>
        </div>
      </section>

      <section class="yy-section">
        <div class="yy-costbar">
          <div class="yy-cost">
            <span class="yy-cost-label">预估费用</span>
            <span class="yy-cost-amount">¥{{ estimatedPrice.toFixed(priceScale) }}</span>
          </div>
          <a-button
            type="primary"
            size="large"
            class="yy-submit"
            :loading="searchLoading"
            :disabled="!form.title.trim()"
            @click="searchLiterature"
          >
            <template #icon><IconSearch /></template>
            {{ searchLoading ? '正在搜索文献...' : '搜索文献' }}
          </a-button>
        </div>
      </section>
    </template>

    <!-- Step 2: 选择文献 -->
    <template v-if="step === 2">
      <section class="yy-section">
        <div class="yy-section-head">
          <h3 class="yy-section-title">选择参考文献</h3>
          <a-space>
            <a-button size="small" @click="showPasteModal = true">粘贴文献</a-button>
            <a-button size="small" @click="toggleSelectAll">{{ isAllSelected ? '取消全选' : '全选' }}</a-button>
          </a-space>
        </div>

        <div class="yy-select-tip">
          中文 <b>{{ chinese.length }}</b> 篇 + 英文 <b>{{ english.length }}</b> 篇，已选
          <b class="yy-hl">{{ selected.length }}</b> 篇（至少 5 篇）
        </div>

        <div class="yy-lit-scroll">
          <!-- 中文文献区 -->
          <div class="yy-lit-group">
            <div class="yy-lit-group-head">
              <span class="yy-lit-group-title">中文文献（{{ chinese.length }}篇）</span>
              <a-button type="text" size="mini" @click="toggleSelectAllChinese">
                {{ isAllChineseSelected ? '取消全选' : '全选中文' }}
              </a-button>
            </div>
            <div v-if="chinese.length === 0" class="yy-lit-empty">暂无中文文献</div>
            <div v-else>
              <div
                v-for="lit in chinese"
                :key="lit.id"
                class="yy-lit-row"
                :class="{ 'is-selected': isSelected(lit) }"
                @click="toggleLiterature(lit)"
              >
                <a-checkbox :model-value="isSelected(lit)" />
                <div class="yy-lit-body">
                  <div class="yy-lit-title">{{ lit.title }}</div>
                  <div class="yy-lit-meta">{{ formatAuthors(lit.authors, '未知作者') }} · {{ lit.journal }} · {{ lit.year }}</div>
                  <div v-if="lit.abstract" class="yy-lit-abstract">摘要：{{ lit.abstract }}</div>
                </div>
                <a-tag size="small" :color="lit.type === 'D' ? 'gray' : 'arcoblue'">
                  {{ lit.type === 'D' ? '学位论文' : '期刊' }}
                </a-tag>
              </div>
            </div>
          </div>

          <!-- 英文文献区 -->
          <div class="yy-lit-group">
            <div class="yy-lit-group-head">
              <span class="yy-lit-group-title">英文文献（{{ english.length }}篇）</span>
              <a-button type="text" size="mini" @click="toggleSelectAllEnglish">
                {{ isAllEnglishSelected ? '取消全选' : '全选英文' }}
              </a-button>
            </div>
            <div v-if="english.length === 0" class="yy-lit-empty">暂无英文文献</div>
            <div v-else>
              <div
                v-for="lit in english"
                :key="lit.id"
                class="yy-lit-row"
                :class="{ 'is-selected': isSelected(lit) }"
                @click="toggleLiterature(lit)"
              >
                <a-checkbox :model-value="isSelected(lit)" />
                <div class="yy-lit-body">
                  <div class="yy-lit-title">{{ lit.title }}</div>
                  <div class="yy-lit-meta">{{ formatAuthors(lit.authors, 'Unknown') }} · {{ lit.journal }} · {{ lit.year }}</div>
                </div>
                <a-tag size="small" color="arcoblue">{{ lit.type === 'D' ? 'Thesis' : 'Journal' }}</a-tag>
              </div>
            </div>
          </div>
        </div>

        <div class="yy-step-actions">
          <a-button @click="step = 1">← 重新搜索</a-button>
          <a-button
            type="primary"
            :loading="submitting"
            :disabled="selected.length < 5"
            @click="generateReview"
          >
            {{ submitting ? '提交中...' : `生成文献综述（¥${estimatedPrice.toFixed(priceScale)}）` }}
          </a-button>
        </div>
      </section>
    </template>

    <!-- Step 3: 查看结果 -->
    <Transition name="yy-reveal">
      <section v-if="step === 3 && result" class="yy-section">
        <div class="yy-section-head">
          <h3 class="yy-section-title">文献综述内容</h3>
          <a-button size="small" @click="copyContent(result.content)">
            <template #icon><IconCopy /></template>复制内容
          </a-button>
        </div>
        <div class="yy-result">{{ result.content }}</div>

        <div class="yy-section-head">
          <h3 class="yy-section-title">参考文献</h3>
          <a-button size="small" @click="copyContent(result.references)">
            <template #icon><IconCopy /></template>复制文献
          </a-button>
        </div>
        <div class="yy-result is-references">{{ result.references }}</div>

        <div class="yy-step-actions is-center">
          <a-button type="primary" @click="download(currentViewTaskId, currentViewTitle)">
            <template #icon><IconDownload /></template>下载Word文档
          </a-button>
          <a-button @click="resetForm">生成新的文献综述</a-button>
        </div>
      </section>
    </Transition>

    <!-- 历史记录 -->
    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">生成记录</h3>
        <a-space>
          <span class="yy-expire-tip">下载链接24小时后过期</span>
          <a-button size="small" @click="fetchHistory">
            <template #icon><IconRefresh /></template>刷新
          </a-button>
        </a-space>
      </div>

      <a-empty v-if="history.length === 0" description="暂无生成记录，搜索文献并生成综述后将显示在这里" />

      <div v-else class="yy-tasks">
        <div v-for="task in history" :key="task.task_id" class="yy-task">
          <div class="yy-task-head">
            <div class="yy-task-info">
              <div class="yy-task-name">{{ task.title }}</div>
              <div class="yy-task-time">{{ formatTime(task.create_time) }}</div>
            </div>
            <div class="yy-task-ops">
              <a-tag :color="statusColor(task.status)" size="small">{{ statusText(task.status) }}</a-tag>
              <template v-if="task.status === 'completed'">
                <a-button size="mini" type="primary" @click="download(task.task_id, task.title)">
                  下载
                </a-button>
                <a-button size="mini" @click="viewTask(task)">查看</a-button>
              </template>
              <a-popconfirm
                v-if="task.status === 'failed'"
                content="确定要删除此记录吗？"
                @ok="remove(task.task_id)"
              >
                <a-button size="mini" status="danger">
                  <template #icon><IconDelete /></template>
                </a-button>
              </a-popconfirm>
            </div>
          </div>
          <a-progress
            :percent="(progressOf(task) || 0) / 100"
            :status="task.status === 'failed' ? 'danger' : task.status === 'completed' ? 'success' : 'normal'"
            :stroke-width="6"
          />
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
    </section>

    <!-- 粘贴文献弹窗 -->
    <a-modal v-model:visible="showPasteModal" title="粘贴参考文献" @ok="handlePasteConfirm">
      <p class="yy-paste-tip">支持 APA、MLA、Chicago、GB/T 7714 等格式，每行一条</p>
      <a-textarea
        v-model="pasteText"
        :auto-size="{ minRows: 8, maxRows: 12 }"
        placeholder="粘贴参考文献列表，每行一条..."
      />
      <template #footer>
        <a-button @click="showPasteModal = false">取消</a-button>
        <a-button type="primary" :disabled="!pasteText.trim()" @click="handlePasteConfirm">添加到已选</a-button>
      </template>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import type { YouyouLiteratureHistoryRow, YouyouLiteratureItem } from '@/apis/paper-service/youyou-literature'
import { Message } from '@arco-design/web-vue'
import {
  IconCopy,
  IconDelete,
  IconDownload,
  IconRefresh,
  IconSearch
} from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { getYouyouRuntimeConfig } from '@/apis/paper-service/youyou'
import {
  deleteYouyouLiterature,
  downloadYouyouLiterature,
  generateYouyouLiterature,
  generateYouyouLiteratureKeywords,
  getYouyouLiteratureHistory,
  getYouyouLiteratureStatus,
  searchYouyouLiterature,
  searchYouyouLiteratureEnglish
} from '@/apis/paper-service/youyou-literature'
import { useDevice } from '@/hooks'
import { formatYouyouTime as formatTime } from './common/format'
import { usePollTask } from './common/usePollTask'

defineOptions({ name: 'LiteratureModule' })

const { isMobile } = useDevice()

// 步骤：1 输入标题 / 2 选择文献 / 3 查看结果。a-steps current 从 1 起。
const step = ref(1)

const wordCountOptions = [3000, 5000, 8000, 10000, 15000]
const form = reactive({
  title: '',
  word_count: 3000
})

// 运行时价格配置（prices.literature_review 为每千字最终单价）
const runtime = reactive<{ prices: Record<string, number> }>({
  prices: {}
})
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

// 价格测算：镜像后端 (字数/1000)×literature_review（已含费率）
const estimatedPrice = computed(() => {
  const p = runtime.prices || {}
  const total = (Number(form.word_count) / 1000) * (Number(p.literature_review) || 0)
  return total > 0 ? total : 0
})

// ============ 检索文献 ============
const searchLoading = ref(false)
const chinese = ref<YouyouLiteratureItem[]>([])
const english = ref<YouyouLiteratureItem[]>([])

// 上游条目可能无 id，补一个稳定标识用于选中判定。
function ensureId(it: YouyouLiteratureItem, prefix: string, i: number): YouyouLiteratureItem {
  return { ...it, id: it.id || `${prefix}_${i}` }
}

async function searchLiterature() {
  if (!form.title.trim()) {
    Message.warning('请输入论文标题')
    return
  }
  searchLoading.value = true
  try {
    // 1. AI 生成关键词
    const kwRes: any = await generateYouyouLiteratureKeywords({ title: form.title.trim() })
    const keywords: string[] = kwRes.data?.keywords || []
    if (!keywords.length) {
      Message.info('无法生成关键词，请尝试其他标题')
      return
    }
    const keywordStr = keywords.join(' ')
    // 2. 并行检索中英文文献
    const [cnRes, enRes] = await Promise.all([
      searchYouyouLiterature({ keyword: keywordStr }).catch(() => null),
      searchYouyouLiteratureEnglish({ title: form.title.trim(), keywords, count: 20 }).catch(() => null)
    ])
    chinese.value = ((cnRes as any)?.data?.items || []).map((it: YouyouLiteratureItem, i: number) => ensureId(it, 'cn', i))
    english.value = ((enRes as any)?.data?.items || []).map((it: YouyouLiteratureItem, i: number) => ensureId(it, 'en', i))
    step.value = 2
  } catch {
    /* 拦截器已提示 */
  } finally {
    searchLoading.value = false
  }
}

// ============ 选择文献 ============
const selected = ref<YouyouLiteratureItem[]>([])

function isSelected(it: YouyouLiteratureItem) {
  return selected.value.some((l) => l.id === it.id)
}
function toggleLiterature(it: YouyouLiteratureItem) {
  if (isSelected(it)) {
    selected.value = selected.value.filter((l) => l.id !== it.id)
  } else {
    selected.value.push(it)
  }
}

const isAllSelected = computed(() => {
  const all = [...chinese.value, ...english.value]
  return all.length > 0 && selected.value.length >= all.length && all.every((l) => isSelected(l))
})
const isAllChineseSelected = computed(() =>
  chinese.value.length > 0 && chinese.value.every((l) => isSelected(l))
)
const isAllEnglishSelected = computed(() =>
  english.value.length > 0 && english.value.every((l) => isSelected(l))
)

function toggleSelectAll() {
  const all = [...chinese.value, ...english.value]
  if (isAllSelected.value) {
    // 仅清除检索结果，保留粘贴文献
    selected.value = selected.value.filter((l) => !all.some((a) => a.id === l.id))
  } else {
    const merged = [...selected.value]
    all.forEach((l) => {
      if (!merged.some((m) => m.id === l.id)) merged.push(l)
    })
    selected.value = merged
  }
}
function toggleSelectAllChinese() {
  if (isAllChineseSelected.value) {
    selected.value = selected.value.filter((l) => !chinese.value.some((c) => c.id === l.id))
  } else {
    const merged = [...selected.value]
    chinese.value.forEach((l) => {
      if (!merged.some((m) => m.id === l.id)) merged.push(l)
    })
    selected.value = merged
  }
}
function toggleSelectAllEnglish() {
  if (isAllEnglishSelected.value) {
    selected.value = selected.value.filter((l) => !english.value.some((e) => e.id === l.id))
  } else {
    const merged = [...selected.value]
    english.value.forEach((l) => {
      if (!merged.some((m) => m.id === l.id)) merged.push(l)
    })
    selected.value = merged
  }
}

function formatAuthors(authors: string | string[] | undefined, fallback: string) {
  if (Array.isArray(authors)) return authors.length ? authors.join(', ') : fallback
  return authors || fallback
}

// ============ 粘贴文献 ============
const showPasteModal = ref(false)
const pasteText = ref('')

function handlePasteConfirm() {
  if (!pasteText.value.trim()) {
    showPasteModal.value = false
    return
  }
  const lines = pasteText.value.split('\n').filter((line) => line.trim())
  const parsed: YouyouLiteratureItem[] = []
  lines.forEach((raw, i) => {
    const line = raw.trim().replace(/^\[?\d+[\].、\s]+/, '')
    if (!line) return
    parsed.push({
      id: `paste_${Date.now()}_${i}`,
      title: line.substring(0, 200),
      authors: ['佚名'],
      year: '2024',
      journal: '学术研究',
      type: 'J',
      abstract: '',
      isPasted: true
    })
  })
  if (parsed.length === 0) {
    Message.warning('未能解析出有效的参考文献')
    return
  }
  const existingTitles = new Set(selected.value.map((l) => (l.title || '').toLowerCase()))
  const newItems = parsed.filter((p) => !existingTitles.has((p.title || '').toLowerCase()))
  selected.value = [...selected.value, ...newItems]
  showPasteModal.value = false
  pasteText.value = ''
  Message.success(`已添加 ${newItems.length} 篇文献`)
}

// ============ 提交 + 轮询 ============
const submitting = ref(false)

const { start: startPoll, stop: stopPoll } = usePollTask(async (taskId: string) => {
  const res = await getYouyouLiteratureStatus(taskId, true)
  return res.data as { status: string, [k: string]: any }
})

async function generateReview() {
  if (selected.value.length < 5) {
    Message.error('请至少选择 5 篇参考文献')
    return
  }
  submitting.value = true
  try {
    const payload = selected.value.map((lit) => ({
      id: lit.id,
      title: lit.title,
      authors: lit.authors,
      year: lit.year,
      journal: lit.journal,
      type: lit.type,
      abstract: lit.abstract,
      volume: lit.volume || '',
      issue: lit.issue || '',
      first_page: lit.first_page || '',
      last_page: lit.last_page || '',
      formatted_ref: lit.formatted_ref || '',
      source: lit.source || '',
      isPasted: lit.isPasted || false
    }))
    const res: any = await generateYouyouLiterature({
      title: form.title.trim(),
      word_count: Number(form.word_count),
      selected_literature: payload
    })
    const taskId = res.data?.task_id
    if (!taskId) {
      Message.error('未获取到任务ID')
      return
    }
    Message.success('任务已提交，请在生成记录中查看进度')
    // 重置表单回到步骤 1，任务进度在历史记录中追踪
    resetForm()
    fetchHistory()
    startPoll(
      taskId,
      () => {
        Message.success('文献综述生成完成')
        refreshBalance()
        fetchHistory()
      },
      (data: any) => {
        Message.error(data?.message || '文献综述生成失败')
        refreshBalance()
        fetchHistory()
      },
      (data) => patchHistoryProgress(taskId, data)
    )
  } catch {
    /* 拦截器已提示 */
  } finally {
    submitting.value = false
  }
}

async function refreshBalance() {
  try {
    const res = await getYouyouRuntimeConfig()
    if (res.data) {
      Object.assign(runtime, res.data)
      priceScale.value = Number(res.data.scale) || 2
    }
  } catch {
    /* 忽略 */
  }
}

// ============ 查看结果 ============
const result = ref<{ content: string, references: string } | null>(null)
const currentViewTaskId = ref('')
const currentViewTitle = ref('')

async function viewTask(task: YouyouLiteratureHistoryRow) {
  try {
    const res = await getYouyouLiteratureStatus(task.task_id)
    if (res.data?.status === 'completed') {
      result.value = {
        content: res.data.content || '',
        references: res.data.references || ''
      }
      currentViewTaskId.value = task.task_id
      currentViewTitle.value = task.title
      step.value = 3
    } else {
      Message.info('该任务尚未完成')
    }
  } catch {
    // 普通 Axios 请求错误已由响应拦截器提示。
  }
}

function copyContent(text: string) {
  navigator.clipboard.writeText(text || '').then(() => {
    Message.success('已复制到剪贴板')
  }).catch(() => {
    Message.error('复制失败')
  })
}

function resetForm() {
  step.value = 1
  form.title = ''
  form.word_count = 3000
  chinese.value = []
  english.value = []
  selected.value = []
  result.value = null
  currentViewTaskId.value = ''
  currentViewTitle.value = ''
}

// ============ 下载 ============
async function download(taskId: string, title?: string) {
  try {
    await downloadYouyouLiterature(taskId, title)
  } catch (e: any) {
    Message.error(e?.message || '下载失败')
  }
}

// ============ 历史 ============
const history = ref<YouyouLiteratureHistoryRow[]>([])
const historyTotal = ref(0)
const historyPage = ref(1)
const historyPageSize = 10
const historyLoading = ref(false)

let historyRequest = 0
async function fetchHistory() {
  const request = ++historyRequest
  historyLoading.value = true
  try {
    const res = await getYouyouLiteratureHistory({ page: historyPage.value, pageSize: historyPageSize })
    if (request !== historyRequest) return
    history.value = res.data?.records || []
    historyTotal.value = res.data?.total || 0
    // 对处理中的任务启动轮询
    history.value.forEach((task) => {
      if (['processing', 'pending', 'queued'].includes(task.status)) {
        startPoll(
          task.task_id,
          () => fetchHistory(),
          () => {
            refreshBalance()
            fetchHistory()
          },
          (data: any) => patchHistoryProgress(task.task_id, data)
        )
      }
    })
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

async function remove(taskId: string) {
  try {
    await deleteYouyouLiterature(taskId)
    stopPoll(taskId)
    Message.success('删除成功')
    fetchHistory()
  } catch {
    /* 拦截器已提示 */
  }
}

// 进度：完成 100 / 失败 0 / 其余按后端进度（无则 0）
function progressOf(task: YouyouLiteratureHistoryRow) {
  if (task.status === 'completed') return 100
  if (task.status === 'failed') return 0
  return Number((task as any).progress) || 0
}

// 轮询每拍把上游实时进度/状态写回对应 history 行（不重拉列表，避免闪烁）。
function patchHistoryProgress(taskId: string, data: any) {
  const idx = history.value.findIndex((t) => t.task_id === taskId)
  if (idx === -1) return
  const row = history.value[idx] as any
  if (data?.progress !== undefined) row.progress = Number(data.progress) || 0
  if (data?.status) row.status = data.status
}

// ============ 状态展示 ============
function statusText(s: string) {
  return ({ pending: '排队中', processing: '生成中', completed: '已完成', failed: '失败' } as Record<string, string>)[s] || s
}
function statusColor(s: string) {
  return ({ pending: 'gray', processing: 'orange', completed: 'green', failed: 'red' } as Record<string, string>)[s] || 'gray'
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

/* ---------- 步骤条 ---------- */
.yy-steps {
  max-width: 560px;
  margin: 0 auto;
}

/* ---------- 字数磁贴 ---------- */
.yy-tiles {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
  gap: 12px;
}

.yy-tile {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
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

.yy-meta-hint {
  margin: 0;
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

/* ---------- 文献选择 ---------- */
.yy-select-tip {
  color: var(--color-text-3);

  .yy-hl {
    color: rgb(var(--primary-6));
  }
}

.yy-lit-scroll {
  display: flex;
  flex-direction: column;
  gap: 16px;
  max-height: 500px;
  overflow-y: auto;
}

.yy-lit-group {
  flex-shrink: 0;
  overflow: hidden;
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-lit-group-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px;
  background: var(--color-fill-1);
  border-bottom: 1px solid var(--color-border-2);
}

.yy-lit-group-title {
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-lit-empty {
  padding: 40px;
  color: var(--color-text-3);
  text-align: center;
}

.yy-lit-row {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  padding: 12px 16px;
  cursor: pointer;
  border-bottom: 1px solid var(--color-border-1);
  transition: background-color 0.15s ease-out;

  &:last-child {
    border-bottom: none;
  }

  &:hover {
    background: var(--color-fill-1);
  }

  &.is-selected {
    background: rgb(var(--primary-1));
  }
}

.yy-lit-body {
  flex: 1;
  min-width: 0;
}

.yy-lit-title {
  font-weight: 500;
  line-height: 1.5;
  color: var(--color-text-1);
  word-break: break-word;
}

.yy-lit-meta {
  margin-top: 4px;
  color: var(--color-text-3);
}

.yy-lit-abstract {
  display: -webkit-box;
  margin-top: 6px;
  overflow: hidden;
  -webkit-line-clamp: 2;
  color: var(--color-text-3);
  -webkit-box-orient: vertical;
}

/* ---------- 步骤操作栏 ---------- */
.yy-step-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  justify-content: space-between;

  &.is-center {
    justify-content: center;
  }
}

/* ---------- 结果 ---------- */
.yy-result {
  max-height: 400px;
  padding: 20px;
  overflow-y: auto;
  line-height: 1.7;
  color: var(--color-text-1);
  overflow-wrap: break-word;
  white-space: pre-wrap;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;

  &.is-references {
    max-height: 200px;
    font-family: monospace;
  }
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

.yy-expire-tip {
  color: var(--color-text-3);
}

.yy-paste-tip {
  margin: 0 0 10px;
  color: var(--color-text-3);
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

  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }

  .yy-step-actions {
    flex-direction: column;
    align-items: stretch;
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

  .yy-step-actions {
    flex-direction: column;
    align-items: stretch;
  }
}

@media (prefers-reduced-motion: reduce) {
  .yy-tile,
  .yy-lit-row,
  .yy-reveal-enter-active {
    transition: none;
  }

  .yy-reveal-enter-from {
    opacity: 1;
    transform: none;
  }
}
</style>
