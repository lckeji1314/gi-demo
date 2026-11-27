<template>
  <GiPageLayout margin>
    <div class="pledge-config">
      <a-tabs v-model:active-key="activeTab" v-mobile-tabs class="gi-mobile-tabs" size="large">
        <!-- 配置管理 -->
        <a-tab-pane key="config" title="配置管理">
          <GiFilterBar>
            <template #actions>
              <GiButton type="add" @click="onConfigAdd"></GiButton>
              <GiButton type="delete" @click="onConfigMulDelete"></GiButton>
            </template>

            <a-input v-model="configQuery.name" placeholder="配置名称" allow-clear class="gi-filter-item" @press-enter="configSearchFn"></a-input>
            <a-select
              v-model="configQuery.fenlei"
              :options="fenleiOptions"
              placeholder="请选择分类"
              allow-clear
              class="gi-filter-item"
            ></a-select>
            <a-select
              v-model="configQuery.status"
              :options="statusOptions"
              placeholder="状态"
              allow-clear
              class="gi-filter-item"
            ></a-select>

            <template #operations>
              <GiButton type="search" @click="configSearchFn"></GiButton>
              <GiButton type="reset" @click="configReset"></GiButton>
            </template>
          </GiFilterBar>

          <GiTable
            class="gi_table"
            row-key="id"
            :data="configListRef"
            :loading="configLoading"
            :pagination="configPagination"
            :scroll="tableScroll" :virtual-list-props="virtualProps"
            :row-selection="{ type: 'checkbox', showCheckedAll: true, fixed: false }"
            :selected-keys="configSelectedKeys"
            @refresh="configSearchFn"
            @select="configTableSelect"
            @select-all="configTableSelectAll"
          >
            <template #columns>
              <a-table-column title="ID" data-index="id" :width="80" align="center"></a-table-column>
              <a-table-column title="配置名称" data-index="name" :width="150" ellipsis tooltip></a-table-column>
              <a-table-column title="分类" :width="120" align="center">
                <template #cell="{ record }">
                  {{ record.fenlei_name || '-' }}
                </template>
              </a-table-column>
              <a-table-column title="规则" :width="240" ellipsis tooltip>
                <template #cell="{ record }">
                  <span v-if="record.rules && record.rules.length">{{ formatRules(record.rules) }}</span>
                  <span v-else>-</span>
                </template>
              </a-table-column>
              <a-table-column title="价格公式" data-index="discount_formula" :width="180" ellipsis tooltip></a-table-column>
              <a-table-column title="余额直购" :width="110" align="center">
                <template #cell="{ record }">
                  <a-tag :color="record.allow_direct_purchase ? 'orange' : 'gray'" size="small">
                    {{ record.allow_direct_purchase ? '已开启' : '未开启' }}
                  </a-tag>
                </template>
              </a-table-column>
              <a-table-column title="直购套餐" :width="220" ellipsis tooltip>
                <template #cell="{ record }">
                  {{ formatPurchaseOptions(record.purchase_options) }}
                </template>
              </a-table-column>
              <a-table-column title="状态" :width="100" align="center">
                <template #cell="{ record }">
                  <GiCellStatus :status="record.status"></GiCellStatus>
                </template>
              </a-table-column>
              <a-table-column title="创建时间" data-index="created_at" :width="170" align="center"></a-table-column>
              <a-table-column title="操作" :width="100" align="center" fixed="right">
                <template #cell="{ record }">
                  <a-dropdown trigger="click">
                    <a-button type="primary" size="mini">
                      操作 <IconDown />
                    </a-button>
                    <template #content>
                      <a-doption v-throttle-click @click="onConfigEdit(record)">
                        <IconEdit />编辑
                      </a-doption>
                      <a-doption v-throttle-click @click="onConfigDelete(record)">
                        <IconDelete />删除
                      </a-doption>
                    </template>
                  </a-dropdown>
                </template>
              </a-table-column>
            </template>
          </GiTable>
        </a-tab-pane>

        <!-- 订单列表 -->
        <a-tab-pane key="order" title="订单列表">
          <OrderList></OrderList>
        </a-tab-pane>
      </a-tabs>

      <!-- 编辑/新增配置弹窗 -->
      <a-modal
        v-model:visible="configModalVisible"
        :title="isEdit ? '编辑密价配置' : '新增密价配置'"
        :width="640"
        :mask-closable="false"
        @before-ok="configModalSubmit"
        @cancel="configModalClose"
      >
        <a-form ref="configFormRef" :model="configForm" :rules="configRules" layout="vertical" label-align="left">
          <a-form-item label="配置名称" field="name">
            <a-input v-model="configForm.name" placeholder="请输入配置名称" allow-clear></a-input>
          </a-form-item>
          <a-form-item label="分类" field="fenlei">
            <a-select
              v-model="configForm.fenlei"
              :options="fenleiOptions"
              placeholder="请选择分类"
              allow-search
              allow-clear
              style="width: 100%"
            ></a-select>
          </a-form-item>
          <a-form-item label="价格公式" field="discount_formula">
            <a-input v-model="configForm.discount_formula" placeholder="请输入价格公式" allow-clear></a-input>
          </a-form-item>
          <a-form-item label="密价规则">
            <div class="rules-block">
              <div class="rules-tip">窗口期内充值达到金额 或 窗口期内单量达到条数，满足其一即授予对应密价天数；可添加多条。</div>
              <div v-for="(rule, index) in configForm.rules" :key="index" class="rule-row">
                <div class="rule-group">
                  <span class="rule-label">充值条件：</span>
                  <a-input-number
                    v-model="rule.recharge_days"
                    :min="0"
                    :precision="0"
                    placeholder="窗口期"
                    class="rule-input-small"
                  >
                    <template #suffix>天内</template>
                  </a-input-number>
                  <a-input-number
                    v-model="rule.recharge_amount"
                    :min="0"
                    :precision="2"
                    placeholder="充值≥"
                    class="rule-input-small"
                  >
                    <template #prefix>¥</template>
                  </a-input-number>
                </div>
                <div class="rule-group">
                  <span class="rule-label">单量条件：</span>
                  <a-input-number
                    v-model="rule.order_days"
                    :min="0"
                    :precision="0"
                    placeholder="窗口期"
                    class="rule-input-small"
                  >
                    <template #suffix>天内</template>
                  </a-input-number>
                  <a-input-number
                    v-model="rule.order_count"
                    :min="0"
                    :precision="0"
                    placeholder="单量≥"
                    class="rule-input-small"
                  >
                    <template #suffix>单</template>
                  </a-input-number>
                </div>
                <div class="rule-group">
                  <span class="rule-label">授予：</span>
                  <a-input-number
                    v-model="rule.grant_days"
                    :min="1"
                    :precision="0"
                    placeholder="天数"
                    class="rule-input-small"
                  >
                    <template #suffix>天</template>
                  </a-input-number>
                </div>
                <a-button
                  type="text"
                  status="danger"
                  :disabled="configForm.rules.length <= 1"
                  @click="removeRule(index)"
                >
                  <IconDelete />
                </a-button>
              </div>
              <a-button type="outline" size="small" long @click="addRule">
                <IconPlus />添加规则
              </a-button>
            </div>
          </a-form-item>
          <a-form-item label="余额直接购买">
            <div class="purchase-setting">
              <a-switch v-model="configForm.allow_direct_purchase" />
              <span class="status-help">开启后，用户无需满足资格条件，可使用账户余额购买密价。</span>
            </div>
          </a-form-item>
          <a-form-item v-if="configForm.allow_direct_purchase" label="直购套餐">
            <div class="purchase-options-block">
              <div class="rules-tip">可配置多组价格和天数；用户重复购买时从当前到期时间继续顺延，直购权益不参与自动延期。</div>
              <div v-for="(option, index) in configForm.purchase_options" :key="index" class="purchase-option-row">
                <a-input-number
                  v-model="option.price"
                  :min="0.01"
                  :precision="2"
                  placeholder="购买价格"
                  class="purchase-option-input"
                >
                  <template #prefix>¥</template>
                </a-input-number>
                <a-input-number
                  v-model="option.days"
                  :min="1"
                  :max="3650"
                  :precision="0"
                  placeholder="有效天数"
                  class="purchase-option-input"
                >
                  <template #suffix>天</template>
                </a-input-number>
                <a-button
                  type="text"
                  status="danger"
                  aria-label="删除直购套餐"
                  :disabled="configForm.purchase_options.length <= 1"
                  @click="removePurchaseOption(index)"
                >
                  <IconDelete />
                </a-button>
              </div>
              <a-button type="outline" size="small" long @click="addPurchaseOption">
                <IconPlus />添加套餐
              </a-button>
            </div>
          </a-form-item>
          <a-form-item label="状态" field="status">
            <div class="status-field">
              <a-radio-group v-model="configForm.status">
                <a-radio :value="1">启用</a-radio>
                <a-radio :value="0">禁用</a-radio>
              </a-radio-group>
              <span class="status-help">禁用后，该配置下所有现有密价立即失效。</span>
            </div>
          </a-form-item>
        </a-form>
      </a-modal>
    </div>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { PledgeConfigItem, PledgePurchaseOption, PledgeRule } from '@/apis/system/pledge'
import { Message } from '@arco-design/web-vue'
import { IconDown, IconEdit, IconPlus } from '@arco-design/web-vue/es/icon'
import {
  fenleiAPI,
  pledgeConfigAPI

} from '@/apis/system/pledge'
import GiPageLayout from '@/components/GiPageLayout/GiPageLayout.vue'
import { useTable, useTableVirtual } from '@/hooks'
import OrderList from './OrderList.vue'

defineOptions({ name: 'SystemPledge' })

// 虚拟滚动
const { tableScroll, virtualProps } = useTableVirtual(1200)

const activeTab = ref('config')

// ================================
// 密价配置管理
// ================================
const configLoading = ref(false)

// 分类下拉选项
const fenleiOptions = ref<{ label: string, value: number }[]>([])

const loadFenleiOptions = async () => {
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
}

const configQuery = reactive({
  name: '',
  fenlei: undefined as number | undefined,
  status: undefined as number | undefined
})

const statusOptions = [
  { label: '启用', value: 1 },
  { label: '禁用', value: 0 }
]

const {
  tableData: configListRef,
  pagination: configPagination,
  search: configSearchFn,
  handleDelete: configHandleDelete,
  selectedKeys: configSelectedKeys,
  select: configTableSelect,
  selectAll: configTableSelectAll
} = useTable((page) => {
  configLoading.value = true
  const params = {
    page: page.page,
    pageSize: page.pageSize,
    name: configQuery.name,
    fenlei: configQuery.fenlei,
    status: configQuery.status
  }
  return pledgeConfigAPI.getList(params).finally(() => {
    configLoading.value = false
  })
}, { immediate: true })

const configReset = () => {
  configQuery.name = ''
  configQuery.fenlei = undefined
  configQuery.status = undefined
  configSearchFn()
}

// ================================
// 配置弹窗
// ================================
const configModalVisible = ref(false)
const configFormRef = ref()
const isEdit = ref(false)

// 表单内规则：充值阈值用 number 便于 a-input-number 绑定，提交时转成字符串
interface RuleForm {
  recharge_days: number
  recharge_amount: number
  order_days: number
  order_count: number
  grant_days: number
}

interface PurchaseOptionForm {
  price: number
  days: number
}

const newRule = (): RuleForm => ({ recharge_days: 0, recharge_amount: 0, order_days: 0, order_count: 0, grant_days: 30 })
const newPurchaseOption = (): PurchaseOptionForm => ({ price: 1, days: 30 })

const configForm = reactive({
  id: 0,
  name: '',
  fenlei: undefined as number | undefined,
  rules: [newRule()] as RuleForm[],
  discount_formula: '',
  allow_direct_purchase: false,
  purchase_options: [newPurchaseOption()] as PurchaseOptionForm[],
  status: 1 as 0 | 1
})

const configRules = {
  name: [{ required: true, message: '请输入配置名称' }],
  fenlei: [{ required: true, message: '请选择分类' }],
  discount_formula: [{ required: true, message: '请输入价格公式' }]
}

const addRule = () => {
  configForm.rules.push(newRule())
}

const removeRule = (index: number) => {
  if (configForm.rules.length > 1) {
    configForm.rules.splice(index, 1)
  }
}

const addPurchaseOption = () => {
  configForm.purchase_options.push(newPurchaseOption())
}

const removePurchaseOption = (index: number) => {
  if (configForm.purchase_options.length > 1) {
    configForm.purchase_options.splice(index, 1)
  }
}

// 列表页规则摘要展示
const formatRules = (rules: PledgeRule[]) => {
  return rules
    .map((r) => {
      const conds: string[] = []
      if (r.recharge_days > 0 && Number(r.recharge_amount) > 0) {
        conds.push(`${r.recharge_days}天内充值≥${Number(r.recharge_amount)}`)
      }
      if (r.order_days > 0 && r.order_count > 0) {
        conds.push(`${r.order_days}天内单量≥${r.order_count}`)
      }
      return `${conds.join('或')}→${r.grant_days}天`
    })
    .join('；')
}

const formatPurchaseOptions = (options?: PledgePurchaseOption[]) => {
  if (!options?.length) return '-'
  return options.map((option) => `¥${option.price}/${option.days}天`).join('；')
}

const configModalClose = () => {
  configModalVisible.value = false
  configFormRef.value?.resetFields()
}

const configModalSubmit = async (done: (val: boolean) => void) => {
  if (!configFormRef.value) {
    done(false)
    return
  }
  const errors = await configFormRef.value.validate()
  if (errors) {
    done(false)
    return
  }
  // 规则校验：至少一条，每条 grant_days>0 且至少填一对有效门槛（窗口期+阈值）
  if (!configForm.rules.length) {
    Message.warning('请至少添加一条规则')
    done(false)
    return
  }
  try {
    for (let i = 0; i < configForm.rules.length; i++) {
      const r = configForm.rules[i]
      const grantDays = Number(r.grant_days)
      if (!grantDays || grantDays <= 0) {
        Message.warning(`第${i + 1}条规则的授予天数必须大于0`)
        done(false)
        return
      }
      const hasRecharge = Number(r.recharge_days) > 0 && Number(r.recharge_amount) > 0
      const hasOrder = Number(r.order_days) > 0 && Number(r.order_count) > 0
      if (!hasRecharge && !hasOrder) {
        Message.warning(`第${i + 1}条规则需至少填写一对有效门槛（充值窗口期+阈值 或 单量窗口期+阈值）`)
        done(false)
        return
      }
    }
    if (configForm.allow_direct_purchase) {
      if (!configForm.purchase_options.length) {
        Message.warning('请至少添加一个直购套餐')
        done(false)
        return
      }
      for (let i = 0; i < configForm.purchase_options.length; i++) {
        const option = configForm.purchase_options[i]
        if (!Number(option.price) || Number(option.price) <= 0) {
          Message.warning(`第${i + 1}个直购套餐的价格必须大于0`)
          done(false)
          return
        }
        if (!Number(option.days) || Number(option.days) <= 0) {
          Message.warning(`第${i + 1}个直购套餐的天数必须大于0`)
          done(false)
          return
        }
      }
    }
    // 转成后端契约：recharge_amount 为字符串金额
    const payload = {
      ...configForm,
      rules: configForm.rules.map((r): PledgeRule => ({
        recharge_days: Number(r.recharge_days) || 0,
        recharge_amount: String(r.recharge_amount ?? 0),
        order_days: Number(r.order_days) || 0,
        order_count: Number(r.order_count) || 0,
        grant_days: Number(r.grant_days) || 0
      })),
      purchase_options: configForm.purchase_options.map((option): PledgePurchaseOption => ({
        price: Number(option.price).toFixed(2),
        days: Number(option.days) || 0
      }))
    }
    if (isEdit.value) {
      await pledgeConfigAPI.update(payload as any)
      Message.success('更新成功')
    } else {
      await pledgeConfigAPI.add(payload as any)
      Message.success('新增成功')
    }
    configModalClose()
    done(true)
    configSearchFn()
  } catch {
    done(false)
  }
}

const onConfigAdd = () => {
  isEdit.value = false
  configForm.id = 0
  configForm.name = ''
  configForm.fenlei = undefined
  configForm.rules = [newRule()]
  configForm.discount_formula = ''
  configForm.allow_direct_purchase = false
  configForm.purchase_options = [newPurchaseOption()]
  configForm.status = 1
  configModalVisible.value = true
}

const onConfigEdit = (record: PledgeConfigItem) => {
  isEdit.value = true
  configForm.id = record.id
  configForm.name = record.name
  configForm.fenlei = record.fenlei
  // 选项异步加载或分类已停用时，选项里可能缺该分类；用记录自带名称补一条，保证 Select 显示名称而非数字 id
  if (record.fenlei && !fenleiOptions.value.some((o) => o.value === record.fenlei)) {
    fenleiOptions.value = [{ label: record.fenlei_name || String(record.fenlei), value: record.fenlei }, ...fenleiOptions.value]
  }
  configForm.rules = record.rules?.length
    ? record.rules.map((r) => ({
        recharge_days: r.recharge_days || 0,
        recharge_amount: Number(r.recharge_amount) || 0,
        order_days: r.order_days || 0,
        order_count: r.order_count || 0,
        grant_days: r.grant_days || 0
      }))
    : [newRule()]
  configForm.discount_formula = record.discount_formula
  configForm.allow_direct_purchase = Boolean(record.allow_direct_purchase)
  configForm.purchase_options = record.purchase_options?.length
    ? record.purchase_options.map((option) => ({ price: Number(option.price) || 0, days: Number(option.days) || 0 }))
    : [newPurchaseOption()]
  configForm.status = record.status
  configModalVisible.value = true
}

const onConfigDelete = (record: PledgeConfigItem) => {
  pledgeConfigAPI.delete({ ids: [record.id] }).then(() => {
    Message.success('删除成功')
    configSearchFn()
  }).catch(() => {
  })
}

const onConfigMulDelete = async () => {
  if (!configSelectedKeys.value.length) {
    return Message.warning('请选择要删除的配置！')
  }
  await configHandleDelete(
    () => pledgeConfigAPI.delete({ ids: configSelectedKeys.value as number[] }),
    { successTip: '批量删除成功！' }
  )
}

// ================================
// 初始化
// ================================
onMounted(() => {
  loadFenleiOptions()
})
</script>

<style lang="scss" scoped>
:deep(.gi-page-layout__body) {
  flex: 1;
  flex-direction: column;
  min-height: 0;
  overflow: auto;

.pledge-config {
    flex: 1;
    flex-direction: column;
    min-height: 0;

    .gi_table {
      flex: 1;

      :deep(.arco-table-container) {
        max-height: calc(100vh - 320px);
      }
    }
  }

  @media (width <= 768px) {
    flex: none;
    min-height: 0;
    padding-bottom: calc(#{$padding} + env(safe-area-inset-bottom) + 20px);
    overflow-x: hidden;
  }
}

.status-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.purchase-setting {
  display: flex;
  gap: 10px;
  align-items: center;
}

.purchase-options-block {
  width: 100%;
}

.purchase-option-row {
  display: flex;
  gap: 10px;
  align-items: center;
  margin-bottom: 10px;
}

.purchase-option-input {
  flex: 1;
  min-width: 0;
}

.status-help {
  font-size: 12px;
  line-height: 18px;
  color: var(--color-text-3);
}

.rules-block {
  width: 100%;
}

.rules-tip {
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--color-text-3);
}

.rule-row {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
  margin-bottom: 12px;
  border: 1px solid var(--color-border-2);
  border-radius: 4px;
}

.rule-group {
  display: flex;
  gap: 8px;
  align-items: center;
}

.rule-label {
  min-width: 70px;
  font-size: 13px;
  color: var(--color-text-2);
  white-space: nowrap;
}

.rule-input-small {
  width: 120px;
}

@media (width <= 600px) {
  .purchase-setting,
  .purchase-option-row {
    align-items: stretch;
  }

  .purchase-setting {
    flex-direction: column;
  }

  .purchase-option-row {
    flex-wrap: wrap;
  }

  .purchase-option-input {
    flex: 1 1 160px;
  }
}
</style>
