<template>
  <GiPageLayout margin :body-style="{ overflow: 'hidden' }">
    <div class="yy-shell" :class="{ 'is-mobile': isMobile }">
      <!-- 桌面:左侧卡片导航 -->
      <aside v-if="!isMobile" class="yy-nav">
        <div class="yy-nav__brand">
          <span class="yy-nav__brand-dot" />
          <span class="yy-nav__brand-text">优优论文</span>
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
        <component :is="currentModule" v-if="currentModule" :key="activeKey" />
        <a-empty v-else description="该模块开发中,后续逐个上线" />
      </main>
    </div>
  </GiPageLayout>
</template>

<script setup lang="ts">
import {
  IconBook,
  IconBranch,
  IconCalendar,
  IconCalendarClock,
  IconCode,
  IconCopy,
  IconEdit,
  IconFile,
  IconFileImage,
  IconHighlight,
  IconList,
  IconRobot
} from '@arco-design/web-vue/es/icon'
import { computed, markRaw, ref } from 'vue'
import { useDevice } from '@/hooks'
import DedupModule from './components/DedupModule.vue'
import FormatModule from './components/FormatModule.vue'
import GraduationProjectModule from './components/GraduationProjectModule.vue'
import InternshipLogModule from './components/InternshipLogModule.vue'
import InternshipReportModule from './components/InternshipReportModule.vue'
import InternshipWeeklyModule from './components/InternshipWeeklyModule.vue'
import LiteratureModule from './components/LiteratureModule.vue'
import OrderListModule from './components/OrderListModule.vue'
import PaperGenModule from './components/PaperGenModule.vue'
import PptModule from './components/PptModule.vue'
import ProposalModule from './components/ProposalModule.vue'
import TaskbookModule from './components/TaskbookModule.vue'

defineOptions({ name: 'PaperYouyou' })

const { isMobile } = useDevice()
const activeKey = ref('paper')

// 导航分组(模板管理不单列页面,改为在论文下单/排版内联弹窗选择)。
const navGroups = [
  {
    title: '论文写作',
    items: [
      { key: 'paper', label: '论文下单', icon: markRaw(IconEdit) },
      { key: 'graduation', label: '毕业设计', icon: markRaw(IconCode) },
      { key: 'proposal', label: '开题报告', icon: markRaw(IconFile) },
      { key: 'taskbook', label: '任务书', icon: markRaw(IconBook) }
    ]
  },
  {
    title: '改写润色',
    items: [
      { key: 'dedup', label: '智能降重', icon: markRaw(IconHighlight) },
      { key: 'format', label: '论文排版', icon: markRaw(IconFileImage) },
      { key: 'literature', label: '文献综述', icon: markRaw(IconBranch) },
      { key: 'ppt', label: '答辩PPT', icon: markRaw(IconRobot) }
    ]
  },
  {
    title: '实习材料',
    items: [
      { key: 'internship_log', label: '实习日志', icon: markRaw(IconCalendar) },
      { key: 'internship_weekly', label: '实习周志', icon: markRaw(IconCalendarClock) },
      { key: 'internship_report', label: '实习报告', icon: markRaw(IconCopy) }
    ]
  },
  {
    title: '订单',
    items: [{ key: 'list', label: '论文管理', icon: markRaw(IconList) }]
  }
]

const flatModules = computed(() => navGroups.flatMap((g) => g.items))

const moduleComponents: Record<string, ReturnType<typeof markRaw>> = {
  paper: markRaw(PaperGenModule),
  graduation: markRaw(GraduationProjectModule),
  dedup: markRaw(DedupModule),
  format: markRaw(FormatModule),
  internship_log: markRaw(InternshipLogModule),
  internship_weekly: markRaw(InternshipWeeklyModule),
  internship_report: markRaw(InternshipReportModule),
  literature: markRaw(LiteratureModule),
  ppt: markRaw(PptModule),
  proposal: markRaw(ProposalModule),
  taskbook: markRaw(TaskbookModule),
  list: markRaw(OrderListModule)
}
const currentModule = computed(() => moduleComponents[activeKey.value] ?? null)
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
  font-size: 1rem;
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
