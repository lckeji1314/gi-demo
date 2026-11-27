<template>
  <a-modal v-model:visible="visible" title="批量下单" width="calc(100% - 32px)" :modal-style="{ maxWidth: '800px' }" :mask-closable="false"
    :fullscreen="isMobile" :closable="!loading" :esc-to-close="!loading" unmount-on-close @before-cancel="() => !loading">
    <a-space direction="vertical" fill :size="16">
      <template v-if="!reviewing">
        <OrderFields ref="OrderFieldsRef" :model-value="form" :projects="projects" batch @update:model-value="(value) => Object.assign(form, value)" />
        <a-form :model="batch" layout="vertical">
          <a-form-item label="批量账号（最多100行）" required>
            <a-textarea v-model="batch.content" :auto-size="{ minRows: 5, maxRows: 10 }" placeholder="每行：账号或姓名 密码或学号。需要身份、设备时依次追加在后面。" />
            <template #extra>当前格式：{{ columns.join(' / ') }}。含空格的设备信息请使用 Tab 分隔各列。</template>
          </a-form-item>
        </a-form>
      </template>
      <template v-else>
        <a-alert type="info">共 {{ rows.length }} 笔订单，按行提交。需要开通的账号请先通过单笔下单完成开通。</a-alert>
        <PriceSummary title="本批次已通过预检查的订单费用" :amount="total" />
        <a-table :data="rows" row-key="requestId" :pagination="false" :scroll="{ y: 320 }">
          <template #columns>
            <a-table-column title="行" :width="50"><template #cell="{ rowIndex }">{{ rowIndex + 1 }}</template></a-table-column>
            <a-table-column title="账号 / 姓名"><template #cell="{ record }">{{ record.form.account }}</template></a-table-column>
            <a-table-column title="费用" :width="100"><template #cell="{ record }">{{ record.quote ? `¥ ${record.quote.amount}` : '—' }}</template></a-table-column>
            <a-table-column title="结果"><template #cell="{ record }"><a-typography-text :type="record.state === 'failed' ? 'danger' : undefined">{{ record.message }}</a-typography-text></template></a-table-column>
          </template>
        </a-table>
      </template>
    </a-space>
    <template #footer>
      <a-space wrap>
        <a-button :disabled="loading" @click="visible = false">{{ submitted ? '完成' : '取消' }}</a-button>
        <a-button v-if="reviewing && !submitted" :disabled="loading" @click="reviewing = false">返回修改</a-button>
        <a-button v-if="!reviewing" type="primary" :loading="loading" @click="precheck">预检查并计算费用</a-button>
        <a-button v-else-if="!submitted" type="primary" :loading="loading" :disabled="!allReady" @click="confirm">确认支付并提交 {{ rows.length }} 笔订单</a-button>
      </a-space>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import type { OrderForm, Project, Quote } from '@/apis/campus-sports/xingtu'
import { Message } from '@arco-design/web-vue'
import { computed, reactive, ref } from 'vue'
import { addOrder, checkActivation, quoteOrder } from '@/apis/campus-sports/xingtu'
import { useDevice } from '@/hooks'
import { getInitForm, sumPrices } from '@/views/campus-sports/xingtu-sports/options'
import OrderFields from './order-fields.vue'
import PriceSummary from './price-summary.vue'

const props = defineProps<{ projects: Project[] }>()
const emit = defineEmits<{ (e: 'success'): void }>()
const { isMobile } = useDevice()
interface BatchRow { form: OrderForm, requestId: string, state: string, message: string, quote?: Quote }
const OrderFieldsRef = ref<InstanceType<typeof OrderFields>>()
const visible = ref(false)
const loading = ref(false)
const reviewing = ref(false)
const submitted = ref(false)
const form = reactive(getInitForm())
const batch = reactive({ content: '' })
const rows = ref<BatchRow[]>([])
const project = computed(() => props.projects.find((p) => p.id === form.project_id))
const columns = computed(() => [project.value?.verification_method === 2 ? '姓名' : '账号', project.value?.verification_method === 2 ? '学号' : '密码', ...(project.value?.is_identity ? ['身份号码'] : []), ...(project.value?.is_device ? ['设备信息'] : [])])
const total = computed(() => sumPrices(rows.value.map((row) => row.quote?.amount || '0')))
const allReady = computed(() => rows.value.length > 0 && rows.value.every((row) => row.state === 'ready'))
const add = () => {
  Object.assign(form, getInitForm())
  batch.content = ''
  rows.value = []
  reviewing.value = false
  submitted.value = false
  visible.value = true
}
const precheck = async () => {
  if (await OrderFieldsRef.value?.validate()) return
  const lines = batch.content.split(/\r?\n/).map((line) => line.trim()).filter(Boolean)
  if (!lines.length || lines.length > 100) return Message.warning('请填写1至100行账号')
  const parsed: BatchRow[] = []
  for (const [index, line] of lines.entries()) {
    const parts = line.includes('\t') ? line.split('\t').map((part) => part.trim()) : line.split(/\s+/)
    if (parts.length !== columns.value.length || parts.some((part) => !part)) return Message.warning(`第${index + 1}行列数不正确，请按当前格式填写`)
    parsed.push({ form: { ...form, account: parts[0], password: parts[1], identity_info: project.value?.is_identity ? parts[2] : '', device_info: project.value?.is_device ? parts[parts.length - 1] : '', run_days: [...form.run_days] }, requestId: crypto.randomUUID(), state: 'checking', message: '等待预检查' })
  }
  rows.value = parsed
  reviewing.value = true
  loading.value = true
  try {
    for (const row of rows.value) {
      row.message = '正在预检查…'
      try {
        const activation = (await checkActivation(row.form)).data
        if (activation.required && !activation.activated) {
          row.state = 'failed'
          row.message = '该账号需先开通，请使用单笔下单'
          continue
        }
        row.quote = (await quoteOrder(row.form)).data
        row.state = 'ready'
        row.message = '可提交'
      } catch {
        row.state = 'failed'
        row.message = '预检查失败'
      }
    }
  } finally {
    loading.value = false
  }
}
const confirm = async () => {
  if (!allReady.value || loading.value) return
  loading.value = true
  submitted.value = true
  try {
    for (const row of rows.value) {
      if (!row.quote) continue
      row.message = '提交中…'
      try {
        const res = await addOrder({ ...row.form, request_id: row.requestId, quote_token: row.quote.quote_token })
        row.state = res.data.state
        row.message = `订单 #${res.data.id} · ${res.data.message}`
      } catch {
        row.state = 'failed'
        row.message = '提交未确认，请先在订单列表核对'
        break
      }
    }
    for (const row of rows.value) {
      if (row.state === 'ready') row.message = '未提交'
    }
    emit('success')
  } finally {
    loading.value = false
  }
}
defineExpose({ add })
</script>
