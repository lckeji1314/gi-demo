<template>
  <GiPageLayout margin>
    <div class="gi-order-wrapper">
      <!-- 分类 列表 -->
      <div class="gi-order-top-panel" style="padding:16px;margin:16px 0;border-radius:8px;box-shadow:0 1px 6px rgb(0 0 0 / 4%);">
        <div style="margin-bottom:12px;">
          <div style="margin-bottom:8px;font-weight:600;">选择分类</div>
          <a-radio-group v-model="selectedCategoryId" size="medium" style="display:flex;flex-wrap:wrap;gap:8px;" @change="onCategoryChange">
            <span class="gi-radio-btn" :class="{ 'gi-radio-btn--active': String(selectedCategoryId) === 'all' }">
              <a-radio value="all">全部商品</a-radio>
            </span>
            <span v-for="fav in favCategories" :key="fav.id" class="gi-radio-btn" :class="{ 'gi-radio-btn--active': String(selectedCategoryId) === String(fav.id) }">
              <a-radio :value="fav.id">{{ fav.name }}</a-radio>
            </span>
            <span v-for="cat in categories" :key="cat.id" class="gi-radio-btn" :class="{ 'gi-radio-btn--active': String(selectedCategoryId) === String(cat.id) }">
              <a-radio :value="String(cat.id)">{{ cat.name }}</a-radio>
            </span>
          </a-radio-group>
        </div>

        <div style="margin-bottom:12px;">
          <div style="margin-bottom:8px;font-weight:600;">选择项目</div>
          <a-select
            v-model="selectedFromAuto"
            clearable
            allow-search
            :filter-option="false"
            :fallback-option="false"
            :virtual-list-props="virtualListProps"
            :options="filteredProductOptions"
            style="width:100%"
            placeholder="请选择商品，点击可搜索"
            @popup-visible-change="onPopupVisibleChange"
            @search="onSelectSearch"
          >
            <template #label="{ data }">
              <div style="display:flex;align-items:center;">
                <span v-if="data.isPledge" class="gi-badge-gold">密价</span>
                <span>{{ data.label }}</span>
              </div>
            </template>

            <template #option="{ data }">
              <div class="my-select-option" :class="{ 'my-select-option--active': data.value === selectedFromAuto }">
                <div class="gi-h-scroll my-select-option__name">
                  <span v-if="data.isPledge" class="gi-badge-gold">密价</span>
                  <span>{{ data.rawName }}</span>
                </div>
                <div class="gi-price">
                  {{ data.price ? (data.price + unitLabel) : '-' }}
                </div>
                <span role="button" :title="isFav(data.value) ? '取消收藏' : '收藏'" style="padding:4px;cursor:pointer;" @click.stop="toggleFav(data.value)">
                  <span v-if="isFav(data.value)" style="font-size:16px;color:rgb(var(--primary-6));">★</span>
                  <span v-else style="font-size:16px;color:var(--color-text-2);">☆</span>
                </span>
              </div>
            </template>
          </a-select>
          <div v-if="selectedProductContent" style="margin-top:8px;">
            <div style="margin-bottom:6px;font-weight:600">商品说明</div>
            <div class="gi-product-content" v-html="sanitizeHtml(selectedProductContent)"></div>
          </div>
        </div>

        <div style="margin-top:8px;">
          <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:8px;">
            <div style="font-weight:600">填写信息</div>
            <div style="display:flex;gap:8px;align-items:center;">
              <a-radio-group v-model="mode" size="small">
                <a-radio value="manual">手动输入</a-radio>
                <a-radio value="file">文件导入</a-radio>
              </a-radio-group>
            </div>
          </div>

          <div style="margin-bottom:8px;font-size:13px;line-height:1.6;color:var(--color-text-2);">
            课程名称请尽量填写完整，并与平台显示的名称一致；使用简称或省略内容可能导致匹配失败。
          </div>

          <!-- 手动输入模式 -->
          <template v-if="mode === 'manual'">
            <a-textarea
              v-model="inputs"
              placeholder="下单格式：账号 密码 课程名；或 学校 账号 密码 课程名（用空格分隔）&#10;同账号多课程请一课一行&#10;例：123456 123456 计算机网络"
              :auto-size="{ minRows: 6, maxRows: 12 }"
            />
            <div style="margin-top:6px;font-size:13px;color:var(--color-text-2);">已填写 {{ manualLineCount }} 条；三段格式会自动将学校写为“自动识别”</div>
          </template>

          <!-- 文件导入模式 -->
          <template v-else>
            <div style="display:flex;gap:12px;align-items:center;margin-bottom:8px;">
              <input id="matchFileInput" type="file" accept=".xlsx,.xls,.csv" style="display:none" @change="handleFileChange" />
              <a-button type="primary" @click="triggerFileInput">选择文件</a-button>
              <span v-if="selectedFileName" style="font-size:13px;color:var(--color-text-2);">{{ selectedFileName }}</span>
              <a-button v-if="parsedRows.length > 0" type="text" @click="clearParsed">清空解析</a-button>
            </div>
            <div style="margin-bottom:8px;font-size:13px;color:var(--color-text-2);">
              支持表头：账号, 密码, 课程；或 学校, 账号, 密码, 课程。三列表会自动将学校写为“自动识别”，文件仅在浏览器解析，不会上传服务器。
            </div>

            <!-- 解析预览列表 -->
            <div v-if="parsedRows.length > 0" class="match-file-preview" style="max-height:300px;padding:8px;overflow:auto;border:1px solid var(--color-border);border-radius:6px;">
              <div style="display:flex;gap:12px;align-items:center;padding:8px 10px;font-size:13px;font-weight:600;border-bottom:1px solid var(--color-border);">
                <div style="flex:1;min-width:100px;">学校</div>
                <div style="flex:1;min-width:100px;">账号</div>
                <div style="flex:1;min-width:100px;">密码</div>
                <div style="flex:1.5;min-width:150px;">课程</div>
                <div style="flex:0 0 120px;text-align:center;">操作</div>
              </div>
              <div style="max-height:240px;overflow:auto;">
                <div v-for="{ row, index: idx } in previewRows" :key="idx" class="match-file-preview-row" style="display:flex;gap:12px;align-items:center;padding:8px 10px;font-size:13px;border-bottom:1px solid var(--color-fill-3);">
                  <template v-if="editingIndex === idx">
                    <div style="flex:1;min-width:100px;"><a-input v-model="editingRow.school" size="small" /></div>
                    <div style="flex:1;min-width:100px;"><a-input v-model="editingRow.account" size="small" /></div>
                    <div style="flex:1;min-width:100px;"><a-input v-model="editingRow.password" size="small" /></div>
                    <div style="flex:1.5;min-width:150px;"><a-input v-model="editingRow.course" size="small" /></div>
                    <div style="display:flex;flex:0 0 120px;gap:4px;justify-content:center;">
                      <a-button type="primary" size="small" @click="saveEditRow(idx)">保存</a-button>
                      <a-button size="small" @click="cancelEditRow">取消</a-button>
                    </div>
                  </template>
                  <template v-else>
                    <div style="flex:1;min-width:100px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" :title="row.school">{{ row.school }}</div>
                    <div style="flex:1;min-width:100px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" :title="row.account">{{ row.account }}</div>
                    <div style="flex:1;min-width:100px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" :title="row.password">{{ row.password }}</div>
                    <div style="flex:1.5;min-width:150px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" :title="row.course">{{ row.course }}</div>
                    <div style="display:flex;flex:0 0 120px;gap:4px;justify-content:center;">
                      <a-button type="text" size="small" @click="editRow(idx)">编辑</a-button>
                      <a-button type="text" status="danger" size="small" @click="removeRow(idx)">删除</a-button>
                    </div>
                  </template>
                </div>
              </div>
              <div style="padding:8px 10px;font-size:13px;color:var(--color-text-2);">
                <a-pagination v-model:current="previewPage" :total="parsedRows.length" :page-size="previewPageSize" simple show-total @change="cancelEditRow" />
              </div>
            </div>
          </template>

          <div style="display:flex;flex-wrap:wrap;gap:8px;align-items:center;justify-content:center;margin-top:12px;">
            <a-button type="primary" :loading="submitting" @click="doMatchOrder">提交匹配任务</a-button>
            <a-button :disabled="submitting" @click="doClear">清空输入</a-button>
          </div>
          <a-alert v-if="submitError" type="warning" class="match-job-alert">{{ submitError }}</a-alert>
        </div>
      </div>

      <section class="match-job-panel" aria-labelledby="match-job-heading">
        <div class="match-job-toolbar">
          <h2 id="match-job-heading">匹配任务</h2>
          <div class="match-job-controls">
            <a-select
              :model-value="selectedJobId || undefined"
              :loading="listLoading"
              class="match-job-select"
              :style="{ width: 'min(320px, 100%)' }"
              aria-label="选择最近的匹配任务"
              placeholder="最近 20 个任务"
              @change="handleSelectJob"
            >
              <a-option v-for="item in jobs" :key="item.jobId" :value="item.jobId">{{ taskLabel(item) }}</a-option>
            </a-select>
            <a-button :loading="listLoading" @click="refreshTaskList">刷新任务</a-button>
          </div>
        </div>
        <a-alert v-if="listError" type="warning" class="match-job-alert">{{ listError }}</a-alert>
        <template v-if="job">
          <div class="match-job-summary">
            <div class="match-job-status" role="status" aria-live="polite" aria-atomic="true">
              <a-tag :color="jobTagColor">{{ matchJobStatusLabels[job.status] }}</a-tag>
              <span>已处理 {{ job.processed }} / {{ job.total }} 条</span>
              <span>成功 {{ job.successCnt }} 条</span>
              <span>失败 {{ job.failedCnt }} 条</span>
            </div>
            <span>已扣费用 {{ job.totalCost }}</span>
          </div>
          <a-progress :percent="progress" :show-text="false" aria-label="匹配任务处理进度" />
          <p class="match-job-description">{{ jobDescription }}</p>
          <div class="match-job-meta">
            <span>任务编号：{{ job.jobId }}</span>
            <a-button v-if="canRetry" type="primary" :loading="retrying" @click="handleRetryJob">{{ job.status === 'paused' ? '继续处理剩余订单' : '仅重试失败项' }}</a-button>
          </div>
          <a-alert v-if="retryError" type="warning" class="match-job-alert">{{ retryError }}</a-alert>
        </template>
        <a-alert v-if="queryError" type="warning" class="match-job-alert">
          {{ queryError }}
          <template #action><a-button size="small" :loading="resultLoading" @click="refreshJob">立即刷新</a-button></template>
        </a-alert>
        <div v-if="selectedJobId" class="gi-result-panel match-job-results">
          <div class="match-job-filter">
            <a-radio-group :model-value="resultStatus" type="button" size="small" aria-label="筛选处理结果" @change="changeResultStatus">
              <a-radio value="">全部</a-radio>
              <a-radio value="failed">只看失败</a-radio>
            </a-radio-group>
          </div>
          <a-table
            :columns="matchColumns"
            :data="matchResults"
            :loading="resultLoading && matchResults.length === 0"
            :pagination="false"
            :scroll="{ x: 960, y: 360 }"
            row-key="index"
            size="small"
          >
            <template #empty>{{ resultStatus === 'failed' ? '暂无失败记录' : '暂无记录' }}</template>
            <template #index="{ record }">{{ record.index + 1 }}</template>
            <template #status="{ record }">
              <a-tag v-if="record.status === 'success'" color="green">成功</a-tag>
              <a-tag v-else-if="record.status === 'failed'" color="red">失败</a-tag>
              <a-tag v-else color="gray">等待处理</a-tag>
            </template>
            <template #inputCourse="{ record }">
              <div style="max-width:150px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" :title="record.inputCourse">
                {{ record.inputCourse }}
              </div>
            </template>
            <template #matchedCourse="{ record }">
              <div style="max-width:200px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" :title="record.matchedCourse">
                {{ record.matchedCourse }}
              </div>
            </template>
            <template #similarity="{ record }">
              <span v-if="record.matchedCourse">
                {{ record.similarity }}%
              </span>
              <span v-else>—</span>
            </template>
          </a-table>
          <div class="match-job-pagination">
            <a-pagination
              :current="resultPage"
              :page-size="resultPageSize"
              :total="resultTotal"
              :page-size-options="[50, 100]"
              show-total
              show-page-size
              @change="changeResultPage"
              @page-size-change="changeResultPageSize"
            />
          </div>
        </div>
      </section>
    </div>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { MatchJob } from '@/apis/order/match-job'
import { Message } from '@arco-design/web-vue'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useDictStore, useUserStore } from '@/stores'
import http from '@/utils/http'
import { sanitizeHtml } from '@/utils/sanitizeHtml'
import { matchJobStatusLabels, useMatchJobs } from './useMatchJobs'

defineOptions({ name: 'OrderMatchSubmit' })

// Product type used for indexing (normalized)
type Product = {
  id: string
  cid?: string | number
  name: string
  is_pledge?: boolean
  fenlei?: string
  price?: string
  content?: string
  remarks?: string
  description?: string
  detailLoaded?: boolean
  sort?: number
  nameLower: string
  [k: string]: any
}

const FAV_KEY = 'fav-1'
const userStore = useUserStore()
const {
  jobs,
  job,
  selectedJobId,
  results: matchResults,
  resultTotal,
  resultStatus,
  page: resultPage,
  pageSize: resultPageSize,
  loading: resultLoading,
  listLoading,
  submitting,
  retrying,
  queryError,
  listError,
  submitError,
  retryError,
  progress,
  canRetry,
  loadRecent,
  refresh: refreshJob,
  selectJob,
  submit,
  retry,
  changePage: changeResultPage,
  changePageSize: changeResultPageSize,
  changeResultStatus
} = useMatchJobs(() => userStore.uid)

const jobTagColor = computed(() => ({ queued: 'gray', running: 'blue', completed: 'green', paused: 'orange', failed: 'red' })[job.value?.status || 'queued'])
const jobDescription = computed(() => {
  if (!job.value) return ''
  if (job.value.status === 'paused') return job.value.message || '任务已暂停。请处理提示的问题后，继续剩余订单。'
  if (job.value.status === 'completed' || job.value.status === 'failed') return job.value.message || '处理已结束，可查看每条结果。失败项可单独重试。'
  return job.value.message || '后台正在查课并创建订单，可离开页面稍后回来查看。'
})

function taskLabel(item: MatchJob) {
  const created = new Date(item.createdAt)
  const date = Number.isNaN(created.getTime()) ? '' : created.toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
  return `${date} · ${item.total} 条 · ${matchJobStatusLabels[item.status]}`
}

function handleSelectJob(value: unknown) {
  if (typeof value === 'string') selectJob(value)
}

function refreshTaskList() {
  void loadRecent(true)
  void refreshJob()
}

async function handleRetryJob() {
  if (await retry()) Message.info('任务已重新排队，已成功的订单不会重复处理')
}

// Category & product state
const categories = ref<Array<{ id: string, name: string, sort?: number }>>([])
const favCategories = ref([{ id: FAV_KEY, name: '收藏商品' }])
const selectedCategoryId = ref<string>('all')

// inputs / ordering
const inputs = ref<string>('')

// 手动/文件模式
const mode = ref<'manual' | 'file'>('manual')
const manualLineCount = computed(() => (inputs.value || '').toString().split(/\r?\n/).map((s) => s.trim()).filter(Boolean).length)
const AUTO_RECOGNIZE_SCHOOL = '自动识别'

// 文件导入相关
const selectedFileName = ref<string>('')
const parsedRows = ref<Array<{ school: string, account: string, password: string, course: string }>>([])
const previewPage = ref(1)
const previewPageSize = 50
const previewRows = computed(() => {
  const offset = (previewPage.value - 1) * previewPageSize
  return parsedRows.value.slice(offset, offset + previewPageSize).map((row, index) => ({ row, index: offset + index }))
})
const editingIndex = ref<number>(-1)
const editingRow = ref({ school: '', account: '', password: '', course: '' })

// product storage & indexes
const allProducts = ref<Product[]>([])
const productById = ref(new Map<string, Product>())
const productsByCategory = ref(new Map<string, Product[]>())

// 匹配结果表格列
const matchColumns = [
  { title: '序号', dataIndex: 'index', slotName: 'index', width: 60 },
  { title: '学校', dataIndex: 'school', width: 120 },
  { title: '账号', dataIndex: 'account', width: 100 },
  { title: '输入课程', dataIndex: 'inputCourse', slotName: 'inputCourse' },
  { title: '匹配课程', dataIndex: 'matchedCourse', slotName: 'matchedCourse' },
  { title: '相似度', dataIndex: 'similarity', slotName: 'similarity', width: 80 },
  { title: '状态', dataIndex: 'status', slotName: 'status', width: 80 },
  { title: '处理结果 / 失败原因', dataIndex: 'msg', width: 240 }
]

// ---- favorites (Set + localStorage) ----

const favSet = ref<Set<string>>(new Set())

function isFav(id: string | number) {
  return favSet.value.has(String(id))
}
async function toggleFav(id: string | number) {
  const key = String(id)
  const next = new Set(favSet.value)
  const willFav = !next.has(key)
  if (willFav) next.add(key)
  else next.delete(key)
  favSet.value = next
  try {
    if (willFav) {
      await http.post('/order/favorites', { cid: key })
    } else {
      await http.request({ method: 'DELETE', url: `/order/favorites/${encodeURIComponent(key)}` })
    }
  } catch {
    const rollback = new Set(favSet.value)
    if (willFav) rollback.delete(key)
    else rollback.add(key)
    favSet.value = rollback
  }
}

// ---- derived lists ----
const favoriteProducts = computed<Product[]>(() => {
  const list: Product[] = []
  for (const id of favSet.value) {
    const p = productById.value.get(id)
    if (p) list.push(p)
  }
  list.sort((a, b) => (a.sort ?? 0) - (b.sort ?? 0))
  return list
})

const visibleProducts = computed<Product[]>(() => {
  const key = String(selectedCategoryId.value)
  if (key === 'all') return allProducts.value
  if (key === FAV_KEY) return favoriteProducts.value
  return productsByCategory.value.get(key) ?? []
})

function buildProductIndex(list: Product[]) {
  const byId = new Map<string, Product>()
  const byCat = new Map<string, Product[]>()
  for (const p of list) {
    byId.set(p.id, p)
    const cat = p.fenlei ?? ''
    const arr = byCat.get(cat)
    if (arr) {
      arr.push(p)
    } else {
      byCat.set(cat, [p])
    }
  }
  for (const arr of byCat.values()) {
    arr.sort((a, b) => (a.sort ?? 0) - (b.sort ?? 0))
  }
  productById.value = byId
  productsByCategory.value = byCat
}

// single-select searchable input state (Arco)
const selectedFromAuto = ref<string>('')
const selectSearch = ref('')
const selectSearchDebounced = ref('')
let searchTimer: any = null
let productDetailRequestSeq = 0

// unit label (default '元'), prefer value from dict store if available
const unitLabel = ref('元')
const dictStore = useDictStore()

// update unitLabel from dict store when available
watch(
  () => dictStore.dictData,
  () => {
    try {
      const hb = dictStore.getDictOptions('hb_name')
      if (Array.isArray(hb) && hb.length > 0) {
        unitLabel.value = String(hb[0].value || hb[0].label || unitLabel.value)
      }
    } catch {
      // ignore
    }
  },
  { immediate: true, deep: true }
)

const filteredProductOptions = computed(() => {
  const q = (selectSearchDebounced.value || '').toString().trim().toLowerCase()
  const items = visibleProducts.value || []
  if (!q) {
    return items.slice(0, 200).map((p) => ({
      label: p.price ? `${p.name}（${p.price}${unitLabel.value}）` : p.name,
      value: p.id,
      price: p.price,
      rawName: p.name,
      isPledge: !!p.is_pledge
    }))
  }
  const out: any[] = []
  for (const p of items) {
    if (p.nameLower.includes(q) || String(p.id).includes(q)) {
      out.push({
        label: p.price ? `${p.name}（¥${p.price}）` : p.name,
        value: p.id,
        price: p.price,
        rawName: p.name,
        isPledge: !!p.is_pledge
      })
      if (out.length >= 300) break
    }
  }
  return out
})

function onSelectSearch(val: string) {
  selectSearch.value = val
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    selectSearchDebounced.value = val
  }, 120)
}

// adapt virtual list height to data size so dropdown doesn't look huge when few items
const virtualListProps = computed(() => {
  const listLength = filteredProductOptions.value.length

  if (listLength < 30) {
    return undefined
  }

  return {
    estimatedSize: 40,
    buffer: 10
  }
})

function onPopupVisibleChange(visible: boolean) {
  if (!visible) {
    selectSearch.value = ''
    selectSearchDebounced.value = ''
  }
}

// selected product (use map for O(1) lookup)
const selectedProduct = computed(() => {
  const id = selectedFromAuto.value
  return id ? productById.value.get(String(id)) ?? null : null
})
const selectedProductContent = computed(() => {
  const prod: any = selectedProduct.value
  if (!prod) return ''
  const raw = prod.content ?? prod.remarks ?? prod.description ?? ''
  // 数据库换行格式不统一：<br>+\n、\n+<br>、只有 <br>、只有 \n 都存在。
  // v-html 渲染 <br>，CSS white-space: pre-wrap 又渲染 \n，二者并存会产生空白行。
  // 把任意连续的 <br> 与换行符合并为单个 \n，统一交给 pre-wrap 渲染。
  return raw.replace(/(?:\r?\n|<br\s*\/?>)+/gi, '\n')
})

async function loadSelectedProductDetail(id: string) {
  const prod = productById.value.get(id)
  if (!prod || prod.detailLoaded) return

  const requestSeq = ++productDetailRequestSeq
  try {
    const cid = String(prod.cid ?? prod.id)
    const res: any = await http.get('/order/product/detail', { cid })
    if (requestSeq !== productDetailRequestSeq || selectedFromAuto.value !== id) return

    const detail = res?.data ?? {}
    const nextProduct: Product = {
      ...prod,
      content: detail.content ?? '',
      remarks: detail.remarks ?? '',
      detailLoaded: true
    }
    productById.value.set(id, nextProduct)
    allProducts.value = allProducts.value.map((item) => item.id === id ? nextProduct : item)
    const catKey = String(nextProduct.fenlei ?? '')
    if (productsByCategory.value.has(catKey)) {
      productsByCategory.value.set(
        catKey,
        (productsByCategory.value.get(catKey) ?? []).map((item) => item.id === id ? nextProduct : item)
      )
    }
  } catch (e: unknown) {
    console.error('加载商品详情失败', e)
  }
}

watch(selectedFromAuto, (id) => {
  productDetailRequestSeq += 1
  if (id) void loadSelectedProductDetail(String(id))
})

// 分类数据缓存（1小时）
const CATEGORIES_CACHE_KEY = 'gi_order_categories_cache'
const CATEGORIES_CACHE_TTL = 3600000 // 1小时 = 3600000ms

interface CategoriesCache {
  data: Array<{ id: string, name: string, sort?: number }>
  timestamp: number
}

function getCachedCategories(): Array<{ id: string, name: string, sort?: number }> {
  try {
    const raw = localStorage.getItem(CATEGORIES_CACHE_KEY)
    if (!raw) return []
    const cache: CategoriesCache = JSON.parse(raw)
    if (Date.now() - cache.timestamp < CATEGORIES_CACHE_TTL) {
      return cache.data
    }
    localStorage.removeItem(CATEGORIES_CACHE_KEY)
  } catch {
    localStorage.removeItem(CATEGORIES_CACHE_KEY)
  }
  return []
}

function setCachedCategories(data: Array<{ id: string, name: string, sort?: number }>) {
  try {
    const cache: CategoriesCache = { data, timestamp: Date.now() }
    localStorage.setItem(CATEGORIES_CACHE_KEY, JSON.stringify(cache))
  } catch {
    // 存储失败时静默忽略
  }
}

async function fetchCategories() {
  // 优先从缓存读取
  const cached = getCachedCategories()
  if (cached.length > 0) {
    return cached
  }
  try {
    const res = await http.get('/order/categories')
    const body = res?.data ?? res
    if (body && typeof body === 'object') {
      if (typeof body.success !== 'undefined') {
        if (body.success && Array.isArray(body.data)) {
          setCachedCategories(body.data)
          return body.data
        }
        return []
      }
      if (Array.isArray(body)) {
        setCachedCategories(body)
        return body
      }
    }
    return []
  } catch {
    return []
  }
}

async function fetchProducts(categoryId: string | number) {
  try {
    const url = `/order/products?categoryId=${encodeURIComponent(String(categoryId))}`
    const res = await http.get(url)
    const body = res?.data ?? res
    if (body && typeof body === 'object') {
      if (typeof body.success !== 'undefined') {
        if (body.success && Array.isArray(body.data)) {
          return body.data
        }
        return []
      }
      if (Array.isArray(body)) return body
    }
    return []
  } catch {
    return []
  }
}

// 解析输入行
function parseInputLine(line: string): { school: string, account: string, password: string, course: string } {
  const str = mergeSpaces(line)
  const parts = str.split(' ')
  let school = ''
  let account = ''
  let password = ''
  let course = ''

  if (parts.length >= 4) {
    // 四个及以上部分：学校 账号 密码 课程名
    school = parts[0]
    account = parts[1]
    password = parts[2]
    course = parts.slice(3).join(' ')
  } else if (parts.length >= 3) {
    // 三个部分：账号 密码 课程名，学校自动识别
    school = AUTO_RECOGNIZE_SCHOOL
    account = parts[0]
    password = parts[1]
    course = parts.slice(2).join(' ')
  } else if (parts.length >= 2) {
    school = AUTO_RECOGNIZE_SCHOOL
    account = parts[0]
    password = parts[1]
  }

  return { school: school.trim(), account: account.trim(), password: password.trim(), course: course.trim() }
}

function mergeSpaces(s: string): string {
  return s.replace(/\s+/g, ' ')
}

function normalizeImportCell(value: unknown) {
  return String(value ?? '').trim()
}

function parseImportRow(row: unknown, mode: 'auto' | 'withSchool' | 'withoutSchool') {
  if (!Array.isArray(row)) return null
  const cells = row.map(normalizeImportCell)
  if (!cells.some(Boolean)) return null

  if (mode === 'withSchool' || (mode === 'auto' && cells.length >= 4)) {
    return {
      school: cells[0] || AUTO_RECOGNIZE_SCHOOL,
      account: cells[1] || '',
      password: cells[2] || '',
      course: cells.slice(3).join(' ').trim()
    }
  }

  return {
    school: AUTO_RECOGNIZE_SCHOOL,
    account: cells[0] || '',
    password: cells[1] || '',
    course: cells.slice(2).join(' ').trim()
  }
}

// load categories on mount
onMounted(async () => {
  try {
    const cats = await fetchCategories()
    categories.value = Array.isArray(cats) ? cats.sort((a: any, b: any) => (a.sort ?? 0) - (b.sort ?? 0)) : []
    const list = await fetchProducts('all')
    const normalized: Product[] = (Array.isArray(list) ? list : []).map((x: any) => {
      const name = String(x?.name ?? '')
      const uniqueId = String(x?.cid ?? x?.id ?? '')
      return {
        ...x,
        id: uniqueId,
        fenlei: x?.fenlei == null ? '' : String(x.fenlei),
        name,
        nameLower: name.toLowerCase(),
        price: x?.price == null ? '' : String(x.price)
      }
    })
    allProducts.value = normalized
    buildProductIndex(normalized)
    try {
      const favRaw = await http.get('/order/favorites/cids')
      const favBody = favRaw?.data ?? favRaw
      const arr: any[] = Array.isArray(favBody) ? favBody : (Array.isArray(favBody?.data) ? favBody.data : [])
      favSet.value = new Set((arr || []).map((v: any) => String(v)))
    } catch {
      // ignore
    }
  } catch {
    // ignore
  }
})

async function loadProducts(categoryId: string | number) {
  if (String(categoryId) === 'all') {
    return
  }
  const key = String(categoryId)
  if (productsByCategory.value.has(key)) return
  const slice = allProducts.value.filter((p) => String(p.fenlei) === key)
  productsByCategory.value.set(key, slice)
}

// ---- 文件导入相关函数 ----
function triggerFileInput() {
  const el = document.getElementById('matchFileInput') as HTMLInputElement | null
  if (el) el.click()
}

function handleFileChange(e: Event) {
  const target = e.target as HTMLInputElement
  const files = target?.files
  if (files && files.length > 0) {
    selectedFileName.value = files[0].name || ''
    importFile(files[0])
  }
  if (target) target.value = ''
}

async function importFile(file: File) {
  mode.value = 'file'
  try {
    const XLSX = await import('xlsx')
    const reader = new FileReader()
    reader.onload = (ev: ProgressEvent<FileReader>) => {
      try {
        const data = ev.target?.result
        if (!data) return
        const arr = new Uint8Array(data as ArrayBuffer)
        const workbook = (XLSX as any).read(arr, { type: 'array' })
        const firstSheetName = workbook.SheetNames[0]
        const worksheet = workbook.Sheets[firstSheetName]
        const json = (XLSX as any).utils.sheet_to_json(worksheet, { header: 1 }) as unknown[]
        const header = Array.isArray(json[0]) ? json[0].map(normalizeImportCell) : []
        const firstHeaderCell = (header[0] || '').toLowerCase()
        const columnMode = firstHeaderCell.includes('学校') || firstHeaderCell.includes('school')
          ? 'withSchool'
          : firstHeaderCell.includes('账号') || firstHeaderCell.includes('账户') || firstHeaderCell.includes('user') || firstHeaderCell.includes('account')
            ? 'withoutSchool'
            : 'auto'
        const parsed: any[] = []
        for (let i = 1; i < json.length; i++) {
          const draft = parseImportRow(json[i], columnMode)
          if (draft && draft.account && draft.password && draft.course) {
            parsed.push(draft)
          }
        }
        parsedRows.value = []
        nextTick(() => {
          parsedRows.value = parsed
          previewPage.value = 1
          selectedFileName.value = file.name || ''
          Message.success(`解析成功！共 ${parsed.length} 条数据`)
        })
      } catch {
        Message.error('解析出错，请重试')
      }
    }
    reader.readAsArrayBuffer(file)
  } catch {
    Message.error('无法加载解析库：xlsx')
  }
}

function editRow(idx: number) {
  editingIndex.value = idx
  editingRow.value = { ...parsedRows.value[idx] }
}

function saveEditRow(idx: number) {
  if (!editingRow.value.account || !String(editingRow.value.account).trim()) {
    Message.warning('账号不能为空')
    return
  }
  parsedRows.value.splice(idx, 1, { ...editingRow.value })
  editingIndex.value = -1
  editingRow.value = { school: '', account: '', password: '', course: '' }
  Message.success('已保存')
}

function cancelEditRow() {
  editingIndex.value = -1
  editingRow.value = { school: '', account: '', password: '', course: '' }
}

function removeRow(idx: number) {
  parsedRows.value.splice(idx, 1)
  previewPage.value = Math.min(previewPage.value, Math.max(1, Math.ceil(parsedRows.value.length / previewPageSize)))
  cancelEditRow()
}

function clearParsed() {
  parsedRows.value = []
  previewPage.value = 1
  cancelEditRow()
  selectedFileName.value = ''
  Message.info('已清空解析结果')
}

// 匹配下单主流程
async function doMatchOrder() {
  if (submitting.value) return
  const rows = mode.value === 'manual'
    ? (inputs.value || '').split(/\r?\n/).map((line) => line.trim()).filter(Boolean).map(parseInputLine)
    : parsedRows.value.map((row) => ({ ...row }))
  if (!selectedFromAuto.value || rows.length === 0) {
    return Message.warning('请选择商品并填写查询信息，商品和查询信息均不能为空')
  }
  if (rows.length > 20000) return Message.warning('每个任务最多提交 20000 条，请拆分文件后提交')
  const invalidIndex = rows.findIndex((row) => !row.account || !row.password || !row.course)
  if (invalidIndex >= 0) return Message.warning(`第 ${invalidIndex + 1} 条资料不完整，请填写账号、密码和课程`)
  const product = productById.value.get(String(selectedFromAuto.value))
  const cid = Number(product?.cid ?? product?.id ?? selectedFromAuto.value)
  if (!Number.isSafeInteger(cid) || cid <= 0) return Message.warning('商品信息无效，请重新选择')
  const accepted = await submit(cid, rows)
  if (accepted) {
    Message.info('任务已接收，请在下方查看下单进度和结果')
  }
}

function doClear() {
  inputs.value = ''
  selectedFromAuto.value = ''
  submitError.value = ''
  // 清空文件导入相关数据
  selectedFileName.value = ''
  parsedRows.value = []
  previewPage.value = 1
  editingIndex.value = -1
  editingRow.value = { school: '', account: '', password: '', course: '' }
}

watch(() => userStore.uid, doClear)

async function onCategoryChange(val: any) {
  const key = String(val)
  selectedCategoryId.value = key
  await loadProducts(key)

  if (selectedFromAuto.value) {
    const prod = productById.value.get(String(selectedFromAuto.value))
    if (!prod) {
      selectedFromAuto.value = ''
    } else if (key !== 'all' && key !== FAV_KEY && String(prod.fenlei) !== key) {
      selectedFromAuto.value = ''
    } else if (key === FAV_KEY && !isFav(prod.id)) {
      selectedFromAuto.value = ''
    }
  }
}
</script>

<style lang="scss" scoped>
.match-job-panel {
  padding: 12px 16px;
  margin-bottom: 16px;
  color: var(--color-text-1);
  background: var(--color-fill-1);
  border-radius: 6px;
}

.match-job-toolbar,
.match-job-summary,
.match-job-controls,
.match-job-status,
.match-job-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.match-job-toolbar,
.match-job-summary,
.match-job-meta {
  justify-content: space-between;
}

.match-job-toolbar {
  margin-bottom: 12px;

  h2 {
    margin: 0;
    font-family: inherit;
    font-size: 14px;
    font-weight: 600;
    line-height: 22px;
  }
}

.match-job-controls {
  flex: 1;
  justify-content: flex-end;
  min-width: 0;
}

.match-job-select {
  width: 320px;
  max-width: 100%;
}

.match-job-summary {
  margin-bottom: 8px;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}

.match-job-description {
  margin: 8px 0 0;
  font-size: 13px;
  line-height: 1.6;
  color: var(--color-text-2);
}

.match-job-meta {
  margin-top: 8px;
  font-size: 13px;
  color: var(--color-text-2);
  overflow-wrap: anywhere;
}

.match-job-alert {
  margin-top: 12px;
}

.match-job-results {
  margin-top: 12px;
}

.match-job-filter {
  display: flex;
  flex-wrap: wrap;
  margin-bottom: 8px;
}

.match-job-pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 8px;
  overflow-x: auto;
}

@media (width <= 600px) {
  .match-job-toolbar {
    align-items: flex-start;
  }

  .match-job-controls {
    flex-basis: 100%;
    justify-content: flex-start;
  }

  .match-job-select {
    flex: 1;
    min-width: 0;
  }

  .match-job-pagination {
    justify-content: flex-start;
  }
}

@media (prefers-reduced-motion: reduce) {
  .match-job-panel :deep(.arco-progress-line-bar) {
    transition: none;
  }
}

/* Top panel and result panel use theme variables instead of hard-coded white */
.gi-order-top-panel {
  color: var(--color-text-1, #222);
  background: var(--color-fill-1, #fff);
}

.gi-result-header {
  background: transparent;
}

.gi-result-panel {
  background: var(--color-fill-1, #fff);
}

.gi-radio-btn {
  display: inline-flex;
  gap: 8px;
  align-items: center;
  padding: 8px 4px;
  cursor: pointer;
  background: var(--color-fill-1, #fff);
  border: 1px solid var(--color-border, #e9eef6);
  border-radius: 4px;
  box-shadow: none;
  transition: background 120ms ease, border-color 120ms ease;
}

.gi-radio-btn--active {
  color: rgb(var(--primary-6));
  border-color: rgb(var(--primary-6));
  box-shadow: none;
}

.gi-radio-btn--active :deep(.arco-radio-label) {
  color: rgb(var(--primary-6));
}

/* Dark mode adjustments */
:root[arco-theme='dark'] .gi-order-top-panel,
body[arco-theme='dark'] .gi-order-top-panel {
  color: var(--color-text-1, #e6e6e6);
  background: var(--color-fill-2, #141418);
}

:root[arco-theme='dark'] .gi-result-panel,
body[arco-theme='dark'] .gi-result-panel {
  color: var(--color-text-1, #e6e6e6);
  background: var(--color-fill-2, #141418);
  border-color: rgb(255 255 255 / 6%);
}

body[arco-theme='dark'] .gi-order-top-panel :deep(.arco-input),
body[arco-theme='dark'] .gi-order-top-panel :deep(.arco-select),
body[arco-theme='dark'] .gi-order-top-panel :deep(.arco-textarea) {
  color: var(--color-text-1, #e6e6e6);
  background: var(--color-fill-3, #0f0f0f);
  border-color: rgb(255 255 255 / 6%);
}

body[arco-theme='dark'] .gi-result-panel :deep(.arco-radio .arco-radio-inner) {
  border-color: rgb(255 255 255 / 12%);
}

body[arco-theme='dark'] .gi-result-panel :deep(.arco-radio-checked .arco-radio-inner) {
  background: var(--color-primary, #1890ff);
  border-color: var(--color-primary, #1890ff);
  box-shadow: none;
}

/* course id highlight */
.gi-course-id {
  margin-left: 8px;
  font-weight: 600;
  color: var(--color-danger, #ff4d4f);
}

/* Ensure page can scroll when content exceeds viewport */
.gi-order-wrapper {
  box-sizing: border-box;
  max-height: calc(100vh - 120px);
  padding-bottom: 24px;
  overflow: auto;
}

/* product description styling */
.gi-product-content {
  padding: 12px;
  margin-top: 6px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--color-text-2, #666);
  white-space: pre-wrap;
  background: var(--color-fill-2, #fafafa);
  border: 1px solid var(--color-border, rgb(0 0 0 / 6%));
  border-radius: 6px;
}

.gi-product-content p {
  margin: 0 0 10px;
}

.gi-help-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  margin-left: 4px;
  font-size: 12px;
  color: var(--color-text-2, #666);
  cursor: default;
  background: rgb(0 0 0 / 6%);
  border-radius: 50%;
}

/* price color for product options */
.gi-price {
  color: rgb(var(--primary-6));
}

/* 选项样式 */
.my-select-option {
  display: flex;
  gap: 8px;
  align-items: center;
  width: 100%;

  &__name {
    flex: 1;
    min-width: 0;
    overflow-x: auto;
    white-space: nowrap;
    transition: color 0.2s;
  }

  &:hover &__name {
    color: rgb(var(--primary-6));
  }

  &--active &__name {
    font-weight: 600;
    color: rgb(var(--primary-6));
  }
}

/* 黑金尊贵风徽章 */
.gi-badge-gold {
  display: inline-block;
  padding: 1px 6px;
  margin-right: 6px;
  font-size: 12px;
  font-weight: bold;
  line-height: 1.4;
  vertical-align: middle;
  color: #fff;
  text-shadow: 0 1px 1px rgb(0 0 0 / 10%);
  background: linear-gradient(135deg, #F9D423 0%, #FF4E50 100%);
  border-radius: 4px;
  box-shadow: 0 2px 4px rgb(255 78 80 / 20%);
}
</style>
