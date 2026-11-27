<template>
  <a-drawer
    :visible="visible"
    :title="drawerTitle"
    :width="isMobile ? '100%' : 720"
    :closable="true"
    :footer="false"
    placement="right"
    :body-style="{ padding: 0 }"
    unmount-on-close
    @update:visible="emit('update:visible', $event)"
  >
    <div class="recharge-pay-iframe-wrap">
      <div v-if="payType === 'usdt' && usdtInfo && !paymentExpired" class="usdt-pay-panel">
        <div class="usdt-card">
          <header class="usdt-header">
            <div class="usdt-logo" aria-hidden="true">
              <GiSvgIcon name="usdt" :size="30" />
            </div>
            <div class="usdt-heading">
              <div class="usdt-status"><span></span>订单待支付</div>
              <h2>USDT · {{ usdtChain }} 支付</h2>
              <p>扫描二维码，或点击下方金额和地址复制后粘贴转账。</p>
            </div>
          </header>

          <div class="usdt-warning" role="note">
            <IconExclamationCircleFill aria-hidden="true" />
            <div>
              <strong>请务必核对转账数量</strong>
              <p>转账数量（扣除链上手续费后）须与下方显示的一致且在倒计时内完成转账，否则系统无法确认！</p>
            </div>
          </div>

          <div class="usdt-payment-grid">
            <section class="usdt-qr-section" aria-label="USDT 收款二维码">
              <div class="usdt-section-label">扫码转账</div>
              <div class="usdt-qrcode-wrap">
                <img
                  v-if="usdtInfo.qr_data_url"
                  class="usdt-qrcode"
                  :src="usdtInfo.qr_data_url"
                  width="196"
                  height="196"
                  alt="USDT 收款地址二维码"
                />
                <div class="usdt-scan-label"><IconScan aria-hidden="true" />使用钱包扫码</div>
              </div>
              <div class="usdt-network"><IconSafe aria-hidden="true" />仅支持 USDT · {{ usdtChain }}</div>
            </section>

            <section class="usdt-order-section" aria-label="USDT 转账信息">
              <button
                type="button"
                class="usdt-copy-row usdt-amount-row"
                aria-label="复制 USDT 转账数量"
                @click="copyText(usdtAmountText, '转账数量')"
              >
                <span class="usdt-copy-topline">
                  <span>转账数量（实际到账）</span>
                  <span class="usdt-copy-action"><IconCopy aria-hidden="true" />点击复制</span>
                </span>
                <span class="usdt-amount-value">{{ usdtAmountText }}<small>USDT</small></span>
              </button>

              <div class="usdt-rate">
                <span>本单汇率</span>
                <strong>1 USDT = ¥{{ usdtRateText }}</strong>
              </div>

              <div v-if="remainingSeconds > 0" class="usdt-countdown" :class="{ 'is-urgent': remainingSeconds <= 60 }">
                <div class="usdt-countdown-row">
                  <span><IconClockCircle aria-hidden="true" />剩余支付时间</span>
                  <strong>{{ countdownText }}</strong>
                </div>
                <div class="usdt-countdown-track" aria-hidden="true">
                  <div class="usdt-countdown-bar" :style="{ transform: `scaleX(${countdownPercent / 100})` }"></div>
                </div>
              </div>
            </section>
          </div>

          <button
            type="button"
            class="usdt-copy-row usdt-address-row"
            aria-label="复制 USDT TRC20 收款地址"
            @click="copyText(String(usdtInfo.address || ''), '收款地址')"
          >
            <span class="usdt-copy-topline">
              <span>收款地址（{{ usdtChain }}）</span>
              <span class="usdt-copy-action"><IconCopy aria-hidden="true" />点击复制</span>
            </span>
            <span class="usdt-address-value">{{ usdtInfo.address }}</span>
          </button>

          <div class="usdt-tip"><IconSafe aria-hidden="true" />到账后系统将自动确认，请勿重复转账。</div>
        </div>
      </div>
      <GiIframe v-else-if="payUrl" :src="payUrl" loading-tip="正在打开支付页面..." />
    </div>
  </a-drawer>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { IconClockCircle, IconCopy, IconExclamationCircleFill, IconSafe, IconScan } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import GiIframe from '@/components/GiIframe/GiIframe.vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

const props = defineProps<{
  visible: boolean
  payUrl: string
  payType?: string
  tradeNo: string
  usdtInfo?: any
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'paid'): void
  (e: 'expired'): void
}>()

const { isMobile } = useDevice()
const paySuccess = ref(false)
const remainingSeconds = ref(0)
const totalSeconds = ref(0)
const paymentExpired = ref(false)
let statusTimer: any
let countdownTimer: any
let fallbackExpireMs = 0

const usdtAmountText = computed(() => {
  return String(props.usdtInfo?.amount ?? '')
})

const usdtChain = computed(() => String(props.usdtInfo?.chain || 'TRC20').trim().toUpperCase())
const drawerTitle = computed(() => props.payType === 'usdt' ? `USDT · ${usdtChain.value} 支付` : '扫码支付')

const usdtRateText = computed(() => {
  const rate = Number(props.usdtInfo?.rate)
  if (!Number.isFinite(rate) || rate <= 0) return '--'
  return rate.toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 4 })
})

const countdownText = computed(() => {
  const seconds = Math.max(0, remainingSeconds.value)
  const minutesText = String(Math.floor(seconds / 60)).padStart(2, '0')
  const secondsText = String(seconds % 60).padStart(2, '0')
  return `${minutesText}:${secondsText}`
})

const countdownPercent = computed(() => {
  if (totalSeconds.value <= 0) return 0
  return Math.max(0, Math.min(100, Math.round((remainingSeconds.value / totalSeconds.value) * 100)))
})

function clearPoll() {
  if (statusTimer) {
    clearInterval(statusTimer)
    statusTimer = undefined
  }
}

function clearCountdown() {
  if (countdownTimer) {
    clearInterval(countdownTimer)
    countdownTimer = undefined
  }
}

function parseExpireTime(value: string) {
  if (!value) return 0
  const normalized = value.includes('T') ? value : value.replace(' ', 'T')
  const parsed = new Date(normalized).getTime()
  return Number.isFinite(parsed) ? parsed : 0
}

function closeExpiredUSDTOrder() {
  if (paymentExpired.value) return
  paymentExpired.value = true
  clearCountdown()
  clearPoll()
  emit('expired')
  if (props.visible && props.payType === 'usdt' && !paySuccess.value) {
    Message.warning('USDT订单已过期，请重新发起充值')
    emit('update:visible', false)
  }
}

function getExpireMs() {
  const expireMs = parseExpireTime(props.usdtInfo?.expire_at || '')
  return expireMs > 0 ? expireMs : fallbackExpireMs
}

function syncCountdown() {
  if (props.payType !== 'usdt' || !props.visible || paymentExpired.value) return
  const expireMs = getExpireMs()
  const nextSeconds = expireMs > 0
    ? Math.max(0, Math.ceil((expireMs - Date.now()) / 1000))
    : 0
  remainingSeconds.value = nextSeconds
  if (nextSeconds <= 0) closeExpiredUSDTOrder()
}

function startCountdown() {
  clearCountdown()
  paymentExpired.value = false
  fallbackExpireMs = 0
  if (props.payType !== 'usdt') return

  const expireMs = parseExpireTime(props.usdtInfo?.expire_at || '')
  const fallbackSeconds = Number(props.usdtInfo?.expire_in) || 15 * 60
  if (expireMs <= 0) fallbackExpireMs = Date.now() + fallbackSeconds * 1000
  const initialSeconds = expireMs > 0
    ? Math.ceil((expireMs - Date.now()) / 1000)
    : fallbackSeconds

  totalSeconds.value = Math.max(1, initialSeconds)
  remainingSeconds.value = Math.max(0, initialSeconds)
  if (remainingSeconds.value <= 0) {
    closeExpiredUSDTOrder()
    return
  }

  countdownTimer = window.setInterval(() => {
    // Hidden tabs throttle timers, so recalculate from the deadline instead of
    // decrementing once per callback and letting the display drift behind.
    syncCountdown()
  }, 1000)
}

async function pollStatus() {
  if (!props.tradeNo || paymentExpired.value) return
  try {
    const res = await http.get('/recharge/status', { out_trade_no: props.tradeNo })
    if (res.success && (res.data as any)?.paid) {
      paySuccess.value = true
      clearCountdown()
      clearPoll()
      Message.success('支付成功，余额已更新')
      emit('update:visible', false)
      emit('paid')
    } else if (res.success && (res.data as any)?.expired) {
      closeExpiredUSDTOrder()
    }
  } catch {
    // Ignore transient polling failures.
  }
}

function startPoll() {
  clearPoll()
  if (!props.tradeNo) return
  statusTimer = window.setInterval(pollStatus, 3000)
}

function handleVisibilityChange() {
  if (document.visibilityState !== 'visible' || !props.visible) return
  syncCountdown()
  void pollStatus()
}

async function copyText(text: string, label = '内容') {
  if (!text) return
  // clipboard API 在非 HTTPS / 部分内嵌 WebView 中为 undefined 或会 reject。
  // 必须确认写入成功再提示，否则用户以为复制成功、粘贴到旧内容——USDT 转账场景
  // 金额或地址错一位就是资金损失。失败则降级 execCommand，再不行提示手动复制。
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      Message.success(`${label}已复制`)
      return
    }
    throw new Error('clipboard unavailable')
  } catch {
    try {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      const ok = document.execCommand('copy')
      document.body.removeChild(ta)
      if (ok) {
        Message.success(`${label}已复制`)
        return
      }
    } catch {
      // 降级也失败，落到下方手动复制提示
    }
    Message.warning('复制失败，请长按手动复制')
  }
}

watch(() => [props.visible, props.tradeNo, props.payType, props.usdtInfo?.expire_at], ([visible]) => {
  if (!visible) {
    clearCountdown()
    clearPoll()
    paySuccess.value = false
  } else if (visible && props.tradeNo && !paySuccess.value) {
    startCountdown()
    startPoll()
  }
})

onMounted(() => {
  document.addEventListener('visibilitychange', handleVisibilityChange)
  window.addEventListener('focus', handleVisibilityChange)
})

onUnmounted(() => {
  clearCountdown()
  clearPoll()
  document.removeEventListener('visibilitychange', handleVisibilityChange)
  window.removeEventListener('focus', handleVisibilityChange)
})
</script>

<style scoped>
.recharge-pay-iframe-wrap {
  height: calc(100dvh - 80px);
  overflow: hidden auto;
}

.usdt-pay-panel {
  box-sizing: border-box;
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100%;
  padding: 24px;
  background: var(--color-fill-1);
}

.usdt-card {
  --usdt-brand: #26a17b;
  --usdt-brand-soft: rgb(38 161 123 / 9%);

  box-sizing: border-box;
  width: min(640px, 100%);
  padding: 24px;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  box-shadow: 0 12px 32px rgb(0 0 0 / 6%);
}

.usdt-header {
  display: flex;
  gap: 14px;
  align-items: center;
}

.usdt-logo {
  display: grid;
  flex: 0 0 48px;
  place-items: center;
  width: 48px;
  height: 48px;
  color: #fff;
  background: var(--usdt-brand);
  border-radius: 50%;
}

.usdt-heading {
  min-width: 0;
}

.usdt-heading h2 {
  margin: 2px 0 4px;
  font-size: 21px;
  font-weight: 700;
  line-height: 1.3;
  color: var(--color-text-1);
}

.usdt-heading p {
  margin: 0;
  font-size: 14px;
  line-height: 1.6;
  color: var(--color-text-2);
}

.usdt-status {
  display: flex;
  gap: 6px;
  align-items: center;
  font-size: 12px;
  font-weight: 600;
  color: var(--usdt-brand);
}

.usdt-status span {
  width: 7px;
  height: 7px;
  background: currentcolor;
  border-radius: 50%;
  box-shadow: 0 0 0 4px var(--usdt-brand-soft);
}

.usdt-warning {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  padding: 13px 14px;
  margin-top: 20px;
  color: rgb(var(--warning-7));
  background: rgb(var(--warning-1));
  border: 1px solid rgb(var(--warning-3));
  border-radius: 8px;
}

.usdt-warning > svg {
  flex: 0 0 auto;
  margin-top: 2px;
  font-size: 20px;
}

.usdt-warning strong {
  display: block;
  margin-bottom: 3px;
  font-size: 14px;
  line-height: 1.5;
}

.usdt-warning p {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  line-height: 1.65;
}

.usdt-payment-grid {
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr);
  gap: 24px;
  align-items: center;
  margin-top: 22px;
}

.usdt-qr-section {
  text-align: center;
}

.usdt-section-label {
  margin-bottom: 9px;
  font-size: 13px;
  font-weight: 600;
  color: var(--color-text-2);
}

.usdt-qrcode-wrap {
  box-sizing: border-box;
  width: 220px;
  padding: 11px 11px 9px;
  background: #fff;
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  box-shadow: 0 8px 22px rgb(0 0 0 / 7%);
}

.usdt-qrcode {
  display: block;
  width: 196px;
  height: 196px;
  object-fit: contain;
}

.usdt-scan-label {
  display: flex;
  gap: 6px;
  align-items: center;
  justify-content: center;
  padding-top: 8px;
  font-size: 12px;
  color: #4e5969;
  border-top: 1px solid #e5e6eb;
}

.usdt-network {
  display: inline-flex;
  gap: 5px;
  align-items: center;
  margin-top: 10px;
  font-size: 12px;
  font-weight: 600;
  color: var(--usdt-brand);
}

.usdt-order-section {
  min-width: 0;
}

.usdt-copy-row {
  display: block;
  width: 100%;
  min-height: 64px;
  padding: 12px 14px;
  font: inherit;
  color: var(--color-text-1);
  text-align: left;
  touch-action: manipulation;
  cursor: pointer;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  transition: background-color 0.18s ease, border-color 0.18s ease, box-shadow 0.18s ease;
}

.usdt-copy-row:hover {
  background: var(--usdt-brand-soft);
  border-color: var(--usdt-brand);
}

.usdt-copy-row:active {
  background: rgb(38 161 123 / 14%);
}

.usdt-copy-row:focus-visible {
  outline: 3px solid rgb(38 161 123 / 24%);
  outline-offset: 2px;
  border-color: var(--usdt-brand);
}

.usdt-copy-topline {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
  font-weight: 500;
  line-height: 1.5;
  color: var(--color-text-2);
}

.usdt-copy-action {
  display: inline-flex;
  flex: 0 0 auto;
  gap: 4px;
  align-items: center;
  font-size: 12px;
  font-weight: 600;
  color: var(--usdt-brand);
}

.usdt-amount-row {
  padding: 15px 16px;
  background: var(--usdt-brand-soft);
  border-color: rgb(38 161 123 / 42%);
}

.usdt-amount-value {
  display: flex;
  gap: 8px;
  align-items: baseline;
  margin-top: 4px;
  font-size: 31px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1.25;
  color: var(--usdt-brand);
  overflow-wrap: anywhere;
}

.usdt-amount-value small {
  font-size: 13px;
  font-weight: 700;
}

.usdt-rate {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 11px 12px;
  margin-top: 10px;
  font-size: 13px;
  line-height: 1.5;
  color: var(--color-text-2);
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}

.usdt-rate strong {
  font-variant-numeric: tabular-nums;
  color: var(--color-text-1);
}

.usdt-countdown {
  padding: 11px 12px;
  margin-top: 10px;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}

.usdt-countdown-row {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
  font-size: 13px;
  color: var(--color-text-2);
}

.usdt-countdown-row span {
  display: inline-flex;
  gap: 6px;
  align-items: center;
}

.usdt-countdown-row strong {
  font-size: 20px;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  color: var(--usdt-brand);
}

.usdt-countdown-track {
  height: 6px;
  overflow: hidden;
  background: var(--color-fill-3);
  border-radius: 999px;
}

.usdt-countdown-bar {
  width: 100%;
  height: 100%;
  background: var(--usdt-brand);
  border-radius: inherit;
  transform-origin: left center;
  transition: transform 0.3s linear;
}

.usdt-countdown.is-urgent .usdt-countdown-row strong {
  color: rgb(var(--danger-6));
}

.usdt-countdown.is-urgent .usdt-countdown-bar {
  background: rgb(var(--danger-6));
}

.usdt-address-row {
  margin-top: 20px;
}

.usdt-address-value {
  display: block;
  margin-top: 6px;
  font-family: ui-monospace, SFMono-Regular, Consolas, "Liberation Mono", monospace;
  font-size: 14px;
  font-weight: 600;
  line-height: 1.6;
  color: var(--color-text-1);
  overflow-wrap: anywhere;
}

.usdt-tip {
  display: flex;
  gap: 6px;
  align-items: center;
  justify-content: center;
  margin-top: 16px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--color-text-3);
}

@media (width <= 768px) {
  .recharge-pay-iframe-wrap {
    height: calc(100dvh - 60px);
  }

  .usdt-pay-panel {
    align-items: flex-start;
    padding: 16px;
  }
}

@media (width <= 600px) {
  .usdt-card {
    padding: 18px;
  }

  .usdt-header {
    align-items: flex-start;
  }

  .usdt-logo {
    flex-basis: 42px;
    width: 42px;
    height: 42px;
  }

  .usdt-heading h2 {
    font-size: 19px;
  }

  .usdt-heading p,
  .usdt-warning p {
    font-size: 13px;
  }

  .usdt-payment-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: 18px;
  }

  .usdt-qrcode-wrap {
    width: 204px;
    margin: 0 auto;
  }

  .usdt-qrcode {
    width: 180px;
    height: 180px;
  }

  .usdt-copy-row {
    min-height: 68px;
  }

  .usdt-amount-value {
    font-size: 28px;
  }

  .usdt-address-row {
    margin-top: 16px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .usdt-copy-row,
  .usdt-countdown-bar {
    transition: none;
  }
}
</style>
