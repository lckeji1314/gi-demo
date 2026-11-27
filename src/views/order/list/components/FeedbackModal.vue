<template>
  <a-modal
    :visible="visible"
    title="售后反馈"
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    ok-text="提交"
    cancel-text="取消"
    :ok-loading="loading"
    @ok="handleSubmit"
    @cancel="handleClose"
    @update:visible="emit('update:visible', $event)"
  >
    <div class="feedback-form">
      <div class="feedback-form__item">
        <div class="feedback-form__label">订单号</div>
        <div class="feedback-form__value">
          <a-input :model-value="record?.oid" readonly />
        </div>
      </div>
      <div class="feedback-form__item">
        <div class="feedback-form__label">标题</div>
        <div class="feedback-form__value">
          <a-input :model-value="record?.ptname" readonly />
        </div>
      </div>
      <div class="feedback-form__item">
        <div class="feedback-form__label">反馈内容 <span class="required">*</span></div>
        <div class="feedback-form__value">
          <a-textarea
            v-model="content"
            placeholder="请描述您遇到的问题（5~300字）"
            :max-length="300"
            show-word-limit
            :auto-size="{ minRows: 3, maxRows: 5 }"
          />
        </div>
      </div>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { ref, watch } from 'vue'
import { submitFeedback } from '@/apis/order/list'
import { useDevice } from '@/hooks'

interface OrderItem {
  oid: string
  ptname?: string
  addtime?: string
}

const props = defineProps<{
  visible: boolean
  record: OrderItem | null
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const { isMobile } = useDevice()

const loading = ref(false)
const content = ref('')

watch(() => props.visible, (val) => {
  if (val) content.value = ''
})

async function handleSubmit() {
  if (!props.record) return

  // 下单 1 小时内不允许反馈
  if (props.record.addtime) {
    const orderTime = new Date(props.record.addtime.replace(/-/g, '/')).getTime()
    if (!Number.isNaN(orderTime) && Date.now() - orderTime < 60 * 60 * 1000) {
      Message.warning('下单未满 1 小时，暂时无法反馈，请稍后再试')
      return
    }
  }

  const text = content.value.trim()
  if (text.length < 5 || text.length > 300) {
    Message.warning('反馈内容需为 5~300 字')
    return
  }

  loading.value = true
  try {
    await submitFeedback({
      oid: props.record.oid,
      title: props.record.ptname || '',
      content: text
    })
    Message.success('反馈提交成功')
    emit('update:visible', false)
    emit('success')
  } finally {
    loading.value = false
  }
}

function handleClose() {
  content.value = ''
  emit('update:visible', false)
}
</script>

<style scoped lang="scss">
.feedback-form {
  &__item {
    margin-bottom: 16px;
  }

  &__label {
    margin-bottom: 8px;
    font-size: 14px;
    color: var(--color-text-1);

    .required {
      margin-left: 4px;
      color: #f53f3c;
    }
  }

  &__value {
    width: 100%;
  }
}
</style>
