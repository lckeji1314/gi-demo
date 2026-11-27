<template>
  <a-modal
    v-model:visible="visible"
    title="商品定价设置"
    :width="600"
    :mask-closable="false"
    @before-ok="onSubmit"
    @cancel="visible = false"
  >
    <a-form ref="formRef" :model="form" layout="vertical" label-align="left">
      <a-row :gutter="16">
        <a-col :span="12">
          <a-form-item label="成本来源" field="cost_source">
            <a-select v-model="form.cost_source" :options="costSourceOptions" placeholder="请选择" style="width: 100%"></a-select>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="成本价" field="cost_price">
            <a-input v-model="form.cost_price" placeholder="成本价" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="活动密价" field="activity_secret_price">
            <a-input v-model="form.activity_secret_price" placeholder="活动密价" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="稳定密价" field="stable_secret_price">
            <a-input v-model="form.stable_secret_price" placeholder="稳定密价" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="进密价" field="join_secret">
            <a-switch v-model="form.join_secret"></a-switch>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="进活动" field="join_activity">
            <a-switch v-model="form.join_activity"></a-switch>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="手动报价" field="manual_quote">
            <a-switch v-model="form.manual_quote"></a-switch>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="固定价" field="fixed_price">
            <a-input v-model="form.fixed_price" placeholder="固定价（选填）" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="活动最低利润" field="activity_min_profit">
            <a-input v-model="form.activity_min_profit" placeholder="活动最低利润" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="稳定最低利润" field="stable_min_profit">
            <a-input v-model="form.stable_min_profit" placeholder="稳定最低利润" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="活动最大加成" field="activity_max_bonus">
            <a-input v-model="form.activity_max_bonus" placeholder="活动最大加成" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="稳定最大加成" field="stable_max_bonus">
            <a-input v-model="form.stable_max_bonus" placeholder="稳定最大加成" allow-clear></a-input>
          </a-form-item>
        </a-col>
        <a-col :span="12">
          <a-form-item label="密价天数" field="secret_days">
            <a-input-number v-model="form.secret_days" :min="0" :precision="0" placeholder="密价天数" style="width: 100%"></a-input-number>
          </a-form-item>
        </a-col>
        <a-col :span="24">
          <a-form-item label="备注" field="remark">
            <a-input v-model="form.remark" placeholder="备注（选填）" allow-clear></a-input>
          </a-form-item>
        </a-col>
      </a-row>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import type { PricingProductItem } from '@/apis/system/pricing'
import { pricingProductAPI } from '@/apis/system/pricing'

defineOptions({ name: 'PricingProductOverrideModal' })

const props = defineProps<{
  record?: PricingProductItem
}>()

const visible = defineModel<boolean>('visible', { default: false })

const emit = defineEmits<{
  (e: 'success'): void
}>()

const costSourceOptions = [
  { label: '上游', value: 'upstream' },
  { label: '手动', value: 'manual' },
  { label: '公式', value: 'formula' }
]

const formRef = ref()

const form = reactive({
  cost_source: 'upstream' as 'upstream' | 'manual' | 'formula',
  cost_price: '',
  activity_secret_price: '',
  stable_secret_price: '',
  join_secret: false,
  join_activity: false,
  manual_quote: false,
  fixed_price: '',
  activity_min_profit: '',
  stable_min_profit: '',
  activity_max_bonus: '',
  stable_max_bonus: '',
  secret_days: undefined as number | undefined,
  remark: ''
})

const fillForm = (record: PricingProductItem) => {
  form.cost_source = record.cost_source
  form.cost_price = record.cost_price
  form.activity_secret_price = record.activity_secret_price || ''
  form.stable_secret_price = record.stable_secret_price || ''
  form.join_secret = record.join_secret === 1
  form.join_activity = record.join_activity === 1
  form.manual_quote = record.manual_quote === 1
  form.fixed_price = record.fixed_price || ''
  form.activity_min_profit = record.activity_min_profit || ''
  form.stable_min_profit = record.stable_min_profit || ''
  form.activity_max_bonus = record.activity_max_bonus || ''
  form.stable_max_bonus = record.stable_max_bonus || ''
  form.secret_days = record.secret_days
  form.remark = record.remark
}

watch(
  () => props.record,
  (val) => {
    if (val) fillForm(val)
  },
  { immediate: true }
)

const onSubmit = async (done: (val: boolean) => void) => {
  if (!props.record) {
    done(false)
    return
  }
  try {
    await pricingProductAPI.update({
      cid: props.record.cid,
      cost_source: form.cost_source,
      cost_price: form.cost_price,
      activity_secret_price: form.activity_secret_price || undefined,
      stable_secret_price: form.stable_secret_price || undefined,
      join_secret: form.join_secret,
      join_activity: form.join_activity,
      manual_quote: form.manual_quote,
      fixed_price: form.fixed_price || undefined,
      activity_min_profit: form.activity_min_profit || undefined,
      stable_min_profit: form.stable_min_profit || undefined,
      activity_max_bonus: form.activity_max_bonus || undefined,
      stable_max_bonus: form.stable_max_bonus || undefined,
      secret_days: form.secret_days,
      remark: form.remark
    })
    Message.success('设置成功')
    emit('success')
    done(true)
  } catch {
    done(false)
  }
}
</script>
