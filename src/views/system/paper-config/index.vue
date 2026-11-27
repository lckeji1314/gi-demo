<template>
  <div class="paper-config-container">
    <a-tabs v-mobile-tabs default-active-key="zhiwen" class="gi-mobile-tabs" type="rounded">
      <a-tab-pane key="zhiwen" title="智文论文配置">
        <a-card title="论文服务全局配置" :bordered="false" class="general-card">
      <a-form :model="formData" layout="vertical" class="responsive-form">
        <!-- 论文字数价格配置 -->
        <div class="config-section">
          <div class="section-title">论文字数价格配置</div>
          <a-grid :cols="{ xs: 1, sm: 2, md: 3 }" :col-gap="20" :row-gap="16">
            <a-grid-item>
              <a-form-item label="论文 6000 字价格 (元)">
                <a-input-number
                  v-model="formData.paper_6000_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
            <a-grid-item>
              <a-form-item label="论文 8000 字价格 (元)">
                <a-input-number
                  v-model="formData.paper_8000_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
            <a-grid-item>
              <a-form-item label="论文 10000 字价格 (元)">
                <a-input-number
                  v-model="formData.paper_10000_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
            <a-grid-item>
              <a-form-item label="论文 12000 字价格 (元)">
                <a-input-number
                  v-model="formData.paper_12000_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
            <a-grid-item>
              <a-form-item label="论文 15000 字价格 (元)">
                <a-input-number
                  v-model="formData.paper_15000_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
          </a-grid>
        </div>

        <!-- 附加服务价格配置 -->
        <div class="config-section">
          <div class="section-title">附加服务价格配置</div>
          <a-grid :cols="{ xs: 1, sm: 2, md: 3 }" :col-gap="20" :row-gap="16">
            <a-grid-item>
              <a-form-item label="任务书价格 (元)">
                <a-input-number
                  v-model="formData.task_book_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
            <a-grid-item>
              <a-form-item label="开题报告价格 (元)">
                <a-input-number
                  v-model="formData.proposal_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
            <a-grid-item>
              <a-form-item label="降低 AIGC 痕迹价格 (元)">
                <a-input-number
                  v-model="formData.reduce_aigc_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
          </a-grid>
        </div>

        <!-- 增值服务价格配置 -->
        <div class="config-section">
          <div class="section-title">增值服务价格配置 (按千字计费)</div>
          <a-grid :cols="{ xs: 1, sm: 2, md: 3 }" :col-gap="20" :row-gap="16">
            <a-grid-item>
              <a-form-item label="修改段落千字价格 (元)">
                <a-input-number
                  v-model="formData.edit_paragraph_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
            <a-grid-item>
              <a-form-item label="降重千字价格 (元)">
                <a-input-number
                  v-model="formData.reduce重复率_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
            <a-grid-item>
              <a-form-item label="降低 AIGC 率千字价格 (元)">
                <a-input-number
                  v-model="formData.reduce_aigc_rate_price"
                  placeholder="请输入价格"
                  :min="0"
                  :precision="2"
                  class="full-width-input"
                >
                  <template #prefix>￥</template>
                </a-input-number>
              </a-form-item>
            </a-grid-item>
          </a-grid>
        </div>

        <!-- 公告配置 -->
        <div class="config-section">
          <div class="section-title">公告配置</div>
          <a-form-item label="页面公告内容 (选填)">
            <a-textarea
              v-model="formData.announcement"
              placeholder="请输入页面顶部的公告内容，留空则不显示"
              :auto-size="{ minRows: 2, maxRows: 4 }"
              allow-clear
            />
          </a-form-item>
        </div>

        <!-- 保存按钮 -->
        <a-form-item>
          <a-button type="primary" size="large" :loading="saving" class="full-width-btn" @click="handleSave">
            <template #icon><IconSave /></template>
            保存论文服务配置
          </a-button>
        </a-form-item>
      </a-form>
    </a-card>
      </a-tab-pane>
      <a-tab-pane key="youyou" title="优优论文配置">
        <a-card title="优优论文服务全局配置" :bordered="false" class="general-card">
          <a-form :model="youyouForm" layout="vertical" class="responsive-form">
            <div class="config-section">
              <div class="section-title">论文与附加 (按千字 / 按份)</div>
              <a-grid :cols="{ xs: 1, sm: 2, md: 3 }" :col-gap="20" :row-gap="16">
                <a-grid-item><a-form-item label="论文每千字 (元)"><a-input-number v-model="youyouForm.paper" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="任务书每份 (元)"><a-input-number v-model="youyouForm.taskbook" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="开题报告每份 (元)"><a-input-number v-model="youyouForm.proposal" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="论文降AIGC附加 (元)"><a-input-number v-model="youyouForm.reduce_aigc" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item>
                  <a-form-item label="毕业设计每套 (元)">
                    <a-input-number
                      :model-value="youyouForm.graduation_project ?? undefined"
                      placeholder="未配置，暂不开放"
                      :min="0"
                      :precision="2"
                      allow-clear
                      class="full-width-input"
                      @update:model-value="youyouForm.graduation_project = $event ?? null"
                    >
                      <template #prefix>￥</template>
                    </a-input-number>
                  </a-form-item>
                </a-grid-item>
              </a-grid>
            </div>
            <div class="config-section">
              <div class="section-title">降重 / 润色 (按千字)</div>
              <a-grid :cols="{ xs: 1, sm: 2, md: 3 }" :col-gap="20" :row-gap="16">
                <a-grid-item><a-form-item label="文本改写每千字 (元)"><a-input-number v-model="youyouForm.rewrite_text" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="文档改写每千字 (元)"><a-input-number v-model="youyouForm.rewrite_document" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="文本润色每千字 (元)"><a-input-number v-model="youyouForm.polish_text" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="文档润色每千字 (元)"><a-input-number v-model="youyouForm.polish_document" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
              </a-grid>
            </div>
            <div class="config-section">
              <div class="section-title">实习 / 排版 / 文献 / PPT</div>
              <a-grid :cols="{ xs: 1, sm: 2, md: 3 }" :col-gap="20" :row-gap="16">
                <a-grid-item><a-form-item label="实习日志每篇 (元)"><a-input-number v-model="youyouForm.internship_log" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="实习周志每篇 (元)"><a-input-number v-model="youyouForm.internship_weekly" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="实习报告3000字 (元)"><a-input-number v-model="youyouForm.internship_report_3000" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="实习报告5000字 (元)"><a-input-number v-model="youyouForm.internship_report_5000" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="论文排版每份 (元)"><a-input-number v-model="youyouForm.format" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="文献综述每千字 (元)"><a-input-number v-model="youyouForm.literature_review" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
                <a-grid-item><a-form-item label="答辩PPT每份 (元)"><a-input-number v-model="youyouForm.ppt" :min="0" :precision="2" class="full-width-input"><template #prefix>￥</template></a-input-number></a-form-item></a-grid-item>
              </a-grid>
            </div>
            <a-form-item>
              <a-button type="primary" size="large" :loading="youyouSaving" class="full-width-btn" @click="handleSaveYouyou">
                <template #icon><IconSave /></template>
                保存优优论文配置
              </a-button>
            </a-form-item>
          </a-form>
        </a-card>
      </a-tab-pane>
    </a-tabs>
  </div>
</template>

<script setup lang="ts">
import type { YouyouConfigItem } from '@/apis/system/youyou-config'
import { Message } from '@arco-design/web-vue'
import { IconSave } from '@arco-design/web-vue/es/icon'
import { onMounted, reactive, ref } from 'vue'
import { getYouyouConfig, saveYouyouConfig } from '@/apis/system/youyou-config'
import http from '@/utils/http'

defineOptions({ name: 'SystemPaperConfig' })

// 配置项类型
interface PaperConfig {
  paper_6000_price?: number
  paper_8000_price?: number
  paper_10000_price?: number
  paper_12000_price?: number
  paper_15000_price?: number
  task_book_price?: number
  proposal_price?: number
  reduce_aigc_price?: number
  edit_paragraph_price?: number
  reduce重复率_price?: number
  reduce_aigc_rate_price?: number
  announcement?: string
}

const saving = ref(false)

// 表单数据
const formData = reactive<PaperConfig>({
  paper_6000_price: undefined,
  paper_8000_price: undefined,
  paper_10000_price: undefined,
  paper_12000_price: undefined,
  paper_15000_price: undefined,
  task_book_price: undefined,
  proposal_price: undefined,
  reduce_aigc_price: undefined,
  edit_paragraph_price: undefined,
  reduce重复率_price: undefined,
  reduce_aigc_rate_price: undefined,
  announcement: ''
})

// 加载配置数据
const loadData = async () => {
  try {
    const res = await http.get('/system/config/paper')
    if (res.data) {
      const config = typeof res.data === 'string' ? JSON.parse(res.data) : res.data
      Object.assign(formData, config)
    }
  } catch {
    console.error('加载论文配置失败')
  }
}

// 保存配置
const handleSave = async () => {
  saving.value = true
  try {
    const res = await http.post('/system/config/paper/save', {
      code: 'paper',
      config: formData
    })
    Message.success(res.message || '保存成功')
  } catch {
    console.error('保存论文配置失败')
  } finally {
    saving.value = false
  }
}

// ===== 优优论文配置 =====
const youyouSaving = ref(false)
const youyouForm = reactive<YouyouConfigItem>({
  paper: undefined,
  taskbook: undefined,
  proposal: undefined,
  reduce_aigc: undefined,
  rewrite_text: undefined,
  rewrite_document: undefined,
  polish_text: undefined,
  polish_document: undefined,
  internship_log: undefined,
  internship_weekly: undefined,
  internship_report_3000: undefined,
  internship_report_5000: undefined,
  format: undefined,
  literature_review: undefined,
  ppt: undefined,
  graduation_project: undefined
})

const loadYouyou = async () => {
  try {
    const res = await getYouyouConfig()
    if (res.data) {
      const cfg = typeof res.data === 'string' ? JSON.parse(res.data) : res.data
      Object.assign(youyouForm, cfg)
    }
  } catch {
    console.error('加载优优配置失败')
  }
}

const handleSaveYouyou = async () => {
  youyouSaving.value = true
  try {
    const res = await saveYouyouConfig({
      ...youyouForm,
      graduation_project: youyouForm.graduation_project ?? null
    })
    Message.success(res.message || '保存成功')
  } catch {
    console.error('保存优优配置失败')
  } finally {
    youyouSaving.value = false
  }
}

onMounted(() => {
  loadData()
  loadYouyou()
})
</script>

<style scoped lang="scss">
.paper-config-container {
  min-height: calc(100vh - 120px);
  padding: 16px;
  overflow-y: auto;

  .config-section {
    padding-bottom: 20px;
    margin-bottom: 24px;
    border-bottom: 1px dashed var(--color-border-3);

    &:last-of-type {
      border-bottom: none;
    }

    .section-title {
      padding-left: 12px;
      margin-bottom: 16px;
      font-size: 16px;
      font-weight: 600;
      color: var(--color-text-1);
      border-left: 3px solid rgb(var(--primary-6));
    }
  }

  .responsive-form {
    width: 100%;
    max-width: 800px;
  }

  .full-width-input {
    width: 100%;
  }

  .full-width-btn {
    width: 100%;
    max-width: 300px;
  }

  @media screen and (width <= 576px) {
    .paper-config-container {
      padding: 8px;
    }

    .full-width-btn {
      width: 100%;
      max-width: none;
    }
  }
}
</style>
