<template>
  <a-modal
    v-model:visible="visible"
    title="修改订单"
    :width="isMobileModal ? '100%' : '500px'"
    :style="isMobileModal ? { maxWidth: '100%', padding: '0 12px' } : {}"
    :modal-style="isMobileModal ? { overflow: 'hidden', maxWidth: '100vw' } : {}"
    :mask-closable="false"
    @cancel="handleClose"
  >
    <a-form :model="editForm" :layout="isMobileModal ? 'vertical' : 'horizontal'" auto-label-width>
      <!-- 账号（只读） -->
      <a-form-item label="用户账号">
        <a-input :model-value="editForm.user" disabled class="full-width" />
      </a-form-item>

      <!-- 密码 -->
      <a-form-item label="用户密码">
        <a-input-password v-model="editForm.pass" placeholder="留空保留原密码" autocomplete="new-password" class="full-width" />
      </a-form-item>

      <!-- 跑步周天 -->
      <a-form-item label="跑步周天" required>
        <a-select v-model="editForm.run_week" multiple placeholder="请选择跑步周天" class="full-width">
          <a-option v-for="item in weekOptions" :key="item.value" :value="item.value" :label="item.label" />
        </a-select>
      </a-form-item>

      <!-- 跑步状态 -->
      <a-form-item label="跑步状态">
        <a-switch v-model="editForm.is_run" :checked-value="1" :unchecked-value="0" />
        <span style="margin-left: 12px; font-size: 13px; color: var(--color-text-3);">
          {{ editForm.is_run === 1 ? '开启跑步任务' : '暂停跑步任务' }}
        </span>
      </a-form-item>
    </a-form>

    <template #footer>
      <div class="modal-footer">
        <a-button @click="handleClose">取消</a-button>
        <a-button type="primary" :loading="submitLoading" @click="handleSubmit">确认修改</a-button>
      </div>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import type { YdsjEditOrderParams, YdsjOrderItem } from '@/apis/campus-sports/ydsj'
import { Message } from '@arco-design/web-vue'
import { reactive, ref } from 'vue'
import { editYdsjOrder, WEEK_OPTIONS } from '@/apis/campus-sports/ydsj'

interface Props {
  isMobileModal?: boolean
}

defineOptions({ name: 'YdsjEditOrderModal' })

withDefaults(defineProps<Props>(), {
  isMobileModal: false
})

const emit = defineEmits<{
  (e: 'success'): void
}>()

const visible = ref(false)
const orderData = ref<YdsjOrderItem | null>(null)

// 编辑表单数据
const editForm = reactive({
  id: 0,
  user: '',
  pass: '',
  run_week: [] as number[],
  is_run: 1 as 0 | 1
})

const submitLoading = ref(false)
const weekOptions = WEEK_OPTIONS

// 打开并回填
const edit = (record: YdsjOrderItem) => {
  orderData.value = record
  editForm.pass = ''
  editForm.id = Number(record.id)
  editForm.user = record.user
  editForm.run_week = [...record.run_week]
  editForm.is_run = record.is_run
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
  if (!orderData.value || orderData.value.status !== 2 || orderData.value.can_manage === false) {
    Message.warning('当前订单状态不可修改，请刷新后重试')
    return
  }
  if (editForm.run_week.length === 0) {
    Message.warning('请选择跑步周天')
    return
  }
  submitLoading.value = true
  try {
    const params: YdsjEditOrderParams = {
      id: editForm.id,
      run_week: [...editForm.run_week],
      is_run: editForm.is_run
    }
    // 只有填写了新密码才更新
    if (editForm.pass) {
      params.pass = editForm.pass
    }
    const res = await editYdsjOrder(params)
    Message.success(res.data?.msg || res.message || '修改请求已提交，回执确认后更新')
    visible.value = false
    emit('success')
  } catch {
    // 统一处理
  } finally {
    submitLoading.value = false
  }
}

defineExpose({ edit })
</script>

<style lang="scss" scoped>
.full-width {
  width: 100%;
}

.modal-footer {
  display: flex;
  gap: 12px;
  justify-content: flex-end;
}
</style>
