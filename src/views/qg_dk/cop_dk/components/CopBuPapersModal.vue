<template>
  <a-modal
    :open="modelValue"
    title="补报告"
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :mask-closable="false"
    :footer="false"
    @update:open="$emit('update:modelValue', $event)"
  >
    <a-form :model="form" layout="vertical">
      <a-form-item label="类型">
        <a-radio-group v-model="form.levelName" type="button">
          <a-radio v-if="form.platform !== 'qzt'" value="日报">日报</a-radio>
          <a-radio value="周报">周报</a-radio>
          <a-radio value="月报">月报</a-radio>
          <a-radio v-if="form.platform === 'gxy'" value="总结">总结</a-radio>
          <a-radio v-if="form.platform === 'gxy'" value="上班打卡">上班打卡</a-radio>
          <a-radio v-if="form.platform === 'gxy'" value="下班打卡">下班打卡</a-radio>
          <a-radio v-if="form.platform === 'gxy'" value="上下班打卡">上下班打卡</a-radio>
        </a-radio-group>
      </a-form-item>

      <a-row :gutter="16">
        <a-col :xs="12" :md="12">
          <a-form-item label="开始时间">
            <a-date-picker
              v-model="form.startTime"
              value-format="YYYY-MM-DD"
              style="width: 100%"
            />
          </a-form-item>
        </a-col>
        <a-col :xs="12" :md="12">
          <a-form-item label="结束时间">
            <a-date-picker
              v-model="form.endTime"
              value-format="YYYY-MM-DD"
              style="width: 100%"
            />
          </a-form-item>
        </a-col>
      </a-row>

      <a-form-item>
        <a-space justify="end" style="width: 100%">
          <a-button @click="handleClose">取消</a-button>
          <a-button type="primary" :loading="submitLoading" @click="handleSubmit">确认下单</a-button>
        </a-space>
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { reactive, ref } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

defineOptions({ name: 'CopBuPapersModal' })

const props = withDefaults(defineProps<Props>(), {
  recordId: 0,
  platform: ''
})

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'success': []
}>()

interface Props {
  modelValue: boolean
  recordId: number
  platform: string
  phone: string
}

const { isMobile } = useDevice()

const form = reactive({
  id: props.recordId,
  phone: props.phone,
  platform: props.platform,
  startTime: '',
  endTime: '',
  levelName: props.platform === 'qzt' ? '周报' : '日报'
})

const submitLoading = ref(false)

async function handleSubmit() {
  if (!form.startTime || !form.endTime) {
    Message.error('请选择时间')
    return
  }
  submitLoading.value = true
  try {
    const res: any = await http.post('/cop_order/buPapers', { ...form })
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
