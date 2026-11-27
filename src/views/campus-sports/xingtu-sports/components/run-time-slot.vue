<template>
  <a-space direction="vertical" fill :size="4" :class="{ 'compact-time-slot': compact }">
    <a-space wrap>
      <a-time-picker :model-value="start" format="HH:mm" placeholder="开始时间" :disabled="disabled"
        :disabled-hours="disabledHours" :disabled-minutes="disabledMinutes" allow-clear disable-confirm @update:model-value="change" />
      <a-typography-text type="secondary" role="status">结束 {{ end || '自动计算' }}</a-typography-text>
    </a-space>
    <a-typography-text type="secondary" class="time-hint">06:00–22:00 开始，结束自动加 1 小时；选填。</a-typography-text>
  </a-space>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const value = defineModel<string>({ required: true })
defineProps<{ disabled?: boolean, compact?: boolean }>()
const start = computed(() => value.value.slice(0, 5) || undefined)
const end = computed(() => value.value.slice(6))
const disabledHours = () => [0, 1, 2, 3, 4, 5, 23]
const disabledMinutes = (hour?: number) => hour === 22 ? Array.from({ length: 59 }, (_, i) => i + 1) : []
const change = (time: string | (string | undefined)[] | undefined) => {
  if (!time) {
    value.value = ''
    return
  }
  if (typeof time !== 'string' || !/^(?:0[6-9]|1\d|2[01]):[0-5]\d$|^22:00$/.test(time)) return
  const [hour, minute] = time.split(':')
  value.value = `${time}-${String(Number(hour) + 1).padStart(2, '0')}:${minute}`
}
</script>

<style scoped>
.compact-time-slot .time-hint { font-size: 12px; }
</style>
