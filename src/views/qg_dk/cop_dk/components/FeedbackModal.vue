<template>
  <a-modal
    :visible="visible"
    title="在线反馈"
    :width="isMobile ? '100%' : '720px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :footer="false"
    :mask-closable="false"
    @update:visible="emit('update:visible', $event)"
  >
    <a-form :model="feedbackForm" layout="vertical">
      <a-row :gutter="16">
        <a-col :xs="24" :md="12">
          <a-form-item v-if="record?.id" label="订单平台">
            <a-input :model-value="record?.platform" disabled />
          </a-form-item>
        </a-col>
        <a-col :xs="24" :md="12">
          <a-form-item v-if="record?.id" label="订单账号">
            <a-input :model-value="record?.phone" disabled />
          </a-form-item>
        </a-col>
      </a-row>
      <a-form-item label="反馈问题" required>
        <a-textarea v-model="feedbackForm.question" :rows="4" placeholder="请详细描述您遇到的问题或建议..." />
      </a-form-item>
      <a-form-item>
        <a-space justify="end" style="width: 100%">
          <a-button v-throttle-click @click="emit('update:visible', false)">关闭</a-button>
          <a-button v-throttle-click type="primary" :loading="loading" @click="handleSubmit">提交反馈</a-button>
        </a-space>
      </a-form-item>
    </a-form>
    <a-divider style="margin: 12px 0;">历史反馈记录</a-divider>
    <a-table :data="commentList" :loading="loading" :pagination="false" size="small" :scroll="{ x: isMobile ? 500 : '100%' }">
      <template #columns>
        <a-table-column title="平台" data-index="platform" :width="90" />
        <a-table-column title="反馈内容" data-index="question" />
        <a-table-column title="状态" :width="100">
          <template #cell="{ record: row }">
            <a-tag :color="getStatusTagType(row.status)" size="small">{{ getStatusText(row.status) }}</a-tag>
          </template>
        </a-table-column>
        <a-table-column title="回复" :width="90" align="center">
          <template #cell="{ record: row }">
            <a-button type="text" size="mini" :disabled="row.status !== 3" @click="showAnswer(row)">查看回复</a-button>
          </template>
        </a-table-column>
        <a-table-column title="提交时间" data-index="createTime" :width="160" />
      </template>
    </a-table>
  </a-modal>
</template>

<script setup lang="ts">
import { Message, Modal } from '@arco-design/web-vue'
import { h, reactive, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

interface OrderItem {
  id: number | string
  phone: string
  platform: string
}

const props = defineProps<{
  visible: boolean
  record: OrderItem | null
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
}>()

const { isMobile } = useDevice()

const loading = ref(false)
const commentList = ref<any[]>([])
const feedbackForm = reactive({ question: '' })

watch(() => props.visible, (val) => {
  if (val && props.record) {
    feedbackForm.question = ''
    loadCommentList()
  }
})

async function loadCommentList() {
  commentList.value = []
  loading.value = true
  try {
    const params = props.record?.id ? { id: props.record.id } : {}
    const res: any = await http.get('/cop_order/getCommentList', params)
    commentList.value = res.data || []
  } catch { /* empty */ } finally {
    loading.value = false
  }
}

async function handleSubmit() {
  if (!feedbackForm.question) {
    return Message.error('请输入反馈内容')
  }
  loading.value = true
  try {
    const res: any = await http.post('/cop_order/addComment', {
      form: {
        question: feedbackForm.question,
        id: Number(props.record?.id || 0),
        phone: props.record?.phone || '',
        platform: props.record?.platform || ''
      }
    })
    Message.success(res.message)
    feedbackForm.question = ''
    loadCommentList()
  } finally {
    loading.value = false
  }
}

function showAnswer(record: any) {
  Modal.info({
    title: '在线反馈',
    content: () => h('div', { style: 'padding: 16px; background: var(--color-fill-2); border-radius: 4px;' }, [
      h('p', { style: 'font-weight: bold; color: rgb(var(--primary-6)); margin-bottom: 8px;' }, `【${record.platform || '全局'}】Q: ${record.question}`),
      h('div', { style: 'color: var(--color-text-2);' }, `A: ${record.answer || ''}`)
    ])
  })
}

function getStatusTagType(status: number) {
  return { 1: 'orange', 2: 'blue', 3: 'green', 4: 'purple' }[status] || 'gray'
}

function getStatusText(status: number) {
  return { 1: '待处理', 2: '处理中', 3: '已回复', 4: '等待客服介入' }[status] || '未知'
}
</script>
