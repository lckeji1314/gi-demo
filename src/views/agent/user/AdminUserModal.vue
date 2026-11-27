<template>
  <a-modal v-model:visible="visible" title="用户详情" width="calc(100% - 20px)"
    :modal-style="{ maxWidth: '900px' }" :body-style="{ maxHeight: '72vh', overflowY: 'auto' }"
    :mask-closable="false" :ok-loading="saving" :ok-button-props="{ disabled: loading || !form || !!loadError }"
    :cancel-button-props="{ disabled: saving }" :closable="!saving" :esc-to-close="!saving"
    ok-text="保存修改" @before-ok="save" @close="close">
    <a-spin :loading="loading" style="width: 100%">
      <a-alert v-if="loadError" type="error">详情加载失败，请关闭后重试。</a-alert>
      <a-form v-if="form" :model="form" layout="vertical" :disabled="saving">
        <a-space align="center" style="margin-bottom: 12px">
          <GiCellAvatar :avatar="form.avatar" :name="form.name" />
          <a-tag>UID {{ form.uid }}</a-tag>
          <a-tag :color="form.active === '1' ? 'green' : 'red'">{{ form.active === '1' ? '正常' : '封禁' }}</a-tag>
        </a-space>
        <a-alert v-if="credentials" type="success" style="margin-bottom: 12px">
          新对接密钥仅显示本次，请复制保存后关闭。
          <a-typography-paragraph copyable :copy-text="credentials.dockUid">UID：{{ credentials.dockUid }}</a-typography-paragraph>
          <a-typography-paragraph copyable>{{ credentials.dockKey }}</a-typography-paragraph>
        </a-alert>
        <a-tabs v-model:active-key="activeTab">
          <a-tab-pane key="account" title="账号与资金">
            <a-row :gutter="16">
              <a-col :xs="24" :sm="12">
                <a-form-item label="用户 UID"><a-input v-model="form.uid" :input-attrs="{ 'aria-label': '用户 UID' }" readonly /></a-form-item>
              </a-col>
              <a-col v-for="field in accountFields" :key="field.key" :xs="24" :sm="12">
                <a-form-item :label="field.label">
                  <a-input v-model="form[field.key]" :input-attrs="{ 'aria-label': field.label }" :max-length="field.maxLength || 255" allow-clear />
                </a-form-item>
              </a-col>
              <a-col :span="24">
                <a-form-item :label="`重设密码（${form.pass ? '已设置' : '未设置'}）`">
                  <a-input-password v-model="password" :input-attrs="{ 'aria-label': '新密码' }" autocomplete="new-password" :max-length="50" allow-clear />
                </a-form-item>
              </a-col>
            </a-row>
          </a-tab-pane>
          <a-tab-pane key="security" title="权限与安全">
            <a-row :gutter="16">
              <a-col :xs="24" :sm="12">
                <a-form-item label="账号状态">
                  <a-radio-group v-model="form.active">
                    <a-radio value="1">正常</a-radio><a-radio value="0">封禁</a-radio>
                  </a-radio-group>
                </a-form-item>
              </a-col>
              <a-col :xs="24" :sm="12">
                <a-form-item label="角色">
                  <a-select v-model="form.roles" :options="roleOptions" placeholder="请选择角色" />
                </a-form-item>
              </a-col>
              <a-col v-for="field in securityFields" :key="field.key" :xs="24" :sm="12">
                <a-form-item :label="field.label">
                  <a-input v-model="form[field.key]" :input-attrs="{ 'aria-label': field.label }" :max-length="field.maxLength || 255" allow-clear />
                </a-form-item>
              </a-col>
              <a-col :span="24">
                <a-form-item label="Google 二次验证密钥">
                  <a-input-password v-model="form.google2fa_secret" :input-attrs="{ 'aria-label': 'Google 二次验证密钥' }" :max-length="255" allow-clear />
                </a-form-item>
              </a-col>
              <a-col :span="24">
                <a-form-item label="二次验证场景">
                  <a-space wrap>
                    <a-checkbox :model-value="true" disabled>登录验证</a-checkbox>
                    <a-checkbox v-for="(label, index) in verifyLabels" :key="label"
                      :model-value="verification[index + 1] === '1'" @change="setVerification(index + 1, $event)">
                      {{ label }}
                    </a-checkbox>
                  </a-space>
                </a-form-item>
              </a-col>
            </a-row>
          </a-tab-pane>
          <a-tab-pane key="integration" title="邀请与对接">
            <a-row :gutter="16">
              <a-col :xs="24" :sm="12">
                <a-form-item label="邀请码"><a-input v-model="form.yqm" :input-attrs="{ 'aria-label': '邀请码' }" :max-length="255" allow-clear /></a-form-item>
              </a-col>
              <a-col :xs="24" :sm="12">
                <a-form-item label="邀请注册等级"><a-input v-model="form.yqprice" :input-attrs="{ 'aria-label': '邀请注册等级' }" :max-length="255" allow-clear /></a-form-item>
              </a-col>
            </a-row>
            <a-form-item label="下级公告"><a-textarea v-model="form.notice" :textarea-attrs="{ 'aria-label': '下级公告' }" :max-length="1000" :auto-size="{ minRows: 3, maxRows: 6 }" /></a-form-item>
            <a-form-item label="对接 IP 白名单">
              <a-input v-model="form.ip_address" :input-attrs="{ 'aria-label': '对接 IP 白名单' }" :max-length="255" allow-clear />
            </a-form-item>
            <a-form-item label="对接 UID 与密钥">
              <a-space wrap>
                <a-tag>{{ dockEnabled ? '已设置' : '未开通' }}</a-tag>
                <a-radio-group v-model="dockAction" type="button">
                  <a-radio value="">保持不变</a-radio>
                  <a-radio v-if="!dockEnabled" value="enable">开通</a-radio>
                  <a-radio v-if="dockEnabled" value="reset">重置密钥</a-radio>
                  <a-radio v-if="dockEnabled" value="disable">关闭对接</a-radio>
                </a-radio-group>
              </a-space>
            </a-form-item>
          </a-tab-pane>
          <a-tab-pane key="notification" title="消息通知">
            <a-form-item label="ShowDoc 推送地址"><a-input-password v-model="form.tuisongtoken" :input-attrs="{ 'aria-label': 'ShowDoc 推送地址' }" :max-length="255" allow-clear /></a-form-item>
            <a-form-item label="通知事件">
              <a-space wrap>
                <a-checkbox v-for="item in notificationFields" :key="item.key"
                  :model-value="jsonData.tongzhi[item.key] === true" @change="setJson('tongzhi', item.key, $event)">
                  {{ item.label }}
                </a-checkbox>
              </a-space>
            </a-form-item>
          </a-tab-pane>
          <a-tab-pane key="mall" title="商城与充值">
            <a-form-item label="商城域名"><a-input v-model="form.storedomain" :input-attrs="{ 'aria-label': '商城域名' }" :max-length="255" allow-clear /></a-form-item>
            <a-form-item label="商城名称"><a-input :input-attrs="{ 'aria-label': '商城名称' }" :model-value="String(jsonData.touristdata.mall_name || '')" @update:model-value="setJson('touristdata', 'mall_name', $event)" /></a-form-item>
            <a-form-item label="商城公告"><a-textarea :textarea-attrs="{ 'aria-label': '商城公告' }" :model-value="String(jsonData.touristdata.mall_notice || '')" @update:model-value="setJson('touristdata', 'mall_notice', $event)" /></a-form-item>
            <a-form-item label="展示模拟下单通知">
              <a-switch :model-value="jsonData.touristdata.show_fake_orders === 1" @change="setJson('touristdata', 'show_fake_orders', $event ? 1 : 0)" />
            </a-form-item>
            <a-divider orientation="left">易支付</a-divider>
            <a-form-item label="接口地址"><a-input :input-attrs="{ 'aria-label': '接口地址' }" :model-value="String(jsonData.paydata.epay_url || '')" @update:model-value="setJson('paydata', 'epay_url', $event)" /></a-form-item>
            <a-form-item label="商户 PID"><a-input :input-attrs="{ 'aria-label': '商户 PID' }" :model-value="String(jsonData.paydata.epay_pid || '')" @update:model-value="setJson('paydata', 'epay_pid', $event)" /></a-form-item>
            <a-form-item label="商户密钥"><a-input-password :input-attrs="{ 'aria-label': '商户密钥' }" :model-value="String(jsonData.paydata.epay_key || '')" @update:model-value="setJson('paydata', 'epay_key', $event)" /></a-form-item>
            <a-form-item label="支付方式">
              <a-space wrap>
                <a-checkbox v-for="item in paymentFields" :key="item.key"
                  :model-value="jsonData.paydata[item.key] === 1" @change="setJson('paydata', item.key, $event ? 1 : 0)">
                  {{ item.label }}
                </a-checkbox>
              </a-space>
            </a-form-item>
          </a-tab-pane>
        </a-tabs>
      </a-form>
    </a-spin>
  </a-modal>
</template>

<script setup lang="ts">
import type { AdminUserDetail, DockCredentials } from '@/apis/system/user'
import { Message } from '@arco-design/web-vue'
import { getUserDetail, updateUser } from '@/apis/system/user'

const emit = defineEmits<{ (e: 'save-success'): void }>()
const visible = ref(false)
const loading = ref(false)
const saving = ref(false)
const loadError = ref(false)
const form = ref<AdminUserDetail | null>(null)
const original = ref<AdminUserDetail | null>(null)
const password = ref('')
const dockAction = ref<'' | 'enable' | 'reset' | 'disable'>('')
const credentials = ref<DockCredentials | null>(null)
const activeTab = ref('account')
let requestId = 0

type Field = { key: keyof AdminUserDetail, label: string, maxLength?: number }
const accountFields: Field[] = [
  { key: 'uuid', label: '上级 UID' },
  { key: 'user', label: '账号' },
  { key: 'name', label: '昵称' },
  { key: 'avatar', label: '头像地址' },
  { key: 'money', label: '余额' },
  { key: 'money2', label: '质押余额（money2）' },
  { key: 'addprice', label: '等级系数' }
]
const securityFields: Field[] = [
  { key: 'permissions', label: '权限', maxLength: 1000 },
  { key: 'endtime', label: '最近登录时间' },
  { key: 'login_errors', label: '登录失败次数' },
  { key: 'last_error_time', label: '最近登录失败时间', maxLength: 512 }
]
const roleOptions = [
  { label: '管理员', value: 'role_admin' },
  { label: '普通用户', value: 'role_user' }
]
const verifyLabels = ['修改密码', '修改对接密钥', '修改 IP 白名单']
const notificationFields = [
  { key: 'loginSuccess', label: '登录成功' },
  { key: 'loginWarning', label: '登录失败' },
  { key: 'passwordChange', label: '密码修改' },
  { key: 'refund', label: '退款到账' },
  { key: 'workOrder', label: '工单进度' }
]
const paymentFields = [{ key: 'pay_alipay', label: '支付宝' }, { key: 'pay_wxpay', label: '微信' }, { key: 'pay_qqpay', label: 'QQ 钱包' }]
const parseObject = (value: string): Record<string, unknown> => {
  try {
    const parsed: unknown = JSON.parse(value || '{}')
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed as Record<string, unknown> : {}
  } catch {
    return {}
  }
}
const jsonData = computed(() => ({
  tongzhi: parseObject(form.value?.tongzhi || ''),
  touristdata: parseObject(form.value?.touristdata || ''),
  paydata: parseObject(form.value?.paydata || '')
}))
const setJson = (field: keyof typeof jsonData.value, key: string, value: unknown) => {
  if (form.value) form.value[field] = JSON.stringify({ ...jsonData.value[field], [key]: value })
}
const verification = computed(() => form.value?.['2fayz'].split('|') || [])
const setVerification = (index: number, enabled: boolean | (string | number | boolean)[]) => {
  if (!form.value) return
  const parts = Array.from({ length: 4 }, (_, i) => verification.value[i] === '1' ? '1' : '0')
  parts[0] = '1'
  parts[index] = enabled ? '1' : '0'
  form.value['2fayz'] = parts.join('|')
}
const dockEnabled = computed(() => !!form.value?.dock_key && form.value.dock_key !== '0')

const edit = async (uid: number) => {
  const currentRequest = ++requestId
  visible.value = true
  loading.value = true
  loadError.value = false
  form.value = null
  original.value = null
  password.value = ''
  dockAction.value = ''
  credentials.value = null
  activeTab.value = 'account'
  try {
    const { data } = await getUserDetail(uid)
    if (currentRequest !== requestId) return
    form.value = { ...data }
    original.value = { ...data }
  } catch {
    if (currentRequest === requestId) loadError.value = true
  } finally {
    if (currentRequest === requestId) loading.value = false
  }
}
const close = () => {
  ++requestId
  form.value = null
  original.value = null
  password.value = ''
  credentials.value = null
}
const save = async () => {
  if (loading.value || saving.value || !form.value || !original.value || loadError.value) return false
  const fields = Object.fromEntries(Object.entries(form.value).filter(([key, value]) =>
    !['uid', 'pass', 'dock_uid', 'dock_key'].includes(key) && value !== original.value?.[key as keyof AdminUserDetail]))
  if (!roleOptions.some((role) => role.value === form.value?.roles)) {
    Message.error('请选择角色')
    activeTab.value = 'security'
    return false
  }
  if (form.value.active === '0' && form.value.roles === 'role_admin') {
    Message.error('禁止封禁管理员')
    activeTab.value = 'security'
    return false
  }
  if (password.value && (password.value.length < 6 || !/[a-z]/.test(password.value) || !/[A-Z]/.test(password.value)
    || !/\d/.test(password.value) || !/[!@#$%^&*()\-_+=[\]{};:'",.<>/\\?|~]/.test(password.value))) {
    Message.error('密码至少 6 位，且必须包含大小写字母、数字和特殊字符')
    activeTab.value = 'account'
    return false
  }
  if (!Object.keys(fields).length && !password.value && !dockAction.value) {
    Message.info('没有需要保存的修改')
    return false
  }
  saving.value = true
  try {
    const { data } = await updateUser({ uid: Number(original.value.uid), fields, ...(password.value && { password: password.value }), ...(dockAction.value && { dockAction: dockAction.value }) })
    if (password.value) form.value.pass = '已设置'
    if (dockAction.value === 'disable') {
      form.value.dock_uid = '0'
      form.value.dock_key = '0'
      credentials.value = null
    }
    if (data?.dockKey) {
      credentials.value = data
      form.value.dock_uid = data.dockUid
      form.value.dock_key = '已设置'
    }
    original.value = { ...form.value }
    password.value = ''
    dockAction.value = ''
    Message.success('保存成功')
    emit('save-success')
    return !credentials.value
  } catch {
    return false
  } finally {
    saving.value = false
  }
}
defineExpose({ edit })
</script>
