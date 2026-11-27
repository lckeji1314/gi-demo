<template>
  <div class="profile-page-wrapper">
    <GiPageLayout :size="isMobile ? '0px' : '300px'" margin :collapsed="isMobile">
      <template #left>
        <aside class="aside-container">
          <div class="profile-overview">
            <a-tooltip content="点击更换头像">
              <a-avatar :size="88" class="profile-avatar" :trigger-icon-style="avatarTriggerStyle" @click="triggerAvatarUpload">
                <img v-if="avatarSrc" :src="avatarSrc" :alt="userInfo.name || '用户头像'" />
                <span v-else-if="avatarFallbackChar">{{ avatarFallbackChar }}</span>
                <IconUser v-else />
                <template #trigger-icon>
                  <a-spin v-if="uploadingAvatar" :size="14" />
                  <IconCamera v-else />
                </template>
              </a-avatar>
            </a-tooltip>
            <div class="profile-name">{{ userInfo.name || '未设置昵称' }}</div>
            <a-space size="small" class="profile-tags">
              <a-tag :color="roleTagColor" size="small" class="square-tag">
                {{ roleName }}
              </a-tag>
              <span class="uid-text">UID {{ userInfo.id > 0 ? userInfo.id : '--' }}</span>
            </a-space>
          </div>

          <div class="aside-divider"></div>

          <div class="info-block">
            <div class="info-block-title">我的资产</div>
            <div class="balance-amount">
              <span class="currency">¥</span>
              <span class="value">{{ balanceDisplay }}</span>
            </div>
          </div>

          <div class="info-block">
            <div class="info-block-title">账号信息</div>
            <div class="info-list">
              <div class="info-item">
                <span class="label">登录账号</span>
                <a-typography-text class="value mono" :ellipsis="{ css: true, showTooltip: true }">{{ userInfo.username || '--' }}</a-typography-text>
              </div>
              <div class="info-item">
                <span class="label">账号等级</span>
                <span class="value"><a-tag color="purple" size="small" class="square-tag">V{{ userInfo.level || 0 }}</a-tag></span>
              </div>
              <div class="info-item">
                <span class="label">操作 IP</span>
                <a-tooltip :content="userInfo.lastOperationIP || '--'" :trigger="['hover', 'focus', 'click']" position="top" :content-style="{ overflowWrap: 'anywhere' }">
                  <span class="value ip-tooltip text-ellipsis" tabindex="0">{{ userInfo.lastOperationIP || '--' }}</span>
                </a-tooltip>
              </div>
              <div class="info-item">
                <span class="label">上次操作</span>
                <a-typography-text class="value" :ellipsis="{ css: true, showTooltip: true }">{{ userInfo.lastOperationTime || '--' }}</a-typography-text>
              </div>
            </div>
          </div>
        </aside>
      </template>

      <div class="main-container">
        <div v-if="isMobile" class="mobile-header">
          <a-avatar :size="56" class="mobile-avatar" :trigger-icon-style="avatarTriggerStyle" @click="triggerAvatarUpload">
            <img v-if="avatarSrc" :src="avatarSrc" :alt="userInfo.name || '用户头像'" />
            <span v-else-if="avatarFallbackChar">{{ avatarFallbackChar }}</span>
            <IconUser v-else />
            <template #trigger-icon>
              <a-spin v-if="uploadingAvatar" :size="12" />
              <IconCamera v-else />
            </template>
          </a-avatar>
          <div class="mobile-user-info">
            <div class="mobile-name">{{ userInfo.name || '未设置昵称' }}</div>
            <a-space size="mini">
              <a-tag :color="roleTagColor" size="small" class="square-tag">
                {{ roleName }}
              </a-tag>
              <span class="mobile-uid">UID {{ userInfo.id > 0 ? userInfo.id : '--' }}</span>
            </a-space>
          </div>
        </div>

        <div v-if="isMobile" class="mobile-metrics">
          <div class="mobile-metric">
            <span>余额</span>
            <strong>¥{{ balanceDisplay }}</strong>
          </div>
          <div class="mobile-metric">
            <span>等级</span>
            <strong>V{{ userInfo.level || 0 }}</strong>
          </div>
          <div class="mobile-metric">
            <span>2FA</span>
            <strong>{{ userInfo.twoFactorAuth ? '已绑定' : '未绑定' }}</strong>
          </div>
        </div>

        <div v-if="isMobile" class="mobile-facts">
          <div class="mobile-fact">
            <span class="mobile-fact__label">登录账号</span>
            <span class="mobile-fact__value text-ellipsis">{{ userInfo.username || '--' }}</span>
          </div>
          <div class="mobile-fact">
            <span class="mobile-fact__label">操作 IP</span>
            <a-tooltip :content="userInfo.lastOperationIP || '--'" :trigger="['hover', 'focus', 'click']" position="top" :content-style="{ overflowWrap: 'anywhere' }">
              <span class="mobile-fact__value ip-tooltip text-ellipsis" tabindex="0">{{ userInfo.lastOperationIP || '--' }}</span>
            </a-tooltip>
          </div>
          <div class="mobile-fact">
            <span class="mobile-fact__label">上次操作</span>
            <span class="mobile-fact__value text-ellipsis">{{ userInfo.lastOperationTime || '--' }}</span>
          </div>
        </div>

        <div ref="tabsContainerRef" class="tabs-container">
          <a-tabs v-model:active-key="activeTab" v-mobile-tabs class="gi-mobile-tabs" size="large" animation type="line" :scroll-position="isMobile ? 'center' : 'auto'">
            <a-tab-pane key="profile" title="个人资料">
              <ProfileTab
                :form="profileForm"
                :is-mobile="isMobile"
                :saving="savingProfile"
                :push-qrcode-url="pushQrcodeUrl"
                @save="saveProfile"
              />
            </a-tab-pane>

            <a-tab-pane key="security" title="安全设置">
              <SecurityTab
                :two-factor-auth="userInfo.twoFactorAuth"
                :passkey-count="passkeys.length"
                :passkey-supported="passkeySupported"
                :passkey-loading="passkeyRegisterLoading"
                :latest-passkey-info="latestPasskey ? { deviceName: displayPasskeyDeviceName(latestPasskey.deviceName), lastUsed: formatPasskeyTime(latestPasskey.lastUsedAt, '尚未使用') } : undefined"
                :device-count="sessions.length"
                :device-loading="sessionsLoading"
                :settings="securitySettings"
                @change-password="showPasswordModal = true"
                @change-username="showUsernameModal = true"
                @setup-2fa="showSetup2FAModal = true"
                @disable-2fa="showDisable2FAModal = true"
                @manage-passkeys="showPasskeyManager = true"
                @bind-passkey="openPasskeyBindModal"
                @manage-devices="openDeviceManager"
                @save-settings="saveSecuritySettings"
              />
            </a-tab-pane>

            <a-tab-pane key="api" title="API管理">
              <ApiTab
                :base-url="apiConfig.baseUrl"
                v-model:ip-address="userInfo.ipAddress"
                :key-status="userInfo.keyStatus"
                :is-mobile="isMobile"
                @copy-url="copyApiUrl"
                @save-whitelist="saveIpWhitelist"
                @regenerate-key="regenerateKey"
                @toggle-key="toggleKeyStatus"
              />
            </a-tab-pane>

            <a-tab-pane key="notice" title="消息订阅">
              <NoticeTab
                :notice-types="noticeTypes"
                @save="saveNoticeSettings"
              />
            </a-tab-pane>

            <a-tab-pane key="agentRecharge" title="代理充值">
              <AgentRechargeTab
                :form="agentRechargeForm"
                :is-mobile="isMobile"
                :saving="savingAgentRecharge"
                @save="saveAgentRechargeConfig"
              >
                <template #bonus-rules>
                  <a-collapse :default-active-key="['weekday', 'date', 'normal']" expand-icon-position="right" class="agent-rule-collapse">
                    <a-collapse-item key="weekday">
                      <template #header>
                        <div class="agent-collapse-header">
                          <a-switch v-model="agentRechargeForm.bonus.weekdaySwitch" size="small" @click.stop />
                          <span>星期赠送规则</span>
                          <a-tag color="red" size="small">高优先级</a-tag>
                        </div>
                      </template>
                      <template v-if="agentRechargeForm.bonus.weekdaySwitch">
                        <a-form-item label="生效星期" :label-col="isMobile ? undefined : { span: 0 }" :wrapper-col="isMobile ? undefined : { span: 24 }">
                          <a-checkbox-group v-model="agentRechargeForm.bonus.weekdays" :options="weekdayOptions" />
                        </a-form-item>
                        <div class="agent-rule-list">
                          <TransitionGroup name="list">
                            <div v-for="(item, index) in agentRechargeForm.bonus.weekdayRules" :key="`agent-wk-${index}`" class="agent-rule-row">
                              <a-grid :cols="{ xs: 1, sm: 2, md: 3 }" :col-gap="16" :row-gap="16" class="agent-rule-fields">
                                <a-grid-item>
                                  <a-input-number v-model="item.amount" placeholder="充值金额" hide-button>
                                    <template #prefix>满</template>
                                  </a-input-number>
                                </a-grid-item>
                                <a-grid-item>
                                  <a-input-number v-model="item.ratio" :step="0.01" placeholder="例如1.25" hide-button>
                                    <template #prefix>比例</template>
                                  </a-input-number>
                                </a-grid-item>
                                <a-grid-item><a-input v-model="item.desc" placeholder="规则说明" allow-clear /></a-grid-item>
                              </a-grid>
                              <a-button type="text" status="danger" shape="circle" @click="removeAgentRule('weekdayRules', index)">
                                <IconDelete />
                              </a-button>
                            </div>
                          </TransitionGroup>
                          <a-button type="dashed" long class="agent-add-btn" @click="addAgentRule('weekdayRules')">
                            <template #icon><IconPlus /></template>新增星期赠送规则
                          </a-button>
                        </div>
                      </template>
                      <a-empty v-else description="已关闭" />
                    </a-collapse-item>

                    <a-collapse-item key="date">
                      <template #header>
                        <div class="agent-collapse-header">
                          <a-switch v-model="agentRechargeForm.bonus.dateSwitch" size="small" @click.stop />
                          <span>日期范围赠送规则</span>
                          <a-tag color="red" size="small">高优先级</a-tag>
                        </div>
                      </template>
                      <template v-if="agentRechargeForm.bonus.dateSwitch">
                        <div class="agent-rule-list">
                          <TransitionGroup name="list">
                            <div v-for="(item, index) in agentRechargeForm.bonus.dateRules" :key="`agent-dt-${index}`" class="agent-rule-row">
                              <a-grid :cols="{ xs: 1, sm: 2, md: 5 }" :col-gap="16" :row-gap="16" class="agent-rule-fields">
                                <a-grid-item><a-date-picker v-model="item.startDate" placeholder="开始日期" style="width: 100%" /></a-grid-item>
                                <a-grid-item><a-date-picker v-model="item.endDate" placeholder="结束日期" style="width: 100%" /></a-grid-item>
                                <a-grid-item>
                                  <a-input-number v-model="item.amount" placeholder="金额" hide-button>
                                    <template #prefix>满</template>
                                  </a-input-number>
                                </a-grid-item>
                                <a-grid-item>
                                  <a-input-number v-model="item.ratio" :step="0.01" placeholder="例1.25" hide-button>
                                    <template #prefix>比例</template>
                                  </a-input-number>
                                </a-grid-item>
                                <a-grid-item><a-input v-model="item.desc" placeholder="说明" allow-clear /></a-grid-item>
                              </a-grid>
                              <a-button type="text" status="danger" shape="circle" @click="removeAgentRule('dateRules', index)">
                                <IconDelete />
                              </a-button>
                            </div>
                          </TransitionGroup>
                          <a-button type="dashed" long class="agent-add-btn" @click="addAgentRule('dateRules')">
                            <template #icon><IconPlus /></template>新增日期赠送规则
                          </a-button>
                        </div>
                      </template>
                      <a-empty v-else description="已关闭" />
                    </a-collapse-item>

                    <a-collapse-item key="normal">
                      <template #header>
                        <div class="agent-collapse-header">
                          <span>平时赠送规则</span>
                          <a-tag color="gray" size="small">低优先级</a-tag>
                        </div>
                      </template>
                      <div class="agent-rule-list">
                        <TransitionGroup name="list">
                          <div v-for="(item, index) in agentRechargeForm.bonus.normalRules" :key="`agent-nm-${index}`" class="agent-rule-row">
                            <a-grid :cols="{ xs: 1, sm: 2, md: 4 }" :col-gap="16" :row-gap="16" class="agent-rule-fields">
                              <a-grid-item>
                                <a-input-number v-model="item.minAmount" placeholder="最低金额" hide-button>
                                  <template #prefix>最低</template>
                                </a-input-number>
                              </a-grid-item>
                              <a-grid-item>
                                <a-input-number v-model="item.maxAmount" placeholder="最高金额" hide-button>
                                  <template #prefix>最高</template>
                                </a-input-number>
                              </a-grid-item>
                              <a-grid-item>
                                <a-input-number v-model="item.ratio" :step="0.01" placeholder="例1.1" hide-button>
                                  <template #prefix>比例</template>
                                </a-input-number>
                              </a-grid-item>
                              <a-grid-item><a-input v-model="item.desc" placeholder="规则说明" allow-clear /></a-grid-item>
                            </a-grid>
                            <a-button type="text" status="danger" shape="circle" @click="removeAgentRule('normalRules', index)">
                              <IconDelete />
                            </a-button>
                          </div>
                        </TransitionGroup>
                        <a-button type="dashed" long class="agent-add-btn" @click="addAgentRule('normalRules')">
                          <template #icon><IconPlus /></template>新增平时赠送规则
                        </a-button>
                      </div>
                    </a-collapse-item>
                  </a-collapse>
                </template>
              </AgentRechargeTab>
            </a-tab-pane>

            <a-tab-pane key="images" title="图片管理">
              <ImageGalleryPanel />
            </a-tab-pane>
          </a-tabs>
        </div>
      </div>
    </GiPageLayout>

    <ChangePasswordModal v-model:visible="showPasswordModal" @success="handlePasswordSuccess" @require-2fa="openVerify2FA('changePassword', async () => { await handlePasswordSuccess() })" />
    <ChangeUsernameModal v-model:visible="showUsernameModal" :current-username="userInfo.username" @success="handleUsernameSuccess" @require-2fa="openVerify2FA('changeUsername', async () => { await handleUsernameSuccess() })" />
    <Setup2FAModal v-model:visible="showSetup2FAModal" @success="fetchUserProfile" />
    <Disable2FAModal v-model:visible="showDisable2FAModal" @success="fetchUserProfile" />
    <DockKeyModal :visible="!!tempDockKey" :dock-uid="tempDockUid" :dock-key="tempDockKey" @close="closeDockKeyModal" />
    <Verify2FAModal v-model:visible="showVerify2FAModal" :title="verify2FATitle" :action="verify2FAAction" @success="handleVerify2FASuccess" />

    <PasskeyManagerModal
      v-model:visible="showPasskeyManager"
      :passkeys="passkeys"
      :current-device-name="currentPasskeyDeviceName"
      :supported="passkeySupported"
      :adding="passkeyRegisterLoading"
      :revoking-id="passkeyRevokingId"
      @add="openPasskeyBindModal"
      @rename="openPasskeyRenameModal"
      @revoke="removePasskey"
    />

    <DeviceManagerModal
      v-model:visible="showDeviceManager"
      :sessions="sessions"
      :loading="sessionsLoading"
      :revoking-id="sessionRevokingId"
      :revoking-others="sessionRevokingOthers"
      @revoke="removeSession"
      @revoke-others="removeOtherSessions"
    />

    <PasskeyNameModal
      v-model:visible="showPasskeyNameModal"
      :mode="passkeyNameMode"
      :initial-name="passkeyNameInitial"
      :loading="passkeyNameLoading"
      @confirm="confirmPasskeyName"
    />

    <input ref="avatarInputRef" type="file" accept="image/*" style="display: none" @change="handleAvatarChange" />
  </div>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import {
  IconCamera,
  IconCopy,
  IconDelete,
  IconEdit,
  IconLink,
  IconLock,
  IconPlus,
  IconQuestionCircle,
  IconSafe,
  IconStar,
  IconUser
} from '@arco-design/web-vue/es/icon'
import { useMediaQuery } from '@vueuse/core'
import dayjs from 'dayjs'
import { computed, defineAsyncComponent, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import type { DeviceSession, PasskeyItem } from '@/apis/user'
import { uploadAvatar } from '@/apis/file'
import { useUserStore } from '@/stores'
import { getPasskeyDeviceName, isPasskeySupported, registerPasskey } from '@/utils/passkey'
import { thumbUrl } from '@/utils/thumb'
import {
  getPasskeyRegisterOptions,
  getPasskeyStatus,
  getUserProfile,
  listPasskeys,
  listSessions,
  renamePasskey,
  revokeOtherSessions,
  revokePasskey,
  revokeSession,
  toggleKey,
  updateIpWhitelist,
  updateProfile,
  verifyPasskeyRegistration
} from './api'

defineOptions({ name: 'ProfileUser' })

// 子组件按需加载
const ChangePasswordModal = defineAsyncComponent(() => import('./components/ChangePasswordModal.vue'))
const ChangeUsernameModal = defineAsyncComponent(() => import('./components/ChangeUsernameModal.vue'))
const Setup2FAModal = defineAsyncComponent(() => import('./components/Setup2FAModal.vue'))
const Disable2FAModal = defineAsyncComponent(() => import('./components/Disable2FAModal.vue'))
const DockKeyModal = defineAsyncComponent(() => import('./components/DockKeyModal.vue'))
const Verify2FAModal = defineAsyncComponent(() => import('./components/Verify2FAModal.vue'))
const PasskeyManagerModal = defineAsyncComponent(() => import('./components/PasskeyManagerModal.vue'))
const PasskeyNameModal = defineAsyncComponent(() => import('./components/PasskeyNameModal.vue'))
const DeviceManagerModal = defineAsyncComponent(() => import('./components/DeviceManagerModal.vue'))
const ImageGalleryPanel = defineAsyncComponent(() => import('./components/ImageGalleryPanel.vue'))

// Tab 组件
const ProfileTab = defineAsyncComponent(() => import('./components/ProfileTab.vue'))
const SecurityTab = defineAsyncComponent(() => import('./components/SecurityTab.vue'))
const ApiTab = defineAsyncComponent(() => import('./components/ApiTab.vue'))
const NoticeTab = defineAsyncComponent(() => import('./components/NoticeTab.vue'))
const AgentRechargeTab = defineAsyncComponent(() => import('./components/AgentRechargeTab.vue'))

const userStore = useUserStore()
const router = useRouter()
const isMobile = useMediaQuery('(max-width: 768px)')

const defaultAvatar = ''
const activeTab = ref('profile')
const tabsContainerRef = ref<HTMLElement>()

type AgentRuleType = 'weekdayRules' | 'dateRules' | 'normalRules'

interface AgentThresholdRule {
  amount: number
  ratio: number
  desc: string
}

interface AgentDateRule extends AgentThresholdRule {
  startDate: string
  endDate: string
}

interface AgentNormalRule {
  minAmount: number
  maxAmount: number
  ratio: number
  desc: string
}

interface AgentRechargeConfig {
  enabled: boolean
  epayPid: string
  epayApi: string
  epayKey: string
  payMin: number
  payMethods: {
    qq: boolean
    wechat: boolean
    alipay: boolean
  }
  bonus: {
    weekdaySwitch: boolean
    weekdays: string[]
    weekdayRules: AgentThresholdRule[]
    dateSwitch: boolean
    dateRules: AgentDateRule[]
    normalRules: AgentNormalRule[]
  }
}

interface KeyActionResult {
  keyStatus?: boolean
  requireVerify2FA?: boolean
  dockUid?: string
  dockKey?: string
}

const userInfo = ref({
  id: 0,
  username: '',
  name: '',
  avatar: '',
  balance: '0',
  level: '',
  ipAddress: '',
  roles: [] as string[],
  lastOperationTime: '',
  lastOperationIP: '',
  inviteCode: '',
  inviteLevel: '',
  bio: '',
  pushToken: '',
  twoFactorAuth: false,
  keyStatus: false
})

const balanceDisplay = computed(() => Number(userInfo.value.balance || 0).toFixed(2))

// 头像展示：无图时用昵称首字兜底，避免空白圈让人以为这里没有功能
const avatarSrc = computed(() => thumbUrl(userStore.avatar, 128))
const avatarFallbackChar = computed(() => (userInfo.value.name || '').trim().charAt(0))

const profileForm = reactive({ nickname: '', inviteCode: '', inviteLevel: '', bio: '', pushToken: '' })

const defaultAgentRechargeConfig = (): AgentRechargeConfig => ({
  enabled: false,
  epayPid: '',
  epayApi: '',
  epayKey: '',
  payMin: 0,
  payMethods: {
    qq: false,
    wechat: false,
    alipay: false
  },
  bonus: {
    weekdaySwitch: false,
    weekdays: [],
    weekdayRules: [],
    dateSwitch: false,
    dateRules: [],
    normalRules: []
  }
})

const weekdayOptions = [
  { label: '周一', value: '1' },
  { label: '周二', value: '2' },
  { label: '周三', value: '3' },
  { label: '周四', value: '4' },
  { label: '周五', value: '5' },
  { label: '周六', value: '6' },
  { label: '周日', value: '7' }
]

const agentRechargeForm = reactive<AgentRechargeConfig>(defaultAgentRechargeConfig())

const securitySettings = reactive({
  twoFactorAuth: false,
  loginVerify: true,
  changePasswordVerify: true,
  changeApiKeyVerify: true,
  changeIpVerify: true
})

const passkeyBrowserSupported = ref(isPasskeySupported())
const passkeyServiceEnabled = ref(false)
const passkeySupported = computed(() => passkeyBrowserSupported.value && passkeyServiceEnabled.value)
const passkeyRegisterLoading = ref(false)
const passkeys = ref<PasskeyItem[]>([])
const showPasskeyManager = ref(false)
const showPasskeyNameModal = ref(false)
const passkeyNameMode = ref<'register' | 'rename'>('register')
const passkeyNameInitial = ref('')
const editingPasskey = ref<PasskeyItem | null>(null)
const passkeyRenameLoading = ref(false)
const passkeyRevokingId = ref<number | null>(null)
const currentPasskeyDeviceName = ref('我的设备（Chrome浏览器）')

// 登录设备/会话
const sessions = ref<DeviceSession[]>([])
const showDeviceManager = ref(false)
const sessionsLoading = ref(false)
const sessionRevokingId = ref<string | null>(null)
const sessionRevokingOthers = ref(false)

const passkeyNameLoading = computed(() => (
  passkeyNameMode.value === 'register' ? passkeyRegisterLoading.value : passkeyRenameLoading.value
))

const displayPasskeyDeviceName = (name?: string) => name?.trim() || '我的设备（Chrome浏览器）'

const formatPasskeyTime = (value?: string | null, emptyText = '--') => {
  if (!value) return emptyText
  const parsed = dayjs(value)
  return parsed.isValid() ? parsed.format('YYYY-MM-DD HH:mm:ss') : emptyText
}

const latestPasskey = computed<PasskeyItem | null>(() => {
  const usedPasskeys = passkeys.value.filter(item => !!item.lastUsedAt)
  const candidates = usedPasskeys.length ? usedPasskeys : passkeys.value
  return candidates.reduce<PasskeyItem | null>((latest, item) => {
    if (!latest) return item
    const itemTime = dayjs(item.lastUsedAt || item.createdAt).valueOf()
    const latestTime = dayjs(latest.lastUsedAt || latest.createdAt).valueOf()
    return itemTime > latestTime ? item : latest
  }, null)
})

const noticeTypes = reactive([
  { key: 'loginSuccess', title: '登录成功提醒', desc: '账号成功登录时发送通知', enabled: false },
  { key: 'loginWarning', title: '登录失败报警', desc: '账号登录失败时发送通知', enabled: false },
  { key: 'passwordChange', title: '账号密码修改', desc: '账号密码被修改时发送通知', enabled: false },
  { key: 'dailyReport', title: '业务每日日报', desc: '每日业务数据汇总报告', enabled: false },
  { key: 'refund', title: '订单退款到账', desc: '订单退款成功到账时发送通知', enabled: false },
  { key: 'workOrder', title: '工单进度提醒', desc: '工单状态变更时发送通知', enabled: false }
])

const apiConfig = reactive({ baseUrl: `${window.location.protocol}//${window.location.host}/api/v1` })

// 推送公众号二维码由后端远程获取并缓存，ticket 过期后后端自动换新
const pushQrcodeUrl = `${import.meta.env.VITE_API_PREFIX}/system/push-qrcode`

const boolValue = (value: unknown) => {
  if (typeof value === 'boolean') return value
  if (typeof value === 'number') return value === 1
  if (typeof value === 'string') return ['1', 'true', 'yes'].includes(value.trim().toLowerCase())
  return false
}

const numberValue = (value: unknown, fallback = 0) => {
  const n = Number(value)
  return Number.isFinite(n) ? n : fallback
}

function listValue<T>(value: unknown): T[] {
  return Array.isArray(value) ? value as T[] : []
}

const applyAgentRechargeConfig = (config?: Partial<AgentRechargeConfig>) => {
  const next = defaultAgentRechargeConfig()
  const source = (config || {}) as any
  const bonus = source.bonus || {}
  const payMethods = source.payMethods || {}

  next.enabled = boolValue(source.enabled ?? source.online_recharge_switch)
  next.epayPid = String(source.epayPid ?? source.epay_pid ?? '').trim()
  next.epayApi = String(source.epayApi ?? source.epay_api ?? source.epay_url ?? '').trim()
  next.epayKey = String(source.epayKey ?? source.epay_key ?? '').trim()
  next.payMin = numberValue(source.payMin ?? source.pay_min, 0)
  next.payMethods.qq = boolValue(payMethods.qq ?? source.is_qqpay)
  next.payMethods.wechat = boolValue(payMethods.wechat ?? source.is_wxpay)
  next.payMethods.alipay = boolValue(payMethods.alipay ?? source.is_alipay)
  next.bonus.weekdaySwitch = boolValue(bonus.weekdaySwitch ?? source.bonus_weekday_switch)
  next.bonus.weekdays = listValue<string>(bonus.weekdays ?? source.bonus_weekdays).map(String)
  next.bonus.weekdayRules = listValue<AgentThresholdRule>(bonus.weekdayRules ?? source.bonus_weekday_rules)
  next.bonus.dateSwitch = boolValue(bonus.dateSwitch ?? source.bonus_date_switch)
  next.bonus.dateRules = listValue<AgentDateRule>(bonus.dateRules ?? source.bonus_date_rules)
  next.bonus.normalRules = listValue<AgentNormalRule>(bonus.normalRules ?? source.bonus_normal_rules)

  agentRechargeForm.enabled = next.enabled
  agentRechargeForm.epayPid = next.epayPid
  agentRechargeForm.epayApi = next.epayApi
  agentRechargeForm.epayKey = next.epayKey
  agentRechargeForm.payMin = next.payMin
  Object.assign(agentRechargeForm.payMethods, next.payMethods)
  agentRechargeForm.bonus.weekdaySwitch = next.bonus.weekdaySwitch
  agentRechargeForm.bonus.weekdays = next.bonus.weekdays
  agentRechargeForm.bonus.weekdayRules = next.bonus.weekdayRules
  agentRechargeForm.bonus.dateSwitch = next.bonus.dateSwitch
  agentRechargeForm.bonus.dateRules = next.bonus.dateRules
  agentRechargeForm.bonus.normalRules = next.bonus.normalRules
}

const buildAgentRechargePayload = () => {
  const enabled = !!agentRechargeForm.enabled
  const payMin = numberValue(agentRechargeForm.payMin, 0)
  const payMethods = {
    qq: !!agentRechargeForm.payMethods.qq,
    wechat: !!agentRechargeForm.payMethods.wechat,
    alipay: !!agentRechargeForm.payMethods.alipay
  }
  const bonus = {
    weekdaySwitch: !!agentRechargeForm.bonus.weekdaySwitch,
    weekdays: [...agentRechargeForm.bonus.weekdays],
    weekdayRules: agentRechargeForm.bonus.weekdayRules.map((item) => ({
      amount: numberValue(item.amount, 0),
      ratio: numberValue(item.ratio, 0),
      desc: String(item.desc || '').trim()
    })),
    dateSwitch: !!agentRechargeForm.bonus.dateSwitch,
    dateRules: agentRechargeForm.bonus.dateRules.map((item) => ({
      startDate: String(item.startDate || ''),
      endDate: String(item.endDate || ''),
      amount: numberValue(item.amount, 0),
      ratio: numberValue(item.ratio, 0),
      desc: String(item.desc || '').trim()
    })),
    normalRules: agentRechargeForm.bonus.normalRules.map((item) => ({
      minAmount: numberValue(item.minAmount, 0),
      maxAmount: numberValue(item.maxAmount, 0),
      ratio: numberValue(item.ratio, 0),
      desc: String(item.desc || '').trim()
    }))
  }

  return {
    enabled,
    epayPid: agentRechargeForm.epayPid.trim(),
    epayApi: agentRechargeForm.epayApi.trim(),
    epayKey: agentRechargeForm.epayKey.trim(),
    payMin,
    payMethods,
    bonus,
    online_recharge_switch: enabled,
    epay_pid: agentRechargeForm.epayPid.trim(),
    epay_api: agentRechargeForm.epayApi.trim(),
    epay_key: agentRechargeForm.epayKey.trim(),
    pay_min: payMin,
    is_qqpay: payMethods.qq,
    is_wxpay: payMethods.wechat,
    is_alipay: payMethods.alipay,
    bonus_weekday_switch: bonus.weekdaySwitch,
    bonus_weekdays: bonus.weekdays,
    bonus_weekday_rules: bonus.weekdayRules,
    bonus_date_switch: bonus.dateSwitch,
    bonus_date_rules: bonus.dateRules,
    bonus_normal_rules: bonus.normalRules
  }
}

const syncActiveTabIntoView = () => {
  if (!isMobile.value || !tabsContainerRef.value) return

  void nextTick(() => {
    window.requestAnimationFrame(() => {
      const container = tabsContainerRef.value
      if (!container) return

      const activeTabEl = container.querySelector<HTMLElement>('.arco-tabs-tab-active')
      const scroller = container.querySelector<HTMLElement>('.arco-tabs-nav-tab')
      if (!activeTabEl || !scroller) return

      const activeRect = activeTabEl.getBoundingClientRect()
      const scrollerRect = scroller.getBoundingClientRect()
      const nextLeft = scroller.scrollLeft + activeRect.left - scrollerRect.left - (scrollerRect.width - activeRect.width) / 2

      scroller.scrollTo({ left: Math.max(nextLeft, 0), behavior: 'smooth' })
    })
  })
}

watch(activeTab, syncActiveTabIntoView)
watch(isMobile, (mobile) => {
  if (mobile) syncActiveTabIntoView()
})

// 弹窗状态
const showPasswordModal = ref(false)
const showUsernameModal = ref(false)
const showSetup2FAModal = ref(false)
const showDisable2FAModal = ref(false)
const showVerify2FAModal = ref(false)
const verify2FATitle = ref('')
const verify2FAAction = ref('')
let verify2FACallback: ((data?: KeyActionResult) => Promise<void>) | null = null

const tempDockKey = ref('')
const tempDockUid = ref('')

function showDockKey(data?: KeyActionResult) {
  if (!data?.dockKey) return
  tempDockUid.value = data.dockUid || ''
  tempDockKey.value = data.dockKey
}

// 头像上传
const avatarInputRef = ref<HTMLInputElement | null>(null)
const uploadingAvatar = ref(false)
// 相机角标：平时主题色实底白图标，明确传达"可编辑"；上传中换回浅底避免 spinner（固定主题色）在主题色底上隐形
const avatarTriggerStyle = computed(() =>
  uploadingAvatar.value
    ? { backgroundColor: 'var(--color-bg-1)' }
    : { color: '#fff', backgroundColor: 'rgb(var(--primary-6))' }
)
const triggerAvatarUpload = () => avatarInputRef.value?.click()

const handleAvatarChange = async (e: Event) => {
  const target = e.target as HTMLInputElement
  const file = target.files?.[0]
  if (!file) return
  if (file.size > 5 * 1024 * 1024) {
    Message.error('图片大小不能超过 5MB')
    target.value = ''
    return
  }
  uploadingAvatar.value = true
  try {
    const res = await uploadAvatar(file)
    const avatarUrl = res.data?.url || ''
    if (avatarUrl) {
      userStore.userInfo.avatar = avatarUrl
      userInfo.value.avatar = avatarUrl
    }
    Message.success('更换成功')
  } catch (error) {
    Message.error(error instanceof Error ? error.message : '头像上传失败')
  } finally {
    uploadingAvatar.value = false
    target.value = ''
  }
}

// 加载用户资料
const fetchUserProfile = async () => {
  try {
    const res = await getUserProfile()
    const data = res.data
    userInfo.value = {
      id: data.id || 0,
      username: data.username || '',
      name: data.name || '',
      avatar: data.avatar || defaultAvatar,
      balance: data.balance || '0',
      level: data.level || '0',
      ipAddress: data.ipAddress || '',
      roles: data.roles || [],
      lastOperationTime: data.lastOperationTime || '--',
      lastOperationIP: data.lastOperationIP || '--',
      inviteCode: data.inviteCode || '',
      inviteLevel: data.inviteLevel || '',
      bio: data.bio || '',
      pushToken: data.pushToken || '',
      twoFactorAuth: data.twoFactorAuth || false,
      keyStatus: data.keyStatus || false
    }
    profileForm.nickname = userInfo.value.name
    profileForm.inviteCode = userInfo.value.inviteCode
    profileForm.inviteLevel = userInfo.value.inviteLevel
    profileForm.bio = userInfo.value.bio
    profileForm.pushToken = userInfo.value.pushToken
    securitySettings.twoFactorAuth = userInfo.value.twoFactorAuth

    const securityData = data.securitySettings
    if (securityData) {
      securitySettings.loginVerify = securityData.loginVerify ?? true
      securitySettings.changePasswordVerify = securityData.changePasswordVerify ?? true
      securitySettings.changeApiKeyVerify = securityData.changeApiKeyVerify ?? true
      securitySettings.changeIpVerify = securityData.changeIpVerify ?? true
    }

    const noticeSettings = data.noticeSettings || ''
    noticeTypes.forEach((item) => {
      item.enabled = false
    })
    if (noticeSettings) {
      try {
        const parsed = JSON.parse(noticeSettings)
        noticeTypes.forEach((item) => {
          item.enabled = !!parsed[item.key]
        })
      } catch {
        const keys = noticeSettings.split(',')
        noticeTypes.forEach((item) => {
          item.enabled = keys.includes(item.key)
        })
      }
    }

    if (data.zxczJson) {
      try {
        applyAgentRechargeConfig(JSON.parse(data.zxczJson))
      } catch {
        applyAgentRechargeConfig()
      }
    } else {
      applyAgentRechargeConfig()
    }
  } catch {
    // ignore
  }
}

const fetchPasskeys = async () => {
  if (!passkeyServiceEnabled.value) return
  try {
    const res = await listPasskeys()
    passkeys.value = res.data || []
  } catch {
    // Passkey is optional; a missing table/config should not block the profile page.
    passkeys.value = []
  }
}

const fetchSessions = async () => {
  sessionsLoading.value = true
  try {
    const res = await listSessions()
    sessions.value = res.data || []
  } catch {
    // 会话列表是安全页的增强信息，接口异常不应阻断个人中心其它功能
    sessions.value = []
  } finally {
    sessionsLoading.value = false
  }
}

const openDeviceManager = () => {
  showDeviceManager.value = true
  void fetchSessions()
}

const removeSession = async (session: DeviceSession) => {
  sessionRevokingId.value = session.sid
  try {
    await revokeSession(session.sid)
    Message.success('该设备已退出登录')
    await fetchSessions()
  } finally {
    sessionRevokingId.value = null
  }
}

const removeOtherSessions = async () => {
  sessionRevokingOthers.value = true
  try {
    const res = await revokeOtherSessions()
    Message.success(`已退出 ${res.data?.revoked ?? 0} 台设备`)
    await fetchSessions()
  } finally {
    sessionRevokingOthers.value = false
  }
}

const openPasskeyBindModal = async () => {
  if (!passkeySupported.value) {
    Message.warning('当前浏览器不支持通行密钥')
    return
  }
  let detectedName = currentPasskeyDeviceName.value
  try {
    detectedName = await getPasskeyDeviceName()
  } catch {
    // Keep the stable Chrome fallback if optional browser metadata is unavailable.
  }
  currentPasskeyDeviceName.value = detectedName
  editingPasskey.value = null
  passkeyNameMode.value = 'register'
  passkeyNameInitial.value = detectedName
  showPasskeyNameModal.value = true
}

const openPasskeyRenameModal = (item: PasskeyItem) => {
  editingPasskey.value = item
  passkeyNameMode.value = 'rename'
  passkeyNameInitial.value = displayPasskeyDeviceName(item.deviceName)
  showPasskeyNameModal.value = true
}

const bindPasskey = async (deviceName: string) => {
  if (passkeyRegisterLoading.value) return
  passkeyRegisterLoading.value = true
  try {
    const optionsResponse = await getPasskeyRegisterOptions()
    const sessionId = optionsResponse.data?.sessionId
    const options = optionsResponse.data?.options
    if (!sessionId || !options) throw new Error('无法获取注册请求')
    const credential = await registerPasskey(options)
    await verifyPasskeyRegistration(sessionId, credential, deviceName)
    Message.success('通行密钥绑定成功')
    showPasskeyNameModal.value = false
    await fetchPasskeys()
    showPasskeyManager.value = true
  } catch (error: any) {
    const errorName = error?.name || error?.cause?.name
    if (errorName === 'NotAllowedError' || errorName === 'AbortError') {
      Message.info('已取消通行密钥绑定')
    } else {
      Message.error(error?.response?.data?.message || error?.message || '通行密钥绑定失败')
    }
  } finally {
    passkeyRegisterLoading.value = false
  }
}

const renamePasskeyDevice = async (deviceName: string) => {
  if (passkeyRenameLoading.value) return
  const item = editingPasskey.value
  if (!item) return
  if (displayPasskeyDeviceName(item.deviceName) === deviceName) {
    showPasskeyNameModal.value = false
    editingPasskey.value = null
    return
  }

  passkeyRenameLoading.value = true
  try {
    await renamePasskey(item.id, deviceName)
    Message.success('设备名称已修改')
    showPasskeyNameModal.value = false
    editingPasskey.value = null
    await fetchPasskeys()
  } catch (error: any) {
    Message.error(error?.response?.data?.message || error?.message || '修改设备名称失败')
  } finally {
    passkeyRenameLoading.value = false
  }
}

const confirmPasskeyName = (deviceName: string) => {
  if (passkeyNameMode.value === 'register') {
    void bindPasskey(deviceName)
  } else {
    void renamePasskeyDevice(deviceName)
  }
}

const removePasskey = async (item: PasskeyItem) => {
  passkeyRevokingId.value = item.id
  try {
    await revokePasskey(item.id)
    Message.success('通行密钥已撤销')
    await fetchPasskeys()
  } catch (error: any) {
    Message.error(error?.response?.data?.message || error?.message || '撤销通行密钥失败')
  } finally {
    passkeyRevokingId.value = null
  }
}

onMounted(() => {
  fetchUserProfile()
  void getPasskeyDeviceName().then((name) => {
    currentPasskeyDeviceName.value = name
  })
  void getPasskeyStatus().then((status) => {
    passkeyServiceEnabled.value = status.data?.enabled === true
    if (passkeyServiceEnabled.value) void fetchPasskeys()
  }).catch(() => {
    passkeyServiceEnabled.value = false
  })
})

const formatRoles = (roles: string[] | undefined) => {
  if (!roles || roles.length === 0) return '普通用户'
  if (roles.includes('role_admin') || roles.includes('admin')) return '管理员'
  if (roles.includes('vip')) return 'VIP用户'
  return '普通用户'
}

const roleName = computed(() => formatRoles(userInfo.value.roles))
const roleTagColor = computed(() => userInfo.value.roles?.includes('role_admin') || userInfo.value.roles?.includes('admin') ? 'orangered' : 'arcoblue')

// 保存个人资料
const savingProfile = ref(false)
const saveProfile = async () => {
  savingProfile.value = true
  try {
    const res = await updateProfile({
      name: profileForm.nickname,
      inviteCode: profileForm.inviteCode,
      inviteLevel: profileForm.inviteLevel,
      bio: profileForm.bio,
      pushToken: profileForm.pushToken,
      loginVerify: securitySettings.loginVerify,
      changePasswordVerify: securitySettings.changePasswordVerify,
      changeApiKeyVerify: securitySettings.changeApiKeyVerify,
      changeIpVerify: securitySettings.changeIpVerify
    })
    Message.success(res.message || '保存成功')
    userInfo.value.name = profileForm.nickname
    userInfo.value.inviteCode = profileForm.inviteCode
    userInfo.value.inviteLevel = profileForm.inviteLevel
    userInfo.value.bio = profileForm.bio
    userInfo.value.pushToken = profileForm.pushToken
  } finally {
    savingProfile.value = false
  }
}

// 保存安全设置
const saveSecuritySettings = async () => {
  await updateProfile({
    name: profileForm.nickname,
    inviteCode: profileForm.inviteCode,
    inviteLevel: profileForm.inviteLevel,
    bio: profileForm.bio,
    pushToken: profileForm.pushToken,
    loginVerify: securitySettings.loginVerify,
    changePasswordVerify: securitySettings.changePasswordVerify,
    changeApiKeyVerify: securitySettings.changeApiKeyVerify,
    changeIpVerify: securitySettings.changeIpVerify
  })
  Message.success('安全设置保存成功')
}

// 保存通知设置
const saveNoticeSettings = async () => {
  const noticeSettings: Record<string, boolean> = {}
  noticeTypes.forEach((item) => {
    noticeSettings[item.key] = item.enabled
  })
  await updateProfile({
    name: profileForm.nickname,
    inviteCode: profileForm.inviteCode,
    inviteLevel: profileForm.inviteLevel,
    bio: profileForm.bio,
    pushToken: profileForm.pushToken,
    noticeSettings: JSON.stringify(noticeSettings),
    loginVerify: securitySettings.loginVerify,
    changePasswordVerify: securitySettings.changePasswordVerify,
    changeApiKeyVerify: securitySettings.changeApiKeyVerify,
    changeIpVerify: securitySettings.changeIpVerify
  })
  Message.success('通知设置保存成功')
}

const addAgentRule = (type: AgentRuleType) => {
  if (type === 'weekdayRules') {
    agentRechargeForm.bonus.weekdayRules.push({ amount: 100, ratio: 1.1, desc: '' })
  } else if (type === 'dateRules') {
    agentRechargeForm.bonus.dateRules.push({ startDate: '', endDate: '', amount: 100, ratio: 1.1, desc: '' })
  } else {
    agentRechargeForm.bonus.normalRules.push({ minAmount: 0, maxAmount: 100, ratio: 1.1, desc: '' })
  }
}

const removeAgentRule = (type: AgentRuleType, index: number) => {
  agentRechargeForm.bonus[type].splice(index, 1)
}

const savingAgentRecharge = ref(false)
const saveAgentRechargeConfig = async () => {
  const payload = buildAgentRechargePayload()
  if (payload.enabled) {
    if (!payload.epayPid || !payload.epayApi || !payload.epayKey) {
      Message.warning('启用在线充值后，请填写易支付ID、网址和密钥')
      return
    }
    if (payload.payMin < 0) {
      Message.warning('最低充值金额不能小于0')
      return
    }
    if (!payload.is_qqpay && !payload.is_wxpay && !payload.is_alipay) {
      Message.warning('请至少开启一种支付方式')
      return
    }
  }

  savingAgentRecharge.value = true
  try {
    await updateProfile({
      name: profileForm.nickname,
      inviteCode: profileForm.inviteCode,
      inviteLevel: profileForm.inviteLevel,
      bio: profileForm.bio,
      pushToken: profileForm.pushToken,
      zxczJson: JSON.stringify(payload),
      loginVerify: securitySettings.loginVerify,
      changePasswordVerify: securitySettings.changePasswordVerify,
      changeApiKeyVerify: securitySettings.changeApiKeyVerify,
      changeIpVerify: securitySettings.changeIpVerify
    })
    Message.success('充值配置保存成功')
  } finally {
    savingAgentRecharge.value = false
  }
}

// IP 白名单（允许清空：不再对接时可删掉，鉴权时未配置IP仍按原逻辑拒绝）
const isValidIPv4 = (ip: string) => {
  const parts = ip.split('.')
  if (parts.length !== 4) return false
  return parts.every((part) => {
    const n = Number.parseInt(part, 10)
    return !Number.isNaN(n) && n >= 0 && n <= 255 && part === String(n)
  })
}
// IPv6 校验：支持 :: 压缩写法，每组为 1-4 位十六进制
const isValidIPv6 = (ip: string) => {
  if (!ip.includes(':')) return false
  const sections = ip.split('::')
  if (sections.length > 2) return false
  const toGroups = (s: string) => (s === '' ? [] : s.split(':'))
  const head = toGroups(sections[0])
  const tail = sections.length === 2 ? toGroups(sections[1]) : []
  const total = head.length + tail.length
  if (sections.length === 2 ? total > 7 : total !== 8) return false
  return [...head, ...tail].every((g) => /^[0-9a-f]{1,4}$/i.test(g))
}
const saveIpWhitelist = async () => {
  const ipList = userInfo.value.ipAddress.split(',').map((ip) => ip.trim()).filter(Boolean)
  for (const ip of ipList) {
    if (!isValidIPv4(ip) && !isValidIPv6(ip)) {
      Message.warning(`IP地址格式无效: ${ip}`)
      return
    }
  }
  const res = await updateIpWhitelist({ ipAddress: ipList.join(',') })
  if (!res.success) return
  if ((res.data as any)?.requireVerify2FA) {
    openVerify2FA('changeIp', async () => {
      await fetchUserProfile()
      Message.success('IP白名单保存成功')
    })
  } else {
    await fetchUserProfile()
    Message.success('IP白名单保存成功')
  }
}

const copyApiUrl = async () => {
  await navigator.clipboard.writeText(apiConfig.baseUrl)
  Message.success('接口地址已复制到剪贴板')
}

// 密钥管理
const toggleKeyStatus = async (val: boolean) => {
  const res = await toggleKey({ action: val ? 'enable' : 'disable' })
  if (!res.success) return
  const data = res.data as KeyActionResult | undefined
  const nextKeyStatus = typeof data?.keyStatus === 'boolean'
    ? data.keyStatus
    : val
  if (data?.requireVerify2FA) {
    Message.info('请完成双重验证以继续')
    openVerify2FA('changeApiKey', async (verifyData) => {
      userInfo.value.keyStatus = typeof verifyData?.keyStatus === 'boolean'
        ? verifyData.keyStatus
        : nextKeyStatus
      showDockKey(verifyData)
    })
    return
  }
  userInfo.value.keyStatus = nextKeyStatus
  showDockKey(data)
}

const regenerateKey = async () => {
  const res = await toggleKey({ action: 'regenerate' })
  if (!res.success) return
  const data = res.data as KeyActionResult | undefined
  if (data?.requireVerify2FA) {
    Message.info('请完成双重验证以继续')
    openVerify2FA('regenerateKey', async (verifyData) => {
      showDockKey(verifyData)
    })
  } else {
    showDockKey(data)
  }
}

const closeDockKeyModal = () => {
  tempDockUid.value = ''
  tempDockKey.value = ''
}

// 2FA 验证桥接
const getOperationName = (type: string): string => {
  const map: Record<string, string> = {
    changePassword: '修改密码',
    changeIp: '修改IP白名单',
    changeApiKey: '开启密钥服务',
    regenerateKey: '更换密钥',
    changeUsername: '修改账号'
  }
  return map[type] || '身份验证'
}

function openVerify2FA(action: string, callback: (data?: KeyActionResult) => Promise<void>) {
  verify2FAAction.value = action
  verify2FATitle.value = `请验证身份 - ${getOperationName(action)}`
  verify2FACallback = callback
  showVerify2FAModal.value = true
}

async function handleVerify2FASuccess(data?: KeyActionResult) {
  if (verify2FACallback) {
    try {
      await verify2FACallback(data)
    } catch { /* ignore */ }
    verify2FACallback = null
  }
  if (verify2FAAction.value === 'changeUsername') {
    await userStore.logout()
    await router.replace('/login')
  }
}

// 密码/账号修改成功回调
async function handlePasswordSuccess() {
  await userStore.logout()
  await router.replace('/login')
}
async function handleUsernameSuccess() {
  await userStore.logout()
  await router.replace('/login')
}
</script>

<style lang="scss" scoped>
.profile-page-wrapper {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  overflow-x: hidden;
}

.profile-page-wrapper,
.profile-page-wrapper * {
  box-sizing: border-box;
}

.mono {
  font-family: 'DIN Alternate', SFMono-Regular, Consolas, monospace;
}

.text-ellipsis {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sub-text {
  font-size: 12px;
  color: var(--color-text-3);
}

:deep(.arco-tag.square-tag),
:deep(.arco-tag) {
  border-radius: 4px !important;
}

:deep(.arco-btn) {
  border-radius: 6px;
}

.aside-container {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}

.profile-overview {
  padding: 28px 22px 24px;
  text-align: center;
  border-bottom: 1px solid var(--color-border-2);
}

.profile-avatar {
  margin-bottom: 16px;
  cursor: pointer;
  border: 2px solid var(--color-bg-1);
  box-shadow: 0 0 0 1px var(--color-border-2);
  transition: box-shadow 0.2s, transform 0.2s;
}

.profile-avatar:hover {
  box-shadow: 0 0 0 1px rgb(var(--primary-6));
  transform: translateY(-1px);
}

.profile-name {
  margin-bottom: 8px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 18px;
  font-weight: 500;
  line-height: 1.35;
  color: var(--color-text-1);
  white-space: nowrap;
}

.profile-tags {
  justify-content: center;
}

.uid-text {
  font-size: 12px;
  color: var(--color-text-3);
}

.aside-divider {
  display: none;
}

.info-block {
  padding: 22px;
  border-bottom: 1px solid var(--color-border-2);
}

.info-block:last-child {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  border-bottom: 0;
}

.info-block-title {
  margin-bottom: 14px;
  font-size: 13px;
  font-weight: 600;
  line-height: 1;
  color: var(--color-text-2);
}

.balance-amount {
  display: flex;
  gap: 4px;
  align-items: baseline;
  width: 100%;
  min-width: 0;
  padding: 12px 14px;
  color: var(--color-text-1);
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}

.balance-amount .currency {
  font-size: 13px;
  font-weight: 500;
  color: var(--color-text-2);
}

.balance-amount .value {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  font-family: 'DIN Alternate', 'Helvetica Neue', Arial, sans-serif;
  font-size: 22px;
  font-weight: 500;
  line-height: 1;
}

.info-list {
  display: flex;
  flex-direction: column;
}

.info-item {
  display: grid;
  grid-template-columns: 72px minmax(0, 1fr);
  gap: 12px;
  align-items: center;
  min-height: 36px;
  font-size: 13px;
}

.info-item + .info-item {
  border-top: 1px dashed var(--color-border-2);
}

.info-item .label {
  color: var(--color-text-3);
}

.info-item .value {
  min-width: 0;
  font-weight: 400;
  color: var(--color-text-1);
  text-align: right;
}

.ip-tooltip {
  display: block;
  min-width: 0;
  max-width: 100%;
}

.main-container {
  display: flex;
  flex-direction: column;
  width: 100%;
  min-width: 0;
  height: 100%;
  overflow: hidden;
}

.tabs-container {
  box-sizing: border-box;
  display: flex;
  flex: 1;
  flex-direction: column;
  width: 100%;
  max-width: 100%;
  min-height: 0;
  overflow: hidden;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;

  :deep(.arco-tabs) {
    display: flex;
    flex-direction: column;
    height: 100%;
  }

  :deep(.arco-tabs-nav) {
    flex-shrink: 0;
    padding: 12px 28px 0;
    background: var(--color-bg-1);
    border-bottom: 1px solid var(--color-border-2);
  }

  :deep(.arco-tabs-tab) {
    padding: 12px 0;
    font-weight: 400;
  }

  :deep(.arco-tabs-tab-active .arco-tabs-tab-title) {
    font-weight: 500;
    color: var(--color-text-1);
  }

  :deep(.arco-tabs-content) {
    flex: 1;
    min-height: 0;
    padding: 0;
    overflow-y: auto;
  }
}

.panel-content {
  box-sizing: border-box;
  width: min(920px, 100%);
  max-width: 100%;
  padding: 34px 42px 42px;
  overflow-x: hidden;
}

.section-title {
  display: flex;
  align-items: center;
  margin: 0 0 24px;
  font-size: 18px;
  font-weight: 600;
  line-height: 1.3;
  color: var(--color-text-1);
}

.section-title::before {
  display: inline-block;
  width: 4px;
  height: 18px;
  margin-right: 12px;
  content: '';
  background: rgb(var(--primary-6));
  border-radius: 2px;
}

.elegant-form {
  width: 100%;
  min-width: 0;
  max-width: 100%;

  :deep(.arco-form-item) {
    max-width: 100%;
  }

  :deep(.arco-form-item-label-col) {
    color: var(--color-text-2);
  }

  :deep(.arco-form-item-content),
  :deep(.arco-form-item-content-wrapper) {
    min-width: 0;
    max-width: 100%;
  }

  :deep(.arco-input-wrapper),
  :deep(.arco-textarea-wrapper) {
    width: 100%;
    min-width: 0;
    max-width: 100%;
    border-radius: 6px;
  }
}

.submit-btn {
  min-width: 128px;
}

.form-actions-left {
  display: flex;
  justify-content: flex-start;
}

.api-form-item {
  max-width: 560px;
}

.copy-btn {
  padding: 0 12px !important;
}

.security-list {
  display: flex;
  flex-direction: column;
  margin-bottom: 40px;
  border-top: 1px solid var(--color-border-2);
}

.security-item {
  display: grid;
  grid-template-columns: 44px minmax(0, 1fr) auto;
  gap: 16px;
  align-items: center;
  padding: 20px 0;
  border-bottom: 1px solid var(--color-border-2);
}

.sec-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  font-size: 18px;
  border-radius: 8px;
}

.sec-icon-pwd {
  color: rgb(var(--warning-6));
  background: rgb(var(--warning-6) / 8%);
}

.sec-icon-account {
  color: rgb(var(--primary-6));
  background: rgb(var(--primary-6) / 8%);
}

.sec-icon-safe {
  color: rgb(var(--success-6));
  background: rgb(var(--success-6) / 9%);
}

.sec-icon-passkey {
  color: rgb(var(--primary-6));
  background: rgb(var(--primary-6) / 9%);
}

.sec-content {
  min-width: 0;
}

.sec-title {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  margin-bottom: 5px;
  font-size: 15px;
  font-weight: 600;
  line-height: 1.35;
  color: var(--color-text-1);
}

.sec-desc {
  font-size: 13px;
  line-height: 1.55;
  color: var(--color-text-3);
}

.sec-action {
  display: flex;
  justify-content: flex-end;
}

.passkey-summary-line {
  display: flex;
  flex-wrap: wrap;
  gap: 2px 12px;
  align-items: center;
}

.passkey-summary-line span:first-child {
  max-width: min(320px, 100%);
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 500;
  color: var(--color-text-2);
  white-space: nowrap;
}

.elegant-notice-card {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  justify-content: space-between;
  min-height: 96px;
  padding: 18px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  transition: border-color 0.2s, background 0.2s;
}

.elegant-notice-card:hover {
  background: var(--color-fill-1);
  border-color: var(--color-border-3);
}

.elegant-notice-card .notice-title {
  margin-bottom: 6px;
  font-size: 14px;
  font-weight: 500;
  line-height: 1.35;
  color: var(--color-text-1);
}

.elegant-notice-card .notice-desc {
  font-size: 12px;
  line-height: 1.5;
  color: var(--color-text-3);
}

.agent-recharge-panel {
  width: min(1080px, 100%);
}

.agent-recharge-form {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.agent-config-card {
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-1);
  border-radius: 8px;

  :deep(.arco-card-header) {
    min-height: 46px;
    border-bottom-color: var(--color-border-1);
  }

  :deep(.arco-card-header-title) {
    font-size: 15px;
    font-weight: 600;
    color: var(--color-text-1);
  }

  :deep(.arco-card-body) {
    padding: 18px 18px 20px;
  }

  :deep(.arco-form-item:last-child) {
    margin-bottom: 0;
  }
}

.agent-form-grid {
  width: 100%;

  :deep(.arco-form-item) {
    display: block;
    margin-bottom: 16px;
  }

  :deep(.arco-form-item-label-col) {
    justify-content: flex-start;
    width: 100%;
    padding-right: 0;
    margin-bottom: 6px;
    white-space: nowrap;
  }

  :deep(.arco-form-item-wrapper-col) {
    width: 100%;
  }

  :deep(.arco-form-item-label) {
    text-align: left;
  }

  :deep(.arco-form-item-content) {
    align-items: center;
    min-height: 40px;
  }
}

.agent-rule-collapse {
  background: transparent;

  :deep(.arco-collapse-item) {
    overflow: hidden;
    background: var(--color-bg-1);
    border: 1px solid var(--color-border-1);
    border-radius: 8px;
  }

  :deep(.arco-collapse-item + .arco-collapse-item) {
    margin-top: 12px;
  }

  :deep(.arco-collapse-item-header) {
    min-height: 48px;
    background: var(--color-fill-2);
    border-bottom-color: var(--color-border-1);
  }

  :deep(.arco-collapse-item-content) {
    background: var(--color-bg-1);
  }

  :deep(.arco-collapse-item-content-box) {
    padding: 16px;
  }
}

.agent-collapse-header {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  min-width: 0;
  font-weight: 600;
  color: var(--color-text-1);
}

.agent-rule-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.agent-rule-row {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  min-width: 0;
  padding: 14px;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-1);
  border-radius: 8px;
}

.agent-rule-fields {
  flex: 1;
  min-width: 0;

  :deep(.arco-input-wrapper),
  :deep(.arco-input-number),
  :deep(.arco-picker) {
    width: 100%;
  }
}

.agent-add-btn {
  height: 40px;
  border-radius: 6px;
}

.agent-form-actions {
  padding-top: 2px;
}

.list-enter-active,
.list-leave-active {
  transition: all 0.2s ease;
}

.list-enter-from,
.list-leave-to {
  opacity: 0;
  transform: translateY(8px);
}

@media (width > 768px) {
  .profile-page-wrapper {
    height: 100%;
  }

  .aside-container,
  .tabs-container {
    border-color: var(--color-border-1);
    box-shadow: 0 1px 2px rgb(var(--gray-10) / 3%);
  }

  .profile-overview {
    padding: 30px 24px 26px;
    border-bottom-color: var(--color-border-1);
  }

  .info-block {
    padding: 22px 24px;
    border-bottom-color: var(--color-border-1);
  }

  .info-item + .info-item {
    border-top-color: var(--color-border-1);
  }

  .tabs-container :deep(.arco-tabs-nav) {
    padding: 14px 36px 0;
    border-bottom-color: var(--color-border-1);
  }

  .panel-content {
    width: min(980px, 100%);
    padding: 38px 52px 50px;
  }

  .security-list {
    gap: 12px;
    border-top: 0;
  }

  .security-item {
    padding: 18px 20px;
    background: var(--color-fill-1);
    border: 1px solid var(--color-border-1);
    border-radius: 8px;
  }

  .elegant-notice-card {
    background: var(--color-fill-1);
    border-color: var(--color-border-1);
  }
}

@media (width <= 768px) {
  .profile-page-wrapper {
    background: var(--color-bg-2);
  }

  .main-container {
    height: auto;
    min-height: 100%;
    overflow: visible;
  }

  .mobile-header {
    display: flex;
    gap: 14px;
    align-items: center;
    width: 100%;
    max-width: 100%;
    padding: 18px 16px;
    background: var(--color-bg-1);
    border: 1px solid var(--color-border-2);
    border-radius: 8px;
  }

  .mobile-avatar {
    flex-shrink: 0;
    border: 2px solid var(--color-bg-1);
    box-shadow: 0 0 0 1px var(--color-border-2);
  }

  .mobile-user-info {
    flex: 1;
    min-width: 0;
  }

  .mobile-name {
    margin-bottom: 6px;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 18px;
    font-weight: 500;
    line-height: 1.35;
    color: var(--color-text-1);
    white-space: nowrap;
  }

  .mobile-uid {
    font-size: 12px;
    color: var(--color-text-3);
  }

  .mobile-metrics {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 8px;
    width: 100%;
    max-width: 100%;
    margin-top: 10px;
  }

  .mobile-metric {
    min-width: 0;
    padding: 12px 10px;
    background: var(--color-bg-1);
    border: 1px solid var(--color-border-2);
    border-radius: 8px;
  }

  .mobile-metric span {
    display: block;
    margin-bottom: 5px;
    font-size: 12px;
    line-height: 1.2;
    color: var(--color-text-3);
  }

  .mobile-metric strong {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 15px;
    font-weight: 500;
    line-height: 1.2;
    color: var(--color-text-1);
    white-space: nowrap;
  }

  .mobile-facts {
    width: 100%;
    max-width: 100%;
    margin-top: 10px;
    overflow: hidden;
    background: var(--color-bg-1);
    border: 1px solid var(--color-border-2);
    border-radius: 8px;
  }

  .mobile-fact {
    position: relative;
    display: flex;
    gap: 12px;
    align-items: center;
    justify-content: space-between;
    min-height: 48px;
    padding: 0 14px;
    font-size: 13px;
  }

  .mobile-fact + .mobile-fact {
    border-top: 1px solid var(--color-border-2);
  }

  .mobile-fact__label {
    flex-shrink: 0;
    color: var(--color-text-2);
  }

  .mobile-fact__value {
    min-width: 0;
    color: var(--color-text-3);
    text-align: right;
  }

  .tabs-container {
    width: 100%;
    max-width: 100%;
    height: auto;
    min-height: 0;
    margin-top: 10px;
    overflow: hidden;
    border-radius: 8px;

    :deep(.arco-tabs) {
      height: auto;
    }

    :deep(.arco-tabs-nav) {
      padding: 0 12px;
      overflow: hidden;
      border-bottom: 1px solid var(--color-border-2);
    }

    :deep(.arco-tabs-nav-button) {
      display: none;
    }

    :deep(.arco-tabs-nav-tab) {
      overflow: auto hidden;
      scrollbar-width: none;
      -webkit-overflow-scrolling: touch;
    }

    :deep(.arco-tabs-nav-tab::-webkit-scrollbar) {
      display: none;
    }

    :deep(.arco-tabs-nav-tab-list) {
      display: inline-flex;
      min-width: max-content;
      transform: none !important;
      transition: none;
    }

    :deep(.arco-tabs-nav-tab-list > .arco-tabs-tab) {
      flex: 0 0 auto;
    }

    :deep(.arco-tabs-tab) {
      padding: 13px 0;
      font-size: 14px;
      white-space: nowrap;
    }

    :deep(.arco-tabs-content) {
      height: auto;
      overflow: visible;
    }
  }

  .panel-content {
    width: 100%;
    max-width: 100%;
    padding: 20px 16px 24px;
  }

  .section-title {
    margin-bottom: 18px;
  }

  .security-list {
    margin-bottom: 28px;
  }

  .security-item {
    grid-template-columns: 40px minmax(0, 1fr);
    gap: 12px;
    align-items: flex-start;
    padding: 18px 0;
  }

  .sec-action {
    grid-column: 1 / -1;
    justify-content: flex-start;
    padding-left: 52px;
  }

  .sec-action :deep(.arco-btn) {
    min-width: 112px;
  }

  .api-form-item {
    max-width: 100%;
  }

  .submit-btn {
    width: 100%;
  }

  .form-actions-left {
    display: block;
  }

  .elegant-notice-card {
    min-height: 0;
    padding: 16px;
  }

  .agent-recharge-form {
    gap: 14px;
  }

  .agent-config-card :deep(.arco-card-body) {
    padding: 14px;
  }

  .agent-rule-collapse :deep(.arco-collapse-item-content-box) {
    padding: 12px;
  }

  .agent-collapse-header {
    gap: 6px;
    font-size: 14px;
  }

  .agent-rule-row {
    align-items: center;
    padding: 12px;
  }

  .agent-rule-fields {
    grid-template-columns: 1fr !important;
  }
}
</style>
