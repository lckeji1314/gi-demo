<template>
  <div class="panel-content">
    <div class="section-title">账户安全</div>
    <div class="security-list">
      <div class="security-item">
        <div class="sec-icon sec-icon-pwd"><IconLock /></div>
        <div class="sec-content">
          <div class="sec-title">登录密码</div>
          <div class="sec-desc">用于登录和敏感操作确认。</div>
        </div>
        <div class="sec-action">
          <a-button type="outline" @click="emit('change-password')">修改密码</a-button>
        </div>
      </div>
      <div class="security-item">
        <div class="sec-icon sec-icon-account"><IconEdit /></div>
        <div class="sec-content">
          <div class="sec-title">账号修改</div>
          <div class="sec-desc">变更登录名时需要再次确认身份。</div>
        </div>
        <div class="sec-action">
          <a-button type="outline" @click="emit('change-username')">修改账号</a-button>
        </div>
      </div>
      <div class="security-item">
        <div class="sec-icon sec-icon-safe"><IconSafe /></div>
        <div class="sec-content">
          <div class="sec-title">
            双重验证 (2FA)
            <a-tag :color="twoFactorAuth ? 'green' : 'gray'" size="small" class="square-tag" style="margin-left: 8px;">
              {{ twoFactorAuth ? '已绑定' : '未绑定' }}
            </a-tag>
          </div>
          <div class="sec-desc">使用身份验证器动态码保护账户。</div>
        </div>
        <div class="sec-action">
          <a-button v-if="twoFactorAuth" status="danger" @click="emit('disable-2fa')">解除绑定</a-button>
          <a-button v-else type="primary" @click="emit('setup-2fa')">立即绑定</a-button>
        </div>
      </div>
      <div class="security-item passkey-security-item">
        <div class="sec-icon sec-icon-passkey"><IconSafe /></div>
        <div class="sec-content">
          <div class="sec-title">
            通行密钥
            <a-tag :color="passkeyCount ? 'green' : 'gray'" size="small" class="square-tag">
              {{ passkeyCount ? `${passkeyCount} 个已绑定` : '未绑定' }}
            </a-tag>
          </div>
          <div v-if="latestPasskeyInfo" class="sec-desc passkey-summary-line">
            <span>{{ latestPasskeyInfo.deviceName }}</span>
            <span>最近使用：{{ latestPasskeyInfo.lastUsed }}</span>
          </div>
          <div v-else class="sec-desc">使用设备指纹、面容或 PIN 一键登录。</div>
        </div>
        <div class="sec-action">
          <a-button v-if="passkeyCount" type="outline" @click="emit('manage-passkeys')">管理</a-button>
          <a-button v-else type="primary" :loading="passkeyLoading" :disabled="!passkeySupported" @click="emit('bind-passkey')">立即绑定</a-button>
        </div>
      </div>
      <div class="security-item device-security-item">
        <div class="sec-icon sec-icon-device"><IconWifi /></div>
        <div class="sec-content">
          <div class="sec-title">
            登录设备
            <a-tag :color="deviceCount ? 'green' : 'gray'" size="small" class="square-tag">
              {{ deviceCount ? `${deviceCount} 台在线` : '仅本机' }}
            </a-tag>
          </div>
          <div class="sec-desc">查看账号在哪些设备上登录，并可退出其它设备。</div>
        </div>
        <div class="sec-action">
          <a-button type="outline" :loading="deviceLoading" @click="emit('manage-devices')">管理设备</a-button>
        </div>
      </div>
    </div>

    <div class="section-title">安全场景验证</div>
    <a-form :model="settings" layout="vertical" class="elegant-form">
      <a-grid :cols="{ xs: 1, sm: 2, md: 4 }" :col-gap="24" :row-gap="16">
        <a-grid-item>
          <a-form-item label="登录验证">
            <a-space>
              <a-switch v-model="settings.loginVerify" disabled />
              <span class="sub-text">强制开启</span>
            </a-space>
          </a-form-item>
        </a-grid-item>
        <a-grid-item>
          <a-form-item label="修改密码验证">
            <a-switch v-model="settings.changePasswordVerify" />
          </a-form-item>
        </a-grid-item>
        <a-grid-item>
          <a-form-item label="修改KEY验证">
            <a-switch v-model="settings.changeApiKeyVerify" />
          </a-form-item>
        </a-grid-item>
        <a-grid-item>
          <a-form-item label="修改IP验证">
            <a-switch v-model="settings.changeIpVerify" />
          </a-form-item>
        </a-grid-item>
      </a-grid>
      <div class="form-actions-left">
        <a-button type="primary" size="large" class="submit-btn" @click="emit('save-settings')">保存安全设置</a-button>
      </div>
    </a-form>
  </div>
</template>

<script setup lang="ts">
import { IconEdit, IconLock, IconSafe, IconWifi } from '@arco-design/web-vue/es/icon'

interface Props {
  twoFactorAuth: boolean
  passkeyCount: number
  passkeySupported: boolean
  passkeyLoading: boolean
  deviceCount: number
  deviceLoading: boolean
  latestPasskeyInfo?: {
    deviceName: string
    lastUsed: string
  }
  settings: {
    loginVerify: boolean
    changePasswordVerify: boolean
    changeApiKeyVerify: boolean
    changeIpVerify: boolean
  }
}

defineProps<Props>()

const emit = defineEmits<{
  'change-password': []
  'change-username': []
  'setup-2fa': []
  'disable-2fa': []
  'manage-passkeys': []
  'bind-passkey': []
  'manage-devices': []
  'save-settings': []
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

.section-title:not(:first-child) {
  margin-top: 32px;
}

.security-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.security-item {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 16px;
  background: var(--color-fill-1);
  border-radius: 8px;
  transition: background-color 0.2s;
}

.security-item:hover {
  background: var(--color-fill-2);
}

.sec-icon {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 48px;
  height: 48px;
  font-size: 24px;
  border-radius: 8px;
}

.sec-icon-pwd {
  color: rgb(var(--arcoblue-6));
  background: rgb(var(--arcoblue-1));
}

.sec-icon-account {
  color: rgb(var(--green-6));
  background: rgb(var(--green-1));
}

.sec-icon-safe {
  color: rgb(var(--orange-6));
  background: rgb(var(--orange-1));
}

.sec-icon-passkey {
  color: rgb(var(--purple-6));
  background: rgb(var(--purple-1));
}

.sec-icon-device {
  color: rgb(var(--arcoblue-6));
  background: rgb(var(--arcoblue-1));
}

.sec-content {
  flex: 1;
  min-width: 0;
}

.sec-title {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 4px;
  font-size: 15px;
  font-weight: 500;
  color: var(--color-text-1);
}

.sec-desc {
  font-size: 13px;
  color: var(--color-text-3);
}

.passkey-summary-line {
  display: flex;
  gap: 12px;
  align-items: center;
}

.sec-action {
  flex-shrink: 0;
}

.form-actions-left {
  margin-top: 24px;
}

.submit-btn {
  min-width: 120px;
}

.sub-text {
  font-size: 13px;
  color: var(--color-text-3);
}

@media screen and (width <= 768px) {
  .panel-content {
    padding: 16px;
  }

  .security-item {
    flex-direction: column;
    gap: 12px;
    align-items: stretch;
  }

  .sec-action {
    width: 100%;
  }

  .sec-action .arco-btn {
    width: 100%;
  }

  .passkey-summary-line {
    flex-direction: column;
    gap: 4px;
    align-items: flex-start;
  }
}
</style>
