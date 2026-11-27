<template>
  <a-modal :visible="visible" title="批量修改跑步时间" :width="isMobile ? '100%' : '500px'" :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}" :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}" :ok-loading="loading" @ok="submit" @update:visible="emit('update:visible', $event)">
    <a-form :model="form" layout="vertical">
      <a-form-item label="生效起始日期" required>
        <a-date-picker v-model="form.start_date" format="YYYY-MM-DD" value-format="YYYY-MM-DD" style="width: 100%" />
      </a-form-item>
      <a-form-item label="执行时间段" required>
        <a-row :gutter="12">
          <a-col :span="12"><a-time-picker v-model="form.start_time" format="HH:mm:ss" value-format="HH:mm:ss" placeholder="开始时间" style="width: 100%" /></a-col>
          <a-col :span="12"><a-time-picker v-model="form.end_time" format="HH:mm:ss" value-format="HH:mm:ss" placeholder="结束时间" style="width: 100%" /></a-col>
        </a-row>
      </a-form-item>
      <a-form-item label="执行周期" required>
        <a-checkbox-group v-model="form.weeks">
          <a-checkbox :value="1">一</a-checkbox><a-checkbox :value="2">二</a-checkbox><a-checkbox :value="3">三</a-checkbox>
          <a-checkbox :value="4">四</a-checkbox><a-checkbox :value="5">五</a-checkbox><a-checkbox :value="6">六</a-checkbox><a-checkbox :value="7">日</a-checkbox>
        </a-checkbox-group>
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { reactive, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

const props = defineProps<{ visible: boolean, sourceOrderId: string }>()
const emit = defineEmits<{ (e: 'update:visible', val: boolean): void, (e: 'success'): void }>()

const { isMobile } = useDevice()

const loading = ref(false)
const form = reactive({ order_id: '', start_date: '', start_time: '', end_time: '', weeks: [1, 2, 3, 4, 5, 6, 7] })

const localDate = (date = new Date()) => {
  const offset = date.getTimezoneOffset() * 60_000
  return new Date(date.getTime() - offset).toISOString().slice(0, 10)
}

watch(() => props.visible, (val) => {
  if (val) {
    form.order_id = props.sourceOrderId
    form.start_date = localDate()
    form.start_time = ''
    form.end_time = ''
    form.weeks = [1, 2, 3, 4, 5, 6, 7]
  }
})

async function submit() {
  if (!form.start_date || !form.start_time || !form.end_time) {
    return Message.warning('请完善时间信息')
  }
  if (form.weeks.length === 0) {
    return Message.warning('请至少选择一天周期')
  }
  const normalizeTime = (value: unknown) => {
    const text = String(value || '').trim()
    const match = text.match(/^(\d{1,2}):(\d{2})(?::(\d{2}))?$/)
    return match ? `${String(Number(match[1])).padStart(2, '0')}:${match[2]}:${match[3] || '00'}` : text
  }
  loading.value = true
  try {
    const res: any = await http.post('/thunder/order/batch_edit_time', { ...form, start_time: normalizeTime(form.start_time), end_time: normalizeTime(form.end_time) })
    Message.success(res.message || '批量修改成功')
    emit('update:visible', false)
    emit('success')
  } catch { /* 拦截器处理 */ } finally {
    loading.value = false
  }
}
</script>
