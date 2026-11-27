<template>
  <div class="cop-config-container">
    <a-card title="COP打卡项目全局配置" :bordered="false" class="general-card">
      <a-tabs v-model:active-key="activeTab" v-mobile-tabs class="gi-mobile-tabs" type="rounded" size="large">
        <a-tab-pane key="global" title="全局公告">
          <a-form :model="globalFormModel" class="responsive-form" layout="vertical">
            <a-form-item label="公告内容 (选填)">
              <a-textarea
                v-model="globalFormModel.announcement"
                placeholder="请输入公告内容，留空则不显示"
                :auto-size="{ minRows: 4, maxRows: 8 }"
                allow-clear
              />
            </a-form-item>
            <a-form-item>
              <a-button type="primary" size="large" :loading="savingAnnouncement" class="full-width-btn" @click="handleSaveAnnouncement">
                <template #icon><IconSave /></template>
                保存公告
              </a-button>
            </a-form-item>
          </a-form>
        </a-tab-pane>

        <a-tab-pane key="connection" title="对接设置">
          <a-form :model="connectionForm" class="responsive-form" layout="vertical">
            <a-form-item label="删除未到期订单时退款">
              <a-switch v-model="connectionForm.deleteRefund" />
            </a-form-item>
            <a-form-item label="泰山对接地址">
              <a-textarea
                v-model="connectionForm.upstreamUrls"
                placeholder="每行填写一个完整地址；留空时使用货源配置中的地址"
                :auto-size="{ minRows: 4, maxRows: 10 }"
                allow-clear
              />
            </a-form-item>
            <a-form-item>
              <a-button type="primary" size="large" :loading="savingConnection" class="full-width-btn" @click="handleSaveConnection">
                <template #icon><IconSave /></template>
                保存对接设置
              </a-button>
            </a-form-item>
          </a-form>
        </a-tab-pane>

        <a-tab-pane v-for="app in appList" :key="app.code" :title="app.name">
          <a-form :model="formData[app.code]" class="responsive-form" layout="vertical">
            <a-form-item label="基础价格 (元/天)" field="basePrice">
              <a-input-number
                v-model="formData[app.code].basePrice"
                placeholder="请输入基础价格"
                :min="0"
                :precision="2"
                class="full-width-input"
              />
            </a-form-item>

            <a-form-item>
              <a-button type="primary" size="large" :loading="savingPrice" class="full-width-btn" @click="handleSavePrice(app.code)">
                <template #icon><IconSave /></template>
                保存 [{{ app.name }}] 价格
              </a-button>
            </a-form-item>
          </a-form>
        </a-tab-pane>
      </a-tabs>
    </a-card>
  </div>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { IconSave } from '@arco-design/web-vue/es/icon'
import { onMounted, reactive, ref } from 'vue'
import http from '@/utils/http'

defineOptions({ name: 'SystemCopConfig' })

// 定义平台列表 - 写死在代码中不可修改
const appList = [
  { code: 'zxjy', name: '职校家园' },
  { code: 'qzt', name: '黔职通' },
  { code: 'gxy', name: '工学云' },
  { code: 'xyb', name: '校友帮' },
  { code: 'xxy', name: '习迅云&宁夏' },
  { code: 'xxt', name: '学习通' },
  { code: 'hzj', name: '慧职教' },
  { code: 'gxzy', name: '广西职业' },
  { code: 'jxzhjy', name: '江西智慧教育' },
  { code: 'cxy', name: '成学云' },
  { code: 'bx', name: '博行' }
]

const activeTab = ref('global')
const savingPrice = ref(false)
const savingAnnouncement = ref(false)
const savingConnection = ref(false)

interface AppConfig {
  basePrice?: number | undefined
}

const formData = reactive<Record<string, AppConfig>>({})
const globalAnnouncement = ref('')
const globalFormModel = reactive({ announcement: '' })
const connectionForm = reactive({
  deleteRefund: true,
  upstreamUrls: ''
})

// 初始化数据结构
appList.forEach((app) => {
  formData[app.code] = {
    basePrice: undefined
  }
})

// 加载数据
async function loadData() {
  try {
    const res: any = await http.get('/system/config/cop')
    globalAnnouncement.value = res.data.announcement || ''
    globalFormModel.announcement = globalAnnouncement.value
    connectionForm.deleteRefund = res.data.deleteRefund !== false
    connectionForm.upstreamUrls = Array.isArray(res.data.upstreamUrls) ? res.data.upstreamUrls.join('\n') : ''
    // 合并已有价格配置
    Object.keys(res.data.configs || {}).forEach((key) => {
      if (formData[key]) {
        formData[key] = { ...formData[key], ...res.data.configs[key] }
      }
    })
  } catch {
  }
}

// 保存价格
async function handleSavePrice(code: string) {
  savingPrice.value = true
  try {
    const res: any = await http.post('/system/config/cop/save', {
      platform: code,
      basePrice: formData[code].basePrice
    })
    Message.success(res.msg || '保存成功')
  } catch {
  } finally {
    savingPrice.value = false
  }
}

// 保存公告
async function handleSaveAnnouncement() {
  savingAnnouncement.value = true
  try {
    globalAnnouncement.value = globalFormModel.announcement
    const res: any = await http.post('/system/config/cop/save', {
      announcement: globalAnnouncement.value
    })
    Message.success(res.msg || '保存成功')
  } catch {
  } finally {
    savingAnnouncement.value = false
  }
}

async function handleSaveConnection() {
  savingConnection.value = true
  try {
    const upstreamUrls = connectionForm.upstreamUrls
      .split(/[\r\n,;；]+/)
      .map((item) => item.trim())
      .filter(Boolean)
    const res: any = await http.post('/system/config/cop/save', {
      deleteRefund: connectionForm.deleteRefund,
      upstreamUrls
    })
    Message.success(res.message || res.msg || '保存成功')
  } finally {
    savingConnection.value = false
  }
}

onMounted(() => {
  loadData()
})
</script>

<style lang="scss" scoped>
.cop-config-container {
  padding: 16px;
}

.general-card {
  border-radius: 8px;
}

.responsive-form {
  max-width: 600px;
}

.full-width-input {
  width: 100%;
}

.full-width-btn {
  width: 100%;
  margin-top: 16px;
}
</style>
