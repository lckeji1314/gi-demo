<template>
  <div class="panel-content">
    <div class="section-title">消息通知设置</div>
    <a-grid :cols="{ xs: 1, sm: 2, md: 3 }" :col-gap="20" :row-gap="20">
      <a-grid-item v-for="item in noticeTypes" :key="item.key">
        <div class="elegant-notice-card">
          <div class="notice-info">
            <div class="notice-title">{{ item.title }}</div>
            <div class="notice-desc">{{ item.desc }}</div>
          </div>
          <a-switch v-model="item.enabled" />
        </div>
      </a-grid-item>
    </a-grid>
    <div class="form-actions-left" style="margin-top: 32px;">
      <a-button type="primary" size="large" class="submit-btn" @click="emit('save')">
        保存通知设置
      </a-button>
    </div>
  </div>
</template>

<script setup lang="ts">
interface NoticeType {
  key: string
  title: string
  desc: string
  enabled: boolean
}

interface Props {
  noticeTypes: NoticeType[]
}

defineProps<Props>()

const emit = defineEmits<{
  save: []
}>()
</script>

<style scoped>
.panel-content {
  padding: 24px;
}

.section-title {
  margin-bottom: 24px;
  font-size: 16px;
  font-weight: 600;
  color: var(--color-text-1);
}

.elegant-notice-card {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  padding: 16px;
  background: var(--color-fill-1);
  border-radius: 8px;
  transition: background-color 0.2s;
}

.elegant-notice-card:hover {
  background: var(--color-fill-2);
}

.notice-info {
  flex: 1;
  min-width: 0;
}

.notice-title {
  margin-bottom: 4px;
  font-size: 15px;
  font-weight: 500;
  color: var(--color-text-1);
}

.notice-desc {
  font-size: 13px;
  color: var(--color-text-3);
}

.form-actions-left {
  margin-top: 24px;
}

.submit-btn {
  min-width: 120px;
}

@media screen and (width <= 768px) {
  .panel-content {
    padding: 16px;
  }
}
</style>
