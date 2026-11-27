<!--
  @file HeaderRightBar 组件
  @description 头部右侧工具栏组件，包含项目配置、在线客服、全屏切换、主题切换和用户菜单等功能
-->
<template>
  <a-row justify="end" align="center" class="header-right-bar">
    <a-space size="medium">
      <!-- 项目配置按钮 -->
      <a-tooltip content="项目配置" position="bl">
        <a-button size="mini" class="gi_hover_btn" aria-label="项目配置" @click="handleOpenSettings">
          <template #icon>
            <icon-settings :size="18" />
          </template>
        </a-button>
      </a-tooltip>

      <!-- 在线客服/聊天入口 -->
      <a-tooltip content="在线客服" position="bl">
        <a-badge :count="wsStore.totalUnread" :max="99" :dot="false">
          <a-button size="mini" class="gi_hover_btn" aria-label="在线客服" @click="handleOpenChat">
            <template #icon>
              <icon-wechat :size="18" />
            </template>
          </a-button>
        </a-badge>
      </a-tooltip>

      <!-- 聊天抽屉 -->
      <a-drawer
        v-model:visible="chatVisible"
        placement="right"
        :width="isMobile ? '100%' : 1000"
        :height="isMobile ? '100dvh' : undefined"
        :footer="false"
        unmount-on-close
        :header="false"
        :body-style="{ padding: 0, height: isMobile ? '100%' : 'auto' }"
      >
        <ChatDrawer v-if="chatVisible" v-model:visible="chatVisible" />
      </a-drawer>

      <!-- 全屏切换按钮 -->
      <a-tooltip v-if="!['xs', 'sm'].includes(breakpoint)" content="全屏切换" position="bottom">
        <a-button size="mini" class="gi_hover_btn" :aria-label="isFullscreen ? '退出全屏' : '进入全屏'" @click="toggle">
          <template #icon>
            <icon-fullscreen v-if="!isFullscreen" :size="18" />
            <icon-fullscreen-exit v-else :size="18" />
          </template>
        </a-button>
      </a-tooltip>

      <!-- 暗黑模式切换 -->
      <a-tooltip content="主题切换" position="bottom">
        <GiThemeBtn></GiThemeBtn>
      </a-tooltip>

      <!-- 管理员账户 -->
      <a-dropdown trigger="hover">
        <a-row align="center" :wrap="false" class="header-right-bar__user">
          <!-- 管理员头像 -->
          <a-avatar :size="32">
            <img :src="thumbUrl(userStore.avatar, 128)" :alt="userStore.name" />
          </a-avatar>
          <span class="header-right-bar__username">{{ userStore.name }}</span>
          <icon-down />
        </a-row>

        <template #content>
          <a-doption v-for="item in USER_MENUS" :key="item.key" @click="item.onClick">
            <template #icon>
              <GiIconBox :color="item.iconColor">
                <component :is="item.icon" />
              </GiIconBox>
            </template>
            <span>{{ item.label }}</span>
          </a-doption>
          <a-divider :margin="0" />
          <a-doption @click="handleLogout">
            <template #icon>
              <GiIconBox color="warning">
                <icon-export />
              </GiIconBox>
            </template>
            <span>退出登录</span>
          </a-doption>
        </template>
      </a-dropdown>
    </a-space>
  </a-row>
</template>

<script setup lang="ts">
import { Drawer, Modal } from '@arco-design/web-vue'
import { IconUser } from '@arco-design/web-vue/es/icon'
import { useFullscreen } from '@vueuse/core'
import { computed } from 'vue'
import { useBreakpoint } from '@/hooks'
import { useUserStore, useWsStore } from '@/stores'
import { thumbUrl } from '@/utils/thumb'
import ChatDrawer from './ChatDrawer.vue'
import SettingDrawerPanel from './SettingDrawerPanel.vue'

/** 组件名称 */
defineOptions({ name: 'HeaderRight' })

/** 路由实例 */
const router = useRouter()

/** 状态管理 */
const userStore = useUserStore()
const wsStore = useWsStore()

/** 响应式断点 */
const { breakpoint } = useBreakpoint()

/** 是否为移动端 */
const isMobile = computed(() => ['xs', 'sm'].includes(breakpoint.value))

/** 全屏控制 */
const { isFullscreen, toggle } = useFullscreen()

/** 用户菜单配置 */
const USER_MENUS = [
  {
    key: 'user',
    label: '个人中心',
    icon: IconUser,
    iconColor: 'primary',
    onClick: () => router.push('/profile/user')
  }
]

/** 打开设置抽屉 */
const handleOpenSettings = () => {
  Drawer.open({
    title: '项目配置',
    width: 300,
    footer: false,
    content: () => h(SettingDrawerPanel)
  })
}

/** 聊天抽屉 */
const chatVisible = ref(false)

/** 打开聊天 */
const handleOpenChat = () => {
  if (!wsStore.isConnected && userStore.token) {
    wsStore.connect()
  }
  chatVisible.value = true
}

// 页面加载时在已连接的前提下拉取会话列表（连接由 App.vue 统一处理）
onMounted(() => {
  const tryGetSessions = () => {
    if (wsStore.isConnected) {
      wsStore.getSessions()
    } else {
      setTimeout(tryGetSessions, 300)
    }
  }
  if (wsStore.chatSessions.length === 0) {
    tryGetSessions()
  }
})

/** 处理退出登录 */
const handleLogout = () => {
  Modal.warning({
    title: '提示',
    content: '确认退出登录？',
    hideCancel: false,
    closable: true,
    onBeforeOk: async () => {
      try {
        wsStore.disconnect()
        await wsStore.clearChatCache()
        await userStore.logout()
        router.replace('/login')
        return true
      } catch {
        console.error('退出登录失败')
        return false
      }
    }
  })
}
</script>

<style lang="scss" scoped>
.arco-dropdown-open .arco-icon-down {
  transform: rotate(180deg);
}

.header-right-bar {
  &__user {
    color: var(--color-text-1);
    cursor: pointer;
  }

  &__username {
    margin-left: 10px;
    white-space: nowrap;

    .arco-icon-down {
      margin-left: 2px;
      transition: all 0.3s;
    }
  }
}
</style>
