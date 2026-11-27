<template>
  <a-modal
    v-model:visible="visible"
    title="导出订单"
    :ok-text="exportMode === 'text' ? '关闭' : '导出'"
    :cancel-text="exportMode === 'text' ? undefined : '取消'"
    :mask-closable="false"
    class="order-export-modal"
    :width="exportMode === 'text' ? '90vw' : '90vw'"
    :modal-style="{ maxWidth: exportMode === 'text' ? '720px' : '560px' }"
    @ok="handleExport"
    @cancel="handleCancel"
  >
    <!-- 导出模式选择 -->
    <div v-if="!exportMode" class="export-mode-selection">
      <a-row :gutter="[12, 12]">
        <a-col :xs="24" :sm="8">
          <div class="mode-card" @click="selectMode('text')">
            <IconEye class="mode-icon" />
            <div class="mode-title">文本弹窗</div>
            <div class="mode-desc">预览导出内容，可复制</div>
          </div>
        </a-col>
        <a-col :xs="24" :sm="8">
          <div class="mode-card" @click="selectMode('txt')">
            <IconFile class="mode-icon" />
            <div class="mode-title">TXT 文件</div>
            <div class="mode-desc">导出为纯文本文件</div>
          </div>
        </a-col>
        <a-col :xs="24" :sm="8">
          <div class="mode-card" @click="selectMode('excel')">
            <IconExport class="mode-icon" />
            <div class="mode-title">Excel 表格</div>
            <div class="mode-desc">导出为 Excel 文件</div>
          </div>
        </a-col>
      </a-row>
    </div>

    <!-- 列选择界面 -->
    <div v-else-if="exportMode !== 'text' || !previewContent" class="column-selection">
      <div class="section-header">
        <span class="section-title">选择导出列</span>
        <a-space size="small">
          <a-button type="text" size="small" @click="selectAll">全选</a-button>
          <a-button type="text" size="small" @click="deselectAll">取消全选</a-button>
        </a-space>
      </div>

      <div class="column-list">
        <a-checkbox-group v-model="selectedColumns" class="checkbox-group-wrap">
          <a-row :gutter="[8, 8]">
            <a-col v-for="col in availableColumns" :key="col.key" :xs="24" :sm="12">
              <a-checkbox :value="col.key" class="column-checkbox">
                {{ col.title }}
              </a-checkbox>
            </a-col>
          </a-row>
        </a-checkbox-group>
      </div>

      <!-- 导出按钮（仅非文本模式显示） -->
      <div v-if="exportMode !== 'text'" class="export-actions">
        <a-button type="primary" :disabled="selectedColumns.length === 0" @click="handleExport">
          确认导出
        </a-button>
        <a-button @click="backToModeSelect">返回</a-button>
      </div>

      <!-- 文本模式切换按钮 -->
      <div v-if="exportMode === 'text' && selectedColumns.length > 0" class="export-actions">
        <a-button type="primary" @click="generatePreview">生成预览</a-button>
        <a-button @click="backToModeSelect">返回</a-button>
      </div>
    </div>

    <!-- 文本预览界面 -->
    <div v-else class="text-preview">
      <div class="preview-header">
        <span class="section-title">预览内容</span>
        <a-button type="primary" size="small" @click="copyToClipboard">
          <IconCopy /> 复制
        </a-button>
      </div>
      <a-textarea
        :model-value="previewContent"
        readonly
        :auto-size="{ minRows: 10, maxRows: 20 }"
        class="preview-textarea"
      />
      <div class="preview-actions">
        <a-button @click="previewContent = ''; backToColumnSelect()">返回修改</a-button>
        <a-button type="primary" @click="handleExport">导出为 TXT</a-button>
      </div>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import {
  IconCopy,
  IconExport,
  IconEye,
  IconFile
} from '@arco-design/web-vue/es/icon'
import { computed, ref } from 'vue'

defineOptions({ name: 'OrderExportModal' })

const props = withDefaults(defineProps<Props>(), {
  visible: false,
  orders: () => []
})

const emit = defineEmits<{
  (e: 'update:visible', visible: boolean): void
}>()

interface ColumnConfig {
  key: string
  title: string
  defaultChecked?: boolean
}

interface Props {
  visible: boolean
  orders: Array<Record<string, any>>
}

const visible = computed({
  get: () => props.visible,
  set: (val) => emit('update:visible', val)
})

// 可选列配置（已移除 uid、cost、dockstatus、kcid、examStartTime、examEndTime、remarks）
const availableColumns: ColumnConfig[] = [
  { key: 'oid', title: '订单号', defaultChecked: true },
  { key: 'ptname', title: '平台', defaultChecked: true },
  { key: 'school', title: '学校', defaultChecked: true },
  { key: 'user', title: '账号', defaultChecked: true },
  { key: 'pass', title: '密码' },
  { key: 'kcname', title: '课程名称', defaultChecked: true },
  { key: 'status', title: '订单状态', defaultChecked: true },
  { key: 'process', title: '进度', defaultChecked: true },
  { key: 'addtime', title: '下单时间' }
]

// 状态
const exportMode = ref<'text' | 'txt' | 'excel' | ''>('')
const selectedColumns = ref<string[]>([])
const previewContent = ref('')

// 选择导出模式
function selectMode(mode: 'text' | 'txt' | 'excel') {
  exportMode.value = mode
  // 默认选中带 defaultChecked: true 的列
  selectedColumns.value = availableColumns.filter((col) => col.defaultChecked).map((col) => col.key)
}

// 返回模式选择
function backToModeSelect() {
  exportMode.value = ''
  previewContent.value = ''
}

// 返回列选择
function backToColumnSelect() {
  previewContent.value = ''
}

// 全选
function selectAll() {
  selectedColumns.value = availableColumns.map((col) => col.key)
}

// 取消全选
function deselectAll() {
  selectedColumns.value = []
}

// 生成预览内容
function generatePreview() {
  if (selectedColumns.value.length === 0) {
    Message.warning('请先选择要导出的列')
    return
  }

  const colConfigs = availableColumns.filter((col) => selectedColumns.value.includes(col.key))
  const lines: string[] = []

  // 表头
  const headers = colConfigs.map((col) => col.title).join('\t')
  lines.push(headers)

  // 数据行
  for (const order of props.orders) {
    const row = colConfigs
      .map((col) => {
        let value = order[col.key]
        // 处理空值
        if (value === undefined || value === null) {
          value = ''
        }
        // 处理特殊字符（制表符、换行符）
        if (typeof value === 'string') {
          value = value.replace(/[\t\n\r]/g, ' ')
        }
        return value
      })
      .join('\t')
    lines.push(row)
  }

  previewContent.value = lines.join('\n')
}

// 复制到剪贴板
async function copyToClipboard() {
  try {
    await navigator.clipboard.writeText(previewContent.value)
    Message.success('已复制到剪贴板')
  } catch {
    // 降级方案
    const textarea = document.createElement('textarea')
    textarea.value = previewContent.value
    textarea.style.position = 'fixed'
    textarea.style.opacity = '0'
    document.body.appendChild(textarea)
    textarea.select()
    document.execCommand('copy')
    document.body.removeChild(textarea)
    Message.success('已复制到剪贴板')
  }
}

// 导出处理
async function handleExport() {
  if (selectedColumns.value.length === 0) {
    Message.warning('请先选择要导出的列')
    return
  }

  // 如果是文本预览模式，先生成预览
  if (exportMode.value === 'text' && !previewContent.value) {
    generatePreview()
    return
  }

  const colConfigs = availableColumns.filter((col) => selectedColumns.value.includes(col.key))

  // 生成导出内容
  const lines: string[] = []
  const headers = colConfigs.map((col) => col.title).join('\t')
  lines.push(headers)

  for (const order of props.orders) {
    const row = colConfigs
      .map((col) => {
        let value = order[col.key]
        if (value === undefined || value === null) {
          value = ''
        }
        if (typeof value === 'string') {
          value = value.replace(/[\t\n\r]/g, ' ')
        }
        return value
      })
      .join('\t')
    lines.push(row)
  }

  const content = lines.join('\n')
  const filename = `订单导出_${new Date().toLocaleDateString()}`

  if (exportMode.value === 'excel') {
    // 导出 Excel
    try {
      const XLSX = await import('xlsx')
      const ws = XLSX.utils.aoa_to_sheet(lines.map((line) => line.split('\t')))
      const wb = XLSX.utils.book_new()
      XLSX.utils.book_append_sheet(wb, ws, '订单数据')
      XLSX.writeFile(wb, `${filename}.xlsx`)
      Message.success('导出成功')
      handleCancel()
    } catch {
    }
  } else {
    // 导出 TXT
    const blob = new Blob([content], { type: 'text/plain;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${filename}.txt`
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
    URL.revokeObjectURL(url)
    Message.success('导出成功')
    handleCancel()
  }
}

// 取消
function handleCancel() {
  visible.value = false
  exportMode.value = ''
  selectedColumns.value = []
  previewContent.value = ''
}
</script>

<style lang="scss" scoped>
.export-mode-selection {
  padding: 8px 0;
}

.mode-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  height: 100%;
  min-height: 120px;
  padding: 20px 12px;
  cursor: pointer;
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  transition: all 0.2s ease;

  &:hover {
    background: var(--color-primary-light-1);
    border-color: rgb(var(--primary-6));
  }

  .mode-icon {
    margin-bottom: 8px;
    font-size: 32px;
    color: rgb(var(--primary-6));
  }

  .mode-title {
    margin-bottom: 4px;
    font-size: 15px;
    font-weight: 500;
    color: var(--color-text-1);
  }

  .mode-desc {
    font-size: 12px;
    color: var(--color-text-3);
    text-align: center;
  }
}

.section-header {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.section-title {
  font-size: 14px;
  font-weight: 500;
  color: var(--color-text-1);
}

.column-list {
  max-height: 320px;
  padding: 12px;
  overflow-y: auto;
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
}

.checkbox-group-wrap {
  width: 100%;
}

.column-checkbox {
  padding: 8px 12px;
  margin: 0;
  border-radius: 4px;

  &:hover {
    background: var(--color-fill-2);
  }
}

.export-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  justify-content: center;
  padding-top: 16px;
  margin-top: 16px;
  border-top: 1px solid var(--color-border-2);

  .arco-btn {
    min-width: 80px;
    height: 36px;
  }
}

.preview-header {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.preview-textarea {
  font-family: Monaco, Menlo, Consolas, monospace;
  font-size: 12px;
  line-height: 1.6;
}

.preview-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  justify-content: center;
  padding-top: 16px;
  margin-top: 16px;
  border-top: 1px solid var(--color-border-2);

  .arco-btn {
    min-width: 80px;
    height: 36px;
  }
}

:deep(.arco-checkbox-label) {
  margin-bottom: 0;
  user-select: none;
}

:deep(.arco-checkbox) {
  width: 100%;
}

:deep(.arco-checkbox-icon) {
  margin-right: 8px;
}
</style>

<style lang="scss">
// 全局样式，解决移动端横向滚动问题
.order-export-modal {
  overflow: hidden;

  .arco-modal-content {
    overflow: hidden;
  }

  .arco-modal-body {
    max-width: 100%;
    overflow-x: hidden;
  }
}
</style>
