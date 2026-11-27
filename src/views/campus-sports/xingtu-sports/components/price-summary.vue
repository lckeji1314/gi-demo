<template>
  <a-space direction="vertical" :size="4">
    <a-typography-text type="secondary">{{ title }}</a-typography-text>
    <a-typography-text bold :style="{ fontSize: '24px' }">¥ {{ amount }}</a-typography-text>
  </a-space>
</template>

<script setup lang="ts">
defineProps<{ title: string, amount: string }>()
</script>
