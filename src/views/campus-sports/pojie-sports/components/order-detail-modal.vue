<template>
  <a-modal v-model:visible="visible" :title="`订单 #${order?.id || ''} · 详情`" width="calc(100% - 32px)" :modal-style="{ maxWidth: '760px' }" :fullscreen="isMobile" :footer="false" unmount-on-close>
    <a-space direction="vertical" fill :size="20">
      <a-alert v-if="failed" type="error">详情加载失败。<template #action><a-button @click="load">重新加载</a-button></template></a-alert>
      <a-spin :loading="loading" class="detail-content">
        <template v-if="order">
          <a-alert v-if="order.state === 'pending'" type="warning" class="detail-notice">订单结果待核对，请同步订单后确认结果，避免重复下单。</a-alert>
          <a-alert v-if="order.info" class="detail-notice">{{ order.info }}</a-alert>
          <a-descriptions :column="{ xs: 1, sm: 2 }" bordered size="medium">
            <a-descriptions-item label="运动项目">{{ order.project_name }}</a-descriptions-item>
            <a-descriptions-item label="账号">{{ order.user }}</a-descriptions-item>
            <a-descriptions-item label="学校">{{ order.school || '—' }}</a-descriptions-item>
            <a-descriptions-item label="状态"><a-tag :color="statusColors[order.status]">{{ order.state === 'pending' ? '结果待核对' : order.state === 'rejected' ? '下单未成功' : order.status || '待同步' }}</a-tag></a-descriptions-item>
            <a-descriptions-item label="跑步类型">{{ order.rule }}</a-descriptions-item>
            <a-descriptions-item label="围栏 / 跑区">{{ order.fence || '—' }}</a-descriptions-item>
            <a-descriptions-item label="跑步进度">{{ order.done_times }} / {{ order.run_times }} 次</a-descriptions-item>
            <a-descriptions-item label="单次距离">{{ order.distance }} km</a-descriptions-item>
            <a-descriptions-item label="开始日期">{{ order.start_date || '—' }}</a-descriptions-item>
            <a-descriptions-item label="执行时间">{{ order.start_time }}～{{ order.end_time }}</a-descriptions-item>
            <a-descriptions-item label="跑步星期">{{ daysText(order.run_days) }}</a-descriptions-item>
            <a-descriptions-item label="配速">{{ order.pace || '默认' }}</a-descriptions-item>
            <a-descriptions-item label="订单金额">¥ {{ order.amount }}</a-descriptions-item>
            <a-descriptions-item label="已退金额">¥ {{ order.refund_amount || '0' }}</a-descriptions-item>
            <a-descriptions-item label="下单时间">{{ formatTime(order.created_at) }}</a-descriptions-item>
            <a-descriptions-item label="更新时间">{{ formatTime(order.updated_at) }}</a-descriptions-item>
          </a-descriptions>
        </template>
      </a-spin>
      <a-divider orientation="left">执行日志</a-divider>
      <a-alert v-if="logsFailed" type="warning">日志加载失败。<template #action><a-button @click="loadLogs">重试</a-button></template></a-alert>
      <a-spin :loading="logsLoading" class="detail-content">
        <a-empty v-if="!logsLoading && !logs.length && !logsFailed" description="暂无执行日志" />
        <ul v-else class="log-list"><li v-for="(line, index) in logs" :key="index">{{ logText(line) }}</li></ul>
      </a-spin>
    </a-space>
  </a-modal>
</template>

<script setup lang="ts">
import type { Order } from '@/apis/campus-sports/pojie'
import { ref, watch } from 'vue'
import { getOrder, getOrderLogs } from '@/apis/campus-sports/pojie'
import { useDevice } from '@/hooks'
import { daysText, formatTime, statusColors } from '../options'

const emit = defineEmits<{
  (e: 'updated', order: Order): void
}>()
const { isMobile } = useDevice()
const visible = ref(false)
const order = ref<Order>()
const loading = ref(false)
const failed = ref(false)
const logsLoading = ref(false)
const logsFailed = ref(false)
const logs = ref<unknown[]>([])
let version = 0
const logText = (line: unknown) => {
  if (typeof line === 'string')
    return line
  if (!line || typeof line !== 'object')
    return String(line ?? '')
  const item = line as Record<string, unknown>
  return [item.time || item.created_at || item.date, item.content || item.msg || item.message || JSON.stringify(item)].filter(Boolean).join(' · ')
}
const load = async () => {
  if (!order.value)
    return
  const current = version
  loading.value = true
  failed.value = false
  try {
    const res = await getOrder(order.value.id)
    if (current !== version || !visible.value)
      return
    order.value = res.data
    emit('updated', res.data)
  } catch {
    if (current === version)
      failed.value = true
  } finally {
    if (current === version)
      loading.value = false
  }
}
const loadLogs = async () => {
  if (!order.value || order.value.state !== 'confirmed')
    return
  const current = version
  logsLoading.value = true
  logsFailed.value = false
  try {
    const res = await getOrderLogs(order.value.id)
    if (current === version && visible.value)
      logs.value = res.data || []
  } catch {
    if (current === version)
      logsFailed.value = true
  } finally {
    if (current === version)
      logsLoading.value = false
  }
}
const open = (item: Order) => {
  version++
  order.value = item
  visible.value = true
  logs.value = []
  logsFailed.value = false
  logsLoading.value = false
  void load()
  void loadLogs()
}
watch(visible, (value) => {
  if (!value)
    version++
})
defineExpose({ open })
</script>

<style scoped>
.detail-content { width: 100%; }
.detail-notice { margin-bottom: 16px; }
.log-list { max-height: 320px; padding: 0; margin: 0; overflow: auto; list-style: none; }
.log-list li { padding: 12px 0; line-height: 1.7; color: var(--color-text-2); overflow-wrap: anywhere; white-space: pre-wrap; border-bottom: 1px solid var(--color-border-2); }
</style>
