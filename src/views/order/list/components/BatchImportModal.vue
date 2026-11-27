<template>
  <a-modal
    :visible="visible"
    title="批量导入补刷"
    :width="isMobile ? '100%' : '720px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :footer="importResult === null"
    ok-text="提交补刷"
    cancel-text="关闭"
    :ok-loading="loading"
    @ok="handleSubmit"
    @cancel="handleClose"
    @update:visible="emit('update:visible', $event)"
  >
    <!-- 未提交状态：配置 + 上传 + 预览 -->
    <div v-if="importResult === null" class="batch-import-form">
      <div class="batch-import-form__tip">
        <span style=" font-size: 12px;color: var(--color-text-3);">上传 Excel 文件（.xlsx / .xls / .csv），第一行视为表头，数据从第二行开始匹配</span>
      </div>
      <div class="batch-import-form__mode">
        <div class="batch-import-form__label">匹配模式 <span class="required">*</span></div>
        <a-radio-group v-model="importMode" type="button">
          <a-radio value="user_pass_kcname">账号 + 密码 + 科目</a-radio>
          <a-radio value="user_kcname">账号 + 科目</a-radio>
          <a-radio value="school_user_pass_kcname">学校 + 账号 + 密码 + 科目</a-radio>
        </a-radio-group>
        <div class="batch-import-form__mode-desc">
          <span v-if="importMode === 'user_pass_kcname'">Excel 第一列=账号，第二列=密码，第三列=科目（无学校列）</span>
          <span v-else-if="importMode === 'user_kcname'">Excel 第一列=账号，第二列=科目（无学校列）</span>
          <span v-else>Excel 第一列=学校，第二列=账号，第三列=密码，第四列=科目</span>
        </div>
      </div>
      <div class="batch-import-form__upload">
        <input
          ref="fileInputRef"
          type="file"
          accept=".xlsx,.xls,.csv"
          style="display:none"
          @change="handleFileChange"
        />
        <a-button type="secondary" @click="fileInputRef?.click()">
          <template #icon><IconUpload /></template>
          选择 Excel 文件
        </a-button>
        <span v-if="fileName" style="margin-left: 12px; font-size: 13px; color: var(--color-text-2);">
          {{ fileName }}
        </span>
      </div>
      <div v-if="rows.length > 0" class="batch-import-form__preview">
        <div class="batch-import-form__preview-title">
          预览（前5条数据，共{{ dataRows.length }}条；不含表头）
        </div>
        <a-table
          :columns="previewColumns"
          :data="previewData"
          :pagination="false"
          size="small"
          :scroll="{ y: 200 }"
          border
        />
      </div>
      <div v-if="errorMsg" class="batch-import-form__error">
        <span style="color: #f53f3c;">{{ errorMsg }}</span>
      </div>
    </div>

    <!-- 已提交状态：结果显示 -->
    <div v-else class="batch-import-result">
      <a-result
        :status="importResult.submitted ? 'success' : 'warning'"
        :title="importResult.submitted ? '已提交补刷' : '提交失败'"
        :sub-title="`共 ${importResult.total} 条，解析成功 ${importResult.success_count} 条，失败 ${importResult.fail_count} 条`"
      />
      <a-table
        v-if="importResult.details && importResult.details.length > 0"
        :columns="resultColumns"
        :data="importResult.details"
        :pagination="{ pageSize: 10 }"
        size="small"
        border
        :scroll="{ y: 300 }"
      />
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { Message, Tag } from '@arco-design/web-vue'
import { IconUpload } from '@arco-design/web-vue/es/icon'
import { computed, h, ref, watch } from 'vue'
import { batchImportRefresh } from '@/apis/order/list'
import { useDevice } from '@/hooks'

interface ImportDetail {
  school: string
  user: string
  pass: string
  kcname: string
  oid: string
  found: boolean
  reason: string
}

interface ImportResult {
  total: number
  success_count: number
  fail_count: number
  submitted: boolean
  details: ImportDetail[]
}

const props = defineProps<{
  visible: boolean
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const { isMobile } = useDevice()

const loading = ref(false)
const importMode = ref('user_pass_kcname')
const fileInputRef = ref<HTMLInputElement | null>(null)
const fileName = ref('')
const rows = ref<string[][]>([])
const errorMsg = ref('')
const importResult = ref<ImportResult | null>(null)

watch(() => props.visible, (val) => {
  if (val) resetState()
})

function resetState() {
  importMode.value = 'user_pass_kcname'
  fileName.value = ''
  rows.value = []
  errorMsg.value = ''
  importResult.value = null
}

function normalizeRow(row: unknown[]): string[] {
  return row.map((c) => String(c ?? '').trim())
}

const dataRows = computed(() => {
  const all = rows.value
  if (all.length < 2) return []
  return all.slice(1).map(normalizeRow)
})

const previewData = computed(() => {
  const mode = importMode.value
  return dataRows.value.slice(0, 5).map((row) => {
    if (mode === 'user_pass_kcname') return { school: '', user: row[0] ?? '', pass: row[1] ?? '', kcname: row[2] ?? '' }
    if (mode === 'user_kcname') return { school: '', user: row[0] ?? '', pass: '', kcname: row[1] ?? '' }
    return { school: row[0] ?? '', user: row[1] ?? '', pass: row[2] ?? '', kcname: row[3] ?? '' }
  })
})

const previewColumns = computed(() => {
  const mode = importMode.value
  if (mode === 'user_pass_kcname') return [{ title: '账号', dataIndex: 'user' }, { title: '密码', dataIndex: 'pass' }, { title: '科目', dataIndex: 'kcname' }]
  if (mode === 'user_kcname') return [{ title: '账号', dataIndex: 'user' }, { title: '科目', dataIndex: 'kcname' }]
  return [{ title: '学校', dataIndex: 'school' }, { title: '账号', dataIndex: 'user' }, { title: '密码', dataIndex: 'pass' }, { title: '科目', dataIndex: 'kcname' }]
})

const resultColumns = [
  { title: '学校', dataIndex: 'school', width: 150, ellipsis: true },
  { title: '账号', dataIndex: 'user', width: 120, ellipsis: true },
  { title: '密码', dataIndex: 'pass', width: 120, ellipsis: true },
  { title: '科目', dataIndex: 'kcname', width: 150, ellipsis: true },
  { title: '匹配订单号', dataIndex: 'oid', width: 160, ellipsis: true },
  {
    title: '状态',
    dataIndex: 'status',
    width: 100,
    render: ({ record }: any) => h(Tag, { color: record.found ? 'green' : 'red' }, { default: () => record.found ? '已匹配' : record.reason })
  }
]

async function handleFileChange(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return

  fileName.value = file.name
  errorMsg.value = ''
  rows.value = []

  try {
    const XLSX = await import('xlsx')
    const data = await file.arrayBuffer()
    const wb = XLSX.read(data, { type: 'array', cellDates: true })
    const sheet = wb.Sheets[wb.SheetNames[0]]
    const raw: any[][] = XLSX.utils.sheet_to_json(sheet, { header: 1, defval: '' })
    const filtered = raw.filter((row) => row.some((cell) => cell !== '' && cell !== null && cell !== undefined))
    if (filtered.length < 2) {
      errorMsg.value = 'Excel 数据不足（需包含表头+至少1行数据）'
      return
    }
    rows.value = filtered
  } catch {
    errorMsg.value = '解析 Excel 失败，请确认文件格式正确'
  }

  input.value = ''
}

async function handleSubmit() {
  if (rows.value.length === 0) {
    Message.warning('请先上传 Excel 文件')
    return
  }
  if (dataRows.value.length === 0) {
    Message.warning('没有可匹配的数据行（请保留表头并至少一行数据）')
    return
  }

  loading.value = true
  try {
    const res = await batchImportRefresh(importMode.value, dataRows.value)
    const data = (res as any).data
    if (data) {
      importResult.value = data
      Message.success(data.submitted ? '已提交补刷' : '未找到可补刷的订单')
      emit('success')
    }
  } catch {
    // 错误消息由 http 拦截器统一提示
  } finally {
    loading.value = false
  }
}

function handleClose() {
  resetState()
  emit('update:visible', false)
}
</script>

<style scoped lang="scss">
.batch-import-form {
  display: flex;
  flex-direction: column;
  gap: 16px;

  &__tip {
    padding: 8px 12px;
    background: var(--color-fill-1);
    border: 1px solid var(--color-border-2);
    border-radius: 6px;
  }

  &__mode {
    &-desc {
      padding-left: 2px;
      margin-top: 6px;
      font-size: 12px;
      color: var(--color-text-3);
    }
  }

  &__label {
    margin-bottom: 8px;
    font-size: 14px;
    color: var(--color-text-1);

    .required {
      margin-left: 4px;
      color: #f53f3c;
    }
  }

  &__upload {
    display: flex;
    align-items: center;
  }

  &__preview {
    &-title {
      margin-bottom: 8px;
      font-size: 13px;
      color: var(--color-text-2);
    }
  }

  &__error {
    padding: 8px 12px;
    font-size: 13px;
    background: #fff1f0;
    border: 1px solid #ffccc7;
    border-radius: 6px;
  }
}

.batch-import-result {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
</style>
