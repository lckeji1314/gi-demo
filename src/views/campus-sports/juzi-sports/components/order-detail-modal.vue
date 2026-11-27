<template>
  <a-modal v-model:visible="visible" :title="`订单 #${order?.id || ''} · ${faceMode ? '刷脸记录' : '详情'}`" width="calc(100% - 32px)" :modal-style="{ maxWidth: '760px' }" :fullscreen="isMobile" :footer="false" unmount-on-close>
    <a-space direction="vertical" fill :size="20">
      <a-alert v-if="failed" type="error">详情加载失败。<template #action><a-button :loading="loading" @click="load">重新加载</a-button></template></a-alert>
      <a-spin :loading="loading" class="detail-content">
        <template v-if="order">
          <a-alert v-if="order.state === 'pending' || order.pending_operation" type="warning" class="detail-notice">{{ operationName }}结果待核对，请从订单操作中恢复原请求，避免重复提交。</a-alert>
          <a-descriptions :column="{ xs: 1, sm: 2 }" bordered size="medium">
            <a-descriptions-item label="运动项目">{{ order.service_name || serviceName(order.service) }}</a-descriptions-item>
            <a-descriptions-item label="账号">{{ order.user }}</a-descriptions-item>
            <a-descriptions-item label="学校">{{ order.school || (order.service === 'ttts' ? '学校自动识别中' : '—') }}</a-descriptions-item>
            <a-descriptions-item label="订单状态"><a-tag :color="statusColors[order.status]">{{ order.state === 'pending' ? '结果待核对' : order.state === 'rejected' ? '下单未成功' : order.status || '待同步' }}</a-tag></a-descriptions-item>
            <a-descriptions-item label="执行状态">{{ order.today_status || '待更新' }}</a-descriptions-item>
            <a-descriptions-item label="上游订单号">{{ order.yid || '待确认' }}</a-descriptions-item>
            <a-descriptions-item v-if="order.service === 'ttts'" label="服务模式">{{ modeName(order.workMode) }}</a-descriptions-item>
            <a-descriptions-item v-if="order.drillPlan?.length" label="作业组合">{{ drillPlanText(order.drillPlan) }}</a-descriptions-item>
            <a-descriptions-item v-if="order.fence" label="校区 / 跑区">{{ order.fence }}</a-descriptions-item>
            <a-descriptions-item label="执行进度">{{ order.finished }} / {{ order.quantity }} 次</a-descriptions-item>
            <a-descriptions-item v-if="Number(order.distance) > 0" label="单次距离">{{ order.distance }} km</a-descriptions-item>
            <a-descriptions-item label="开始日期">{{ order.startDate || '—' }}</a-descriptions-item>
            <a-descriptions-item label="执行时间">{{ order.startTimeRange || '—' }}</a-descriptions-item>
            <a-descriptions-item :label="isRunWeek ? '执行星期' : '休息日'">{{ daysText(isRunWeek ? order.runWeekDay : order.norunWeekDay) }}</a-descriptions-item>
            <a-descriptions-item v-if="['yyd', 'hqt'].includes(order.service)" label="每周执行次数">{{ order.runWeekTimes }} 次</a-descriptions-item>
            <a-descriptions-item label="配速范围">{{ order.speedRange?.join('～') || '—' }} 分钟 / km</a-descriptions-item>
            <a-descriptions-item label="累计支付金额">¥ {{ order.amount }}</a-descriptions-item>
            <a-descriptions-item label="已退金额">¥ {{ order.refund_amount || '0' }}</a-descriptions-item>
            <a-descriptions-item label="下单时间">{{ formatTime(order.created_at) }}</a-descriptions-item>
            <a-descriptions-item label="更新时间">{{ formatTime(order.updated_at) }}</a-descriptions-item>
          </a-descriptions>
          <a-alert v-if="order.service === 'ttts' && !order.school" class="school-notice">学校正在由运动平台识别。请先同步订单，确认学校后再更新运动密码。</a-alert>
          <a-descriptions v-if="detailFields.length" :column="{ xs: 1, sm: 2 }" bordered size="medium" class="upstream-details"><a-descriptions-item v-for="field in detailFields" :key="field.label" :label="field.label">{{ field.value }}</a-descriptions-item></a-descriptions>
        </template>
      </a-spin>
      <a-divider orientation="left">{{ faceMode ? '刷脸记录（2026 年 7 月 1 日起）' : '执行记录' }}</a-divider>
      <a-alert v-if="recordsFailed" type="error">刷脸记录加载失败。<template #action><a-button :loading="recordsLoading" @click="loadFaceRecords">重试</a-button></template></a-alert>
      <a-spin :loading="recordsLoading" class="detail-content">
        <a-empty v-if="!records.length && !recordsFailed" :description="faceMode ? '暂无刷脸记录' : '暂无执行记录'" />
        <ul v-else class="log-list"><li v-for="(line, index) in records" :key="index">{{ line }}</li></ul>
      </a-spin>
    </a-space>
  </a-modal>
</template>

<script setup lang="ts">
import type { Order } from '@/apis/campus-sports/juzi'
import { computed, ref, watch } from 'vue'
import { getFaceRecords, getOrder } from '@/apis/campus-sports/juzi'
import { useDevice } from '@/hooks'
import { daysText, drillPlanText, formatTime, modeName, serviceName, statusColors } from '../options'

const emit = defineEmits<{ (e: 'updated', order: Order): void }>()
const { isMobile } = useDevice()
const visible = ref(false)
const order = ref<Order>()
const loading = ref(false)
const failed = ref(false)
const faceMode = ref(false)
const recordsLoading = ref(false)
const recordsFailed = ref(false)
const faceRecords = ref<unknown[]>([])
let version = 0
const isRunWeek = computed(() => ['tsn', 'tsn2'].includes(order.value?.service || ''))
const operationName = computed(() => ({ order: '下单', renew: '续费', refund: '退款' })[order.value?.pending_operation?.kind || 'order'] || '操作')
const detailFields = computed(() => Object.entries({ todayStartTime: '今日开始', todayOverTime: '今日结束', todaySpeed: '今日配速', todayDistance: '今日距离', remark: '执行说明' }).flatMap(([key, label]) => {
  const value = order.value?.detail?.[key]
  return value === undefined || value === null || value === '' ? [] : [{ label, value: String(value) }]
}))
const logText = (line: unknown) => {
  if (typeof line === 'string') return line
  if (!line || typeof line !== 'object') return String(line ?? '')
  const value = line as Record<string, unknown>
  return [value.atttime || value.time || value.date, value.machinesn || value.content || value.msg || value.message].filter(Boolean).join(' · ')
}
const records = computed(() => {
  const raw = faceMode.value ? faceRecords.value : order.value?.detail?.records
  return (Array.isArray(raw) ? raw : raw ? [raw] : []).map(logText).filter(Boolean)
})
const load = async () => {
  if (!order.value) return
  const current = version
  loading.value = true
  failed.value = false
  try {
    const response = await getOrder(order.value.id)
    if (current !== version || !visible.value) return
    order.value = response.data
    emit('updated', response.data)
  } catch {
    if (current === version) failed.value = true
  } finally {
    if (current === version) loading.value = false
  }
}
const loadFaceRecords = async () => {
  if (!order.value) return
  const current = version
  recordsLoading.value = true
  recordsFailed.value = false
  try {
    const response = await getFaceRecords(order.value.id)
    if (current === version && visible.value) faceRecords.value = response.data
  } catch {
    if (current === version) recordsFailed.value = true
  } finally {
    if (current === version) recordsLoading.value = false
  }
}
const open = (item: Order, face = false) => {
  version++
  order.value = item
  faceMode.value = face
  visible.value = true
  faceRecords.value = []
  recordsFailed.value = false
  recordsLoading.value = false
  void load()
  if (face) void loadFaceRecords()
}
watch(visible, (value) => {
  if (!value) version++
})
defineExpose({ open })
</script>

<style scoped>
.detail-content { width: 100%; }
.detail-notice { margin-bottom: 16px; }
.upstream-details { margin-top: 16px; }
.school-notice { margin-top: 16px; }
.log-list { max-height: 320px; padding: 0; margin: 0; overflow: auto; list-style: none; }
.log-list li { padding: 12px 0; line-height: 1.7; color: var(--color-text-2); overflow-wrap: anywhere; white-space: pre-wrap; border-bottom: 1px solid var(--color-border-2); }
</style>
