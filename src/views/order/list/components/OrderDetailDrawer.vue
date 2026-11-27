<template>
  <a-drawer
    :visible="visible"
    title="订单详情"
    :width="isMobile ? '100%' : 640"
    :body-style="{ padding: isMobile ? '8px' : '12px' }"
    :footer="false"
    unmount-on-close
    @cancel="emit('update:visible', false)"
  >
    <div class="order-detail">
      <!-- 基本信息区域 -->
      <a-card :bordered="false" size="small">
        <template #title>
          <div class="detail-title">
            <span class="title-icon"><IconFile /></span>
            <span>基本信息</span>
          </div>
        </template>
        <a-descriptions :column="isMobile ? 1 : 2" bordered size="small" table-layout="fixed">
          <a-descriptions-item label="订单号">
            <a-input :model-value="record?.oid" readonly class="readonly-input" />
          </a-descriptions-item>
          <a-descriptions-item label="平台">
            <a-tag color="blue">{{ record?.ptname || '-' }}</a-tag>
          </a-descriptions-item>
          <a-descriptions-item label="学校">{{ record?.school || '-' }}</a-descriptions-item>
          <a-descriptions-item label="课程">{{ record?.kcname || '-' }}</a-descriptions-item>
          <a-descriptions-item label="账号">{{ record?.user || '-' }}</a-descriptions-item>
          <a-descriptions-item label="密码">{{ record?.pass || '-' }}</a-descriptions-item>
        </a-descriptions>
      </a-card>

      <!-- 状态信息区域 -->
      <a-card :bordered="false" size="small">
        <template #title>
          <div class="detail-title">
            <span class="title-icon"><IconUser /></span>
            <span>状态信息</span>
          </div>
        </template>
        <a-descriptions :column="isMobile ? 1 : 2" bordered size="small" table-layout="fixed">
          <a-descriptions-item label="订单状态">
            <a-tag :color="getStatusColor(record?.status)">
              {{ record?.status || '-' }}
            </a-tag>
          </a-descriptions-item>
          <a-descriptions-item label="进度">
            <a-space wrap class="gi_m0">
              <a-progress
                :percent="getProgressRatio(getProcessPercent(record?.process, record?.status))"
                type="circle"
                :width="46"
                :stroke-width="3"
              >
                <template #text>
                  <span style="font-size:11px;line-height:1;white-space:nowrap;">{{ formatProcessPercent(getProcessPercent(record?.process, record?.status)) }}%</span>
                </template>
              </a-progress>
              <span class="process-text">{{ record?.process || '-' }}</span>
            </a-space>
          </a-descriptions-item>
          <a-descriptions-item label="花费">¥{{ record?.cost || '0' }}</a-descriptions-item>
        </a-descriptions>
      </a-card>

      <OrderActivityLog v-if="visible && record?.oid" :key="record.oid" :order-id="record.oid" />

      <!-- 考试信息区域 -->
      <a-card :bordered="false" size="small">
        <template #title>
          <div class="detail-title">
            <span class="title-icon"><IconEdit /></span>
            <span>考试信息</span>
          </div>
        </template>
        <a-descriptions :column="1" bordered size="small" table-layout="fixed">
          <a-descriptions-item label="考试开始时间">
            {{ record?.examStartTime || '-' }}
          </a-descriptions-item>
          <a-descriptions-item label="考试结束时间">
            {{ record?.examEndTime || '-' }}
          </a-descriptions-item>
          <a-descriptions-item label="课程ID">{{ record?.kcid || '-' }}</a-descriptions-item>
        </a-descriptions>
      </a-card>

      <!-- 下单备注区域 -->
      <a-card v-if="remarkItems.length" :bordered="false" size="small">
        <template #title>
          <div class="detail-title">
            <span class="title-icon"><IconMessage /></span>
            <span>下单备注</span>
          </div>
        </template>
        <a-descriptions :column="1" bordered size="small" table-layout="fixed">
          <a-descriptions-item v-for="item in remarkItems" :key="item.label" :label="item.label">
            {{ item.value }}
          </a-descriptions-item>
        </a-descriptions>
      </a-card>

      <!-- 其他信息区域 -->
      <a-card :bordered="false" size="small">
        <template #title>
          <div class="detail-title">
            <span class="title-icon"><IconEye /></span>
            <span>其他信息</span>
          </div>
        </template>
        <a-descriptions :column="1" bordered size="small" table-layout="fixed">
          <a-descriptions-item label="下单时间">{{ record?.addtime || '-' }}</a-descriptions-item>
          <a-descriptions-item v-if="record?.remarks?.trim()" label="订单详情">
            <a-textarea :model-value="record?.remarks" readonly :auto-size="{ minRows: 2, maxRows: 4 }" class="readonly-textarea" />
          </a-descriptions-item>
        </a-descriptions>
      </a-card>
    </div>
  </a-drawer>
</template>

<script setup lang="ts">
import type { RemarkItem } from '../types'
import { IconEdit, IconEye, IconFile, IconMessage, IconUser } from '@arco-design/web-vue/es/icon'
import { computed } from 'vue'
import { useDevice } from '@/hooks'
import { getProcessPercent } from '../utils/status'
import OrderActivityLog from './OrderActivityLog.vue'

interface OrderItem {
  oid: string
  ptname?: string
  school?: string
  user?: string
  pass?: string
  kcname?: string
  cost?: number
  addtime?: string
  status?: string
  process?: string | number
  remarks?: string
  remark_items?: RemarkItem[]
  kcid?: string
  examStartTime?: string
  examEndTime?: string
}

const props = defineProps<{
  visible: boolean
  record: OrderItem | null
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
}>()

const { isMobile } = useDevice()

// 后端已按商品备注配置把 ddremark 翻译成 label/value，这里只做空值兜底
const remarkItems = computed<RemarkItem[]>(() => (props.record?.remark_items ?? []).filter((item) => item.value?.trim()))

function getStatusColor(status: string | undefined): string {
  if (!status) return 'gray'
  if (status.includes('异常') || status.includes('错误') || status.includes('失败')) return 'red'
  if (status.includes('待') || status.includes('排队') || status.includes('补刷')) return 'orangered'
  if (status.includes('处理中') || status.includes('进行中') || status.includes('上号')) return 'blue'
  if (status.includes('暂停') || status.includes('停止') || status.includes('退款') || status.includes('取消')) return 'gray'
  if (status.includes('完成') || status.includes('已考试') || status.includes('成功')) return 'green'
  return 'gray'
}

function getProgressRatio(percent: number): number {
  return Math.min(1, Math.max(0, Number((percent / 100).toFixed(6))))
}

function formatProcessPercent(percent: number): string {
  return String(Number(percent.toFixed(2)))
}
</script>

<style scoped lang="scss">
.order-detail {
  display: flex;
  flex-direction: column;
  gap: 8px;

  :deep(.arco-card-header) { min-height: 36px; padding: 8px 12px; }
  :deep(.arco-card-body) { padding: 0 12px 10px; }
  :deep(.arco-descriptions td) { padding: 6px 10px; }
  :deep(.arco-descriptions-item-label-block) { width: 104px; white-space: normal; }

  .detail-title {
    display: flex;
    gap: 6px;
    align-items: center;
    font-size: 13px;
    font-weight: 500;

    .title-icon {
      font-size: 15px;
      color: var(--color-primary);
    }
  }

  .readonly-input :deep(.arco-input),
  .readonly-textarea :deep(.arco-textarea) { background-color: var(--color-fill-1); }
}
</style>
