<template>
  <GiPageLayout margin>
    <div class="pledge-page">
      <div class="pledge-notice" role="note" aria-label="密价权益规则">
        <div class="notice-heading">
          <div class="notice-icon">
            <icon-safe />
          </div>
          <div>
            <h2 class="notice-title">密价权益</h2>
            <p class="notice-subtitle">满足资格可免费开通，开放直购的活动也可使用余额购买</p>
          </div>
        </div>
        <div class="notice-points">
          <span><icon-check-circle />资格开通免费，不扣款不返还</span>
          <span><icon-clock-circle />到期前 24 小时自动复核</span>
          <span><icon-refresh />满足任一规则自动延期，按最长天数生效</span>
          <span><icon-lock />不满足条件立即终止</span>
          <span><icon-gift />直购使用余额，到期不自动延期</span>
        </div>
      </div>

      <div class="section-heading">
        <div>
          <h3>可用权益</h3>
          <span>共 {{ configList.length }} 项</span>
        </div>
        <a-tooltip content="刷新权益">
          <a-button shape="circle" :loading="loading" aria-label="刷新权益" @click="loadConfigList">
            <template #icon><icon-refresh /></template>
          </a-button>
        </a-tooltip>
      </div>

      <a-spin :loading="loading" class="pledge-spin">
        <div class="pledge-grid">
          <div
            v-for="item in configList"
            :key="item.id"
            class="pledge-card"
            :class="{
              'pledge-card--active': item.is_pledged,
              'pledge-card--available': !item.is_pledged && hasEligibleRule(item),
            }"
          >
            <div class="pledge-card__top">
              <div class="pledge-card__identity">
                <div class="pledge-card__mark">
                  <icon-star />
                </div>
                <div>
                  <div class="pledge-card__name">{{ item.name }}</div>
                  <div class="pledge-card__meta">{{ item.rules.length }} 种开通规则</div>
                  <a-tag v-if="item.allow_direct_purchase" color="orange" size="small" class="purchase-activity-tag">
                    <icon-gift />直购活动
                  </a-tag>
                </div>
              </div>
              <div class="pledge-card__badge" :class="getBadgeClass(item)">
                {{ getBadgeText(item) }}
              </div>
            </div>

            <div class="rules-list">
              <div
                v-for="(rule, idx) in item.rules"
                :key="idx"
                class="rule-item"
                :class="{ 'rule-eligible': rule.eligible, 'rule-not-eligible': !rule.eligible }"
              >
                <div class="rule-status">
                  <icon-check-circle-fill v-if="rule.eligible" />
                  <icon-close-circle v-else />
                </div>
                <div class="rule-desc">
                  <div class="rule-condition">{{ formatRuleCondition(rule) }}</div>
                  <div class="rule-grant">可享 {{ rule.grant_days }} 天密价</div>
                </div>
              </div>
            </div>

            <div v-if="item.expire_time" class="pledge-card__expire-wrap">
              <span class="expire-label">到期时间</span>
              <div class="pledge-card__expire" :class="{ 'expire--warning': item.expiring_soon }">
                <icon-clock-circle />
                {{ item.expire_time }}
              </div>
              <div v-if="item.expiring_soon" class="auto-review-tip" role="status">
                系统将在到期前自动复核，不满足条件立即终止
              </div>
            </div>

            <div class="pledge-card__actions">
              <a-button
                v-throttle-click
                :type="getButtonType(item)"
                :status="item.expiring_soon ? 'warning' : 'normal'"
                long
                :disabled="getButtonDisabled(item)"
                @click="onPledge(item)"
              >
                <template #icon>
                  <icon-check-circle v-if="item.is_pledged" />
                  <icon-unlock v-else-if="hasEligibleRule(item)" />
                  <icon-lock v-else />
                </template>
                {{ getButtonText(item) }}
              </a-button>
              <a-button
                v-if="item.allow_direct_purchase"
                v-throttle-click
                type="outline"
                status="warning"
                long
                @click="openPurchase(item)"
              >
                <template #icon><icon-gift /></template>
                {{ item.is_pledged ? '继续购买' : '余额直购' }}
              </a-button>
            </div>
          </div>
        </div>

        <div v-if="!loading && !configList.length" class="pledge-empty">
          <a-empty description="暂无可开通密价，敬请期待" />
        </div>
      </a-spin>
    </div>

    <a-modal
      v-model:visible="pledgeModalVisible"
      :title="result ? '' : '确认开通'"
      :width="500"
      :mask-closable="false"
      :footer="showFooter"
      @before-ok="onPledgeConfirm"
      @cancel="pledgeModalClose"
    >
      <a-result
        v-if="result"
        :status="result.status"
        :title="result.title"
        :subtitle="result.sub"
      />
      <div v-else class="confirm-body">
        <div class="confirm-info-card">
          <div class="confirm-row">
            <span class="confirm-label">配置名称</span>
            <span class="confirm-value">{{ currentItem?.name }}</span>
          </div>
        </div>

        <!-- 规则选择（多条规则满足时） -->
        <div v-if="eligibleRules.length > 1" class="rule-select-section">
          <div class="section-title">请选择开通规则</div>
          <a-radio-group v-model="selectedRuleIndex" direction="vertical" class="rule-radio-group">
            <a-radio
              v-for="(rule, idx) in eligibleRules"
              :key="idx"
              :value="rule.originalIndex"
              class="rule-radio-item"
            >
              <div class="rule-radio-content">
                <template v-if="rule.recharge_days > 0 && parseFloat(rule.recharge_amount) > 0">
                  {{ rule.recharge_days }}天内充值≥¥{{ rule.recharge_amount }}
                </template>
                <template v-if="rule.recharge_days > 0 && parseFloat(rule.recharge_amount) > 0 && rule.order_days > 0 && rule.order_count > 0">
                  或
                </template>
                <template v-if="rule.order_days > 0 && rule.order_count > 0">
                  {{ rule.order_days }}天内单量≥{{ rule.order_count }}单
                </template>
                <span class="rule-grant-inline">→ 授予{{ rule.grant_days }}天</span>
              </div>
            </a-radio>
          </a-radio-group>
        </div>

        <!-- 单条规则或已选规则展示 -->
        <div v-else-if="selectedRule" class="selected-rule-section">
          <div class="section-title">满足条件，可开通</div>
          <div class="selected-rule-card">
            <template v-if="selectedRule.recharge_days > 0 && parseFloat(selectedRule.recharge_amount) > 0">
              {{ selectedRule.recharge_days }}天内充值≥¥{{ selectedRule.recharge_amount }}
            </template>
            <template v-if="selectedRule.recharge_days > 0 && parseFloat(selectedRule.recharge_amount) > 0 && selectedRule.order_days > 0 && selectedRule.order_count > 0">
              或
            </template>
            <template v-if="selectedRule.order_days > 0 && selectedRule.order_count > 0">
              {{ selectedRule.order_days }}天内单量≥{{ selectedRule.order_count }}单
            </template>
            <div class="selected-rule-grant">开通后将享受 {{ selectedRule.grant_days }} 天密价</div>
          </div>
        </div>

        <div class="confirm-warning">
          <icon-exclamation-circle style="margin-right: 6px" />
          满足条件，免费开通密价权益
        </div>
      </div>
    </a-modal>

    <a-modal
      v-model:visible="purchaseModalVisible"
      title="购买密价"
      :width="500"
      :mask-closable="false"
      @before-ok="onPurchaseConfirm"
      @cancel="closePurchase"
    >
      <div class="purchase-modal-body">
        <div class="confirm-info-card">
          <div class="confirm-row">
            <span class="confirm-label">密价活动</span>
            <span class="confirm-value">{{ purchaseItem?.name }}</span>
          </div>
          <div v-if="purchaseItem?.expire_time" class="confirm-row">
            <span class="confirm-label">当前到期</span>
            <span class="confirm-value">{{ purchaseItem.expire_time }}</span>
          </div>
        </div>

        <div class="section-title">选择购买套餐</div>
        <a-radio-group v-model="selectedPurchaseIndex" direction="vertical" class="purchase-option-group">
          <a-radio
            v-for="(option, index) in purchaseItem?.purchase_options || []"
            :key="index"
            :value="index"
            class="purchase-option-radio"
          >
            <div class="purchase-option-content">
              <span class="purchase-option-days">{{ option.days }} 天</span>
              <span class="purchase-option-price">¥{{ option.price }}</span>
            </div>
          </a-radio>
        </a-radio-group>

        <div class="purchase-summary" role="status" aria-live="polite">
          <span>本次支付</span>
          <strong>¥{{ selectedPurchaseOption?.price || '0.00' }}</strong>
        </div>
        <div class="confirm-warning">
          <icon-exclamation-circle style="margin-right: 6px" />
          购买后立即扣除余额；重复购买从当前到期时间顺延，直购权益到期后不会自动延期。
        </div>
      </div>
    </a-modal>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { PledgeClassItem, PledgeRuleWithEligibility } from '@/apis/system/pledge'
import { Message } from '@arco-design/web-vue'
import { computed, onMounted, ref } from 'vue'
import { pledgeClassAPI } from '@/apis/system/pledge'

defineOptions({ name: 'ExtrasPledgeClass' })

const loading = ref(false)
const configList = ref<PledgeClassItem[]>([])

const loadConfigList = async () => {
  loading.value = true
  try {
    const res = await pledgeClassAPI.getList()
    configList.value = res.data || []
  } catch {
    // ignore
  } finally {
    loading.value = false
  }
}

const pledgeModalVisible = ref(false)
const currentItem = ref<PledgeClassItem | null>(null)
const result = ref<{ status: 'success' | 'error', title: string, sub: string } | null>(null)
const selectedRuleIndex = ref(0)
const purchaseModalVisible = ref(false)
const purchaseItem = ref<PledgeClassItem | null>(null)
const selectedPurchaseIndex = ref(0)

const showFooter = computed(() => !result.value)

// 获取符合条件的规则列表
const eligibleRules = computed(() => {
  if (!currentItem.value) return []
  return currentItem.value.rules
    .map((rule, index) => ({ ...rule, originalIndex: index }))
    .filter((r) => r.eligible)
})

// 当前选中的规则
const selectedRule = computed(() => {
  if (!currentItem.value) return null
  const rules = currentItem.value.rules
  if (selectedRuleIndex.value >= 0 && selectedRuleIndex.value < rules.length) {
    return rules[selectedRuleIndex.value]
  }
  return eligibleRules.value[0] || null
})

const selectedPurchaseOption = computed(() => {
  return purchaseItem.value?.purchase_options[selectedPurchaseIndex.value] || null
})

const hasEligibleRule = (item: PledgeClassItem) => {
  return item.rules.some((r) => r.eligible)
}

const formatRuleCondition = (rule: PledgeRuleWithEligibility) => {
  const conditions: string[] = []
  if (rule.recharge_days > 0 && Number.parseFloat(rule.recharge_amount) > 0) {
    conditions.push(`${rule.recharge_days} 天内充值 ≥ ¥${rule.recharge_amount}`)
  }
  if (rule.order_days > 0 && rule.order_count > 0) {
    conditions.push(`${rule.order_days} 天内单量 ≥ ${rule.order_count} 单`)
  }
  return conditions.join(' 或 ')
}

const getBadgeText = (item: PledgeClassItem) => {
  if (item.is_pledged) {
    if (item.entitlement_source === 2) return '已购买'
    return item.expiring_soon ? '待自动复核' : '已开通'
  }
  return hasEligibleRule(item) ? '可开通' : '条件不满足'
}

const getBadgeClass = (item: PledgeClassItem) => {
  if (item.is_pledged) {
    return { 'badge--active': true, 'badge--expiring': item.expiring_soon }
  }
  return hasEligibleRule(item) ? { 'badge--available': true } : {}
}

const getButtonType = (item: PledgeClassItem) => {
  if (item.is_pledged) return 'secondary'
  return hasEligibleRule(item) ? 'primary' : 'secondary'
}

const getButtonDisabled = (item: PledgeClassItem) => {
  if (item.is_pledged) return true
  if (!hasEligibleRule(item)) return true
  return false
}

const getButtonText = (item: PledgeClassItem) => {
  if (item.is_pledged) {
    if (item.entitlement_source === 2) return '直购生效中'
    return item.expiring_soon ? '等待自动复核' : '生效中'
  }
  return hasEligibleRule(item) ? '申请开通' : '条件不满足'
}

const onPledge = (item: PledgeClassItem) => {
  if (item.is_pledged) {
    Message.warning('您已开通该密价，生效中')
    return
  }
  if (!hasEligibleRule(item)) {
    Message.warning('您暂不满足开通条件')
    return
  }

  currentItem.value = item
  result.value = null

  // 有多条符合条件的规则时，默认选第一条
  const eligible = item.rules
    .map((rule, index) => ({ ...rule, originalIndex: index }))
    .filter((r) => r.eligible)

  if (eligible.length > 0) {
    selectedRuleIndex.value = eligible[0].originalIndex
  }

  pledgeModalVisible.value = true
}

const pledgeModalClose = () => {
  pledgeModalVisible.value = false
  setTimeout(() => {
    result.value = null
    currentItem.value = null
    selectedRuleIndex.value = 0
  }, 300)
}

const onPledgeConfirm = async (done: (val: boolean) => void) => {
  if (!currentItem.value) {
    done(false)
    return
  }
  try {
    await pledgeClassAPI.pledge(currentItem.value.id, selectedRuleIndex.value)
    Message.success('开通成功')
    pledgeModalVisible.value = false
    setTimeout(() => {
      result.value = null
      currentItem.value = null
      selectedRuleIndex.value = 0
    }, 300)
    loadConfigList()
    done(true)
  } catch {
    done(false)
  }
}

const openPurchase = (item: PledgeClassItem) => {
  if (!item.purchase_options.length) {
    Message.warning('该活动暂无可购买套餐')
    return
  }
  purchaseItem.value = item
  selectedPurchaseIndex.value = 0
  purchaseModalVisible.value = true
}

const closePurchase = () => {
  purchaseModalVisible.value = false
  setTimeout(() => {
    purchaseItem.value = null
    selectedPurchaseIndex.value = 0
  }, 300)
}

const onPurchaseConfirm = async (done: (val: boolean) => void) => {
  if (!purchaseItem.value || !selectedPurchaseOption.value) {
    done(false)
    return
  }
  try {
    const res = await pledgeClassAPI.purchase(
      purchaseItem.value.id,
      selectedPurchaseIndex.value,
      selectedPurchaseOption.value
    )
    Message.success(`购买成功，权益有效至 ${res.data.expire_time}`)
    purchaseModalVisible.value = false
    purchaseItem.value = null
    selectedPurchaseIndex.value = 0
    await loadConfigList()
    done(true)
  } catch {
    done(false)
  }
}

onMounted(() => {
  loadConfigList()
})
</script>

<style lang="scss" scoped>
.pledge-page {
  width: 100%;
  height: 100%;
  padding-right: 2px;
  margin: 0 auto;
  overflow-y: auto;
}

.pledge-notice {
  display: flex;
  gap: 24px;
  align-items: center;
  justify-content: space-between;
  padding: 20px 24px;
  margin-bottom: 20px;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}

.notice-heading {
  display: flex;
  gap: 12px;
  align-items: center;
  min-width: 260px;
}

.notice-icon {
  display: flex;
  flex: 0 0 42px;
  align-items: center;
  justify-content: center;
  width: 42px;
  height: 42px;
  font-size: 22px;
  color: rgb(var(--arcoblue-6));
  background: rgb(var(--arcoblue-1));
  border-radius: 8px;
}

.notice-title {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  line-height: 26px;
  color: var(--color-text-1);
  letter-spacing: 0;
}

.notice-subtitle {
  margin: 2px 0 0;
  font-size: 13px;
  line-height: 20px;
  color: var(--color-text-3);
}

.notice-points {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 20px;
  justify-content: flex-end;
  font-size: 13px;
  color: var(--color-text-2);

  span {
    display: inline-flex;
    gap: 6px;
    align-items: center;
    white-space: nowrap;
  }

  svg {
    font-size: 15px;
    color: var(--color-text-3);
  }
}

.section-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;

  > div {
    display: flex;
    gap: 10px;
    align-items: baseline;
  }

  h3 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
    line-height: 24px;
    color: var(--color-text-1);
    letter-spacing: 0;
  }

  span {
    font-size: 12px;
    color: var(--color-text-4);
  }
}

.pledge-spin {
  display: block;
  min-height: 200px;
}

.pledge-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: 16px;
}

.pledge-card {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
  padding: 20px;
  overflow: hidden;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  transition: border-color 0.2s, box-shadow 0.2s, transform 0.2s;

  &::before {
    position: absolute;
    top: 0;
    right: 0;
    left: 0;
    height: 3px;
    content: '';
    background: var(--color-border-2);
  }

  &--active::before {
    background: rgb(var(--green-6));
  }

  &--available::before {
    background: rgb(var(--arcoblue-6));
  }

  &:hover {
    border-color: var(--color-border-3);
    box-shadow: 0 8px 24px -16px rgb(0 0 0 / 35%);
    transform: translateY(-1px);
  }

  &__top {
    display: flex;
    gap: 12px;
    align-items: center;
    justify-content: space-between;
    padding-bottom: 12px;
    border-bottom: 1px solid var(--color-border-2);
  }

  &__identity {
    display: flex;
    gap: 10px;
    align-items: center;
    min-width: 0;
  }

  &__mark {
    display: flex;
    flex: 0 0 36px;
    align-items: center;
    justify-content: center;
    width: 36px;
    height: 36px;
    font-size: 17px;
    color: rgb(var(--orange-6));
    background: rgb(var(--orange-1));
    border-radius: 8px;
  }

  &__name {
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 16px;
    font-weight: 600;
    line-height: 22px;
    color: var(--color-text-1);
    white-space: nowrap;
  }

  &__meta {
    margin-top: 2px;
    font-size: 12px;
    line-height: 18px;
    color: var(--color-text-4);
  }

  &__expire-wrap {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 12px;
    background: var(--color-fill-1);
    border-radius: 6px;
  }

  &__expire {
    display: flex;
    gap: 6px;
    align-items: center;
    font-size: 13px;
    font-weight: 500;
    color: var(--color-text-2);

    &.expire--warning {
      color: var(--color-warning-6);
    }
  }
}

.auto-review-tip {
  font-size: 12px;
  line-height: 18px;
  color: var(--color-warning-6);
}

.purchase-activity-tag {
  margin-top: 5px;
}

.pledge-card__actions {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;

  > :only-child {
    grid-column: 1 / -1;
  }
}

.rules-list {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 10px;
}

.rule-item {
  display: flex;
  gap: 10px;
  padding: 12px;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 6px;

  &.rule-eligible {
    background: rgb(var(--green-1));
    border-color: rgb(var(--green-2));

    .rule-status {
      color: rgb(var(--green-6));
    }
  }

  &.rule-not-eligible {
    color: var(--color-text-4);
    background: var(--color-fill-1);

    .rule-status {
      color: var(--color-text-4);
    }
  }
}

.rule-status {
  flex-shrink: 0;
  padding-top: 1px;
  font-size: 16px;
  color: var(--color-text-4);
}

.rule-desc {
  flex: 1;
  min-width: 0;
  font-size: 13px;
  line-height: 1.6;
  color: var(--color-text-2);
}

.rule-condition {
  overflow-wrap: anywhere;
}

.rule-grant {
  margin-top: 3px;
  font-size: 12px;
  font-weight: 500;
  color: rgb(var(--green-7));
}

.expire-label {
  font-size: 12px;
  color: var(--color-text-3);
}

.pledge-empty {
  padding: 100px 0;
}

.pledge-card__badge {
  flex-shrink: 0;
  padding: 4px 10px;
  font-size: 12px;
  color: var(--color-text-3);
  background: var(--color-fill-2);
  border-radius: 4px;

  &.badge--expiring {
    color: rgb(var(--orange-7));
    background: rgb(var(--orange-1));
  }

  &.badge--active {
    color: rgb(var(--green-7));
    background: rgb(var(--green-1));
  }

  &.badge--available {
    color: rgb(var(--arcoblue-7));
    background: rgb(var(--arcoblue-1));
  }
}

/* 弹窗样式 */
.confirm-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.confirm-info-card {
  padding: 12px 16px;
  background: var(--color-fill-1);
  border-radius: 4px;
}

.confirm-row {
  display: flex;
  justify-content: space-between;
  padding: 8px 0;
  border-bottom: 1px dashed var(--color-border-2);

  &:last-child {
    padding-bottom: 0;
    border-bottom: none;
  }

  &:first-child {
    padding-top: 0;
  }
}

.confirm-label {
  font-size: 14px;
  color: var(--color-text-3);
}

.confirm-value {
  font-weight: 500;
  color: var(--color-text-1);

  &.expire-time {
    color: var(--color-warning-6);
  }
}

.rule-select-section,
.selected-rule-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.section-title {
  font-size: 14px;
  font-weight: 500;
  color: var(--color-text-1);
}

.rule-radio-group {
  width: 100%;
}

.rule-radio-item {
  width: 100%;
  padding: 12px;
  margin-bottom: 8px;
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
  transition: all 0.2s;

  &:hover {
    background: var(--color-primary-light-1);
    border-color: var(--color-primary-6);
  }
}

.rule-radio-content {
  font-size: 13px;
  line-height: 1.6;
  color: var(--color-text-2);
}

.rule-grant-inline {
  margin-left: 4px;
  font-weight: 500;
  color: var(--color-primary-6);
}

.selected-rule-card {
  padding: 16px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--color-text-2);
  background: var(--color-primary-light-1);
  border: 1px solid var(--color-primary-light-3);
  border-radius: 6px;
}

.selected-rule-grant {
  margin-top: 8px;
  font-size: 14px;
  font-weight: 500;
  color: var(--color-primary-6);
}

.confirm-warning {
  display: flex;
  align-items: center;
  padding: 10px;
  font-size: 13px;
  color: var(--color-warning-6);
  background: var(--color-warning-light-1);
  border-radius: 4px;
}

.purchase-modal-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.purchase-option-group {
  width: 100%;
}

.purchase-option-radio {
  width: 100%;
  min-height: 48px;
  padding: 12px 14px;
  margin-bottom: 8px;
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
  transition: background-color 0.2s, border-color 0.2s;

  &:hover {
    background: rgb(var(--orange-1));
    border-color: rgb(var(--orange-3));
  }
}

.purchase-option-content {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  min-width: 240px;
}

.purchase-option-days {
  font-weight: 500;
  color: var(--color-text-1);
}

.purchase-option-price {
  font-size: 16px;
  font-weight: 600;
  color: rgb(var(--orange-7));
}

.purchase-summary {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 12px 14px;
  color: var(--color-text-2);
  background: var(--color-fill-1);
  border-radius: 6px;

  strong {
    font-size: 20px;
    color: rgb(var(--orange-7));
  }
}

@media (width <= 900px) {
  .pledge-notice {
    flex-direction: column;
    gap: 16px;
    align-items: flex-start;
  }

  .notice-points {
    justify-content: flex-start;
  }
}

@media (width <= 600px) {
  .pledge-page {
    height: auto;
    padding-right: 0;
    overflow: visible;
  }

  .pledge-notice {
    padding: 16px;
    margin-bottom: 18px;
  }

  .notice-heading {
    min-width: 0;
  }

  .notice-points {
    display: grid;
    grid-template-columns: 1fr;
    width: 100%;
  }

  .pledge-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .pledge-card {
    padding: 18px 16px;
  }

  .pledge-card__top {
    align-items: flex-start;
  }

  .confirm-row {
    gap: 16px;
  }

  .pledge-card__actions {
    grid-template-columns: minmax(0, 1fr);
  }

  .purchase-option-content {
    min-width: 0;
  }
}
</style>
