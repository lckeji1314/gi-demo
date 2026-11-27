<template>
  <a-modal v-model:visible="visible" :title="isEdit ? '编辑公告' : '新增公告'" width="calc(100% - 20px)" :mask-closable="false"
    :modal-style="{ maxWidth: '600px' }" :body-style="{ maxHeight: '70vh', overflow: 'auto' }" @cancel="onCancel" @before-ok="onSubmit">
    <a-form ref="formRef" :model="form" :rules="rules" size="medium" auto-label-width>
      <a-form-item field="title" label="公告标题" required>
        <a-input v-model="form.title" placeholder="请输入公告标题" />
      </a-form-item>

      <a-form-item field="content" label="公告内容" required>
        <a-textarea v-model="form.content" :rows="6" placeholder="请输入公告内容(支持HTML)" />
      </a-form-item>

      <a-form-item field="status" label="状态" required>
        <a-radio-group v-model="form.status">
          <a-radio :value="0">草稿</a-radio>
          <a-radio :value="1">发布</a-radio>
        </a-radio-group>
      </a-form-item>

      <a-form-item field="is_top" label="是否置顶">
        <a-radio-group v-model="form.is_top">
          <a-radio :value="0">否</a-radio>
          <a-radio :value="1">是</a-radio>
        </a-radio-group>
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { ListItem } from '@/apis/system/notice'
import { Message } from '@arco-design/web-vue'
import { baseAPI } from '@/apis/system/notice'

const emit = defineEmits<{
  'save-success': []
}>()

const visible = ref(false)
const isEdit = ref(false)

const form = reactive({
  id: 0,
  title: '',
  content: '',
  status: 1,
  is_top: 0
})

const rules: FormInstance['rules'] = {
  title: [{ required: true, message: '请输入公告标题' }],
  content: [{ required: true, message: '请输入公告内容' }],
  status: [{ required: true, message: '请选择状态' }]
}

const formRef = useTemplateRef('formRef')

// 打开弹窗
const open = (record?: ListItem) => {
  if (record) {
    isEdit.value = true
    Object.assign(form, record)
  } else {
    isEdit.value = false
    Object.assign(form, {
      id: 0,
      title: '',
      content: '',
      status: 1,
      is_top: 0
    })
  }
  visible.value = true
}

// 取消
const onCancel = () => {
  visible.value = false
  formRef.value?.resetFields()
}

// 提交
const onSubmit = async () => {
  if (!formRef.value) return false
  const errors = await formRef.value.validate()
  if (errors) return false

  try {
    const submitData = { ...form }
    if (isEdit.value) {
      await baseAPI.update(submitData)
      Message.success('更新成功')
    } else {
      delete (submitData as Partial<typeof submitData>).id
      await baseAPI.add(submitData)
      Message.success('新增成功')
    }

    emit('save-success')
    onCancel()
    return true
  } catch {
    return false
  }
}

defineExpose({
  open
})
</script>
