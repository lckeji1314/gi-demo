<template>
  <a-modal
    v-model:visible="visible"
    title="批量生成价格"
    :width="700"
    :mask-closable="false"
    :footer="false"
    @cancel="visible = false"
  >
    <a-form :model="form" layout="vertical" label-align="left">
      <a-row :gutter="16">
        <a-col :span="12">
          <a-form-item label="分类（多选）" field="fenlei_ids">
            <a-select
              v-model="form.fenlei_ids"
              :options="fenleiOptions"
              placeholder="请选择分类"
              multiple
              allow-clear
              style="width: 100%"
            ></a-select>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="商品ID（逗号分隔）" field="cid_ids">
            <a-input v-model="form.cid_ids" placeholder="如：1001,1002,1003" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="成本最小值" field="cost_min">
            <a-input v-model="form.cost_min" placeholder="成本最小值" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="成本最大值" field="cost_max">
            <a-input v-model="form.cost_max" placeholder="成本最大值" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="进密价" field="join_secret">
            <a-select v-model="form.join_secret" :options="yesNoOptions" placeholder="不限" allow-clear style="width: 100%"></a-select>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="进活动" field="join_activity">
            <a-select v-model="form.join_activity" :options="yesNoOptions" placeholder="不限" allow-clear style="width: 100%"></a-select>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="活动目标利润" field="activity_target_profit">
            <a-input v-model="form.activity_target_profit" placeholder="如：0.15" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="稳定目标利润" field="stable_target_profit">
            <a-input v-model="form.stable_target_profit" placeholder="如：0.20" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="活动最大加成" field="activity_max_bonus">
            <a-input v-model="form.activity_max_bonus" placeholder="如：0.05" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="稳定最大加成" field="stable_max_bonus">
            <a-input v-model="form.stable_max_bonus" placeholder="如：0.05" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="密价天数" field="secret_days">
            <a-input-number v-model="form.secret_days" :min="0" :precision="0" placeholder="密价天数" style="width: 100%"></a-input-number>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="手动报价" field="manual_quote">
            <a-select v-model="form.manual_quote" :options="yesNoOptions" placeholder="不限" allow-clear style="width: 100%"></a-select>
          </a-form-item>
        </a-col>
      </a-row>
    </a-form>

    <!-- 操作按钮 -->
    <a-space style="margin-bottom: 12px">
      <a-button type="primary" :loading="previewLoading" @click="onPreview">生成预览</a-button>
      <a-button type="primary" status="success" :loading="applyLoading" :disabled="!previewRows.length" @click="onApply">确认应用</a-button>
    </a-space>

    <!-- 预览表格 -->
    <a-table
      v-if="previewRows.length"
      :data="previewRows"
      row-key="cid"
      :bordered="{ cell: true }"
      :pagination="false"
      size="small"
    >
      <template #columns>
        <a-table-column title="商品ID" data-index="cid" :width="80" align="center"></a-table-column>
        <a-table-column title="商品名称" data-index="name" :width="160" ellipsis tooltip></a-table-column>
        <a-table-column title="成本价" data-index="cost_price" :width="90" align="center"></a-table-column>
        <a-table-column title="新活动密价" data-index="new_activity_secret_price" :width="110" align="center"></a-table-column>
        <a-table-column title="新稳定密价" data-index="new_stable_secret_price" :width="110" align="center"></a-table-column>
        <a-table-column title="活动利润" data-index="activity_profit" :width="90" align="center"></a-table-column>
        <a-table-column title="稳定利润" data-index="stable_profit" :width="90" align="center"></a-table-column>
        <a-table-column title="风险" :width="120" align="center">
          <template #cell="{ record }">
            <a-tag v-if="record.risk_message" :color="riskColor(record.risk_level)">{{ record.risk_message }}</a-tag>
            <span v-else>-</span>
          </template>
        </a-table-column>
      </template>
    </a-table>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import type { PricingBatchRequest, PricingPreviewRow } from '@/apis/system/pricing'
import { pricingProductAPI } from '@/apis/system/pricing'

defineOptions({ name: 'PricingBatchModal' })

const props = defineProps<{
  fenleiOptions: { label: string; value: number }[]
}>()

const visible = defineModel<boolean>('visible', { default: false })

const emit = defineEmits<{
  (e: 'success'): void
}>()

const yesNoOptions = [
  { label: '是', value: true },
  { label: '否', value: false }
]

const form = reactive({
  fenlei_ids: [] as number[],
  cid_ids: '',
  cost_min: '',
  cost_max: '',
  join_secret: undefined as boolean | undefined,
  join_activity: undefined as boolean | undefined,
  activity_target_profit: '',
  stable_target_profit: '',
  activity_max_bonus: '',
  stable_max_bonus: '',
  secret_days: undefined as number | undefined,
  manual_quote: undefined as boolean | undefined
})

const previewRows = ref<PricingPreviewRow[]>([])
const previewLoading = ref(false)
const applyLoading = ref(false)

const buildRequest = (): PricingBatchRequest => {
  return {
    scope: {
      fenlei_ids: form.fenlei_ids,
      cid_ids: form.cid_ids
        ? form.cid_ids.split(',').map((v) => Number(v.trim())).filter(Boolean)
        : [],
      cost_min: form.cost_min || undefined,
      cost_max: form.cost_max || undefined
    },
    settings: {
      join_secret: form.join_secret,
      join_activity: form.join_activity,
      activity_target_profit: form.activity_target_profit,
      stable_target_profit: form.stable_target_profit,
      activity_max_bonus: form.activity_max_bonus,
      stable_max_bonus: form.stable_max_bonus,
      secret_days: form.secret_days,
      manual_quote: form.manual_quote
    }
  }
}

const onPreview = async () => {
  previewLoading.value = true
  try {
    const res = await pricingProductAPI.batchPreview(buildRequest())
    previewRows.value = res.data || []
  } catch {
    // ignore
  } finally {
    previewLoading.value = false
  }
}

const onApply = async () => {
  applyLoading.value = true
  try {
    const res = await pricingProductAPI.batchApply(buildRequest())
    Message.success(`应用成功：${res.data.affected}`)
    emit('success')
    visible.value = false
  } catch {
    // ignore
  } finally {
    applyLoading.value = false
  }
}

const riskColor = (level?: string): string => {
  if (level === 'loss') return 'red'
  if (level === 'below_target') return 'orange'
  if (level === 'ok') return 'green'
  return 'gray'
}

// 关闭时清空预览
watch(visible, (val) => {
  if (!val) previewRows.value = []
})
</script>
