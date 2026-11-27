<template>
  <GiPageLayout margin>
    <section class="plugin-upload">
      <a-form :model="uploadForm" layout="vertical">
        <a-grid :cols="{ xs: 1, sm: 2, md: 4 }" :col-gap="16" :row-gap="12">
          <a-grid-item>
            <a-form-item label="插件名字" field="name" required>
              <a-input v-model.trim="uploadForm.name" placeholder="请输入插件名字" allow-clear />
            </a-form-item>
          </a-grid-item>
          <a-grid-item>
            <a-form-item label="插件更新时间" field="updateTime" required>
              <a-date-picker
                v-model="uploadForm.updateTime"
                show-time
                format="YYYY-MM-DD HH:mm:ss"
                value-format="YYYY-MM-DD HH:mm:ss"
                placeholder="请选择更新时间"
                class="full-width"
              />
            </a-form-item>
          </a-grid-item>
          <a-grid-item :span="{ xs: 1, sm: 2, md: 2 }">
            <a-form-item label="插件说明">
              <a-textarea v-model.trim="uploadForm.description" placeholder="请输入插件说明" :auto-size="{ minRows: 1, maxRows: 3 }" allow-clear />
            </a-form-item>
          </a-grid-item>
        </a-grid>

        <div class="plugin-upload__actions">
          <a-upload
            accept=".zip,.rar,.7z"
            :show-file-list="false"
            :custom-request="handleUpload"
            :disabled="uploading"
          >
            <template #upload-button>
              <a-button type="primary" :loading="uploading">
                <template #icon><IconUpload /></template>
                上传压缩包
              </a-button>
            </template>
          </a-upload>
          <a-button @click="resetUploadForm">
            <template #icon><IconRefresh /></template>
            重置
          </a-button>
        </div>
      </a-form>
    </section>

    <a-row justify="space-between" align="center" class="plugin-toolbar">
      <a-space wrap>
        <a-input-search v-model.trim="queryParams.name" placeholder="搜索插件名字" allow-clear style="width: 260px" @search="search" @clear="search" />
        <a-button @click="search">
          <template #icon><IconSearch /></template>
          搜索
        </a-button>
      </a-space>
      <a-space wrap>
        <a-button status="danger" :disabled="selectedKeys.length === 0" @click="onBatchDelete">
          <template #icon><IconDelete /></template>
          删除
        </a-button>
        <a-button @click="refresh">
          <template #icon><IconRefresh /></template>
          刷新
        </a-button>
      </a-space>
    </a-row>

    <a-table
      v-model:selected-keys="selectedKeys"
      row-key="id"
      class="gi_table"
      :loading="loading"
      :data="tableData"
      :pagination="pagination"
      :bordered="{ cell: true }"
      :scroll="tableScroll"
      :virtual-list-props="virtualProps"
      :row-selection="{ type: 'checkbox', showCheckedAll: true }"
    >
      <template #columns>
        <a-table-column title="插件" :width="220">
          <template #cell="{ record }">
            <div class="plugin-name">
              <a-avatar :size="32" :style="{ backgroundColor: 'rgb(var(--arcoblue-6))' }">
                <IconApps />
              </a-avatar>
              <div class="plugin-name__text">
                <div class="plugin-name__title">{{ record.name }}</div>
                <div class="plugin-name__meta">{{ record.originalName }}</div>
              </div>
            </div>
          </template>
        </a-table-column>
        <a-table-column title="随机文件名" data-index="fileName" :width="280">
          <template #cell="{ record }">
            <a-typography-text class="file-name" :copyable="{ text: record.fileName }">
              {{ record.fileName }}
            </a-typography-text>
          </template>
        </a-table-column>
        <a-table-column title="说明" data-index="description" :width="300">
          <template #cell="{ record }">
            <span class="description">{{ record.description || '-' }}</span>
          </template>
        </a-table-column>
        <a-table-column title="更新时间" data-index="updateTime" :width="170" />
        <a-table-column title="大小" :width="110" align="right">
          <template #cell="{ record }">{{ formatFileSize(record.fileSize) }}</template>
        </a-table-column>
        <a-table-column title="上传时间" data-index="createdAt" :width="170" />
        <a-table-column title="操作" :width="90" align="center" :fixed="fixed">
          <template #cell="{ record }">
            <a-dropdown trigger="click">
              <a-button type="primary" size="mini">
                操作 <IconDown />
              </a-button>
              <template #content>
                <a-doption @click="onEdit(record)">
                  <IconEdit /> 编辑
                </a-doption>
                <a-doption :disabled="!record.fileName || !record.downloadUrl" @click="openFile(record)">
                  <IconDownload /> 下载
                </a-doption>
                <a-doption @click="onDelete(record)">
                  <span class="danger-option"><IconDelete /> 删除</span>
                </a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
    </a-table>

    <a-modal
      v-model:visible="editVisible"
      title="编辑插件"
      width="560px"
      ok-text="保存修改"
      :modal-style="{ maxWidth: 'calc(100vw - 32px)' }"
      :mask-closable="false"
      :closable="!editSaving"
      :esc-to-close="!editSaving"
      :cancel-button-props="{ disabled: editSaving }"
      :on-before-cancel="() => !editSaving"
      :ok-loading="editSaving"
      @before-ok="submitEdit"
      @close="resetEditFile"
    >
      <a-form :model="editForm" layout="vertical" :disabled="editSaving">
        <a-form-item label="插件名字" field="name" required>
          <a-input v-model.trim="editForm.name" placeholder="请输入插件名字" :max-length="100" show-word-limit allow-clear />
        </a-form-item>
        <a-form-item label="插件更新时间" field="updateTime" required>
          <a-date-picker
            v-model="editForm.updateTime"
            show-time
            format="YYYY-MM-DD HH:mm:ss"
            value-format="YYYY-MM-DD HH:mm:ss"
            placeholder="请选择更新时间"
            class="full-width"
          />
        </a-form-item>
        <a-form-item label="插件说明" field="description">
          <a-textarea v-model.trim="editForm.description" placeholder="请输入插件说明" :max-length="2000" show-word-limit :auto-size="{ minRows: 3, maxRows: 6 }" allow-clear />
        </a-form-item>
        <a-form-item label="插件文件">
          <div class="plugin-edit-file">
            <div class="plugin-edit-file__current">
              当前文件：{{ editCurrentFile.name }}（{{ formatFileSize(editCurrentFile.size) }}）
            </div>
            <a-upload
              accept=".zip,.rar,.7z"
              :auto-upload="false"
              :show-file-list="false"
              :disabled="editSaving"
              :on-before-upload="selectEditFile"
            >
              <template #upload-button>
                <a-button :disabled="editSaving">
                  <template #icon><IconUpload /></template>
                  {{ editFile ? '重新选择文件' : '上传替换文件' }}
                </a-button>
              </template>
            </a-upload>
            <div v-if="editFile" class="plugin-edit-file__selected" role="status">
              <span>待替换：{{ editFile.name }}（{{ formatFileSize(editFile.size) }}）</span>
              <a-button type="text" size="small" :disabled="editSaving" @click="editFile = undefined">取消替换</a-button>
            </div>
            <div class="plugin-edit-file__hint">支持 ZIP、RAR、7Z，最大 100 MB。保存后替换原文件，不上传则保留当前文件。</div>
          </div>
        </a-form-item>
      </a-form>
    </a-modal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { RequestOption, UploadRequest } from '@arco-design/web-vue'
import type { PluginItem } from '@/apis/system/plugin'
import { Message, Modal } from '@arco-design/web-vue'
import {
  IconApps,
  IconDelete,
  IconDown,
  IconDownload,
  IconEdit,
  IconRefresh,
  IconSearch,
  IconUpload
} from '@arco-design/web-vue/es/icon'
import { deletePlugin, downloadAdminPlugin, getPluginList, updatePlugin, uploadPlugin } from '@/apis/system/plugin'
import { useTable, useTableVirtual } from '@/hooks'

defineOptions({ name: 'SystemPlugin' })

const { tableScroll, virtualProps } = useTableVirtual(1400)

const queryParams = reactive({
  name: ''
})

const {
  loading,
  tableData,
  pagination,
  selectedKeys,
  search,
  refresh,
  handleDelete,
  fixed
} = useTable<PluginItem>(
  (p) => getPluginList({ ...queryParams, ...p }),
  { immediate: true }
)

const uploadForm = reactive({
  name: '',
  updateTime: '',
  description: ''
})
const uploading = ref(false)

const editVisible = ref(false)
const editSaving = ref(false)
const editFile = ref<File>()
const editCurrentFile = reactive({ name: '', size: 0 })
const editForm = reactive({
  id: 0,
  name: '',
  updateTime: '',
  description: ''
})

const resetUploadForm = () => {
  uploadForm.name = ''
  uploadForm.updateTime = ''
  uploadForm.description = ''
}

const validateUploadForm = () => {
  if (!uploadForm.name) {
    Message.warning('请填写插件名字')
    return false
  }
  if (!uploadForm.updateTime) {
    Message.warning('请选择插件更新时间')
    return false
  }
  return true
}

const handleUpload = (option: RequestOption): UploadRequest => {
  const { fileItem, onSuccess, onError } = option
  if (!validateUploadForm()) {
    onError?.(new Error('表单未填写完整'))
    return {}
  }

  const file = fileItem?.file
  if (!file) {
    onError?.(new Error('未选择文件'))
    return {}
  }

  const formData = new FormData()
  formData.append('file', file)
  formData.append('name', uploadForm.name)
  formData.append('updateTime', uploadForm.updateTime)
  formData.append('description', uploadForm.description)

  uploading.value = true
  let aborted = false
  void (async () => {
    try {
      const res = await uploadPlugin(formData)
      if (aborted) return
      Message.success('上传成功')
      resetUploadForm()
      refresh()
      onSuccess?.(res)
    } catch (error: any) {
      if (!aborted) onError?.(error)
    } finally {
      if (!aborted) uploading.value = false
    }
  })()

  return {
    abort() {
      aborted = true
      uploading.value = false
    }
  }
}

const resetEditFile = () => {
  editFile.value = undefined
  editCurrentFile.name = ''
  editCurrentFile.size = 0
}

const selectEditFile = (file: File) => {
  if (!/\.(?:zip|rar|7z)$/i.test(file.name)) {
    Message.warning('仅支持 .zip、.rar、.7z 压缩包')
    return false
  }
  if (file.size === 0) {
    Message.warning('上传文件内容为空')
    return false
  }
  if (file.size > 100 * 1024 * 1024) {
    Message.warning('文件大小不能超过 100 MB')
    return false
  }
  editFile.value = file
  return false
}

const onEdit = (record: PluginItem) => {
  resetEditFile()
  editForm.id = record.id
  editForm.name = record.name
  editForm.updateTime = record.updateTime
  editForm.description = record.description || ''
  editCurrentFile.name = record.originalName || record.fileName
  editCurrentFile.size = record.fileSize
  editVisible.value = true
}

const submitEdit = async (done: (closed: boolean) => void) => {
  if (!editForm.name) {
    Message.warning('请填写插件名字')
    done(false)
    return
  }
  if (!editForm.updateTime) {
    Message.warning('请选择插件更新时间')
    done(false)
    return
  }

  editSaving.value = true
  try {
    await updatePlugin({ ...editForm, file: editFile.value })
    Message.success('更新成功')
    refresh()
    done(true)
  } catch {
    done(false)
  } finally {
    editSaving.value = false
  }
}

const confirmDelete = (ids: number[], content: string) => {
  Modal.confirm({
    title: '确认删除',
    content,
    okText: '确定',
    cancelText: '取消',
    maskClosable: false,
    onBeforeOk: async () => {
      const ok = await handleDelete(() => deletePlugin(ids), { showModal: false })
      if (ok) selectedKeys.value = []
      return ok
    }
  })
}

const onDelete = (record: PluginItem) => {
  confirmDelete([record.id], `确定删除插件「${record.name}」吗？文件也会同步删除。`)
}

const onBatchDelete = () => {
  const ids = selectedKeys.value.map((id) => Number(id)).filter((id) => !Number.isNaN(id))
  if (ids.length === 0) {
    Message.warning('请选择要删除的插件')
    return
  }
  confirmDelete(ids, `确定删除选中的 ${ids.length} 个插件吗？文件也会同步删除。`)
}

const openFile = async (record: PluginItem) => {
  if (!record.fileName || !record.downloadUrl) {
    Message.warning('下载链接不可用，请刷新列表')
    return
  }
  try {
    await downloadAdminPlugin(record.fileName, record.originalName)
    Message.success('已开始下载')
  } catch (error) {
    Message.error(error instanceof Error ? error.message : '下载失败')
  }
}

const formatFileSize = (size: number) => {
  if (!size || size <= 0) return '0 B'
  if (size < 1024) return `${size} B`
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`
  return `${(size / 1024 / 1024).toFixed(2)} MB`
}
</script>

<style lang="scss" scoped>
.plugin-upload {
  padding: 16px;
  margin-bottom: 16px;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
}

.plugin-upload__actions,
.plugin-toolbar {
  display: flex;
  gap: 12px;
  align-items: center;
}

.plugin-upload__actions {
  margin-top: 4px;
}

.plugin-toolbar {
  margin-bottom: 12px;
}

.full-width {
  width: 100%;
}

.plugin-edit-file {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
  min-width: 0;
}

.plugin-edit-file__current,
.plugin-edit-file__selected {
  color: var(--color-text-2);
  overflow-wrap: anywhere;
}

.plugin-edit-file__selected {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 8px;
  align-items: center;
}

.plugin-edit-file__hint {
  font-size: 12px;
  line-height: 1.6;
  color: var(--color-text-3);
}

.plugin-name {
  display: flex;
  gap: 10px;
  align-items: center;
  min-width: 0;
}

.plugin-name__text {
  min-width: 0;
}

.plugin-name__title {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 600;
  color: var(--color-text-1);
  white-space: nowrap;
}

.plugin-name__meta {
  margin-top: 2px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  color: var(--color-text-3);
  white-space: nowrap;
}

.file-name {
  display: inline-block;
  max-width: 250px;
}

.description {
  display: -webkit-box;
  overflow: hidden;
  -webkit-line-clamp: 2;
  color: var(--color-text-2);
  -webkit-box-orient: vertical;
}

.danger-option {
  color: rgb(var(--red-6));
}

@media screen and (width <= 768px) {
  .plugin-upload {
    padding: 12px;
  }

  .plugin-toolbar {
    align-items: flex-start;
  }
}
</style>
