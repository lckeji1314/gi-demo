<template>
  <div class="system-config-form">
    <a-tabs v-mobile-tabs default-active-key="basic" size="large" class="config-tabs gi-mobile-tabs" animation>
      <a-tab-pane v-for="group in configGroups" :key="group.key" :title="group.title">
        <div class="tab-pane-wrapper">
          <a-form :model="formModel" layout="vertical" class="config-form">
            <a-grid
              :cols="{ xs: 1, sm: 1, md: 1, lg: 2 }"
              :col-gap="24"
              :row-gap="0"
              class="fields-grid"
              :class="{ 'fields-grid--compact': group.fields.length === 1 }"
            >
              <a-grid-item v-for="field in visibleFields(group)" :key="field.key">
                <a-form-item :field="field.key" :label="field.label" :tooltip="field.tooltip">
                  <template v-if="field.key === 'logo'">
                    <div class="logo-upload-wrapper">
                      <a-input v-model="formModel.logo" placeholder="请输入或上传图片" allow-clear />
                      <a-upload :custom-request="handleUpload" :show-file-list="false">
                        <template #upload-button>
                          <a-button type="outline">
                            <template #icon><IconUpload /></template>
                            上传
                          </a-button>
                        </template>
                      </a-upload>
                      <a-avatar v-if="formModel.logo" :size="36" shape="square" class="logo-preview">
                        <img :src="formModel.logo" alt="logo" />
                      </a-avatar>
                    </div>
                  </template>

                  <template v-else-if="field.key === 'mall_domains'">
                    <a-input
                      v-model="formModel.mall_domains"
                      placeholder="请输入泛解析域名，多个用英文逗号分隔"
                      allow-clear
                    />
                  </template>

                  <template v-else-if="field.key === 's3_secret_key'">
                    <a-input-password
                      v-model="formModel.s3_secret_key"
                      autocomplete="new-password"
                      :placeholder="s3SecretConfigured ? '已保存密钥，留空保留；填写新值可更换' : '请输入 S3 Secret Key'"
                    />
                  </template>

                  <template v-else-if="field.key === 'turnstile_secret_key'">
                    <a-input-password
                      v-model="formModel.turnstile_secret_key"
                      autocomplete="new-password"
                      :placeholder="turnstileSecretConfigured ? '已保存密钥，留空保留；填写新值可更换' : '请输入 Cloudflare Secret Key'"
                    />
                  </template>

                  <template v-else>
                    <component
                      :is="field.component"
                      v-model="formModel[field.key]"
                      :placeholder="field.component === Select ? `请选择${field.label}` : `请输入${field.label}`"
                      v-bind="field.props || {}"
                      :style="{ width: field.component === Switch ? 'auto' : '100%' }"
                    />
                  </template>
                </a-form-item>
              </a-grid-item>
            </a-grid>

            <a-alert v-if="group.key === 'captcha' && formModel.captcha_type === 'turnstile'" class="config-alert">
              应用于密码登录、邀请码注册及找回密码发送验证码。点击提交后自动验证，仅需交互时弹窗，
              请在 Cloudflare 使用 Managed（托管）模式。请填写现有组件的密钥和本站访问域名，
              并在 Cloudflare 中允许这些域名。生产环境请勿填写 localhost 或 127.0.0.1。
              Secret Key 保存后不会回显，留空会保留已保存的密钥。
            </a-alert>

            <template v-if="group.key === 'api'">
              <section class="config-section cache-section">
                <div class="section-heading">查课缓存</div>
                <div class="cache-controls">
                  <a-form-item label="开启查课缓存" class="cache-switch-field">
                    <a-switch v-model="formModel.cache_course_switch" type="round" />
                  </a-form-item>
                </div>

                <div v-show="formModel.cache_course_switch" class="cache-details">
                  <a-form-item label="缓存有效期（秒）" class="cache-duration-field">
                    <a-input-number v-model="formModel.cache_course_time" :min="0" placeholder="建议60-300秒" />
                  </a-form-item>
                  <a-alert type="success" class="config-alert">
                    <template #title>缓存状态：运行中</template>
                    <ul class="alert-list">
                      <li>相同账号密码平台查询将在 <b>{{ formModel.cache_course_time || 180 }}秒</b> 内直接返回缓存结果。</li>
                      <li>可大幅提升查询速度，减少接口调用频率。</li>
                      <li>建议设置 60~300 秒（1~5分钟），时间过长可能导致数据不及时。</li>
                    </ul>
                  </a-alert>
                </div>
              </section>
            </template>

            <template v-if="group.key === 'storage'">
              <section class="config-section storage-section">
                <div class="section-heading">连通性检测</div>
                <a-alert class="config-alert">
                  保存配置后点击测试，服务端会使用已保存的配置对存储桶执行一次 HeadBucket。
                  测试只验证地址、区域、桶名与密钥是否可用，不会上传任何文件。
                  启用 S3 后，浏览器会使用预签名地址直接上传；请在桶 CORS 中允许本站域名通过 PUT 上传。
                  关闭 S3 时，图库、头像与聊天附件继续保存在本机服务器目录。
                </a-alert>
                <a-space>
                  <a-button type="primary" :loading="s3Testing" @click="handleTestS3">测试连接</a-button>
                  <span v-if="s3Status?.enabled" class="storage-status">当前：{{ s3Status.bucket }}（{{ s3Status.region }}）</span>
                </a-space>
              </section>
            </template>

            <template v-if="group.key === 'payment'">
              <section class="config-section bonus-section usdt-bonus-section">
                <div class="section-heading">USDT 支付赠送（独立配置）</div>
                <a-alert type="normal" class="config-alert">
                  USDT 使用下面单独的赠送规则；不配置或关闭时，USDT 充值不赠送。易支付规则不受影响。
                </a-alert>
                <div class="rule-group">
                  <div class="rule-header"><div class="rule-title"><a-switch v-model="formModel.usdt_bonus_weekday_switch" size="small" /><span>星期特殊赠送</span></div></div>
                  <div v-show="formModel.usdt_bonus_weekday_switch" class="rule-body">
                    <a-checkbox-group v-model="formModel.usdt_bonus_weekdays" :options="weekdayOptions" />
                    <div v-for="(item, index) in formModel.usdt_bonus_weekday_rules" :key="`uw${index}`" class="rule-item">
                      <a-grid :cols="{ xs: 1, sm: 2, lg: 3 }" :col-gap="12" :row-gap="12" class="rule-fields">
                        <a-input-number v-model="item.amount" placeholder="满多少元" hide-button />
                        <a-input-number v-model="item.ratio" :step="0.01" placeholder="比例，如1.1" hide-button />
                        <a-input v-model="item.desc" placeholder="规则说明" allow-clear />
                      </a-grid>
                      <a-button type="text" status="danger" aria-label="删除USDT星期规则" @click="removeRule('usdt_bonus_weekday_rules', index)"><IconDelete /></a-button>
                    </div>
                    <a-button type="dashed" long class="add-btn" @click="addRule('usdt_bonus_weekday_rules')"><template #icon><IconPlus /></template>新增 USDT 星期规则</a-button>
                  </div>
                </div>
                <div class="rule-group">
                  <div class="rule-header"><div class="rule-title"><a-switch v-model="formModel.usdt_bonus_date_switch" size="small" /><span>日期范围特殊赠送</span></div></div>
                  <div v-show="formModel.usdt_bonus_date_switch" class="rule-body">
                    <div v-for="(item, index) in formModel.usdt_bonus_date_rules" :key="`ud${index}`" class="rule-item">
                      <a-grid :cols="{ xs: 1, sm: 2, lg: 5 }" :col-gap="12" :row-gap="12" class="rule-fields">
                        <a-date-picker v-model="item.startDate" placeholder="开始日期" />
                        <a-date-picker v-model="item.endDate" placeholder="结束日期" />
                        <a-input-number v-model="item.amount" placeholder="满多少元" hide-button />
                        <a-input-number v-model="item.ratio" :step="0.01" placeholder="比例" hide-button />
                        <a-input v-model="item.desc" placeholder="规则说明" allow-clear />
                      </a-grid>
                      <a-button type="text" status="danger" aria-label="删除USDT日期规则" @click="removeRule('usdt_bonus_date_rules', index)"><IconDelete /></a-button>
                    </div>
                    <a-button type="dashed" long class="add-btn" @click="addRule('usdt_bonus_date_rules')"><template #icon><IconPlus /></template>新增 USDT 日期规则</a-button>
                  </div>
                </div>
                <div class="rule-group">
                  <div class="rule-header"><div class="rule-title"><span>USDT 常规阶梯赠送</span></div></div>
                  <div class="rule-body">
                    <div v-for="(item, index) in formModel.usdt_bonus_normal_rules" :key="`un${index}`" class="rule-item">
                      <a-grid :cols="{ xs: 1, sm: 2, lg: 4 }" :col-gap="12" :row-gap="12" class="rule-fields">
                        <a-input-number v-model="item.minAmount" placeholder="最小金额" hide-button />
                        <a-input-number v-model="item.maxAmount" placeholder="最大金额" hide-button />
                        <a-input-number v-model="item.ratio" :step="0.01" placeholder="比例" hide-button />
                        <a-input v-model="item.desc" placeholder="规则说明" allow-clear />
                      </a-grid>
                      <a-button type="text" status="danger" aria-label="删除USDT阶梯规则" @click="removeRule('usdt_bonus_normal_rules', index)"><IconDelete /></a-button>
                    </div>
                    <a-button type="dashed" long class="add-btn" @click="addRule('usdt_bonus_normal_rules')"><template #icon><IconPlus /></template>新增 USDT 阶梯规则</a-button>
                  </div>
                </div>
              </section>
              <section class="config-section bonus-section">
                <div class="section-heading">充值赠送活动</div>
                <a-alert type="warning" class="config-alert bonus-alert">
                  <template #title>赠送规则说明</template>
                  <ol class="alert-list">
                    <li><b>赠送比例：</b> 1.1表示充100得110，1.2表示充100得120。</li>
                    <li><b>优先级：</b> 日期范围 = 星期特殊 > 普通规则。日期范围和星期可同时开启，按当前日期自动匹配。</li>
                    <li><b>普通规则：</b> 按金额区间从小到大匹配，建议区间不要重叠。</li>
                  </ol>
                </a-alert>

                <div class="rule-group">
                  <div class="rule-header">
                    <div class="rule-title">
                      <a-switch v-model="formModel.bonus_weekday_switch" size="small" />
                      <span>星期特殊日期赠送</span>
                    </div>
                    <a-tag color="red" size="small">高优先级</a-tag>
                  </div>

                  <div v-show="formModel.bonus_weekday_switch" class="rule-body">
                    <a-form-item label="生效星期" class="weekday-field">
                      <a-checkbox-group v-model="formModel.bonus_weekdays" :options="weekdayOptions" />
                    </a-form-item>

                    <div class="rule-list">
                      <TransitionGroup name="list">
                        <div v-for="(item, index) in formModel.bonus_weekday_rules" :key="`wk${index}`" class="rule-item">
                          <a-grid :cols="{ xs: 1, sm: 2, lg: 3 }" :col-gap="12" :row-gap="12" class="rule-fields">
                            <a-grid-item>
                              <a-input-number v-model="item.amount" placeholder="充值金额" hide-button>
                                <template #prefix>满￥</template>
                              </a-input-number>
                            </a-grid-item>
                            <a-grid-item>
                              <a-input-number v-model="item.ratio" :step="0.01" placeholder="例如1.25" hide-button>
                                <template #prefix>比例</template>
                              </a-input-number>
                            </a-grid-item>
                            <a-grid-item><a-input v-model="item.desc" placeholder="规则说明 (选填)" allow-clear /></a-grid-item>
                          </a-grid>
                          <a-button
                            type="text"
                            status="danger"
                            shape="circle"
                            aria-label="删除星期赠送规则"
                            @click="removeRule('bonus_weekday_rules', index)"
                          >
                            <IconDelete />
                          </a-button>
                        </div>
                      </TransitionGroup>
                      <a-button type="dashed" long class="add-btn" @click="addRule('bonus_weekday_rules')">
                        <template #icon><IconPlus /></template>
                        新增星期赠送规则
                      </a-button>
                    </div>
                  </div>
                </div>

                <div class="rule-group">
                  <div class="rule-header">
                    <div class="rule-title">
                      <a-switch v-model="formModel.bonus_date_switch" size="small" />
                      <span>日期范围特殊赠送</span>
                    </div>
                    <a-tag color="red" size="small">高优先级</a-tag>
                  </div>
                  <div v-show="formModel.bonus_date_switch" class="rule-body">
                    <div class="rule-list">
                      <TransitionGroup name="list">
                        <div v-for="(item, index) in formModel.bonus_date_rules" :key="`dt${index}`" class="rule-item">
                          <a-grid :cols="{ xs: 1, sm: 2, lg: 5 }" :col-gap="12" :row-gap="12" class="rule-fields">
                            <a-grid-item><a-date-picker v-model="item.startDate" placeholder="开始日期" style="width: 100%" /></a-grid-item>
                            <a-grid-item><a-date-picker v-model="item.endDate" placeholder="结束日期" style="width: 100%" /></a-grid-item>
                            <a-grid-item>
                              <a-input-number v-model="item.amount" placeholder="金额" hide-button>
                                <template #prefix>满￥</template>
                              </a-input-number>
                            </a-grid-item>
                            <a-grid-item>
                              <a-input-number v-model="item.ratio" :step="0.01" placeholder="例1.25" hide-button>
                                <template #prefix>比例</template>
                              </a-input-number>
                            </a-grid-item>
                            <a-grid-item><a-input v-model="item.desc" placeholder="说明" allow-clear /></a-grid-item>
                          </a-grid>
                          <a-button
                            type="text"
                            status="danger"
                            shape="circle"
                            aria-label="删除日期赠送规则"
                            @click="removeRule('bonus_date_rules', index)"
                          >
                            <IconDelete />
                          </a-button>
                        </div>
                      </TransitionGroup>
                      <a-button type="dashed" long class="add-btn" @click="addRule('bonus_date_rules')">
                        <template #icon><IconPlus /></template>
                        新增日期赠送规则
                      </a-button>
                    </div>
                  </div>
                </div>

                <div class="rule-group">
                  <div class="rule-header">
                    <div class="rule-title">
                      <span>常规阶梯赠送规则</span>
                    </div>
                    <a-tag color="gray" size="small">低优先级</a-tag>
                  </div>
                  <div class="rule-body">
                    <div class="rule-list">
                      <TransitionGroup name="list">
                        <div v-for="(item, index) in formModel.bonus_normal_rules" :key="`nm${index}`" class="rule-item">
                          <a-grid :cols="{ xs: 1, sm: 2, lg: 4 }" :col-gap="12" :row-gap="12" class="rule-fields">
                            <a-grid-item>
                              <a-input-number v-model="item.minAmount" placeholder="最小金额" hide-button>
                                <template #prefix>最低￥</template>
                              </a-input-number>
                            </a-grid-item>
                            <a-grid-item>
                              <a-input-number v-model="item.maxAmount" placeholder="最大金额" hide-button>
                                <template #prefix>最高￥</template>
                              </a-input-number>
                            </a-grid-item>
                            <a-grid-item>
                              <a-input-number v-model="item.ratio" :step="0.01" placeholder="例1.1" hide-button>
                                <template #prefix>比例</template>
                              </a-input-number>
                            </a-grid-item>
                            <a-grid-item><a-input v-model="item.desc" placeholder="规则说明" allow-clear /></a-grid-item>
                          </a-grid>
                          <a-button
                            type="text"
                            status="danger"
                            shape="circle"
                            aria-label="删除阶梯赠送规则"
                            @click="removeRule('bonus_normal_rules', index)"
                          >
                            <IconDelete />
                          </a-button>
                        </div>
                      </TransitionGroup>
                      <a-button type="dashed" long class="add-btn" @click="addRule('bonus_normal_rules')">
                        <template #icon><IconPlus /></template>
                        新增阶梯赠送规则
                      </a-button>
                    </div>
                  </div>
                </div>
              </section>
            </template>
          </a-form>
        </div>
      </a-tab-pane>
    </a-tabs>
  </div>
</template>

<script setup lang="ts">
import type { RequestOption, UploadRequest } from '@arco-design/web-vue/es/upload/interfaces'
import type { S3StorageStatus } from '@/apis/system/config'
import { Input, InputNumber, Message, Select, Switch, Textarea } from '@arco-design/web-vue'
import { IconDelete, IconPlus, IconUpload } from '@arco-design/web-vue/es/icon'
import { reactive, ref } from 'vue'
import { getConfigList, getS3Status, testS3Connection, updateConfigBatch } from '@/apis/system/config'
import http from '@/utils/http'

// ================= 数据配置（移除了营销设置） =================
interface ConfigField {
  key: string
  label: string
  component: any
  props?: Record<string, any>
  tooltip?: string
}
interface ConfigGroup {
  key: string
  title: string
  fields: ConfigField[]
}

const captchaTypeOptions = [
  { label: '滑块', value: 'slide' },
  { label: '点选', value: 'click' },
  { label: '旋转', value: 'rotate' },
  { label: 'Cloudflare Turnstile', value: 'turnstile' }
]

const defaultTurnstileSiteKey = '0x4AAAAAAFwOYa3w8zc1ZR9j'
const turnstileSecretConfigured = ref(false)
const s3SecretConfigured = ref(false)
const s3Status = ref<S3StorageStatus | null>(null)
const s3Testing = ref(false)

const ipLocationMethodOptions = [
  { label: 'GET', value: 'GET' },
  { label: 'POST', value: 'POST' }
]

const ipLocationEncodeOptions = [
  { label: '表单', value: 'form' },
  { label: 'JSON', value: 'json' }
]

const configGroups: ConfigGroup[] = [
  {
    key: 'basic',
    title: '基础设置',
    fields: [
      { key: 'sitename', label: '网站昵称', component: Input },
      { key: 'keywords', label: '网站关键字', component: Input },
      { key: 'logo', label: '系统Logo', component: Input },
      { key: 'hb_name', label: '货币名称', component: Input },
      { key: 'jg_price_scale', label: '商品价格小数位', component: InputNumber, props: { min: 0, max: 6 } },
      { key: 'sykg', label: '启用水印', component: Switch },
      { key: 'mall_domains', label: '接单商城域名', component: Input }
    ]
  },
  {
    key: 'agent',
    title: '代理配置',
    fields: [
      { key: 'agent_invite_reg', label: '允许邀请码注册', component: Switch },
      { key: 'agent_backend_open', label: '允许后台开户', component: Switch },
      { key: 'agent_price', label: '代理开通价格', component: InputNumber, props: { min: 0 } }
    ]
  },
  {
    key: 'captcha',
    title: '验证码配置',
    fields: [
      {
        key: 'captcha_type',
        label: '验证码类型',
        component: Select,
        props: { options: captchaTypeOptions, allowClear: false }
      },
      {
        key: 'captcha_trigger_failures',
        label: '登录失败触发次数',
        component: InputNumber,
        props: { min: 0, max: 50, precision: 0 },
        tooltip: '同一 IP 或账号连续登录失败达到该次数后才要求图形验证码；填 0 表示每次登录都要验证。仅对滑块、点选、旋转生效，Turnstile 始终校验'
      },
      { key: 'turnstile_site_key', label: 'Site Key（站点公钥）', component: Input },
      { key: 'turnstile_secret_key', label: 'Secret Key（服务端密钥）', component: Input },
      {
        key: 'turnstile_hostnames',
        label: '允许域名',
        component: Textarea,
        props: { autoSize: { minRows: 2, maxRows: 6 }, placeholder: '例如 example.com、www.example.com，多个域名用逗号或换行分隔' },
        tooltip: '填写完整主机名，不含 https://、端口、路径或通配符；子域名需分别填写'
      }
    ]
  },
  {
    key: 'payment',
    title: '支付与充值',
    fields: [
      { key: 'pay_min', label: '最小充值金额(元)', component: InputNumber, props: { min: 0 } },
      { key: 'online_recharge_switch', label: '在线充值开关', component: Switch },
      { key: 'custom_pay_switch', label: '自定义支付', component: Switch, tooltip: '开启后每层代理可为下级设置在线支付' },
      { key: 'is_alipay', label: '支付宝支付', component: Switch },
      { key: 'is_wxpay', label: '微信支付', component: Switch },
      { key: 'is_qqpay', label: 'QQ支付', component: Switch },
      { key: 'is_usdtpay', label: 'USDT支付', component: Switch },
      { key: 'usdt_receive_address', label: 'USDT钱包地址', component: Input, tooltip: '填写收款钱包地址' },
      { key: 'usdt_chain', label: 'USDT链路', component: Input, tooltip: '当前支持 TRC20' },
      {
        key: 'usdt_rate',
        label: 'USDT汇率（1 USDT兑人民币）',
        component: InputNumber,
        props: { min: 0.0001, precision: 4, step: 0.01 },
        tooltip: '使用固定汇率，不再自动读取远程行情；请填写正数'
      },
      { key: 'epay_api', label: '易支付 API 地址', component: Input },
      { key: 'epay_key', label: '易支付 KEY', component: Input },
      { key: 'epay_pid', label: '易支付 PID', component: Input }
    ]
  },
  {
    key: 'message',
    title: '消息推送',
    fields: [
      { key: 'mall_daily_charge', label: '商城每日收费', component: InputNumber, props: { min: 0 } },
      { key: 'gallery_max_limit', label: '图库最大限制', component: InputNumber, props: { min: 0 } },
      { key: 'msg_login_success', label: '登录成功提醒', component: Textarea, props: { autoSize: { minRows: 4, maxRows: 10 } } },
      { key: 'msg_login_fail', label: '登录失败报警', component: Textarea, props: { autoSize: { minRows: 4, maxRows: 10 } } },
      { key: 'msg_password_change', label: '账号密码修改', component: Textarea, props: { autoSize: { minRows: 4, maxRows: 10 } } },
      { key: 'msg_daily_report', label: '业务每日日报', component: Textarea, props: { autoSize: { minRows: 4, maxRows: 10 } } },
      { key: 'msg_refund_arrival', label: '订单退款到账', component: Textarea, props: { autoSize: { minRows: 4, maxRows: 10 } } },
      { key: 'msg_workorder_progress', label: '工单进度提醒', component: Textarea, props: { autoSize: { minRows: 4, maxRows: 10 } } }
    ]
  },
  {
    key: 'api',
    title: 'API设置',
    fields: [
      { key: 'api_kg', label: 'API总开关', component: Switch },
      { key: 'api_ck', label: 'API查课余额限制', component: InputNumber, props: { min: 0 } },
      { key: 'api_xd', label: 'API下单余额限制', component: InputNumber, props: { min: 0 } },
      { key: 'ip_location_api_url', label: 'IP归属地 API 地址', component: Input },
      {
        key: 'ip_location_api_method',
        label: 'IP归属地请求方式',
        component: Select,
        props: { options: ipLocationMethodOptions, allowClear: false }
      },
      {
        key: 'ip_location_api_encode',
        label: 'IP归属地 POST 参数格式',
        component: Select,
        props: { options: ipLocationEncodeOptions, allowClear: false }
      },
      {
        key: 'ip_location_api_params',
        label: 'IP归属地请求参数',
        component: Textarea,
        props: { autoSize: { minRows: 3, maxRows: 8 } },
        tooltip: '字符串键值 JSON 对象，使用 {{ip}} 代表当前 IP'
      },
      {
        key: 'ip_location_api_headers',
        label: 'IP归属地请求头',
        component: Textarea,
        props: { autoSize: { minRows: 3, maxRows: 8 } },
        tooltip: '字符串键值 JSON 对象，可配置 Token 等固定请求头'
      },
      {
        key: 'ip_location_api_response_path',
        label: 'IP归属地响应字段路径',
        component: Input,
        tooltip: '支持 data.address 形式的 JSON 字段路径'
      }
    ]
  },
  {
    key: 'storage',
    title: '上传管理',
    fields: [
      {
        key: 's3_enabled',
        label: '启用 S3 存储桶',
        component: Switch,
        tooltip: '开启后个人中心图库、头像、聊天图片与聊天文件写入存储桶，前端直接从桶地址读取与下载'
      },
      { key: 's3_bucket', label: '存储桶名称', component: Input, tooltip: '标准 S3 Bucket 名称，例如 my-bucket' },
      {
        key: 's3_region',
        label: '区域（Region）',
        component: Input,
        tooltip: 'AWS 官方默认 us-east-1；第三方兼容服务按服务商要求填写，例如 auto'
      },
      {
        key: 's3_endpoint',
        label: 'Endpoint 地址',
        component: Input,
        tooltip: 'AWS 官方留空；MinIO、Cloudflare R2、七牛等填写形如 https://s3.example.com 的地址'
      },
      { key: 's3_access_key', label: 'Access Key', component: Input },
      {
        key: 's3_secret_key',
        label: 'Secret Key',
        component: Input,
        tooltip: '保存后不再回显，留空表示保留已保存的密钥'
      },
      {
        key: 's3_public_url',
        label: '公开访问域名',
        component: Input,
        tooltip: '用于拼接文件地址（CDN 或桶的公开域名），留空则按 Endpoint + 桶名推导。必须允许匿名 GET'
      },
      {
        key: 's3_path_style',
        label: '使用路径风格（Path Style）',
        component: Switch,
        tooltip: 'MinIO 等第三方服务通常需要开启；AWS 官方保持关闭'
      },
      {
        key: 's3_prefix',
        label: '对象前缀',
        component: Input,
        tooltip: '所有对象名统一加此前缀，默认 uploads，便于与桶内其他数据隔离'
      }
    ]
  },
  {
    key: 'custom-assets',
    title: '自定义注入',
    fields: [
      {
        key: 'custom_css',
        label: '全站自定义 CSS',
        component: Textarea,
        props: { autoSize: { minRows: 8, maxRows: 24 }, placeholder: '输入 CSS 规则，保存后全站生效' },
        tooltip: '保存后在所有页面加载，清空即可停用'
      },
      {
        key: 'custom_js',
        label: '全站自定义 JavaScript',
        component: Textarea,
        props: { autoSize: { minRows: 8, maxRows: 24 }, placeholder: '输入 JavaScript 代码，保存后全站生效' },
        tooltip: '代码会以 script 标签执行，请确认来源可信；清空即可停用'
      }
    ]
  }
]

const weekdayOptions = [
  { label: '周一', value: '1' },
  { label: '周二', value: '2' },
  { label: '周三', value: '3' },
  { label: '周四', value: '4' },
  { label: '周五', value: '5' },
  { label: '周六', value: '6' },
  { label: '周日', value: '7' }
]

const allFields = configGroups.flatMap((group) => group.fields) as any[]

const formModel = reactive<Record<string, any>>({
  captcha_type: 'slide',
  captcha_trigger_failures: 3,
  turnstile_site_key: defaultTurnstileSiteKey,
  turnstile_secret_key: '',
  turnstile_hostnames: '',
  s3_enabled: false,
  s3_secret_key: '',
  s3_region: 'us-east-1',
  s3_prefix: 'uploads',
  ip_location_api_method: 'GET',
  ip_location_api_encode: 'form',
  ip_location_api_params: '{"ip":"{{ip}}"}',
  ip_location_api_headers: '{}',
  ip_location_api_response_path: 'data.address',
  cache_course_switch: false,
  cache_course_time: 180,
  bonus_weekday_switch: false,
  bonus_weekdays: [],
  bonus_weekday_rules: [],
  bonus_date_switch: false,
  bonus_date_rules: [],
  bonus_normal_rules: [],
  usdt_bonus_weekday_switch: false,
  usdt_bonus_weekdays: [],
  usdt_bonus_weekday_rules: [],
  usdt_bonus_date_switch: false,
  usdt_bonus_date_rules: [],
  usdt_bonus_normal_rules: [],
  msg_login_success: `### 🟢 用户登录成功通知
**用户账号：** {{username}}
**登录时间：** {{time}}
**登录 IP：** {{ip}}
**IP 归属地：** {{location}}
> 提示：如非本人操作，请密切关注账号安全。`,
  msg_login_fail: `### 🔴 异常！登录失败报警
**尝试账号：** {{username}}
**触发时间：** {{time}}
**攻击 IP：** {{ip}}
**IP 归属地：** {{location}}
**失败原因：** {{reason}}
> 警告：该账号登录失败，请注意防范暴力破解！`,
  msg_password_change: `### 🟡 账号密码修改通知
**操作账号：** {{username}}
**操作时间：** {{time}}
**操作 IP：** {{ip}}
> 账号密码已被成功修改，如非用户本人操作，请及时向上反馈账号！`,
  msg_daily_report: `### 📊 平台每日业务简报 ({{date}})
**💰 财务数据**
- 今日总消耗：**￥{{total_income}}**
- 今日退款：￥{{total_refund}}
- 今日充值：￥{{total_recharge}}

**📈 业务数据**
- 新增订单数：{{new_orders}} 单
- 新增代理数：{{new_agents}} 人
- 商城下单数：{{shoping_orders}} 人
> 又是努力赚钱的一天，辛苦了！`,
  msg_refund_arrival: `### 💸 订单退款处理通知
**订单号：** {{order_no}}
**退款用户：** {{username}}
**退款金额：** **￥{{amount}}**
**处理时间：** {{time}}
**处理状态：** ✅ 已原路退回 / 退回余额`,
  msg_workorder_progress: `### 📝 工单进度更新提醒
**工单编号：** {{ticket_id}}
**工单标题：** {{title}}
**当前状态：** **{{status}}**
**最新回复：**
> {{content}}`
})

const visibleFields = (group: ConfigGroup) => group.fields.filter((field) => {
  if (field.key.startsWith('turnstile_')) return formModel.captcha_type === 'turnstile'
  // Turnstile 是无感类型，失败次数门控对它无意义
  if (field.key === 'captcha_trigger_failures') return formModel.captcha_type !== 'turnstile'
  return true
})

const complexKeys = [
  'bonus_weekdays',
  'bonus_weekday_rules',
  'bonus_date_rules',
  'bonus_normal_rules',
  'usdt_bonus_weekdays',
  'usdt_bonus_weekday_rules',
  'usdt_bonus_date_rules',
  'usdt_bonus_normal_rules'
]

// ================= 方法 =================
const addRule = (type: string) => {
  if (type.includes('weekday_rules')) {
    formModel[type].push({ amount: 100, ratio: 1.1, desc: '' })
  } else if (type.includes('date_rules')) {
    formModel[type].push({ startDate: '', endDate: '', amount: 100, ratio: 1.1, desc: '' })
  } else {
    formModel[type].push({ minAmount: 0, maxAmount: 100, ratio: 1.1, desc: '' })
  }
}

const removeRule = (type: string, index: string | number) => {
  formModel[type].splice(Number(index), 1)
}

async function loadConfigs() {
  try {
    const res = await getConfigList()

    // 🌟 安全兜底：如果拦截器解包了就是 res，如果没解包就是 res.data
    const data = Array.isArray(res) ? res : (res as any).data || []

    const map: Record<string, string> = {}

    // 🌟 核心修复：使用后端的驼峰命名 configKey 和 configValue
    data.forEach((it: any) => {
      map[it.configKey] = it.configValue
      if (it.configKey === 'turnstile_secret_key') turnstileSecretConfigured.value = it.configured === true
      if (it.configKey === 's3_secret_key') s3SecretConfigured.value = it.configured === true
    })

    allFields.forEach((f) => {
      if (map[f.key] !== undefined) {
        if (f.component === Switch) formModel[f.key] = ['1', 'true', 'yes'].includes(map[f.key])
        else if (f.component === InputNumber) formModel[f.key] = Number(map[f.key]) || 0
        else formModel[f.key] = map[f.key]
      } else {
        formModel[f.key] = f.component === Switch
          ? false
          : (f.component === InputNumber ? 0 : (f.key === 'captcha_type' ? 'slide' : ''))
      }
    })

    formModel.turnstile_secret_key = ''
    if (!formModel.turnstile_site_key) formModel.turnstile_site_key = defaultTurnstileSiteKey

    if (!captchaTypeOptions.some((option) => option.value === formModel.captcha_type)) {
      formModel.captcha_type = 'slide'
    }
    if (!ipLocationMethodOptions.some((option) => option.value === formModel.ip_location_api_method)) {
      formModel.ip_location_api_method = 'GET'
    }
    if (!ipLocationEncodeOptions.some((option) => option.value === formModel.ip_location_api_encode)) {
      formModel.ip_location_api_encode = 'form'
    }
    if (map.ip_location_api_params === undefined) {
      formModel.ip_location_api_params = '{"ip":"{{ip}}"}'
    }
    if (map.ip_location_api_headers === undefined) {
      formModel.ip_location_api_headers = '{}'
    }
    if (map.ip_location_api_response_path === undefined) {
      formModel.ip_location_api_response_path = 'data.address'
    }

    formModel.cache_course_switch = ['1', 'true'].includes(map.cache_course_switch)
    formModel.cache_course_time = Number(map.cache_course_time) || 180
    formModel.bonus_weekday_switch = ['1', 'true'].includes(map.bonus_weekday_switch)
    formModel.bonus_date_switch = ['1', 'true'].includes(map.bonus_date_switch)
    formModel.usdt_bonus_weekday_switch = ['1', 'true'].includes(map.usdt_bonus_weekday_switch)
    formModel.usdt_bonus_date_switch = ['1', 'true'].includes(map.usdt_bonus_date_switch)

    complexKeys.forEach((key) => {
      try {
        formModel[key] = map[key] ? JSON.parse(map[key]) : []
      } catch {
        formModel[key] = []
      }
    })
  } catch (err) {
    console.error('加载配置失败', err)
  }
}

function validateStringMapJSON(value: unknown, label: string): string {
  const raw = String(value ?? '').trim()
  if (!raw) return ''
  try {
    const parsed = JSON.parse(raw)
    if (!parsed || Array.isArray(parsed) || typeof parsed !== 'object') {
      return `${label}必须是 JSON 对象`
    }
    if (Object.values(parsed).some((item) => typeof item !== 'string')) {
      return `${label}的值必须全部是字符串`
    }
  } catch {
    return `${label}不是有效的 JSON`
  }
  return ''
}

function validateIPLocationConfig(): string {
  const apiURL = String(formModel.ip_location_api_url ?? '').trim()
  if (!apiURL) return ''

  try {
    const parsed = new URL(apiURL)
    if (!['http:', 'https:'].includes(parsed.protocol)) {
      return 'IP归属地 API 地址仅支持 HTTP/HTTPS'
    }
  } catch {
    return 'IP归属地 API 地址格式不正确'
  }

  const params = String(formModel.ip_location_api_params ?? '')
  const headers = String(formModel.ip_location_api_headers ?? '')
  const paramsError = validateStringMapJSON(params, 'IP归属地请求参数')
  if (paramsError) return paramsError
  const headersError = validateStringMapJSON(headers, 'IP归属地请求头')
  if (headersError) return headersError
  if (!`${apiURL}${params}${headers}`.includes('{ip}')) {
    return 'IP归属地配置必须包含 {ip} 或 {{ip}} 变量'
  }
  if (!String(formModel.ip_location_api_response_path ?? '').trim()) {
    return 'IP归属地响应字段路径不能为空'
  }
  return ''
}

async function saveConfigs() {
  if (!formModel.sitename || String(formModel.sitename).trim() === '') {
    Message.error('网站昵称不能为空')
    return Promise.reject(new Error('Validation failed'))
  }

  if (formModel.captcha_type === 'turnstile') {
    const missing = !String(formModel.turnstile_site_key || '').trim()
      || (!String(formModel.turnstile_secret_key || '').trim() && !turnstileSecretConfigured.value)
      || !String(formModel.turnstile_hostnames || '').trim()
    if (missing) {
      Message.error('启用 Turnstile 前请填写 Site Key、Secret Key 和允许域名')
      return Promise.reject(new Error('Incomplete Turnstile configuration'))
    }
  }

  const ipLocationConfigError = validateIPLocationConfig()
  if (ipLocationConfigError) {
    Message.error(ipLocationConfigError)
    return Promise.reject(new Error(ipLocationConfigError))
  }

  const usdtRate = Number(formModel.usdt_rate)
  if (formModel.is_usdtpay && (!Number.isFinite(usdtRate) || usdtRate <= 0)) {
    Message.error('USDT汇率必须是大于0的数字')
    return Promise.reject(new Error('Invalid USDT rate'))
  }

  // 🌟 核心修复：组装时使用驼峰命名 configKey 和 configValue
  const items: any[] = allFields
    .filter((f) => {
      if (f.key === 'turnstile_secret_key') return !!String(formModel.turnstile_secret_key || '').trim()
      // S3 密钥同理：留空表示保留已保存值，不把空串写回
      if (f.key === 's3_secret_key') return !!String(formModel.s3_secret_key || '').trim()
      // USDT 未启用时允许暂不配置汇率，避免新增字段阻塞其他系统设置保存。
      // 一旦启用，前面的校验保证该值为正数。
      if (f.key !== 'usdt_rate') return true
      return Number.isFinite(Number(formModel.usdt_rate)) && Number(formModel.usdt_rate) > 0
    })
    .map((f) => {
      let val = formModel[f.key]
      if (f.component === Switch) val = val ? '1' : '0'
      else val = String(val ?? '')
      return { configKey: f.key, configValue: val }
    })

  items.push(
    { configKey: 'cache_course_switch', configValue: formModel.cache_course_switch ? '1' : '0' },
    { configKey: 'cache_course_time', configValue: String(formModel.cache_course_time) },
    { configKey: 'bonus_weekday_switch', configValue: formModel.bonus_weekday_switch ? '1' : '0' },
    { configKey: 'bonus_date_switch', configValue: formModel.bonus_date_switch ? '1' : '0' },
    { configKey: 'usdt_bonus_weekday_switch', configValue: formModel.usdt_bonus_weekday_switch ? '1' : '0' },
    { configKey: 'usdt_bonus_date_switch', configValue: formModel.usdt_bonus_date_switch ? '1' : '0' }
  )

  complexKeys.forEach((key) => {
    items.push({ configKey: key, configValue: JSON.stringify(formModel[key] || []) })
  })

  try {
    await updateConfigBatch(items)
    if (String(formModel.turnstile_secret_key || '').trim()) turnstileSecretConfigured.value = true
    formModel.turnstile_secret_key = ''
    if (String(formModel.s3_secret_key || '').trim()) s3SecretConfigured.value = true
    formModel.s3_secret_key = ''
    Message.success('保存成功')
  } catch (err) {
    // Axios errors can contain the submitted Secret Key; do not log the request.
    return Promise.reject(err)
  }
}

function handleUpload(option: RequestOption): UploadRequest {
  const upload = async () => {
    const file = option.fileItem.file!
    const form = new FormData()
    form.append('file', file)
    try {
      const res = await http.request<any>({
        method: 'post',
        url: '/upload/icon',
        data: form,
        headers: { 'Content-Type': 'multipart/form-data' }
      })
      const path = res.data?.path || ''
      if (path) {
        formModel.logo = path
        Message.success('上传成功')
        option.onSuccess?.()
      } else {
        Message.error('上传返回异常')
        option.onError?.(new Error('upload failed'))
      }
    } catch (err: any) {
      // 拦截器已处理错误提示，这里只需恢复状态
      option.onError?.(err)
    }
  }
  upload()
  return {}
}

async function loadS3Status() {
  try {
    const res = await getS3Status()
    s3Status.value = (res as any).data || null
  } catch {
    s3Status.value = null
  }
}

async function handleTestS3() {
  if (s3Testing.value) return
  s3Testing.value = true
  try {
    await testS3Connection()
    Message.success('存储桶连接成功')
    await loadS3Status()
  } catch {
    // 拦截器已提示具体错误
  } finally {
    s3Testing.value = false
  }
}

loadConfigs()
loadS3Status()
defineExpose({ saveConfigs })
</script>

<style scoped lang="scss">
.system-config-form {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  background-color: var(--color-bg-1);
}

.config-tabs {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  min-height: 0;

  :deep(.arco-tabs-nav) {
    margin: 0;
  }

  :deep(.arco-tabs-content) {
    flex: 1;
    min-height: 0;
    padding-top: 0;
    overflow: hidden auto;
  }
}

.tab-pane-wrapper {
  padding: 20px 4px 24px;
}

.config-form {
  width: 100%;

  :deep(.arco-form-item) {
    margin-bottom: 18px;
  }

  :deep(.arco-form-item-label) {
    font-weight: 500;
    color: var(--color-text-2);
  }

  :deep(.arco-input-number) {
    width: 100%;
  }
}

.fields-grid {
  width: 100%;
  max-width: 1040px;
}

.fields-grid--compact {
  max-width: 500px;
}

.config-section {
  width: 100%;
  max-width: 1200px;
  padding-top: 22px;
  margin-top: 6px;
  border-top: 1px solid var(--color-border-2);
}

.section-heading {
  margin-bottom: 18px;
  font-size: 15px;
  font-weight: 600;
  line-height: 22px;
  color: var(--color-text-1);
}

.cache-controls {
  max-width: 360px;
}

.storage-section {
  max-width: 720px;
}

.storage-status {
  font-size: 13px;
  color: var(--color-text-3);
}

.cache-switch-field {
  margin-bottom: 16px !important;
}

.cache-details {
  display: grid;
  grid-template-columns: minmax(220px, 320px) minmax(0, 1fr);
  gap: 20px;
  align-items: start;
  max-width: 900px;

  .cache-duration-field {
    margin-bottom: 0;
  }
}

.config-alert {
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
}

.alert-list {
  padding: 0;
  margin: 8px 0 0 18px;
  line-height: 1.75;
  color: var(--color-text-2);
}

.bonus-alert {
  margin-bottom: 4px;
}

.rule-group {
  padding: 18px 0;
  border-bottom: 1px solid var(--color-border-2);

  &:last-child {
    border-bottom: 0;
  }

  .rule-header {
    display: flex;
    gap: 12px;
    align-items: center;
    justify-content: space-between;
  }

  .rule-title {
    display: flex;
    gap: 10px;
    align-items: center;
    min-width: 0;
    font-weight: 600;
    color: var(--color-text-1);
  }

  .rule-body {
    padding-top: 16px;
  }

  .weekday-field {
    margin-bottom: 16px;
  }

  :deep(.arco-checkbox-group) {
    display: flex;
    flex-wrap: wrap;
    gap: 8px 16px;

    .arco-checkbox {
      margin-right: 0;
    }
  }
}

.rule-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.rule-item {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  padding: 12px;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
  transition: border-color 0.2s;

  &:hover {
    border-color: rgb(var(--primary-5));
  }

  .rule-fields {
    flex: 1;
    width: 0;
    min-width: 0;
  }

  > :deep(.arco-btn) {
    flex: 0 0 32px;
    width: 32px;
    height: 32px;
  }
}

.list-enter-active,
.list-leave-active {
  transition: opacity 0.2s, transform 0.2s;
}

.list-enter-from,
.list-leave-to {
  opacity: 0;
  transform: translateY(8px);
}

.add-btn {
  height: 36px;
  background-color: var(--color-bg-2);
  border-radius: 6px;
}

.logo-upload-wrapper {
  display: flex;
  gap: 10px;
  align-items: center;
  width: 100%;

  :deep(.arco-input-wrapper) {
    flex: 1;
    min-width: 0;
  }

  .logo-preview {
    flex-shrink: 0;
    background-color: var(--color-fill-2);
    border: 1px solid var(--color-border-2);

    img {
      object-fit: contain;
    }
  }
}

@media (width <= 768px) {
  .tab-pane-wrapper {
    padding: 16px 0 24px;
  }

  .config-form :deep(.arco-form-item) {
    margin-bottom: 14px;
  }

  .cache-details {
    grid-template-columns: 1fr;
    gap: 0;
  }

  .rule-group {
    padding: 16px 0;
  }

  .logo-upload-wrapper {
    flex-wrap: wrap;

    :deep(.arco-input-wrapper) {
      flex-basis: 100%;
    }
  }
}
</style>
