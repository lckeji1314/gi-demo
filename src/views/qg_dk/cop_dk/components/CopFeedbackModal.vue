<template>
  <a-modal
    :open="modelValue"
    title="在线反馈"
    :width="isMobile ? '100%' : '720px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :mask-closable="false"
    :footer="false"
    @update:open="$emit('update:modelValue', $event)"
  >
    <a-form :model="form" layout="vertical">
      <a-row :gutter="16">
        <a-col :xs="24" :md="12">
          <a-form-item v-if="form.id" label="订单平台">
            <a-input :model-value="form.platform" disabled />
          </a-form-item>
        </a-col>
        <a-col :xs="24" :md="12">
          <a-form-item v-if="form.id" label="订单账号">
            <a-input :model-value="form.phone" disabled />
          </a-form-item>
        </a-col>
      </a-row>

      <a-form-item label="反馈问题" required>
        <a-textarea
          v-model="form.question"
          :rows="4"
          placeholder="请详细描述您遇到的问题或建议..."
        />
      </a-form-item>

      <a-form-item>
        <a-space justify="end" style="width: 100%">
          <a-button @click="handleClose">关闭</a-button>
          <a-button type="primary" :loading="submitLoading" @click="handleSubmit">提交反馈</a-button>
        </a-space>
      </a-form-item>
    </a-form>

    <a-divider style="margin: 12px 0;" />

    <a-table
      :data="commentList"
      :loading="loading"
      :pagination="false"
      size="small"
      :scroll="{ x: isMobile ? 500 : '100%' }"
    >
      <template #columns>
        <a-table-column title="平台" data-index="platform" :width="90" />
        <a-table-column title="反馈内容" data-index="question" />
        <a-table-column title="状态" :width="100">
          <template #cell="{ record }">
            <a-tag :color="getStatusTagType(record.status)" size="small">
              {{ getStatusText2(record.status) }}
            </a-tag>
          </template>
        </a-table-column>
        <a-table-column title="回复" :width="90" align="center">
          <template #cell="{ record }">
            <a-button
              type="text"
              size="mini"
              :disabled="record.status !== 3"
              @click="showAnswer(record)"
            >
              查看回复
            </a-button>
          </template>
        </a-table-column>
        <a-table-column title="提交时间" data-index="createTime" :width="160" />
      </template>
    </a-table>
  </a-modal>
</template>

<script setup lang="ts">
import { Message, Modal } from '@arco-design/web-vue'
import { h, reactive, ref } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'
import { getFeedbackStatusTagType, getFeedbackStatusText } from '../utils/copOrder'

defineOptions({ name: 'CopFeedbackModal' })

const props = withDefaults(defineProps<Props>(), {
  recordId: undefined,
  platform: ''
})

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'submit': [question: string]
  'refresh': []
}>()

interface Props {
  modelValue: boolean
  recordId?: number
  platform: string
  phone: string
  commentList: any[]
  loading: boolean
}

const { isMobile } = useDevice()

const form = reactive({
  id: props.recordId || 0,
  phone: props.phone,
  platform: props.platform,
  question: ''
})

const submitLoading = ref(false)

function getStatusTagType(status: number): string {
  return getFeedbackStatusTagType(status)
}

function getStatusText2(status: number): string {
  return getFeedbackStatusText(status)
}

function showAnswer(record: any) {
  Modal.info({
    title: '在线反馈',
    content: () =>
      h('div', { style: 'padding: 16px; background: var(--color-fill-2); border-radius: 4px;' }, [
        h('p', {
          style: 'font-weight: bold; color: rgb(var(--primary-6)); margin-bottom: 8px;'
        }, `【${record.platform || '全局'}】Q: ${record.question}`),
        h('div', { style: 'color: var(--color-text-2);' }, `A: ${record.answer || ''}`)
      ])
  })
}

async function handleSubmit() {
  if (!form.question) {
    Message.error('请输入反馈内容')
    return
  }
  submitLoading.value = true
  try {
    const res: any = await http.post('/cop_order/addComment', { form })
    Message.success(res.message || '操作成功')
    form.question = ''
    emit('refresh')
  } catch { /* empty */ } finally {
    submitLoading.value = false
  }
}

function handleClose() {
  emit('update:modelValue', false)
}
</script>
