<template>
  <a-modal
    :visible="visible"
    title="升级绑微"
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :footer="false"
    :mask-closable="false"
    @update:visible="emit('update:visible', $event)"
  >
    <a-alert type="warning">
      <ol style=" padding-left: 20px;margin: 0;">
        <li>绑定微信将会一次性<span style=" font-weight: bold;color: rgb(var(--danger-6));">扣除本平台余额{{ (price * 1000).toFixed(2) }}元</span>作为绑定升级费用，且永久不可退。</li>
        <li>绑定后每日单价将会提升至目前单价的5倍，需要补齐剩余天数的4倍费用。</li>
      </ol>
    </a-alert>
    <a-form-item label="预计补充费用" style="margin-top: 16px;">
      <a-input :model-value="bindWxMoney" readonly><template #append>元</template></a-input>
    </a-form-item>
    <a-form-item>
      <a-space justify="end" style="width: 100%">
        <a-button v-throttle-click @click="emit('update:visible', false)">取消</a-button>
        <a-button v-throttle-click type="primary" :loading="loading" @click="handleSubmit">确认升级</a-button>
      </a-space>
    </a-form-item>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { computed, ref } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'
import { calcTrueDays } from '../utils/copOrder'

interface OrderItem {
  id: number
  phone: string
  platform: string
  end_time: string
  check_week: string
}

const props = defineProps<{
  visible: boolean
  record: OrderItem | null
  price: number
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'success'): void
}>()

const { isMobile } = useDevice()

const loading = ref(false)

const bindWxMoney = computed(() => {
  if (!props.record?.end_time || !props.record?.check_week) return '0'
  const checkWeek = props.record.check_week.split(',')
  if (checkWeek.length === 0) return '0'
  const day = calcTrueDays(props.record.end_time, checkWeek)
  return (props.price * day * 4).toFixed(2)
})

async function handleSubmit() {
  if (!props.record) return
  loading.value = true
  try {
    const res: any = await http.post('/cop_order/bindWx', {
      id: props.record.id,
      phone: props.record.phone,
      platform: props.record.platform,
      end_time: props.record.end_time,
      check_week: props.record.check_week?.split(',') || []
    })
    Message.success(res.message)
    emit('update:visible', false)
    emit('success')
  } finally {
    loading.value = false
  }
}
</script>
