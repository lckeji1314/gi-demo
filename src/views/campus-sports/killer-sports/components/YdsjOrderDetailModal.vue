<template>
  <a-modal :visible="visible" title="订单详情" :width="isMobileModal ? '100%' : '760px'" :footer="false" @update:visible="emit('update:visible', $event)" @cancel="close">
    <div class="detail-toolbar">
      <span>订单 {{ orderData?.id }} · {{ orderData?.user }}</span>
      <a-button :loading="loading" @click="load">重新获取</a-button>
    </div>
    <a-spin :loading="loading" style="width: 100%; min-height: 120px">
      <a-alert v-if="error" type="error">{{ error }}</a-alert>
      <div v-else-if="detail" class="detail-content">
        <a-alert :type="detail.progress_fresh ? 'success' : 'info'" aria-live="polite">{{ sourceDescription }}</a-alert>
        <section>
          <h4>本笔订单回执</h4>
          <div class="detail-meta">
            <a-tag>{{ detail.status_text }}</a-tag>
            <span>{{ receiptLabel }}</span>
            <span v-if="detail.status_updated_at">核对时间：{{ detail.status_updated_at }}</span>
          </div>
          <p class="detail-text">{{ detail.status_content || '暂无状态说明' }}</p>
          <p v-if="detail.upstream_order_status" class="detail-text">
            {{ [4, 5].includes(detail.status) ? '原下单回执（不代表当前退款状态）' : '上游下单回执' }}：{{ detail.upstream_order_status }}
          </p>
        </section>
        <a-divider />
        <section>
          <h4>{{ detail.progress_source === 'history' ? '历史跑步记录' : '账号跑步进度' }}</h4>
          <div class="detail-meta">
            <span>跑步：{{ detail.is_run === 1 ? '开启' : '关闭' }}</span>
            <span v-if="detail.remote_status">学生状态：{{ detail.remote_status }}</span>
            <span>周天：{{ weekLabel }}</span>
          </div>
          <p v-if="detail.progress_updated_at" class="detail-caption">最近确认时间：{{ detail.progress_updated_at }}</p>
          <p v-if="progressText" class="detail-text">{{ progressText }}</p>
          <a-empty v-else description="暂无已确认的跑步进度" />
        </section>
        <a-divider />
        <section>
          <h4>操作记录 <span class="detail-caption">{{ detail.progress_fresh ? '实时' : '最近保存的记录' }}</span></h4>
          <p v-if="detail.tmp_info" class="detail-text">{{ detail.tmp_info }}</p>
          <a-empty v-else description="暂无操作记录" />
        </section>
      </div>
    </a-spin>
  </a-modal>
</template>

<script setup lang="ts">
import type { YdsjOrderDetail, YdsjOrderItem } from '@/apis/campus-sports/ydsj'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { getYdsjOrderDetail, WEEK_OPTIONS } from '@/apis/campus-sports/ydsj'

const props = withDefaults(defineProps<{ visible: boolean, orderData: YdsjOrderItem | null, isMobileModal?: boolean }>(), { isMobileModal: false })
const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'loaded', value: YdsjOrderDetail): void
}>()
const loading = ref(false)
const error = ref('')
const detail = ref<YdsjOrderDetail | null>(null)
let controller: AbortController | undefined
let generation = 0

const receiptLabel = computed(() => ({ realtime: '本次已核对', cache: '上次保存的回执', local: '本地订单记录' })[detail.value?.receipt_source || 'local'])
const progressText = computed(() => detail.value?.progress_fresh ? detail.value.progress_info : detail.value?.cached_progress_info)
const sourceDescription = computed(() => {
  if (detail.value?.progress_source === 'history') return '当前显示本笔订单的历史记录，不再获取同账号的新进度。'
  if (detail.value?.progress_fresh) return '本次已获取实时跑步进度，同账号、同运动类型的有效订单共用此进度。'
  if (detail.value?.progress_source === 'cache') return '实时进度暂未确认，以下为最近保存的进度和操作记录。'
  return '实时进度暂未确认，目前没有可用的进度缓存，请稍后重新获取。'
})
const weekLabel = computed(() => (detail.value?.run_week || []).map((day) => WEEK_OPTIONS.find((item) => item.value === day)?.label || day).join('、') || '未设置')

async function load() {
  controller?.abort()
  const current = ++generation
  if (!props.visible || !props.orderData) return
  controller = new AbortController()
  loading.value = true
  error.value = ''
  try {
    const response = await getYdsjOrderDetail(props.orderData.id, controller.signal)
    if (current !== generation) return
    detail.value = response.data
    emit('loaded', response.data)
  } catch (cause) {
    if (current !== generation) return
    error.value = cause instanceof Error ? cause.message : '详情加载失败'
  } finally {
    if (current === generation) loading.value = false
  }
}
function close() {
  emit('update:visible', false)
}
watch(() => [props.visible, props.orderData?.id] as const, () => {
  detail.value = null
  error.value = ''
  load()
}, { immediate: true })
onBeforeUnmount(() => {
  ++generation
  controller?.abort()
})
</script>

<style scoped>
.detail-toolbar { display: flex; gap: 12px; align-items: center; justify-content: space-between; margin-bottom: 16px; }
.detail-meta { display: flex; flex-wrap: wrap; gap: 12px; color: var(--color-text-2); }
.detail-text { line-height: 1.7; overflow-wrap: anywhere; white-space: pre-wrap; }
.detail-caption { font-size: 12px; font-weight: normal; color: var(--color-text-3); }
</style>
