<template>
  <a-modal v-model:visible="visible" title="新增用户" width="calc(100% - 20px)" :mask-closable="false"
    :modal-style="{ maxWidth: '600px' }" :body-style="{ maxHeight: '70vh' }" @before-ok="save" @close="close">
    <a-form ref="formRef" :model="form" :rules="rules" size="medium" auto-label-width>
      <a-row>
        <a-col v-bind="col2Props">
          <a-form-item label="用户名" field="username">
            <a-input v-model.trim="form.username" placeholder="请输入用户名" allow-clear
              :max-length="20"></a-input>
          </a-form-item>
        </a-col>
        <a-col v-bind="col2Props">
          <a-form-item label="昵称" field="nickname">
            <a-input v-model.trim="form.nickname" placeholder="请输入昵称" allow-clear :max-length="20"></a-input>
          </a-form-item>
        </a-col>
      </a-row>

      <a-form-item label="等级" field="addprice">
        <a-select v-model="form.addprice" :options="gradeOptions" placeholder="请选择等级" allow-clear />
      </a-form-item>
      <a-form-item label="密码" field="password">
        <a-input-password v-model="form.password" placeholder="请输入密码" allow-clear :max-length="50" show-word-limit />
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import type { ColProps, FormInstance } from '@arco-design/web-vue'
import { Message } from '@arco-design/web-vue'
import { getLis as getGradeList } from '@/apis/system/grade'
import { baseAPI } from '@/apis/system/user'
import { useResetReactive } from '@/hooks'

const emit = defineEmits<{
  (e: 'save-success'): void
}>()

const col2Props: ColProps = { xs: 24, sm: 24, md: 12, lg: 12, xl: 12, xxl: 12 }
const formRef = useTemplateRef('formRef')
const visible = ref(false)

// 等级选项（用于新增用户）
const gradeOptions = ref<{ label: string, value: number }[]>([])

const fetchGradeOptions = async () => {
  try {
    const res: any = await getGradeList()
    const records: any[] = Array.isArray(res?.data?.records)
      ? res.data.records
      : Array.isArray(res?.data?.list)
        ? res.data.list
        : Array.isArray(res?.data)
          ? res.data
          : []
    gradeOptions.value = records.map((item: any) => {
      const level = Number(item.addprice)
      const money = Number(item.money ?? 0)
      const moneyText = Number.isNaN(money) ? '' : ` 扣${money.toFixed(2)}`
      // 后端新增接口期望收到的是等级表的 id（通过 addprice 字段传递）
      const id = Number(item.id ?? item.ID)
      return {
        // 简约展示：名称 等级 扣款金额，例如：大学 0.15 扣20.00
        // label 显示等级系数和扣款金额，value 传等级表 id
        label: `${item.name}  ${level}${moneyText}`,
        // 若后端暂时没有返回 id，则退回使用 level，避免前端崩溃
        value: Number.isNaN(id) ? level : id
      }
    })
  } catch {
    gradeOptions.value = []
  }
}

const [form, resetForm] = useResetReactive({
  username: '',
  nickname: '',
  addprice: '',
  password: ''
})

const rules: FormInstance['rules'] = {
  username: [
    { required: true, message: '请输入用户名' },
    { min: 2, max: 20, message: '用户名长度在 2-20 个字符' }
  ],
  nickname: [
    { required: true, message: '请输入昵称' },
    { min: 1, max: 20, message: '昵称长度在 1-20 个字符' }
  ],
  addprice: [
    {
      validator: (value: any, callback) => {
        if (!value || (typeof value === 'string' && !value.trim())) {
          callback('请选择等级')
          return
        }
        callback()
      }
    }
  ],
  password: [
    {
      validator: (value: string, callback) => {
        if (!value || !value.trim()) {
          callback('请输入密码')
          return
        }
        if (value.length < 6) {
          callback('密码长度至少6位')
          return
        }
        if (!/[a-z]/.test(value) || !/[A-Z]/.test(value) || !/\d/.test(value) || !/[!@#$%^&*()\-_+=[\]{};:'",.<>/\\?|~]/.test(value)) {
          callback('密码必须包含大小写字母、数字和特殊字符')
          return
        }
        callback()
      }
    }
  ]
}

const add = () => {
  resetForm()
  // 新增用户时加载等级选项
  fetchGradeOptions()
  visible.value = true
}

const close = () => {
  formRef.value?.resetFields()
  resetForm()
}

const save = async () => {
  try {
    const valid = await formRef.value?.validate()
    if (valid) return false

    const res = await baseAPI.add({ ...form })
    if (res && res.success) {
      Message.success('新增成功')
      emit('save-success')
      visible.value = false
      return true
    }
  } catch {
    // 响应拦截器已对后端错误做过统一提示，避免重复弹两次，这里只返回 false 由拦截器显示错误
    return false
  }
}

defineExpose({ add })
</script>
