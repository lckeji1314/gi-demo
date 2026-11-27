<template>
  <div class="panel-content agent-recharge-panel">
    <div class="section-title">代理充值配置</div>
    <a-form
      :model="form"
      :layout="isMobile ? 'vertical' : 'horizontal'"
      :label-col="isMobile ? undefined : { md: 5, sm: 7 }"
      :wrapper-col="isMobile ? undefined : { md: 17, sm: 17 }"
      size="large"
      class="elegant-form agent-recharge-form"
    >
      <a-card class="agent-config-card" :bordered="false">
        <template #title>基础配置</template>
        <a-grid :cols="{ xs: 1, sm: 1, md: 2 }" :col-gap="20" :row-gap="4" class="agent-form-grid">
          <a-grid-item>
            <a-form-item label="在线充值开关">
              <a-switch v-model="form.enabled" />
            </a-form-item>
          </a-grid-item>
        </a-grid>

        <a-grid v-if="form.enabled" :cols="{ xs: 1, sm: 1, md: 2 }" :col-gap="20" :row-gap="4" class="agent-form-grid">
          <a-grid-item>
            <a-form-item label="易支付ID">
              <a-input v-model="form.epayPid" placeholder="请输入易支付商户ID" allow-clear />
            </a-form-item>
          </a-grid-item>
          <a-grid-item>
            <a-form-item label="最低充值金额">
              <a-input-number v-model="form.payMin" :min="0" placeholder="请输入最低充值金额" hide-button style="width: 100%" />
            </a-form-item>
          </a-grid-item>
          <a-grid-item>
            <a-form-item label="易支付网址">
              <a-input v-model="form.epayApi" placeholder="例如：https://pay.example.com" allow-clear />
            </a-form-item>
          </a-grid-item>
          <a-grid-item>
            <a-form-item label="易支付密钥">
              <a-input-password v-model="form.epayKey" placeholder="请输入易支付密钥" allow-clear autocomplete="new-password" />
            </a-form-item>
          </a-grid-item>
        </a-grid>

        <a-grid v-if="form.enabled" :cols="{ xs: 1, sm: 1, md: 2 }" :col-gap="20" :row-gap="4" class="agent-form-grid">
          <a-grid-item>
            <a-form-item label="支付方式">
              <a-space wrap>
                <a-checkbox v-model="form.payMethods.qq">QQ</a-checkbox>
                <a-checkbox v-model="form.payMethods.wechat">微信</a-checkbox>
                <a-checkbox v-model="form.payMethods.alipay">支付宝</a-checkbox>
              </a-space>
            </a-form-item>
          </a-grid-item>
        </a-grid>
      </a-card>

      <a-card v-if="form.enabled" class="agent-config-card" :bordered="false">
        <template #title>赠送规则</template>
        <slot name="bonus-rules" />
      </a-card>

      <div class="form-actions-left agent-form-actions">
        <a-button type="primary" size="large" :loading="saving" class="submit-btn" @click="emit('save')">
          保存充值配置
        </a-button>
      </div>
    </a-form>
  </div>
</template>

<script setup lang="ts">
interface AgentRechargeForm {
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
}

interface Props {
  form: AgentRechargeForm
  isMobile: boolean
  saving: boolean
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

.agent-recharge-panel .section-title {
  margin-bottom: 24px;
  font-size: 16px;
  font-weight: 600;
  color: var(--color-text-1);
}

.agent-config-card {
  margin-bottom: 20px;
  background: var(--color-fill-1);
}

.agent-form-grid {
  width: 100%;
}

.agent-form-actions {
  margin-top: 24px;
}

.submit-btn {
  min-width: 120px;
}

@media screen and (width <= 768px) {
  .panel-content {
    padding: 16px;
  }

  .submit-btn {
    width: 100%;
  }
}
</style>
