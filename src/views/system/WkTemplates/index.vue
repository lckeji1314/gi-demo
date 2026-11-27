<script setup lang="ts">
import { Message, Modal } from '@arco-design/web-vue'
import { IconDelete, IconDown, IconEdit } from '@arco-design/web-vue/es/icon'
import { computed, defineAsyncComponent, onMounted, reactive, ref, watch } from 'vue'
import { dryrun, baseAPI as tplAPI } from '@/apis/system/wkTemplate'
import GiButton from '@/components/GiButton/GiButton.vue'
import GiPageLayout from '@/components/GiPageLayout/GiPageLayout.vue'
import { useTable, useTableVirtual } from '@/hooks'
import http from '@/utils/http'

const TemplateParamRow = defineAsyncComponent(() => import('./components/TemplateParamRow.vue'))
const TemplateHeaderRow = defineAsyncComponent(() => import('./components/TemplateHeaderRow.vue'))
const BatchSyncConfig = defineAsyncComponent(() => import('./components/BatchSyncConfig.vue'))
const GetclassConfig = defineAsyncComponent(() => import('./components/GetclassConfig.vue'))
const ResponseMappingConfig = defineAsyncComponent(() => import('./components/ResponseMappingConfig.vue'))
const TestResultModal = defineAsyncComponent(() => import('./components/TestResultModal.vue'))

type TemplateItem = {
  id?: number
  hid: string
  action: string
  method: string
  path: string
  encode: string
  params_json: string
  headers_json?: string
  resp_map_json?: string
  timeout_ms: number
  retry: number
  remark: string
  enabled: boolean
}

defineOptions({ name: 'SystemWkTemplates' })

const { tableScroll, virtualProps } = useTableVirtual(1000)
const message = Message
const queryParams = reactive({
  hid: '',
  action: '',
  status: ''
})

const statusOptions = [
  { label: '启用', value: 1 },
  { label: '禁用', value: 0 }
]

const { tableData, pagination, loading, search, fixed, selectedKeys, refresh, handleDelete }
  = useTable((p) => tplAPI.getList({ ...queryParams, ...p }), { immediate: true, rowKey: 'id' })

const tableRef = useTemplateRef('tableRef')
const modalFormRef = useTemplateRef('formRef')

const visible = ref(false)
const modalTitle = ref('新增模板')
const form = reactive({
  id: undefined as number | undefined,
  hid: '',
  action: '',
  method: 'POST',
  path: '',
  encode: 'form',
  timeout_ms: 60000,
  retry: 0,
  enabled: true,
  remark: '',
  params_json: '{}',
  headers_json: '{}',
  resp_map_json: '{}'
})

const rules = {
  hid: [{ required: true, message: '请输入渠道' }],
  action: [{ required: true, message: '请输入动作' }],
  path: [{ required: true, message: '请输入路径' }]
}

const methodOptions = [
  { label: 'GET', value: 'GET' },
  { label: 'POST', value: 'POST' }
]

const encodeOptions = [
  { label: 'form', value: 'form' },
  { label: 'json', value: 'json' },
  { label: 'query', value: 'query' }
]

// 优化后的向导模式数据结构
type TemplateValueSource = 'const' | 'huoyuan' | 'order' | 'input' | 'ddremark' | 'orderform'
type RemarkMode = 'all' | 'extract' | 'exclude'

type ParamRow = {
  key: string
  source: TemplateValueSource
  remarkMode?: RemarkMode // 备注解析模式
  field?: string
  value?: string
}

// 请求头与请求参数使用同一套来源/占位符规则；value 保留用于固定值头部。
type HeaderRow = {
  key: string
  source: TemplateValueSource
  remarkMode?: RemarkMode
  field?: string
  value?: string
}

function createEmptyHeaderRow(): HeaderRow {
  return { key: '', source: 'const', field: '', value: '', remarkMode: 'all' }
}

const paramRows = ref<ParamRow[]>([{ key: '', source: 'const', field: '', value: '', remarkMode: 'all' }])
const headerRows = ref<HeaderRow[]>([createEmptyHeaderRow()])
type MapRow = { outKey: string, path: string }
const respSuccessPath = ref('code')
const respSuccessValue = ref('1')
const respMapRows = ref<MapRow[]>([{ outKey: 'raw', path: '' }])
// ============= 👇 新增这部分 👇 =============
const respArrayPath = ref('') // 数组的路径，例如 'data'
const respMatchRows = ref<{ key: string, value: string }[]>([]) // 匹配条件，例如 user -> @Order.user
// getclass（商品同步）专属字段映射：值=上游返回的字段名
type GetclassMap = Record<'cid' | 'sort' | 'name' | 'cost' | 'content' | 'remarks', string>
const getclassMap = ref<GetclassMap>({ cid: '', sort: '', name: '', cost: '', content: '', remarks: '' })
const getclassFields: { key: keyof GetclassMap, label: string }[] = [
  { key: 'cid', label: '商品ID (cid)' },
  { key: 'sort', label: '排序 (sort)' },
  { key: 'name', label: '名称 (name)' },
  { key: 'cost', label: '成本 (cost)' },
  { key: 'content', label: '说明 (content)' },
  { key: 'remarks', label: '备注 (remarks)' }
]
// ============= 👆 新增这部分 👆 =============
// 批量拉单同步（query_order_batch）专属：翻页游标路径、行字段映射与匹配键分组
type BatchPaginationMode = 'offset' | 'page' | 'cursor' | 'none'
const batchPaginationMode = ref<BatchPaginationMode>('offset')
const respNextOffsetPath = ref('')
const respNextCursorPath = ref('')
const respHasMorePath = ref('')
const respOffsetStart = ref(0)
const respOffsetStep = ref(0)
const respPageStart = ref(1)
const respInitialCursor = ref('')
const respRowMapRows = ref<{ key: string, path: string }[]>([])
const respMatchKeyGroups = ref<{ fields: string[] }[]>([])
const batchMatchFieldOptions = [
  { label: '上游订单号 (yid)', value: 'yid' },
  { label: '账号 (user)', value: 'user' },
  { label: '密码 (pass)', value: 'pass' },
  { label: '课程名 (kcname)', value: 'kcname' },
  { label: '第几讲 (noun)', value: 'noun' },
  { label: '课程ID (kcid)', value: 'kcid' },
  { label: '学校 (school)', value: 'school' },
  { label: '平台名 (ptname)', value: 'ptname' }
]
const batchPaginationOptions = [
  { label: 'Offset 偏移量', value: 'offset' },
  { label: 'Page 页码', value: 'page' },
  { label: 'Cursor 游标', value: 'cursor' },
  { label: 'None 单页', value: 'none' }
]
const batchRowFieldOptions = [
  ...batchMatchFieldOptions,
  { label: '状态 (status)', value: 'status' },
  { label: '备注 (remarks)', value: 'remarks' },
  { label: '进度 (process)', value: 'process' },
  { label: '考试开始 (examStartTime)', value: 'examStartTime' },
  { label: '考试结束 (examEndTime)', value: 'examEndTime' }
]
const respTimeField = ref('')
const respContentField = ref('')
const respLogType = ref('query')

const logTypeOptions = [
  { label: '普通查询', value: 'query' },
  { label: 'SSE 实时推送', value: 'stream' }
]

const rawReturn = ref(false)
const batchTestInput = ref('')

// 保留原始 ref，子组件编辑时直接回写表单，避免只修改 computed 的值副本。
const batchSyncConfig = reactive({
  paginationMode: batchPaginationMode,
  successPath: respSuccessPath,
  successValue: respSuccessValue,
  arrayPath: respArrayPath,
  nextOffsetPath: respNextOffsetPath,
  nextCursorPath: respNextCursorPath,
  hasMorePath: respHasMorePath,
  offsetStart: respOffsetStart,
  offsetStep: respOffsetStep,
  pageStart: respPageStart,
  initialCursor: respInitialCursor,
  rowMapRows: respRowMapRows,
  matchKeyGroups: respMatchKeyGroups,
  testInput: batchTestInput
})

const responseMappingConfig = reactive({
  successPath: respSuccessPath,
  successValue: respSuccessValue,
  timeField: respTimeField,
  contentField: respContentField,
  logType: respLogType,
  arrayPath: respArrayPath,
  matchRows: respMatchRows,
  rawReturn,
  mapRows: respMapRows
})

const getclassConfig = reactive({
  arrayPath: respArrayPath,
  map: getclassMap
})

const testOrderOid = ref('')
const testResultVisible = ref(false)
const testResult = ref<any>(null)
const saveLoading = ref(false)
const testLoading = ref(false)
const batchValidationError = ref('')

function resetBatchTestInput() {
  const now = Math.floor(Date.now() / 1000)
  batchTestInput.value = JSON.stringify({
    offset: respOffsetStart.value,
    page: respPageStart.value,
    cursor: respInitialCursor.value,
    timestamp: now - 86400,
    end_timestamp: now,
    limit: 10
  }, null, 2)
}

function fillBatchMappingExample() {
  respRowMapRows.value = ['yid', 'user', 'pass', 'kcname', 'status', 'remarks', 'process']
    .map((key) => ({ key, path: key }))
  respMatchKeyGroups.value = [{ fields: ['yid'] }, { fields: ['user', 'pass', 'kcname'] }]
}

const huoyuanList = ref<any[]>([])
const hidOptions = ref<{ label: string, value: string }[]>([])
const actionOptions = ref<{ label: string, value: string }[]>([
  { value: 'create_order', label: '下单' },
  { value: 'refresh_order', label: '补单' },
  { value: 'query_course', label: '查课' },
  { value: 'query_order', label: '查单' },
  { value: 'query_order_batch', label: '批量查单（拉单同步）' },
  { value: 'modify_password', label: '改密' },
  { value: 'pause_service', label: '暂停' },
  { value: 'query_log', label: '日志' },
  { value: 'reset_cycle', label: '重设周期' },
  { value: 'reset_score', label: '重设分数' },
  { value: 'reset_duration', label: '重设时长' },
  { value: 'convert_second_brush', label: '转为秒刷' },
  { value: 'getclass', label: '商品同步' },
  { value: 'gongdan', label: '工单反馈' },
  { value: 'query_ticket', label: '工单同步' },
  { value: 'update_order', label: '修改订单' }
])

async function loadHuoyuanList() {
  try {
    const res: any = await http.get('/system/interface/getList', { page: 1, pageSize: 1000 })
    const records = (res && res.data && res.data.records) ? res.data.records : []
    huoyuanList.value = records
    const seen = new Set<string>()
    const hids: { label: string, value: string }[] = []
    for (const r of records) {
      const h = String(r.hid || '')
      if (h && !seen.has(h)) {
        seen.add(h)
        const label = (r.name && String(r.name).trim()) || String(r.hid)
        hids.push({ label, value: String(r.hid) })
      }
    }
    hidOptions.value = hids
  } catch {
  }
}

function getHuoyuanName(hid: string | number) {
  const found = huoyuanList.value.find((h) => String(h.hid) === String(hid))
  return found ? (found.name || String(found.hid)) : String(hid)
}

function getActionName(action: string): string {
  const found = actionOptions.value.find((item) => item.value === action)
  return found ? found.label : action
}

async function testTemplate() {
  if (testLoading.value) return
  if (!form.id) {
    Message.warning('请先保存或选择一个模板再测试')
    return
  }
  const payload: any = { id: Number(form.id) }
  const found = huoyuanList.value.find((h) => String(h.hid) === form.hid)
  if (found && found.hid) {
    payload.huoyuan_id = Number(found.hid)
  } else {
    Message.warning('找不到与模板渠道匹配的货源，请先配置。')
    return
  }
  if (form.action === 'query_order_batch') {
    try {
      const input: unknown = JSON.parse(batchTestInput.value)
      if (!input || typeof input !== 'object' || Array.isArray(input)) throw new Error('invalid input')
      payload.input = input
    } catch {
      Message.error('测试输入必须是有效的 JSON 对象')
      return
    }
  } else if (testOrderOid.value) payload.input = { yid: testOrderOid.value }
  testLoading.value = true
  try {
    const res = await dryrun(payload)
    if (res && (res.data || res.success)) {
      testResult.value = res.data || res
      try {
        const rawStr = (testResult.value && (testResult.value.raw || testResult.value.raw_text)) || null
        if (rawStr && typeof rawStr === 'string') {
          try {
            testResult.value.prettyRaw = JSON.stringify(JSON.parse(rawStr), null, 2)
          } catch {
            testResult.value.prettyRaw = rawStr
          }
        }
      } catch {}
      testResultVisible.value = true
    }
  } catch {
  } finally {
    testLoading.value = false
  }
}

watch(rawReturn, (v) => {
  const idx = respMapRows.value.findIndex((r) => r.outKey === 'raw')
  if (v) {
    if (idx === -1) respMapRows.value.unshift({ outKey: 'raw', path: '' })
  } else {
    if (idx !== -1) respMapRows.value.splice(idx, 1)
  }
})

// 数据来源简化
const allSourceOptions = [
  { label: '固定值', value: 'const' },
  { label: '货源', value: 'huoyuan' },
  { label: '订单', value: 'order' },
  { label: '订单备注', value: 'ddremark' },
  { label: '工单', value: 'orderform' },
  { label: '输入', value: 'input' }
]
const sourceOptions = computed(() => form.action === 'query_order_batch'
  ? allSourceOptions.filter((option) => ['const', 'huoyuan', 'input'].includes(option.value))
  : allSourceOptions)

// 备注模式选项
const remarkModeOptions = [
  { label: '整体JSON', value: 'all' },
  { label: '提取字段', value: 'extract' },
  { label: '排除字段', value: 'exclude' }
]

const huoyuanFields = [
  { label: 'url', value: 'url' },
  { label: 'user', value: 'user' },
  { label: 'pass', value: 'pass' },
  { label: 'token', value: 'token' },
  { label: 'cookie', value: 'cookie' },
  { label: 'iv', value: 'iv' },
  { label: 'ip', value: 'ip' },
  { label: 'pt', value: 'pt' }
]
const orderFields = [
  { label: 'oid', value: 'oid' },
  { label: 'yid', value: 'yid' },
  { label: 'user', value: 'user' },
  { label: 'pass', value: 'pass' },
  { label: 'kcname', value: 'kcname' },
  { label: 'noun', value: 'noun' },
  { label: 'kcid', value: 'kcid' },
  { label: 'school', value: 'school' },
  { label: 'ptname', value: 'ptname' }
]
const orderformFields = [
  { label: 'super_order_id', value: 'super_order_id' },
  { label: 'content', value: 'content' },
  { label: 'super_gid', value: 'super_gid' }
]
const inputFields = [
  { label: 'school', value: 'school' },
  { label: 'account', value: 'account' },
  { label: 'password', value: 'password' },
  { label: 'kcid', value: 'kcid' },
  { label: 'noun', value: 'noun' },
  { label: 'fenlei_id', value: 'fenlei_id' },
  { label: 'cycle', value: 'cycle' },
  { label: 'score', value: 'score' },
  { label: 'duration', value: 'duration' }
]
const batchInputFields = [
  { label: '偏移量 (offset)', value: 'offset' },
  { label: '开始时间戳 (timestamp)', value: 'timestamp' },
  { label: '结束时间戳 (end_timestamp)', value: 'end_timestamp' },
  { label: '每页条数 (limit)', value: 'limit' },
  { label: '页码 (page)', value: 'page' },
  { label: '游标 (cursor)', value: 'cursor' }
]

function getFieldOptions(source: ParamRow['source']) {
  if (form.action === 'query_order_batch') {
    if (source === 'input') return batchInputFields
    if (source === 'huoyuan') return [{ label: 'hid', value: 'hid' }, ...huoyuanFields.filter((field) => ['url', 'user', 'pass'].includes(field.value))]
    return []
  }
  if (source === 'huoyuan') return huoyuanFields
  if (source === 'order') return orderFields
  if (source === 'orderform') return orderformFields
  if (source === 'input') return inputFields
  return []
}

type TemplateValueRow = Pick<ParamRow, 'source' | 'remarkMode' | 'field' | 'value'>

/**
 * 将向导中的一行编译成模板执行器可识别的字符串。
 * 请求参数和请求头共用同一套占位符语法。
 */
function compileTemplateValue(row: TemplateValueRow) {
  if (row.source === 'const') return row.value ?? ''

  if (row.source === 'ddremark') {
    const mode = row.remarkMode || 'all'
    if (mode === 'all') return '@Ddremark'
    if (mode === 'extract') {
      const field = (row.field ?? '').trim()
      return field ? `@Ddremark.${field}` : '@Ddremark'
    }
    const excludes = (row.field ?? 'city,remark').trim()
    return excludes ? `@Ddremark.json.${excludes}` : '@Ddremark.json'
  }

  const cap = row.source === 'huoyuan'
    ? 'Huoyuan'
    : row.source === 'order'
      ? 'Order'
      : row.source === 'orderform'
        ? 'Orderform'
        : 'Input'
  return `@${cap}.${row.field ?? ''}`
}

function compileParamsFromRows(rows: ParamRow[]) {
  const obj: Record<string, any> = {}
  for (const r of rows) {
    if (!r.key) continue
    obj[r.key] = compileTemplateValue(r)
  }
  return obj
}

function compileHeadersFromRows(rows: HeaderRow[]) {
  const obj: Record<string, string> = {}
  for (const r of rows) {
    if (!r.key) continue
    obj[r.key] = compileTemplateValue(r)
  }
  return obj
}

/** 将历史 headers_json 的 key/value 对回显为向导行。 */
function parseHeaderRow(key: string, rawValue: unknown): HeaderRow {
  const value = typeof rawValue === 'string' ? rawValue : String(rawValue)
  if (!value.startsWith('@')) {
    return { key, source: 'const', field: '', value, remarkMode: 'all' }
  }

  const parts = value.slice(1).split('.')
  const source = parts.shift()?.toLowerCase() || ''
  const field = parts.join('.')

  if (source === 'ddremark') {
    if (!field) {
      return { key, source: 'ddremark', remarkMode: 'all', field: '' }
    }
    if (field.toLowerCase() === 'json') {
      // @Ddremark.json 表示完整备注 JSON；只有带字段列表时才是排除模式。
      return { key, source: 'ddremark', remarkMode: 'all', field: '' }
    }
    if (field.toLowerCase().startsWith('json.')) {
      return { key, source: 'ddremark', remarkMode: 'exclude', field: field.slice(5) }
    }
    return { key, source: 'ddremark', remarkMode: 'extract', field }
  }

  if (['huoyuan', 'order', 'orderform', 'input'].includes(source) && field) {
    return { key, source: source as TemplateValueSource, field, value: '' }
  }

  // Unknown @... values are retained as fixed values for backward compatibility.
  return { key, source: 'const', field: '', value, remarkMode: 'all' }
}

function compileRespMapFromRows() {
  // query_order_batch（批量拉单同步）：输出分页游标 + 行映射 + 匹配键分组
  if (form.action === 'query_order_batch') {
    const rowMap: Record<string, string> = {}
    for (const r of respRowMapRows.value) {
      const key = (r.key || '').trim()
      const path = (r.path || '').trim()
      if (!key || !path) continue
      rowMap[key] = path
    }
    const matchKeys = respMatchKeyGroups.value
      .map((g) => g.fields.filter((f) => !!f))
      .filter((fields) => fields.length > 0)
    return {
      success_path: respSuccessPath.value.trim(),
      success_value: parseSuccessValue(),
      array_path: respArrayPath.value.trim(),
      pagination_mode: batchPaginationMode.value,
      next_offset_path: respNextOffsetPath.value.trim(),
      next_cursor_path: respNextCursorPath.value.trim(),
      has_more_path: respHasMorePath.value.trim(),
      offset_start: Math.max(0, Math.trunc(respOffsetStart.value || 0)),
      offset_step: Math.max(0, Math.trunc(respOffsetStep.value || 0)),
      page_start: Math.max(0, Math.trunc(respPageStart.value ?? 1)),
      initial_cursor: respInitialCursor.value,
      row_map: rowMap,
      match_keys: matchKeys
    }
  }
  // getclass（商品同步）：只输出 array_path + 6 字段映射
  if (form.action === 'getclass') {
    return {
      success_path: respSuccessPath.value,
      success_value: parseSuccessValue(),
      array_path: respArrayPath.value.trim(),
      map: { ...getclassMap.value }
    }
  }
  const m: Record<string, string> = {}
  for (const r of respMapRows.value) {
    if (!r.outKey) continue
    m[r.outKey] = r.path ?? ''
  }
  // ============= 👇 新增这部分：编译 match 字典 👇 =============
  const matchObj: Record<string, string> = {}
  for (const r of respMatchRows.value) {
    if (!r.key) continue
    matchObj[r.key] = r.value ?? ''
  }
  // ============= 👆 新增这部分 👆 =============
  return {
    success_path: respSuccessPath.value,
    success_value: parseSuccessValue(),
    // 👇 把这两个字段塞进返回对象里
    array_path: respArrayPath.value.trim(),
    match: matchObj,
    map: m,
    time_field: respTimeField.value.trim(),
    content_field: respContentField.value.trim(),
    log_type: respLogType.value
  }
}

function parseSuccessValue(): unknown {
  try {
    return JSON.parse(String(respSuccessValue.value))
  } catch {
    return respSuccessValue.value
  }
}

async function saveTemplate() {
  const payload: any = { ...form }
  payload.params_json = JSON.stringify(compileParamsFromRows(paramRows.value))
  payload.headers_json = JSON.stringify(compileHeadersFromRows(headerRows.value))
  payload.resp_map_json = JSON.stringify(compileRespMapFromRows())
  try {
    const _res = await http.post('/system/wk/tpl/save', payload)
    message.success('保存成功')
    refresh()
    visible.value = false
    return true
  } catch {
    return false
  }
}

const onAdd = () => {
  modalTitle.value = '新增模板'
  Object.assign(form, { id: undefined, hid: '', action: '', method: 'POST', path: '', encode: 'form', timeout_ms: 60000, retry: 0, enabled: true, remark: '', params_json: '{}', headers_json: '{}', resp_map_json: '{}' })
  respTimeField.value = ''
  batchValidationError.value = ''
  respSuccessPath.value = 'code'
  respSuccessValue.value = '1'
  respMapRows.value = [{ outKey: 'raw', path: '' }]
  rawReturn.value = true
  respContentField.value = ''
  respLogType.value = 'query'
  // 👇 新增清空逻辑
  respArrayPath.value = ''
  respMatchRows.value = []
  respNextOffsetPath.value = ''
  batchPaginationMode.value = 'offset'
  respNextCursorPath.value = ''
  respHasMorePath.value = ''
  respOffsetStart.value = 0
  respOffsetStep.value = 0
  respPageStart.value = 1
  respInitialCursor.value = ''
  respRowMapRows.value = []
  respMatchKeyGroups.value = []
  getclassMap.value = { cid: '', sort: '', name: '', cost: '', content: '', remarks: '' }
  paramRows.value = [{ key: '', source: 'const', field: '', value: '', remarkMode: 'all' }]
  headerRows.value = [createEmptyHeaderRow()]
  resetBatchTestInput()
  visible.value = true
}

const onMulDelete = () => {
  if (selectedKeys.value.length === 0) {
    return Message.warning('请选择要删除的模板')
  }
  const ids = selectedKeys.value.map((v: string | number) => Number(v)).filter((n) => !Number.isNaN(n))
  return handleDelete(() => tplAPI.delete({ ids }), {
    title: '确认删除',
    content: `确定要删除选中的 ${selectedKeys.value.length} 条数据吗？`,
    successTip: '批量删除成功！'
  })
}

function reset() {
  queryParams.hid = ''
  queryParams.action = ''
  search()
}

function onEdit(item: TemplateItem) {
  modalTitle.value = '编辑模板'
  batchValidationError.value = ''
  Object.assign(form, item)
  form.timeout_ms = Number(item.timeout_ms ?? 10000)
  form.retry = Number(item.retry ?? 0)
  form.enabled = Boolean(item.enabled)

  try {
    const pj = JSON.parse(form.params_json || '{}')
    paramRows.value = []
    for (const k in pj) {
      const v = pj[k]
      if (typeof v === 'string' && v.startsWith('@')) {
        const parts = v.slice(1).split('.')
        const src = parts[0].toLowerCase()
        const field = parts.slice(1).join('.')

        if (src === 'ddremark') {
          if (!field || field.toLowerCase() === 'json') {
            paramRows.value.push({ key: k, source: 'ddremark', remarkMode: 'all', field: '' })
          } else {
            const jsonMatch = field.match(/^json\.?(.*)$/)
            if (jsonMatch) {
              paramRows.value.push({ key: k, source: 'ddremark', remarkMode: 'exclude', field: jsonMatch[1] || '' })
            } else {
              paramRows.value.push({ key: k, source: 'ddremark', remarkMode: 'extract', field })
            }
          }
        } else {
          const sourceKey = src === 'huoyuan' ? 'huoyuan' : src === 'order' ? 'order' : src === 'orderform' ? 'orderform' : 'input'
          paramRows.value.push({ key: k, source: sourceKey as any, field, value: '' })
        }
      } else {
        paramRows.value.push({ key: k, source: 'const', field: '', value: String(v) })
      }
    }
  } catch {
    paramRows.value = [{ key: '', source: 'const', field: '', value: '', remarkMode: 'all' }]
  }

  try {
    const hj = JSON.parse(form.headers_json || '{}')
    if (hj && typeof hj === 'object' && !Array.isArray(hj)) {
      headerRows.value = Object.keys(hj).map((k) => parseHeaderRow(k, hj[k]))
    } else {
      headerRows.value = [createEmptyHeaderRow()]
    }
    if (headerRows.value.length === 0) headerRows.value = [createEmptyHeaderRow()]
  } catch {
    headerRows.value = [createEmptyHeaderRow()]
  }

  try {
    const rm = JSON.parse(form.resp_map_json || '{}')
    respSuccessPath.value = rm.success_path ?? 'code'
    respSuccessValue.value = typeof rm.success_value === 'object' && rm.success_value !== null
      ? JSON.stringify(rm.success_value) : String(rm.success_value ?? 1)
    respTimeField.value = rm.time_field || ''
    respContentField.value = rm.content_field || ''
    respLogType.value = rm.log_type || 'query'
    // ============= 👇 新增回显逻辑 👇 =============
    respArrayPath.value = rm.array_path || ''
    if (rm.match && typeof rm.match === 'object') {
      respMatchRows.value = Object.keys(rm.match).map((k) => ({ key: k, value: String(rm.match[k]) }))
    } else {
      respMatchRows.value = []
    }
    // query_order_batch（批量拉单同步）：回填游标、行映射与匹配键分组
    respNextOffsetPath.value = rm.next_offset_path || ''
    batchPaginationMode.value = ['offset', 'page', 'cursor', 'none'].includes(rm.pagination_mode) ? rm.pagination_mode : 'offset'
    respNextCursorPath.value = rm.next_cursor_path || ''
    respHasMorePath.value = rm.has_more_path || ''
    respOffsetStart.value = Number.isFinite(Number(rm.offset_start)) ? Math.max(0, Number(rm.offset_start)) : 0
    respOffsetStep.value = Number.isFinite(Number(rm.offset_step)) ? Math.max(0, Number(rm.offset_step)) : 0
    respPageStart.value = Number.isFinite(Number(rm.page_start)) ? Math.max(0, Number(rm.page_start)) : 1
    respInitialCursor.value = rm.initial_cursor == null ? '' : String(rm.initial_cursor)
    if (rm.row_map && typeof rm.row_map === 'object' && !Array.isArray(rm.row_map)) {
      respRowMapRows.value = Object.keys(rm.row_map).map((k) => ({ key: k, path: String(rm.row_map[k]) }))
    } else {
      respRowMapRows.value = []
    }
    if (Array.isArray(rm.match_keys)) {
      respMatchKeyGroups.value = rm.match_keys.map((g: unknown) => ({
        fields: Array.isArray(g) ? g.map((f) => String(f)) : []
      }))
    } else {
      respMatchKeyGroups.value = []
    }
    // getclass（商品同步）：回填 6 字段映射
    if (form.action === 'getclass' && rm.map && typeof rm.map === 'object') {
      getclassMap.value = {
        cid: String(rm.map.cid || ''),
        sort: String(rm.map.sort || ''),
        name: String(rm.map.name || ''),
        cost: String(rm.map.cost || ''),
        content: String(rm.map.content || ''),
        remarks: String(rm.map.remarks || '')
      }
    } else {
      getclassMap.value = { cid: '', sort: '', name: '', cost: '', content: '', remarks: '' }
    }
    // ============= 👆 新增回显逻辑 👆 =============
    respMapRows.value = rm.map ? Object.keys(rm.map).map((k) => ({ outKey: k, path: String(rm.map[k]) })) : [{ outKey: 'raw', path: '' }]
  } catch {
    respMapRows.value = [{ outKey: 'raw', path: '' }]
    respSuccessPath.value = 'code'
    respSuccessValue.value = '1'
    // 👇 异常时也清空
    respArrayPath.value = ''
    respMatchRows.value = []
    respNextOffsetPath.value = ''
    batchPaginationMode.value = 'offset'
    respNextCursorPath.value = ''
    respHasMorePath.value = ''
    respOffsetStart.value = 0
    respOffsetStep.value = 0
    respPageStart.value = 1
    respInitialCursor.value = ''
    respRowMapRows.value = []
    respMatchKeyGroups.value = []
  }

  rawReturn.value = respMapRows.value.some((r) => r.outKey === 'raw')
  resetBatchTestInput()
  visible.value = true
}

function validateBatchConfig(): string {
  if (form.action !== 'query_order_batch') return ''
  if (batchPaginationMode.value === 'cursor' && !respNextCursorPath.value.trim()) return 'Cursor 游标模式需要填写下一页令牌路径。'
  if (![respOffsetStart.value, respOffsetStep.value, respPageStart.value].every((value) => Number.isSafeInteger(value) && value >= 0)) {
    return '起始偏移量、偏移步长和起始页码须为非负整数。'
  }
  const map = new Map<string, string>()
  for (const row of respRowMapRows.value) {
    const key = row.key.trim()
    if (!key || !row.path.trim()) return '请填写每一行的本地订单字段和上游路径，或删除空行。'
    if (!batchRowFieldOptions.some((option) => option.value === key)) return `不支持本地字段 ${key}，请从列表中选择。`
    if (map.has(key)) return `本地字段 ${key} 重复配置，请保留一个映射。`
    map.set(key, row.path.trim())
  }
  if (map.size === 0) return '请至少配置订单匹配字段和需要回写的字段。'
  if (!['yid', 'status', 'remarks', 'process', 'examStartTime', 'examEndTime'].some((key) => map.has(key))) return '请至少配置一个可回写字段，例如状态、进度或上游订单号。'
  const groups = respMatchKeyGroups.value.length
    ? respMatchKeyGroups.value.map((group) => group.fields)
    : [['yid'], ['user', 'pass', 'kcname']]
  if (respMatchKeyGroups.value.length) {
    for (const [index, group] of groups.entries()) {
      if (!group.length) return `请为第 ${index + 1} 组选择匹配字段，或删除空组。`
      const missing = group.filter((field) => !map.has(field) || !batchMatchFieldOptions.some((option) => option.value === field))
      if (missing.length) return `第 ${index + 1} 组匹配字段缺少有效行映射：${missing.join('、')}。`
    }
  } else if (!groups.some((group) => group.every((field) => map.has(field)))) {
    return '默认匹配需要 yid，或 user、pass、kcname 三项映射；也可自行添加匹配键分组。'
  }
  for (const row of [...paramRows.value, ...headerRows.value]) {
    if (!row.key.trim()) continue
    if (!['const', 'huoyuan', 'input'].includes(row.source)) return `批量请求参数 ${row.key} 只能使用固定值、货源或输入来源。`
    if (row.source !== 'const' && !getFieldOptions(row.source).some((field) => field.value === row.field)) return `请为 ${row.key} 选择有效的来源字段。`
  }
  return ''
}

async function save() {
  if (saveLoading.value) return false
  if (!modalFormRef.value) return false
  const errors = await modalFormRef.value.validate()
  if (errors) return false
  batchValidationError.value = validateBatchConfig()
  if (batchValidationError.value) {
    Message.error(batchValidationError.value)
    return false
  }
  saveLoading.value = true
  try {
    return await saveTemplate()
  } finally {
    saveLoading.value = false
  }
}

function onDelete(item: TemplateItem) {
  if (!item.id) return
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除「${getActionName(item.action)}」吗？`,
    okText: '确定',
    cancelText: '取消',
    onOk: () => handleDelete(() => tplAPI.delete({ ids: [Number(item.id)] }), { showModal: false })
  })
}

onMounted(() => loadHuoyuanList())
</script>

<template>
  <GiPageLayout margin>
    <a-row justify="space-between" style="margin-bottom:12px;">
      <a-space wrap>
        <GiButton type="add" @click="onAdd" />
        <GiButton type="delete" @click="onMulDelete" />
      </a-space>
      <a-space wrap>
        <a-input-group>
          <a-select v-model="queryParams.status" :options="statusOptions" placeholder="请选择状态" allow-clear style="width: 120px" />
          <a-input v-model="queryParams.hid" placeholder="请输入渠道(hid)搜索" allow-clear style="width: 250px">
            <template #prefix><icon-search /></template>
          </a-input>
        </a-input-group>
        <GiButton type="search" @click="search" />
        <GiButton type="reset" @click="reset" />
      </a-space>
    </a-row>

    <a-table ref="tableRef" v-model:selected-keys="selectedKeys" class="gi_table" row-key="id" :bordered="{ cell: true }" :data="tableData"
      :loading="loading" :pagination="pagination" :scroll="tableScroll" :virtual-list-props="virtualProps"
      :row-selection="{ type: 'checkbox', showCheckedAll: true }">
      <template #columns>
        <a-table-column title="渠道" :width="260">
          <template #cell="{ record }">{{ getHuoyuanName(record.hid) }}({{ record.hid }})</template>
        </a-table-column>
        <a-table-column title="动作" :width="160">
          <template #cell="{ record }">{{ getActionName(record.action) }}</template>
        </a-table-column>
        <a-table-column title="方法" data-index="method" :width="120"></a-table-column>
        <a-table-column title="路径" data-index="path" :width="300"></a-table-column>
        <a-table-column title="编码" data-index="encode" :width="120"></a-table-column>
        <a-table-column title="超时(ms)" data-index="timeout_ms" :width="120"></a-table-column>
        <a-table-column title="启用" :width="100" align="center">
          <template #cell="{ record }"><GiCellStatus :status="record.enabled ? 1 : 0" /></template>
        </a-table-column>
        <a-table-column title="操作" :width="90" align="center" :fixed="fixed">
          <template #cell="{ record }">
            <a-dropdown trigger="click">
              <a-button type="primary" size="mini">
                操作 <IconDown />
              </a-button>
              <template #content>
                <a-doption v-throttle-click @click="onEdit(record)">
                  <IconEdit /> 编辑
                </a-doption>
                <a-doption v-throttle-click @click="onDelete(record)">
                  <IconDelete /> 删除
                </a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
    </a-table>

    <a-modal v-model:visible="visible" :title="modalTitle" width="800px" :modal-style="{ maxWidth: 'calc(100vw - 24px)' }" :mask-closable="false"
      :body-style="{ maxHeight: '75vh', overflowY: 'auto' }" @before-ok="save" @close="() => visible = false">
      <a-form ref="formRef" :model="form" :rules="rules" size="medium" layout="vertical">
<a-divider orientation="left">基本配置</a-divider>
        <a-row :gutter="16">
          <a-col :span="12">
            <a-form-item label="渠道" field="hid">
              <a-select v-model="form.hid" :options="hidOptions" placeholder="请选择渠道" />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="动作" field="action">
              <a-select v-model="form.action" :options="actionOptions" placeholder="请选择或输入动作" allow-create filterable />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="请求方法">
              <a-select v-model="form.method" :options="methodOptions" />
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="编码格式">
              <a-select v-model="form.encode" :options="encodeOptions" />
            </a-form-item>
          </a-col>
          <a-col :span="24">
            <a-form-item label="请求路径 (Path)" field="path">
              <a-input v-model="form.path" placeholder="例如：/api/v1/order" />
            </a-form-item>
          </a-col>
          <a-col :span="8">
            <a-form-item label="超时时间 (ms)">
              <a-input-number v-model="form.timeout_ms" />
            </a-form-item>
          </a-col>
          <a-col :span="8">
            <a-form-item label="重试次数">
              <a-input-number v-model="form.retry" />
            </a-form-item>
          </a-col>
          <a-col :span="8">
            <a-form-item label="是否启用">
              <a-switch v-model="form.enabled" />
            </a-form-item>
          </a-col>
          <a-col :span="24">
            <a-form-item label="备注说明">
              <a-input v-model="form.remark" placeholder="填写模板用途或备注" />
            </a-form-item>
          </a-col>
        </a-row>

        <a-divider orientation="left">请求参数</a-divider>
        <TemplateParamRow
          v-for="(row, idx) in paramRows"
          :key="`p${idx}`"
          :model-value="row"
          :source-options="sourceOptions"
          :field-options="getFieldOptions(row.source)"
          @remove="paramRows.splice(idx, 1)"
        />
        <a-button type="outline" style="margin-bottom: 16px;" @click="paramRows.push({ key: '', source: 'const', field: '', value: '', remarkMode: 'all' })">
          + 添加参数
        </a-button>

        <a-divider orientation="left">请求头 (Headers)</a-divider>
        <div style="margin: -4px 0 12px; font-size: 13px; color: var(--color-text-3);">
          Header 值支持与请求参数相同的来源占位符，例如 <code>@Huoyuan.user</code>、<code>@Huoyuan.pass</code>；固定值也支持拼接占位符（如 <code>Bearer @Huoyuan.pass</code>）。
        </div>
        <TemplateHeaderRow
          v-for="(h, hi) in headerRows"
          :key="`h${hi}`"
          :model-value="h"
          :source-options="sourceOptions"
          :field-options="getFieldOptions(h.source)"
          @remove="headerRows.splice(hi, 1)"
        />
        <a-button type="outline" style="margin-bottom: 16px;" @click="headerRows.push(createEmptyHeaderRow())">
          + 添加请求头
        </a-button>

        <BatchSyncConfig
          v-if="form.action === 'query_order_batch'"
          :config="batchSyncConfig"
          :validation-error="batchValidationError"
          @fill-example="fillBatchMappingExample"
        />

        <GetclassConfig v-if="form.action === 'getclass'" :config="getclassConfig" />

        <ResponseMappingConfig v-else-if="form.action !== 'query_order_batch'" :config="responseMappingConfig" />
</a-form>

      <template #footer>
        <div style="text-align:right;">
          <a-button @click="() => visible = false">取消</a-button>
          <a-button status="success" style="margin-left:8px" :loading="testLoading" :disabled="saveLoading" @click="testTemplate">连通测试</a-button>
          <a-button type="primary" style="margin-left:8px" :loading="saveLoading" :disabled="testLoading" @click="save">保存模板</a-button>
        </div>
      </template>
    </a-modal>

    <TestResultModal v-model:visible="testResultVisible" :result="testResult" />
  </GiPageLayout>
</template>

<style scoped>
.batch-config-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin-bottom: 8px;
}

/* 适度调宽表单元素的行高，让视觉上更舒服 */
:deep(.arco-form-item) {
  margin-bottom: 16px;
}
</style>
