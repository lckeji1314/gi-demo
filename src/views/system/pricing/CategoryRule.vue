<template>
  <div class="category-rule">
    <!-- 顶部操作栏 -->
    <a-row style="margin-bottom: 12px">
      <a-button type="primary" @click="openAdd">新增规则</a-button>
    </a-row>

    <!-- 数据表格 -->
    <GiTable
      class="gi_table"
      row-key="fenlei"
      :data="tableData"
      :loading="loading"
      :pagination="false"
      @refresh="loadData"
    >
      <template #columns>
        <a-table-column title="分类ID" data-index="fenlei" :width="90" align="center"></a-table-column>
        <a-table-column title="分类名称" data-index="fenlei_name" :width="140" ellipsis tooltip></a-table-column>
        <a-table-column title="进密价" :width="90" align="center">
          <template #cell="{ record }">
            <a-tag :color="record.join_secret ? 'green' : 'gray'">{{ record.join_secret ? '是' : '否' }}</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="进活动" :width="90" align="center">
          <template #cell="{ record }">
            <a-tag :color="record.join_activity ? 'green' : 'gray'">{{ record.join_activity ? '是' : '否' }}</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="活动利润" data-index="activity_target_profit" :width="100" align="center"></a-table-column>
        <a-table-column title="稳定利润" data-index="stable_target_profit" :width="100" align="center"></a-table-column>
        <a-table-column title="活动倍数" data-index="activity_max_bonus" :width="100" align="center"></a-table-column>
        <a-table-column title="稳定倍数" data-index="stable_max_bonus" :width="100" align="center"></a-table-column>
        <a-table-column title="有效天数" data-index="secret_days" :width="90" align="center"></a-table-column>
        <a-table-column title="操作" :width="220" align="center" fixed="right">
          <template #cell="{ record }">
            <a-space>
              <a-button type="primary" size="mini" @click="openEdit(record)">编辑</a-button>
              <a-button size="mini" @click="previewApply(record)">预览应用</a-button>
              <a-button status="success" size="mini" @click="applyRule(record)">应用</a-button>
            </a-space>
          </template>
        </a-table-column>
      </template>
    </GiTable>

    <!-- 保存弹窗 -->
    <a-modal
      v-model:visible="saveVisible"
      :title="isEdit ? '编辑规则' : '新增规则'"
      :width="560"
      :mask-closable="false"
      :confirm-loading="saveLoading"
      @ok="saveRule"
      @cancel="saveVisible = false"
    >
      <a-form :model="form" layout="vertical" label-align="left">
        <a-row :gutter="16">
          <a-col :span="12">
            <a-form-item label="分类">
              <span v-if="isEdit">{{ form.fenlei_name || form.fenlei }}</span>
              <a-select
                v-else
                v-model="form.fenlei"
                :options="fenleiOptions"
                placeholder="请选择分类"
                allow-clear
                style="width: 100%"
              ></a-select>
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="进密价">
              <a-switch v-model="form.join_secret"></a-switch>
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="进活动">
              <a-switch v-model="form.join_activity"></a-switch>
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="活动目标利润">
              <a-input v-model="form.activity_target_profit" placeholder="如：0.15" allow-clear></a-input>
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="稳定目标利润">
              <a-input v-model="form.stable_target_profit" placeholder="如：0.20" allow-clear></a-input>
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="活动最大加成">
              <a-input v-model="form.activity_max_bonus" placeholder="如：0.05" allow-clear></a-input>
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="稳定最大加成">
              <a-input v-model="form.stable_max_bonus" placeholder="如：0.05" allow-clear></a-input>
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="有效天数">
              <a-input-number v-model="form.secret_days" :min="0" :precision="0" placeholder="密价有效天数" style="width: 100%"></a-input-number>
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="自动生成价格">
              <a-switch v-model="form.auto_generate_price"></a-switch>
            </a-form-item>
          </a-col>
          <a-col :span="12">
            <a-form-item label="保护分类">
              <a-switch v-model="form.protected_category"></a-switch>
            </a-form-item>
          </a-col>
          <a-col :span="24">
            <a-form-item label="备注">
              <a-input v-model="form.remark" placeholder="备注" allow-clear></a-input>
            </a-form-item>
          </a-col>
        </a-row>
      </a-form>
    </a-modal>

    <!-- 预览应用弹窗 -->
    <a-modal
      v-model:visible="previewVisible"
      title="预览应用结果"
      :width="860"
      :footer="false"
      @cancel="previewVisible = false"
    >
      <a-table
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
  </div>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { fenleiAPI } from '@/apis/system/pledge'
import type { PricingCategoryRuleItem, PricingCategoryRuleSavePayload, PricingPreviewRow } from '@/apis/system/pricing'
import { pricingCategoryRuleAPI } from '@/apis/system/pricing'

defineOptions({ name: 'PricingCategoryRule' })

// 分类选项
const fenleiOptions = ref<{ label: string; value: number }[]>([])

// 表格数据
const tableData = ref<PricingCategoryRuleItem[]>([])
const loading = ref(false)

const loadData = async () => {
  loading.value = true
  try {
    const res = await pricingCategoryRuleAPI.getList()
    tableData.value = res.data.records
  } catch {
    // ignore
  } finally {
    loading.value = false
  }
}

onMounted(async () => {
  loadData()
  try {
    const res = await fenleiAPI.getOptions()
    if (res.data) {
      fenleiOptions.value = res.data.map((item) => ({
        label: item.name,
        value: item.id
      }))
    }
  } catch {
    // ignore
  }
})

// 保存弹窗
const saveVisible = ref(false)
const saveLoading = ref(false)
const isEdit = ref(false)

interface FormState {
  fenlei: number | undefined
  fenlei_name: string
  join_secret: boolean
  join_activity: boolean
  activity_target_profit: string
  stable_target_profit: string
  activity_max_bonus: string
  stable_max_bonus: string
  secret_days: number
  auto_generate_price: boolean
  protected_category: boolean
  remark: string
}

const defaultForm = (): FormState => ({
  fenlei: undefined,
  fenlei_name: '',
  join_secret: false,
  join_activity: false,
  activity_target_profit: '',
  stable_target_profit: '',
  activity_max_bonus: '',
  stable_max_bonus: '',
  secret_days: 0,
  auto_generate_price: false,
  protected_category: false,
  remark: ''
})

const form = reactive<FormState>(defaultForm())

const openAdd = () => {
  isEdit.value = false
  Object.assign(form, defaultForm())
  saveVisible.value = true
}

const openEdit = (record: PricingCategoryRuleItem) => {
  isEdit.value = true
  form.fenlei = record.fenlei
  form.fenlei_name = record.fenlei_name
  form.join_secret = record.join_secret === 1
  form.join_activity = record.join_activity === 1
  form.activity_target_profit = record.activity_target_profit
  form.stable_target_profit = record.stable_target_profit
  form.activity_max_bonus = record.activity_max_bonus
  form.stable_max_bonus = record.stable_max_bonus
  form.secret_days = record.secret_days
  form.auto_generate_price = record.auto_generate_price === 1
  form.protected_category = record.protected_category === 1
  form.remark = record.remark
  saveVisible.value = true
}

const saveRule = async () => {
  if (form.fenlei === undefined) {
    Message.warning('请选择分类')
    return
  }
  const payload: PricingCategoryRuleSavePayload = {
    fenlei: form.fenlei,
    join_secret: form.join_secret,
    join_activity: form.join_activity,
    activity_target_profit: form.activity_target_profit,
    stable_target_profit: form.stable_target_profit,
    activity_max_bonus: form.activity_max_bonus,
    stable_max_bonus: form.stable_max_bonus,
    secret_days: form.secret_days,
    auto_generate_price: form.auto_generate_price,
    protected_category: form.protected_category,
    remark: form.remark
  }
  saveLoading.value = true
  try {
    await pricingCategoryRuleAPI.save(payload)
    Message.success('保存成功')
    saveVisible.value = false
    loadData()
  } catch {
    // ignore
  } finally {
    saveLoading.value = false
  }
}

// 预览应用
const previewVisible = ref(false)
const previewRows = ref<PricingPreviewRow[]>([])

const previewApply = async (record: PricingCategoryRuleItem) => {
  try {
    const res = await pricingCategoryRuleAPI.applyPreview({ fenlei: record.fenlei })
    previewRows.value = res.data || []
    previewVisible.value = true
  } catch {
    // ignore
  }
}

// 应用
const applyRule = async (record: PricingCategoryRuleItem) => {
  try {
    const res = await pricingCategoryRuleAPI.apply({ fenlei: record.fenlei })
    Message.success(`应用成功：${res.data.affected} 个商品`)
    loadData()
  } catch {
    // ignore
  }
}

// 风险颜色
const riskColor = (level?: string): string => {
  if (level === 'loss') return 'red'
  if (level === 'below_target') return 'orange'
  if (level === 'ok') return 'green'
  return 'gray'
}
</script>
