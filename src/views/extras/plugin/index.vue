<script setup lang="ts">
import type { DockPluginItem } from '@/apis/extras'
import { Message } from '@arco-design/web-vue'
import { IconApps, IconDownload, IconRefresh } from '@arco-design/web-vue/es/icon'
import { downloadDockPlugin, getDockPlugins } from '@/apis/extras'

defineOptions({ name: 'ExtrasPlugin' })

const loading = ref(false)
const downloadingId = ref<number | null>(null)
const pluginList = ref<DockPluginItem[]>([])
const canDownload = ref(false)
const downloadMessage = ref('')

const loadPlugins = async () => {
  loading.value = true
  canDownload.value = false
  downloadMessage.value = ''
  try {
    const res = await getDockPlugins()
    pluginList.value = res.data?.records || []
    canDownload.value = res.data?.canDownload === true
    downloadMessage.value = res.data?.downloadMessage || ''
  } catch {
    pluginList.value = []
  } finally {
    loading.value = false
  }
}

const onDownload = async (plugin: DockPluginItem) => {
  if (!canDownload.value || !plugin.fileName || !plugin.downloadUrl) {
    Message.warning(downloadMessage.value || '下载链接不可用，请刷新列表')
    return
  }
  downloadingId.value = plugin.id
  try {
    await downloadDockPlugin(plugin.fileName, plugin.originalName)
    Message.success('已开始下载')
  } catch (error) {
    Message.error(error instanceof Error ? error.message : '下载失败')
  } finally {
    downloadingId.value = null
  }
}

const formatFileSize = (size: number) => {
  if (!size || size <= 0) return '0 B'
  if (size < 1024) return `${size} B`
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`
  return `${(size / 1024 / 1024).toFixed(2)} MB`
}

onMounted(loadPlugins)
</script>

<template>
  <GiPageLayout margin>
    <div class="plugin-page">
      <div class="plugin-toolbar">
        <div>
          <div class="page-title">对接插件</div>
        </div>
        <a-button :loading="loading" @click="loadPlugins">
          <template #icon><IconRefresh /></template>
          刷新
        </a-button>
      </div>

      <a-alert v-if="!loading && !canDownload && downloadMessage" type="warning">{{ downloadMessage }}</a-alert>

      <a-skeleton v-if="loading" :animation="true">
        <a-skeleton-line :rows="5" :line-height="48" />
      </a-skeleton>

      <a-empty v-else-if="pluginList.length === 0" class="empty-state" description="暂无可下载插件" />

      <a-collapse v-else :bordered="false" expand-icon-position="right" class="plugin-collapse">
        <a-collapse-item v-for="plugin in pluginList" :key="plugin.id" class="plugin-item">
          <template #header>
            <div class="plugin-header">
              <div class="plugin-header__main">
                <a-avatar :size="36" class="plugin-avatar">
                  <IconApps />
                </a-avatar>
                <div class="plugin-title-wrap">
                  <div class="plugin-title">{{ plugin.name }}</div>
                  <div v-if="plugin.originalName" class="plugin-file">{{ plugin.originalName }}</div>
                </div>
              </div>
              <div class="plugin-header__meta">
                <a-tag color="arcoblue">PLUGIN</a-tag>
                <span class="update-time">{{ plugin.updateTime || plugin.updatedAt || '-' }}</span>
              </div>
            </div>
          </template>

          <div class="plugin-detail">
            <div class="detail-grid">
              <div class="detail-block description-block">
                <div class="detail-label">插件说明</div>
                <div class="detail-content">{{ plugin.description || '暂无说明' }}</div>
              </div>
              <div class="detail-block">
                <div class="detail-label">最新更新时间</div>
                <div class="detail-content">{{ plugin.updateTime || plugin.updatedAt || '-' }}</div>
              </div>
              <div v-if="plugin.fileSize !== undefined" class="detail-block">
                <div class="detail-label">文件大小</div>
                <div class="detail-content">{{ formatFileSize(plugin.fileSize) }}</div>
              </div>
            </div>

            <div class="plugin-actions">
              <a-button type="primary" :disabled="loading || !canDownload || !plugin.fileName || !plugin.downloadUrl" :loading="downloadingId === plugin.id" @click="onDownload(plugin)">
                <template #icon><IconDownload /></template>
                下载插件
              </a-button>
            </div>
          </div>
        </a-collapse-item>
      </a-collapse>
    </div>
  </GiPageLayout>
</template>

<style scoped>
.plugin-page {
  box-sizing: border-box;
  width: 100%;
  min-height: 100%;
  padding: 20px 16px;
  background: var(--color-fill-1);
}

.plugin-toolbar {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}

.page-title {
  font-size: 16px;
  font-weight: 600;
  line-height: 1.5;
  color: var(--color-text-1);
}

.plugin-collapse {
  background: transparent;
}

.plugin-item {
  margin-bottom: 12px;
  overflow: hidden;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}

.plugin-item:hover {
  border-color: var(--color-border-3);
}

.plugin-collapse :deep(.arco-collapse-item-header) {
  padding: 16px 20px;
  background: transparent;
  border-bottom: none;
}

.plugin-collapse :deep(.arco-collapse-item-active .arco-collapse-item-header) {
  border-bottom: 1px solid var(--color-border-1);
}

.plugin-collapse :deep(.arco-collapse-item-content) {
  padding: 0;
  background: transparent;
}

.plugin-header {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  min-width: 0;
}

.plugin-header__main {
  display: flex;
  gap: 12px;
  align-items: center;
  min-width: 0;
}

.plugin-avatar {
  flex: 0 0 auto;
  color: #fff;
  background: rgb(var(--arcoblue-6));
}

.plugin-title-wrap {
  min-width: 0;
}

.plugin-title {
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 16px;
  font-weight: 600;
  color: var(--color-text-1);
  white-space: nowrap;
}

.plugin-file {
  margin-top: 3px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  color: var(--color-text-3);
  white-space: nowrap;
}

.plugin-header__meta {
  display: flex;
  flex: 0 0 auto;
  gap: 10px;
  align-items: center;
  margin-right: 20px;
}

.update-time {
  font-size: 13px;
  color: var(--color-text-3);
}

.plugin-detail {
  padding: 20px;
}

.detail-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 220px 120px;
  gap: 14px;
  align-items: stretch;
}

.detail-block {
  min-width: 0;
  padding: 12px;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-1);
  border-radius: 6px;
}

.detail-label {
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--color-text-3);
}

.detail-content {
  font-size: 14px;
  line-height: 1.7;
  color: var(--color-text-1);
  overflow-wrap: anywhere;
}

.plugin-actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}

.empty-state {
  padding: 72px 0;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}

@media screen and (width <= 768px) {
  .plugin-page {
    padding: 14px 10px;
  }

  .plugin-toolbar,
  .plugin-header {
    align-items: flex-start;
  }

  .plugin-toolbar {
    flex-direction: column;
  }

  .plugin-header {
    flex-direction: column;
  }

  .plugin-header__meta {
    flex-wrap: wrap;
    margin-right: 0;
    margin-left: 48px;
  }

  .detail-grid {
    grid-template-columns: 1fr;
  }

  .plugin-actions {
    justify-content: stretch;
  }

  .plugin-actions :deep(.arco-button) {
    width: 100%;
  }
}
</style>
