<template>
  <a-config-provider update-at-scroll>
    <AuthLayout v-if="isAuthRoute">
      <router-view></router-view>
    </AuthLayout>
    <router-view v-else></router-view>
    <template #loading>
      <icon-loading class="loading-icon" role="status" aria-label="加载中" />
    </template>
  </a-config-provider>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, watch } from 'vue'
import { useRoute } from 'vue-router'
import { getPublicCustomAssets } from '@/apis/system/config'
import { useWatermark } from '@/hooks/useWatermark'
import AuthLayout from '@/layout/AuthLayout.vue'
import { useAppStore, useDictStore, useUserStore, useWsStore } from '@/stores'

defineOptions({ name: 'App' })

const route = useRoute()
// 公共页头和背景跨认证路由保留，只替换中间的表单内容。
const isAuthRoute = computed(() => ['/login', '/register', '/forgot-password'].includes(route.path))

const appStore = useAppStore()
appStore.initTheme()
const dictStore = useDictStore()
dictStore.getDictData()

const userStore = useUserStore()
const wsStore = useWsStore()
const { setWatermark, clearWatermark } = useWatermark()

const initWatermark = () => {
  const sykgList = dictStore.getDictOptions('sykg')
  const isEnabled = sykgList.some((item) => item.value === '1')
  const uid = userStore.uid
  if (isEnabled && uid) {
    setWatermark(`${uid}`)
  } else {
    clearWatermark()
  }
}

const applyCustomAssets = async () => {
  try {
    const res = await getPublicCustomAssets()
    const data = Array.isArray(res) ? res : ((res as any).data || [])
    const assets = Object.fromEntries(data.map((item: any) => [item.configKey, item.configValue]))

    const styleId = 'site-custom-css'
    let style = document.getElementById(styleId) as HTMLStyleElement | null
    if (!style) {
      style = document.createElement('style')
      style.id = styleId
      document.head.appendChild(style)
    }
    style.textContent = String(assets.custom_css || '')

    const scriptId = 'site-custom-js'
    document.getElementById(scriptId)?.remove()
    if (String(assets.custom_js || '').trim()) {
      const script = document.createElement('script')
      script.id = scriptId
      script.type = 'text/javascript'
      script.text = String(assets.custom_js)
      document.body.appendChild(script)
    }
  } catch (error) {
    console.error('加载自定义资源失败', error)
  }
}

// 🌟 标签页回到前台 / 网络恢复时，立即重连并补拉漏掉的消息。
// 解决"后台标签页心跳被浏览器冻结 → 连接静默断开 → 切回后要手动刷新才看到新消息"的问题。
const handleVisibility = () => {
  if (document.visibilityState === 'visible' && userStore.token) {
    wsStore.resync()
  }
}
const handleOnline = () => {
  if (userStore.token) wsStore.resync()
}

onMounted(() => {
  initWatermark()
  applyCustomAssets()
  document.addEventListener('visibilitychange', handleVisibility)
  window.addEventListener('online', handleOnline)
})

onUnmounted(() => {
  document.removeEventListener('visibilitychange', handleVisibility)
  window.removeEventListener('online', handleOnline)
})

watch(
  () => dictStore.dictData,
  () => {
    const sitenameList = dictStore.getDictOptions('sitename')
    const siteName = String(sitenameList?.[0]?.label ?? sitenameList?.[0]?.value ?? '系统')
    document.title = siteName
    initWatermark()
  },
  { deep: true }
)

watch(
  () => userStore.uid,
  () => {
    initWatermark()
  }
)

// 监听 userStore.token 变化：有 token 则连接，无则断开
watch(
  () => userStore.token,
  (newToken) => {
    if (newToken) {
      wsStore.connect()
    } else {
      wsStore.disconnect()
    }
  },
  { immediate: true }
)
</script>

<style lang="scss" scoped>
.loading-icon {
  width: 30px;
  height: 30px;
  color: var(--color-primary-6);
  animation: loading-rotate 1s linear infinite;
}

@keyframes loading-rotate {
  to {
    transform: rotate(360deg);
  }
}
</style>
