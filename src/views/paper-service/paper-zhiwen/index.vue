<template>
  <GiPageLayout margin :body-style="{ overflow: 'hidden' }">
    <div class="yy-shell" :class="{ 'is-mobile': isMobile }">
      <!-- 桌面:左侧卡片导航 -->
      <aside v-if="!isMobile" class="yy-nav">
        <div class="yy-nav__brand">
          <span class="yy-nav__brand-dot" />
          <span class="yy-nav__brand-text">智文论文</span>
        </div>
        <nav class="yy-nav__list">
          <template v-for="group in navGroups" :key="group.title">
            <div class="yy-nav__group-title">{{ group.title }}</div>
            <button
              v-for="m in group.items"
              :key="m.key"
              type="button"
              class="yy-nav__item"
              :class="{ 'is-active': activeKey === m.key }"
              @click="activeKey = m.key"
            >
              <component :is="m.icon" class="yy-nav__icon" />
              <span class="yy-nav__label">{{ m.label }}</span>
            </button>
          </template>
        </nav>
      </aside>

      <!-- 手机:顶部下拉 -->
      <a-select v-else v-model="activeKey" class="yy-topnav">
        <a-option v-for="m in flatModules" :key="m.key" :value="m.key">{{ m.label }}</a-option>
      </a-select>

      <main class="yy-stage">
        <component :is="currentModule" v-if="currentModule" :key="activeKey" :paper-prices="paperPrices" />
        <a-empty v-else description="该模块开发中" />
      </main>
    </div>
  </GiPageLayout>
</template>

<script setup lang="ts">
import {
  IconEdit,
  IconHighlight,
  IconList,
  IconTool
} from '@arco-design/web-vue/es/icon'
import { computed, defineAsyncComponent, markRaw, onMounted, reactive, ref } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

defineOptions({ name: 'PaperZhiwen' })

const { isMobile } = useDevice()
const activeKey = ref('order')

// 子模块按需加载
const OrderCreateModule = defineAsyncComponent(() => import('./components/OrderCreateModule.vue'))
const DedupModule = defineAsyncComponent(() => import('./components/DedupModule.vue'))
const ParaEditModule = defineAsyncComponent(() => import('./components/ParaEditModule.vue'))
const OrderManageModule = defineAsyncComponent(() => import('./components/OrderManageModule.vue'))

// 导航分组
const navGroups = [
  {
    title: '论文服务',
    items: [
      { key: 'order', label: '论文下单', icon: markRaw(IconEdit) },
      { key: 'dedup', label: '智能降重', icon: markRaw(IconTool) },
      { key: 'para', label: '段落润色', icon: markRaw(IconHighlight) }
    ]
  },
  {
    title: '订单',
    items: [{ key: 'manage', label: '订单管理', icon: markRaw(IconList) }]
  }
]

const flatModules = computed(() => navGroups.flatMap((g) => g.items))

const moduleComponents: Record<string, ReturnType<typeof markRaw>> = {
  order: markRaw(OrderCreateModule),
  dedup: markRaw(DedupModule),
  para: markRaw(ParaEditModule),
  manage: markRaw(OrderManageModule)
}
const currentModule = computed(() => moduleComponents[activeKey.value] ?? null)

// 价格配置（shell 拉一次，传给各模块）
const paperPrices = reactive({
  paper6000: 0,
  paper8000: 0,
  paper10000: 0,
  paper12000: 0,
  paper15000: 0,
  rwsPrice: 0,
  ktbgPrice: 0,
  jcPrice: 0,
  basePrice: 0,
  dedupPrice: 0,
  aigcRatePrice: 0
})

const fetchPaperConfig = async () => {
  try {
    const res: any = await http.get('/paper/config')
    const config = res.data || {}
    Object.assign(paperPrices, {
      paper6000: Number(config.paper6000) || 0,
      paper8000: Number(config.paper8000) || 0,
      paper10000: Number(config.paper10000) || 0,
      paper12000: Number(config.paper12000) || 0,
      paper15000: Number(config.paper15000) || 0,
      rwsPrice: Number(config.rwsPrice) || 0,
      ktbgPrice: Number(config.ktbgPrice) || 0,
      jcPrice: Number(config.jcPrice) || 0,
      basePrice: Number(config.basePrice) || 0,
      dedupPrice: Number(config.dedupPrice) || 0,
      aigcRatePrice: Number(config.aigcRatePrice) || 0
    })
  } catch {
    /* 拦截器已提示 */
  }
}

onMounted(fetchPaperConfig)
</script>

<style scoped lang="scss">
.yy-shell {
  display: flex;
  gap: 16px;
  height: 100%;
  min-height: 0;
}

/* ---------- 左侧导航 ---------- */
.yy-nav {
  display: flex;
  flex: none;
  flex-direction: column;
  width: 208px;
  overflow: hidden;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 12px;
}

.yy-nav__brand {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 18px 18px 14px;
}

.yy-nav__brand-dot {
  width: 10px;
  height: 10px;
  background: rgb(var(--primary-6));
  border-radius: 50%;
  box-shadow: 0 0 0 4px rgb(var(--primary-1));
}

.yy-nav__brand-text {
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-nav__list {
  flex: 1;
  min-height: 0;
  padding: 4px 10px 12px;
  overflow-y: auto;
}

.yy-nav__group-title {
  padding: 12px 10px 6px;
  color: var(--color-text-4);
}

.yy-nav__item {
  display: flex;
  gap: 10px;
  align-items: center;
  width: 100%;
  padding: 9px 10px;
  margin-bottom: 2px;
  color: var(--color-text-2);
  text-align: left;
  cursor: pointer;
  background: transparent;
  border: none;
  border-radius: 8px;
  transition: background 0.16s ease, color 0.16s ease;
}

.yy-nav__item:hover {
  color: var(--color-text-1);
  background: var(--color-fill-2);
}

.yy-nav__item.is-active {
  font-weight: 600;
  color: rgb(var(--primary-6));
  background: rgb(var(--primary-1));
}

.yy-nav__icon {
  flex: none;
  font-size: 16px;
}

.yy-nav__item:focus-visible {
  outline: 2px solid rgb(var(--primary-6));
  outline-offset: -2px;
}

/* ---------- 右侧舞台 ---------- */
.yy-stage {
  flex: 1;
  min-width: 0;
  min-height: 0;
  padding: 24px;
  overflow: hidden auto;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 12px;
}

/* ---------- 手机端 ---------- */
.yy-shell.is-mobile {
  flex-direction: column;
  height: 100%;
}

.yy-topnav {
  flex: none;
  width: 100%;
}

.yy-shell.is-mobile .yy-stage {
  padding: 16px;
  -webkit-overflow-scrolling: touch;
}

@media (prefers-reduced-motion: reduce) {
  .yy-nav__item {
    transition: none;
  }
}
</style>
