<template>
  <a-modal
    :visible="visible"
    title="补报告"
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :footer="false"
    :mask-closable="false"
    @update:visible="emit('update:visible', $event)"
  >
    <a-form :model="form" layout="vertical">
      <a-form-item label="类型">
        <a-radio-group v-model="form.levelName" type="button">
          <a-radio v-if="record?.platform !== 'qzt'" value="日报">日报</a-radio>
          <a-radio value="周报">周报</a-radio>
          <a-radio value="月报">月报</a-radio>
          <a-radio v-if="record?.platform === 'gxy'" value="总结">总结</a-radio>
          <a-radio v-if="['gxy', 'xyb'].includes(record?.platform ?? '')" value="上班打卡">上班打卡</a-radio>
          <a-radio v-if="['gxy', 'xyb'].includes(record?.platform ?? '')" value="下班打卡">下班打卡</a-radio>
          <a-radio v-if="['gxy', 'xyb'].includes(record?.platform ?? '')" value="上下班打卡">上下班打卡</a-radio>
        </a-radio-group>
      </a-form-item>
      <a-row :gutter="16">
        <a-col :xs="12" :md="12">
          <a-form-item label="开始时间">
            <a-date-picker v-model="form.startTime" value-format="YYYY-MM-DD" style="width: 100%" />
          </a-form-item>
        </a-col>
        <a-col :xs="12" :md="12">
          <a-form-item label="结束时间">
            <a-date-picker v-model="form.endTime" value-format="YYYY-MM-DD" style="width: 100%" />
          </a-form-item>
        </a-col>
      </a-row>
      <a-form-item>
        <a-space justify="end" style="width: 100%">
          <a-button v-throttle-click @click="emit('update:visible', false)">取消</a-button>
          <a-button v-throttle-click type="primary" :loading="loading" @click="handleSubmit">确认下单</a-button>
        </a-space>
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { reactive, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

interface OrderItem {
  id: number
  phone: string
  platform: string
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
const form = reactive({ startTime: '', endTime: '', levelName: '日报' })

watch(() => props.visible, (val) => {
  if (val && props.record) {
    form.startTime = ''
    form.endTime = ''
    form.levelName = props.record.platform === 'qzt' ? '周报' : '日报'
  }
})

async function handleSubmit() {
  if (!form.startTime || !form.endTime) {
    return Message.error('请选择时间')
  }
  if (!props.record) return
  loading.value = true
  try {
    const res: any = await http.post('/cop_order/buPapers', {
      id: props.record.id,
      phone: props.record.phone,
      platform: props.record.platform,
      startTime: form.startTime,
      endTime: form.endTime,
      levelName: form.levelName
    })
    Message.success(res.message)
    emit('update:visible', false)
    emit('success')
  } finally {
    loading.value = false
  }
}
</script>
