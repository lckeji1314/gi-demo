<template>
  <GiPageLayout margin>
    <div class="mall-config-page">
      <a-row :gutter="24">
        <a-col :xs="24" :sm="24" :lg="12">
          <a-space direction="vertical" fill size="large">
<!-- 商城信息（基本信息 + 域名管理合并） -->
            <a-card title="商城信息" class="arco-custom-card">
              <template #extra>
                <a-tag color="green" size="small">商城展示</a-tag>
              </template>
              <a-form :model="form" layout="vertical">
                <a-form-item label="商城名称" field="mall_name">
                  <a-input v-model="form.basic.mall_name" placeholder="请输入商城名称，将展示给顾客" :max-length="30" show-word-limit allow-clear>
                    <template #prefix><IconApps /></template>
                  </a-input>
                </a-form-item>

                <a-form-item label="客服公告" field="mall_notice">
                  <a-textarea v-model="form.basic.mall_notice" placeholder="请输入客服公告内容，将展示给顾客" :max-length="500" show-word-limit :rows="4" allow-clear />
                </a-form-item>

                <a-form-item label="随机下单通知" field="show_fake_orders" tooltip="开启后，商城首页将滚动展示随机生成的用户下单信息（非真实订单），营造商城热度氛围">
                  <a-space>
                    <a-switch v-model="form.basic.show_fake_orders" :checked-value="1" :unchecked-value="0" />
                    <span style="font-size: 13px; color: var(--color-text-3);">
                      {{ form.basic.show_fake_orders === 1 ? '已开启：首页滚动展示模拟下单信息' : '已关闭' }}
                    </span>
                  </a-space>
                </a-form-item>

                <!-- 域名配置（来自系统配置 mall_domains） -->
                <a-divider style="margin-top: 8px; margin-bottom: 20px;">
                  <span style="font-size: 13px; color: var(--color-text-3);">接单商城域名</span>
                </a-divider>

                <a-alert type="info" style="margin-bottom: 16px;">
                  <template #title>域名格式说明</template>
                  请输入域名前缀，系统将自动拼接为完整域名，例如：输入 <b>mystore</b> 选择 <b>*.wkxuexi.com</b>，结果为 <b>mystore.wkxuexi.com</b>
                </a-alert>

                <a-form-item label="域名前缀" field="domain_prefix">
                  <a-input
                    v-model="domainPrefix"
                    placeholder="请输入域名前缀，如 mystore"
                    allow-clear
                    :disabled="mallDomains.length === 0"
                    @blur="handleDomainPrefixChange"
                  >
                    <template #prefix><IconLink /></template>
                  </a-input>
                </a-form-item>

                <a-form-item label="域名后缀" field="domain_suffix">
                  <a-select
                    v-if="mallDomains.length > 1"
                    v-model="domainSuffix"
                    placeholder="请选择域名后缀"
                    :options="domainSuffixOptions"
                    @change="handleDomainSuffixChange"
                  />
                  <a-input
                    v-else-if="mallDomains.length === 1"
                    :model-value="mallDomains[0]"
                    readonly
                    placeholder="仅有一个可用域名后缀"
                  >
                    <template #prefix><IconLink /></template>
                  </a-input>
                  <a-alert v-else type="warning">
                    暂无可用的泛解析域名，请联系管理员在系统配置中添加（mall_domains）
                  </a-alert>
                </a-form-item>

                <a-form-item label="完整商城地址" field="store_domain">
                  <a-input
                    :model-value="fullStoreDomain"
                    placeholder="拼接后的完整域名地址"
                    readonly
                  >
                    <template #prefix><IconLink /></template>
                  </a-input>
                </a-form-item>
              </a-form>
            </a-card>
</a-space>
        </a-col>

        <a-col :xs="24" :sm="24" :lg="12">
          <a-space direction="vertical" fill size="large">
<a-card title="易支付配置" class="arco-custom-card">
              <template #extra>
                <a-tag color="arcoblue" size="small">必填配置</a-tag>
              </template>
              <a-form :model="form" layout="vertical">
                <a-form-item label="易支付网址" field="epay_url" tooltip="易支付接口地址，如：https://pay.xxx.com">
                  <a-input v-model="form.pay.epay_url" placeholder="请输入易支付网址，例如：https://api.xpay.zzz/pay" allow-clear>
                    <template #prefix><IconLink /></template>
                  </a-input>
                </a-form-item>
                <a-form-item label="商户 ID" field="epay_pid" tooltip="在易支付后台获取的商户ID">
                  <a-input v-model="form.pay.epay_pid" placeholder="请输入易支付商户ID" allow-clear>
                    <template #prefix><IconSafe /></template>
                  </a-input>
                </a-form-item>
                <a-form-item label="商户 KEY" field="epay_key" tooltip="在易支付后台获取的商户KEY">
                  <a-input-password v-model="form.pay.epay_key" placeholder="请输入易支付商户KEY" allow-clear autocomplete="new-password">
                    <template #prefix><IconLock /></template>
                  </a-input-password>
                </a-form-item>
              </a-form>
            </a-card>

            <a-card title="支付通道开启" class="arco-custom-card">
              <template #extra>
                <a-tag color="orange" size="small">多选配置</a-tag>
              </template>

              <a-alert type="info" style="margin-bottom: 16px;">
                开启需要先在左侧完成"易支付配置"，未开启的支付方式将不对顾客展示。
              </a-alert>

              <a-list :bordered="false" class="pay-list">
                <a-list-item>
                  <a-list-item-meta title="支付宝">
                    <template #avatar>
                      <GiSvgIcon name="alipay" :size="28" />
                    </template>
                  </a-list-item-meta>
                  <template #actions>
                    <a-switch v-model="form.pay.pay_alipay" :checked-value="1" :unchecked-value="0" />
                  </template>
                </a-list-item>

                <a-list-item>
                  <a-list-item-meta title="微信支付">
                    <template #avatar>
                      <GiSvgIcon name="wechat" :size="28" />
                    </template>
                  </a-list-item-meta>
                  <template #actions>
                    <a-switch v-model="form.pay.pay_wxpay" :checked-value="1" :unchecked-value="0" />
                  </template>
                </a-list-item>

                <a-list-item>
                  <a-list-item-meta title="QQ 支付">
                    <template #avatar>
                      <GiSvgIcon name="qq" :size="28" />
                    </template>
                  </a-list-item-meta>
                  <template #actions>
                    <a-switch v-model="form.pay.pay_qqpay" :checked-value="1" :unchecked-value="0" />
                  </template>
                </a-list-item>
              </a-list>
            </a-card>
</a-space>
        </a-col>
      </a-row>

      <div class="form-actions">
        <a-button type="primary" size="large" :loading="saving" @click="handleSave">
          <template #icon><IconSave /></template>
          保存配置
        </a-button>
      </div>
    </div>
  </GiPageLayout>
</template>

<script setup lang="ts">
import type { MallConfig, MallConfigSavePayload } from '@/apis/mall/type'
import { Message } from '@arco-design/web-vue'
import { IconApps, IconLink, IconLock, IconSafe, IconSave } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { mallAPI } from '@/apis/mall'

defineOptions({ name: 'MallMallConfig' })

// 商城域名后缀列表（来自系统配置）
const mallDomains = ref<string[]>([])

// 域名前缀（用户输入）
const domainPrefix = ref('')

// 域名后缀（用户选择）
const domainSuffix = ref('')

// 计算完整商城域名
const fullStoreDomain = computed(() => {
  if (!domainPrefix.value.trim() || !domainSuffix.value) {
    return ''
  }
  const prefix = domainPrefix.value.trim().replace(/\.+$/, '')
  return `${prefix}.${domainSuffix.value.replace(/^\*\./, '')}`
})

// 域名后缀选择项
const domainSuffixOptions = computed(() =>
  mallDomains.value.map((d) => ({ label: d, value: d }))
)

// 域名前缀变化时，自动拼装 store_domain
const handleDomainPrefixChange = () => { /* computed 自动更新 */ }

// 域名后缀变化时，重拼装 store_domain
const handleDomainSuffixChange = () => { /* 重新计算即可 */ }

// 表单数据
const form = reactive<MallConfig>({
  basic: { mall_name: '', mall_notice: '', show_fake_orders: 0 },
  pay: {
    epay_url: '',
    epay_pid: '',
    epay_key: '',
    pay_alipay: 0,
    pay_wxpay: 0,
    pay_qqpay: 0
  },
  mall_domains: [],
  store_domain: ''
})

const saving = ref(false)

// 加载配置
const loadConfig = async () => {
  try {
    const res = await mallAPI.getConfig()
    const data = (res as unknown as { data: MallConfig }).data

    form.basic = data.basic || { mall_name: '', mall_notice: '', show_fake_orders: 0 }
    if (typeof form.basic.show_fake_orders !== 'number') {
      form.basic.show_fake_orders = 0
    }
    form.pay = data.pay || {
      epay_url: '',
      epay_pid: '',
      epay_key: '',
      pay_alipay: 0,
      pay_wxpay: 0,
      pay_qqpay: 0
    }
    mallDomains.value = data.mall_domains || []

    if (data.store_domain) {
      form.store_domain = data.store_domain
      if (mallDomains.value.length === 1) {
        domainSuffix.value = mallDomains.value[0]
        const suffix = mallDomains.value[0].replace(/^\*\./, '')
        if (data.store_domain.endsWith(suffix)) {
          domainPrefix.value = data.store_domain.slice(0, data.store_domain.length - suffix.length).replace(/\.$/, '')
        }
      } else if (mallDomains.value.length > 1) {
        for (const d of mallDomains.value) {
          const suffix = d.replace(/^\*\./, '')
          if (data.store_domain.endsWith(suffix)) {
            domainSuffix.value = d
            domainPrefix.value = data.store_domain.slice(0, data.store_domain.length - suffix.length).replace(/\.$/, '')
            break
          }
        }
      }
    } else if (mallDomains.value.length === 1) {
      domainSuffix.value = mallDomains.value[0]
    }
  } catch {
    // 错误消息由 http 拦截器统一提示
  }
}

// 保存配置
const handleSave = async () => {
  saving.value = true
  try {
    const payload: Partial<MallConfigSavePayload> = {
      basic: form.basic,
      pay: form.pay,
      store_domain: fullStoreDomain.value
    }
    await mallAPI.saveConfig(payload, { silent: true })
    form.store_domain = fullStoreDomain.value
    Message.success('保存成功')
  } catch (err: unknown) {
    const msg = (err as Error).message || ''
    if (msg.includes('域名已被')) {
      Message.error('该商城域名已被其他用户使用，请换一个')
    } else {
      Message.error('保存失败，请重试')
    }
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  loadConfig()
})
</script>

<style lang="scss" scoped>
.mall-config-page {
  padding-bottom: 24px;
}

.arco-custom-card {
  height: 100%;
  border: none;
  border-radius: 8px;
  box-shadow: 0 2px 8px var(--color-fill-2);
}

.pay-list {
  :deep(.arco-list-item) {
    padding: 16px 20px;
    margin-bottom: 8px;
    background-color: var(--color-bg-1);
    border: 1px solid transparent;
    border-radius: 8px;
    transition: all 0.2s;

    &:hover {
      background-color: var(--color-fill-1);
    }
  }
}

.form-actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 24px;
}
</style>
