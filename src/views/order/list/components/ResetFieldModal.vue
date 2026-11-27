<template>
  <a-modal
    :visible="visible"
    :title="title"
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    ok-text="确定"
    cancel-text="取消"
    :ok-loading="loading"
    @ok="handleSubmit"
    @cancel="handleClose"
    @update:visible="emit('update:visible', $event)"
  >
    <div class="reset-form">
      <div class="reset-form__item">
        <div class="reset-form__label">订单号</div>
        <div class="reset-form__value">
          <a-input :model-value="record?.oid" readonly />
        </div>
      </div>
      <div class="reset-form__item">
        <div class="reset-form__label">{{ fieldLabel }} <span class="required">*</span></div>
        <div class="reset-form__value">
          <a-input
            v-model="fieldValue"
            :placeholder="placeholder"
            allow-clear
          />
        </div>
      </div>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import { resetCycle, resetDuration, resetScore } from '@/apis/order/list'
import { useDevice } from '@/hooks'

type ResetType = 'cycle' | 'score' | 'duration'

interface OrderItem {
  oid: string
}

const props = defineProps<{
  visible: boolean
  record: OrderItem | null
  type: ResetType
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const { isMobile } = useDevice()

const loading = ref(false)
const fieldValue = ref('')

const title = computed(() => ({ cycle: '重设周期', score: '重设分数', duration: '重设时长' }[props.type]))
const fieldLabel = computed(() => ({ cycle: '周期值', score: '分数值', duration: '时长值' }[props.type]))
const placeholder = computed(() => ({
  cycle: '请输入周期值（如：3，单位：天）',
  score: '请输入分数值（如：95）',
  duration: '请输入时长值（如：3，单位：小时）'
}[props.type]))

watch(() => props.visible, (val) => {
  if (val) fieldValue.value = ''
})

async function handleSubmit() {
  if (!fieldValue.value.trim()) {
    Message.warning(`请输入${fieldLabel.value}`)
    return
  }
  if (!props.record) return

  loading.value = true
  try {
    const oid = props.record.oid
    const val = fieldValue.value.trim()
    let res: any

    if (props.type === 'cycle') {
      res = await resetCycle(oid, val)
      if (res.success) {
        Message.success(res.message || '重设周期成功')
      }
    } else if (props.type === 'score') {
      res = await resetScore(oid, val)
      if (res.success) {
        Message.success(res.message || '重设分数成功')
      }
    } else {
      res = await resetDuration(oid, val)
      Message.success((res as any)?.message || '重设时长成功')
    }

    emit('update:visible', false)
    emit('success')
  } finally {
    loading.value = false
  }
}

function handleClose() {
  fieldValue.value = ''
  emit('update:visible', false)
}
</script>

<style scoped lang="scss">
.reset-form {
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
