<template>
  <GiPageLayout margin>
    <div class="gi-order-wrapper">
      <div class="gi-order-top-panel" style="padding:16px;margin:16px 0;border-radius:8px;box-shadow:0 1px 6px rgb(0 0 0 / 4%);">
        <div style="margin-bottom:12px;" :class="{ 'mobile-section': isMobile }">
          <div class="section-title">选择商品</div>
          <a-select
            v-model="selectedFromAuto"
            filterable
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
                <div class="my-select-option__name">
                  <span v-if="data.isPledge" class="gi-badge-gold">密价</span>
                  <span>{{ data.rawName }}</span>
                </div>
                <div class="gi-price">
                  {{ data.price ? (data.price + unitLabel) : '-' }}
                </div>
              </div>
            </template>
          </a-select>
          <div v-if="selectedProductContent" style="margin-top:8px;">
            <div class="section-subtitle">商品说明</div>
            <div class="gi-product-content" v-html="sanitizeHtml(selectedProductContent)"></div>
          </div>
        </div>

        <div style="margin-top:8px;">
          <div class="info-header" :class="{ 'mobile-section': isMobile }" style="margin-bottom:8px;">
            <div class="section-title">填写信息</div>
            <div class="section-action">
              <a-radio-group v-model="mode" size="medium">
                <a-radio value="manual">手动输入</a-radio>
                <a-radio value="file">文件导入</a-radio>
              </a-radio-group>
            </div>
          </div>

          <template v-if="mode === 'manual'">
            <a-textarea v-model="inputs" placeholder="一行一条：账号 密码 课程 或 学校 账号 密码 课程（用空格分隔）" :auto-size="{ minRows: 6, maxRows: 12 }" />
            <div class="pl-help" style="margin-top:6px;">已填写 {{ lineCount }} 条；三段格式会自动将学校写为“自动识别”</div>
          </template>

          <template v-else>
            <div class="pl-file-row">
              <input id="excelInput" type="file" accept=".xlsx,.xls,.csv" style="display:none" @change="handleFileChange" />
              <a-button type="primary" @click="triggerFileInput">选择文件</a-button>
              <a-button @click="downloadTemplate">下载模板</a-button>
              <span v-if="selectedFileName" class="pl-file-name">{{ selectedFileName }}</span>
              <a-button v-if="parsedRows && parsedRows.length > 0" type="text" @click="clearParsed">清空解析</a-button>
            </div>
            <div class="pl-help" style="margin-top:6px;">
              请使用模板（第一行为表头：账号, 密码, 课程；或 学校, 账号, 密码, 课程）。三列表会自动将学校写为“自动识别”，文件仅在浏览器解析，不会上传服务器。
            </div>

            <div v-if="parsedRows && parsedRows.length > 0" style="margin-top:8px;">
              <div class="section-title">解析预览</div>
              <div ref="parseListRef" class="pl-parse-list pl-virtual-list" @scroll="onVirtualScroll">
                <div :style="{ height: `${totalHeight}px`, position: 'relative' }">
                  <div :style="{ transform: `translateY(${topOffset}px)` }">
                    <div v-for="record in virtualItems" :key="record._uid" class="pl-virtual-row">
                      <template v-if="editingId === record._uid">
                        <div class="pl-col pl-col-school">
                          <a-input v-model="editingRow.school" size="small" />
                        </div>
                        <div class="pl-col pl-col-account">
                          <a-input v-model="editingRow.account" size="small" />
                        </div>
                        <div class="pl-col pl-col-password">
                          <a-input v-model="editingRow.password" size="small" />
                        </div>
                        <div class="pl-col pl-col-course">
                          <a-input v-model="editingRow.course" size="small" />
                        </div>
                        <div class="pl-col pl-col-actions">
                          <a-button type="primary" size="small" @click="saveEditRow(record)">保存</a-button>
                          <a-button size="small" @click="cancelEditRow">取消</a-button>
                        </div>
                      </template>
                      <template v-else>
                        <div class="pl-col pl-col-school">{{ record.school }}</div>
                        <div class="pl-col pl-col-account">{{ record.account }}</div>
                        <div class="pl-col pl-col-password">{{ record.password }}</div>
                        <div class="pl-col pl-col-course">{{ record.course }}</div>
                        <div class="pl-col pl-col-actions">
                          <a-button type="text" @click="editRow(record)">编辑</a-button>
                          <a-button type="text" status="danger" @click="removeRow(record)">删除</a-button>
                        </div>
                      </template>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </template>

          <div style="display:flex;flex-wrap:wrap;gap:8px;align-items:center;justify-content:center;margin-top:12px;">
            <a-button type="primary" :loading="ordering" @click="doOrder">提交</a-button>
            <a-button @click="doClear">清空</a-button>
          </div>
        </div>
      </div>
    </div>
  </GiPageLayout>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import { useDictStore } from '@/stores'
import http from '@/utils/http'
import { sanitizeHtml } from '@/utils/sanitizeHtml'

defineOptions({ name: 'OrderNoCourseSubmit' })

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

// unit label (default '元'), prefer value from dict store if available
const unitLabel = ref('元')
const dictStore = useDictStore()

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

const allProducts = ref<Product[]>([])
const productById = ref(new Map<string, Product>())
const productsByCategory = ref(new Map<string, Product[]>())

function buildProductIndex(list: Product[]) {
  const byId = new Map<string, Product>()
  const byCat = new Map<string, Product[]>()
  for (const p of list) {
    byId.set(p.id, p)
    const cat = p.fenlei ?? ''
    const arr = byCat.get(cat)
    if (arr) arr.push(p)
    else byCat.set(cat, [p])
  }
  for (const arr of byCat.values()) {
    arr.sort((a, b) => (a.sort ?? 0) - (b.sort ?? 0))
  }
  productById.value = byId
  productsByCategory.value = byCat
}

const selectedFromAuto = ref<string>('')
const selectSearch = ref('')
const selectSearchDebounced = ref('')
let searchTimer: any = null
let productDetailRequestSeq = 0
const filteredProductOptions = computed(() => {
  const q = (selectSearchDebounced.value || '').toString().trim().toLowerCase()
  const items = allProducts.value || []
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

const virtualListProps = computed(() => ({
  height: Math.min(320, Math.max((filteredProductOptions.value || []).length * 40, 48)),
  estimatedSize: 40
}))

const { isMobile } = useDevice()

function onSelectSearch(val: string) {
  selectSearch.value = val
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    selectSearchDebounced.value = val
  }, 120)
}

function onPopupVisibleChange(visible: boolean) {
  if (!visible) {
    selectSearch.value = ''
    selectSearchDebounced.value = ''
  }
}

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
  } catch (e: unknown) {
    console.error('加载商品详情失败', e)
  }
}

watch(selectedFromAuto, (id) => {
  productDetailRequestSeq += 1
  if (id) void loadSelectedProductDetail(String(id))
})

async function fetchProducts(categoryId: string | number) {
  try {
    // add nochake=1 to request to only fetch products usable for no-course-submit
    const url = `/order/products?categoryId=${encodeURIComponent(String(categoryId))}&nochake=1`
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

// ---- manual/file mode + parsing support ----
const mode = ref<'manual' | 'file'>('manual')
const inputs = ref<string>('')
const lineCount = computed(() => (inputs.value || '').toString().split(/\r?\n/).map((s) => s.trim()).filter(Boolean).length)
const AUTO_RECOGNIZE_SCHOOL = '自动识别'

type ParsedOrderRow = { _uid: string, school: string, account: string, password: string, course: string }
type OrderRowDraft = Omit<ParsedOrderRow, '_uid'>
type ImportColumnMode = 'auto' | 'withSchool' | 'withoutSchool'

function normalizeCell(value: unknown) {
  return String(value ?? '').trim()
}

function createRowUid() {
  return `${Date.now()}-${Math.random().toString(36).substring(2, 9)}`
}

function isCompleteOrderRow(row: OrderRowDraft) {
  return !!(row.account && row.password && row.course)
}

function buildUserinfoLine(row: OrderRowDraft) {
  return [row.school || AUTO_RECOGNIZE_SCHOOL, row.account, row.password, row.course].map(normalizeCell).join(' ')
}

function parseInputLine(line: string): OrderRowDraft | null {
  const parts = line.trim().split(/\s+/).filter(Boolean)
  if (parts.length < 3) return null
  if (parts.length === 3) {
    return {
      school: AUTO_RECOGNIZE_SCHOOL,
      account: cleanStrForInput(parts[0]),
      password: cleanStrForInput(parts[1]),
      course: cleanStrForInput(parts[2])
    }
  }
  return {
    school: cleanStrForInput(parts[0]) || AUTO_RECOGNIZE_SCHOOL,
    account: cleanStrForInput(parts[1]),
    password: cleanStrForInput(parts[2]),
    course: cleanStrForInput(parts.slice(3).join(' '))
  }
}

function parseImportRow(row: unknown, mode: ImportColumnMode = 'auto'): OrderRowDraft | null {
  if (!Array.isArray(row)) return null
  const hasValue = row.some((cell) => normalizeCell(cell) !== '')
  if (!hasValue) return null

  const cells = row.map(normalizeCell)
  if (mode === 'withSchool' || (mode === 'auto' && cells.length >= 4)) {
    return {
      school: cells[0] || AUTO_RECOGNIZE_SCHOOL,
      account: cells[1] || '',
      password: cells[2] || '',
      course: cells.slice(3).join(' ').trim()
    }
  }

  if (mode === 'withoutSchool' || cells.length === 3) {
    return {
      school: AUTO_RECOGNIZE_SCHOOL,
      account: cells[0] || '',
      password: cells[1] || '',
      course: cells.slice(2).join(' ').trim()
    }
  }

  return null
}

function cleanStrForInput(value: string) {
  return value.trim()
}

// 增加 _uid 字段作为唯一标识
const parsedRows = ref<ParsedOrderRow[]>([])
const editingId = ref<string>('') // 替换原有的 editingIndex
const editingRow = ref({ school: '', account: '', password: '', course: '' })
// virtual scroll state
const parseListRef = ref<HTMLElement | null>(null)
const rowHeight = 48
const buffer = 8
const startIndex = ref(0)
const visibleCount = computed(() => {
  const h = parseListRef.value?.clientHeight || 320
  return Math.max(1, Math.ceil(h / rowHeight) + buffer * 2)
})
const totalHeight = computed(() => parsedRows.value.length * rowHeight)
const topOffset = computed(() => startIndex.value * rowHeight)
const virtualItems = computed(() => {
  const s = startIndex.value
  const count = visibleCount.value
  return parsedRows.value.slice(s, s + count)
})
const selectedFileName = ref<string>('')

function triggerFileInput() {
  const el = document.getElementById('excelInput') as HTMLInputElement | null
  if (el) el.click()
}

function downloadTemplate() {
  const link = document.createElement('a')
  link.href = '/uploads/templates/no-course-submit-template.xlsx'
  link.download = '无查下单导入模板.xlsx'
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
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
        const header = Array.isArray(json[0]) ? json[0].map(normalizeCell) : []
        const firstHeaderCell = (header[0] || '').toLowerCase()
        const importColumnMode: ImportColumnMode = firstHeaderCell.includes('学校') || firstHeaderCell.includes('school')
          ? 'withSchool'
          : firstHeaderCell.includes('账号') || firstHeaderCell.includes('账户') || firstHeaderCell.includes('user') || firstHeaderCell.includes('account')
            ? 'withoutSchool'
            : 'auto'
        const parsed: ParsedOrderRow[] = []
        let skipped = 0
        for (let i = 1; i < json.length; i++) {
          const row = json[i]
          const draft = parseImportRow(row, importColumnMode)
          if (draft && isCompleteOrderRow(draft)) {
            parsed.push({
              ...draft,
              _uid: createRowUid()
            })
          } else if (Array.isArray(row) && row.some((cell) => normalizeCell(cell) !== '')) {
            skipped++
          }
        }
        parsedRows.value = []
        startIndex.value = 0
        nextTick(() => {
          parsedRows.value = parsed
          selectedFileName.value = file.name || ''
          Message.success(`解析成功！共 ${parsed.length} 条数据`)
          if (skipped > 0) Message.warning(`已跳过 ${skipped} 行不完整数据`)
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

function onVirtualScroll(e: Event) {
  const el = parseListRef.value || (e.target as HTMLElement)
  if (!el) return
  const scrollTop = el.scrollTop
  const s = Math.max(0, Math.floor(scrollTop / rowHeight) - buffer)
  if (s !== startIndex.value) startIndex.value = s
}

// 所有操作均基于 _uid 进行查找和替换
function editRow(row: any) {
  editingId.value = row._uid
  editingRow.value = { ...row }
}

function saveEditRow(row: any) {
  const idx = parsedRows.value.findIndex((r) => r._uid === row._uid)
  if (idx === -1) return
  const nextRow: OrderRowDraft = {
    school: normalizeCell(editingRow.value.school) || AUTO_RECOGNIZE_SCHOOL,
    account: normalizeCell(editingRow.value.account),
    password: normalizeCell(editingRow.value.password),
    course: normalizeCell(editingRow.value.course)
  }
  if (!isCompleteOrderRow(nextRow)) {
    Message.warning('账号、密码、课程不能为空')
    return
  }
  parsedRows.value.splice(idx, 1, { ...nextRow, _uid: row._uid })
  editingId.value = ''
  editingRow.value = { school: '', account: '', password: '', course: '' }
  Message.success('已保存')
}

function cancelEditRow() {
  editingId.value = ''
  editingRow.value = { school: '', account: '', password: '', course: '' }
}

function removeRow(row: any) {
  const idx = parsedRows.value.findIndex((r) => r._uid === row._uid)
  if (idx !== -1) parsedRows.value.splice(idx, 1)
}

function clearParsed() {
  parsedRows.value = []
  Message.info('已清空解析结果')
}

const ordering = ref(false)

async function doOrder() {
  if (!selectedFromAuto.value) {
    return Message.warning('请先选择商品')
  }
  ordering.value = true
  try {
    let lines: string[] = []
    if (mode.value === 'manual') {
      const arr = (inputs.value || '').toString().split(/\r?\n/).map((s) => s.trim()).filter(Boolean)
      if (!arr.length) {
        Message.warning('请填写下单信息')
        ordering.value = false
        return
      }
      const normalizedRows: OrderRowDraft[] = []
      for (const ln of arr) {
        const row = parseInputLine(ln)
        if (!row || !isCompleteOrderRow(row)) {
          Message.warning('每行必须为：账号 密码 课程 或 学校 账号 密码 课程（以空格分隔）')
          ordering.value = false
          return
        }
        normalizedRows.push(row)
      }
      lines = normalizedRows.map(buildUserinfoLine)
    } else {
      if (!parsedRows.value.length) {
        Message.warning('请先导入或解析文件')
        ordering.value = false
        return
      }
      if (parsedRows.value.some((r) => !isCompleteOrderRow(r))) {
        Message.warning('请补全文件解析结果中的账号、密码、课程')
        ordering.value = false
        return
      }
      lines = parsedRows.value.map(buildUserinfoLine)
    }

    const prod: any = productById.value.get(String(selectedFromAuto.value)) || {}
    const productCid = prod.cid ?? prod.id ?? selectedFromAuto.value
    const payload = { cid: productCid, userinfo: lines }
    const res: any = await http.post('/order/create_no_course', payload)
    inputs.value = ''
    parsedRows.value = []
    selectedFileName.value = ''
    Message.success(res?.message || '下单成功')
  } catch (e: unknown) {
    console.error('下单失败', e)
  } finally {
    ordering.value = false
  }
}

const doClear = () => {
  inputs.value = ''
  selectedFromAuto.value = ''
  parsedRows.value = []
  selectedFileName.value = ''
}

onMounted(async () => {
  try {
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
  } catch {
    // ignore
  }
})
</script>

<style lang="scss" scoped>
.gi-order-top-panel {
  color: var(--color-text-1, #222);
  background: var(--color-fill-1, #fff);
}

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

.gi-price {
  color: rgb(var(--primary-6));
}

.gi-order-wrapper {
  box-sizing: border-box;
  max-height: calc(100vh - 120px);
  padding-bottom: 24px;
  overflow: auto;
}

.pl-help {
  font-size: 13px;
  color: var(--color-text-2, #666);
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

.pl-parse-list {
  max-height: 320px;
  padding: 8px;
  border: 1px solid var(--color-border);
  border-radius: 6px;
}

.pl-parse-list::-webkit-scrollbar {
  height: 6px;
}

.pl-file-row {
  display: flex;
  gap: 12px;
  align-items: center;
}

.pl-file-name {
  max-width: 480px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 13px;
  color: var(--color-text-2, #999);
  white-space: nowrap;
}

.pl-virtual-list {
  position: relative;
  max-height: 320px;
  padding-bottom: 8px; /* 增加底部间距，避免横向滚动条遮挡最后一行 */
  overflow: auto; /* 允许移动端横向滚动以防止挤压 */
}

.pl-virtual-row {
  box-sizing: border-box;
  display: flex;
  gap: 12px;
  align-items: center;
  min-width: 500px; /* 确保移动端子元素不会被压缩变形 */
  min-height: 48px;
  padding: 8px 10px;
  border-bottom: 1px solid rgb(0 0 0 / 4%);
}

.pl-col {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.pl-col-school { flex: 2 1 0; min-width: 120px; }
.pl-col-account { flex: 1.4 1 0; min-width: 120px; }
.pl-col-password { flex: 1 1 0; min-width: 100px; }
.pl-col-course { flex: 1.6 1 0; min-width: 120px; }
.pl-col-actions { display:flex; flex: 0 0 180px; gap:6px; align-items:center; justify-content:center; }

.section-title {
  margin-bottom: 8px;
  font-size: 14px;
  font-weight: 600;
}

.section-subtitle {
  margin-bottom: 6px;
  font-size: 13px;
  font-weight: 600;
}

.mobile-section .section-title,
.mobile-section .section-subtitle {
  display: block;
  width: 100%;
}

.pl-parse-list {
  width: 100%;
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
    overflow: hidden;
    text-overflow: ellipsis;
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

@media (width <= 768px) {
  .section-title { margin-bottom: 10px; }
  .gi-product-content { width: 100%; }
  .pl-parse-list { width: 100%; max-width: 100%; }
  .pl-file-row { flex-direction: column; gap: 8px; align-items: stretch; }
  .pl-file-row .pl-file-name { max-width: 100%; }
  .info-header { display: flex; flex-direction: column; gap: 8px; }
  .info-header .section-action { margin-top: 0; }
}
</style>
