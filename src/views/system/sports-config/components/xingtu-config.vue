<template>
  <a-space direction="vertical" fill :size="20">
    <a-form ref="FormRef" :model="form" layout="vertical">
      <a-space wrap>
        <a-button :loading="loading" @click="syncProjects"><template #icon><IconSync /></template>获取上游项目</a-button>
      </a-space>
      <a-space direction="vertical" fill :size="16">
        <a-card v-for="(project, index) in form.projects" :key="project.id" :title="project.name" size="small">
          <template #extra><a-typography-text type="secondary">#{{ project.id }}</a-typography-text></template>
          <a-grid :cols="{ xs: 1, sm: 2 }" :col-gap="20">
            <a-grid-item>
              <a-form-item label="基础单价（元）" :field="`projects.${index}.price`">
                <a-input v-model="project.price" placeholder="最多6位小数" :input-attrs="{ 'aria-label': `${project.name}基础单价` }" />
              </a-form-item>
            </a-grid-item>
            <a-grid-item>
              <a-form-item label="账号开通费（元）" :field="`projects.${index}.activationPrice`">
                <a-input v-model="project.activationPrice" placeholder="无需开通时留空" :input-attrs="{ 'aria-label': `${project.name}账号开通费` }" />
              </a-form-item>
            </a-grid-item>
          </a-grid>
          <a-form-item label="项目公告" :field="`projects.${index}.announcement`">
            <a-textarea v-model="project.announcement" :textarea-attrs="{ 'aria-label': `${project.name}项目公告` }" placeholder="输入该项目的公告" :max-length="2000" :auto-size="{ minRows: 3, maxRows: 6 }" />
          </a-form-item>
        </a-card>
        <a-empty v-if="!form.projects.length" description="暂无项目" />
      </a-space>
    </a-form>
    <a-space><a-button type="primary" :loading="saving" :disabled="loading || !ready" @click="save"><template #icon><IconSave /></template>保存星途配置</a-button></a-space>
  </a-space>
</template>

<script setup lang="ts">
import type { FormInstance } from '@arco-design/web-vue'
import type { Settings } from '@/apis/campus-sports/xingtu'
import { Message } from '@arco-design/web-vue'
import { IconSave, IconSync } from '@arco-design/web-vue/es/icon'
import { onMounted, reactive, ref } from 'vue'
import { getSourceProjects } from '@/apis/campus-sports/xingtu'
import http from '@/utils/http'

const FormRef = ref<FormInstance>()
const form = reactive<Settings>({ projects: [] })
const loading = ref(false)
const saving = ref(false)
const ready = ref(false)
const syncProjects = async () => {
  loading.value = true
  try {
    const res = await getSourceProjects()
    for (const project of res.data) {
      const existing = form.projects.find((p) => p.id === project.id)
      if (existing) existing.name = project.name
      else form.projects.push({ id: project.id, name: project.name, price: '', activationPrice: '', announcement: '' })
    }
    Message.success('项目已更新，原有价格已保留')
  } finally {
    loading.value = false
  }
}
const save = async () => {
  if (await FormRef.value?.validate()) return
  const invalid = form.projects.find((p) => [p.price, p.activationPrice].some((value) => value !== '' && (!/^\d{1,8}(?:\.\d{1,6})?$/.test(value) || Number(value) <= 0)))
  if (invalid) return Message.warning(`${invalid.name} 的价格须大于0，最多6位小数`)
  saving.value = true
  try {
    await http.post('/system/config/sports/save', { code: 'xingtu', config: form })
    Message.success('星途配置已保存')
  } finally {
    saving.value = false
  }
}
onMounted(async () => {
  loading.value = true
  try {
    const res = await http.get<Record<string, Settings>>('/system/config/sports')
    form.projects = (res.data.xingtu?.projects || []).map((project) => ({ ...project, announcement: project.announcement || '' }))
    ready.value = true
  } finally {
    loading.value = false
  }
})
</script>
