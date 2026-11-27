<template>
  <a-card class="sports-toolbox-panel" size="small" :title="title">
    <template #extra><a-tag :color="enabled ? 'green' : 'gray'">{{ enabled ? '已开通' : '暂未开通' }}</a-tag></template>
    <div v-for="item in priceItems" :key="item.label" class="project-price">
      <span v-if="priceItems.length > 1" class="price-label">{{ item.label }}</span>
      <strong>{{ enabled ? `¥ ${item.price}` : '—' }}</strong><span v-if="item.unit"> / {{ item.unit }}</span>
      <span v-if="item.suffix" class="price-suffix">{{ item.suffix }}</span>
    </div>
    <div class="project-announcement" v-html="formattedAnnouncement"></div>
    <div v-if="metaItems.length" class="project-details">
      <div v-for="item in metaItems" :key="item.label">{{ item.label }}：{{ item.value }}</div>
    </div>
    <a-space v-if="safeLinks.length" wrap class="project-links">
      <a-link v-for="link in safeLinks" :key="link.url" :href="link.url" target="_blank" rel="noopener noreferrer">{{ link.name }}</a-link>
    </a-space>
    <slot></slot>
    <a-button type="outline" long :disabled="!enabled" @click="emit('add')">添加{{ title }}订单</a-button>
  </a-card>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { sanitizeHtml } from '@/utils/sanitizeHtml'

interface PriceItem {
  label: string
  price: string | number
  unit?: string
  suffix?: string
}

interface MetaItem {
  label: string
  value: string | number
}

interface LinkItem {
  name: string
  url: string
}

defineOptions({ name: 'SportsToolboxPanel' })

const props = withDefaults(defineProps<{
  title: string
  enabled?: boolean
  announcement?: string
  priceItems?: PriceItem[]
  metaItems?: MetaItem[]
  links?: LinkItem[]
}>(), {
  enabled: true,
  announcement: '',
  priceItems: () => [],
  metaItems: () => [],
  links: () => []
})
const emit = defineEmits<{ (e: 'add'): void }>()

const formattedAnnouncement = computed(() => {
  const container = document.createElement('div')
  container.innerHTML = sanitizeHtml(props.announcement || '暂无公告')
  // Only linkify text, so HTML links and image attributes stay intact.
  const walker = document.createTreeWalker(container, NodeFilter.SHOW_TEXT)
  const nodes: Text[] = []
  while (walker.nextNode()) {
    if (!walker.currentNode.parentElement?.closest('a, pre, code')) nodes.push(walker.currentNode as Text)
  }
  for (const node of nodes) {
    const value = node.data
    const matches = [...value.matchAll(/https?:\/\/[^\s<>"'，。；！？）]+/g)]
    if (!matches.length) continue
    const fragment = document.createDocumentFragment()
    let offset = 0
    for (const match of matches) {
      fragment.append(value.slice(offset, match.index))
      const link = document.createElement('a')
      link.href = match[0]
      link.textContent = match[0]
      link.target = '_blank'
      link.rel = 'noopener noreferrer'
      fragment.append(link)
      offset = match.index + match[0].length
    }
    fragment.append(value.slice(offset))
    node.replaceWith(fragment)
  }
  return container.innerHTML
})

const safeLinks = computed(() => props.links.filter((link) => {
  try {
    return ['http:', 'https:'].includes(new URL(link.url, window.location.origin).protocol)
  } catch {
    return false
  }
}))
</script>

<style scoped>
.sports-toolbox-panel :deep(.arco-card-header-title) { min-width: 0; overflow-wrap: anywhere; white-space: normal; }
.project-price { color: rgb(var(--primary-6)); overflow-wrap: anywhere; }
.project-price + .project-price { margin-top: 8px; }
.project-price strong { font-size: 22px; font-variant-numeric: tabular-nums; }
.project-price span { color: var(--color-text-2); }
.price-label { display: inline-block; margin-right: 8px; }
.price-suffix { margin-left: 8px; font-size: 12px; }
.project-announcement { margin: 16px 0; line-height: 1.7; color: var(--color-text-2); overflow-wrap: anywhere; white-space: pre-wrap; }
.project-announcement :deep(img) { max-width: 100%; height: auto; }
.project-announcement :deep(pre) { white-space: pre-wrap; }
.project-announcement :deep(a) { color: rgb(var(--primary-6)); }
.project-announcement :deep(:first-child) { margin-top: 0; }
.project-announcement :deep(:last-child) { margin-bottom: 0; }
.project-details { margin-bottom: 16px; line-height: 1.7; color: var(--color-text-2); overflow-wrap: anywhere; }
.project-links { margin-bottom: 16px; overflow-wrap: anywhere; }
.sports-toolbox-panel :deep(.arco-card-body > .arco-btn) { height: auto; min-height: 32px; padding-block: 5px; white-space: normal; }
</style>
