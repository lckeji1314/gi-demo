<template>
  <GiPageLayout margin>
    <div class="recharge-page-wrapper">
      <a-row :gutter="{ md: 16, xs: 8 }">
        <a-col :xs="24" :sm="24" :md="16" :lg="16">
          <a-space direction="vertical" fill size="large">
            <a-card :bordered="false" class="balance-card">
              <div class="user-balance-header">
                <div class="balance-section">
                  <a-statistic
                    title="我的余额"
                    :value="Number(meInfo.money) || 0"
                    :precision="2"
                    show-group-separator
                    :value-from="0"
                    animation
                  >
                    <template #prefix>
                      <span style="font-size: 20px;">¥</span>
                    </template>
                  </a-statistic>
                </div>

                <div class="user-section">
                  <div class="user-info-text">
                    <div class="user-name">{{ meInfo.name || '--' }}</div>
                    <div class="user-uid">UID: {{ meInfo.uid || '--' }}</div>
                  </div>
                  <a-avatar :size="48" shape="circle" class="user-avatar">
                    <template v-if="meInfo.avatar">
                      <img :src="thumbUrl(meInfo.avatar, 128)" :alt="meInfo.name" />
                    </template>
                    <template v-else>
                      {{ getInitials(meInfo.name) }}
                    </template>
                  </a-avatar>
                </div>
              </div>
            </a-card>

            <a-card :bordered="false" title="在线充值">
              <template v-if="rechargeEnabled">
<a-alert v-if="!hasAvailablePayment" type="warning" show-icon style="margin-bottom: 24px;">
                  暂未开放任何支付方式，请联系管理员
                </a-alert>

                <a-alert v-else type="info" show-icon style="margin-bottom: 24px;">
                  <a-space direction="vertical" fill size="small">
                    <span>当前尊享充值赠送活动，多充多送！</span>
                    <a-button type="primary" long size="small" @click="handleViewBonusRules">
                      <template #icon><IconGift /></template>
                      查看赠送详情
                    </a-button>
                  </a-space>
                </a-alert>

                <a-form
                  ref="formRef"
                  :model="form"
                  :rules="rules"
                  layout="vertical"
                  size="large"
                >
                  <a-form-item field="amount">
                    <template #label>
                      <span style="font-size: 14px; font-weight: 500;">充值金额</span>
                    </template>
                    <a-space direction="vertical" fill size="medium">
                      <a-grid :cols="{ xs: 2, sm: 4 }" :col-gap="8" :row-gap="8">
                        <a-grid-item v-for="a in quickAmounts" :key="a">
                          <a-button
                            :type="form.amount === a ? 'primary' : 'outline'"
                            long
                            @click="handleQuickAmount(a)"
                          >
                            {{ a }} 元
                          </a-button>
                        </a-grid-item>
                      </a-grid>
                      <a-input-number
                        v-model="form.amount"
                        placeholder="或在此输入自定义充值金额"
                        allow-clear
                        hide-button
                        :min="minRechargeAmount"
                        :precision="2"
                        :max="999999"
                        style="width: 100%;"
                      >
                        <template #prefix>¥</template>
                      </a-input-number>
                    </a-space>
                  </a-form-item>

                  <a-form-item label="支付方式" field="paymentMethod">
                    <template #label>
                      <span style="font-size: 14px; font-weight: 500;">支付方式</span>
                    </template>
                    <a-grid :cols="{ xs: 2, md: 4 }" :col-gap="8" :row-gap="8">
                      <a-grid-item v-if="wechatEnabled">
                        <a-button
                          :type="form.paymentMethod === 'wechat' ? 'primary' : 'outline'"
                          long
                          size="large"
                          @click="form.paymentMethod = 'wechat'"
                        >
                          <a-space><GiSvgIcon name="wechat" :size="18" /><span>微信支付</span></a-space>
                        </a-button>
                      </a-grid-item>
                      <a-grid-item v-if="alipayEnabled">
                        <a-button
                          :type="form.paymentMethod === 'alipay' ? 'primary' : 'outline'"
                          long
                          size="large"
                          @click="form.paymentMethod = 'alipay'"
                        >
                          <a-space><GiSvgIcon name="alipay" :size="18" /><span>支付宝</span></a-space>
                        </a-button>
                      </a-grid-item>
                      <a-grid-item v-if="qqEnabled">
                        <a-button
                          :type="form.paymentMethod === 'qq' ? 'primary' : 'outline'"
                          long
                          size="large"
                          @click="form.paymentMethod = 'qq'"
                        >
                          <a-space><GiSvgIcon name="qq" :size="20" /><span>QQ钱包</span></a-space>
                        </a-button>
                      </a-grid-item>
                      <a-grid-item v-if="usdtEnabled">
                        <a-button
                          :type="form.paymentMethod === 'usdt' ? 'primary' : 'outline'"
                          long
                          size="large"
                          @click="form.paymentMethod = 'usdt'"
                        >
                          <a-space><GiSvgIcon name="usdt" :size="20" /><span>USDT支付</span></a-space>
                        </a-button>
                      </a-grid-item>
                    </a-grid>
                  </a-form-item>

                  <a-form-item v-if="hasAvailablePayment">
                    <a-button type="primary" :loading="submitting" long size="large" @click="handleSubmit">
                      立即充值
                    </a-button>
                  </a-form-item>
                </a-form>
              </template>

              <template v-else-if="!rechargeConfig.globalEnabled">
                <a-result status="warning" title="在线充值暂未开放">
                  <template #subtitle>
                    敬请期待，稍后将开放充值功能
                  </template>
                </a-result>
              </template>

              <template v-else>
                <a-result status="warning" title="暂不支持在线自助充值">
                  <template #subtitle>
                    请联系您的上级
                    <a-typography-text v-if="superiorInfo.name" bold type="primary">
                      {{ superiorInfo.name }}
                    </a-typography-text>
                    开通在线充值
                  </template>
                </a-result>
              </template>
            </a-card>
</a-space>
        </a-col>

        <a-col :xs="24" :sm="24" :md="8" :lg="8">
          <a-card title="上级信息" :bordered="false">
            <a-space align="center" size="medium">
              <a-avatar :size="48">
                <template v-if="superiorInfo.avatar">
                  <img :src="thumbUrl(superiorInfo.avatar, 128)" :alt="superiorInfo.name" />
                </template>
                <template v-else>
                  {{ getInitials(superiorInfo.name) }}
                </template>
              </a-avatar>
              <a-typography-text bold style="font-size: 16px;">
                {{ superiorInfo.name || '--' }}
              </a-typography-text>
            </a-space>
            <a-alert v-if="superiorInfo.notice" type="warning" show-icon style="margin-top: 20px;">
              {{ superiorInfo.notice }}
            </a-alert>
          </a-card>
        </a-col>
      </a-row>
      <RechargeOrderList ref="orderListRef" @paid="fetchRechargeInfo" />
    </div>

    <PayDrawer
      v-if="rechargeEnabled"
      v-model:visible="payVisible"
      :pay-url="payUrl"
      :pay-type="payType"
      :trade-no="currentTradeNo"
      :usdt-info="usdtPayInfo"
      @paid="onPaySuccess"
      @expired="onPayExpired"
    />

    <BonusRulesModal v-model:visible="bonusVisible" :payment-methods="rechargeConfig.paymentMethods" />
</GiPageLayout>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import { IconGift } from '@arco-design/web-vue/es/icon'
import { computed, defineAsyncComponent, onMounted, reactive, ref, watch } from 'vue'
import { getRechargeInfo } from '@/apis/recharge'
import http from '@/utils/http'
import { thumbUrl } from '@/utils/thumb'
import RechargeOrderList from './components/RechargeOrderList.vue'

defineOptions({ name: 'RechargeCharge' })
const PayDrawer = defineAsyncComponent(() => import('./components/PayDrawer.vue'))
const BonusRulesModal = defineAsyncComponent(() => import('./components/BonusRulesModal.vue'))

const formRef = ref<FormInstance | null>(null)
const orderListRef = ref<InstanceType<typeof RechargeOrderList> | null>(null)

// 计算用户名的首字母用于默认头像
const getInitials = (name: string) => {
  if (!name) return '?'
  const firstChar = name.charAt(0)
  return firstChar.toUpperCase()
}

const meInfo = ref({ name: '', user: '', uid: '', avatar: '', money: '' })
const superiorInfo = ref({ avatar: '', name: '', notice: '', endtime: '' })
type PaymentMethod = 'wechat' | 'alipay' | 'qq' | 'usdt'
const rechargeConfig = ref({
  globalEnabled: false,
  enabled: false,
  source: '',
  ownerUid: 0,
  payMin: 0,
  paymentMethods: {
    wechat: false,
    alipay: false,
    qq: false,
    usdt: false
  }
})
const form = reactive({
  amount: undefined as number | undefined,
  paymentMethod: 'wechat' as PaymentMethod
})

const quickAmounts = [10, 50, 100, 500]
const handleQuickAmount = (amount: number) => {
  form.amount = amount
}

const rules: FormInstance['rules'] = {
  amount: [
    { required: true, message: '请输入或选择充值金额' },
    {
      validator: (value, callback) => {
        if (Number(value) < minRechargeAmount.value) {
          callback(`充值金额不能小于${minRechargeAmount.value}元`)
          return
        }
        callback()
      }
    },
    { type: 'number', max: 999999, message: '充值金额不能超过999999元' }
  ],
  paymentMethod: [{ required: true, message: '请选择支付方式' }]
}

const submitting = ref(false)
const payUrl = ref('')
const payType = ref('')
const payVisible = ref(false)
const currentTradeNo = ref('')
const paySuccess = ref(false)
const usdtPayInfo = ref<any>(null)

const bonusVisible = ref(false)
const handleViewBonusRules = () => {
  bonusVisible.value = true
}

const fetchRechargeInfo = async () => {
  try {
    const res = await getRechargeInfo()
    const data = res.data
    if (data) {
      const myData = data.myInfo
      meInfo.value = {
        name: myData.name || '',
        user: myData.user || '',
        uid: myData.uid || '',
        avatar: myData.avatar,
        money: myData.money || '0'
      }
      const superiorData = data.superiorInfo
      superiorInfo.value = {
        avatar: superiorData.avatar,
        name: superiorData.name || '',
        notice: superiorData.notice || '',
        endtime: superiorData.endtime || ''
      }
      if (data.rechargeConfig) {
        rechargeConfig.value = {
          globalEnabled: !!data.rechargeConfig.globalEnabled,
          enabled: !!data.rechargeConfig.enabled,
          source: data.rechargeConfig.source || '',
          ownerUid: Number(data.rechargeConfig.ownerUid) || 0,
          payMin: Number(data.rechargeConfig.payMin) || 0,
          paymentMethods: {
            wechat: !!data.rechargeConfig.paymentMethods?.wechat,
            alipay: !!data.rechargeConfig.paymentMethods?.alipay,
            qq: !!data.rechargeConfig.paymentMethods?.qq,
            usdt: !!data.rechargeConfig.paymentMethods?.usdt
          }
        }
      }
    }
  } catch {
    // ignore
  }
}

const onPaySuccess = () => {
  fetchRechargeInfo()
  orderListRef.value?.refresh()
}

const clearPayState = () => {
  payVisible.value = false
  payUrl.value = ''
  payType.value = ''
  currentTradeNo.value = ''
  usdtPayInfo.value = null
}

const onPayExpired = () => {
  clearPayState()
  orderListRef.value?.refresh()
}

const rechargeEnabled = computed(() => rechargeConfig.value.globalEnabled && rechargeConfig.value.enabled)
const minRechargeAmount = computed(() => {
  const payMin = Number(rechargeConfig.value.payMin) || 0
  return payMin > 0 ? payMin : 0.01
})

const wechatEnabled = computed(() => rechargeConfig.value.paymentMethods.wechat)
const alipayEnabled = computed(() => rechargeConfig.value.paymentMethods.alipay)
const qqEnabled = computed(() => rechargeConfig.value.paymentMethods.qq)
const usdtEnabled = computed(() => rechargeConfig.value.paymentMethods.usdt)

const availablePaymentMethods = computed<PaymentMethod[]>(() => {
  const methods: PaymentMethod[] = []
  if (wechatEnabled.value) methods.push('wechat')
  if (alipayEnabled.value) methods.push('alipay')
  if (qqEnabled.value) methods.push('qq')
  if (usdtEnabled.value) methods.push('usdt')
  return methods
})

// 是否有可用的支付方式
const hasAvailablePayment = computed(() => availablePaymentMethods.value.length > 0)

watch(availablePaymentMethods, (methods) => {
  if (methods.length && !methods.includes(form.paymentMethod)) {
    form.paymentMethod = methods[0]
  }
}, { immediate: true })

const handleSubmit = async () => {
  if (!formRef.value) return
  const errors = await formRef.value.validate()
  if (errors) return
  submitting.value = true
  try {
    const res = await http.post('/recharge/submit', {
      amount: form.amount,
      paymentMethod: form.paymentMethod
    })
    if (!res.success) return
    orderListRef.value?.refresh(true)
    const data: any = res.data || {}
    const url = data.pay_url as string
    currentTradeNo.value = data.out_trade_no || ''
    payType.value = data.pay_type || ''
    usdtPayInfo.value = data.usdt || null
    paySuccess.value = false
    if (data.pay_type === 'usdt' && data.usdt) {
      payUrl.value = ''
      payVisible.value = true
    } else if (url) {
      payUrl.value = url
      payVisible.value = true
    } else {
      console.error('未获取到支付链接')
    }
  } catch (err: any) {
    console.error('提交充值失败', err)
  } finally {
    submitting.value = false
  }
}

onMounted(() => {
  fetchRechargeInfo()
})
</script>

<style lang="scss" scoped>
.recharge-page-wrapper {
  @media (width <= 768px) {
    .arco-col {
      margin-bottom: 16px;
    }
  }
}

/* 余额卡片高级感渐变背景 */
.balance-card {
  background: linear-gradient(to right, rgb(var(--primary-6), 0.05), rgb(var(--primary-6), 0.15));
  border-radius: 8px;
}

/* 完美分隔左右两端 */
.user-balance-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
}

/* 用户信息区域样式 */
.user-section {
  display: flex;
  gap: 12px;
  align-items: center;
  text-align: right;
}

.user-name {
  font-size: 16px;
  font-weight: 600;
  color: var(--color-text-1);
}

.user-uid {
  margin-top: 4px;
  font-size: 12px;
  color: var(--color-text-3);
}

.user-avatar {
  border: 2px solid #fff;
  box-shadow: 0 2px 8px rgb(0 0 0 / 5%);
}

</style>
