<script setup lang="ts">
import { computed } from 'vue'
import { useDictStore } from '@/stores'
import { thumbUrl } from '@/utils/thumb'
import LoginBg from '@/views/login/components/LoginBg/index.vue'

defineOptions({ name: 'AuthLayout' })

const dictStore = useDictStore()
const logoUrl = computed(() => String(dictStore.getDictOptions('logo')[0]?.value || '/uploads/favicon.png'))
const siteName = computed(() => {
  const option = dictStore.getDictOptions('sitename')[0]
  return String(option?.label || option?.value || 'Admin Pro')
})
</script>

<template>
  <div class="auth-layout">
    <header class="auth-header">
      <div class="auth-header__brand">
        <img class="site-logo" :src="thumbUrl(logoUrl, 128)" :alt="siteName" width="36" height="36" />
        <span class="site-name">{{ siteName }}</span>
      </div>
      <div class="auth-header__right"><GiThemeBtn /></div>
    </header>
    <slot />
    <LoginBg />
  </div>
</template>

<style lang="scss" scoped>
.auth-layout {
  height: 100%;
  background-color: var(--color-bg-5);

  :deep(.login-bg) {
    pointer-events: none;
  }
}

.auth-header {
  position: absolute;
  top: 18px;
  right: 24px;
  left: 24px;
  display: flex;
  align-items: center;
  justify-content: space-between;

  &__brand {
    display: flex;
    align-items: center;
  }

  .site-logo {
    width: 36px;
    height: 36px;
    margin-right: 8px;
    border-radius: 6px;
  }

  .site-name {
    font-size: 18px;
    font-weight: 600;
    color: var(--color-text-1);
  }
}

body:not([arco-theme='dark']) .auth-layout {
  :deep(.login-card),
  :deep(.register-card),
  :deep(.recovery-card) {
    box-shadow: none;
  }

  :deep(.login-card),
  :deep(.register-card) {
    outline: 1px solid var(--color-border-2);
    outline-offset: -1px;
  }
}
</style>
