<template>
  <a-modal
    v-model:visible="visible"
    :title="isEdit ? '修改订单' : '添加订单'"
    :width="isMobile ? '100%' : '680px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :footer="false"
    :mask-closable="false"
    :body-style="{ maxHeight: '70vh', overflowY: 'auto' }"
  >
    <a-form :model="form" layout="vertical" size="medium">
      <a-row :gutter="16">
        <a-col :xs="24" :md="12">
          <a-form-item label="平台" required>
            <a-select v-model="form.platform" :disabled="isEdit" @change="(val) => onPlatformChange(val as string)">
              <a-option v-for="item in platformList" :key="item.value" :value="item.value" :label="item.label" />
            </a-select>
            <template #extra>
              <span style=" font-size: 12px;color: rgb(var(--primary-6));">当前平台单价：{{ price }} 元/天</span>
            </template>
          </a-form-item>
        </a-col>

        <a-col v-if="form.platform === 'xyb'" :xs="24" :md="12">
          <a-form-item label="运行方式">
            <a-radio-group v-model="form.runType">
              <a-radio :value="1">抓包</a-radio>
              <a-radio :value="2">账密1号</a-radio>
              <a-radio :value="3">绑微1号</a-radio>
            </a-radio-group>
          </a-form-item>
        </a-col>

        <a-col v-if="form.platform === 'xxt'" :xs="24" :md="24">
          <a-form-item label="登录方式">
            <a-radio-group v-model="userSchool" type="button" @change="xxtLoginTypeChange">
              <a-radio :value="true">手机号登录</a-radio>
              <a-radio :value="false">学号登录</a-radio>
            </a-radio-group>
          </a-form-item>
        </a-col>
      </a-row>

      <a-form-item v-if="form.platform === 'xxt' && !userSchool" label="学校">
        <a-select
          v-model="form.schoolId"
          placeholder="请选择学校"
          filterable
          allow-search
          :filter-option="false"
          :options="xxtSchoolList"
          @search="xxtSearchSchool"
          @change="(val: any) => onSchoolChange(val, 'xxt')"
        />
      </a-form-item>
      <a-form-item v-if="form.platform === 'xxy'" label="学校">
        <a-select v-model="form.schoolId" placeholder="请选择学校" filterable allow-search :options="xxySchoolList" @change="(val: any) => onSchoolChange(val, 'xxy')" />
      </a-form-item>
      <a-form-item v-if="form.platform === 'hzj'" label="学校">
        <a-select v-model="form.schoolId" placeholder="请选择学校" filterable allow-search :options="hzjSchoolList" @change="(val: any) => onSchoolChange(val, 'hzj')" />
      </a-form-item>

      <a-row :gutter="16">
        <a-col :xs="24" :md="12">
          <a-form-item label="账号" required>
            <a-input v-model="form.phone" :disabled="isEdit" placeholder="请输入账号" />
          </a-form-item>
        </a-col>
        <a-col :xs="24" :md="12">
          <a-form-item label="密码" required>
            <a-input-password v-model="form.password" placeholder="请输入密码" />
          </a-form-item>
        </a-col>
      </a-row>

      <a-form-item v-if="['xyb', 'gxy', 'xxt', 'gxzy', 'jxzhjy', 'cxy', 'bx'].includes(form.platform)" label="项目关键词">
        <a-input v-model="form.projectName" placeholder="请输入项目关键词" />
      </a-form-item>

      <a-row :gutter="16">
        <a-col :xs="24" :md="12">
          <a-form-item label="姓名">
            <a-input v-model="form.name" placeholder="请输入姓名" />
          </a-form-item>
        </a-col>
        <a-col :xs="24" :md="12">
          <a-form-item label="岗位名称">
            <a-input v-model="form.gwName" placeholder="请输入岗位名称" />
          </a-form-item>
        </a-col>
      </a-row>

      <a-form-item>
        <a-button v-throttle-click type="outline" @click="getPhoneInfo">获取打卡信息</a-button>
      </a-form-item>

      <template v-if="['gxy', 'xyb'].includes(form.platform)">
        <a-row :gutter="16">
          <a-col :xs="24" :md="8"><a-form-item label="国家"><a-input v-model="form.country" /></a-form-item></a-col>
        </a-row>
      </template>

      <template v-if="['gxy', 'xyb', 'xxy', 'bx'].includes(form.platform)">
        <a-row :gutter="16">
          <a-col :xs="24" :md="8"><a-form-item label="省"><a-input v-model="form.province" /></a-form-item></a-col>
          <a-col :xs="24" :md="8"><a-form-item label="市"><a-input v-model="form.city" /></a-form-item></a-col>
        </a-row>
      </template>

      <template v-if="form.platform === 'bx'">
        <a-row :gutter="16">
          <a-col :xs="24" :md="8"><a-form-item label="区/县"><a-input v-model="form.area" /></a-form-item></a-col>
        </a-row>
      </template>

      <template v-if="form.platform === 'gxy'">
        <a-row :gutter="16">
          <a-col :xs="24" :md="12"><a-form-item label="区/县"><a-input v-model="form.area" /></a-form-item></a-col>
          <a-col :xs="24" :md="12"><a-form-item label="公司地址"><a-input v-model="form.jobAddress" /></a-form-item></a-col>
        </a-row>
        <a-form-item label="打卡备注">
          <a-input v-model="form.desctext" placeholder="请输入打卡备注" />
        </a-form-item>
        <a-form-item label="浮动打卡">
          <a-switch v-model="form.randomLocation" />
        </a-form-item>
      </template>

      <template v-if="form.platform === 'xyb'">
        <a-row :gutter="16">
          <a-col :xs="24" :md="12"><a-form-item label="地区编码"><a-input v-model="form.adcode" /></a-form-item></a-col>
          <a-col :xs="24" :md="12"><a-form-item label="公司地址"><a-input v-model="form.addressOld" /></a-form-item></a-col>
        </a-row>
        <a-form-item label="打卡备注">
          <a-input v-model="form.reason" placeholder="请输入打卡备注" />
        </a-form-item>
      </template>

      <a-form-item v-if="['zxjy', 'xyb', 'xxy', 'xxt', 'hzj', 'gxzy', 'jxzhjy', 'cxy', 'bx'].includes(form.platform)" label="公司地址">
        <a-input v-model="form.addressOld" placeholder="请输入公司地址" />
      </a-form-item>

      <a-form-item v-if="form.platform === 'qzt'" label="公司地址">
        <a-input v-model="form.officialAddress" placeholder="请输入公司地址" />
      </a-form-item>

      <a-form-item v-if="form.platform !== 'xxy'" label="打卡地址">
        <a-input v-model="form.address" placeholder="请输入打卡地址" />
      </a-form-item>

      <a-form-item v-if="form.platform === 'xxy'" label="打卡地址">
        <a-select v-model="form.address" placeholder="请选择打卡地点" filterable allow-search :filter-option="false" :options="xxyAddressPois" :loading="xxyRemote.loading" @search="xxyAddressSearch" @change="(val) => xxyAddressChange(val as string)" />
        <a-switch v-model="xxyRemote.status" :width="60" inline-prompt active-text="在线搜索" inactive-text="离线搜索" :style="{ marginTop: '8px' }" />
      </a-form-item>

      <a-row :gutter="16">
        <a-col :xs="24" :md="12"><a-form-item label="经度"><a-input v-model="form.lng" placeholder="经度" /></a-form-item></a-col>
        <a-col :xs="24" :md="12"><a-form-item label="纬度"><a-input v-model="form.lat" placeholder="纬度" /></a-form-item></a-col>
      </a-row>

      <a-row :gutter="16">
        <a-col :xs="24" :md="12">
          <a-form-item :label="form.platform === 'zxjy' ? '打卡时间' : '上班打卡时间'">
            <a-time-picker v-if="form.platform === 'zxjy'" v-model="form.check_time" format="HH:mm:ss" style="width: 100%" />
            <a-time-picker v-else v-model="form.up_check_time" format="HH:mm:ss" style="width: 100%" />
          </a-form-item>
        </a-col>
        <a-col v-if="(form.platform === 'qzt' || formOther.down_check) && form.platform !== 'zxjy'" :xs="24" :md="12">
          <a-form-item label="下班打卡时间">
            <a-time-picker v-model="form.down_check_time" format="HH:mm:ss" style="width: 100%" />
          </a-form-item>
        </a-col>
      </a-row>

      <a-row :gutter="16">
        <a-col v-if="['xxy', 'gxy'].includes(form.platform)" :xs="24" :md="12">
          <a-form-item label="上班打卡类型">
            <a-select v-model="form.up_remark">
              <a-option v-for="item in form.platform === 'gxy' ? gxyMarkList : markList" :key="item.key" :value="item.key" :label="item.value" />
            </a-select>
          </a-form-item>
        </a-col>
        <a-col v-if="['gxy', 'xxy', 'hzj', 'gxzy', 'jxzhjy', 'cxy', 'bx'].includes(form.platform)" :xs="24" :md="12">
          <a-form-item label="下班打卡">
            <a-switch v-model="formOther.down_check" @change="(val) => downCheckChange(val as boolean)" />
          </a-form-item>
        </a-col>
        <a-col v-if="['xxy', 'gxy'].includes(form.platform) && formOther.down_check" :xs="24" :md="12">
          <a-form-item label="下班打卡类型">
            <a-select v-model="form.down_remark">
              <a-option v-for="item in form.platform === 'gxy' ? gxyMarkList : markList" :key="item.key" :value="item.key" :label="item.value" />
            </a-select>
          </a-form-item>
        </a-col>
      </a-row>

      <a-form-item label="打卡周期" required>
        <a-checkbox-group v-model="form.check_week">
          <a-checkbox value="0">周一</a-checkbox>
          <a-checkbox value="1">周二</a-checkbox>
          <a-checkbox value="2">周三</a-checkbox>
          <a-checkbox value="3">周四</a-checkbox>
          <a-checkbox value="4">周五</a-checkbox>
          <a-checkbox value="5">周六</a-checkbox>
          <a-checkbox value="6">周日</a-checkbox>
        </a-checkbox-group>
      </a-form-item>

      <a-form-item label="结束时间" required>
        <a-date-picker v-model="form.end_time" placeholder="选择日期" value-format="YYYY-MM-DD" style="width: 100%" />
      </a-form-item>

      <a-row v-if="form.platform === 'gxy'" :gutter="16">
        <a-col :xs="24" :md="12">
          <a-form-item label="项目开始时间">
            <a-date-picker v-model="form.projectStartTime" value-format="YYYY-MM-DD" style="width: 100%" @change="onGxyProjectStartChange" />
          </a-form-item>
        </a-col>
        <a-col :xs="24" :md="12">
          <a-form-item label="今天是第几周">
            <a-input-number v-model="form.nowWeekNum" :min="0" :precision="0" :step="1" style="width: 100%" @change="onGxyWeekChange" />
          </a-form-item>
        </a-col>
      </a-row>

      <a-divider>报告及节假日设置</a-divider>

      <a-form-item v-if="form.platform !== 'qzt'" label="日报设置">
        <a-space>
          <a-switch v-model="form.day_paper" />
          <span v-if="form.day_paper" style="font-size: 12px; color: var(--color-text-3);">字数范围 (0为不限)</span>
        </a-space>
      </a-form-item>

      <template v-if="form.platform !== 'qzt' && form.day_paper">
        <a-row :gutter="16">
          <a-col :xs="12" :md="12"><a-form-item label="最小字数"><a-input-number v-model="form.paperNumSetting.day.minSize" :min="0" :step="100" style="width: 100%" /></a-form-item></a-col>
          <a-col :xs="12" :md="12"><a-form-item label="最大字数"><a-input-number v-model="form.paperNumSetting.day.maxSize" :min="0" :step="100" style="width: 100%" /></a-form-item></a-col>
        </a-row>
      </template>

      <a-form-item label="周报设置"><a-switch v-model="form.week_paper" /></a-form-item>
      <template v-if="form.week_paper">
        <a-row :gutter="16">
          <a-col :xs="24" :md="24">
            <a-form-item label="周报提交时间 (周一至周日: 1-7)"><a-input-number v-model="form.weekPaperSubmitWeek" :min="1" :max="7" :step="1" style="width: 100%" /></a-form-item>
          </a-col>
          <a-col v-if="form.platform !== 'qzt'" :xs="12" :md="12"><a-form-item label="最小字数"><a-input-number v-model="form.paperNumSetting.week.minSize" :min="0" :step="100" style="width: 100%" /></a-form-item></a-col>
          <a-col v-if="form.platform !== 'qzt'" :xs="12" :md="12"><a-form-item label="最大字数"><a-input-number v-model="form.paperNumSetting.week.maxSize" :min="0" :step="100" style="width: 100%" /></a-form-item></a-col>
        </a-row>
      </template>

      <a-form-item label="月报设置"><a-switch v-model="form.month_paper" /></a-form-item>
      <template v-if="form.month_paper">
        <a-row :gutter="16">
          <a-col :xs="24" :md="24">
            <a-form-item label="月报提交时间 (0为月底)"><a-input-number v-model="form.monthPaperSubmitMonth" :min="0" :max="28" :step="1" style="width: 100%" /></a-form-item>
          </a-col>
          <a-col v-if="form.platform !== 'qzt'" :xs="12" :md="12"><a-form-item label="最小字数"><a-input-number v-model="form.paperNumSetting.month.minSize" :min="0" :step="100" style="width: 100%" /></a-form-item></a-col>
          <a-col v-if="form.platform !== 'qzt'" :xs="12" :md="12"><a-form-item label="最大字数"><a-input-number v-model="form.paperNumSetting.month.maxSize" :min="0" :step="100" style="width: 100%" /></a-form-item></a-col>
        </a-row>
      </template>

      <a-divider style="margin-top: 0" />

      <a-form-item label="遵循法定节假日"><a-switch v-model="form.holiday" /></a-form-item>

      <a-form-item label="报告库选择">
        <a-select v-model="form.paper_router" placeholder="请选择报告库" style="width: 100%">
          <a-option :value="2" label="系统生成" />
        </a-select>
      </a-form-item>

      <div style="display: flex; align-items: center; justify-content: space-between; margin-top: 20px;">
        <div>
          <span style="color: var(--color-text-2);">预计扣费：</span>
          <span style=" font-size: 18px; font-weight: bold;color: rgb(var(--danger-6));">￥{{ isEdit ? editPrice : currentPrice }}</span>
        </div>
        <a-space>
          <a-button v-throttle-click @click="visible = false">取消</a-button>
          <a-button v-throttle-click type="primary" :loading="addLoading" @click="handleSubmit">{{ isEdit ? '修改订单' : '确认添加' }}</a-button>
        </a-space>
      </div>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { computed, reactive, ref } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'
import { calcTrueDays } from '../utils/copOrder'

const props = defineProps<{
  copPrices: Record<string, number>
}>()

const emit = defineEmits<{
  (e: 'success'): void
}>()

const { isMobile } = useDevice()

const visible = ref(false)
const isEdit = ref(false)

const platformList = [
  { value: 'zxjy', label: '职校家园' },
  { value: 'qzt', label: '黔职通' },
  { value: 'gxy', label: '工学云' },
  { value: 'xyb', label: '校友帮' },
  { value: 'xxy', label: '习迅云&宁夏' },
  { value: 'xxt', label: '学习通' },
  { value: 'hzj', label: '慧职教' },
  { value: 'gxzy', label: '广西职业' },
  { value: 'jxzhjy', label: '江西智慧教育' },
  { value: 'cxy', label: '成学云' },
  { value: 'bx', label: '博行' }
]

const markList = [
  { key: '0', value: '上班' },
  { key: '1', value: '因公外出' },
  { key: '2', value: '假期' },
  { key: '3', value: '请假' },
  { key: '4', value: '轮岗' },
  { key: '5', value: '回校' },
  { key: '6', value: '外宿' },
  { key: '7', value: '在家' },
  { key: '8', value: '下班' },
  { key: '9', value: '学习' },
  { key: '10', value: '毕业设计' },
  { key: '11', value: '院区轮转' },
  { key: '13', value: '集训' },
  { key: '14', value: '休息' }
]

const gxyMarkList = [
  { key: '1', value: '上班' },
  { key: '2', value: '下班' },
  { key: '3', value: '休息日/节假' }
]

const defaultForm = {
  id: 0,
  platform: 'zxjy',
  runType: 1,
  school: '',
  schoolName: '',
  schoolId: '',
  url: '',
  addressName: '',
  up_remark: '0',
  down_remark: '8',
  phone: '',
  password: '',
  name: '',
  gwName: '',
  customizedGwName: '',
  phone_name: 'HUAWEI|HUAWEIELE AL00|11',
  country: '中国',
  province: '',
  city: '',
  area: '',
  adcode: '',
  addressOld: '',
  officialAddress: '',
  jobAddress: '',
  address: '',
  lat: '',
  lng: '',
  reason: '',
  projectName: '',
  desctext: '',
  randomLocation: true,
  check_time: '',
  up_check_time: '',
  down_check_time: '',
  check_week: [] as string[],
  end_time: '',
  projectStartTime: '',
  nowWeekNum: 0,
  wxpush: '',
  day_paper: false,
  week_paper: false,
  month_paper: false,
  weekPaperSubmitWeek: 7,
  monthPaperSubmitMonth: 0,
  paper_router: 2,
  payType: 0,
  holiday: false,
  paperNumSetting: {
    day: { minSize: 0, maxSize: 0 },
    week: { minSize: 0, maxSize: 0 },
    month: { minSize: 0, maxSize: 0 },
    summary: { minSize: 0, maxSize: 0 }
  }
}

const form = reactive<any>({ ...defaultForm })
const formOther = reactive({ down_check: false })
const addLoading = ref(false)
const userSchool = ref(true)
const price = ref(0)

const xxySchoolList = ref<any[]>([])
const xxtSchoolList = ref<any[]>([])
const hzjSchoolList = ref<any[]>([])
const xxyAddressPois = ref<any[]>([])
const xxyRemote = reactive({ status: false, loading: false })

function openForAdd(platform = defaultForm.platform) {
  isEdit.value = false
  Object.assign(form, { ...defaultForm })
  form.check_week = []
  form.projectStartTime = ''
  form.nowWeekNum = 0
  formOther.down_check = false
  userSchool.value = true
  onPlatformChange(platformList.some((item) => item.value === platform) ? platform : defaultForm.platform)
  visible.value = true
}

function openForEdit(data: any, platform: string) {
  isEdit.value = true
  Object.assign(form, { ...data, platform })
  form.up_remark = platform === 'gxy' ? normalizeGxyMark(data.up_remark, '1') : platform === 'xxy' ? String(data.up_remark ?? '0') : '0'
  form.down_remark = platform === 'gxy' ? normalizeGxyMark(data.down_remark, '2') : platform === 'xxy' ? String(data.down_remark ?? '8') : '8'
  form.projectStartTime = platform === 'gxy' ? String(data.projectStartTime ?? '').split(/[ T]/)[0] : ''
  form.nowWeekNum = platform === 'gxy' && Object.prototype.hasOwnProperty.call(data, 'nowWeekNum') ? Number(data.nowWeekNum) || 0 : 0
  formOther.down_check = Boolean(data.down_check_time) || ['qzt', 'gxy'].includes(platform)
  form.old_end_time = data.end_time
  form.old_check_week = data.check_week?.split(',') || []
  form.check_week = data.check_week?.split(',') || []
  form.holiday = data.holiday === 1
  form.day_paper = data.day_paper === 1
  form.week_paper = data.week_paper === 1
  form.month_paper = data.month_paper === 1
  form.weekPaperSubmitWeek = (data.weekPaperSubmitWeek || 0) + 1
  if (data.paperNumSetting) {
    try {
      form.paperNumSetting = JSON.parse(data.paperNumSetting)
    } catch {
      form.paperNumSetting = defaultForm.paperNumSetting
    }
  }
  if (platform === 'xxt') {
    userSchool.value = !data.schoolId
  }
  if (platform === 'gxy') {
    normalizeGxyFields()
  }
  price.value = props.copPrices[platform] || 0
  visible.value = true
}

function formatLocalDate(date: Date) {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

function normalizeGxyMark(value: unknown, fallback: string) {
  const raw = String(value ?? '')
  const matched = raw.match(/[123]/)?.[0] || raw
  return ['1', '2', '3'].includes(matched) ? matched : fallback
}

function onGxyProjectStartChange() {
  if (form.platform !== 'gxy') return
  if (!form.projectStartTime) {
    form.nowWeekNum = 0
    return
  }
  const start = new Date(`${String(form.projectStartTime).split(/[ T]/)[0]}T00:00:00`)
  if (Number.isNaN(start.getTime())) {
    form.nowWeekNum = 0
    return
  }
  const weeks = Math.ceil((Date.now() - start.getTime()) / (7 * 24 * 60 * 60 * 1000))
  form.nowWeekNum = Math.max(0, weeks)
}

function onGxyWeekChange(value: number | undefined) {
  if (form.platform !== 'gxy') return
  const week = Number(value)
  if (!Number.isInteger(week) || week < 1) {
    return
  }
  const start = new Date()
  start.setHours(0, 0, 0, 0)
  start.setDate(start.getDate() - (week - 1) * 7)
  form.projectStartTime = formatLocalDate(start)
}

function normalizeGxyFields() {
  if (form.platform !== 'gxy') return
  form.up_remark = normalizeGxyMark(form.up_remark, '1')
  form.down_remark = normalizeGxyMark(form.down_remark, '2')
  form.projectStartTime = form.projectStartTime ? String(form.projectStartTime).split(/[ T]/)[0] : ''
  if (!form.nowWeekNum && form.projectStartTime) {
    onGxyProjectStartChange()
  } else {
    form.nowWeekNum = Math.max(0, Number(form.nowWeekNum) || 0)
  }
}

const currentPrice = computed(() => {
  if (form.end_time && form.check_week.length > 0) {
    let day = calcTrueDays(form.end_time, form.check_week)
    if (form.platform === 'xyb' && form.runType === 3) day = day * 5
    return (price.value * day).toFixed(2)
  }
  return '0'
})

const editPrice = computed(() => {
  if (!isEdit.value || !form.end_time || !form.check_week.length) return '0'
  const now = new Date().getTime()
  const oldEnd = new Date(`${form.old_end_time} 23:59:59`).getTime()
  const newEnd = new Date(`${form.end_time} 23:59:59`).getTime()
  let day = 0
  if (now >= oldEnd && now < newEnd) {
    day = calcTrueDays(form.end_time, form.check_week)
  } else {
    const oldDay = calcTrueDays(form.old_end_time, form.old_check_week)
    const newDay = calcTrueDays(form.end_time, form.check_week)
    day = newDay - oldDay
  }
  if (day < 0) day = 0
  if (form.platform === 'xyb' && form.runType === 3) day = day * 5
  return (price.value * day).toFixed(2)
})

function getPrice(platform: string) {
  if (['xyb', 'zxjy', 'xxy', 'xxt', 'hzj', 'cxy', 'bx'].includes(platform)) {
    formOther.down_check = false
    form.down_check_time = ''
  } else {
    formOther.down_check = true
    form.down_check_time = ''
  }
  price.value = props.copPrices[platform] || 0
}

function onPlatformChange(platform: string) {
  form.platform = platform
  getPrice(platform)
  if (platform === 'gxy') {
    form.up_remark = '1'
    form.down_remark = '2'
  } else if (platform === 'xxy') {
    form.up_remark = '0'
    form.down_remark = '8'
  }
  if (platform !== 'gxy') {
    form.projectStartTime = ''
    form.nowWeekNum = 0
  }
}

function xxtLoginTypeChange() {
  if (userSchool.value) {
    form.schoolId = ''
    form.school = ''
  }
}

function onSchoolChange(value: string, platform: string) {
  if (platform === 'xxy') {
    const school = xxySchoolList.value.find((item) => item.value === value)
    if (school) {
      form.school = school.text
      form.url = school.url
      form.schoolId = school.value
    }
  } else if (platform === 'xxt') {
    const school = xxtSchoolList.value.find((item) => item.value === value)
    if (school) {
      form.school = school.text
      form.schoolId = school.value
    }
  } else if (platform === 'hzj') {
    const school = hzjSchoolList.value.find((item) => item.value === value)
    if (school) {
      form.schoolName = school.text
      form.schoolId = school.value
    }
  }
}

async function xxyAddressSearch(query: string) {
  if (!query) {
    xxyAddressPois.value = []
    return
  }
  xxyRemote.loading = true
  try {
    const res: any = await http.post('/cop_order/searchPoi', { form: { text: query, lat: form.lat, lng: form.lng } })
    xxyAddressPois.value = res.data?.addressPois?.map((item: any) => ({ ...item, label: item.value + item.text, textValue: item.value + item.text })) || []
  } finally {
    xxyRemote.loading = false
  }
}

function xxyAddressChange(value: string) {
  const addr = xxyAddressPois.value.find((item) => item.value === value)
  if (addr) {
    form.address = addr.value
    form.addressName = addr.addressName
    form.lat = addr.lat
    form.lng = addr.lng
  }
}

function downCheckChange(val: boolean) {
  if (!val) {
    form.down_check_time = ''
  }
}

async function getPhoneInfo() {
  try {
    const res: any = await http.post('/cop_order/getPhoneInfo', { ...form })
    const data = res.data
    if (form.platform === 'zxjy') {
      form.name = data.name
      form.address = data.address
      form.gwName = data.gwName
      form.customizedGwName = data.gwName
      form.lat = data.lat
      form.lng = data.lng
      form.addressOld = data.addressOld
      Message.success('地址、经纬度自动配置成功')
    } else if (form.platform === 'qzt') {
      form.name = data.name
      form.up_check_time = data.checkInTime
      form.down_check_time = data.checkOutTime
      form.end_time = data.endTime
      form.lng = data.longitude
      form.lat = data.latitude
      form.officialAddress = data.address
      form.address = data.officialAddress
      form.gwName = data.gwName
      form.check_week = data.weekList.split(',').map((item: string) => {
        const num = Number(item)
        if (num > 1) return String(num - 2)
        else if (num === 1) return '6'
        return undefined
      })
      Message.success('上下班打卡时间、实习结束时间、打卡周期、地址、经纬度自动配置成功')
    } else if (form.platform === 'gxy') {
      form.name = data.name
      form.gwName = data.jobName
      form.lng = data.lng
      form.lat = data.lat
      form.jobAddress = data.jobAddress
      form.address = data.address
      form.province = data.jobProvince
      form.city = data.jobCity
      form.area = data.jobArea
      form.projectName = data.planName
      if (data.projectStartTime) {
        form.projectStartTime = String(data.projectStartTime).split(/[ T]/)[0]
      }
      if (data.nowWeekNum !== undefined && data.nowWeekNum !== null && data.nowWeekNum !== '') {
        form.nowWeekNum = Math.max(0, Number(data.nowWeekNum) || 0)
      } else {
        onGxyProjectStartChange()
      }
      if (data.up_remark !== undefined) form.up_remark = normalizeGxyMark(data.up_remark, '1')
      if (data.down_remark !== undefined) form.down_remark = normalizeGxyMark(data.down_remark, '2')
      Message.success('地址、经纬度和项目时间自动配置成功')
    } else if (form.platform === 'xyb') {
      form.addressOld = data.addressOld
      form.address = data.address
      form.lng = data.lng
      form.lat = data.lat
      form.adcode = data.adcode
      form.province = data.province
      form.country = data.country
      form.city = data.city
      form.day_paper = data.checkOrder.needDailyBlogs
      form.week_paper = data.checkOrder.needWeeklyBlogs
      form.month_paper = data.checkOrder.needMonthlyBlogs
      form.gwName = data.checkOrder.gwName
      form.name = data.checkOrder.name
      form.projectName = data.checkOrder.planName
      if (data.checkOrder.clockRuleType === 1) {
        formOther.down_check = true
        Message.warning('该账号需要进行下班打卡，请设置下班打卡时间')
      } else {
        form.down_check_time = ''
        formOther.down_check = false
      }
      Message.success('日周月报、地址、经纬度自动配置成功')
    } else if (form.platform === 'xxy') {
      form.name = data.name
      form.lng = data.lng
      form.lat = data.lat
      form.province = data.province
      form.city = data.city
      form.addressOld = data.addressOld
      form.gwName = data.gwName
      form.day_paper = data.day_paper
      form.week_paper = data.week_paper
      form.month_paper = data.month_paper
      xxyAddressPois.value = data.addressPois.map((item: any) => ({ ...item, label: item.value + item.text, textValue: item.value + item.text }))
      if (data.addressPois.length > 0) {
        form.address = data.address
        form.addressName = data.addressName
      }
      Message.success('日周月报、地址、经纬度自动配置成功')
    } else if (form.platform === 'xxt') {
      form.name = data.name
      form.lng = data.lng
      form.lat = data.lat
      form.address = data.address
      form.addressOld = data.addressOld
      form.gwName = data.gwName
      form.day_paper = data.day_paper
      form.week_paper = data.week_paper
      form.month_paper = data.month_paper
      form.projectName = data.planName
      if (data.up_check_time && data.down_check_time) {
        formOther.down_check = true
        form.up_check_time = data.up_check_time
        form.down_check_time = data.down_check_time
        Message.success('日周月报、地址、经纬度、上下班打卡时间自动配置成功')
      } else {
        form.down_check_time = ''
        formOther.down_check = false
        Message.success('日周月报、地址、经纬度自动配置成功，无需下班打卡')
      }
    } else if (form.platform === 'hzj') {
      form.name = data.name
      form.lng = data.lng
      form.lat = data.lat
      form.address = data.address
      form.addressOld = data.addressOld
      form.gwName = data.gwName
      form.day_paper = data.day_paper === 1
      form.week_paper = data.week_paper === 1
      form.month_paper = data.month_paper === 1
      Message.success('日周月报、地址、经纬度自动配置成功')
    } else if (form.platform === 'gxzy') {
      form.name = data.name
      form.lng = data.lng
      form.lat = data.lat
      form.address = data.address
      form.addressOld = data.addressOld
      form.gwName = data.gwName
      form.day_paper = data.day_paper === 2
      form.week_paper = data.week_paper === 2
      form.month_paper = data.month_paper === 2
      form.projectName = data.planName
      Message.success('地址、经纬度自动配置成功')
    } else if (form.platform === 'jxzhjy') {
      form.name = data.name
      form.lng = data.lng
      form.lat = data.lat
      form.address = data.address
      form.addressOld = data.addressOld
      form.gwName = data.gwName
      form.day_paper = data.day_paper === 1
      form.week_paper = data.week_paper === 1
      form.month_paper = data.month_paper === 1
      form.projectName = data.planName
      Message.success('日周月报、地址、经纬度自动配置成功')
    } else if (form.platform === 'cxy') {
      form.name = data.name
      form.projectName = data.planName
      form.gwName = data.gwName
      form.address = data.address
      form.addressOld = data.addressOld
      form.lng = data.lng
      form.lat = data.lat
      form.day_paper = Number(data.day_paper) === 1
      form.week_paper = Number(data.week_paper) === 1
      form.month_paper = Number(data.month_paper) === 1
      Message.success('信息获取成功，请补充其余必填信息')
    } else if (form.platform === 'bx') {
      form.name = data.name
      form.projectName = data.planName
      form.gwName = data.gwName
      form.address = data.address
      form.addressOld = data.addressOld
      form.lng = data.lng
      form.lat = data.lat
      form.province = data.province
      form.city = data.city
      form.area = data.area
      form.day_paper = Number(data.day_paper) === 1
      form.week_paper = Number(data.week_paper) === 1
      form.month_paper = Number(data.month_paper) === 1
      Message.success('信息获取成功，请补充其余必填信息')
    } else {
      Message.warning('未匹配到项目')
    }
  } catch { /* empty */ }
}

async function xxtSearchSchool(value: string) {
  if (!value) return
  try {
    const res: any = await http.post('/cop_order/getSchoolList', { type: 'xxt', filter: value })
    if (res.data) {
      xxtSchoolList.value = res.data.map((item: any) => ({ label: item.name, text: item.name, value: item.schoolid }))
    }
  } catch {
    xxtSchoolList.value = []
  }
}

async function loadSchoolLists() {
  const [xxyRes, hzjRes] = await Promise.all([
    http.post('/cop_order/getSchoolList', { type: 'xxy' }).catch(() => ({ data: null })),
    http.post('/cop_order/getSchoolList', { type: 'hzj' }).catch(() => ({ data: null }))
  ])
  if ((xxyRes as any).data) {
    const list: any[] = []
    ;(xxyRes as any).data.forEach((par: any) => {
      par.schools?.forEach((item: any) => {
        const exists = list.some((s) => s.value === item.school_id)
        if (exists) item.school_id = `${item.school_id} `
        list.push({ label: item.school_name, text: item.school_name, value: item.school_id, url: item.differ_api })
      })
    })
    xxySchoolList.value = list
  }
  if ((hzjRes as any).data) {
    const list: any[] = []
    for (const key in (hzjRes as any).data) {
      ;(hzjRes as any).data[key].forEach((item: any) => {
        list.push({ label: item.schoolName, text: item.schoolName, value: item.schoolId })
      })
    }
    hzjSchoolList.value = list
  }
}

onMounted(() => {
  loadSchoolLists()
})

async function handleSubmit() {
  if (!form.phone || !form.password) {
    return Message.error('请填写账号和密码')
  }
  if (form.check_week.length === 0) {
    return Message.error('请选择打卡周期')
  }
  if (!form.end_time) {
    return Message.error('请选择结束时间')
  }
  addLoading.value = true
  try {
    const params = {
      ...form,
      paperNumSetting: JSON.stringify(form.paperNumSetting),
      check_week: form.check_week.join(','),
      holiday: form.holiday ? 1 : 2,
      day_paper: form.day_paper ? 1 : 2,
      week_paper: form.week_paper ? 1 : 2,
      month_paper: form.month_paper ? 1 : 2,
      weekPaperSubmitWeek: form.weekPaperSubmitWeek - 1,
      randomLocation: form.randomLocation ? 1 : 2,
      up_remark: String(form.up_remark),
      down_remark: String(form.down_remark),
      nowWeekNum: Math.max(0, Number(form.nowWeekNum) || 0)
    }
    const url = isEdit.value ? '/cop_order/edit' : '/cop_order/add'
    const res: any = await http.post(url, { form: params })
    Message.success(res.message)
    visible.value = false
    emit('success')
  } finally {
    addLoading.value = false
  }
}

defineExpose({ openForAdd, openForEdit })
</script>
