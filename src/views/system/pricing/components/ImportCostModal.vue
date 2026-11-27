<template>
  <a-modal
    v-model:visible="visible"
    title="导入成本"
    :width="700"
    :mask-closable="false"
    :footer="false"
    @cancel="visible = false"
  >
    <div style="margin-bottom: 16px">
      <a-upload
        :auto-upload="false"
        accept=".xlsx,.xls"
        :limit="1"
        @change="onFileChange"
      >
        <template #upload-button>
          <a-button>选择 Excel 文件</a-button>
        </template>
      </a-upload>
    </div>

    <!-- 预览表格 -->
    <a-table
      v-if="parsedRows.length"
      :data="parsedRows"
      row-key="cid"
      :bordered="{ cell: true }"
      :pagination="false"
      size="small"
      style="margin-bottom: 16px"
    >
      <template #columns>
        <a-table-column title="商品ID" data-index="cid" :width="90" align="center"></a-table-column>
        <a-table-column title="成本价" data-index="cost_price" :width="100" align="center"></a-table-column>
        <a-table-column title="备注" data-index="remark" :width="200"></a-table-column>
      </template>
    </a-table>

    <a-space>
      <a-button type="primary" :loading="importLoading" :disabled="!parsedRows.length" @click="onImport">导入</a-button>
      <span v-if="parsedRows.length">共 {{ parsedRows.length }} 条</span>
    </a-space>
  </a-modal>
</template>

<script setup lang="ts">
import type { FileItem } from '@arco-design/web-vue'
import { Message } from '@arco-design/web-vue'
import { pricingProductAPI } from '@/apis/system/pricing'

defineOptions({ name: 'PricingImportCostModal' })

const visible = defineModel<boolean>('visible', { default: false })

const emit = defineEmits<{
  (e: 'success'): void
}>()

interface ParsedRow {
  cid: number
  cost_price: string
  remark?: string
}

const parsedRows = ref<ParsedRow[]>([])
const importLoading = ref(false)

const parseFile = (file: File): Promise<ParsedRow[]> => {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = async (e) => {
      try {
        // xlsx 体积大，解析时才动态加载（与其他导入模块保持一致）
        const XLSX = await import('xlsx')
        const data = new Uint8Array(e.target?.result as ArrayBuffer)
        const workbook = XLSX.read(data, { type: 'array' })
        const sheetName = workbook.SheetNames[0]
        const sheet = workbook.Sheets[sheetName]
        const rows = XLSX.utils.sheet_to_json<Record<string, unknown>>(sheet)
        const result: ParsedRow[] = rows.map((row) => ({
          cid: Number(row['cid'] ?? row['商品ID'] ?? 0),
          cost_price: String(row['cost_price'] ?? row['成本价'] ?? ''),
          remark: row['remark'] != null ? String(row['remark']) : (row['备注'] != null ? String(row['备注']) : undefined)
        })).filter((r) => r.cid > 0)
        resolve(result)
      } catch (err) {
        reject(err)
      }
    }
    reader.onerror = reject
    reader.readAsArrayBuffer(file)
  })
}

const onFileChange = async (fileList: FileItem[], fileItem: FileItem) => {
  if (!fileList.length || !fileItem.file) {
    parsedRows.value = []
    return
  }
  try {
    parsedRows.value = await parseFile(fileItem.file)
  } catch {
    Message.error('文件解析失败，请确认格式正确')
    parsedRows.value = []
  }
}

const onImport = async () => {
  importLoading.value = true
  try {
    const res = await pricingProductAPI.importCost({ rows: parsedRows.value })
    Message.success(`导入成功：${res.data.affected} 条`)
    emit('success')
    visible.value = false
    parsedRows.value = []
  } catch {
    // ignore
  } finally {
    importLoading.value = false
  }
}

watch(visible, (val) => {
  if (!val) parsedRows.value = []
})
</script>
