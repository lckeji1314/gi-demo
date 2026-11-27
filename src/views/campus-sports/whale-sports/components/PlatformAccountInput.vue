<template>
  <div>
    <!-- 步道乐跑补跑说明 -->
    <div v-if="platform === 'bdlp'" class="modal-help-row">
      <a-tooltip position="top" :trigger="['hover', 'click']" content="可以补跑当天内的记录，可能需要下单后自行修改日期时间">
        <a-button type="text" size="small" class="help-trigger">
          <template #icon><IconInfoCircle /></template>
          补跑说明
        </a-button>
      </a-tooltip>
    </div>

    <!-- 运动世界学校搜索 -->
    <a-form-item v-if="platform === 'yyd'" label="搜索学校" required>
      <a-select
        :model-value="schoolId"
        allow-search
        placeholder="搜索并选择学校"
        :filter-option="false"
        :allow-clear="true"
        :remote-filter="true"
        :loading="schoolLoading"
        :disabled="disabled"
        class="full-width"
        @update:model-value="(val) => emit('update:schoolId', String(val))"
        @search="emit('school-search', $event)"
      >
        <a-option v-for="item in schoolOptions" :key="item.school_id" :value="item.school_id" :label="item.name" />
      </a-select>
    </a-form-item>

    <!-- 步道乐跑今日校园 -->
    <a-form-item v-if="platform === 'bdlp'" label="今日校园">
      <div class="inline-control-row">
        <a-switch
          :model-value="isJrxy"
          :checked-value="1"
          :unchecked-value="0"
          @update:model-value="(val) => emit('update:isJrxy', val ? 1 : 0)"
        />
        <a-tooltip position="top" :trigger="['hover', 'click']" content="今日校园学生首次查询需要勾选，后续查询无需再勾选">
          <a-button type="text" size="small" class="help-trigger">
            <template #icon><IconInfoCircle /></template>
            查询说明
          </a-button>
        </a-tooltip>
      </div>
    </a-form-item>

    <!-- 今日校园学校名称 -->
    <a-form-item v-if="platform === 'bdlp' && !userInfo && isJrxy === 1" label="学校名称" required>
      <a-input
        :model-value="jrxySchoolName"
        placeholder="请输入学校名称"
        class="full-width"
        @update:model-value="(val) => emit('update:jrxySchoolName', val)"
      />
    </a-form-item>

    <!-- 用户账号 -->
    <a-form-item label="用户账号" required>
      <div style="display: flex; flex-direction: column; gap: 6px; width: 100%;">
        <a-input-group style="display: flex; width: 100%;">
          <a-input
            :model-value="phone"
            :placeholder="getPhonePlaceholder"
            :disabled="disabled"
            style="flex: 1;"
            @update:model-value="(val) => emit('update:phone', val)"
          />
          <a-button type="primary" :loading="queryLoading" :disabled="disabled" @click="emit('query')">
            {{ getQueryButtonText }}
          </a-button>
          <a-button @click="emit('reset')">重置</a-button>
        </a-input-group>
        <slot name="extra" />
      </div>
    </a-form-item>

    <!-- 用户密码 -->
    <a-form-item
      v-if="showPasswordField"
      label="用户密码"
    >
      <a-input-password
        :model-value="password"
        placeholder="下过单可不填密码"
        :disabled="disabled"
        class="full-width"
        allow-clear
        @update:model-value="(val) => emit('update:password', val)"
      />
    </a-form-item>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import IconInfoCircle from '@arco-design/web-vue/es/icon/icon-info-circle'

interface Props {
  platform: string
  phone: string
  password: string
  schoolId?: string
  isJrxy?: 0 | 1
  jrxySchoolName?: string
  schoolOptions?: any[]
  schoolLoading?: boolean
  queryLoading?: boolean
  disabled?: boolean
  userInfo?: any
  keepUseCaptcha?: boolean
  ymtyCaptchaVisible?: boolean
  needPassword?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  schoolOptions: () => [],
  schoolLoading: false,
  queryLoading: false,
  disabled: false,
  isJrxy: 0,
  keepUseCaptcha: false,
  ymtyCaptchaVisible: false,
  needPassword: false
})

const emit = defineEmits<{
  'update:phone': [value: string]
  'update:password': [value: string]
  'update:schoolId': [value: string]
  'update:isJrxy': [value: 0 | 1]
  'update:jrxySchoolName': [value: string]
  'school-search': [keyword: string]
  'query': []
  'reset': []
}>()

const getPhonePlaceholder = computed(() => {
  if (props.platform === 'bdlp') return '请输入UID'
  if (props.platform === 'ydsjxy') return '请输入运动世界账号'
  return '请输入账号/手机号'
})

const getQueryButtonText = computed(() => {
  if (props.platform === 'keep' && props.keepUseCaptcha) return '验证码登录'
  if (props.platform === 'ymty' && props.ymtyCaptchaVisible) return '验证码登录'
  return '点击查询'
})

const showPasswordField = computed(() => {
  if (props.platform === 'bdlp') return false
  if (props.platform === 'keep' && props.keepUseCaptcha) return false
  if (props.needPassword || ['sdxy', 'ydsjxy'].includes(props.platform)) return true
  return false
})
</script>

<style scoped>
.full-width {
  width: 100%;
}

.modal-help-row {
  display: flex;
  justify-content: flex-end;
  margin: -4px 0 10px;
}

.inline-control-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  width: 100%;
}

.help-trigger {
  height: 26px;
  padding: 0 6px;
  color: var(--color-text-2);
  border-radius: 4px;
}

.help-trigger:hover {
  color: rgb(var(--arcoblue-6));
  background-color: var(--color-fill-2);
}
</style>
