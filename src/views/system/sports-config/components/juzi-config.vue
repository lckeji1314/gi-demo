<template>
  <a-spin :loading="loading" class="config-content">
    <a-space direction="vertical" fill :size="20">
      <a-alert v-if="failed" type="error">
        配置加载失败，请重新加载后编辑。
        <template #action><a-button @click="load">重试</a-button></template>
      </a-alert>
      <a-form ref="formRef" :model="form" layout="vertical" :disabled="saving || !ready">
        <a-space direction="vertical" fill :size="16">
          <a-card v-for="(project, index) in form.projects" :key="project.id" :title="project.name" size="small">
            <template #extra>
              <a-switch v-model="project.enabled" :aria-label="`启用${project.name}`">
                <template #checked>启用</template>
                <template #unchecked>停用</template>
              </a-switch>
            </template>
            <a-form-item :field="`projects.${index}.price`" :label="`基础单价（元 / ${priceUnit(project.id)}）`" :rules="[{ validator: validatePrice }]">
              <a-input v-model="project.price" placeholder="留空或 0 停用，最多 6 位小数" :input-attrs="{ 'aria-label': `${project.name}基础单价`, 'inputmode': 'decimal' }" />
            </a-form-item>
            <a-form-item :field="`projects.${index}.announcement`" label="项目公告">
              <a-textarea v-model="project.announcement" placeholder="请输入项目公告" :max-length="2000" show-word-limit :auto-size="{ minRows: 3, maxRows: 6 }" :textarea-attrs="{ 'aria-label': `${project.name}项目公告` }" />
            </a-form-item>
          </a-card>
        </a-space>
      </a-form>
      <a-space>
        <a-button type="primary" :loading="saving" :disabled="!ready || loading" @click="save">
          <template #icon><IconSave /></template>保存橘子配置
        </a-button>
      </a-space>
    </a-space>
  </a-spin>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import { Message } from '@arco-design/web-vue'
import { IconSave } from '@arco-design/web-vue/es/icon'
import { onMounted, reactive, ref } from 'vue'
import http from '@/utils/http'
import { serviceDefinitions } from '@/views/campus-sports/juzi-sports/options'

interface ProjectConfig { id: string, name: string, price: string, announcement: string, enabled: boolean }
interface Settings { projects: ProjectConfig[] }

const formRef = ref<FormInstance>()
const form = reactive<Settings>({ projects: [] })
const loading = ref(false)
const saving = ref(false)
const ready = ref(false)
const failed = ref(false)
const priceUnit = (id: string) => serviceDefinitions.find((item) => item.id === id)?.billing === 'distance' ? '公里' : '次'
const validatePrice = (value: string, callback: (error?: string) => void) => callback(value === '' || /^\d{1,8}(?:\.\d{1,6})?$/.test(value) ? undefined : '请输入非负价格，最多 8 位整数及 6 位小数')

async function load() {
  loading.value = true
  failed.value = false
  ready.value = false
  try {
    const res = await http.get<Record<string, Settings>>('/system/config/sports')
    const saved = res.data.juzi
    form.projects = serviceDefinitions.map((definition) => {
      const project = saved?.projects?.find((item) => item.id === definition.id)
      return { id: definition.id, name: definition.name, price: project?.price || '', announcement: project?.announcement || '', enabled: project?.enabled !== false }
    })
    ready.value = true
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

async function save() {
  if (saving.value || !ready.value || await formRef.value?.validate())
    return
  saving.value = true
  try {
    await http.post('/system/config/sports/save', { code: 'juzi', config: { projects: form.projects } })
    Message.success('橘子运动配置已保存')
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.config-content { width: 100%; }
</style>
