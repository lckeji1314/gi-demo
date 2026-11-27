<template>
  <a-modal v-model:visible="visible" :title="title" width="calc(100% - 20px)" :mask-closable="false"
    :modal-style="{ maxWidth: '600px' }" :body-style="{ maxHeight: '70vh' }" @before-ok="save" @close="close">
    <a-form ref="formRef" :model="form" :rules="rules" size="medium" auto-label-width>
      <a-form-item label="等级值" field="addprice">
        <a-input-number v-model="form.addprice" :precision="2" style="width: 100%"></a-input-number>
      </a-form-item>

      <a-form-item label="名称" field="name">
        <a-input v-model.trim="form.name" placeholder="等级名称" allow-clear :max-length="50"></a-input>
      </a-form-item>

      <a-form-item label="排序" field="sort">
        <a-input-number v-model="form.sort" :precision="0" style="width: 100%"></a-input-number>
      </a-form-item>

      <a-form-item label="开通扣费金额" field="money">
        <a-input-number v-model="form.money" :precision="2" style="width: 100%"></a-input-number>
      </a-form-item>

      <a-form-item label="开通扣费开关" field="addkf">
        <a-select v-model="form.addkf" :options="[{ label: '关闭', value: 0 }, { label: '开启', value: 1 }]"></a-select>
      </a-form-item>

      <a-form-item label="修改扣费开关" field="xgkf">
        <a-select v-model="form.xgkf" :options="[{ label: '关闭', value: 0 }, { label: '开启', value: 1 }]"></a-select>
      </a-form-item>

      <a-form-item label="状态" field="status">
        <a-switch v-model="form.status" type="round" :checked-value="1" :unchecked-value="0" checked-text="启用" unchecked-text="禁用" />
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type * as T from '@/apis/system/grade'
import { Message } from '@arco-design/web-vue'
import { baseAPI } from '@/apis/system/grade'
import { useResetReactive } from '@/hooks'
import gradeCache from '@/utils/gradeCache'

const emit = defineEmits<{
  (e: 'save-success'): void
}>()

const formRef = useTemplateRef('formRef')
const gradeId = ref('')
const isEdit = computed(() => !!gradeId.value)
const title = computed(() => (isEdit.value ? '编辑等级' : '新增等级'))
const visible = ref(false)

const [form, resetForm] = useResetReactive({
  id: '',
  addprice: 0,
  sort: 0,
  name: '',
  money: 0,
  addkf: 0,
  xgkf: 0,
  status: 1
})

const rules: FormInstance['rules'] = {
  addprice: [{ required: true, message: '请输入等级值' }],
  name: [{ required: true, message: '请输入等级名称' }],
  sort: [{ required: true, message: '请输入排序值' }],
  addkf: [{ required: true }],
  xgkf: [{ required: true }],
  status: [{ required: true }]
}

const add = () => {
  gradeId.value = ''
  resetForm()
  visible.value = true
}

const edit = (item: T.ListItem) => {
  // Use cached record only — no network fallback
  visible.value = true
  gradeId.value = String(item.id)
  Object.assign(form, item)
}

const close = () => {
  formRef.value?.resetFields()
  resetForm()
}

const save = async () => {
  if (!formRef.value) return false
  const errors = await formRef.value.validate()
  if (errors) return false

  try {
    const payload: any = {
      addprice: form.addprice,
      sort: Math.round(form.sort),
      name: form.name,
      money: form.money,
      addkf: form.addkf,
      xgkf: form.xgkf,
      status: form.status
    }

    let res: any
    if (isEdit.value && form.id) {
      payload.id = form.id
      res = await baseAPI.update(payload)
    } else {
      res = await baseAPI.add(payload)
    }

    if (res && res.success) {
      // update cache with latest data
      const out = Object.assign({}, { id: res.data && res.data.id ? res.data.id : form.id }, {
        addprice: form.addprice,
        sort: form.sort,
        name: form.name,
        money: form.money,
        addkf: form.addkf,
        xgkf: form.xgkf,
        status: form.status
      })
      gradeCache.setOne(out.id, out)
      Message.success(isEdit.value ? '编辑成功' : '新增成功')
      emit('save-success')
      return true
    } else {
      // 失败交由响应拦截器统一提示，避免重复提示
      return false
    }
  } catch {
    return false
  }
}

defineExpose({ add, edit })
</script>
