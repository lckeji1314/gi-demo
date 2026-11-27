<template>
  <a-modal v-model:visible="visible" title="订单详情" width="calc(100% - 32px)" :modal-style="{ maxWidth: '720px' }" :fullscreen="isMobile" :footer="false" unmount-on-close @close="reset">
    <a-space direction="vertical" fill :size="20">
      <template v-if="order">
        <a-alert v-if="order.state === 'pending'" type="warning">{{ props.readOnly ? '上游结果待核对。' : '上游结果待核对，请点击同步订单，勿重复提交。' }}</a-alert>
        <a-descriptions :column="{ xs: 1, sm: 2 }" bordered>
          <a-descriptions-item label="订单编号">#{{ order.id }}</a-descriptions-item>
          <a-descriptions-item label="项目">{{ order.project_name }}</a-descriptions-item>
          <a-descriptions-item label="账号 / 姓名">{{ order.account }}</a-descriptions-item>
          <a-descriptions-item label="学校">{{ order.school || '—' }}</a-descriptions-item>
          <a-descriptions-item v-if="order.device_info" label="设备信息">{{ order.device_info }}</a-descriptions-item>
          <a-descriptions-item v-if="order.identity_info" label="身份信息">{{ order.identity_info }}</a-descriptions-item>
          <a-descriptions-item label="状态">{{ order.state === 'rejected' ? '下单未成功' : statusMap[order.status]?.label || '待同步' }}</a-descriptions-item>
          <a-descriptions-item label="完成次数">{{ order.complete_count }} / {{ order.count }}</a-descriptions-item>
          <a-descriptions-item label="距离 / 配速">{{ order.distance }} km / {{ order.pace }} 分钟</a-descriptions-item>
          <a-descriptions-item label="计划名称">{{ order.plan_name || '—' }}</a-descriptions-item>
          <a-descriptions-item label="跑步周期">{{ order.run_days.map((day) => weekOptions[day - 1]?.label).join('、') }}</a-descriptions-item>
          <a-descriptions-item label="跑步时段">{{ order.run_time_slot || '未指定' }}</a-descriptions-item>
          <a-descriptions-item label="跑步轨迹" :span="isMobile ? 1 : 2">{{ trackLabel }}</a-descriptions-item>
          <a-descriptions-item label="金额">¥ {{ order.amount }} / 按{{ billingLabels[order.billing_method] }}计费</a-descriptions-item>
          <a-descriptions-item label="已退金额">¥ {{ order.refund_amount }}</a-descriptions-item>
          <a-descriptions-item label="开始日期">{{ order.start_date }}</a-descriptions-item>
          <a-descriptions-item label="最后更新">{{ formatTime(order.updated_at) }}</a-descriptions-item>
          <a-descriptions-item label="状态说明" :span="2">{{ order.remarks || '—' }}</a-descriptions-item>
        </a-descriptions>
        <a-descriptions v-if="hasMetrics" title="运动配置" :column="{ xs: 1, sm: 2 }" bordered>
          <a-descriptions-item v-for="item in metrics" :key="item.key" :label="item.label">{{ order[item.key] ?? '—' }} {{ item.unit }}</a-descriptions-item>
        </a-descriptions>
        <a-button v-if="!props.readOnly" type="primary" :loading="loading" @click="sync">同步订单</a-button>
      </template>
    </a-space>
  </a-modal>
</template>

<script setup lang="ts">
import type { Order } from '@/apis/campus-sports/xingtu'
import { computed, ref } from 'vue'
import { syncOrder } from '@/apis/campus-sports/xingtu'
import { useDevice } from '@/hooks'
import { billingLabels, formatTime, statusMap, weekOptions } from '@/views/campus-sports/xingtu-sports/options'

const props = withDefaults(defineProps<{ readOnly?: boolean }>(), { readOnly: false })
const emit = defineEmits<{ (e: 'updated', order: Order): void }>()
const { isMobile } = useDevice()
const visible = ref(false)
const loading = ref(false)
const order = ref<Order>()
const metrics = [
  { key: 'calories', label: '卡路里', unit: 'kcal' },
  { key: 'cadence', label: '步频', unit: '步 / 分钟' },
  { key: 'heart_rate', label: '心率', unit: '次 / 分钟' },
  { key: 'elevation_gain', label: '爬升高度', unit: 'm' }
] as const
const hasMetrics = computed(() => metrics.some((item) => Number(order.value?.[item.key]) > 0))
const trackLabel = computed(() => (order.value?.template_id ? `${order.value.template_name || '轨迹 / 模板'}（#${order.value.template_id}）` : '未选择'))
let version = 0
const sync = async () => {
  if (loading.value || !order.value || props.readOnly) return
  const current = ++version
  const orderId = order.value.id
  loading.value = true
  try {
    const res = await syncOrder(orderId)
    if (current === version) order.value = res.data
    emit('updated', res.data)
  } finally {
    if (current === version) loading.value = false
  }
}
const reset = () => {
  version++
  order.value = undefined
  loading.value = false
}
const open = (item: Order) => {
  reset()
  order.value = { ...item, run_days: [...item.run_days] }
  visible.value = true
}
defineExpose({ open })
</script>
