import { Message } from '@arco-design/web-vue'
import { onUnmounted, ref } from 'vue'
import http from '@/utils/http'
import { getWhaleOrderId, normalizeKeepPaceSec as normalizeKeepPaceSeconds, parseLooseBool } from '../utils'

export function useWhaleUserQuery(addForm: Record<string, any>) {
  const queryLoading = ref(false)
  const userInfo = ref<any>(null)
  const zoneOptions = ref<any[]>([])
  const zoneLoading = ref(false)
  const schoolOptions = ref<any[]>([])
  const schoolLoading = ref(false)
  const bdlpFreeZoneCache = ref<any[]>([])
  const bdlpTimeSlotList = ref<any[]>([])
  const bdlpStartDate = ref<string | null>(null)
  const bdlpLaterNow = ref(true)
  const bdlpFreeRule = ref<any>(null)
  const ymtyTimeSlotList = ref<any[]>([])
  const ymtyStartDate = ref<string | null>(null)
  const ymtyLaterNow = ref(true)
  const yydTimeSlotList = ref<any[]>([])
  const yydStartDate = ref<string | null>(null)
  const yydLaterNow = ref(true)
  const sdxyTimeSlotList = ref<any[]>([])
  const sdxyStartDate = ref<string | null>(null)
  const sdxyLaterNow = ref(true)
  const ydsjxyTimeSlotList = ref<any[]>([])
  const ydsjxyStartDate = ref<string | null>(null)
  const ydsjxyLaterNow = ref(true)
  const ydsjxyGtParams = ref<Record<string, any> | null>(null)
  const ydsjxyGtLoading = ref(false)
  const gdTimeSlotList = ref<any[]>([])
  const gdStartDate = ref<string | null>(null)
  const gdLaterNow = ref(false)
  const ymtyCaptchaVisible = ref(false)
  const ymtyCaptchaImage = ref('')
  const ymtyCaptchaDid = ref('')
  const ymtyCaptchaLoading = ref(false)
  const minSec = ref(180)
  const maxSec = ref(600)
  const keepUseCaptcha = ref(false)
  const keepCaptchaSec = ref(0)
  const keepCaptchaLoading = ref(false)
  let keepCaptchaTimer: ReturnType<typeof setInterval> | null = null
  let ydsjxyPollGeneration = 0

  // 必须保持工厂形态：每次返回新数组与新内部对象，直接塞进各平台 ref 后会被就地修改，
  // 换成共享常量会让多平台互相污染。
  const defaultTimeSlots = () => [{
    isFree: true,
    name: '时间距离无限制',
    beg: '06:00',
    end: '23:00',
    min_sec: 180,
    max_sec: 720,
    min_dis: 1
  }]

  const defaultBdlpTimeSlots = defaultTimeSlots
  const defaultYmtyTimeSlots = defaultTimeSlots

  const dateOnly = (value: Date) => {
    const y = value.getFullYear()
    const m = String(value.getMonth() + 1).padStart(2, '0')
    const d = String(value.getDate()).padStart(2, '0')
    return `${y}-${m}-${d}`
  }

  const parseDateOnly = (value?: string) => {
    if (!value) return null
    const [date] = String(value).split(' ')
    const parsed = new Date(date.replace(/-/g, '/'))
    return Number.isNaN(parsed.getTime()) ? null : parsed
  }

  const normalizeDistance = (value: any, fallback = 1) => {
    const num = Number(value)
    if (!Number.isFinite(num) || num <= 0) return fallback
    return num > 100 ? Number((num / 1000).toFixed(1)) : num
  }

  const daysAgo = (days: number) => {
    const date = new Date()
    date.setDate(date.getDate() - days)
    return dateOnly(date)
  }

  const normalizeYmtyTimeSlots = (slots: any[], minDis: any) => {
    const source = Array.isArray(slots) && slots.length ? slots : defaultYmtyTimeSlots()
    return source.map((item: any, index: number) => ({
      ...item,
      name: item?.name || `时段${index + 1}`,
      min_dis: item?.min_dis ?? minDis ?? 1
    }))
  }

  const parseTimeToMinutes = (value: any) => {
    const text = String(value || '').trim()
    if (/^\d+$/.test(text)) {
      const num = Number(text)
      if (num > 24) return Math.min(1439, Math.max(0, num))
      return Math.min(1439, Math.max(0, num * 60))
    }
    const match = text.match(/(\d{1,2}):?(\d{2})?/)
    if (!match) return 0
    const hour = Math.min(23, Math.max(0, Number(match[1] || 0)))
    const minute = Math.min(59, Math.max(0, Number(match[2] || 0)))
    return hour * 60 + minute
  }

  const minutesToTime = (value: number) => {
    const minutes = Math.min(1439, Math.max(0, Math.round(value || 0)))
    return `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`
  }

  const normalizeYydTimeSlots = (slots: any[], minDis: any) => {
    const source = Array.isArray(slots) && slots.length ? slots : defaultYmtyTimeSlots()
    return source.map((item: any, index: number) => {
      const beg = parseTimeToMinutes(item?.beg || '06:00')
      const end = parseTimeToMinutes(item?.end || '23:00')
      const name = item?.name || `时段${index + 1}`
      const next = {
        ...item,
        name,
        beg: minutesToTime(beg),
        end: minutesToTime(end),
        min_dis: item?.min_dis ?? minDis ?? 1
      }
      if (name === '晨跑' && end > beg) {
        next.re_end = Math.floor((beg + end) / 2)
      } else if (end - 480 >= 60) {
        next.re_beg = 480
        next.re_end = end - 15
      }
      return next
    })
  }

  const normalizeSdxyTimeSlots = (slots: any[], minDis: any) => {
    const source = Array.isArray(slots) && slots.length ? slots : defaultYmtyTimeSlots()
    return source.map((item: any, index: number) => {
      const beg = parseTimeToMinutes(item?.beg || '06:00')
      const end = parseTimeToMinutes(item?.end || '23:00')
      const next: Record<string, any> = {
        ...item,
        name: item?.name || `时段${index + 1}`,
        beg: minutesToTime(beg),
        end: minutesToTime(end),
        min_dis: normalizeDistance(item?.min_dis ?? minDis, normalizeDistance(minDis, 1))
      }
      if (end - beg < 20) {
        next.re_end = Math.min(end, beg + 2)
      } else if (end <= 480) {
        next.re_end = Math.floor((beg + end) / 2)
      } else {
        next.re_beg = Math.max(beg, 480)
        next.re_end = Math.max(next.re_beg + 1, end - 15)
      }
      return next
    })
  }

  const normalizeYdsjxyTimeSlots = (validTime: any[], minDis: number) => {
    if (!Array.isArray(validTime) || validTime.length === 0) return defaultYmtyTimeSlots()
    return validTime.map((item: any, index: number) => ({
      name: `时段${index + 1}`,
      beg: String(item.start).slice(0, -3),
      end: String(item.end).slice(0, -3),
      min_dis: minDis
    }))
  }

  const normalizeYydRunRuleItems = (items: any[] = []) =>
    (Array.isArray(items) ? items : [])
      .map((item: any) => {
        const zone = item?.zone || {}
        const ruleItemId = item?.run_rule_item_id || ''
        const zoneId = zone.zone_id || item?.zone_id || ruleItemId
        return {
          ...item,
          zone_id: zoneId,
          name: zone.name || item?.name || '当前跑区',
          min_dis: item?.min_dis,
          run_rule_item_id: ruleItemId,
          time_slot: item?.time_slot || []
        }
      })
      .filter((item: any) => item.run_rule_item_id)

  const firstNonEmpty = (...values: any[]) => {
    for (const value of values) {
      if (value === null || value === undefined) continue
      if (typeof value === 'string' && value.trim() === '') continue
      return value
    }
    return ''
  }

  const ydsjxyZoneObject = (value: any) =>
    value && typeof value === 'object' ? value : {}

  const ydsjxyZoneAliases = (value: any) => {
    const zone = ydsjxyZoneObject(value)
    const nested = ydsjxyZoneObject(zone.zone)
    return [...new Set([
      zone.zone_id,
      zone.zoneId,
      zone.id,
      zone.value,
      zone.code,
      zone.zone_code,
      zone.zoneCode,
      nested.zone_id,
      nested.zoneId,
      nested.id,
      nested.value,
      nested.code,
      nested.zone_code,
      nested.zoneCode
    ].map((item) => String(item ?? '').trim()).filter(Boolean))]
  }

  const ydsjxyZoneID = (value: any) => {
    if (value !== null && value !== undefined && typeof value !== 'object') {
      return String(value).trim()
    }
    return ydsjxyZoneAliases(value)[0] || ''
  }

  const ydsjxyZoneName = (value: any, zoneID = '') => {
    const zone = ydsjxyZoneObject(value)
    const nested = ydsjxyZoneObject(zone.zone)
    const aliases = new Set(ydsjxyZoneAliases(value).concat(zoneID))
    const candidates = [
      nested.name,
      nested.zone_name,
      nested.zoneName,
      nested.title,
      nested.zone_title,
      zone.name,
      zone.zone_name,
      zone.zoneName,
      zone.title,
      zone.zone_title,
      zone.school?.name,
      nested.school?.name,
      zone.sub_school?.name,
      zone.sub_school?.school?.name,
      nested.sub_school?.name,
      nested.sub_school?.school?.name,
      zone.label
    ]
      .map((item) => String(item ?? '').trim())
      .filter(Boolean)
    return candidates.find((item) => !aliases.has(item)) || candidates[0] || ''
  }

  const normalizeYdsjxyEditZones = (zones: any, selectedZoneID: any, selectedZoneName: any) => {
    const selectedObject = ydsjxyZoneObject(selectedZoneID)
    const selectedID = ydsjxyZoneID(selectedZoneID)
    const selectedName = firstNonEmpty(
      selectedZoneName,
      ydsjxyZoneName(selectedObject, selectedID)
    )
    const sourceZones = Array.isArray(zones)
      ? zones
      : zones && typeof zones === 'object'
        ? (ydsjxyZoneID(zones)
            ? [zones]
            : Object.entries(zones).map(([key, value]) => value && typeof value === 'object'
                ? { ...value, zone_id: firstNonEmpty((value as any).zone_id, key) }
                : { zone_id: key, name: value }))
        : []
    const normalized: any[] = []
    const indexByAlias = new Map<string, number>()

    for (const zone of sourceZones) {
      const zoneID = ydsjxyZoneID(zone)
      if (!zoneID) continue
      const zoneName = ydsjxyZoneName(zone, zoneID)
      const current = { ...zone, zone_id: zoneID, name: zoneName }
      const aliases = ydsjxyZoneAliases(zone).concat(zoneID)
      const existingIndex = aliases
        .map((alias) => indexByAlias.get(alias))
        .find((index) => index !== undefined)
      if (existingIndex === undefined) {
        const index = normalized.length
        normalized.push(current)
        aliases.forEach((alias) => indexByAlias.set(alias, index))
      } else if ((!normalized[existingIndex].name || normalized[existingIndex].name === normalized[existingIndex].zone_id)
        && zoneName && zoneName !== zoneID) {
        normalized[existingIndex] = { ...normalized[existingIndex], ...current, name: zoneName }
        aliases.forEach((alias) => indexByAlias.set(alias, existingIndex))
      }
    }

    if (!selectedID) return normalized
    const selectedAliases = ydsjxyZoneAliases(selectedObject).concat(selectedID)
    let selectedIndex = selectedAliases
      .map((alias) => indexByAlias.get(alias))
      .find((index) => index !== undefined)
    // A few upstream responses expose different IDs for the same area. When
    // the official name identifies a single option, reuse that option instead
    // of adding a second code-only entry.
    if (selectedIndex === undefined && selectedName) {
      const namedIndex = normalized.findIndex((zone) => zone.name === String(selectedName).trim())
      if (namedIndex >= 0) selectedIndex = namedIndex
    }
    if (selectedIndex === undefined && selectedName && normalized.length === 1) {
      const only = normalized[0]
      if (only.name
        && only.name === String(selectedName).trim()
        && only.name !== only.zone_id
        && only.name !== selectedID) {
        selectedIndex = 0
      }
    }
    if (selectedIndex === undefined) {
      return [{
        ...(selectedObject && typeof selectedObject === 'object' ? selectedObject : {}),
        zone_id: selectedID,
        name: String(selectedName || selectedID)
      }, ...normalized]
    }

    const current = normalized[selectedIndex]
    // Always make the option value equal to the selected model value. This
    // prevents Arco Select from falling back to rendering the raw zone ID.
    normalized[selectedIndex] = {
      ...current,
      zone_id: selectedID,
      name: selectedName && (!current.name || current.name === current.zone_id || current.name === selectedID)
        ? String(selectedName).trim()
        : current.name
    }
    return normalized
  }

  const applyYydRunRuleItem = (value?: any) => {
    if (addForm.platform !== 'yyd') return
    const targetValue = value ?? addForm.run_rule_item_id ?? addForm.zone_id
    const selected = zoneOptions.value.find((item: any) =>
      String(item.run_rule_item_id) === String(targetValue) || String(item.zone_id) === String(targetValue)
    ) || zoneOptions.value[0]
    if (!selected) {
      addForm.run_type = 'valid'
      yydTimeSlotList.value = defaultYmtyTimeSlots()
      yydStartDate.value = dateOnly(new Date())
      yydLaterNow.value = true
      return
    }
    addForm.run_rule_item_id = selected.run_rule_item_id || ''
    addForm.zone_id = selected.zone_id || ''
    addForm.zone_name = selected.name || ''
    addForm.run_type = 'valid'
    addForm.dis = normalizeDistance(selected.min_dis, addForm.dis || 1)
    yydTimeSlotList.value = normalizeYydTimeSlots(selected.time_slot || [], addForm.dis)
    yydStartDate.value = dateOnly(new Date())
    yydLaterNow.value = true
  }

  const getSdxyRunRules = (student: any = userInfo.value || {}) =>
    Array.isArray(student?.run_rule_lst) ? student.run_rule_lst : []

  const syncSdxyTermState = (student: any, selected: any) => {
    const today = new Date(new Date().setHours(0, 0, 0, 0))
    const termStartText = String(selected?.term_start || '')
    const termEndText = String(selected?.term_end || '')
    const termStart = parseDateOnly(termStartText)
    const termEnd = parseDateOnly(termEndText)

    addForm.term_start = termStartText
    addForm.term_end = termEndText
    addForm.max_day_valid = Number(selected?.max_day_valid || 0)
    addForm.is_term_before = termStart
      ? (today < termStart ? 1 : 0)
      : (parseLooseBool(student?.isTermBefore ?? student?.is_term_before) ? 1 : 0)
    addForm.is_term_out = termEnd
      ? (today > termEnd ? 1 : 0)
      : (parseLooseBool(student?.isTermOut ?? student?.is_term_out) ? 1 : 0)
  }

  const applySdxyRunRule = (runRuleId?: any) => {
    if (addForm.platform !== 'sdxy') return
    const student = userInfo.value || {}
    const rules = getSdxyRunRules(student)
    const selected = rules.find((item: any) => String(item.run_rule_id) === String(runRuleId ?? addForm.run_rule_id))
      || student.run_rule
      || rules[0]

    if (selected) {
      student.run_rule = selected
      addForm.run_rule_id = selected.run_rule_id || ''
    }

    syncSdxyTermState(student, selected)
    if (addForm.is_term_out === 1 && addForm.run_type === 'SUN') {
      addForm.run_type = 'FREE'
    }

    sdxyStartDate.value = addForm.run_type === 'SUN' && addForm.is_term_before === 1 && addForm.term_start
      ? addForm.term_start
      : dateOnly(new Date())
    sdxyLaterNow.value = true
    if (addForm.run_type === 'FREE') {
      addForm.dis = 1
      sdxyTimeSlotList.value = defaultYmtyTimeSlots()
      return
    }

    addForm.run_type = 'SUN'
    const ruleModel = selected?.runRuleModel || selected?.run_rule_model || selected
    const selectedDistance = ruleModel?.minDistance ?? ruleModel?.min_dis ?? selected?.min_dis
    addForm.dis = Number(selectedDistance) > 100
      ? Number((Number(selectedDistance) / 1000).toFixed(2))
      : normalizeDistance(selectedDistance, addForm.dis || 1)
    sdxyTimeSlotList.value = normalizeSdxyTimeSlots(ruleModel?.time_slot || selected?.time_slot || [], addForm.dis)
  }

  const applySdxyStudentData = (data: any = {}) => {
    const student = data?.student || {}
    userInfo.value = student
    addForm.student_id = student.student_id || ''
    addForm.real_student_id = student.student_id || ''
    addForm.user_account = student.phone || addForm.phone
    addForm.phone = student.phone || addForm.phone
    addForm.password = student.password || addForm.password
    addForm.school_name = student.school?.name || student.default_zone?.name || ''

    const zones = Array.isArray(data?.zone_list) ? data.zone_list : []
    const defaultZone = student.default_zone
    zoneOptions.value = defaultZone && !zones.some((item: any) => String(item.zone_id) === String(defaultZone.zone_id))
      ? [defaultZone, ...zones]
      : zones
    addForm.zone_id = student.default_zone_id || defaultZone?.zone_id || zoneOptions.value[0]?.zone_id || ''
    addForm.zone_name = defaultZone?.name || zoneOptions.value.find((item: any) => String(item.zone_id) === String(addForm.zone_id))?.name || ''

    const firstRule = getSdxyRunRules(student)[0] || student.run_rule
    if (firstRule) student.run_rule = firstRule
    addForm.run_rule_id = firstRule?.run_rule_id || ''
    // 官方 sdxy 查询后始终以阳光跑作为初始跑型；没有有效规则时
    // 仍保留 SUN，让页面显示官方的未知时段提示，而不是静默切到自由跑。
    addForm.run_type = 'SUN'
    applySdxyRunRule(addForm.run_rule_id)
  }

  const applyYdsjxyRunRule = () => {
    if (addForm.platform !== 'ydsjxy') return
    const student = userInfo.value || {}
    const runType = String(addForm.run_type || '1')
    ydsjxyLaterNow.value = true
    ydsjxyStartDate.value = addForm.repair === 1 ? daysAgo(3) : null

    if (runType === '4') {
      addForm.dis = 1
      ydsjxyTimeSlotList.value = defaultYmtyTimeSlots()
      return
    }

    const ruleModel = student.rule_args?.[runType]?.runRuleModel
    const minDistanceMeters = Number(ruleModel?.minDistance)
    addForm.dis = Number.isFinite(minDistanceMeters) && minDistanceMeters > 0
      ? Number((minDistanceMeters / 1000).toFixed(2))
      : (addForm.dis || 1)
    ydsjxyTimeSlotList.value = normalizeYdsjxyTimeSlots(ruleModel?.validTime || [], addForm.dis)
  }

  const applyYdsjxyStudentData = (data: any = {}) => {
    const student = data?.student
    if (!student) return false
    userInfo.value = student
    addForm.student_id = student.student_id || ''
    addForm.real_student_id = addForm.student_id
    addForm.upstream_uid = student.uid || ''
    addForm.user_account = student.uk || addForm.phone
    addForm.phone = student.uk || addForm.phone
    addForm.password = student.password || addForm.password
    const selectedZoneID = ydsjxyZoneID(firstNonEmpty(
      student.default_zone_id,
      student.defaultZoneId,
      student.default_zone,
      ''
    ))
    const selectedZoneName = ydsjxyZoneName(student.default_zone, selectedZoneID)
    addForm.zone_id = selectedZoneID
    addForm.zone_name = selectedZoneName
    addForm.school_name = student.school?.name || ''
    zoneOptions.value = normalizeYdsjxyEditZones(
      data.zone_list ?? data.zoneList ?? [],
      selectedZoneID,
      selectedZoneName
    )
    addForm.run_type = '1'
    ydsjxyGtParams.value = null
    applyYdsjxyRunRule()
    return true
  }

  const normalizeBase64Image = (value: any) => {
    const text = String(value || '').trim()
    if (!text) return ''
    return text.startsWith('data:image') ? text : `data:image/png;base64,${text}`
  }

  const applyKeepCustoms = (customs: any = {}) => {
    addForm.min_step_frequency = Number(customs.min_frequency ?? addForm.min_step_frequency)
    addForm.max_step_frequency = Number(customs.max_frequency ?? addForm.max_step_frequency)
    addForm.calorie = Number(customs.km_calorie ?? 0) || 0
    addForm.calorie_mode = Number(customs.km_calorie ?? 0) > 0 ? 'custom' : 'default'
    const climbHeight = customs.climb_height ?? -1
    addForm.climb_height = Number(climbHeight) > 0 ? Number(climbHeight) : 0
    addForm.climb_mode = String(climbHeight) === '-1'
      ? 'hide'
      : (String(climbHeight) === '0' ? 'default' : 'custom')
    addForm.is_fix_start = parseLooseBool(customs.is_fix_start)
  }

  const clearKeepCaptchaTimer = () => {
    if (keepCaptchaTimer) {
      clearInterval(keepCaptchaTimer)
      keepCaptchaTimer = null
    }
  }

  const startKeepCaptchaCountdown = () => {
    clearKeepCaptchaTimer()
    keepCaptchaSec.value = 60
    keepCaptchaTimer = setInterval(() => {
      keepCaptchaSec.value = Math.max(keepCaptchaSec.value - 1, 0)
      if (keepCaptchaSec.value <= 0) {
        clearKeepCaptchaTimer()
      }
    }, 1000)
  }

  const resetKeepCaptchaState = () => {
    clearKeepCaptchaTimer()
    keepUseCaptcha.value = false
    keepCaptchaSec.value = 0
    keepCaptchaLoading.value = false
    addForm.code = ''
  }

  const resetYmtyCaptchaState = () => {
    ymtyCaptchaVisible.value = false
    ymtyCaptchaImage.value = ''
    ymtyCaptchaDid.value = ''
    ymtyCaptchaLoading.value = false
    addForm.pic_code = ''
  }

  const resetYdsjxyGtState = () => {
    ydsjxyPollGeneration += 1
    ydsjxyGtParams.value = null
    ydsjxyGtLoading.value = false
    addForm.gt_valid_uuid = ''
  }

  const prepareYdsjxyGeetest = async () => {
    if (addForm.platform !== 'ydsjxy' || !addForm.phone) return
    ydsjxyGtLoading.value = true
    try {
      const res: any = await http.post('/whale/ydsjxy/get_gt', { uk: addForm.phone })
      const data = res.data || {}
      addForm.gt_valid_uuid = data.valid_uuid || ''
      ydsjxyGtParams.value = data.gt_params || data.params || null
      if (!ydsjxyGtParams.value) Message.warning('未获取到极验参数，请重试')
    } catch {
      ydsjxyGtParams.value = null
    } finally {
      ydsjxyGtLoading.value = false
    }
  }

  const pollYdsjxyGtResult = async (tid: string, generation: number) => {
    for (let attempt = 0; attempt < 20; attempt += 1) {
      if (generation !== ydsjxyPollGeneration) return null
      await new Promise((resolve) => setTimeout(resolve, attempt === 0 ? 4000 : 3000))
      if (generation !== ydsjxyPollGeneration) return null
      const res: any = await http.get('/whale/ydsjxy/get_user_info_by_gt_result', { tid })
      if (res.data?.student) return res.data
    }
    return null
  }

  const completeYdsjxyGeetest = async (validation: Record<string, any> | false) => {
    if (addForm.platform !== 'ydsjxy') return
    if (!validation) return
    ydsjxyGtLoading.value = true
    const generation = ++ydsjxyPollGeneration
    try {
      const res: any = await http.post('/whale/ydsjxy/get_user_info_by_gt', {
        uk: addForm.phone,
        password: addForm.password,
        valid_uuid: addForm.gt_valid_uuid,
        gt_params: validation
      })
      let data = res.data || null
      if (!data?.student && data?.tid) {
        data = await pollYdsjxyGtResult(String(data.tid), generation)
      }
      if (!data?.student) {
        Message.warning('极验登录等待超时，请重试')
        return
      }
      if (!applyYdsjxyStudentData(data)) {
        Message.warning('查询结果没有学生信息，请重试')
        return
      }
      Message.success('登录成功，请配置订单信息')
    } finally {
      if (generation === ydsjxyPollGeneration) ydsjxyGtLoading.value = false
    }
  }

  const sendKeepCaptcha = async () => {
    if (addForm.platform !== 'keep') return
    if (!addForm.phone) {
      Message.warning('请输入手机号')
      return
    }
    keepCaptchaLoading.value = true
    try {
      const res: any = await http.post(`/whale/${addForm.platform}/send_code`, { phone: addForm.phone })
      Message.success(res?.message || '成功获取验证码')
      startKeepCaptchaCountdown()
    } catch {
      // 响应拦截器统一处理
    } finally {
      keepCaptchaLoading.value = false
    }
  }

  const fetchYmtyCaptcha = async () => {
    if (addForm.platform !== 'ymty') return
    if (!addForm.phone) {
      Message.warning('请输入手机号')
      return
    }
    ymtyCaptchaLoading.value = true
    try {
      const res: any = await http.post('/whale/ymty/get_captcha', {
        phone: addForm.phone,
        password: addForm.password
      })
      const data = res.data || {}
      ymtyCaptchaImage.value = normalizeBase64Image(data.imgBase64 || data.img_base64 || data.image)
      ymtyCaptchaDid.value = data.did || ''
      ymtyCaptchaVisible.value = true
      addForm.pic_code = ''
      if (!ymtyCaptchaImage.value || !ymtyCaptchaDid.value) {
        Message.warning('验证码信息不完整，请刷新验证码')
      }
    } catch {
      // 响应拦截器统一处理
    } finally {
      ymtyCaptchaLoading.value = false
    }
  }

  const getYmtyUserInfoByCaptcha = async () => {
    if (addForm.platform !== 'ymty') return null
    if (!addForm.phone) {
      Message.warning('请输入手机号')
      return null
    }
    if (!addForm.pic_code) {
      Message.warning('请输入图形验证码')
      return null
    }
    if (!ymtyCaptchaDid.value) {
      await fetchYmtyCaptcha()
      return null
    }
    queryLoading.value = true
    try {
      const res: any = await http.post('/whale/ymty/get_user_info_by_captcha', {
        phone: addForm.phone,
        password: addForm.password,
        pic_code: addForm.pic_code,
        did: ymtyCaptchaDid.value
      })
      applyYmtyStudentData(res.data || {})
      Message.success('登录成功')
      return res
    } catch {
      await fetchYmtyCaptcha()
      return null
    } finally {
      queryLoading.value = false
    }
  }

  const applyKeepStudentData = (data: any = {}) => {
    const student = data?.student || {}
    userInfo.value = student
    addForm.student_id = student.student_id || ''
    addForm.real_student_id = student.student_id || ''
    addForm.user_account = addForm.phone
    addForm.run_type = '1'
    addForm.dis = normalizeDistance(student.run_rule?.min_dis || student.min_dis, 1)
    addForm.school_name = student.school?.name || student.default_zone?.name || ''
    addForm.zone_name = student.default_zone?.name || addForm.school_name
    if (student.password) {
      addForm.password = student.password
    }
    if (student.default_zone) {
      zoneOptions.value = [{
        zone_id: student.default_zone.zone_id || '',
        name: student.default_zone.name || '',
        school: student.default_zone
      }]
      addForm.zone_id = student.default_zone.zone_id || ''
      addForm.zone_name = student.default_zone.name || addForm.zone_name
    }
  }

  const applyGdStudentData = (data: any = {}) => {
    const student = data?.student || {}
    userInfo.value = student
    addForm.student_id = student.student_id || ''
    addForm.real_student_id = student.student_id || ''
    addForm.user_account = addForm.phone
    addForm.run_type = '1'
    addForm.dis = normalizeDistance(student.run_rule?.min_dis || student.min_dis || addForm.dis, 1)
    addForm.school_name = student.default_zone?.name || student.school?.name || addForm.school_name || ''
    addForm.zone_name = student.default_zone?.name || addForm.school_name
    if (student.password) {
      addForm.password = student.password
    }
    if (student.default_zone) {
      zoneOptions.value = [{
        zone_id: student.default_zone.zone_id || '',
        name: student.default_zone.name || '',
        school: student.default_zone
      }]
      addForm.zone_id = student.default_zone.zone_id || ''
      addForm.zone_name = student.default_zone.name || addForm.zone_name
    }
    applyKeepCustoms(student.customs || data?.customs || {})
    gdTimeSlotList.value = defaultYmtyTimeSlots()
    gdStartDate.value = null
    gdLaterNow.value = false
  }

  // 小步点(xbd)：解析 get_user_info 返回的 student { rule, fences, student_id, phone, password }
  // rule 按 run_type 分组(学分跑"1"/休闲跑"4")，每组为时段数组，含 min_dis；fences 为围栏列表。
  const applyXbdStudentData = (data: any = {}) => {
    const student = data?.student || {}
    userInfo.value = student
    addForm.student_id = student.student_id || ''
    addForm.real_student_id = student.student_id || ''
    addForm.user_account = addForm.phone
    if (student.password) addForm.password = student.password
    // 围栏列表：fences[ { fence_id, name, zone? } ]，作为围栏下拉项
    const fences = Array.isArray(student.fences) ? student.fences : []
    zoneOptions.value = fences.map((f: any) => ({
      fence_id: f.fence_id ?? f.id ?? '',
      zone_id: f.fence_id ?? f.id ?? '',
      name: f.name || f.zone?.name || String(f.fence_id ?? ''),
      zone: f.zone || null
    }))
    addForm.fence_id = student.fence_id || zoneOptions.value[0]?.fence_id || ''
    // run_type 默认学分跑"1"，无则休闲跑"4"
    const rule = student.rule || {}
    addForm.run_type = rule['1'] ? '1' : (rule['4'] ? '4' : '1')
    applyXbdRunRule(student)
    gdStartDate.value = addForm.repair === 1 ? daysAgo(3) : null
    gdLaterNow.value = false
  }

  // 按当前 run_type 从 rule 取 dis(各时段 min_dis 的最大值) 与时段
  function applyXbdRunRule(student: any = userInfo.value || {}) {
    const rule = student?.rule || {}
    const slots = rule[String(addForm.run_type)] || rule['1'] || rule['4'] || []
    if (Array.isArray(slots) && slots.length > 0) {
      const maxMinDis = slots.reduce((m: number, s: any) => Math.max(m, Number(s.min_dis) || 0), 0)
      addForm.dis = normalizeDistance(maxMinDis, addForm.dis || 1)
      gdTimeSlotList.value = slots
    } else {
      gdTimeSlotList.value = defaultYmtyTimeSlots()
    }
  }

  const setYmtyDefaultZone = (data: any = {}, student: any = {}) => {
    zoneOptions.value = data?.zone_list || []
    if (zoneOptions.value.length === 0) {
      addForm.zone_id = ''
      addForm.zone_name = ''
      return
    }
    const defaultZoneId = student.default_zone_id || student.default_zone?.zone_id || ''
    const matched = zoneOptions.value.find((z: any) => String(z.zone_id) === String(defaultZoneId))
    const target = matched || zoneOptions.value[0]
    addForm.zone_id = target.zone_id || ''
    addForm.zone_name = target.name || target.school?.name || ''
  }

  const findYmtyRunRuleItem = () => {
    const items = userInfo.value?.run_rule?.items || {}
    const runType = String(addForm.run_type || '')
    if (runType && items[runType]) return items[runType]
    const firstKey = Object.keys(items).find((key) => {
      const item = items[key]
      return item && item.min_dis != null && item.run_type != null
    })
    return firstKey ? items[firstKey] : null
  }

  const applyYmtyRunRule = () => {
    if (addForm.platform !== 'ymty') return
    if (String(addForm.run_type) === '2') {
      addForm.dis = 1
      ymtyTimeSlotList.value = defaultYmtyTimeSlots()
      ymtyStartDate.value = addForm.repair === 1 ? daysAgo(3) : null
      ymtyLaterNow.value = false
      return
    }
    const item = findYmtyRunRuleItem()
    if (!item) {
      ymtyTimeSlotList.value = defaultYmtyTimeSlots()
      ymtyStartDate.value = addForm.repair === 1 ? daysAgo(3) : dateOnly(new Date())
      ymtyLaterNow.value = true
      return
    }
    addForm.run_type = String(item.run_type || addForm.run_type)
    addForm.dis = normalizeDistance(item.min_dis, addForm.dis || 1)
    ymtyTimeSlotList.value = normalizeYmtyTimeSlots(item.time_slot || [], addForm.dis)
    ymtyStartDate.value = addForm.repair === 1 ? daysAgo(3) : dateOnly(new Date())
    ymtyLaterNow.value = true
  }

  function applyYmtyStudentData(data: any = {}) {
    const student = data?.student || {}
    userInfo.value = student
    addForm.student_id = student.student_id || ''
    addForm.real_student_id = student.student_id || ''
    addForm.user_account = addForm.phone
    addForm.school_name = student.school?.name || ''
    if (student.password) {
      addForm.password = student.password
    }
    const items = student.run_rule?.items || {}
    const firstKey = Object.keys(items).find((key) => {
      const item = items[key]
      return item && item.min_dis != null && item.run_type != null
    })
    const defaultItem = firstKey ? items[firstKey] : null
    addForm.run_type = defaultItem ? String(defaultItem.run_type) : '2'
    setYmtyDefaultZone(data, student)
    resetYmtyCaptchaState()
    applyYmtyRunRule()
  }

  const setBdlpSpeedRange = (slots: any[]) => {
    const speedSlots = slots.filter((item: any) => Number(item?.min_sec) > 0 && Number(item?.max_sec) > 0)
    const min = speedSlots.length ? Math.min(...speedSlots.map((item: any) => Number(item.min_sec))) : 180
    const max = speedSlots.length ? Math.max(...speedSlots.map((item: any) => Number(item.max_sec))) : 1200
    minSec.value = min
    maxSec.value = max
    if (!addForm.min_sec || Number(addForm.min_sec) < min || Number(addForm.min_sec) > max) {
      addForm.min_sec = min
    }
    if (!addForm.max_sec || Number(addForm.max_sec) > max || Number(addForm.max_sec) < min) {
      addForm.max_sec = max
    }
  }

  const setBdlpDefaultZone = (student: any) => {
    const defaultZoneId = student?.default_zone_id || student?.default_zone?.zone_id || ''
    const defaultZoneName = student?.default_zone?.name || student?.school?.name || addForm.school_name || ''
    const currentList = zoneOptions.value || []
    if (defaultZoneId) {
      const defaultZone = {
        ...student?.default_zone,
        zone_id: defaultZoneId,
        name: defaultZoneName,
        school: student?.default_zone?.school || student?.school
      }
      zoneOptions.value = currentList.some((item: any) => item.zone_id === defaultZoneId)
        ? currentList
        : [defaultZone, ...currentList]
    } else {
      zoneOptions.value = currentList
    }
    addForm.zone_id = defaultZoneId
    addForm.zone_name = defaultZoneName
  }

  const refreshBdlpTermState = (student: any) => {
    addForm.is_term_before = 0
    addForm.is_term_out = 0
    addForm.term_start = student?.run_rule?.term_start || ''
    addForm.term_end = student?.run_rule?.term_end || ''
    addForm.max_day_valid = student?.run_rule?.max_day_valid || 0

    const today = new Date(new Date().setHours(0, 0, 0, 0))
    const termStart = parseDateOnly(student?.run_rule?.term_start)
    const termEnd = parseDateOnly(student?.run_rule?.term_end)
    if (termStart && today < termStart) addForm.is_term_before = 1
    if (termEnd && today > termEnd) addForm.is_term_out = 1
  }

  const applyBdlpRunRule = async () => {
    if (addForm.platform !== 'bdlp') return
    const student = userInfo.value || {}
    setBdlpDefaultZone(student)

    if (addForm.run_type === 'VAL' && student.run_rule) {
      addForm.dis = normalizeDistance(student.run_rule.min_dis, addForm.dis || 1)
      const slots = Array.isArray(student.run_rule.time_slot) && student.run_rule.time_slot.length
        ? student.run_rule.time_slot
        : defaultBdlpTimeSlots()
      bdlpTimeSlotList.value = slots
      setBdlpSpeedRange(slots)

      if (addForm.is_term_before === 1 && student.run_rule.term_start) {
        bdlpStartDate.value = String(student.run_rule.term_start).slice(0, 10)
        bdlpLaterNow.value = true
      } else {
        bdlpStartDate.value = null
        bdlpLaterNow.value = true
      }
      return
    }

    addForm.dis = 1
    bdlpTimeSlotList.value = defaultBdlpTimeSlots()
    setBdlpSpeedRange(bdlpTimeSlotList.value)
    bdlpStartDate.value = null
    bdlpLaterNow.value = false
    await fetchBdlpZone()
  }

  const getUserInfo = async () => {
    const platform = addForm.platform

    if (platform === 'bdlp' && !addForm.phone) return Message.warning('请输入用户UID')
    if (platform === 'bdlp' && addForm.is_jrxy === 1 && !addForm.jrxy_school_name) return Message.warning('请输入学校名称')
    if (['keep', 'ymty', 'gd', 'ypsj', 'xbd', 'sdxy'].includes(platform) && !addForm.phone) return Message.warning('请输入手机号')
    if (platform === 'ydsjxy' && !addForm.phone) return Message.warning('请输入运动世界账号')
    if (platform === 'yyd' && !addForm.school_id) return Message.warning('请先选择学校')
    if (platform === 'yyd' && !addForm.phone) return Message.warning('请输入账号')

    queryLoading.value = true
    try {
      let res: any

      if (platform === 'bdlp') {
        const params: Record<string, any> = { uid: addForm.phone }
        if (addForm.is_jrxy === 1 && addForm.jrxy_school_name) {
          params.school_name = addForm.jrxy_school_name
          params.is_jrxy = true
        }
        res = await http.post('/whale/bdlp/get_user_info', params)
        const data = res.data || {}
        const student = res.data?.student || {}
        userInfo.value = student
        bdlpFreeRule.value = data.free_rule || null
        zoneOptions.value = data.zone_list || []
        addForm.student_id = student.student_id || ''
        addForm.real_student_id = student.student_id || ''
        addForm.user_account = addForm.phone
        addForm.dis = normalizeDistance(student.run_rule?.min_dis, 1)
        addForm.is_auth = student.device?.is_expired === false ? 1 : 0
        addForm.school_name = student.school?.name || addForm.jrxy_school_name || ''
        addForm.auth_type = student.device?.login_type_display || ''
        addForm.auth_time = student.device?.refresh_at || ''
        addForm.device = student.device || null
        refreshBdlpTermState(student)
        if (student.run_rule && addForm.is_term_out !== 1) {
          addForm.run_type = 'VAL'
        } else {
          addForm.run_type = 'FREE'
        }
        bdlpFreeZoneCache.value = []
        await applyBdlpRunRule()
      } else if (platform === 'keep') {
        if (keepUseCaptcha.value) {
          if (!addForm.code) {
            Message.warning('请输入验证码')
            return
          }
          res = await http.post('/whale/keep/get_user_info_by_code', {
            phone: addForm.phone,
            code: addForm.code
          })
        } else {
          res = await http.post('/whale/keep/get_user_info', {
            phone: addForm.phone,
            password: addForm.password
          })
        }
        applyKeepStudentData(res.data || {})
      } else if (platform === 'gd') {
        res = await http.post('/whale/gd/get_user_info', {
          phone: addForm.phone,
          password: addForm.password
        })
        applyGdStudentData(res.data || {})
      } else if (platform === 'xbd') {
        // 小步点：返回 student{ rule(按run_type分组), fences, student_id, phone, password }
        res = await http.post('/whale/xbd/get_user_info', {
          phone: addForm.phone,
          password: addForm.password
        })
        applyXbdStudentData(res.data || {})
      } else if (platform === 'ypsj') {
        // 悦跑世界：返回 student{ run_rule_lst, ... }
        res = await http.post('/whale/ypsj/get_user_info', {
          phone: addForm.phone,
          password: addForm.password
        })
        applyGdStudentData(res.data || {})
        addForm.run_type = '1'
      } else if (platform === 'ymty') {
        if (ymtyCaptchaVisible.value) {
          await getYmtyUserInfoByCaptcha()
          return
        }
        res = await http.post('/whale/ymty/get_user_info', {
          phone: addForm.phone,
          password: addForm.password
        })
        if (res.data?.requireCaptcha) {
          await fetchYmtyCaptcha()
          Message.warning('请输入图形验证码后继续查询')
          return
        }
        applyYmtyStudentData(res.data || {})
      } else if (platform === 'yyd') {
        res = await http.post('/whale/yyd/get_user_info', {
          school_id: String(addForm.school_id),
          number: addForm.phone,
          password: addForm.password
        })
        const student = res.data?.student || {}
        userInfo.value = student
        addForm.student_id = student.student_id || ''
        addForm.real_student_id = student.student_id || ''
        addForm.user_account = addForm.phone
        zoneOptions.value = normalizeYydRunRuleItems(student.run_rule_items || [])
        addForm.school_name = student.school?.name || ''
        applyYydRunRuleItem()
        const timeSlotYyd = student.run_rule?.time_slot?.[0]
        if (timeSlotYyd) {
          minSec.value = Number(timeSlotYyd.min_sec) || 180
          maxSec.value = Number(timeSlotYyd.max_sec) || 600
          addForm.min_sec = minSec.value
          addForm.max_sec = maxSec.value
        }
      } else if (platform === 'sdxy') {
        res = await http.post('/whale/sdxy/get_user_info', {
          phone: addForm.phone,
          password: addForm.password
        })
        applySdxyStudentData(res.data || {})
      } else if (platform === 'ydsjxy') {
        res = await http.post('/whale/ydsjxy/get_user_info', {
          uk: addForm.phone,
          password: addForm.password
        })
        if (res.data?.requireCaptcha) {
          await prepareYdsjxyGeetest()
          Message.warning('请完成极验后继续登录')
          return
        }
        if (!applyYdsjxyStudentData(res.data || {})) {
          Message.warning('查询结果没有学生信息，请重试')
          return
        }
      }

      Message.success('获取成功，请配置订单信息')
    } catch {
      // 响应拦截器统一处理
    } finally {
      queryLoading.value = false
    }
  }

  const handleSchoolSearch = async (query: string) => {
    if (!query) {
      schoolOptions.value = []
      return
    }
    schoolLoading.value = true
    try {
      const res: any = await http.post('/whale/yyd/search_school', { keyword: query })
      schoolOptions.value = res.data?.list || []
    } catch {
      schoolOptions.value = []
    } finally {
      schoolLoading.value = false
    }
  }

  const handleKeepZoneSearch = async (value: string) => {
    if (!value) {
      if (addForm.zone_id && addForm.zone_name) {
        zoneOptions.value = [{ zone_id: addForm.zone_id, name: addForm.zone_name }]
      } else {
        zoneOptions.value = []
      }
      return
    }
    zoneLoading.value = true
    try {
      const res: any = await http.post(`/whale/${addForm.platform}/get_zone`, { name: value, can_run: true })
      const list = res.data?.list || []
      const current = addForm.zone_id && addForm.zone_name
        ? [{ zone_id: addForm.zone_id, name: addForm.zone_name }]
        : []
      zoneOptions.value = current.length && !list.some((item: any) => item.zone_id === addForm.zone_id)
        ? [...current, ...list]
        : list
    } catch {
      zoneOptions.value = []
    } finally {
      zoneLoading.value = false
    }
  }

  const handleKeepZoneChange = (value: any) => {
    const selected = zoneOptions.value.find((item) => item.zone_id === value)
    if (selected) {
      addForm.zone_name = selected.school?.name || selected.name
    }
  }

  const handleZoneChange = (value: any) => {
    const selected = zoneOptions.value.find((item) => item.zone_id === value)
    if (selected) {
      addForm.zone_name = selected.school?.name || selected.name
      if (addForm.platform === 'yyd') {
        applyYydRunRuleItem(value)
      }
      if (addForm.platform === 'sdxy') {
        addForm.zone_name = selected.name || selected.school?.name || addForm.zone_name
      }
    }
  }

  const handleYydRunRuleItemChange = (value: any) => {
    applyYydRunRuleItem(value)
  }

  const handleSdxyRunRuleChange = (value: any) => {
    if (addForm.platform !== 'sdxy') return
    applySdxyRunRule(value)
  }

  const handleYdsjxyRunTypeChange = () => {
    if (addForm.platform !== 'ydsjxy') return
    applyYdsjxyRunRule()
  }

  async function fetchBdlpZone() {
    const studentId = addForm.real_student_id || addForm.student_id
    if (!studentId) return
    try {
      const currentZoneId = addForm.zone_id
      const currentZone = zoneOptions.value.find((item) => item.zone_id === currentZoneId)
      const res: any = await http.post('/whale/bdlp/get_zone', { student_id: studentId })
      const list = res.data?.list || []
      const mergedList = currentZone && !list.some((item: any) => item.zone_id === currentZone.zone_id)
        ? [currentZone, ...list]
        : list
      bdlpFreeZoneCache.value = mergedList
      zoneOptions.value = mergedList
      const selected = mergedList.find((item: any) => item.zone_id === currentZoneId) || mergedList[0]
      if (!currentZoneId && selected) {
        addForm.zone_id = selected.zone_id
        addForm.zone_name = selected.school?.name || selected.name
      }
    } catch {
      bdlpFreeZoneCache.value = []
      zoneOptions.value = []
    }
  }

  const handleBdlpRunTypeChange = async () => {
    if (addForm.platform !== 'bdlp') return
    await applyBdlpRunRule()
  }

  const handleYmtyRunTypeChange = () => {
    if (addForm.platform !== 'ymty') return
    applyYmtyRunRule()
  }

  const handleYmtyRepairChange = () => {
    if (addForm.platform !== 'ymty') return
    applyYmtyRunRule()
  }

  const updateRunRule = async () => {
    const platform = addForm.platform
    try {
      let res: any
      if (platform === 'ymty') {
        res = await http.post('/whale/ymty/update_run_rule', { student_id: addForm.student_id })
      } else if (platform === 'bdlp') {
        res = await http.post('/whale/bdlp/update_run_rule', { student_id: addForm.real_student_id || addForm.student_id })
      } else if (platform === 'yyd') {
        res = await http.post('/whale/yyd/update_run_rule', { student_id: addForm.student_id })
      } else if (platform === 'xbd') {
        res = await http.post('/whale/xbd/update_run_rule', { student_id: addForm.student_id })
      } else if (platform === 'ypsj') {
        res = await http.post('/whale/ypsj/update_run_rule', { student_id: addForm.real_student_id || addForm.student_id })
      } else if (platform === 'sdxy') {
        res = await http.post('/whale/sdxy/update_run_rule', { student_id: addForm.student_id })
      }
      Message.success(res?.message || '规则更新成功')
      await getUserInfo()
    } catch { /* 统一处理 */ }
  }

  const loadEditData = async (record: any) => {
    userInfo.value = null
    zoneOptions.value = []
    schoolOptions.value = []

    Object.assign(addForm, {
      id: record.id,
      platform: record.platform,
      agg_order_id: record.agg_order_id,
      user_account: record.user || '',
      pass: record.pass || '',
      student_id: record.platform === 'bdlp'
        ? (record.student_id || record.student?.student_id || record.sub_order?.student?.student_id || '')
        : (record.student_id || record.student?.student_id || record.sub_order?.student?.student_id || ''),
      real_student_id: record.student_id || record.student?.student_id || record.sub_order?.student?.student_id || '',
      dis: record.sub_order?.dis || 1,
      zone_id: record.platform === 'ydsjxy'
        ? firstNonEmpty(
            record.sub_order?.student?.default_zone_id,
            record.sub_order?.student?.defaultZoneId,
            record.sub_order?.student?.default_zone?.zone_id,
            record.sub_order?.zone_id,
            record.sub_order?.zone?.zone_id,
            record.zone_id,
            ''
          )
        : (record.sub_order?.student?.default_zone_id || record.sub_order?.zone?.zone_id || ''),
      school_name: record.school_name || '',
      run_type: String(record.run_type || ''),
      zone_name: record.platform === 'ydsjxy'
        ? firstNonEmpty(
            record.sub_order?.student?.default_zone?.name,
            record.sub_order?.student?.default_zone?.zone_name,
            record.sub_order?.zone?.name,
            record.zone_name,
            record.school_name,
            ''
          )
        : (record.sub_order?.student?.default_zone?.name || record.zone_name || ''),
      run_rule_item_id: record.run_rule_item_id || '',
      min_minute: ['keep', 'gd', 'ypsj', 'xbd'].includes(record.platform)
        ? normalizeKeepPaceSeconds(record.min_minute, 180)
        : (record.min_minute ? Math.round(Number(record.min_minute) / 60) : 5),
      max_minute: ['keep', 'gd', 'ypsj', 'xbd'].includes(record.platform)
        ? normalizeKeepPaceSeconds(record.max_minute, 480)
        : (record.max_minute ? Math.round(Number(record.max_minute) / 60) : 10),
      is_auth: record.is_auth || 0,
      auth_type: record.auth_type || '',
      auth_time: record.auth_time || '',
      repair: (record.sub_order?.repair ? 1 : 0),
      phone: record.phone || record.user || '',
      password: record.pass || '',
      min_step_frequency: record.min_step_frequency ? Number(record.min_step_frequency) : 100,
      max_step_frequency: record.max_step_frequency ? Number(record.max_step_frequency) : 200,
      calorie: record.calorie ? Number(record.calorie) : 0,
      calorie_mode: record.calorie ? 'custom' : 'default',
      climb_mode: 'hide',
      climb_height: 0,
      is_fix_start: false,
      is_term_before: 0,
      is_term_out: 0,
      term_start: '',
      term_end: '',
      max_day_valid: 0,
      device: record.device || record.student?.device || record.sub_order?.student?.device || null
    })

    if (record.platform === 'bdlp') {
      const customs = record.customs || record.sub_order?.customs || {}
      addForm.min_sec = record.min_sec ? Number(record.min_sec) : (customs.min_sec ? Number(customs.min_sec) : 180)
      addForm.max_sec = record.max_sec ? Number(record.max_sec) : (customs.max_sec ? Number(customs.max_sec) : 600)
      bdlpTimeSlotList.value = defaultBdlpTimeSlots()
      bdlpStartDate.value = null
      bdlpLaterNow.value = true
    }

    const platformOrderId = getWhaleOrderId(record)
    addForm.bdlp_order_id = platformOrderId || ''
    addForm.task_list = []

    try {
      const res: any = await http.post(`/whale/${record.platform}/get_order_cnt`, {
        agg_order_id: record.agg_order_id,
        bdlp_order_id: platformOrderId
      })
      const info = res?.data || {}
      const infoStudent = info.student || info.sub_order?.student || {}
      addForm.real_student_id = info.student_id || infoStudent.student_id || addForm.real_student_id
      if (record.platform === 'bdlp' && addForm.real_student_id) {
        addForm.student_id = addForm.real_student_id
      }
      if (record.platform === 'bdlp') {
        const student = infoStudent
        if (Object.keys(student).length > 0) {
          userInfo.value = student
          refreshBdlpTermState(student)
          if (addForm.run_type === 'VAL' && student.run_rule) {
            const slots = Array.isArray(student.run_rule.time_slot) && student.run_rule.time_slot.length
              ? student.run_rule.time_slot
              : defaultBdlpTimeSlots()
            bdlpTimeSlotList.value = slots
            setBdlpSpeedRange(slots)
            if (addForm.is_term_before === 1 && student.run_rule.term_start) {
              bdlpStartDate.value = String(student.run_rule.term_start).slice(0, 10)
              bdlpLaterNow.value = true
            }
          }
        }
        addForm.device = student.device || addForm.device
        addForm.is_auth = addForm.device?.is_expired === false ? 1 : addForm.is_auth
        addForm.auth_type = addForm.device?.login_type_display || addForm.auth_type
        addForm.auth_time = addForm.device?.refresh_at || addForm.auth_time
        addForm.school_name = student.school?.name || addForm.school_name
      }
      if (record.platform === 'keep') {
        const subOrder = info.sub_order || info
        const student = infoStudent
        userInfo.value = student
        addForm.student_id = subOrder.student_id || student.student_id || addForm.real_student_id || addForm.student_id
        addForm.real_student_id = addForm.student_id
        addForm.user_account = student.phone || record.user || addForm.user_account
        addForm.phone = student.phone || record.user || addForm.phone
        addForm.password = student.password || record.pass || addForm.password
        addForm.run_type = String(subOrder.run_type || record.run_type || '1')
        addForm.dis = normalizeDistance(subOrder.dis, addForm.dis || 1)
        addForm.min_minute = normalizeKeepPaceSeconds(subOrder.min_minute ?? addForm.min_minute, 180)
        addForm.max_minute = normalizeKeepPaceSeconds(subOrder.max_minute ?? addForm.max_minute, 480)
        addForm.is_precise = parseLooseBool(subOrder.is_accuracy_dis) ? 1 : 0
        const zone = subOrder.zone || info.zone || record.zone || null
        if (zone) {
          addForm.zone_id = zone.zone_id || addForm.zone_id
          addForm.zone_name = zone.name || addForm.zone_name
          addForm.school_name = zone.name || addForm.school_name
          zoneOptions.value = [{
            ...zone,
            zone_id: zone.zone_id || addForm.zone_id,
            name: zone.name || addForm.zone_name || addForm.school_name
          }]
        }
        applyKeepCustoms(subOrder.customs || info.customs || {})
      }

      if (['gd', 'ypsj', 'xbd'].includes(record.platform)) {
        const subOrder = info.sub_order || info
        const student = infoStudent
        userInfo.value = student
        addForm.student_id = subOrder.student_id || student.student_id || addForm.real_student_id || addForm.student_id
        addForm.real_student_id = addForm.student_id
        addForm.user_account = student.phone || record.user || addForm.user_account
        addForm.phone = student.phone || record.user || addForm.phone
        addForm.password = student.password || record.pass || addForm.password
        addForm.run_type = String(subOrder.run_type || record.run_type || '1')
        addForm.dis = normalizeDistance(subOrder.dis, addForm.dis || 1)
        const customs = subOrder.customs || info.customs || {}
        addForm.min_minute = normalizeKeepPaceSeconds(customs.min_minute ?? subOrder.min_minute ?? addForm.min_minute, 180)
        addForm.max_minute = normalizeKeepPaceSeconds(customs.max_minute ?? subOrder.max_minute ?? addForm.max_minute, 480)
        addForm.is_precise = parseLooseBool(customs.is_accuracy_dis ?? subOrder.is_accuracy_dis) ? 1 : 0
        const zone = subOrder.zone || info.zone || record.zone || null
        if (zone) {
          addForm.zone_id = zone.zone_id || addForm.zone_id
          addForm.zone_name = zone.name || addForm.zone_name
          addForm.school_name = zone.name || addForm.school_name
          zoneOptions.value = [{
            ...zone,
            zone_id: zone.zone_id || addForm.zone_id,
            name: zone.name || addForm.zone_name || addForm.school_name
          }]
        }
        applyKeepCustoms(customs)
        gdTimeSlotList.value = defaultYmtyTimeSlots()
        gdStartDate.value = null
        gdLaterNow.value = false
      }

      if (record.platform === 'ymty') {
        const subOrder = info.sub_order || info
        const student = infoStudent
        if (Object.keys(student).length > 0) {
          userInfo.value = student
        }
        addForm.student_id = subOrder.student_id || student.student_id || addForm.real_student_id || addForm.student_id
        addForm.real_student_id = addForm.student_id
        addForm.user_account = student.phone || record.user || addForm.user_account
        addForm.phone = student.phone || record.user || addForm.phone
        addForm.password = student.password || record.pass || addForm.password
        addForm.run_type = String(subOrder.run_type || record.run_type || addForm.run_type || '2')
        addForm.dis = normalizeDistance(subOrder.dis, addForm.dis || 1)
        addForm.repair = parseLooseBool(subOrder.repair) ? 1 : 0
        const zone = subOrder.zone || info.zone || record.zone || null
        if (zone) {
          addForm.zone_id = zone.zone_id || addForm.zone_id
          addForm.zone_name = zone.name || addForm.zone_name
        }
        if (student.run_rule?.items) {
          applyYmtyRunRule()
        }
      }

      if (record.platform === 'sdxy') {
        const subOrder = info.sub_order || info
        const student = Object.keys(infoStudent).length > 0
          ? infoStudent
          : (record.sub_order?.student || record.student || {})
        userInfo.value = student
        addForm.student_id = subOrder.student_id || student.student_id || addForm.real_student_id || addForm.student_id
        addForm.real_student_id = addForm.student_id
        addForm.user_account = student.phone || record.user || addForm.user_account
        addForm.phone = student.phone || record.user || addForm.phone
        addForm.password = student.password || record.pass || addForm.password
        addForm.run_type = String(subOrder.run_type || record.run_type || 'SUN')
        addForm.run_rule_id = subOrder.run_rule_id || record.run_rule_id || student.run_rule?.run_rule_id || ''
        addForm.dis = normalizeDistance(subOrder.dis, addForm.dis || 1)
        const zone = subOrder.zone || info.zone || record.zone || student.default_zone || null
        if (zone) {
          addForm.zone_id = zone.zone_id || addForm.zone_id
          addForm.zone_name = zone.name || addForm.zone_name
        }
        zoneOptions.value = Array.isArray(info.zone_list) && info.zone_list.length > 0
          ? info.zone_list
          : (zone ? [zone] : [])
        applySdxyRunRule(addForm.run_rule_id)
      }

      if (record.platform === 'ydsjxy') {
        const ydsjxyInfo = info?.data && typeof info.data === 'object' ? info.data : info
        const subOrder = ydsjxyInfo.sub_order || info.sub_order || info
        const studentSources = [
          record.sub_order?.student,
          record.student,
          ydsjxyInfo.student,
          ydsjxyInfo.sub_order?.student,
          // Some upstream responses return the student object directly
          // instead of wrapping it in `data.student`.
          ydsjxyInfo
        ].filter((candidate: any) => candidate
          && typeof candidate === 'object'
          && Object.keys(candidate).length > 0
          && (candidate.uk
            || candidate.uid
            || candidate.student_id
            || candidate.default_zone_id
            || candidate.default_zone
            || candidate.rule_args))
        // Merge the stored order student with the fresh upstream student.
        // Refund-count responses may omit `student`, while a fresh response
        // may only contain the default zone name.
        const student = studentSources.reduce((merged: any, candidate: any) => ({
          ...merged,
          ...candidate,
          default_zone: candidate.default_zone || merged.default_zone
            ? { ...merged.default_zone, ...candidate.default_zone }
            : undefined,
          school: candidate.school || merged.school
            ? { ...merged.school, ...candidate.school }
            : undefined
        }), {})
        userInfo.value = student
        addForm.student_id = firstNonEmpty(
          student.student_id,
          student.studentId,
          subOrder.student_id,
          record.student_id,
          record.sub_order?.student?.student_id,
          student.uid,
          addForm.student_id,
          ''
        )
        addForm.real_student_id = addForm.student_id
        addForm.upstream_uid = firstNonEmpty(student.uid, student.user_id, addForm.student_id, '')
        addForm.user_account = firstNonEmpty(student.uk, student.account, record.user, addForm.user_account)
        addForm.phone = addForm.user_account || addForm.phone
        addForm.password = firstNonEmpty(student.password, record.pass, addForm.password)
        addForm.run_type = String(subOrder.run_type || record.run_type || '1')
        addForm.repair = parseLooseBool(subOrder.repair) ? 1 : 0
        addForm.dis = normalizeDistance(subOrder.dis, addForm.dis || 1)
        const zone = subOrder.zone
          || ydsjxyInfo.zone
          || info.zone
          || record.zone
          || student.default_zone
          || record.sub_order?.zone
          || null
        const selectedZoneID = ydsjxyZoneID(firstNonEmpty(
          student.default_zone_id,
          student.defaultZoneId,
          student.default_zone,
          zone,
          subOrder.zone_id,
          record.sub_order?.zone_id,
          record.zone_id,
          addForm.zone_id,
          ''
        ))
        const selectedZoneNameCandidates = [
          ydsjxyZoneName(student.default_zone, selectedZoneID),
          ydsjxyZoneName(zone, selectedZoneID),
          ydsjxyZoneName(record.zone, selectedZoneID),
          student.school?.name,
          record.zone_name,
          record.school_name,
          addForm.zone_name,
          addForm.school_name
        ]
          .map((item) => String(item ?? '').trim())
          .filter(Boolean)
        const selectedZoneName = selectedZoneNameCandidates.find((item) => item !== selectedZoneID)
          || selectedZoneNameCandidates[0]
          || ''
        addForm.zone_id = selectedZoneID
        addForm.zone_name = selectedZoneName
        addForm.school_name = firstNonEmpty(student.school?.name, record.school_name, selectedZoneName, '')
        const rawZoneList = ydsjxyInfo.zone_list
          ?? ydsjxyInfo.zoneList
          ?? info.zone_list
          ?? info.zoneList
          ?? student.zone_list
          ?? student.zoneList
          ?? []
        zoneOptions.value = normalizeYdsjxyEditZones(rawZoneList, selectedZoneID, selectedZoneName)
        applyYdsjxyRunRule()
      }

      const zoneList = info.zone_list || []
      if (record.platform === 'yyd') {
        const subOrder = info.sub_order || info
        const student = infoStudent
        if (Object.keys(student).length > 0) {
          userInfo.value = student
        }
        addForm.student_id = subOrder.student_id || student.student_id || addForm.real_student_id || addForm.student_id
        addForm.real_student_id = addForm.student_id
        addForm.school_id = info.school_id || subOrder.school_id || student.school?.school_id || ''
        addForm.school_name = student.school?.name || info.school?.name || record.school_name || addForm.school_name
        addForm.user_account = record.user || subOrder.number || addForm.user_account
        addForm.phone = subOrder.number || student.number || record.user || addForm.phone
        addForm.password = student.password || record.pass || addForm.password
        addForm.run_rule_item_id = subOrder.run_rule_item_id || info.run_rule_item_id || record.run_rule_item_id || ''
        zoneOptions.value = normalizeYydRunRuleItems(student.run_rule_items || info.run_rule_items || [])
        if (zoneOptions.value.length === 0 && addForm.run_rule_item_id) {
          zoneOptions.value = [{
            zone_id: addForm.run_rule_item_id,
            name: record.zone_name || record.school_name || '当前跑区',
            run_rule_item_id: addForm.run_rule_item_id,
            min_dis: subOrder.dis || addForm.dis,
            time_slot: student.run_rule?.time_slot || []
          }]
        }
        applyYydRunRuleItem(addForm.run_rule_item_id)
      } else if (!['keep', 'gd', 'ypsj', 'xbd', 'sdxy', 'ydsjxy'].includes(record.platform) || zoneOptions.value.length === 0) {
        zoneOptions.value = zoneList
      }
      if (!['yyd', 'sdxy', 'ydsjxy'].includes(record.platform) && zoneOptions.value.length === 0 && addForm.zone_id) {
        zoneOptions.value = [{
          zone_id: addForm.zone_id,
          name: record.zone_name || record.school_name || '当前跑区'
        }]
      }
      if (zoneList.length > 0 && !['keep', 'gd', 'ypsj', 'xbd', 'yyd', 'sdxy', 'ydsjxy'].includes(record.platform)) {
        const matched = zoneList.find((z: any) => z.zone_id === addForm.zone_id)
        const targetZone = matched || zoneList[0]
        addForm.zone_id = targetZone.zone_id
        addForm.zone_name = targetZone.name || record.zone_name
      } else if (record.platform === 'bdlp') {
        await fetchBdlpZone()
      }

      return info
    } catch {
      zoneOptions.value = []
      return {}
    }
  }

  const resetQuery = () => {
    userInfo.value = null
    zoneOptions.value = []
    schoolOptions.value = []
    bdlpFreeZoneCache.value = []
    bdlpTimeSlotList.value = []
    bdlpStartDate.value = null
    bdlpLaterNow.value = true
    bdlpFreeRule.value = null
    ymtyTimeSlotList.value = []
    ymtyStartDate.value = null
    ymtyLaterNow.value = true
    yydTimeSlotList.value = []
    yydStartDate.value = null
    yydLaterNow.value = true
    gdTimeSlotList.value = []
    gdStartDate.value = null
    gdLaterNow.value = false
    sdxyTimeSlotList.value = []
    sdxyStartDate.value = null
    sdxyLaterNow.value = true
    ydsjxyTimeSlotList.value = []
    ydsjxyStartDate.value = null
    ydsjxyLaterNow.value = true
    resetYdsjxyGtState()
    minSec.value = 180
    maxSec.value = 600
    resetKeepCaptchaState()
    resetYmtyCaptchaState()
  }

  onUnmounted(() => {
    clearKeepCaptchaTimer()
  })

  return {
    queryLoading,
    userInfo,
    zoneOptions,
    zoneLoading,
    schoolOptions,
    schoolLoading,
    minSec,
    maxSec,
    bdlpTimeSlotList,
    bdlpStartDate,
    bdlpLaterNow,
    ymtyTimeSlotList,
    ymtyStartDate,
    ymtyLaterNow,
    yydTimeSlotList,
    yydStartDate,
    yydLaterNow,
    gdTimeSlotList,
    gdStartDate,
    gdLaterNow,
    sdxyTimeSlotList,
    sdxyStartDate,
    sdxyLaterNow,
    ydsjxyTimeSlotList,
    ydsjxyStartDate,
    ydsjxyLaterNow,
    ydsjxyGtParams,
    ydsjxyGtLoading,
    ymtyCaptchaVisible,
    ymtyCaptchaImage,
    ymtyCaptchaDid,
    ymtyCaptchaLoading,
    keepUseCaptcha,
    keepCaptchaSec,
    keepCaptchaLoading,
    getUserInfo,
    sendKeepCaptcha,
    fetchYmtyCaptcha,
    getYmtyUserInfoByCaptcha,
    handleSchoolSearch,
    handleKeepZoneSearch,
    handleKeepZoneChange,
    handleZoneChange,
    handleYydRunRuleItemChange,
    handleSdxyRunRuleChange,
    handleYdsjxyRunTypeChange,
    completeYdsjxyGeetest,
    prepareYdsjxyGeetest,
    handleBdlpRunTypeChange,
    handleYmtyRunTypeChange,
    handleYmtyRepairChange,
    updateRunRule,
    loadEditData,
    resetQuery,
    resetKeepCaptchaState,
    resetYmtyCaptchaState,
    applyXbdRunRule
  }
}
