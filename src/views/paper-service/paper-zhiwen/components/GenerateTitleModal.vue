<template>
  <a-modal
    :visible="visible"
    title="AI 灵感库 - 论文起题"
    ok-text="采用选中标题"
    @ok="useSelectedTitle"
    @cancel="emit('update:visible', false)"
    @update:visible="emit('update:visible', $event)"
  >
    <div class="text-sm text-[var(--color-text-3)] mb-4">输入您的专业领域，AI 将为您推荐具有学术深度的选题方向。</div>
    <a-input-search
      v-model="titleMajor"
      placeholder="例如：软件工程 / 金融学"
      search-button
      button-text="获取推荐"
      :loading="titleGenerating"
      class="mb-6"
      size="large"
      @search="fetchGeneratedTitles"
    />
    <div v-if="generatedTitles.length" class="bg-[var(--color-fill-1)] p-4 rounded-lg">
      <a-radio-group v-model="selectedTitle" direction="vertical" class="w-full">
        <a-radio
          v-for="t in generatedTitles"
          :key="t"
          :value="t"
          class="w-full mb-3 last:mb-0 hover:bg-[var(--color-fill-2)] p-2 rounded transition font-medium text-[var(--color-text-1)]"
        >
          {{ t }}
        </a-radio>
      </a-radio-group>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import http from '@/utils/http'

defineProps<{
  visible: boolean
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'select', title: string): void
}>()

const titleMajor = ref('')
const titleGenerating = ref(false)
const generatedTitles = ref<string[]>([])
const selectedTitle = ref('')

async function fetchGeneratedTitles() {
  if (!titleMajor.value) return
  titleGenerating.value = true
  try {
    const res: any = await http.post('/paper/titles/generate', { direction: titleMajor.value })
    generatedTitles.value = res.data?.titles || []
  } catch {
    // ignore
  } finally {
    titleGenerating.value = false
  }
}

function useSelectedTitle() {
  if (selectedTitle.value) {
    emit('select', selectedTitle.value)
  }
  emit('update:visible', false)
}
</script>
