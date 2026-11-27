<template>
  <GiPageLayout margin>
    <div class="gi-order-wrapper">
      <div class="gi-order-top-panel">
        <div style="margin-bottom:12px;">
          <div style="margin-bottom:8px;font-weight:600;">选择分类</div>
          <a-radio-group v-model="selectedCategoryId" size="medium" style="display:flex;flex-wrap:wrap;gap:8px;" @change="onCategoryChange">
            <span class="gi-radio-btn" :class="{ 'gi-radio-btn--active': selectedCategoryId === 'all' }">
              <a-radio value="all">全部商品</a-radio>
            </span>
            <span v-for="fav in favCategories" :key="fav.id" class="gi-radio-btn" :class="{ 'gi-radio-btn--active': selectedCategoryId === String(fav.id) }">
              <a-radio :value="fav.id">{{ fav.name }}</a-radio>
            </span>
            <span v-for="cat in categories" :key="cat.id" class="gi-radio-btn" :class="{ 'gi-radio-btn--active': selectedCategoryId === String(cat.id) }">
              <a-radio :value="String(cat.id)">{{ cat.name }}</a-radio>
            </span>
          </a-radio-group>
        </div>

        <div style="margin-bottom:12px;">
          <div style="margin-bottom:8px;font-weight:600;">选择项目</div>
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
              <div class="gi-h-scroll my-select-option__name">
                <span v-if="data.isPledge" class="gi-badge-gold">密价</span>
                <span>{{ data.rawName }}</span>
              </div>
              <div class="gi-price">
                {{ data.price ? (data.price + unitLabel) : '-' }}
              </div>
              <span role="button" :title="data.isFavorite ? '取消收藏' : '收藏'" style="padding:4px;cursor:pointer;" @click.stop="toggleFav(data.value)">
                <span v-if="data.isFavorite" style="font-size:16px;color:rgb(var(--primary-6));">★</span>
                <span v-else style="font-size:16px;color:var(--color-text-2);">☆</span>
              </span>
            </div>
          </template>
          </a-select>

          <div v-if="selectedProductContent" style="margin-top:8px;">
            <div style="margin-bottom:6px;font-weight:600">商品说明</div>
            <div class="gi-product-content" v-html="sanitizeHtml(selectedProductContent)"></div>
          </div>

          <!-- 动态表单区域 -->
          <div v-if="dynamicFormSchema.length > 0" style="margin-top:16px;">
            <div style="display:flex;align-items:center;margin-bottom:12px;">
              <div style="font-weight:600">附加选项</div>
            </div>

            <div class="gi-dynamic-form-box">
              <a-form :model="dynamicFormData" layout="vertical" size="medium">
                <a-row :gutter="16">
                  <a-col v-for="(field, index) in dynamicFormSchema" :key="index" :xs="24" :sm="12">
                    <a-form-item :field="field.value" :label="field.label" :required="!!field.required">
<a-select
                        v-if="field.type === 'select'"
                        v-model="dynamicFormData[field.value]"
                        :multiple="field.multiple"
                        :placeholder="`请选择${field.label}`"
                        allow-clear
                      >
                        <a-option
                          v-for="(opt, optIdx) in field._normalizedOptions"
                          :key="optIdx"
                          :value="opt.value"
                        >
                          {{ opt.label }}
                        </a-option>
                      </a-select>

                      <a-input-number
                        v-else-if="field.type === 'input-number'"
                        v-model="dynamicFormData[field.value]"
                        :min="field.min"
                        :max="field.max"
                        :placeholder="`请输入${field.label}`"
                        allow-clear
                      />

                      <div v-else-if="field.type === 'input-pair'" class="gi-input-pair">
                        <a-input
                          v-model="dynamicFormData[field.value][0]"
                          :placeholder="field.placeholder?.[0] || '最低'"
                          :input-attrs="{ 'aria-label': `${field.label}（最低）` }"
                          allow-clear
                        />
                        <span>{{ field.separator || '到' }}</span>
                        <a-input
                          v-model="dynamicFormData[field.value][1]"
                          :placeholder="field.placeholder?.[1] || '最高'"
                          :input-attrs="{ 'aria-label': `${field.label}（最高）` }"
                          allow-clear
                        />
                      </div>

                      <div v-else-if="field.type === 'slider'" style="width: 100%; padding: 0 8px;">
                        <a-slider
                          v-model="dynamicFormData[field.value]"
                          :min="field.min"
                          :max="field.max"
                          show-input
                        />
                      </div>

                      <a-input
                        v-else-if="field.type === 'input'"
                        v-model="dynamicFormData[field.value]"
                        :placeholder="`请输入${field.label}`"
                        allow-clear
                      />
</a-form-item>
                  </a-col>
                </a-row>
              </a-form>
            </div>
          </div>
        </div>

        <div style="margin-top:8px;">
          <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:8px;">
            <div style="font-weight:600">填写信息</div>
            <div style="display:flex;gap:8px;align-items:center;">
              <a-switch v-model="options.calibrate" @change="onCalibrateChange" /> 信息校准
              <a-popover trigger="hover" placement="top">
                <template #content>
                  <div style="max-width:260px;font-size:12px;color:var(--color-text-2);">
                    <p style="margin:0 0 6px;">如有校正错误，请关闭此功能后刷新网页。</p>
                    <p style="margin:0 0 6px;">自动识别并删除除账号密码外的无效信息。</p>
                    <p style="margin:0;">输入账号：123 密码：123，删减为：123 123。</p>
                  </div>
                </template>
                <span class="gi-help-icon">?</span>
              </a-popover>
            </div>
          </div>
          <a-textarea v-model="inputs" placeholder="下单格式：学校（可为空） 账号 密码（用空格分隔）&#10;多账号下单必须换行" :auto-size="{ minRows: 6, maxRows: 12 }" @blur="onInputBlur" />

          <div style="display:flex;flex-wrap:wrap;gap:8px;justify-content:center;margin-top:12px;">
            <a-button @click="doQuery">查询</a-button>
            <a-button type="primary" :loading="ordering" @click="doOrder">提交</a-button>
            <a-button @click="doClear">清空</a-button>
            <a-button v-if="showClearCacheBtn" type="outline" status="warning" @click="clearQueryCache">清除缓存</a-button>
          </div>
        </div>
      </div>

      <div style="margin-bottom:16px;">
        <div v-for="(q, qi) in queryResults" :key="qi" style="margin-top:12px;">
          <div class="gi-result-header">
            <div>
              <strong>{{ q.userinfo }}</strong>
              <a-badge :status="q.code === 200 ? 'success' : 'danger'" :text="q.msg || (q.code === 200 ? '查询成功' : '查询失败')" style="margin-left:12px;" />
            </div>
            <div>
              <a-switch v-model="q.showCourse" /> 课程ID显示
              <span style="margin-left:12px;color:var(--color-text-2)">已选 {{ getPanelCheckedCount(qi) }} 项</span>
              <a-button style="margin-left:8px" size="mini" @click="toggleSelectAll(qi)">{{ isPanelAllSelected(qi) ? '取消全选' : '全选' }}</a-button>
              <a-button style="margin-left:8px" size="mini" @click="q.collapsed = !q.collapsed">{{ q.collapsed ? '展开' : '收起' }}</a-button>
            </div>
          </div>

          <div v-show="!q.collapsed" class="gi-result-panel">
            <div v-if="q.code !== 200" style="color:var(--color-text-2)">{{ q.msg || '暂无查询结果' }}</div>
            <div v-else>
              <a-checkbox-group :model-value="getPanelChecked(qi)" style="display:block;" @update:model-value="setPanelChecked(qi, $event)">
                <div v-for="(item, idx) in q.data" :key="idx" class="gi-result-item" @click="toggleSingleItem(qi, idx)">
                  <a-checkbox :value="`${qi}:${idx}`" @click.stop></a-checkbox>
                  <div class="gi-h-scroll" style="flex:1;margin-left:8px;overflow-x:auto;white-space:nowrap;">{{ item.name }}</div>
                  <div v-if="q.showCourse" class="gi-course-id">{{ item.id }}</div>
                </div>
              </a-checkbox-group>
            </div>
          </div>
        </div>
      </div>
    </div>
  </GiPageLayout>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useDictStore } from '@/stores'
import http from '@/utils/http'
import { sanitizeHtml } from '@/utils/sanitizeHtml'

defineOptions({ name: 'OrderCourseSubmit' })

// --- 类型与基础状态 ---
type Product = {
  cid: string
  name: string
  is_pledge?: boolean
  fenlei?: string
  price?: string
  content?: string
  remark?: string
  remarks?: string
  detailLoaded?: boolean
  nameLower: string
  [k: string]: any
}

const FAV_KEY = 'fav-1'
const dictStore = useDictStore()
const categories = ref<any[]>([])
const favCategories = ref([{ id: FAV_KEY, name: '收藏商品' }])
const selectedCategoryId = ref('all')

// 分类数据缓存（1小时）
const CATEGORIES_CACHE_KEY = 'gi_order_categories_cache'
const CATEGORIES_CACHE_TTL = 3600000 // 1小时 = 3600000ms

interface CategoriesCache {
  data: any[]
  timestamp: number
}

function getCachedCategories(): any[] {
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

function setCachedCategories(data: any[]) {
  try {
    const cache: CategoriesCache = { data, timestamp: Date.now() }
    localStorage.setItem(CATEGORIES_CACHE_KEY, JSON.stringify(cache))
  } catch {
    // 存储失败时静默忽略
  }
}

const inputs = ref('')
const options = reactive({ calibrate: false })
const ordering = ref(false)

// --- 商品数据流与收藏 ---
const allProducts = ref<Product[]>([])
const productByCid = ref(new Map<string, Product>())
const productsByCategory = ref(new Map<string, Product[]>())
const favSet = ref<Set<string>>(new Set())

const favoriteProducts = computed(() => {
  return Array.from(favSet.value)
    .map((cid) => productByCid.value.get(cid))
    .filter(Boolean) as Product[]
})

const visibleProducts = computed(() => {
  if (selectedCategoryId.value === 'all') return allProducts.value
  if (selectedCategoryId.value === FAV_KEY) return favoriteProducts.value
  return productsByCategory.value.get(selectedCategoryId.value) ?? []
})

const isFav = (cid: string | number) => favSet.value.has(String(cid))
const toggleFav = async (cid: string | number) => {
  const key = String(cid)
  const willFav = !favSet.value.has(key)
  willFav ? favSet.value.add(key) : favSet.value.delete(key)

  try {
    willFav
      ? await http.post('/order/favorites', { cid: key })
      : await http.request({ method: 'DELETE', url: `/order/favorites/${encodeURIComponent(key)}` })
  } catch {
    willFav ? favSet.value.delete(key) : favSet.value.add(key)
  }
}

// --- 选择器逻辑 ---
const selectedFromAuto = ref('')
const selectSearch = ref('')
let productDetailRequestSeq = 0

// --- 动态表单逻辑 ---
const dynamicFormData = ref<Record<string, any>>({})

const unitLabel = ref('元')
watch(() => dictStore.dictData, () => {
  const hb = dictStore.getDictOptions('hb_name')
  if (hb?.length) unitLabel.value = String(hb[0].value || hb[0].label || '元')
}, { immediate: true, deep: true })

const dynamicFormSchema = computed(() => {
  if (!selectedFromAuto.value) return []
  const prod = productByCid.value.get(String(selectedFromAuto.value))
  const remarkStr = prod?.remark || prod?.remarks
  if (!remarkStr) return []
  try {
    const schema = JSON.parse(remarkStr)
    if (!Array.isArray(schema)) return []

    return schema.map((field: any) => {
      let _normalizedOptions: { label: string, value: any }[] = []
      if (field.type === 'select') {
        if (Array.isArray(field.option_items)) {
          _normalizedOptions = field.option_items.map((opt: any) => ({ label: opt.label, value: opt.flag_id }))
        } else if (Array.isArray(field.options)) {
          _normalizedOptions = field.options.map((opt: string) => ({ label: opt, value: opt }))
        }
      }
      return { ...field, _normalizedOptions }
    })
  } catch {
    return []
  }
})

const loadSelectedProductDetail = async (cid: string) => {
  const prod = productByCid.value.get(cid)
  if (!prod || prod.detailLoaded) return

  const requestSeq = ++productDetailRequestSeq
  try {
    const res: any = await http.get('/order/product/detail', { cid })
    if (requestSeq !== productDetailRequestSeq || selectedFromAuto.value !== cid) return

    const detail = res?.data ?? {}
    const nextProduct: Product = {
      ...prod,
      content: detail.content ?? '',
      remarks: detail.remarks ?? '',
      detailLoaded: true
    }
    productByCid.value.set(cid, nextProduct)
    allProducts.value = allProducts.value.map((item) => item.cid === cid ? nextProduct : item)

    const catKey = String(nextProduct.fenlei ?? '')
    if (productsByCategory.value.has(catKey)) {
      productsByCategory.value.set(
        catKey,
        (productsByCategory.value.get(catKey) ?? []).map((item) => item.cid === cid ? nextProduct : item)
      )
    }
  } catch (e: unknown) {
    console.error('加载商品详情失败', e)
  }
}

watch(selectedFromAuto, (cid) => {
  productDetailRequestSeq += 1
  if (cid) {
    void loadSelectedProductDetail(String(cid))
  }
})

watch(dynamicFormSchema, (schema) => {
  const newData: Record<string, any> = {}
  schema.forEach((field: any) => {
    if (field.value) {
      if (field.type === 'select' && field.multiple) {
        newData[field.value] = field.defaultValue ? (Array.isArray(field.defaultValue) ? field.defaultValue : [field.defaultValue]) : []
      } else if (field.type === 'input-pair') {
        const defaults = Array.isArray(field.defaultValue) ? field.defaultValue : []
        newData[field.value] = [defaults[0] == null ? '' : String(defaults[0]), defaults[1] == null ? '' : String(defaults[1])]
      } else {
        newData[field.value] = field.defaultValue ?? undefined
      }
    }
  })
  dynamicFormData.value = newData
}, { immediate: true, deep: true })

const filteredProductOptions = computed(() => {
  const q = selectSearch.value.trim().toLowerCase()
  const items = visibleProducts.value

  // 优化 1：去掉 slice(0, 200)，直接返回 items，让虚拟列表发挥作用
  const matches = q ? items.filter((p) => p.nameLower.includes(q) || String(p.cid).includes(q)) : items

  return matches.map((p) => ({
    label: p.price ? `${p.name}（${p.price}${unitLabel.value}）` : p.name,
    value: p.cid,
    price: p.price,
    rawName: p.name,
    isFavorite: favSet.value.has(String(p.cid)),
    isPledge: !!p.is_pledge
  }))
})

const onSelectSearch = (val: string) => {
  selectSearch.value = val
}

const onPopupVisibleChange = (visible: boolean) => {
  if (!visible) selectSearch.value = ''
}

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

const selectedProductContent = computed(() => {
  const prod = productByCid.value.get(String(selectedFromAuto.value))
  const raw = prod ? (prod.content ?? prod.remarks ?? '') : ''
  // 数据库换行格式不统一：<br>+\n、\n+<br>、只有 <br>、只有 \n 都存在。
  // v-html 渲染 <br>，CSS white-space: pre-wrap 又渲染 \n，二者并存会产生空白行。
  // 把任意连续的 <br> 与换行符合并为单个 \n，统一交给 pre-wrap 渲染。
  return raw.replace(/(?:\r?\n|<br\s*\/?>)+/gi, '\n')
})

type QueryResult = { userinfo: string, code?: number, msg?: string, data: any[], collapsed: boolean, showCourse: boolean }
const queryResults = ref<QueryResult[]>([])
const checkedIds = ref<string[]>([]) // 格式: `qi:idx`

// --- 信息校正 ---
// 目标：把用户粘贴的杂乱登录信息规整为每行「账号 密码」或「学校 账号 密码」。
// 只在识别到「账号/密码」标签时才介入清洗，未带标签的行原样保留，避免误伤已正确的输入。
const ACCOUNT_TAG = /(?:账号|账户|账|帐号|帐)\s*[:：]?\s*/
const PASSWORD_TAG = /(?:密码|密)\s*[:：]?\s*/

// 从单行中同时提取账号和密码（同一行内两者都在的情况）
const extractInline = (line: string): { account: string, password: string } | null => {
  // 账号在前、密码在后
  let m = line.match(/(?:账号|账户|账|帐号|帐)\s*[:：]?\s*(\S+)[\s,，、;；]*(?:密码|密)\s*[:：]?\s*(\S+)/)
  if (m) return { account: m[1], password: m[2] }
  // 密码在前、账号在后
  m = line.match(/(?:密码|密)\s*[:：]?\s*(\S+)[\s,，、;；]*(?:账号|账户|账|帐号|帐)\s*[:：]?\s*(\S+)/)
  if (m) return { account: m[2], password: m[1] }
  return null
}

// 从单行中提取「学校」前缀（仅当显式带「学校：」标签时），返回 [学校, 剩余]
const extractSchool = (line: string): [string, string] => {
  const m = line.match(/^\s*学校\s*[:：]?\s*(\S+)\s*(.*)$/)
  if (m) return [m[1], m[2].trim()]
  return ['', line.trim()]
}

// 单行是否为「只含账号」行，是则返回账号
const asAccountOnly = (line: string): string | null => {
  if (PASSWORD_TAG.test(line)) return null
  const m = line.match(/^\s*(?:账号|账户|账|帐号|帐)\s*[:：]?\s*(\S+)\s*$/)
  return m ? m[1] : null
}

// 单行是否为「只含密码」行，是则返回密码
const asPasswordOnly = (line: string): string | null => {
  if (ACCOUNT_TAG.test(line)) return null
  const m = line.match(/^\s*(?:密码|密)\s*[:：]?\s*(\S+)\s*$/)
  return m ? m[1] : null
}

const calibrateUserInfo = (raw: string): string => {
  const lines = raw.split(/\r?\n/)
  const out: string[] = []

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (!line.trim()) continue

    const [school, rest] = extractSchool(line)
    const schoolPrefix = school ? `${school} ` : ''

    // 情况 1：同一行内账号密码都在
    const inline = extractInline(rest)
    if (inline) {
      out.push(`${schoolPrefix}${inline.account} ${inline.password}`.trim())
      continue
    }

    // 情况 2：本行只有账号，尝试与相邻行（下一非空行）的密码配对
    const acc = asAccountOnly(rest)
    if (acc) {
      const nextIdx = lines.findIndex((l, idx) => idx > i && l.trim())
      const pwd = nextIdx > -1 ? asPasswordOnly(lines[nextIdx]) : null
      if (pwd) {
        out.push(`${schoolPrefix}${acc} ${pwd}`.trim())
        i = nextIdx
        continue
      }
    }

    // 情况 3：本行只有密码，尝试与相邻行（下一非空行）的账号配对
    const pwd = asPasswordOnly(rest)
    if (pwd) {
      const nextIdx = lines.findIndex((l, idx) => idx > i && l.trim())
      const nextAcc = nextIdx > -1 ? asAccountOnly(lines[nextIdx]) : null
      if (nextAcc) {
        out.push(`${schoolPrefix}${nextAcc} ${pwd}`.trim())
        i = nextIdx
        continue
      }
    }

    // 情况 4：未带标签或无法配对，原样保留（去掉首尾空白）
    out.push(line.trim())
  }

  return out.join('\n')
}

// 开关切换：打开的瞬间立即校正一次当前内容
const onCalibrateChange = (val: boolean | string | number) => {
  if (val && inputs.value.trim()) {
    inputs.value = calibrateUserInfo(inputs.value)
  }
}

// 输入框失焦：开关打开时才校正，不打断打字过程
const onInputBlur = () => {
  if (options.calibrate && inputs.value.trim()) {
    inputs.value = calibrateUserInfo(inputs.value)
  }
}

// --- 核心业务 API ---
const parseResMsg = (res: any, fallback: string) => {
  return res?.msg || res?.message || res?.data?.message || fallback
}

const doQuery = async () => {
  if (!selectedFromAuto.value || !inputs.value.trim()) {
    return Message.warning('请选择商品并填写查询信息')
  }

  // 信息校正：开关开启时先清洗输入，并回写到输入框让用户看到结果
  if (options.calibrate) {
    inputs.value = calibrateUserInfo(inputs.value)
  }

  const lines = inputs.value.trim().split(/\r?\n/).filter(Boolean)
  queryResults.value = [] // 清空旧结果
  checkedIds.value = [] // 清空旧选择

  // 无论单行多行，统一定义为 Promise 并发处理
  const promises = lines.map(async (line) => {
    try {
      const raw = await http.post('/order/query', { cid: selectedFromAuto.value, userinfo: line }, { silent: true })
      const body = raw?.data ?? raw
      const isArr = Array.isArray(body)
      const dataArr = isArr ? body : (Array.isArray(body?.data) ? body.data : [])

      return {
        userinfo: line,
        code: isArr ? 200 : (body?.code ?? -1),
        msg: parseResMsg(raw, isArr ? '查询成功' : '查询异常'),
        data: dataArr.map((it: any) => ({ ...it, name: it.name ?? it.title ?? '' })),
        collapsed: false,
        showCourse: false
      }
    } catch (e: unknown) {
      return {
        userinfo: line,
        code: -1,
        msg: (e as any)?.response?.data?.message || (e as any)?.message || String(e),
        data: [],
        collapsed: false,
        showCourse: false
      }
    }
  })

  queryResults.value = await Promise.all(promises)
}

const doOrder = async () => {
  if (!checkedIds.value.length) {
    return Message.warning('请先选择要下单的课程')
  }
  if (!selectedFromAuto.value) {
    return Message.warning('请先选择商品')
  }

  // 商品备注配置中的 required 字段由下单页统一校验，避免必填项被空值过滤后静默丢失。
  const missingRequired = dynamicFormSchema.value.find((field: any) => {
    if (!field.required) return false
    const value = dynamicFormData.value[field.value]
    if (field.type === 'input-pair') {
      return !Array.isArray(value) || value.length !== 2 || value.some((item) => item == null || !String(item).trim())
    }
    return value === undefined || value === null || (typeof value === 'string' && !value.trim()) || (Array.isArray(value) && value.length === 0)
  })
  if (missingRequired) {
    return Message.warning(`请填写必填项：${missingRequired.label || missingRequired.value}`)
  }

  ordering.value = true
  try {
    const accountsMap = new Map<string, { userinfo: string, courses: any[] }>()

    checkedIds.value.forEach((val) => {
      const [qi, idx] = val.split(':')
      const qIndex = Number(qi)
      const q = queryResults.value[qIndex]
      const course = q?.data[Number(idx)]

      if (course) {
        if (!accountsMap.has(qi)) {
          accountsMap.set(qi, { userinfo: q.userinfo, courses: [] })
        }
        accountsMap.get(qi)!.courses.push({ kcid: String(course.id), name: course.name })
      }
    })

    const payload: Record<string, any> = {
      cid: selectedFromAuto.value,
      accounts: Array.from(accountsMap.values())
    }

    // 将动态表单数据并入 payload，remark 字段直接用 flag_id 数组
    Object.entries(dynamicFormData.value).forEach(([key, val]) => {
      // 过滤掉空值：空数组 []、空字符串、null、undefined 均不发送
      if (val === undefined || val === null || val === '') return
      if (Array.isArray(val) && val.length === 0) return
      if (dynamicFormSchema.value.some((field: any) => field.value === key && field.type === 'input-pair')
        && Array.isArray(val) && val.every((item) => item == null || !String(item).trim())) {
        return
      }
      payload[key] = val
    })

    const res: any = await http.post('/order/create', payload)
    Message.success(res?.message || '下单成功')
    queryResults.value = []
    checkedIds.value = []
  } catch (e: unknown) {
    console.error('下单失败', e)
  } finally {
    ordering.value = false
  }
}

// --- 列表选择控制 ---
const getPanelCheckedCount = (qi: number) => checkedIds.value.filter((id) => id.startsWith(`${qi}:`)).length
const getPanelChecked = (qi: number) => checkedIds.value.filter((id) => id.startsWith(`${qi}:`))

const setPanelChecked = (qi: number, val: any[]) => {
  const otherIds = checkedIds.value.filter((id) => !id.startsWith(`${qi}:`))
  checkedIds.value = [...otherIds, ...val.map(String)]
}

const toggleSingleItem = (qi: number, idx: number) => {
  const val = `${qi}:${idx}`
  const i = checkedIds.value.indexOf(val)
  i === -1 ? checkedIds.value.push(val) : checkedIds.value.splice(i, 1)
}

const isPanelAllSelected = (qi: number) => {
  const dataLen = queryResults.value[qi]?.data?.length || 0
  return dataLen > 0 && getPanelCheckedCount(qi) === dataLen
}

const toggleSelectAll = (qi: number) => {
  if (isPanelAllSelected(qi)) {
    checkedIds.value = checkedIds.value.filter((id) => !id.startsWith(`${qi}:`))
  } else {
    const allIds = queryResults.value[qi].data.map((_, idx) => `${qi}:${idx}`)
    const otherIds = checkedIds.value.filter((id) => !id.startsWith(`${qi}:`))
    checkedIds.value = [...otherIds, ...allIds]
  }
}

const doClear = () => {
  inputs.value = ''
  options.calibrate = false
  selectedFromAuto.value = ''
  queryResults.value = []
  checkedIds.value = []
  dynamicFormData.value = {}
}

// --- 初始化与缓存 ---
const showClearCacheBtn = computed(() => {
  const cacheSwitch = dictStore.getDictOptions('cache_course_switch')
  return cacheSwitch?.[0]?.value === '1'
})

const clearQueryCache = async () => {
  try {
    await http.get('/order/clear_cache')
    Message.success('查课缓存已清除')
  } catch (e: unknown) {
    console.error('清除缓存失败', e)
  }
}

const onCategoryChange = async (val: any) => {
  const key = String(val)
  if (!productsByCategory.value.has(key) && key !== 'all' && key !== FAV_KEY) {
    productsByCategory.value.set(key, allProducts.value.filter((p) => String(p.fenlei) === key))
  }

  if (selectedFromAuto.value) {
    const prod = productByCid.value.get(selectedFromAuto.value)
    if (!prod || (key !== 'all' && key !== FAV_KEY && String(prod.fenlei) !== key) || (key === FAV_KEY && !isFav(prod.cid))) {
      selectedFromAuto.value = ''
    }
  }
}

onMounted(async () => {
  try {
    // 优先从缓存读取分类数据
    const cachedCats = getCachedCategories()
    if (cachedCats.length > 0) {
      categories.value = cachedCats.sort((a, b) => (a.sort ?? 0) - (b.sort ?? 0))
    }

    const [catsRes, prodsRes, favsRes] = await Promise.allSettled([
      cachedCats.length > 0 ? Promise.resolve({ data: cachedCats }) : http.get('/order/categories'),
      http.get('/order/products?categoryId=all'),
      http.get('/order/favorites/cids')
    ])

    // 缓存为空时，写入缓存
    if (catsRes.status === 'fulfilled' && cachedCats.length === 0) {
      const cats = catsRes.value?.data?.data || catsRes.value?.data || []
      categories.value = Array.isArray(cats) ? cats.sort((a, b) => (a.sort ?? 0) - (b.sort ?? 0)) : []
      if (categories.value.length > 0) {
        setCachedCategories(categories.value)
      }
    }

    if (prodsRes.status === 'fulfilled') {
      const list = prodsRes.value?.data?.data || prodsRes.value?.data || []
      allProducts.value = (Array.isArray(list) ? list : []).map((x: any) => ({
        ...x,
        cid: String(x?.cid ?? ''),
        fenlei: String(x?.fenlei ?? ''),
        nameLower: String(x?.name ?? '').toLowerCase()
      }))

      const byCat = new Map()
      allProducts.value.forEach((p) => {
        productByCid.value.set(p.cid, p)
        if (!byCat.has(p.fenlei)) byCat.set(p.fenlei, [])
        byCat.get(p.fenlei).push(p)
      })
      productsByCategory.value = byCat
    }

    if (favsRes.status === 'fulfilled') {
      const favs = favsRes.value?.data?.data || favsRes.value?.data || []
      favSet.value = new Set((Array.isArray(favs) ? favs : []).map(String))
    }
  } catch {
    // 静默失败
  }
})
</script>

<style lang="scss" scoped>
.gi-order-top-panel {
  padding: 16px;
  margin: 16px 0;
  color: var(--color-text-1, #222);
  background: var(--color-fill-1, #fff);
  border-radius: 8px;
  box-shadow: 0 1px 6px rgb(0 0 0 / 4%);
}

.gi-result-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  border: 1px solid var(--color-border);
  border-radius: 6px;
}

.gi-result-panel {
  max-height: 360px;
  padding: 12px;
  margin-top: 8px;
  overflow: auto;
  background: var(--color-fill-1, #fff);
  border: 1px solid var(--color-border);
  border-radius: 6px;
}

.gi-result-item {
  display: flex;
  align-items: center;
  padding: 6px 4px;
  cursor: pointer;
  border-bottom: 1px solid #fafafa;
}

.gi-radio-btn {
  display: inline-flex;
  align-items: center;
  padding: 8px 4px;
  cursor: pointer;
  border: 1px solid var(--color-border, #e9eef6);
  border-radius: 4px;
  transition: all 120ms ease;
}

.gi-radio-btn--active {
  color: rgb(var(--primary-6));
  border-color: rgb(var(--primary-6));
}

.gi-radio-btn--active :deep(.arco-radio-label) {
  color: rgb(var(--primary-6));
}

.gi-course-id {
  margin-left: 8px;
  font-weight: 600;
  color: var(--color-danger, #ff4d4f);
}

.gi-order-wrapper {
  max-height: calc(100vh - 120px);
  padding-bottom: 24px;
  overflow: auto;
}

.gi-product-content {
  padding: 12px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--color-text-2, #666);
  word-break: break-word;
  white-space: pre-wrap;
  background: var(--color-fill-2, #fafafa);
  border: 1px solid var(--color-border, rgb(0 0 0 / 6%));
  border-radius: 6px;
}

.gi-help-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  font-size: 12px;
  color: var(--color-text-2, #666);
  background: rgb(0 0 0 / 6%);
  border-radius: 50%;
}

/* 动态表单容器样式 */
.gi-input-pair {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
  gap: 8px;
  align-items: center;
  width: 100%;
}

.gi-dynamic-form-box {
  padding: 16px 16px 4px;
  background: var(--color-fill-2, #fafafa);
  border: 1px solid var(--color-border, rgb(0 0 0 / 6%));
  border-radius: 6px;
}

/* 覆盖 Arco 默认表单项下边距，使其在小空间内更紧凑 */
.gi-dynamic-form-box :deep(.arco-form-item) {
  margin-bottom: 12px;
}

.gi-dynamic-form-box :deep(.arco-form-item-label-col > label) {
  font-size: 13px;
  color: var(--color-text-2);
}

.gi-price {
  color: rgb(var(--primary-6));
}

/* --- 商品下拉选项自定义样式 --- */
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

  /* 1. 鼠标悬浮时，商品名称变为主色（蓝色） */
  &:hover &__name {
    color: rgb(var(--primary-6));
  }

  /* 2. 当前选中项的状态（打开下拉框时能一眼看出来） */
  &--active &__name {
    font-weight: 600; /* 加粗让你看更清晰 */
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
