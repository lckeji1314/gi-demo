<template>
  <div class="pledge-order-list">
    <!-- 筛选区 -->
    <a-row justify="space-between" style="margin-bottom: 12px">
      <a-space wrap>
        <GiButton type="add" @click="onOrderAdd"></GiButton>
        <GiButton type="delete" @click="onOrderMulDelete"></GiButton>
      </a-space>
      <a-space wrap>
        <a-input v-model="orderQuery.uid" placeholder="用户UID" allow-clear style="width:120px"></a-input>
        <a-select v-model="orderQuery.config_id" :options="configOptions" placeholder="密价配置" allow-clear style="width:160px"></a-select>
        <a-select v-model="orderQuery.is_manual" :options="manualOptions" placeholder="来源" allow-clear style="width:120px"></a-select>
        <a-select v-model="orderQuery.status" :options="statusOptions" placeholder="状态" allow-clear style="width:120px"></a-select>
        <GiButton type="search" @click="orderSearchFn"></GiButton>
        <GiButton type="reset" @click="orderReset"></GiButton>
      </a-space>
    </a-row>

    <!-- 表格 -->
    <GiTable
      class="gi_table"
      row-key="id"
      :data="orderListRef"
      :loading="loading"
      :pagination="orderPagination"
      :scroll="tableScroll" :virtual-list-props="virtualProps"
      :row-selection="{ type: 'checkbox', showCheckedAll: true, fixed: false }"
      :selected-keys="orderSelectedKeys"
      @refresh="orderSearchFn"
      @select="orderTableSelect"
      @select-all="orderTableSelectAll"
    >
      <template #columns>
        <a-table-column title="UID" data-index="uid" :width="80" align="center"></a-table-column>
        <a-table-column title="配置名称" :width="150" align="center">
          <template #cell="{ record }">
            {{ getConfigName(record.config_id) }}
          </template>
        </a-table-column>
        <a-table-column title="商品金额" data-index="price" :width="120" align="center">
          <template #cell="{ record }">
            <span v-if="record.price > 0">¥{{ Number(record.price).toFixed(2) }}</span>
            <span v-else>-</span>
          </template>
        </a-table-column>
        <a-table-column title="开始时间" data-index="start_time" :width="170" align="center"></a-table-column>
        <a-table-column title="过期时间" data-index="expire_time" :width="170" align="center"></a-table-column>
        <a-table-column title="状态" :width="100" align="center">
          <template #cell="{ record }">
            <a-tag :color="getOrderStatus(record.status).color" size="small">
              {{ getOrderStatus(record.status).label }}
            </a-tag>
          </template>
        </a-table-column>
        <a-table-column title="来源" :width="80" align="center">
          <template #cell="{ record }">
            <a-tag :color="getOrderSource(record.is_manual).color" size="small">
              {{ getOrderSource(record.is_manual).label }}
            </a-tag>
          </template>
        </a-table-column>
        <a-table-column title="创建时间" data-index="created_at" :width="170" align="center"></a-table-column>
              <a-table-column title="操作" :width="100" align="center" :fixed="fixedRight">
                <template #cell="{ record }">
                  <a-dropdown trigger="click">
                    <a-button type="primary" size="mini">
                      操作 <IconDown />
                    </a-button>
                    <template #content>
                      <a-doption v-throttle-click @click="onOrderDelete(record)">
                        <IconDelete />删除
                      </a-doption>
                    </template>
                  </a-dropdown>
                </template>
              </a-table-column>
            </template>
          </GiTable>
          <!-- 手动添加订单弹窗 -->
          <a-modal
      v-model:visible="orderModalVisible"
      title="手动添加密价订单"
      :width="500"
      :mask-closable="false"
      @before-ok="orderModalSubmit"
      @cancel="orderModalClose"
    >
      <a-form ref="orderFormRef" :model="orderForm" :rules="orderRules" layout="vertical" label-align="left">
        <a-form-item label="添加方式" field="add_type">
          <a-radio-group v-model="orderForm.add_type">
            <a-radio value="config">按配置添加</a-radio>
            <a-radio value="single">单独商品添加</a-radio>
          </a-radio-group>
        </a-form-item>
        <a-form-item label="用户" field="uid">
          <a-input v-model="orderForm.uid" placeholder="请输入用户UID" allow-clear></a-input>
        </a-form-item>
        <a-form-item v-if="orderForm.add_type === 'config'" label="密价配置" field="config_id">
          <a-select
            v-model="orderForm.config_id"
            :options="configOptions"
            placeholder="请选择密价配置"
            allow-search
            allow-clear
            style="width: 100%"
            @change="orderForm.rule_index = 0"
          ></a-select>
        </a-form-item>
        <a-form-item v-if="orderForm.add_type === 'config'" label="规则" field="rule_index">
          <a-select
            v-model="orderForm.rule_index"
            placeholder="请选择规则"
            style="width: 100%"
            :disabled="selectedConfigRules.length === 0"
          >
            <a-option
              v-for="(rule, idx) in selectedConfigRules"
              :key="idx"
              :value="idx"
              :label="formatRuleOption(rule)"
            />
          </a-select>
        </a-form-item>
        <template v-else>
          <a-form-item label="商品ID" field="cid">
            <a-input-number v-model="orderForm.cid" :min="1" :precision="0" placeholder="请输入商品ID" style="width: 100%"></a-input-number>
          </a-form-item>
          <a-form-item label="密价天数" field="days">
            <a-input-number v-model="orderForm.days" :min="1" :precision="0" placeholder="请输入密价天数" style="width: 100%">
              <template #suffix>天</template>
            </a-input-number>
          </a-form-item>
          <a-form-item label="价格" field="price">
            <a-input-number v-model="orderForm.price" :min="0" :precision="2" placeholder="请输入价格" style="width: 100%">
              <template #prefix>¥</template>
            </a-input-number>
          </a-form-item>
        </template>
      </a-form>
    </a-modal>
    </div>
</template>

<script setup lang="ts">
import type { AddPledgeOrderParams, AddPledgeSingleOrderParams, PledgeConfigItem, PledgeOrderItem } from '@/apis/system/pledge'
import { Message } from '@arco-design/web-vue'
import { IconDelete, IconDown } from '@arco-design/web-vue/es/icon'
import {

  pledgeConfigAPI,
  pledgeOrderAPI

} from '@/apis/system/pledge'
import { useDevice, useTable, useTableVirtual } from '@/hooks'

defineOptions({ name: 'OrderList' })

const { isMobile } = useDevice()
const fixedRight = computed(() => (isMobile.value ? undefined : 'right'))

// 虚拟滚动
const { tableScroll, virtualProps } = useTableVirtual(1200)

// ================================
// 密价订单管理
// ================================

// 配置下拉选项
const configOptions = ref<{ label: string, value: number }[]>([])
const configRecords = ref<PledgeConfigItem[]>([]) // 保留完整记录，用于规则下拉

const loadConfigOptions = async () => {
  try {
    const res = await pledgeConfigAPI.getList({ page: 1, pageSize: 500 })
    if (res.data?.records) {
      configRecords.value = res.data.records
      configOptions.value = res.data.records.map((item) => ({
        label: item.name,
        value: item.id
      }))
    }
  } catch {
    // ignore
  }
}

const orderQuery = reactive({
  uid: '',
  config_id: undefined as number | undefined,
  is_manual: undefined as number | undefined,
  status: undefined as number | undefined
})

const statusOptions = [
  { label: '正常', value: 0 },
  { label: '已过期', value: -1 },
  { label: '配置失效', value: -2 }
]

const getOrderStatus = (status: PledgeOrderItem['status']) => {
  if (status === -2) return { label: '配置失效', color: 'gray' }
  if (status === -1) return { label: '已过期', color: 'red' }
  return { label: '正常', color: 'green' }
}

const manualOptions = [
  { label: '资格开通', value: 0 },
  { label: '后台添加', value: 1 },
  { label: '余额直购', value: 2 }
]

const getOrderSource = (source: PledgeOrderItem['is_manual']) => {
  if (source === 2) return { label: '余额直购', color: 'orange' }
  if (source === 1) return { label: '后台添加', color: 'arcoblue' }
  return { label: '资格开通', color: 'green' }
}

const {
  loading,
  tableData: orderListRef,
  pagination: orderPagination,
  search: orderSearchFn,
  handleDelete: orderHandleDelete,
  selectedKeys: orderSelectedKeys,
  select: orderTableSelect,
  selectAll: orderTableSelectAll
} = useTable((page) => {
  const params = {
    page: page.page,
    pageSize: page.pageSize,
    uid: orderQuery.uid ? Number(orderQuery.uid) : undefined,
    config_id: orderQuery.config_id,
    is_manual: orderQuery.is_manual,
    status: orderQuery.status
  }
  return pledgeOrderAPI.getList(params)
}, { immediate: false })

const getConfigName = (configId: number) => {
  const item = configOptions.value.find((opt) => opt.value === configId)
  return item?.label ?? '-'
}

const orderReset = () => {
  orderQuery.uid = ''
  orderQuery.config_id = undefined
  orderQuery.is_manual = undefined
  orderQuery.status = undefined
  orderSearchFn()
}

// ================================
// 手动添加订单弹窗
// ================================
const orderModalVisible = ref(false)
const orderFormRef = ref()
const orderForm = reactive<{
  add_type: 'config' | 'single'
  uid: string
  config_id: number | undefined
  rule_index: number // 选中该配置的第几条规则
  cid: number | undefined
  days: number
  price: number
}>({
  add_type: 'config',
  uid: '',
  config_id: undefined,
  rule_index: 0,
  cid: undefined,
  days: 1,
  price: 0
})

// 当前选中配置的规则列表（用于规则下拉）
const selectedConfigRules = computed(() => {
  if (orderForm.add_type !== 'config' || !orderForm.config_id) return []
  const cfg = configRecords.value.find((c) => c.id === orderForm.config_id)
  return cfg?.rules || []
})

const formatRuleOption = (rule: PledgeConfigItem['rules'][number]) => {
  const conditions: string[] = []
  if (rule.recharge_amount && Number.parseFloat(rule.recharge_amount) > 0) {
    conditions.push(`充值≥¥${rule.recharge_amount}`)
  }
  if (rule.order_count > 0) {
    conditions.push(`单量≥${rule.order_count}单`)
  }
  return `${conditions.join(' / ')} → ${rule.grant_days}天`
}

const orderRules = {
  add_type: [{ required: true, message: '请选择添加方式' }],
  uid: [{ required: true, message: '请输入用户UID' }],
  config_id: [{ required: true, message: '请选择密价配置', trigger: 'change' }],
  cid: [{ required: true, message: '请输入商品ID', trigger: 'blur' }],
  days: [{ required: true, message: '请输入密价天数', trigger: 'blur' }],
  price: [{ required: true, message: '请输入价格', trigger: 'blur' }]
}

const orderModalClose = () => {
  orderModalVisible.value = false
  orderFormRef.value?.resetFields()
}

const orderModalSubmit = async (done: (val: boolean) => void) => {
  if (!orderFormRef.value) {
    done(false)
    return
  }
  const errors = await orderFormRef.value.validate()
  if (errors) {
    done(false)
    return
  }

  try {
    if (orderForm.add_type === 'config') {
      // 校验规则是否存在
      if (selectedConfigRules.value.length === 0) {
        Message.warning('选中的配置没有规则，无法添加')
        done(false)
        return
      }
      if (orderForm.rule_index < 0 || orderForm.rule_index >= selectedConfigRules.value.length) {
        Message.warning('选中的规则不存在')
        done(false)
        return
      }
      const params: AddPledgeOrderParams = {
        uid: Number(orderForm.uid),
        config_id: orderForm.config_id as number,
        rule_index: orderForm.rule_index
      }
      await pledgeOrderAPI.add(params)
      Message.success('添加成功')
    } else {
      const params: AddPledgeSingleOrderParams = {
        uid: Number(orderForm.uid),
        cid: orderForm.cid as number,
        days: orderForm.days,
        price: orderForm.price
      }
      await pledgeOrderAPI.addSingle(params)
      Message.success('添加成功')
    }
    orderModalClose()
    done(true)
    orderSearchFn()
  } catch {
    done(false)
  }
}

const onOrderAdd = () => {
  orderForm.add_type = 'config'
  orderForm.uid = ''
  orderForm.config_id = undefined
  orderForm.rule_index = 0
  orderForm.cid = undefined
  orderForm.days = 1
  orderForm.price = 0
  orderModalVisible.value = true
}

const onOrderDelete = (record: PledgeOrderItem) => {
  pledgeOrderAPI.delete({ ids: [record.id] }).then(() => {
    Message.success('删除成功')
    orderSearchFn()
  }).catch((_err: any) => {
  })
}

const onOrderMulDelete = async () => {
  if (!orderSelectedKeys.value.length) {
    return Message.warning('请选择要删除的订单！')
  }
  await orderHandleDelete(() => pledgeOrderAPI.delete({ ids: orderSelectedKeys.value as number[] }), { successTip: '批量删除成功！' })
}

// ================================
// 初始化
// ================================
onMounted(() => {
  loadConfigOptions()
  orderSearchFn()
})
</script>

<style lang="scss" scoped>
.pledge-order-list {
  display: flex;
  flex: 1;
  flex-direction: column;
  width: 100%;
  overflow: hidden;
}

@media screen and (width <= 768px) {
  .pledge-order-list {
    flex: none;
    overflow-x: hidden;
  }
}
</style>
