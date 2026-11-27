<template>
  <div class="panel-content">
    <div class="section-title">基本信息</div>
    <a-form
      :model="form"
      :layout="isMobile ? 'vertical' : 'horizontal'"
      :label-col="isMobile ? undefined : { md: 4, sm: 6 }"
      :wrapper-col="isMobile ? undefined : { md: 16, sm: 18 }"
      size="large"
      class="elegant-form"
    >
      <a-form-item label="我的昵称" field="nickname">
        <a-input v-model="form.nickname" placeholder="请输入昵称" allow-clear>
          <template #prefix><IconUser /></template>
        </a-input>
      </a-form-item>
      <a-form-item label="邀请号码" field="inviteCode">
        <a-input v-model="form.inviteCode" placeholder="请输入邀请码" allow-clear>
          <template #prefix><IconLink /></template>
        </a-input>
      </a-form-item>
      <a-form-item label="邀请等级" field="inviteLevel">
        <a-input v-model="form.inviteLevel" placeholder="请输入邀请等级" allow-clear>
          <template #prefix><IconStar /></template>
        </a-input>
      </a-form-item>
      <a-form-item label="代理公告" field="bio">
        <a-textarea
          v-model="form.bio"
          placeholder="设置下级公告"
          :max-length="200"
          show-word-limit
          :auto-size="{ minRows: 4, maxRows: 6 }"
        />
      </a-form-item>
      <a-form-item label="推送地址" field="pushToken">
        <a-input v-model="form.pushToken" placeholder="请输入推送token" allow-clear>
          <template #prefix><IconLink /></template>
        </a-input>
        <template #extra>
          <a-popover trigger="click" position="bl" :content-style="{ maxWidth: '300px' }">
            <a-link :hoverable="false" style="font-size: 13px;">
              <template #icon><IconQuestionCircle /></template>
              如何获取推送地址？
            </a-link>
            <template #content>
              <a-space direction="vertical" align="center" :size="8" style="width: 100%; text-align: center;">
                <a-image
                  :src="pushQrcodeUrl"
                  alt="推送服务公众号二维码"
                  :width="150"
                  :height="150"
                  fit="cover"
                  style="border-radius: 6px;"
                />
                <div style="line-height: 1.7; color: var(--color-text-1); text-align: left;">
                  微信扫码关注公众号，公众号将发送你的专属推送地址：
                  <a-typography-text code style="word-break: break-all;">https://push.showdoc.com.cn/server/api/push/XXXXXXX</a-typography-text>
                  复制填入上方输入框并保存，即可接收登录提醒、密码找回验证码等通知。
                </div>
              </a-space>
            </template>
          </a-popover>
        </template>
      </a-form-item>
      <a-form-item>
        <a-button type="primary" size="large" :loading="saving" class="submit-btn" @click="emit('save')">
          保存修改
        </a-button>
      </a-form-item>
    </a-form>
  </div>
</template>

<script setup lang="ts">
import { IconLink, IconQuestionCircle, IconStar, IconUser } from '@arco-design/web-vue/es/icon'

interface Props {
  form: {
    nickname: string
    inviteCode: string
    inviteLevel: string
    bio: string
    pushToken: string
  }
  isMobile: boolean
  saving: boolean
  pushQrcodeUrl: string
}

defineProps<Props>()

const emit = defineEmits<{
  save: []
}>()
</script>

<style scoped>
.panel-content {
  padding: 24px;
}

.section-title {
  margin-bottom: 24px;
  font-size: 16px;
  font-weight: 600;
  color: var(--color-text-1);
}

.submit-btn {
  min-width: 120px;
}

@media screen and (width <= 768px) {
  .panel-content {
    padding: 16px;
  }
}
</style>
