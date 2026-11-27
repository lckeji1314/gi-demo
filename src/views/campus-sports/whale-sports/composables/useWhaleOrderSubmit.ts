import { Message } from '@arco-design/web-vue'
import { ref } from 'vue'
import http from '@/utils/http'
import { normalizeKeepPaceSec as normalizeKeepPaceSeconds } from '../utils'

export function useWhaleOrderSubmit(
  addForm: Record<string, any>,
  isEdit: () => boolean,
  paceMode: { value: string },
  preciseMode: { value: string }
) {
  const submitLoading = ref(false)

  const buildKeepCustoms = () => {
    const climbMode = addForm.climb_mode || 'hide'
    const climbHeight = climbMode === 'custom'
      ? String(addForm.climb_height ?? 0)
      : (climbMode === 'default' ? '0' : '-1')
    return {
      climb_height: climbHeight,
      is_fix_start: Boolean(addForm.is_fix_start),
      km_calorie: addForm.calorie_mode === 'custom' ? String(addForm.calorie ?? 0) : '0',
      max_duration: '0',
      min_duration: '0',
      max_frequency: String(addForm.max_step_frequency),
      min_frequency: String(addForm.min_step_frequency)
    }
  }

  const buildGdCustoms = () => {
    const gdCustoms: Record<string, any> = {
      ...(isEdit() ? (addForm._gdOriginalCustoms || {}) : {}),
      min_duration: (isEdit() ? addForm._gdOriginalCustoms?.min_duration : undefined) ?? '0',
      max_duration: (isEdit() ? addForm._gdOriginalCustoms?.max_duration : undefined) ?? '0',
      min_frequency: String(addForm.min_step_frequency),
      max_frequency: String(addForm.max_step_frequency),
      km_calorie: addForm.calorie_mode === 'custom' ? String(addForm.calorie ?? 0) : '0',
      is_fix_start: Boolean(addForm.is_fix_start),
      min_minute: String(normalizeKeepPaceSeconds(addForm.min_minute, 180)),
      max_minute: String(normalizeKeepPaceSeconds(addForm.max_minute, 480)),
      is_accuracy_dis: preciseMode.value === 'custom'
    }
    // 源台咕咚下单不传 climb_height（默认 undefined），传 climb_height:0 会导致源台内部错误。
    // 仅当编辑模式带有有效的原始爬升值（>0）时才传，否则一律省略。
    delete gdCustoms.climb_height
    const gdClimbHeight = isEdit() ? addForm._gdOriginalCustoms?.climb_height : undefined
    if (gdClimbHeight !== undefined && gdClimbHeight !== null && gdClimbHeight !== '' && Number(gdClimbHeight) > 0) {
      gdCustoms.climb_height = String(gdClimbHeight)
    }
    return gdCustoms
  }

  const submitOrder = async (onSuccess: () => void) => {
    submitLoading.value = true
    const platform = addForm.platform

    let customs: Record<string, any> = {}
    let keepExtra: Record<string, any> = {}

    if (platform === 'keep') {
      customs = buildKeepCustoms()
      keepExtra = {
        is_accuracy_dis: preciseMode.value === 'custom',
        max_minute: String(normalizeKeepPaceSeconds(addForm.max_minute, 480)),
        min_minute: String(normalizeKeepPaceSeconds(addForm.min_minute, 180))
      }
    } else if (platform === 'gd') {
      customs = buildGdCustoms()
    } else if (!['ymty', 'yyd', 'ypsj', 'xbd', 'sdxy', 'ydsjxy'].includes(platform)) {
      // ypsj/xbd 源台无 customs；ymty/yyd 也无 customs
      customs = paceMode.value === 'custom'
        ? { min_sec: String(addForm.min_sec), max_sec: String(addForm.max_sec) }
        : { min_sec: '0', max_sec: '0' }
    }

    const formPayload: Record<string, any> = {
      run_type: addForm.run_type,
      dis: String(addForm.dis),
      task_list: addForm.task_list,
      // yyd 无 zone_id；xbd 用 fence_id 不用 zone_id
      ...(!['yyd', 'xbd'].includes(platform) ? { zone_id: addForm.zone_id } : {}),
      ...(['bdlp', 'keep', 'gd'].includes(platform) ? { school_name: addForm.school_name } : {}),
      ...(['bdlp', 'keep', 'gd'].includes(platform) ? { customs } : {})
    }

    const extraFields: Record<string, any> = {
      bdlp: {
        upload_type: 'SLOW',
        uid: addForm.phone,
        student_id: addForm.real_student_id || addForm.student_id,
        is_jrxy: addForm.is_jrxy === 1,
        ...(addForm.is_jrxy === 1 && addForm.jrxy_school_name
          ? { school_name: addForm.jrxy_school_name }
          : {})
      },
      keep: {
        student_id: addForm.student_id,
        phone: addForm.phone,
        password: addForm.password,
        ...keepExtra
      },
      gd: {
        student_id: addForm.student_id,
        phone: addForm.phone,
        password: addForm.password,
        run_type: '1',
        zone_name: addForm.zone_name
      },
      ymty: {
        phone: addForm.phone,
        password: addForm.password,
        student_id: addForm.student_id,
        repair: String(addForm.repair),
        zone_name: addForm.zone_name
      },
      yyd: {
        student_id: addForm.student_id,
        number: addForm.phone,
        password: addForm.password,
        school_id: String(addForm.school_id),
        run_rule_item_id: addForm.run_rule_item_id,
        run_type: 'valid',
        zone_name: addForm.zone_name
      },
      ypsj: {
        student_id: addForm.student_id,
        phone: addForm.phone,
        password: addForm.password,
        run_rule_id: addForm.run_rule_id,
        run_type: String(addForm.run_type || '1')
      },
      xbd: {
        student_id: addForm.student_id,
        phone: addForm.phone,
        password: addForm.password,
        run_type: String(addForm.run_type || '1'),
        repair: addForm.repair === 1,
        // 围栏可选：无围栏时不传 fence_id（与源台一致）
        ...(addForm.fence_id ? { fence_id: addForm.fence_id } : {})
      },
      sdxy: {
        student_id: addForm.student_id,
        phone: addForm.phone,
        password: addForm.password,
        run_type: String(addForm.run_type || 'SUN'),
        run_rule_id: addForm.run_rule_id,
        zone_id: addForm.zone_id,
        zone_name: addForm.zone_name,
        school_name: addForm.school_name
      },
      ydsjxy: {
        uid: addForm.upstream_uid || addForm.student_id,
        uk: addForm.phone,
        password: addForm.password,
        run_type: String(addForm.run_type || '1'),
        repair: addForm.repair === 1,
        school_name: addForm.school_name
      }
    }

    let payload: Record<string, any>
    if (isEdit()) {
      payload = {
        agg_order_id: addForm.agg_order_id,
        bdlp_order_id: addForm.bdlp_order_id,
        ...(addForm.task_list?.length > 0 ? { task_list: addForm.task_list } : {})
      }
      if (platform === 'bdlp') {
        if (addForm._bdlpCustomsChanged) payload.customs = customs
      } else if (platform === 'keep') {
        if (addForm._keepZoneChanged) payload.zone_id = addForm.zone_id
        if (addForm._keepPaceChanged) {
          payload.max_minute = String(normalizeKeepPaceSeconds(addForm.max_minute, 480))
          payload.min_minute = String(normalizeKeepPaceSeconds(addForm.min_minute, 180))
        }
        if (addForm._keepAccuracyChanged) payload.is_accuracy_dis = preciseMode.value === 'custom'
        if (addForm._keepCustomsChanged) payload.customs = customs
      } else if (platform === 'gd') {
        if (addForm._gdZoneChanged) payload.zone_id = addForm.zone_id
        if (addForm._gdCustomsChanged) payload.customs = customs
      } else if (platform === 'ymty') {
        if (addForm._ymtyZoneChanged) payload.zone_id = addForm.zone_id
      } else if (platform === 'yyd') {
        if (addForm._yydRunRuleItemChanged) payload.run_rule_item_id = addForm.run_rule_item_id
      } else if (platform === 'ypsj') {
        // 悦跑世界：可改跑区/计划，无 customs。
        if (addForm.zone_id) payload.zone_id = addForm.zone_id
        if (addForm.run_rule_id) payload.run_rule_id = addForm.run_rule_id
      } else if (platform === 'xbd') {
        // 小步点：可改围栏/跑步类型，无 customs
        if (addForm.fence_id) payload.fence_id = addForm.fence_id
        if (addForm.run_type) payload.run_type = String(addForm.run_type || '1')
      } else if (platform === 'sdxy') {
        if (addForm._sdxyZoneChanged) payload.zone_id = addForm.zone_id
      } else if (platform === 'ydsjxy') {
        // 运动世界校园编辑主要修改跑步时间，不额外覆盖源台跑型和跑区
      }
    } else {
      payload = { form: { ...formPayload, ...(extraFields[platform] || {}) } }
    }

    try {
      const url = `/whale/${isEdit() ? `${addForm.platform}/edit_order` : `${platform}/add_order`}`
      const res: any = await http.post(url, payload)
      Message.success(res.message || (isEdit() ? '修改成功' : '下单成功'))
      onSuccess()
    } catch { /* 统一处理 */ } finally {
      submitLoading.value = false
    }
  }

  return { submitLoading, submitOrder }
}
