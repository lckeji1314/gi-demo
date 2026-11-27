<template>
  <a-card title="工作台" :bordered="false" size="medium" class="card">
    <template #extra>
      <NowTime></NowTime>
    </template>
    <a-row align="center" wrap :gutter="[{ xs: 0, sm: 14, md: 14, lg: 14, xl: 14, xxl: 14 }, 16]" class="content">
      <a-col :xs="24" :sm="24" :md="14" :lg="16" :xl="16" :xxl="18">
        <a-space size="medium">
          <a-avatar :size="68">
            <img :src="thumbUrl(userStore.avatar, 128)" :alt="userStore.name" />
          </a-avatar>
          <div class="welcome">
            <p class="hello">
              <span>{{ goodTimeText() }}！{{ userStore.name }}，开始您一天的工作吧！</span>
            </p>
            <p>{{ currentQuote }}</p>
          </div>
        </a-space>
      </a-col>

      <!-- 右侧：显示上次操作时间 / 上次操作IP -->
      <a-col :xs="24" :sm="24" :md="10" :lg="8" :xl="8" :xxl="6">
        <a-space direction="vertical" size="medium">
          <div class="activity-item">
            <a-space>
              <GiSvgIcon name="icon-wait"></GiSvgIcon>
              <span class="activity-label">上次操作时间：</span>
            </a-space>
            <div class="activity-value">{{ lastOperationTime || '—' }}</div>
          </div>
          <div class="activity-item">
            <a-space>
              <GiSvgIcon name="icon-num"></GiSvgIcon>
              <span class="activity-label">上次操作IP：</span>
            </a-space>
            <div class="activity-value">{{ lastOperationIP || '—' }}</div>
          </div>
        </a-space>
      </a-col>
    </a-row>
  </a-card>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useUserStore } from '@/stores'
import { goodTimeText } from '@/utils'
import { thumbUrl } from '@/utils/thumb'
import NowTime from './NowTime/index.vue'

const userStore = useUserStore()
// motivational quotes (20 items), show one randomly
const motivationalQuotes = [
  '每一次努力，都是在为梦想铺路。',
  '成功不是终点，失败也不是终结，只有勇气才是永恒。',
  '今天的选择，决定了明天的模样。',
  '坚持不懈，终将迎来属于你的辉煌。',
  '勇往直前，创造属于自己的传奇。',
  '每一次挑战，都是成长的机会。',
  '相信自己，你就是自己的奇迹。',
  '行动起来，梦想才会触手可及。',
  '不畏艰难，勇往直前。',
  '今日的汗水，明日的收获。',
  '保持热情，迎接每一个挑战。',
  '努力耕耘，必有丰收。',
  '自信前行，无畏未来。',
  '每一步都算数，每一份努力都值得。',
  '追求卓越，成为更好的自己。',
  '专注于当下，未来自会回应。',
  '用心工作，生活才会微笑。',
  '今天付出一点，明天收获很多。',
  '以平常心面对不平常的挑战。',
  '敢于尝试，突破自我。'
]

const currentQuote = ref(motivationalQuotes[Math.floor(Math.random() * motivationalQuotes.length)])

// read from store (avoid duplicate API calls)
const lastOperationTime = userStore.lastOperationTime
const lastOperationIP = userStore.lastOperationIP
</script>

<style lang="scss" scoped>
:deep(.arco-statistic-title) {
  margin-bottom: 0;
}

.card {
  margin-top: $margin;

  .content {
    padding: 8px 20px;

    .welcome {
      margin: 8px 0;
      color: $color-text-3;

      .hello {
        margin-bottom: 10px;
        font-size: 1.25rem;
        color: $color-text-1;
      }

      .gi-demo-star {
        vertical-align: middle;
      }
    }
  }
}
</style>
