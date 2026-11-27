<template>
  <div id="home" class="gi_page home">
    <!-- 工作台部分 -->
    <Suspense>
      <WorkCard></WorkCard>
      <template #fallback>
        <a-card title="工作台" :bordered="false" size="medium" class="card">
          <a-spin :size="24" />
        </a-card>
      </template>
    </Suspense>

    <!-- 统计 & 折线图 -->
    <a-row :gutter="14" class="home__content">
      <a-col :xs="24" :sm="24" :md="24" :lg="24" :xl="24" :xxl="24">
        <div class="home__item">
          <Suspense>
            <ChartCard chart-height="180px"></ChartCard>
            <template #fallback>
              <a-card title="数据图表" :bordered="false" class="gi_card_title">
                <a-spin :size="24" />
              </a-card>
            </template>
          </Suspense>
        </div>
      </a-col>
    </a-row>

    <!-- 公告部分 -->
    <div class="home__notice">
      <a-card title="公告" :bordered="false" size="medium" class="gi_card_title">
        <a-row>
      <a-col :span="24">
            <div v-if="loadingNotices" class="gi_p16" style="text-align:center"><a-spin /></div>
            <a-comment v-for="(item, index) in notices" v-else :key="item.id" align="left" :class="`animated-fade-up-${index}`" style="margin-bottom: 12px">
              <template #avatar>
                <a-avatar :style="{ backgroundColor: '#F0F2F5' }"><GiSvgIcon name="icon-notice" :size="16" /></a-avatar>
              </template>
              <template #content>
                <div class="content">
                  <div class="notice-row">
  <p class="notice-title" :title="item.title" @click="openNotice(item)">
    {{ item.title }}
  </p>
  <span v-if="item.created_at" class="notice-date">
    {{ formatNoticeDate(item.created_at) }}
  </span>
  <a-link class="notice-link" @click.prevent="openNotice(item)">查看</a-link>
</div>
                </div>
              </template>
            </a-comment>
            <div style="margin-top:8px;text-align:center">
              <a-button v-if="hasMore && !loadingMore" type="text" class="load-more" @click="loadMore">加载更多</a-button>
              <span v-else-if="!hasMore && !loadingMore" class="text-muted">没有更多</span>
              <a-spin v-else />
            </div>
            <a-modal v-model:visible="modalVisible" :title="selectedNotice?.title" :width="modalWidth" :mask-closable="true">
              <div v-if="selectedNotice" v-html="sanitizeHtml(selectedNotice.content)"></div>
            </a-modal>
          </a-col>
        </a-row>
      </a-card>
    </div>

    <a-back-top :visible-height="100" target-container="#home">
      <GiSvgIcon name="backtop" :size="50" class="backtop-icon"></GiSvgIcon>
    </a-back-top>
  </div>
</template>

<script setup lang="ts">
import type { NoticeItem } from '@/apis/notice'
import dayjs from 'dayjs'
import 'dayjs/locale/zh-cn'
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref } from 'vue'
import { getNoticeList } from '@/apis/notice'
import { useUserStore } from '@/stores'
import { sanitizeHtml } from '@/utils/sanitizeHtml'

defineOptions({ name: 'Home' })
// 仅保留需要的异步组件
const WorkCard = defineAsyncComponent(() => import('./components/WorkCard.vue'))
const ChartCard = defineAsyncComponent(() => import('../analyse/components/ChartCard.vue'))

const userStore = useUserStore()
const notices = ref<NoticeItem[]>([])
const loadingNotices = ref(true)
const selectedNotice = ref<NoticeItem | null>(null)
const modalVisible = ref(false)
const page = ref(1)
const limit = ref(10)
const loadingMore = ref(false)
const hasMore = ref(true)

const openNotice = (item: NoticeItem) => {
  selectedNotice.value = item
  modalVisible.value = true
}

/** 格式化公告创建时间，仅显示日期部分 */
const formatNoticeDate = (dateStr: string) => {
  if (!dateStr) return ''
  return dayjs(dateStr).locale('zh-cn').format('YYYY-MM-DD HH:mm:ss')
}

/** 加载公告数据 */
const loadNotices = async () => {
  try {
    loadingNotices.value = true
    const list = await getNoticeList(page.value, limit.value)
    notices.value = list
    hasMore.value = (list?.length ?? 0) >= limit.value
  } catch {
    // ignore
  } finally {
    loadingNotices.value = false
  }
}

const loadMore = async () => {
  loadingMore.value = true
  try {
    page.value += 1
    const list = await getNoticeList(page.value, limit.value)
    if (list && list.length) {
      // filter out duplicates by id
      const existingIds = new Set(notices.value.map((i) => i.id))
      const newItems = list.filter((it) => !existingIds.has(it.id))
      if (newItems.length > 0) {
        notices.value = notices.value.concat(newItems)
        // if returned less than limit, no more
        if (list.length < limit.value) hasMore.value = false
      } else {
        // no new items, decrement page
        page.value -= 1
      }
    } else {
      // no more, decrement page
      page.value -= 1
      hasMore.value = false
    }
  } catch {
    page.value -= 1
  } finally {
    loadingMore.value = false
  }
}

onMounted(async () => {
  await loadNotices()
  // ensure store has user info (one centralized call)
  try {
    if (userStore.token && !userStore.name) {
      await userStore.getInfo()
    }
  } catch {
    // ignore
  }
})
const windowSize = ref({ width: typeof window !== 'undefined' ? window.innerWidth : 1024, height: typeof window !== 'undefined' ? window.innerHeight : 800 })

const onResize = () => {
  windowSize.value.width = window.innerWidth
  windowSize.value.height = window.innerHeight
}

onMounted(() => {
  window.addEventListener('resize', onResize)
})
onBeforeUnmount(() => {
  window.removeEventListener('resize', onResize)
})

const modalWidth = computed(() => Math.min(windowSize.value.width - 40, 800))
</script>

<style lang="scss" scoped>
.home {
  /* 避免页面左右滚动，内容不超出屏幕宽度 */
  max-width: 100vw;
  padding: 0;
  overflow-x: hidden;

  &__content {
    padding: 6px;
  }

  &__item {
    box-sizing: border-box;
    padding: 6px;
  }

  &__ops {
    padding: 12px 6px;

    .ops-row {
      align-items: center;
    }

    .ops-item {
      color: var(--color-text-2);

      .ops-value {
        margin-left: 6px;
        font-weight: 500;
        color: var(--color-text-1);
      }
    }
  }

  &__notice {
    width: 100%;
    padding: 6px;

    :deep(.arco-comment:not(:last-child)) {
      margin-bottom: 16px;
    }

    :deep(.arco-comment-content) {
      font-size: 14px;
      color: var(--color-text-1);
    }

    :deep(.arco-comment-datetime) {
      font-size: 12px;
      color: var(--color-text-4);
    }

    .content {
      display: flex;
      align-items: flex-start;
      margin-top: 8px;

      >p {
        margin-left: 8px;
        line-height: 1.5;
      }

      .notice-row {
  display: flex; /* 改用 flex 布局，更容易控制元素自适应 */
  gap: 12px; /* 统一设置元素间距 */
  align-items: center;
  width: 100%;
}

.notice-title {
  flex: 1; /* 让标题自动撑满所有剩余空间 */
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: pointer;
  transition: color 0.2s; /* 添加平滑的悬浮过渡效果 */
}

.notice-date {
  flex-shrink: 0; /* 关键：防止标题过长时把日期挤压变形 */
  font-family: Arial, sans-serif; /* 数字使用无衬线字体会更整齐 */
  font-size: 13px;
  color: var(--color-text-3); /* 使用 text-3 替换 text-4，稍微提升一点时间的可读性 */
}

.notice-link {
  flex-shrink: 0; /* 关键：防止标题过长时把按钮挤压变形 */
}
    }
  }

  .backtop-icon {
    cursor: pointer;
  }
}
</style>
