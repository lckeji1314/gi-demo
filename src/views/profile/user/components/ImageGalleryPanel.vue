<template>
  <div class="panel-content">
    <div class="section-title">我的图库</div>

    <div class="gallery-dashboard">
      <div class="dashboard-item">
        <div class="dash-label">已用空间</div>
        <div class="dash-val">{{ imageStats.used.toFixed(2) }} <span class="unit">MB</span></div>
      </div>
      <div class="dashboard-item">
        <div class="dash-label">图片数量</div>
        <div class="dash-val">{{ imageStats.count }} <span class="unit">/ {{ imageStats.limit }} 张</span></div>
      </div>
      <div class="dashboard-progress">
        <div class="dash-label">容量使用率</div>
        <a-progress :percent="imageStats.limit > 0 ? Math.min(imageStats.count / imageStats.limit, 1) : 0" size="large" :color="imageStats.count >= imageStats.limit ? 'rgb(var(--danger-6))' : 'rgb(var(--primary-6))'" />
      </div>
    </div>

    <div class="gallery-grid">
      <div v-for="item in galleryList" :key="item.filename" class="gallery-item" @click="previewImage(item)">
        <img :src="thumbUrl(item.filePath, 256)" :alt="item.filename" loading="lazy" />
        <div class="gallery-mask">
          <a-button type="primary" status="danger" shape="circle" :loading="deletingId === item.filename" @click.stop="handleDeleteImage(item)">
            <IconDelete />
          </a-button>
        </div>
      </div>

      <div v-if="imageStats.count < imageStats.limit" class="gallery-upload" @click="triggerUpload">
        <a-spin v-if="uploading" />
        <template v-else>
          <IconPlus size="28" style=" margin-bottom: 8px;color: var(--color-text-3);" />
          <span>上传图片</span>
        </template>
      </div>
    </div>

    <a-empty v-if="galleryList.length === 0 && !galleryLoading" description="暂无图片，点击上方按钮上传" style="margin-top: 60px;" />

    <a-image-preview v-model:visible="previewVisible" :src="previewSrc" />
    <input ref="fileInputRef" type="file" accept="image/*" multiple style="display: none" @change="handleFileChange" />
  </div>
</template>

<script setup lang="ts">
import type { GalleryItem } from '@/apis/file'
import { Message, Modal } from '@arco-design/web-vue'
import { IconDelete, IconPlus } from '@arco-design/web-vue/es/icon'
import { onMounted, ref } from 'vue'
import { deleteGalleryImage, getGalleryList, uploadGalleryImage } from '@/apis/file'
import { thumbUrl } from '@/utils/thumb'

const imageStats = ref({ used: 0, count: 0, limit: 512 })
const galleryList = ref<GalleryItem[]>([])
const galleryLoading = ref(false)
const uploading = ref(false)
const deletingId = ref<string | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)
const previewVisible = ref(false)
const previewSrc = ref('')

const triggerUpload = () => fileInputRef.value?.click()

const previewImage = (item: GalleryItem) => {
  previewSrc.value = item.filePath
  previewVisible.value = true
}

const fetchGalleryList = async () => {
  galleryLoading.value = true
  try {
    const res = await getGalleryList()
    if (res.success) {
      const data = res.data as any
      galleryList.value = data.list || []
      imageStats.value.count = data.count || 0
      imageStats.value.used = data.used || 0
      imageStats.value.limit = data.limit || 512
    }
  } finally {
    galleryLoading.value = false
  }
}

const handleFileChange = async (e: Event) => {
  const target = e.target as HTMLInputElement
  const files = Array.from(target.files || [])
  if (files.length === 0) return
  const maxSize = 5 * 1024 * 1024
  const validFiles = files.filter((f) => f.size <= maxSize)
  if (validFiles.length < files.length) {
    Message.warning(`${files.length - validFiles.length} 个文件超出 5MB 限制`)
  }
  if (validFiles.length === 0) {
    target.value = ''
    return
  }
  const remaining = imageStats.value.limit - imageStats.value.count
  if (validFiles.length > remaining) {
    Message.warning(`最多还能上传 ${remaining} 张`)
    validFiles.splice(remaining)
  }
  if (validFiles.length === 0) {
    target.value = ''
    return
  }

  uploading.value = true
  let successCount = 0
  let failCount = 0
  for (const file of validFiles) {
    try {
      await uploadGalleryImage(file)
      successCount++
    } catch {
      failCount++
    }
  }
  if (successCount > 0) {
    Message.success(`上传成功 ${successCount} 张`)
  }
  if (failCount > 0) {
    Message.warning(`失败 ${failCount} 个`)
  }
  await fetchGalleryList()
  uploading.value = false
  target.value = ''
}

const handleDeleteImage = async (item: GalleryItem) => {
  Modal.confirm({
    title: '确认删除',
    content: `确定要删除图片「${item.filename}」吗？`,
    okText: '确定',
    cancelText: '取消',
    async onOk() {
      deletingId.value = item.filename
      try {
        await deleteGalleryImage(item.filename)
        Message.success('删除成功')
        await fetchGalleryList()
      } finally {
        deletingId.value = null
      }
    }
  })
}

onMounted(() => {
  fetchGalleryList()
})

defineExpose({ fetchGalleryList })
</script>

<style lang="scss" scoped>
.section-title { display: flex; align-items: center; margin-bottom: 24px;
  font-size: 18px; font-weight: 600; color: var(--color-text-1);
  &::before { display: inline-block; width: 4px; height: 18px; margin-right: 12px; content: ''; background: rgb(var(--primary-6)); border-radius: 2px; }
}

.gallery-dashboard { display: flex; flex-wrap: wrap; gap: 40px; align-items: center; margin-bottom: 32px; }
.dashboard-item .dash-label { margin-bottom: 8px; font-size: 13px; color: var(--color-text-3); }
.dashboard-item .dash-val { font-size: 24px; font-weight: bold; color: var(--color-text-1); }
.dashboard-item .unit { font-size: 14px; font-weight: normal; color: var(--color-text-3); }
.dashboard-progress { flex: 1; min-width: 200px; max-width: 400px; }
.dashboard-progress .dash-label { margin-bottom: 8px; font-size: 13px; color: var(--color-text-3); }

.gallery-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); gap: 16px; }
.gallery-item { position: relative; aspect-ratio: 1; overflow: hidden; cursor: pointer; background: var(--color-fill-2); border-radius: 8px; }
.gallery-item img { width: 100%; height: 100%; object-fit: cover; transition: transform 0.3s; }
.gallery-mask { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; background: rgb(0 0 0 / 40%); opacity: 0; transition: opacity 0.2s; }
.gallery-item:hover img { transform: scale(1.05); }
.gallery-item:hover .gallery-mask { opacity: 1; }

.gallery-upload { display: flex; flex-direction: column; align-items: center; justify-content: center; aspect-ratio: 1; font-size: 13px; color: var(--color-text-3); cursor: pointer; border: 1px dashed var(--color-border-3); border-radius: 8px; }
.gallery-upload:hover { color: rgb(var(--primary-6)); background: var(--color-primary-light-1); border-color: rgb(var(--primary-6)); }

@media (width <= 768px) {
  .gallery-grid { grid-template-columns: repeat(3, 1fr); gap: 8px; }
  .gallery-dashboard { gap: 20px; }
  .dashboard-progress { max-width: 100%; }
}
</style>
