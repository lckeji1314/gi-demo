<template>
  <div class="gi-footer">Copyright @{{ year }} {{ siteName }}</div>
</template>

<script lang="ts" setup>
import Dayjs from 'dayjs'
import { useDictStore } from '@/stores'

defineOptions({ name: 'GiFooter' })

const year = Dayjs(new Date()).format('YYYY')
const dictStore = useDictStore()

// 网站名称（从 sitename 字典获取）
const siteName = computed(() => {
  const dictOptions = dictStore.getDictOptions('sitename')
  if (dictOptions.length > 0) {
    return String(dictOptions[0].label || dictOptions[0].value || 'Admin Pro')
  }
  return 'Admin Pro'
})
</script>

<style lang="scss" scoped>
.gi-footer {
  box-sizing: border-box;
  display: flex;
  align-items: center;
  justify-content: center;
  padding-top: $padding;
  margin-top: 12px;
  font-size: 12px;
  color: var(--color-text-3);
  border-top: 1px dashed var(--color-neutral-3);
}
</style>
