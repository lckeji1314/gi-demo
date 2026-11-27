<template>
  <a-card v-if="announcements.length" title="平台公告" size="small">
    <div :id="contentId" class="cop-announcement-viewport" :class="{ 'is-collapsed': overflowing && !expanded }" @focusin="expanded = true">
      <div ref="contentRef" class="cop-toolbox-announcements">
        <div v-for="(notice, index) in notices" :key="index" class="cop-toolbox-announcements__item"
          :class="{ 'is-plain-text': !notice.rich }" v-html="notice.html"></div>
      </div>
    </div>
    <a-button v-if="overflowing" type="text" long class="announcement-toggle" :aria-expanded="expanded" :aria-controls="contentId" @click="expanded = !expanded">
      {{ expanded ? '收起公告' : '展开完整公告' }}
    </a-button>
  </a-card>
</template>

<script setup lang="ts">
import { useResizeObserver } from '@vueuse/core'
import { computed, ref, useId, watch } from 'vue'
import { sanitizeHtml } from '@/utils/sanitizeHtml'

const props = defineProps<{ announcements: string[] }>()
const contentId = useId()
const contentRef = ref<HTMLElement>()
const expanded = ref(false)
const contentHeight = ref(0)
const overflowing = computed(() => contentHeight.value > 241)
const notices = computed(() => props.announcements.map((announcement) => {
  const html = sanitizeHtml(announcement, { allowPresentationStyles: true })
  const template = document.createElement('template')
  template.innerHTML = html
  return { html, rich: Boolean(template.content.firstElementChild) }
}))

useResizeObserver(contentRef, ([entry]) => {
  contentHeight.value = entry.target.getBoundingClientRect().height
})
watch(() => props.announcements, () => {
  expanded.value = false
})
</script>

<style scoped>
.cop-announcement-viewport.is-collapsed {
  max-height: 240px;
  overflow: hidden;
  mask-image: linear-gradient(#000 calc(100% - 24px), transparent);
}

.cop-toolbox-announcements {
  display: flex;
  flex-direction: column;
  gap: 12px;
  color: var(--color-text-2);
  overflow-wrap: anywhere;
}

.cop-toolbox-announcements__item {
  line-height: 1.7;
  white-space: normal;
}

.cop-toolbox-announcements__item.is-plain-text {
  white-space: pre-wrap;
}

.cop-toolbox-announcements__item + .cop-toolbox-announcements__item {
  padding-top: 12px;
  border-top: 1px solid var(--color-border-2);
}

.cop-toolbox-announcements__item :deep(*) {
  box-sizing: border-box;
  min-width: 0;
  max-width: 100%;
}

.cop-toolbox-announcements__item :deep(p) {
  margin: 0 0 8px;
}

.cop-toolbox-announcements__item :deep(a) {
  color: rgb(var(--primary-6));
}

.cop-toolbox-announcements__item :deep(img) {
  max-width: 100%;
  height: auto;
}

.cop-toolbox-announcements__item :deep(pre) {
  white-space: pre-wrap;
}

.announcement-toggle {
  margin-top: 8px;
}
</style>
