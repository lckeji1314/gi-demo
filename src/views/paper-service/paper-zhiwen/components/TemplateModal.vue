<template>
  <a-modal
    :visible="visible"
    title="论文排版模板中心"
    width="750px"
    @ok="useSelectedTemplate"
    @cancel="emit('update:visible', false)"
    @update:visible="emit('update:visible', $event)"
  >
    <div class="flex justify-between items-center mb-5 bg-[var(--color-fill-2)] p-2 rounded-lg">
      <a-radio-group v-model="templateType" type="button" @change="fetchTemplateList">
        <a-radio :value="1">官方推荐模板</a-radio>
        <a-radio :value="0">我的私有模板</a-radio>
      </a-radio-group>
      <a-space>
        <a-input-search v-model="templateSearch" placeholder="搜索模板..." search-button class="w-48" @search="fetchTemplateList" />
        <a-button type="primary" status="success" @click="visibleAddTemplate = true">
          <template #icon><IconUpload /></template> 上传模板
        </a-button>
      </a-space>
    </div>
    <a-table
      v-model:selected-keys="selectedTemplateKeys"
      :data="templateList"
      :loading="templateLoading"
      :pagination="templatePagination"
      row-key="id"
      :row-selection="{ type: 'radio' }"
      size="large"
      :bordered="false"
      stripe
      @page-change="onTemplatePageChange"
    >
      <template #columns>
        <a-table-column title="可用模板名称" data-index="name">
          <template #cell="{ record }">
            <IconFile class="text-blue-500 mr-2 text-lg" />
            <span class="font-medium">{{ record.name }}</span>
          </template>
        </a-table-column>
      </template>
    </a-table>
  </a-modal>

  <!-- 上传自定义模板子弹窗 -->
  <a-modal
    v-model:visible="visibleAddTemplate"
    title="上传自定义格式"
    width="480px"
    :ok-loading="addTemplateLoading"
    @ok="submitAddTemplate"
    @cancel="visibleAddTemplate = false"
  >
    <a-alert type="info" class="mb-5">上传 Word 封面并保存为私有模板，选择该模板下单时会一并提交封面。</a-alert>
    <a-form :model="addTemplateForm" layout="vertical">
      <a-form-item label="自定义模板名称" required>
        <a-input v-model="addTemplateForm.name" placeholder="文件上传后自动识别" size="large" />
      </a-form-item>
      <a-form-item label="模板文件" required>
        <a-upload accept=".docx" :limit="1" :custom-request="customTemplateUpload" :show-file-list="false">
          <template #upload-button>
            <a-card class="upload-card" :hoverable="true">
              <a-space direction="vertical" :size="8" class="w-full text-center">
                <IconFile class="text-4xl text-[var(--color-text-3)]" />
                <div>
                  <div class="font-bold">点击选择 Word 参考模板</div>
                  <div class="text-xs text-[var(--color-text-4)] mt-1">扩展名限 .docx</div>
                </div>
              </a-space>
            </a-card>
          </template>
        </a-upload>
        <template #extra>
          <div v-if="addTemplateForm.coverUrl" class="text-[rgb(var(--success-6))] mt-3 flex items-center bg-[var(--color-success-light-1)] p-2 rounded">
            <IconCheckCircleFill class="mr-2" /> 封面上传完成
          </div>
        </template>
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { IconCheckCircleFill, IconFile, IconUpload } from '@arco-design/web-vue/es/icon'
import { reactive, ref, watch } from 'vue'
import http from '@/utils/http'

const props = defineProps<{
  visible: boolean
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'select', template: { name: string, formatSettings: string }): void
}>()

// 打开时自动加载
watch(() => props.visible, (val) => {
  if (val) fetchTemplateList()
})

const templateType = ref(1)
const templateSearch = ref('')
const templateList = ref<any[]>([])
const templateLoading = ref(false)
const templatePagination = reactive({ current: 1, pageSize: 10, total: 0 })
const selectedTemplateKeys = ref<string[]>([])

async function fetchTemplateList() {
  templateLoading.value = true
  try {
    const res: any = await http.get('/paper/templates', {
      pageNum: templatePagination.current,
      pageSize: templatePagination.pageSize,
      name: templateSearch.value,
      isPublic: templateType.value
    })
    templateList.value = res.data.rows
    templatePagination.total = res.data.total
  } finally {
    templateLoading.value = false
  }
}

function onTemplatePageChange(p: number) {
  templatePagination.current = p
  fetchTemplateList()
}

function useSelectedTemplate() {
  const target = templateList.value.find((i) => i.id === selectedTemplateKeys.value[0])
  if (target) {
    emit('select', { name: target.name, formatSettings: target.formatSettings })
  }
  emit('update:visible', false)
}

// 上传子弹窗
const visibleAddTemplate = ref(false)
const addTemplateForm = reactive({ name: '', coverUrl: '', coverFileName: '' })
const addTemplateLoading = ref(false)

const customTemplateUpload = (async (option: any) => {
  const { fileItem, onSuccess, onError } = option
  const fd = new FormData()
  fd.append('file', fileItem.file)
  try {
    const res: any = await http.post('/paper/templates/upload', fd, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 5 * 60 * 1000
    })
    addTemplateForm.coverUrl = res.data?.url || res.url
    addTemplateForm.coverFileName = fileItem.file.name
    addTemplateForm.name = fileItem.file.name.replace(/\.docx$/, '')
    onSuccess(res)
  } catch (e: unknown) {
    onError(e as Error)
  }
}) as any

async function submitAddTemplate() {
  if (!addTemplateForm.coverUrl) {
    return Message.error('请上传文件')
  }
  addTemplateLoading.value = true
  try {
    await http.post('/paper/templates', {
      name: addTemplateForm.name,
      coverUrl: addTemplateForm.coverUrl,
      formatSettings: JSON.stringify({
        cover: {
          templateName: addTemplateForm.name,
          coverUrl: addTemplateForm.coverUrl,
          coverFileName: addTemplateForm.coverFileName
        }
      }),
      isPublic: '0'
    })
    visibleAddTemplate.value = false
    templateType.value = 0
    fetchTemplateList()
  } finally {
    addTemplateLoading.value = false
  }
}
</script>
