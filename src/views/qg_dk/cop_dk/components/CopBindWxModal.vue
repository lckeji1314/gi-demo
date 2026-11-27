<template>
  <a-modal
    :open="modelValue"
    title="升级绑微"
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :mask-closable="false"
    :footer="false"
    @update:open="$emit('update:modelValue', $event)"
  >
    <a-alert type="warning">
      <ol style=" padding-left: 20px;margin: 0;">
        <li>
          绑定微信将会一次性
          <span style=" font-weight: bold;color: rgb(var(--danger-6));">扣除本平台余额{{ bindCost }}元</span>
          作为绑定升级费用，且永久不可退。
        </li>
        <li>绑定后每日单价将会提升至目前单价的5倍，需要补齐剩余天数的4倍费用。</li>
      </ol>
    </a-alert>

    <a-form-item label="预计补充费用" style="margin-top: 16px;">
      <a-input :model-value="bindMoney" readonly>
        <template #append>元</template>
      </a-input>
    </a-form-item>

    <a-form-item>
      <a-space justify="end" style="width: 100%">
        <a-button @click="handleClose">取消</a-button>
        <a-button type="primary" :loading="submitLoading" @click="handleSubmit">确认升级</a-button>
      </a-space>
    </a-form-item>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { computed, ref } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

defineOptions({ name: 'CopBindWxModal' })

const props = withDefaults(defineProps<Props>(), {
  recordId: 0
})

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'success': []
}>()

interface Props {
  modelValue: boolean
  /** 父组件计算传入的绑微费用 */
  bindMoney: string
  /** 订单 ID */
  recordId: number
  /** 平台类型 */
  platform: string
  /** 账号 */
  phone: string
}

const { isMobile } = useDevice()

const submitLoading = ref(false)

const bindCost = computed(() => {
  // 固定 1000 元绑定费
  return '1000.00'
})

async function handleSubmit() {
  submitLoading.value = true
  try {
    const res: any = await http.post('/cop_order/bindWx', {
      id: props.recordId,
      phone: props.phone,
      platform: props.platform
    })
    Message.success(res.message || '操作成功')
    emit('update:modelValue', false)
    emit('success')
  } catch { /* empty */ } finally {
    submitLoading.value = false
  }
}

function handleClose() {
  emit('update:modelValue', false)
}
</script>
