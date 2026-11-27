<template>
  <div v-if="time" class="now-time">
    <GiSvgIcon name="time" :size="20"></GiSvgIcon>
    <p class="now-time__time gi_line_1">{{ time }}</p>
  </div>
</template>

<script setup lang="ts">
import Dayjs from 'dayjs'

defineOptions({ name: 'NowTime' })
const time = ref('')

// 获取现在时间
const getFormatNowTime = () => {
  const weekList = ['日', '一', '二', '三', '四', '五', '六']
  return `${Dayjs(new Date()).format('YYYY-MM-DD HH:mm:ss')} 星期${weekList[Dayjs(new Date()).day()]}`
}

// 初始化时间
let timer: ReturnType<typeof setInterval> | null = null
const initTime = () => {
  time.value = getFormatNowTime()
  timer = setInterval(() => {
    time.value = getFormatNowTime()
  }, 1000)
}

initTime()

// 组件卸载时清理定时器，避免每次进出首页泄漏一个每秒触发的 interval
onUnmounted(() => {
  if (timer) {
    clearInterval(timer)
    timer = null
  }
})
</script>

<style lang="scss" scoped>
@import '@/assets/fonts/font.css';

.now-time {
  display: flex;
  align-items: center;
  font-family: DIGITAL;
  font-size: 16px;
  color: var(--color-text-1);

  &__time {
    margin-left: 6px;
  }
}
</style>
