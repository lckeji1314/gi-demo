<template>
  <a-modal v-model:visible="visible" :title="title" width="calc(100% - 20px)" :modal-style="{ maxWidth: '625px' }"
    :body-style="{ maxHeight: '70vh' }" :mask-closable="false" @before-ok="save" @close="close">
    <a-form ref="formRef" :model="form" :rules="formRules" auto-label-width>
      <a-form-item label="菜单类型" field="type">
        <a-radio-group v-model="form.type" type="button" :disabled="isEdit" @change="onChangeType">
          <a-radio :value="1">目录</a-radio>
          <a-radio :value="2">菜单</a-radio>
          <a-radio :value="3">按钮</a-radio>
        </a-radio-group>
      </a-form-item>

      <a-form-item label="上级菜单" field="parentId">
        <a-tree-select v-model="form.parentId" placeholder="请选择上级菜单" allow-clear allow-search :disabled="isEdit"
          :data="(menuSelectTree as any)" :field-names="{
            key: 'id',
            title: 'title',
            children: 'children',
          }" />
      </a-form-item>

      <a-row v-if="[1, 2].includes(form.type)" :gutter="16">
        <a-col v-bind="col2Props">
          <a-form-item label="图标" field="icon">
            <!-- Single simplified icon selector: choose Arco or custom inside the selector,
                 on selection we write to the corresponding form field and clear the other one -->
            <GiIconSelector v-model="selectedIconRaw" :type="iconSelectorType" @select="onIconSelect" />
          </a-form-item>
        </a-col>
      </a-row>

      <a-form-item label="菜单标题" field="title">
        <a-input v-model.trim="form.title" placeholder="请输入菜单标题" allow-clear :max-length="10" />
      </a-form-item>

      <a-form-item v-if="[1, 2].includes(form.type)" label="路由路径" field="path">
        <a-input v-model.trim="form.path" placeholder="请输入路由路径" allow-clear :max-length="50" />
        <template #extra>
          <div>
            <span>路由名称由系统自动生成：</span>
            <a-tag v-if="routeName">{{ routeName }}</a-tag>
          </div>
        </template>
      </a-form-item>

      <a-form-item v-if="[1, 2].includes(form.type) && !isExternalUrl" label="重定向" field="redirect">
        <a-input v-model.trim="form.redirect" placeholder="请输入重定向地址" allow-clear :max-length="50" />
      </a-form-item>

      <a-form-item v-if="[1, 2].includes(form.type)" label="是否外链" field="isExternalUrl">
        <a-radio-group v-model="isExternalUrl" type="button">
          <a-radio :value="true">是</a-radio>
          <a-radio :value="false">否</a-radio>
        </a-radio-group>
      </a-form-item>

      <a-form-item v-if="form.type === 2" label="组件路径" field="component">
        <a-input v-if="isExternalUrl" v-model.trim="form.component" placeholder="请输入组件路径" allow-clear
          :max-length="50" />
        <a-input v-else v-model.trim="form.component" placeholder="请输入组件路径" allow-clear :max-length="50">
          <template #prepend>@/views/</template>
          <template #append>.vue</template>
        </a-input>
      </a-form-item>

      <a-row v-if="[1, 2].includes(form.type)" :gutter="16">
        <a-col v-bind="col3Props">
          <a-form-item label="状态" field="status">
            <a-switch v-model="form.status" type="round" :checked-value="1" :unchecked-value="0" checked-text="启用"
              unchecked-text="禁用" />
          </a-form-item>
        </a-col>
        <a-col v-bind="col3Props">
          <a-form-item label="是否隐藏" field="hidden">
            <a-switch v-model="form.hidden" type="round" :checked-value="true" :unchecked-value="false" checked-text="是"
              unchecked-text="否" />
          </a-form-item>
        </a-col>
        <a-col v-bind="col3Props">
          <a-form-item label="是否缓存" field="keepAlive">
            <a-switch v-model="form.keepAlive" type="round" :checked-value="true" :unchecked-value="false"
              checked-text="是" unchecked-text="否" />
          </a-form-item>
        </a-col>
        <a-col v-bind="col3Props">
          <a-form-item label="面包屑" field="breadcrumb">
            <a-switch v-model="form.breadcrumb" type="round" :checked-value="true" :unchecked-value="false"
              checked-text="显示" unchecked-text="隐藏" />
          </a-form-item>
        </a-col>
        <a-col v-bind="col3Props">
          <a-form-item v-if="form.type === 1" label="总是显示" field="alwaysShow">
            <a-switch v-model="form.alwaysShow" type="round" :checked-value="true" :unchecked-value="false"
              checked-text="显示" unchecked-text="隐藏" />
          </a-form-item>
          <a-form-item v-if="form.type === 2" label="页签显示" field="showInTabs">
            <a-switch v-model="form.showInTabs" type="round" :checked-value="true" :unchecked-value="false"
              checked-text="显示" unchecked-text="隐藏" />
          </a-form-item>
        </a-col>
      </a-row>

      <a-form-item v-if="form.type === 3" label="权限标识" field="permission">
        <a-row :gutter="8" align="center">
          <a-col :span="14">
            <a-input v-model.trim="form.permission" placeholder="sys:btn:add" allow-clear :max-length="50" />
          </a-col>
          <a-col :span="10">
            <a-space>
              <span>基于权限控制可见</span>
              <a-switch v-model="usePermission" type="round" :checked-value="true" :unchecked-value="false" />
            </a-space>
          </a-col>
        </a-row>
      </a-form-item>
      <a-form-item label="角色分配" field="roles">
        <a-select v-model="form.roles" multiple placeholder="请选择角色" :options="rolesOptions" allow-clear style="width:100%"></a-select>
      </a-form-item>

      <a-form-item label="菜单排序" field="sort">
        <a-input-number v-model="form.sort" placeholder="请输入菜单排序" :min="1" mode="button" style="width: 120px" />
      </a-form-item>
    </a-form>
  </a-modal>
</template>

<script setup lang="ts">
import type { ColProps, FormInstance } from '@arco-design/web-vue'
import type * as T from '@/apis/system/menu'
import { Message } from '@arco-design/web-vue'
import { mapTree } from 'xe-utils'
import { baseAPI } from '@/apis/system/menu'
import { useResetReactive } from '@/hooks'
import { filterTree, transformPathToName } from '@/utils'
import { isExternal } from '@/utils/validate'

interface Props {
  menus?: T.ListItem[]
}

const props = withDefaults(defineProps<Props>(), {
  menus: () => []
})

const emit = defineEmits<{
  (e: 'save-success'): void
}>()

const menuSelectTree = computed(() => {
  const menus = JSON.parse(JSON.stringify(props.menus)) as T.ListItem[]
  const data = filterTree(menus, (i) => [1, 2].includes(i.type))
  const arr = mapTree(data, (i) => ({
    id: i.id,
    title: i.title,
    children: i.children
  }))
  return arr
})

const col2Props: ColProps = { xs: 24, sm: 24, md: 12, lg: 12, xl: 12, xxl: 12 }
const col3Props: ColProps = { xs: 12, sm: 12, md: 8, lg: 8, xl: 8, xxl: 8 }

const formRef = useTemplateRef('formRef')
const menuId = ref('')
const visible = ref(false)
const isEdit = computed(() => !!menuId.value)
const title = computed(() => (isEdit.value ? '编辑菜单' : '新增菜单'))

const isExternalUrl = ref(false)
const [form, resetForm] = useResetReactive({
  type: 1, // 类型 1目录 2菜单 3按钮
  icon: '', // arco 图标名称
  svgIcon: '', // 自定义图标名称
  title: '', // 菜单或目录的名称
  sort: 0, // 排序
  status: 1, // 状态 0禁用 1启用
  path: '', // 路由路径
  component: '', // 组件路径
  keepAlive: false, // 是否缓存
  hidden: true, // 设置 true 的时候该路由不会在侧边栏出现
  parentId: '',
  redirect: '', // 重定向
  breadcrumb: true, // 显示在面包屑
  showInTabs: true, // 显示在页签
  alwaysShow: false, // 总是显示
  permission: '',
  roles: [] as string[]
} as T.ListItem)

// roles options for select (前端写死角色)
const rolesOptions = ref<{ label: string, value: string }[]>([
  { label: '管理员', value: 'role_admin' },
  { label: '普通用户', value: 'role_user' }
])
const usePermission = ref(true)

const routeName = computed(() => transformPathToName(form.path))

const rules: FormInstance['rules'] = {
  parentId: [{ required: true, message: '请选择上级菜单' }],
  title: [{ required: true, message: '请输入菜单标题' }],
  path: [{ required: true, message: '请输入路由路径' }],
  component: [{ required: true, message: '请输入组件路径' }],
  permission: [{ required: true, message: '请输入权限标识' }]
}
const formRules = computed(() => {
  if ([1, 2].includes(form.type)) {
    const { title, path } = rules
    return { title, path } as FormInstance['rules']
  }
  if (form.type === 3) {
    const { parentId, title } = rules
    // permission required only when usePermission is true
    const permissionRule = usePermission.value ? rules.permission : undefined
    return Object.assign({ parentId, title }, permissionRule ? { permission: permissionRule } : {}) as FormInstance['rules']
  }
  return {}
})

// 切换类型清除校验
const onChangeType = () => {
  formRef.value?.clearValidate()
}

// Single-icon selector state (simplified): value stored in selectedIconRaw,
// and selector type controls whether it's Arco or custom SVG.
const selectedIconRaw = ref<string>('')
const iconSelectorType = ref<'arco' | 'iconify' | 'custom'>(form.svgIcon ? 'custom' : 'arco')

const onIconSelect = (payload: { type: 'arco' | 'iconify' | 'custom', value: string }) => {
  if (!payload) return
  if (payload.type === 'custom') {
    form.svgIcon = payload.value || ''
    form.icon = ''
    iconSelectorType.value = 'custom'
  } else {
    form.icon = payload.value || ''
    form.svgIcon = ''
    iconSelectorType.value = 'arco'
  }
  selectedIconRaw.value = payload.value || ''
}

const add = (parentId?: string) => {
  menuId.value = ''
  resetForm()
  form.parentId = parentId || ''
  // reset icon selector state
  selectedIconRaw.value = ''
  iconSelectorType.value = 'arco'
  visible.value = true
}

const edit = (item: T.ListItem) => {
  // Use cached record only — no network fallback
  visible.value = true
  menuId.value = item.id
  Object.assign(form, item)

  // ensure roles is an array for the multi-select (backend may return string for single role)
  if (!Array.isArray(form.roles)) {
    if (form.roles) {
      form.roles = [form.roles as unknown as string]
    } else {
      form.roles = []
    }
  }

  if (isExternal(form.path)) {
    isExternalUrl.value = true
  }
  // set usePermission based on whether permission string exists
  usePermission.value = !!form.permission
  // set icon selector initial state from loaded form
  if (form.svgIcon) {
    iconSelectorType.value = 'custom'
    selectedIconRaw.value = form.svgIcon
  } else {
    iconSelectorType.value = 'arco'
    selectedIconRaw.value = form.icon || ''
  }
}

const close = () => {
  formRef.value?.resetFields()
  resetForm()
  usePermission.value = true
}

const save = async () => {
  if (!formRef.value) return false
  const errors = await formRef.value.validate()
  if (errors) return false

  try {
    // if permission control disabled, clear permission before saving
    if (!usePermission.value) {
      form.permission = ''
    }
    let res
    if (!menuId.value) {
      res = await baseAPI.add(form)
      if (res?.message) Message.success(res.message)
      else Message.success('新增成功')
    } else {
      res = await baseAPI.update(form)
      if (res?.message) Message.success(res.message)
      else Message.success('编辑成功')
    }
    emit('save-success')
    return true
  } catch {
    // HTTP拦截器已处理错误消息显示，这里只处理业务逻辑
    return false
  }
}

// no network fetch needed since roles are static

defineExpose({ add, edit })
</script>
