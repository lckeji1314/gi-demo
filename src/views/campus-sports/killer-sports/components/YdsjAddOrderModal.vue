<template>
  <a-modal
    v-model:visible="visible"
    title="添加订单"
    :width="isMobileModal ? '100%' : '680px'"
    :style="isMobileModal ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobileModal ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :mask-closable="false"
    @cancel="handleClose"
  >
    <a-form :model="addForm" :layout="isMobileModal ? 'vertical' : 'horizontal'" auto-label-width>
      <!-- 跑步类型选择 -->
      <a-form-item label="跑步类型" required>
        <a-select v-model="addForm.run_type" placeholder="请选择跑步类型" class="full-width">
          <a-option v-for="item in runTypeOptions" :key="item.value" :value="item.value">
            <SportsOptionLabel
              :name="item.name"
              :price="item.price"
              :unit="item.unit"
              :currency="item.currency"
            />
          </a-option>
        </a-select>
      </a-form-item>

      <!-- 账号 -->
      <a-form-item label="用户账号" required>
        <a-input v-model="addForm.user" placeholder="请输入账号" class="full-width" />
      </a-form-item>

      <!-- 密码 -->
      <a-form-item label="用户密码" required>
        <a-input-password v-model="addForm.pass" placeholder="请输入密码" autocomplete="new-password" class="full-width" />
      </a-form-item>

      <!-- 学校选择 -->
      <a-form-item label="跑步学校" required>
        <a-select
          v-model="addForm.school"
          placeholder="请选择或搜索学校"
          class="full-width"
          allow-search
          :filter-option="filterSchoolOption"
        >
          <a-option v-for="item in sortedSchoolList" :key="item.school_name" :value="item.school_name">
            {{ item.school_name }}
          </a-option>
        </a-select>
      </a-form-item>

      <!-- 公里数 -->
      <a-form-item label="公里数" required>
        <a-input-number
          v-model="addForm.distance"
          :min="1"
          :max="100"
          :precision="1"
          :step="0.1"
          class="full-width"
        >
          <template #suffix>公里</template>
        </a-input-number>
        <a-tooltip content="例如：要求每天1.5公里跑30天，则填写 1.5×30=45 公里">
          <IconInfoCircle :style="{ marginLeft: '8px', color: 'var(--color-text-3)', cursor: 'help', fontSize: '16px', verticalAlign: 'middle' }" />
        </a-tooltip>
      </a-form-item>

      <!-- 开始时间 -->
      <a-form-item label="开始时间" required>
        <a-input-number v-model="addForm.start_hour" :min="0" :max="23" :step="1" class="time-input">
          <template #suffix>时</template>
        </a-input-number>
        <span class="time-separator">:</span>
        <a-input-number v-model="addForm.start_minute" :min="0" :max="59" :step="1" class="time-input">
          <template #suffix>分</template>
        </a-input-number>
      </a-form-item>

      <!-- 结束时间 -->
      <a-form-item label="结束时间" required>
        <a-input-number v-model="addForm.end_hour" :min="0" :max="23" :step="1" class="time-input">
          <template #suffix>时</template>
        </a-input-number>
        <span class="time-separator">:</span>
        <a-input-number v-model="addForm.end_minute" :min="0" :max="59" :step="1" class="time-input">
          <template #suffix>分</template>
        </a-input-number>
        <a-tooltip content="时间范围建议大于4个小时">
          <IconInfoCircle :style="{ marginLeft: '8px', color: 'var(--color-text-3)', cursor: 'help', fontSize: '16px', verticalAlign: 'middle' }" />
        </a-tooltip>
      </a-form-item>

      <!-- 跑步周天 -->
      <a-form-item label="跑步周天" required>
        <a-select v-model="addForm.run_week" multiple placeholder="请选择跑步周天" class="full-width">
          <a-option v-for="item in weekOptions" :key="item.value" :value="item.value" :label="item.label" />
        </a-select>
      </a-form-item>

      <!-- 备注 -->
      <a-form-item label="备注">
        <a-textarea v-model="addForm.remarks" placeholder="请输入备注" :max-length="200" class="full-width" />
      </a-form-item>

      <!-- 价格总计 -->
      <a-form-item label="价格总计">
        <SportsPriceSummary
          :amount="totalPrice"
          label="价格总计"
          detail="预扣费模式，实际金额结算后多退少补"
        />
      </a-form-item>
    </a-form>

    <template #footer>
      <div class="modal-footer">
        <a-button @click="handleClose">取消</a-button>
        <a-button type="primary" :loading="submitLoading" @click="handleSubmit">确认下单</a-button>
      </div>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import type { SelectOptionData } from '@arco-design/web-vue'
import type { RunType, SchoolConfig } from '@/apis/campus-sports/ydsj'
import { Message } from '@arco-design/web-vue'
import IconInfoCircle from '@arco-design/web-vue/es/icon/icon-info-circle'
import { isAxiosError } from 'axios'
import { computed, reactive, ref } from 'vue'
import { addYdsjOrder, RUN_TYPE_MAP, WEEK_OPTIONS } from '@/apis/campus-sports/ydsj'
import SportsOptionLabel from '../../components/SportsOptionLabel.vue'
import SportsPriceSummary from '../../components/SportsPriceSummary.vue'
import { useSportsPriceScale } from '../../composables/useSportsPriceScale'

interface Props {
  schoolList: SchoolConfig[]
  isMobileModal?: boolean
}

defineOptions({ name: 'YdsjAddOrderModal' })

const props = withDefaults(defineProps<Props>(), {
  isMobileModal: false
})

const emit = defineEmits<{
  (e: 'success'): void
}>()

const visible = ref(false)

// 重新排序学校列表，将"自动识别"移到最前面
const sortedSchoolList = computed(() => {
  const autoRecognition = props.schoolList.filter((item) => item.school_name === '自动识别')
  const others = props.schoolList.filter((item) => item.school_name !== '自动识别')
  return [...autoRecognition, ...others]
})

// 表单数据
const addForm = reactive({
  user: '',
  pass: '',
  school: '',
  run_type: 1 as 0 | 1 | 2 | 3,
  distance: 1,
  start_hour: 12,
  start_minute: 0,
  end_hour: 21,
  end_minute: 0,
  run_week: [1, 2, 3, 4, 5, 6, 7] as number[],
  remarks: ''
})

const submitLoading = ref(false)
const weekOptions = WEEK_OPTIONS
const { formatSportsPrice } = useSportsPriceScale()

// 学校搜索过滤函数
const filterSchoolOption = (input: string, option: SelectOptionData) => {
  const label = option.label || option.value || ''
  return String(label).toLowerCase().includes(input.toLowerCase())
}

const selectedSchool = computed(() => sortedSchoolList.value.find((item) => item.school_name === addForm.school))

const priceFields = { 0: 'price2', 1: 'price1', 2: 'price3', 3: 'price4' } as const
const runTypeOptions = computed(() => ([1, 0, 2, 3] as RunType[]).map((value) => {
  const price = selectedSchool.value?.[priceFields[value]]
  const available = price !== undefined && price !== '' && Number.isFinite(Number(price)) && Number(price) > 0
  return {
    value,
    name: RUN_TYPE_MAP[value].label,
    price: available ? price : '按学校定价',
    unit: available ? '公里' : '',
    currency: available
  }
}))

const unitPrice = computed(() => {
  const price = selectedSchool.value?.[priceFields[addForm.run_type]]
  if (price === undefined || price === '') return null
  const amount = Number(price)
  return Number.isFinite(amount) && amount > 0 ? amount : null
})

// 计算价格
const totalPrice = computed(() => {
  if (unitPrice.value === null) return '--'
  return formatSportsPrice(unitPrice.value * (addForm.distance || 0))
})

// 重置表单
const resetForm = () => {
  addForm.user = ''
  addForm.pass = ''
  addForm.school = ''
  addForm.run_type = 1
  addForm.distance = 1
  addForm.start_hour = 12
  addForm.start_minute = 0
  addForm.end_hour = 21
  addForm.end_minute = 0
  addForm.run_week = [1, 2, 3, 4, 5, 6, 7]
  addForm.remarks = ''
}

// 打开
const add = () => {
  resetForm()
  visible.value = true
}

// 关闭
const handleClose = () => {
  if (submitLoading.value) return
  visible.value = false
}

// 提交
const handleSubmit = async () => {
  if (submitLoading.value) return
  if (!addForm.user) {
    Message.warning('请输入账号')
    return
  }
  if (!addForm.pass) {
    Message.warning('请输入密码')
    return
  }
  if (!addForm.school) {
    Message.warning('请选择学校')
    return
  }
  if (addForm.run_week.length === 0) {
    Message.warning('请选择跑步周天')
    return
  }
  if (unitPrice.value === null) {
    Message.warning('该学校价格暂不可用，请刷新后重试')
    return
  }
  if (!Number.isFinite(addForm.distance) || addForm.distance < 1 || addForm.distance > 100) {
    Message.warning('请输入 1 至 100 公里的有效距离')
    return
  }
  const timeValues = [addForm.start_hour, addForm.start_minute, addForm.end_hour, addForm.end_minute]
  if (timeValues.some((value) => !Number.isInteger(value) || value < 0)
    || addForm.start_hour > 23 || addForm.end_hour > 23
    || addForm.start_minute > 59 || addForm.end_minute > 59
    || addForm.end_hour * 60 + addForm.end_minute <= addForm.start_hour * 60 + addForm.start_minute) {
    Message.warning('请输入有效时间，结束时间须晚于开始时间')
    return
  }

  submitLoading.value = true
  try {
    const res = await addYdsjOrder({
      user: addForm.user,
      pass: addForm.pass,
      school: addForm.school,
      run_type: addForm.run_type,
      distance: String(addForm.distance),
      start_hour: String(addForm.start_hour),
      start_minute: String(addForm.start_minute),
      end_hour: String(addForm.end_hour),
      end_minute: String(addForm.end_minute),
      run_week: [...addForm.run_week],
      remarks: addForm.remarks
    })
    const message = res.data?.msg || res.message || '下单请求已提交，请关注订单状态'
    if (res.data?.pending) Message.warning(message)
    else Message.success(message)
    visible.value = false
    resetForm()
    emit('success')
  } catch (error) {
    if (isAxiosError(error) && (!error.response || error.response.status >= 500 || error.response.status === 408)) {
      visible.value = false
      emit('success')
    }
  } finally {
    submitLoading.value = false
  }
}

defineExpose({ add })
</script>

<style lang="scss" scoped>
.full-width {
  width: 100%;
}

.time-input {
  width: 100px;
}

.time-separator {
  margin: 0 8px;
  font-size: 18px;
  color: var(--color-text-3);
}

.modal-footer {
  display: flex;
  gap: 12px;
  justify-content: flex-end;
}

@media screen and (width <= 576px) {
  .time-input {
    width: 80px;
  }

}
</style>
