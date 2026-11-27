<template>
  <a-modal
    :visible="visible"
    title="充值赠送规则"
    :width="isMobile ? '100%' : 680"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :footer="false"
    unmount-on-close
    @update:visible="emit('update:visible', $event)"
  >
    <a-spin :loading="loading" class="bonus-content">
      <a-alert v-if="loadError" type="error">
        {{ loadError }}
        <template #action>
          <a-button size="small" @click="loadRules">
            <template #icon><IconRefresh /></template>
            重试
          </a-button>
        </template>
      </a-alert>
      <a-empty v-else-if="!loading && !groups.length" description="暂无已开通的支付方式" />
      <div v-else class="bonus-groups">
        <section v-for="group in groups" :key="group.channel" class="bonus-channel" :aria-labelledby="`bonus-${group.channel}`">
          <header class="bonus-channel-header">
            <h3 :id="`bonus-${group.channel}`">{{ group.channel === 'usdt' ? 'USDT 赠送' : '易支付赠送' }}</h3>
            <a-space wrap>
              <a-tag v-for="method in group.paymentMethods" :key="method" :color="group.channel === 'usdt' ? 'green' : 'arcoblue'">
                {{ paymentLabels[method] }}
              </a-tag>
            </a-space>
          </header>

          <div v-if="group.rules.bonus_date_switch" class="bonus-rule-section">
            <h4>特定日期赠送</h4>
            <a-empty v-if="!group.rules.bonus_date_rules.length" description="暂无规则" />
            <ul v-else class="bonus-rule-list">
              <li v-for="(item, index) in group.rules.bonus_date_rules" :key="index" class="bonus-rule">
                <div class="bonus-rule-info">
                  <span>单笔满 {{ formatMoney(item.amount) }} 元</span>
                  <span class="bonus-secondary">{{ item.startDate }} 至 {{ item.endDate }}</span>
                  <span v-if="item.desc" class="bonus-secondary">{{ item.desc }}</span>
                </div>
                <a-tag color="green">赠送 {{ formatBonusPercent(item.ratio) }}%</a-tag>
              </li>
            </ul>
          </div>

          <div v-if="group.rules.bonus_weekday_switch" class="bonus-rule-section">
            <h4>星期特殊赠送</h4>
            <p class="bonus-secondary">生效星期：{{ formatWeekdays(group.rules.bonus_weekdays) || '未设置' }}</p>
            <a-empty v-if="!group.rules.bonus_weekday_rules.length" description="暂无规则" />
            <ul v-else class="bonus-rule-list">
              <li v-for="(item, index) in group.rules.bonus_weekday_rules" :key="index" class="bonus-rule">
                <div class="bonus-rule-info">
                  <span>单笔满 {{ formatMoney(item.amount) }} 元</span>
                  <span v-if="item.desc" class="bonus-secondary">{{ item.desc }}</span>
                </div>
                <a-tag color="green">赠送 {{ formatBonusPercent(item.ratio) }}%</a-tag>
              </li>
            </ul>
          </div>

          <div class="bonus-rule-section">
            <h4>常规阶梯赠送</h4>
            <a-empty v-if="!group.rules.bonus_normal_rules.length" description="暂无常规赠送" />
            <ul v-else class="bonus-rule-list">
              <li v-for="(item, index) in group.rules.bonus_normal_rules" :key="index" class="bonus-rule">
                <div class="bonus-rule-info">
                  <span>{{ formatMoney(item.minAmount) }} 元至{{ item.maxAmount <= 0 ? '无上限' : `${formatMoney(item.maxAmount)} 元` }}</span>
                  <span v-if="item.desc" class="bonus-secondary">{{ item.desc }}</span>
                </div>
                <a-tag color="green">赠送 {{ formatBonusPercent(item.ratio) }}%</a-tag>
              </li>
            </ul>
          </div>
        </section>
      </div>
    </a-spin>
  </a-modal>
</template>

<script setup lang="ts">
import type { BonusRules } from '@/apis/recharge/type'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import { ref, watch } from 'vue'
import { getBonusRules } from '@/apis/recharge'
import { useDevice } from '@/hooks'

const props = defineProps<{ visible: boolean, paymentMethods: { wechat: boolean, alipay: boolean, qq: boolean, usdt: boolean } }>()
const emit = defineEmits<{ (e: 'update:visible', val: boolean): void }>()

const { isMobile } = useDevice()
const loading = ref(false)
const loadError = ref('')
type BonusRuleGroup = {
  channel: 'epay' | 'usdt'
  paymentMethods: ('wechat' | 'alipay' | 'qq' | 'usdt')[]
  rules: BonusRules
}
const groups = ref<BonusRuleGroup[]>([])
const paymentLabels = { wechat: '微信支付', alipay: '支付宝', qq: 'QQ钱包', usdt: 'USDT' }
let requestVersion = 0

const formatMoney = (amount: number) => Number(amount).toLocaleString('zh-CN', { maximumFractionDigits: 2 })
const formatBonusPercent = (ratio: number) => Number(((Number(ratio) - 1) * 100).toFixed(2))
const formatWeekdays = (days: string[]) => {
  const map: Record<string, string> = { 1: '周一', 2: '周二', 3: '周三', 4: '周四', 5: '周五', 6: '周六', 7: '周日' }
  return days.map((d) => map[d] || d).join('、')
}

async function loadRules() {
  const version = ++requestVersion
  groups.value = []
  loadError.value = ''
  loading.value = true
  try {
    const requests: Promise<BonusRuleGroup>[] = []
    const epayMethods = (['wechat', 'alipay', 'qq'] as const).filter((method) => props.paymentMethods[method])
    if (epayMethods.length > 0) {
      requests.push(getBonusRules('epay').then((res) => {
        if (!res.success || !res.data) throw new Error('获取易支付赠送规则失败')
        return { channel: 'epay', paymentMethods: epayMethods, rules: res.data }
      }))
    }
    if (props.paymentMethods.usdt) {
      requests.push(getBonusRules('usdt').then((res) => {
        if (!res.success || !res.data) throw new Error('获取USDT赠送规则失败')
        return { channel: 'usdt', paymentMethods: ['usdt'], rules: res.data }
      }))
    }
    const loadedGroups = await Promise.all(requests)
    if (version !== requestVersion) return
    groups.value = loadedGroups
  } catch {
    if (version === requestVersion) loadError.value = '获取赠送规则失败，请重试'
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

watch(() => props.visible, (visible) => {
  if (visible) {
    loadRules()
  } else {
    requestVersion++
    groups.value = []
    loading.value = false
  }
}, { immediate: true })
</script>

<style scoped lang="scss">
.bonus-content {
  width: 100%;
  min-height: 100px;
}

.bonus-channel + .bonus-channel {
  padding-top: 24px;
  margin-top: 24px;
  border-top: 1px solid var(--color-border-2);
}

.bonus-channel-header {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 16px;
  align-items: center;
  justify-content: space-between;

  h3 {
    margin: 0;
    font-size: 16px;
    color: var(--color-text-1);
  }
}

.bonus-rule-section {
  margin-top: 20px;

  h4 {
    margin: 0 0 8px;
    font-size: 14px;
    color: var(--color-text-1);
  }

  p {
    margin: 0 0 8px;
  }
}

.bonus-rule-list {
  padding: 0;
  margin: 0;
  list-style: none;
}

.bonus-rule {
  display: flex;
  gap: 8px 16px;
  align-items: flex-start;
  justify-content: space-between;
  padding: 10px 0;
  border-bottom: 1px solid var(--color-border-1);

  :deep(.arco-tag) {
    flex-shrink: 0;
  }
}

.bonus-rule-info {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
  overflow-wrap: anywhere;
}

.bonus-secondary {
  font-size: 12px;
  color: var(--color-text-3);
}
</style>
