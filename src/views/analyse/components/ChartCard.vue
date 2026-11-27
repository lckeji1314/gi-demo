<template>
  <a-card title="订单数据统计（近7天）" :bordered="false" class="gi_card_title">
    <template #extra>
      <a-radio-group v-model="currentView" type="button" @change="renderChart">
        <a-radio value="count">订单量</a-radio>
        <a-radio value="amount">交易额</a-radio>
      </a-radio-group>
    </template>

    <a-spin v-if="loading" :size="32" style="display: flex; justify-content: center; padding: 60px 0;" />
    <div v-else ref="chartRef" style="width: 100%; height: 280px;"></div>
  </a-card>
</template>

<script setup lang="ts">
import * as echarts from 'echarts'
import { nextTick, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import http from '@/utils/http'

const chartRef = ref<HTMLElement>()
const loading = ref(true)
let chart: echarts.ECharts | null = null
const currentView = ref('count')
const rawData = shallowRef<any[]>([])
let themeObserver: MutationObserver | null = null

const handleResize = () => {
  chart?.resize()
}

// 核心渲染逻辑
const renderChart = () => {
  if (!chart || !rawData.value.length) return

  const dates = rawData.value[0]?.data.map((d: any) => d.date.slice(5)) || []
  const isCount = currentView.value === 'count'

  // 1. 判断当前是否为暗黑模式 (兼容 Arco Design 的机制)
  const isDark = document.body.getAttribute('arco-theme') === 'dark'
    || document.documentElement.classList.contains('dark')

  // 2. 根据主题动态配置 ECharts 颜色
  const textColor = isDark ? '#A9AEB8' : '#86909C'
  const borderColor = isDark ? '#484849' : '#E5E6EB'
  const tooltipBg = isDark ? '#232324' : '#FFFFFF'
  const tooltipText = isDark ? '#FFFFFF' : '#1D2129'

  const series = rawData.value.map((item: any) => ({
    name: item.label,
    type: 'line',
    smooth: true,
    symbol: 'none',
    areaStyle: { opacity: 0.1 },
    data: item.data.map((d: any) => isCount ? d.count : Number.parseFloat(d.amount))
  }))

  chart.setOption({
    tooltip: {
      trigger: 'axis',
      backgroundColor: tooltipBg,
      borderColor,
      textStyle: { color: tooltipText },
      extraCssText: 'box-shadow: 0 4px 10px rgba(0,0,0,0.1); border-radius: 4px;'
    },
    legend: {
      top: 0,
      icon: 'circle',
      type: 'scroll',
      textStyle: { fontSize: 12, color: textColor }
    },
    grid: { left: '2%', right: '3%', bottom: '0%', top: '15%', containLabel: true },
    xAxis: {
      type: 'category',
      data: dates,
      boundaryGap: false,
      axisLine: { lineStyle: { color: borderColor } },
      axisLabel: { color: textColor, margin: 12 }
    },
    yAxis: {
      type: 'value',
      name: isCount ? '单位：单' : '单位：元',
      nameTextStyle: { color: textColor, padding: [0, 20, 0, 0] },
      minInterval: isCount ? 1 : 0,
      splitLine: {
        lineStyle: { type: 'dashed', color: borderColor }
      },
      axisLabel: { color: textColor }
    },
    series
  }, true) // 强制重绘，防止切换时出现重叠
}

onMounted(async () => {
  try {
    const res = await http.get('/statistics/orders')

    // 🚨 致命 Bug 修复区：安全提取数组！
    // 兼容拦截器是否解包：如果 res.data 是数组直接用，如果是对象则取 res.data.data
    const dataList = Array.isArray(res.data) ? res.data : res.data?.data || []

    rawData.value = dataList

    // 数据拿到后关闭 loading
    loading.value = false
    await nextTick()

    if (chartRef.value) {
      chart = echarts.init(chartRef.value)
      renderChart()
      window.addEventListener('resize', handleResize)

      // 监听暗黑模式切换
      themeObserver = new MutationObserver(() => {
        renderChart()
      })
      themeObserver.observe(document.body, { attributes: true, attributeFilter: ['arco-theme'] })
      themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['class', 'data-theme'] })
    }
  } catch {
    // ignore
    loading.value = false
  }
})

onBeforeUnmount(() => {
  chart?.dispose()
  window.removeEventListener('resize', handleResize)
  themeObserver?.disconnect()
})
</script>
