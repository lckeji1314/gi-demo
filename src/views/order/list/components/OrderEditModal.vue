<template>
  <a-modal
    v-model:visible="visible"
    title="订单修改"
    :width="isMobileModal ? '100%' : '520px'"
    :mask-closable="false"
    @cancel="handleClose"
  >
    <a-spin :loading="infoLoading" style="width: 100%;">
      <a-empty v-if="!infoLoading && !editable" :description="emptyReason" style="padding: 24px 0;" />

      <a-form v-if="editable" :model="formValues" :layout="isMobileModal ? 'vertical' : 'horizontal'" auto-label-width>
        <!-- 动态备注项 -->
        <a-form-item v-for="field in remarkFields" :key="field.value" :label="field.label">
          <!-- 多选 -->
          <a-select
            v-if="field.type === 'select' && field.multiple"
            v-model="formValues[field.value]"
            multiple
            allow-clear
            :placeholder="`请选择${field.label}`"
            class="full-width"
          >
            <a-option v-for="opt in field.options || []" :key="opt" :value="opt" :label="opt" />
          </a-select>
          <!-- 单选 -->
          <a-select
            v-else-if="field.type === 'select'"
            v-model="formValues[field.value]"
            allow-clear
            :placeholder="`请选择${field.label}`"
            class="full-width"
          >
            <a-option v-for="opt in field.options || []" :key="opt" :value="opt" :label="opt" />
          </a-select>
          <!-- 输入 -->
          <a-input
            v-else
            v-model="formValues[field.value]"
            allow-clear
            :placeholder="`请输入${field.label}`"
            class="full-width"
          />
        </a-form-item>

        <!-- 密码（商品支持改密时显示） -->
        <a-form-item v-if="canModifyPwd" label="修改密码">
          <a-input v-model="password" allow-clear placeholder="留空则不修改密码" class="full-width" />
        </a-form-item>

        <!-- 自动补单 -->
        <a-form-item label="自动补单">
          <a-switch v-model="autoReorder" />
          <span style="margin-left: 12px; font-size: 13px; color: var(--color-text-3);">
            {{ autoReorder ? '提交后自动重置待处理并补刷' : '仅修改，不补单' }}
          </span>
        </a-form-item>
      </a-form>
    </a-spin>

    <template #footer>
      <div class="modal-footer">
        <a-button @click="handleClose">取消</a-button>
        <a-button type="primary" :loading="submitLoading" :disabled="!editable" @click="handleSubmit">
          确认修改
        </a-button>
      </div>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { reactive, ref } from 'vue'
import { editOrder, getOrderEditInfo, type RemarkField } from '@/apis/order/list'

interface Props {
  isMobileModal?: boolean
}

defineOptions({ name: 'OrderEditModal' })

withDefaults(defineProps<Props>(), {
  isMobileModal: false
})

const emit = defineEmits<{
  (e: 'success'): void
}>()

const visible = ref(false)
const record = ref<{ oid: string } | null>(null)

// 上游字段名约定：remarks(备注选项) <- value=remark；city(代理IP) <- value=proxyIp；其余 -> config
const REMARK_KEY = 'remark'
const CITY_KEY = 'proxyIp'

const infoLoading = ref(false)
const submitLoading = ref(false)
const editable = ref(false)
const emptyReason = ref('')

const remarkFields = ref<RemarkField[]>([])
const canModifyPwd = ref(false)
const password = ref('')
const autoReorder = ref(false)

// 各备注项的当前值：多选为 string[]，单选/输入为 string
const formValues = reactive<Record<string, any>>({})

// 打开编辑：记录订单、打开弹窗并拉取信息回填
function edit(rec: { oid: string }) {
  record.value = rec
  visible.value = true
  loadInfo(rec.oid)
}

async function loadInfo(oid: string) {
  infoLoading.value = true
  editable.value = false
  emptyReason.value = ''
  remarkFields.value = []
  password.value = ''
  autoReorder.value = false
  Object.keys(formValues).forEach((k) => delete formValues[k])

  try {
    const res: any = await getOrderEditInfo(oid)
    const data = res.data || res

    if (!data.yid) {
      emptyReason.value = '订单尚未下单成功，暂不可修改'
      return
    }

    canModifyPwd.value = data.can_modify_pwd === 1

    let fields: RemarkField[] = []
    if (data.remarks) {
      try {
        fields = JSON.parse(data.remarks)
      } catch {
        fields = []
      }
    }
    remarkFields.value = Array.isArray(fields) ? fields : []

    // 回填当前值
    const ddremark: Record<string, any> = data.ddremark || {}
    for (const f of remarkFields.value) {
      const cur = ddremark[f.value]
      if (f.type === 'select' && f.multiple) {
        // 逗号串或数组 -> 数组
        if (Array.isArray(cur)) {
          formValues[f.value] = cur.map((v) => String(v))
        } else if (typeof cur === 'string' && cur) {
          formValues[f.value] = cur.split(',').map((v) => v.trim()).filter(Boolean)
        } else {
          formValues[f.value] = []
        }
      } else {
        formValues[f.value] = cur != null ? String(cur) : ''
      }
    }

    // 若既无可改备注项，也不支持改密，则视为无可修改内容
    if (remarkFields.value.length === 0 && !canModifyPwd.value) {
      emptyReason.value = '该商品暂无可修改内容'
      return
    }

    editable.value = true
  } catch {
    emptyReason.value = '加载失败，请重试'
  } finally {
    infoLoading.value = false
  }
}

const handleClose = () => {
  visible.value = false
}

const handleSubmit = async () => {
  if (!record.value) return
  submitLoading.value = true
  try {
    // 按上游字段名归类；config 收集除 remark/proxyIp 外的其余项
    let remarks: string | null = null
    let city: string | null = null
    const configObj: Record<string, any> = {}
    let hasConfigField = false

    for (const f of remarkFields.value) {
      const v = formValues[f.value]
      // 归一化为字符串值：多选 join，单选/输入原样
      let strVal: string
      if (f.type === 'select' && f.multiple) {
        strVal = Array.isArray(v) ? v.join(',') : ''
      } else {
        strVal = v != null ? String(v) : ''
      }

      if (f.value === REMARK_KEY) {
        remarks = strVal // 有值=设置；空=清空（表单已渲染即参与提交）
      } else if (f.value === CITY_KEY) {
        city = strVal
      } else {
        hasConfigField = true
        if (strVal) configObj[f.value] = strVal
      }
    }

    const params: any = {
      oid: record.value.oid,
      autoReorder: autoReorder.value
    }
    // 表单渲染了才提交对应字段（未渲染=不改=不传）
    if (remarkFields.value.some((f) => f.value === REMARK_KEY)) params.remarks = remarks
    if (remarkFields.value.some((f) => f.value === CITY_KEY)) params.city = city
    if (hasConfigField) params.config = JSON.stringify(configObj)
    if (password.value) params.password = password.value

    const res: any = await editOrder(params)
    if (res.success !== false) {
      Message.success('修改成功')
      visible.value = false
      emit('success')
    }
  } catch {
    // 统一错误处理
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
