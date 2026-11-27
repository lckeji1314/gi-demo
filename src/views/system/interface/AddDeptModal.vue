<template>
  <a-modal v-model:visible="visible" :title="title" width="calc(100% - 20px)" :modal-style="{ maxWidth: '600px' }"
    :mask-closable="false" @before-ok="save" @close="close">
    <a-form ref="formRef" :model="form" :rules="rules" size="medium" auto-label-width>
      <a-form-item label="平台类型" field="pt">
        <a-select v-model="form.pt" :options="platformOptions" placeholder="请选择平台类型" style="width: 100%"></a-select>
      </a-form-item>
      <a-form-item v-if="form.pt === 'custom'" label="自定义平台" field="ptCustom">
        <a-input v-model.trim="form.ptCustom" placeholder="请输入自定义平台类型" allow-clear :max-length="50"></a-input>
      </a-form-item>
      <a-form-item label="接口名称" field="name">
        <a-input v-model.trim="form.name" placeholder="请输入接口名称" allow-clear :max-length="100"></a-input>
      </a-form-item>
      <a-form-item label="接口地址" field="url">
        <a-input v-model.trim="form.url" placeholder="请输入接口地址" allow-clear :max-length="500"></a-input>
      </a-form-item>
      <a-form-item label="用户名" field="user">
        <a-input v-model.trim="form.user" placeholder="请输入用户名" allow-clear :max-length="50"></a-input>
      </a-form-item>
      <a-form-item label="密码" field="pass">
        <a-input-password v-model="form.pass" placeholder="请输入密码" allow-clear></a-input-password>
      </a-form-item>
      <a-form-item label="状态" field="status">
        <a-radio-group v-model="form.status" type="button">
          <a-radio :value="1">启用</a-radio>
          <a-radio :value="0">禁用</a-radio>
        </a-radio-group>
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type * as T from '@/apis/system/dept'
import { Message } from '@arco-design/web-vue'
import { baseAPI } from '@/apis/system/dept'
import { useResetReactive } from '@/hooks'

const emit = defineEmits<{
  (e: 'save-success'): void
}>()

const formRef = useTemplateRef('formRef')
const interfaceId = ref('')
const visible = ref(false)
const isEdit = computed(() => !!interfaceId.value)
const title = computed(() => (isEdit.value ? '编辑接口' : '新增接口'))

const [form, resetForm] = useResetReactive({
  hid: '',
  pt: '',
  ptCustom: '',
  name: '',
  url: '',
  user: '',
  pass: '',
  status: 1
})

// 平台类型固定选项（前端写死）
const platformOptions = [
  { label: '自定义', value: 'custom' },
  { label: '智文', value: '智文' },
  { label: '鲸鱼', value: '鲸鱼' },
  { label: '星途', value: '星途' },
  { label: '橘子', value: '橘子' },
  { label: '雷电', value: '雷电' },
  { label: '闪电', value: '闪电' },
  { label: '盘古', value: '盘古' }
]

const rules: FormInstance['rules'] = {
  pt: [
    { required: true, message: '请输入平台类型' },
    { min: 1, max: 50, message: '长度在 1 - 50个字符' }
  ],
  name: [
    { required: true, message: '请输入接口名称' },
    { min: 1, max: 100, message: '长度在 1 - 100个字符' }
  ],
  url: [
    { required: true, message: '请输入接口地址' },
    { min: 1, max: 500, message: '长度在 1 - 500个字符' }
  ],
  user: [
    { required: true, message: '请输入用户名' },
    { min: 1, max: 50, message: '长度在 1 - 50个字符' }
  ],
  pass: [{ required: true, message: '请输入密码' }]
}

const add = () => {
  interfaceId.value = ''
  resetForm()
  visible.value = true
}

const edit = (item: T.ListItem) => {
  // Use cached record only — no network fallback
  interfaceId.value = String(item.hid)
  visible.value = true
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
    // 如果选择自定义平台，优先使用自定义输入
    // copy and type narrow to avoid deleting non-optional properties
    const payload: Record<string, any> = Object.assign({}, form)
    if (payload.pt === 'custom') {
      if (!payload.ptCustom || payload.ptCustom.trim() === '') {
        Message.warning('请选择或填写自定义平台类型')
        return false
      }
      payload.pt = payload.ptCustom
      delete payload.ptCustom
    } else {
      // 确保没有被发送额外字段
      if ('ptCustom' in payload) delete payload.ptCustom
    }

    if (isEdit.value) {
      await baseAPI.update(payload)
      Message.success('编辑成功')
    } else {
      await baseAPI.add(payload)
      Message.success('新增成功')
    }

    emit('save-success')
    return true
  } catch {
    // HTTP 响应拦截器已统一处理后端错误提示，这里只处理业务逻辑
    return false
  }
}

defineExpose({ add, edit })
</script>
