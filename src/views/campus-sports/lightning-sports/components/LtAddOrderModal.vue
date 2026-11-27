<template>
  <a-modal
    v-model:visible="visible"
    title="新增跑步订单"
    :width="isMobile ? '100%' : '480px'"
    :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :mask-closable="false"
    @cancel="close"
  >
    <a-form :model="userInfoForm" layout="vertical">
      <a-row :gutter="16">
        <a-col :span="24">
          <a-form-item label="选择项目" required>
            <a-select v-model="addForm.project_id" placeholder="请选择项目">
              <a-option v-for="item in lightningList" :key="item.id" :value="item.id">
                <SportsOptionLabel :name="item.name" :price="item.basePrice || 0" :unit="isFlashRunProjectItem(item) ? '公里' : '次'" />
              </a-option>
            </a-select>
          </a-form-item>
        </a-col>
        <template v-if="isShandianCampusProject">
          <a-col :span="24">
          <a-form-item label="登录方式">
            <a-radio-group v-model="addForm.login_type" type="button">
              <a-radio value="password">账号密码登录</a-radio>
              <a-radio value="code">验证码登录</a-radio>
            </a-radio-group>
          </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
          <a-form-item label="学校名称" required>
            <a-input v-model="userInfoForm.school_name" placeholder="请输入学校名称" allow-clear />
          </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
          <a-form-item label="手机号" required>
            <a-input v-model="userInfoForm.phone" placeholder="请输入手机号" allow-clear />
          </a-form-item>
          </a-col>
          <a-col v-if="addForm.login_type === 'password'" :xs="24" :sm="12">
          <a-form-item label="密码">
            <a-input-password v-model="userInfoForm.password" placeholder="老单可不用密码" allow-clear />
          </a-form-item>
          </a-col>
          <a-col v-if="addForm.login_type === 'code'" :xs="24" :sm="12">
          <a-form-item label="验证码" required>
            <a-space>
              <a-input v-model="userInfoForm.code" placeholder="输入验证码" allow-clear style="width: 120px" />
              <a-button type="outline" @click="sendCode">发送验证码</a-button>
            </a-space>
          </a-form-item>
          </a-col>
          <a-col :span="24">
          <a-form-item>
            <a-button type="primary" :loading="queryLoading" @click="addForm.login_type === 'password' ? getUserInfoByPassword() : getUserInfoByCode()">
              验证并获取跑步计划
            </a-button>
          </a-form-item>
          </a-col>
        </template>
        <template v-else>
          <a-col :xs="24" :sm="12">
            <a-form-item :label="flashRunCurrentProject.accountLabel" required>
              <a-input v-model="flashRunForm.account" :placeholder="`请输入${flashRunCurrentProject.accountLabel}`" allow-clear />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="密码" required>
              <a-input-password v-model="flashRunForm.password" placeholder="请输入密码" allow-clear />
            </a-form-item>
          </a-col>
          <a-col :span="24">
            <a-form-item>
              <a-button type="primary" :loading="queryLoading" @click="flashRunGetUserInfo">
                查询账号信息
              </a-button>
            </a-form-item>
          </a-col>
        </template>
      </a-row>
    </a-form>

    <template v-if="userInfo && isShandianCampusProject">
      <a-divider />
      <a-form :model="addForm" layout="vertical">
        <a-row :gutter="16">
          <a-col :xs="24" :sm="12">
            <a-form-item label="跑步类型">
              <a-radio-group v-model="addForm.run_type">
                <a-radio value="SUN">阳光跑</a-radio>
                <a-radio value="FREE">自由跑</a-radio>
              </a-radio-group>
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="单次公里数">
              <a-input-number v-model="addForm.dis" :min="0.1" :max="15.0" :step="0.1" :precision="1" style="width: 100%">
                <template #suffix>公里</template>
              </a-input-number>
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="跑步计划">
              <div class="run-rule-actions">
                <a-select v-model="addForm.run_rule_id" class="run-rule-actions__select" placeholder="请选择学校打卡计划">
                  <a-option v-for="item in runRuleList" :key="item.run_rule_id" :value="item.run_rule_id" :label="item.label" />
                </a-select>
                <a-popconfirm v-if="isShandianCampusProject" content="确认当前跑步计划有误？请勿频繁重复提交！" @ok="handleUpdatePlan">
                  <a-button type="outline" status="warning" :loading="updatePlanLoading">
                    <template #icon><IconRefresh /></template>更新计划
                  </a-button>
                </a-popconfirm>
              </div>
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="跑步区域">
              <a-select v-model="addForm.zone_id" placeholder="请选择打卡区域">
                <a-option v-for="item in zoneList" :key="item.zone_id" :value="item.zone_id" :label="`${item.sub_school?.school?.name || ''} - ${item.name}`" />
              </a-select>
            </a-form-item>
          </a-col>
        </a-row>
      </a-form>

      <a-divider>执行时段</a-divider>
      <a-space style="margin-bottom: 12px">
        <a-button v-throttle-click type="primary" @click="addPlanTime">
          <template #icon><IconPlus /></template>新增时段
        </a-button>
      </a-space>

      <a-empty v-if="planTimeConfig.length === 0" description="请点击上方新增跑步时段" />

      <a-space v-else direction="vertical" :size="12" style="width: 100%">
        <a-collapse :default-active-key="planTimeConfig.map((_, i) => `time-${i}`)">
          <a-collapse-item v-for="(item, index) in planTimeConfig" :key="`time-${index}`" :header="`时段 ${index + 1}: ${planTimeShow(index)}`">
            <template #extra>
              <a-button type="text" status="danger" size="small" @click.stop="removePlanTime(index)">
                <template #icon><IconDelete /></template>
              </a-button>
            </template>
            <a-row :gutter="16">
              <a-col :span="24">
                <a-form-item label="时间范围" style="margin-bottom: 8px;">
                  <div v-if="isMobile" style="display: flex; gap: 8px; align-items: center; width: 100%;">
                    <a-time-picker v-model="item.time_range[0]" format="HH:mm" style="flex: 1" />
                    <span style="color: var(--color-text-2);">至</span>
                    <a-time-picker v-model="item.time_range[1]" format="HH:mm" style="flex: 1" />
                  </div>
                  <a-time-picker v-else v-model="item.time_range" type="time-range" format="HH:mm" style="width: 100%" />
                </a-form-item>
              </a-col>
              <a-col :span="24">
                <a-form-item label="开始日期" style="margin-bottom: 8px;">
                  <a-date-picker v-model="item.start_date" format="YYYY-MM-DD" style="width: 100%" />
                </a-form-item>
              </a-col>
              <a-col :span="24">
                <a-form-item label="执行天数" style="margin-bottom: 8px;">
                  <a-input-number v-model="item.num" :min="1" :max="365" style="width: 100%">
                    <template #suffix>天</template>
                  </a-input-number>
                </a-form-item>
              </a-col>
              <a-col :span="24">
                <a-form-item label="执行星期" style="margin-bottom: 8px;">
                  <a-select v-model="item.week" multiple placeholder="选择周期" :max-tag-count="2" style="width: 100%">
                    <a-option v-for="w in weekOptions" :key="w.value" :value="w.value" :label="w.label" />
                  </a-select>
                </a-form-item>
              </a-col>
            </a-row>
            <a-space wrap style="margin-top: 8px">
              <a-tag v-for="task in planTimeList[index]?.task_list" :key="task.start_time" color="blue">
                {{ task.start_time }}
              </a-tag>
            </a-space>
          </a-collapse-item>
        </a-collapse>
      </a-space>
    </template>

    <template v-if="flashRunUserInfo && isFlashRunProject">
      <a-divider />
      <a-form :model="flashRunForm" layout="vertical">
        <a-row :gutter="16">
          <a-col :xs="24" :sm="12">
            <a-form-item label="跑步计划">
              <a-select v-model="flashRunForm.run_type" placeholder="请选择跑步计划">
                <a-option v-for="item in flashRunCurrentProject.runTypes" :key="item.value" :value="item.value" :label="item.label" />
              </a-select>
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item :label="flashRunCurrentProject.zoneLabel">
              <a-select v-model="flashRunForm.zone_value" placeholder="请选择">
                <a-option v-for="item in flashRunZoneList" :key="item.id" :value="item.id" :label="item.name" />
              </a-select>
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="下单公里">
              <a-input-number v-model="flashRunForm.dis" :min="flashRunDistanceMin" :max="flashRunDistanceMax" :step="0.1" :precision="1" style="width: 100%" @change="flashRunNormalizeDistance">
                <template #suffix>公里</template>
              </a-input-number>
              <div class="distance-tip">{{ flashRunDistanceHint }}</div>
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="开始日期">
              <a-date-picker v-model="flashRunPlan.start_date" format="YYYY-MM-DD" style="width: 100%" />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="开始时间">
              <a-time-picker v-model="flashRunPlan.start_time" format="HH:mm" style="width: 100%" />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="结束时间">
              <a-time-picker v-model="flashRunPlan.end_time" format="HH:mm" style="width: 100%" />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="次数">
              <a-input-number v-model="flashRunPlan.num" :min="1" :max="365" :precision="0" style="width: 100%" />
            </a-form-item>
          </a-col>
          <a-col :xs="24" :sm="12">
            <a-form-item label="跑步周期">
              <a-select v-model="flashRunPlan.week" multiple placeholder="选择跑步周期" :max-tag-count="2" style="width: 100%">
                <a-option v-for="w in weekOptions" :key="w.value" :value="w.value" :label="w.label" />
              </a-select>
            </a-form-item>
          </a-col>
        </a-row>
      </a-form>
    </template>

    <template #footer>
      <div class="modal-footer-custom">
        <SportsPriceSummary
          v-if="orderTaskTotal > 0"
          :amount="orderTotalPrice"
          label="合计价格"
        />
        <div v-else style="flex: 1"></div>
        <a-space>
          <a-button @click="close">取消</a-button>
          <a-button type="primary" :loading="addLoading" :disabled="submitDisabled" @click="handleAdd">
            立即下单
          </a-button>
        </a-space>
      </div>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { IconDelete, IconPlus, IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'
import SportsOptionLabel from '../../components/SportsOptionLabel.vue'
import SportsPriceSummary from '../../components/SportsPriceSummary.vue'
import { useSportsPriceScale } from '../../composables/useSportsPriceScale'

const props = defineProps<{
  lightningList: Array<{ id: string, name: string, basePrice: string | number, announcement?: string }>
}>()

const emit = defineEmits<{
  (e: 'success'): void
}>()

const visible = ref(false)
const { isMobile } = useDevice()
const { formatSportsPrice } = useSportsPriceScale()

const addLoading = ref(false)
const queryLoading = ref(false)
const updatePlanLoading = ref(false)
const userInfoForm = reactive({ phone: '', code: '', password: '', school_name: '' })
const userInfo = ref<any>(null)
const flashRunUserInfo = ref<any>(null)
const addForm = reactive({
  project_id: '',
  login_type: 'password',
  run_type: 'SUN',
  run_rule_id: undefined as number | undefined,
  zone_id: undefined as number | undefined,
  dis: 1.0,
  phone: '',
  password: '',
  student_id: '',
  school_name: ''
})
const flashRunForm = reactive({
  account: '',
  password: '',
  run_type: '1',
  zone_value: '',
  dis: 1,
  uid: '',
  student_id: ''
})
const flashRunPlan = reactive({
  start_date: todayText(),
  start_time: '08:00',
  end_time: '22:00',
  num: 1,
  week: [1, 2, 3, 4, 5, 6, 0]
})

const planTimeConfig = ref<any[]>([])
const planTimeList = ref<any[]>([])

const flashRunProjectOptions: Record<string, {
  accountLabel: string
  zoneLabel: string
  zoneField: 'zone_id' | 'fence_id'
  runTypes: Array<{ value: string, label: string }>
}> = {
  xiaobudian: {
    accountLabel: '手机号',
    zoneLabel: '围栏',
    zoneField: 'fence_id',
    runTypes: [
      { value: '1', label: '学分跑' },
      { value: '4', label: '休闲跑' }
    ]
  },
  sportworld: {
    accountLabel: '账号',
    zoneLabel: '跑区',
    zoneField: 'zone_id',
    runTypes: [
      { value: '1', label: '计分跑' },
      { value: '4', label: '自由跑' }
    ]
  }
}

const weekOptions = [
  { value: 1, label: '周一' },
  { value: 2, label: '周二' },
  { value: 3, label: '周三' },
  { value: 4, label: '周四' },
  { value: 5, label: '周五' },
  { value: 6, label: '周六' },
  { value: 0, label: '周日' }
]

const add = (projectId?: string) => {
  addForm.project_id = props.lightningList.find((item) => item.id === projectId)?.id || props.lightningList[0]?.id || ''
  resetShandianState()
  resetFlashRunState()
  visible.value = true
}

const close = () => {
  visible.value = false
}

watch(() => props.lightningList, (list) => {
  if (!addForm.project_id && list.length > 0) {
    addForm.project_id = list[0].id
  }
}, { immediate: true })

const runRuleList = computed(() => userInfo.value?.student?.run_rule_lst || [])
const zoneList = computed(() => userInfo.value?.zone_list || [])
const taskTotal = computed(() => planTimeList.value.reduce((sum, item) => sum + (item?.task_list?.length || 0), 0))
const selectedProject = computed(() => props.lightningList.find((item) => item.id === addForm.project_id))
const selectedProjectId = computed(() => selectedProject.value?.id || addForm.project_id || '')
const isShandianCampusProject = computed(() => selectedProject.value?.id === 'shandian_xdxy' || selectedProject.value?.name === '闪动校园')
const flashRunProject = computed(() => {
  if (selectedProject.value?.id === 'shandian_ydsj' || selectedProject.value?.name === '运动世界') return 'sportworld'
  if (selectedProject.value?.id === 'shandian_xbd' || selectedProject.value?.name === '小步点') return 'xiaobudian'
  return ''
})
const isFlashRunProject = computed(() => flashRunProject.value === 'sportworld' || flashRunProject.value === 'xiaobudian')
const selectedProjectPrice = computed(() => Number(selectedProject.value?.basePrice || 0))
const flashRunCurrentProject = computed(() => flashRunProjectOptions[flashRunProject.value] || flashRunProjectOptions.sportworld)
const flashRunStudent = computed(() => flashRunUserInfo.value?.student || {})
const flashRunZoneList = computed(() => {
  const student = flashRunStudent.value
  if (flashRunProject.value === 'xiaobudian') {
    return (student.fences || []).map((item: any) => ({ id: item.fence_id, name: item.name }))
  }

  const zones: Array<{ id: string | number, name: string }> = []
  if (student.default_zone_id || student.default_zone) {
    zones.push({
      id: student.default_zone_id || student.default_zone?.zone_id,
      name: student.default_zone?.name || '默认跑区'
    })
  }
  if (student.free_zone_id || student.free_zone) {
    zones.push({
      id: student.free_zone_id || student.free_zone?.zone_id,
      name: student.free_zone?.name || '自由跑跑区'
    })
  }
  return zones.filter((item) => item.id)
})
const flashRunActiveRule = computed(() => {
  const student = flashRunStudent.value
  if (flashRunProject.value === 'xiaobudian') {
    const rules = student.rule || {}
    return Array.isArray(rules[flashRunForm.run_type]) ? rules[flashRunForm.run_type][0] : null
  }
  return student.rule_args?.[flashRunForm.run_type]?.runRuleModel || null
})
const flashRunRawDistanceRange = computed(() => getRuleDistanceRange(flashRunActiveRule.value))
const flashRunDistanceRange = computed(() => normalizeDistanceRange(flashRunRawDistanceRange.value))
const flashRunDistanceMin = computed(() => flashRunDistanceRange.value.min)
const flashRunDistanceMax = computed(() => flashRunDistanceRange.value.max)
const flashRunDistanceHint = computed(() => {
  const { min, max } = flashRunRawDistanceRange.value
  if (min && max) return `学校要求：${formatDistanceKm(min)}-${formatDistanceKm(max)} 公里`
  if (min) return `学校最低：${formatDistanceKm(min)} 公里`
  if (max) return `学校最高：${formatDistanceKm(max)} 公里`
  return '未读取到学校公里限制，可手动填写。'
})
const flashRunTaskList = computed(() => generateTaskList(
  [flashRunPlan.start_time, flashRunPlan.end_time],
  flashRunPlan.start_date,
  Number(flashRunPlan.num || 0),
  flashRunPlan.week || []
))
const orderTaskTotal = computed(() => isShandianCampusProject.value ? taskTotal.value : flashRunTaskList.value.length)
const orderTotalPrice = computed(() => {
  const distance = isShandianCampusProject.value ? 1 : Number(parseFiniteNumber(flashRunForm.dis) || 0)
  return formatSportsPrice(orderTaskTotal.value * selectedProjectPrice.value * distance)
})
const submitDisabled = computed(() => {
  if (isShandianCampusProject.value) return !userInfo.value || taskTotal.value === 0
  return !flashRunUserInfo.value || flashRunTaskList.value.length === 0
})

function todayText() {
  const date = new Date()
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

function resetShandianState() {
  planTimeConfig.value = []
  planTimeList.value = []
  addForm.run_type = 'SUN'
  addForm.run_rule_id = undefined
  addForm.zone_id = undefined
  addForm.dis = 1.0
  userInfo.value = null
}

function resetFlashRunState() {
  Object.assign(flashRunForm, {
    account: '',
    password: '',
    run_type: '1',
    zone_value: '',
    dis: 1,
    uid: '',
    student_id: ''
  })
  Object.assign(flashRunPlan, {
    start_date: todayText(),
    start_time: '08:00',
    end_time: '22:00',
    num: 1,
    week: [1, 2, 3, 4, 5, 6, 0]
  })
  flashRunUserInfo.value = null
}

const isFlashRunProjectItem = (item: { id: string, name: string }) =>
  item.id === 'shandian_ydsj' || item.id === 'shandian_xbd' || item.name === '运动世界' || item.name === '小步点'

const sendCode = async () => {
  if (!userInfoForm.phone) {
    return Message.warning('请输入手机号')
  }
  try {
    const res = await http.post('/lightning_order/send_code', { form: { phone: userInfoForm.phone, school_name: userInfoForm.school_name } })
    if ((res as any).success) Message.success('验证码已发送')
  } catch { /* 拦截器处理 */ }
}

const initAddForm = () => {
  addForm.phone = userInfoForm.phone
  addForm.password = userInfoForm.password || userInfo.value?.student?.password || ''
  addForm.student_id = userInfo.value?.student?.student_id || ''
  addForm.run_rule_id = userInfo.value?.student?.run_rule?.run_rule_id
  addForm.zone_id = userInfo.value?.student?.default_zone?.zone_id
  addForm.dis = userInfo.value?.student?.run_rule?.min_dis || 1.0
  addForm.school_name = userInfoForm.school_name
}

const handleGetUserInfo = async (url: string, params: object) => {
  queryLoading.value = true
  try {
    const res = await http.post(url, params)
    if ((res as any).success) {
      userInfo.value = (res as any).data
      initAddForm()
      Message.success('获取用户信息成功')
    }
  } catch { /* 拦截器处理 */ } finally {
    queryLoading.value = false
  }
}

const getUserInfoByPassword = () => {
  if (!userInfoForm.phone) {
    return Message.warning('请输入手机号和密码')
  }
  handleGetUserInfo('/lightning_order/get_user_by_password', { form: { phone: userInfoForm.phone, password: userInfoForm.password, school_name: userInfoForm.school_name } })
}

const getUserInfoByCode = () => {
  if (!userInfoForm.phone || !userInfoForm.code) {
    return Message.warning('请输入手机号和验证码')
  }
  handleGetUserInfo('/lightning_order/get_user_by_code', { form: { phone: userInfoForm.phone, code: userInfoForm.code, school_name: userInfoForm.school_name } })
}

const handleUpdatePlan = async () => {
  if (!userInfo.value?.student?.student_id) {
    return Message.warning('请先查询用户信息获得学号信息')
  }
  updatePlanLoading.value = true
  try {
    const res = await http.post('/lightning_order/update_plan', { student_id: userInfo.value.student.student_id })
    if ((res as any).success) {
      Message.success(res.message || '更新计划成功')
      addForm.login_type === 'password' ? getUserInfoByPassword() : getUserInfoByCode()
    }
  } catch { /* 拦截器处理 */ } finally {
    updatePlanLoading.value = false
  }
}

function parseFiniteNumber(value: unknown) {
  if (value === null || value === undefined || value === '') return null
  if (typeof value === 'string') {
    const normalized = value
      .replace(/[０１２３４５６７８９]/g, (char) => String('０１２３４５６７８９'.indexOf(char)))
      .replace(/，/g, '.')
      .replace(/．/g, '.')
      .replace(/,/g, '.')
    const match = normalized.match(/-?\d+(\.\d+)?/)
    if (!match) return null
    value = match[0]
  }
  const num = Number(value)
  return Number.isFinite(num) ? num : null
}

function normalizeDistanceKm(value: unknown, unit = '') {
  const num = parseFiniteNumber(value)
  if (num === null || num <= 0) return null
  const text = String(value).toLowerCase()
  const isKm = text.includes('公里') || text.includes('千米') || text.includes('km')
  const isMeter = unit === 'm' || (!isKm && (text.includes('米') || text.includes('meter') || text.includes('metre') || /\bm\b/.test(text)))
  const km = isMeter || num >= 100 ? num / 1000 : num
  return Math.round(km * 10) / 10
}

function pickDistanceKm(source: Record<string, any>, kmKeys: string[], meterKeys: string[]) {
  for (const key of kmKeys) {
    if (Object.prototype.hasOwnProperty.call(source, key)) {
      const distance = normalizeDistanceKm(source[key])
      if (distance !== null) return distance
    }
  }
  for (const key of meterKeys) {
    if (Object.prototype.hasOwnProperty.call(source, key)) {
      const distance = normalizeDistanceKm(source[key], 'm')
      if (distance !== null) return distance
    }
  }
  return null
}

function collectDistanceSources(source: any) {
  if (!source || typeof source !== 'object') return []
  const sources = [source]
  ;['rule', 'runRuleModel', 'rule_args', 'config', 'distance', 'distanceLimit', 'distance_limit', 'limit', 'school', 'school_info', 'schoolInfo', 'extra', 'raw'].forEach((key) => {
    const value = source[key]
    if (value && typeof value === 'object' && !Array.isArray(value)) sources.push(value)
  })
  return sources
}

function getRuleDistanceRange(rule: any) {
  if (!rule || typeof rule !== 'object') return { min: null as number | null, max: null as number | null }
  const minKmKeys = ['min', 'minimum', 'min_dis', 'minDis', 'minKm', 'min_km', 'minMileage', 'min_mileage', 'distanceMin', 'distance_min', 'minDistance', 'min_distance', 'singleMinDistance', 'single_min_distance', 'runMinDistance', 'run_min_distance', 'leastDistance', 'least_distance', 'minimumDistance']
  const minMeterKeys = ['minMeter', 'min_meter', 'minMeters', 'min_meters', 'minM', 'min_m', 'minDistanceMeter', 'min_distance_meter', 'singleMinDistanceMeter', 'single_min_distance_meter']
  const maxKmKeys = ['max', 'maximum', 'max_dis', 'maxDis', 'maxKm', 'max_km', 'maxMileage', 'max_mileage', 'distanceMax', 'distance_max', 'maxDistance', 'max_distance', 'singleMaxDistance', 'single_max_distance', 'runMaxDistance', 'run_max_distance', 'maximumDistance']
  const maxMeterKeys = ['maxMeter', 'max_meter', 'maxMeters', 'max_meters', 'maxM', 'max_m', 'maxDistanceMeter', 'max_distance_meter', 'singleMaxDistanceMeter', 'single_max_distance_meter']
  let min: number | null = null
  let max: number | null = null
  for (const source of collectDistanceSources(rule)) {
    if (min === null) min = pickDistanceKm(source, minKmKeys, minMeterKeys)
    if (max === null) max = pickDistanceKm(source, maxKmKeys, maxMeterKeys)
    if (min !== null && max !== null) break
  }
  return { min, max }
}

function normalizeDistanceRange(range: { min?: number | null, max?: number | null }) {
  let min = normalizeDistanceKm(range.min) ?? 0.1
  let max = normalizeDistanceKm(range.max) ?? 15
  if (max < min) [min, max] = [max, min]
  return { min: Math.round(min * 10) / 10, max: Math.round(max * 10) / 10 }
}

function clampDistance(value: unknown, min = 0.1, max = 15) {
  let distance = normalizeDistanceKm(value) ?? 1
  if (distance < min) distance = min
  if (distance > max) distance = max
  return Math.round(distance * 10) / 10
}

function formatDistanceKm(value: unknown) {
  const num = parseFiniteNumber(value)
  if (num === null) return ''
  return String(Math.round(num * 10) / 10)
}

function getRuleMinDistance(rule: any, fallback = 1) {
  const range = getRuleDistanceRange(rule)
  return range.min !== null ? range.min : fallback
}

const flashRunNormalizeDistance = () => {
  flashRunForm.dis = clampDistance(flashRunForm.dis, flashRunDistanceMin.value, flashRunDistanceMax.value)
}

const flashRunSyncRule = () => {
  const rule = flashRunActiveRule.value
  if (!rule) {
    flashRunNormalizeDistance()
    return
  }
  if (flashRunProject.value === 'xiaobudian') {
    if (rule.beg) flashRunPlan.start_time = rule.beg
    if (rule.end) flashRunPlan.end_time = rule.end
    flashRunForm.dis = clampDistance(getRuleMinDistance(rule, flashRunForm.dis || 1), flashRunDistanceMin.value, flashRunDistanceMax.value)
    return
  }

  const validTime = Array.isArray(rule.validTime) ? rule.validTime[0] : null
  if (validTime?.start) flashRunPlan.start_time = validTime.start.slice(0, 5)
  if (validTime?.end) flashRunPlan.end_time = validTime.end.slice(0, 5)
  flashRunForm.dis = clampDistance(getRuleMinDistance(rule, flashRunForm.dis || 1), flashRunDistanceMin.value, flashRunDistanceMax.value)
}

const flashRunGetUserInfo = async () => {
  if (!flashRunForm.account) {
    return Message.warning(`请输入${flashRunCurrentProject.value.accountLabel}`)
  }
  if (!flashRunForm.password) {
    return Message.warning('请输入密码')
  }
  queryLoading.value = true
  try {
    const res = await http.post('/lightning_order/get_user_by_password', {
      project: selectedProjectId.value,
      form: {
        phone: flashRunForm.account,
        uk: flashRunForm.account,
        password: flashRunForm.password
      }
    })
    if ((res as any).success) {
      flashRunUserInfo.value = (res as any).data || {}
      flashRunForm.uid = String(flashRunStudent.value.uid || '')
      flashRunForm.student_id = String(flashRunStudent.value.student_id || '')
      flashRunForm.run_type = '1'
      flashRunForm.zone_value = flashRunProject.value === 'sportworld'
        ? flashRunStudent.value.default_zone_id || flashRunZoneList.value[0]?.id || ''
        : flashRunZoneList.value[0]?.id || ''
      flashRunSyncRule()
      Message.success('查询成功')
    }
  } catch { /* 拦截器处理 */ } finally {
    queryLoading.value = false
  }
}

const handleTimeAdvance = (timeStr: string) => {
  if (!timeStr) return timeStr
  const [h, m] = timeStr.split(':').map(Number)
  const d = new Date()
  d.setHours(h, m - 30)
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

const addPlanTime = () => {
  const runRule = runRuleList.value.find((item: any) => String(item.run_rule_id) === String(addForm.run_rule_id))
  const timeSlot = runRule?.time_slot?.[planTimeConfig.value.length] || {}
  planTimeConfig.value.push({
    time_range: [timeSlot.beg || '08:00', handleTimeAdvance(timeSlot.end || '23:59')],
    start_date: new Date().toISOString().split('T')[0],
    num: 1,
    week: timeSlot.week || [1, 2, 3, 4, 5, 6, 0]
  })
}

const removePlanTime = (index: number) => {
  planTimeConfig.value.splice(index, 1)
  planTimeList.value.splice(index, 1)
}

const planTimeShow = (idx: number) => {
  const cfg = planTimeConfig.value[idx]
  if (!cfg?.time_range?.length) return ''
  const weekStr = cfg.week.map((w: number) => weekOptions.find((o) => o.value === w)?.label).join('')
  return `(${cfg.time_range[0]}至${cfg.time_range[1]} | ${addForm.dis}KM | ${weekStr})`
}

function generateTaskList(time_range: string[], start_date: string, num: number, week: number[]) {
  const task_list: any[] = []
  if (!start_date || !time_range?.[0] || !time_range?.[1]) return task_list
  const toMin = (t: string) => {
    const [h, m] = t.split(':').map(Number)
    return h * 60 + (m || 0)
  }
  const startM = toMin(time_range[0])
  const endM = toMin(time_range[1])
  const fmtDate = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  const cur = new Date(start_date)
  let count = 0
  let loop = 0
  while (count < num && loop < 365) {
    loop++
    if (week.includes(cur.getDay())) {
      const rm = Math.floor(Math.random() * (endM - startM + 1)) + startM
      const h = String(Math.floor(rm / 60)).padStart(2, '0')
      const m = String(rm % 60).padStart(2, '0')
      const s = String(Math.floor(Math.random() * 60)).padStart(2, '0')
      task_list.push({ start_time: `${fmtDate(cur)} ${h}:${m}:${s}` })
      count++
    }
    cur.setDate(cur.getDate() + 1)
  }
  return task_list
}

watch(() => planTimeConfig.value, (val) => {
  nextTick(() => {
    planTimeList.value = val.map((p) => ({ task_list: generateTaskList(p.time_range, p.start_date, p.num, p.week) }))
  })
}, { deep: true })

function handleAdd() {
  if (isFlashRunProject.value) {
    return handleFlashRunAdd()
  }
  return handleShandianAdd()
}

async function handleShandianAdd() {
  if (!userInfo.value) {
    return Message.warning('请先查询用户信息')
  }
  if (!addForm.project_id) {
    return Message.warning('请选择项目')
  }
  if (!addForm.run_rule_id || !addForm.zone_id) {
    return Message.warning('请选择打卡计划和区域')
  }
  if (!planTimeConfig.value.length) {
    return Message.warning('请添加时间段')
  }
  addLoading.value = true
  try {
    const res = await http.post('/lightning_order/add', {
      form: {
        project_id: String(addForm.project_id),
        phone: String(addForm.phone),
        password: String(addForm.password),
        student_id: String(addForm.student_id),
        run_type: String(addForm.run_type),
        run_rule_id: String(addForm.run_rule_id),
        zone_id: String(addForm.zone_id),
        dis: String(addForm.dis),
        task_list: planTimeList.value.flatMap((item) => item.task_list || []),
        school_name: String(addForm.school_name)
      }
    })
    if ((res as any).success) {
      Message.success(res.message || '操作成功')
      visible.value = false
      emit('success')
      Object.assign(userInfoForm, { phone: '', code: '', password: '', school_name: '' })
      userInfo.value = null
    }
  } catch { /* 拦截器处理 */ } finally {
    addLoading.value = false
  }
}

async function handleFlashRunAdd() {
  const distance = parseFiniteNumber(flashRunForm.dis)
  if (!flashRunUserInfo.value) {
    return Message.warning('请先查询账号信息')
  }
  if (distance === null || distance <= 0) {
    return Message.warning('请输入公里数')
  }
  if (distance < flashRunDistanceMin.value || distance > flashRunDistanceMax.value) {
    return Message.warning(`公里数需在 ${formatDistanceKm(flashRunDistanceMin.value)}-${formatDistanceKm(flashRunDistanceMax.value)} 公里之间`)
  }
  if (!flashRunTaskList.value.length) {
    return Message.warning('请设置任务时间')
  }
  if (!flashRunForm.zone_value) {
    return Message.warning(`请选择${flashRunCurrentProject.value.zoneLabel}`)
  }

  addLoading.value = true
  try {
    const form: Record<string, any> = {
      uid: String(flashRunForm.uid || ''),
      student_id: String(flashRunForm.student_id || ''),
      phone: String(flashRunForm.account || ''),
      uk: String(flashRunForm.account || ''),
      account: String(flashRunForm.account || ''),
      password: String(flashRunForm.password || ''),
      dis: formatDistanceKm(distance),
      run_type: String(flashRunForm.run_type || ''),
      repair: false,
      task_list: flashRunTaskList.value
    }
    form[flashRunCurrentProject.value.zoneField] = flashRunForm.zone_value

    const res = await http.post('/lightning_order/add', {
      form: {
        project_id: selectedProjectId.value,
        ...form
      }
    })
    if ((res as any).success) {
      Message.success(res.message || '操作成功')
      visible.value = false
      emit('success')
      resetFlashRunState()
    }
  } catch { /* 拦截器处理 */ } finally {
    addLoading.value = false
  }
}

watch(() => addForm.project_id, () => {
  resetShandianState()
  resetFlashRunState()
})

watch(() => flashRunForm.run_type, () => {
  if (flashRunUserInfo.value) flashRunSyncRule()
})

defineExpose({ add })
</script>

<style scoped>
.modal-footer-custom {
  display: flex; gap: 12px; align-items: center; justify-content: space-between; width: 100%;
}

.run-rule-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  width: 100%;
}

.run-rule-actions__select {
  flex: 1 1 160px;
  min-width: 0;
}
</style>
