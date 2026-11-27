<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <header class="yy-header">
      <h2 class="yy-title">论文下单</h2>
      <p class="yy-subtitle">填写论文规格与要求，AI 智能规划大纲，一键提交定制创作。</p>
    </header>

    <!-- 费用 + 提交 -->
    <section class="yy-section">
      <div class="yy-costbar">
        <div class="yy-cost">
          <span class="yy-cost-label">预估总费用</span>
          <span class="yy-cost-amount">¥{{ orderPrice.toFixed(2) }}</span>
        </div>
        <a-button type="primary" size="large" class="yy-submit" :loading="orderLoading" :disabled="outlineLoading" :title="outlineLoading ? '大纲生成中，完成后可下单' : undefined" @click="submitOrder">
          <template #icon><IconSend /></template>立即下单
        </a-button>
      </div>
    </section>

    <div class="yy-grid">
      <!-- 左列：表单 -->
      <div class="yy-col">
        <a-form :model="orderForm" layout="vertical" size="large">
          <a-form-item label="商品字数规格" required>
            <a-select v-model="orderForm.shopcode" placeholder="请选择需要的字数" @change="calcOrderPrice">
              <a-option value="6000">标准版论文 6000 字</a-option>
              <a-option value="8000">进阶版论文 8000 字</a-option>
              <a-option value="10000">深度版论文 10000 字</a-option>
              <a-option value="12000">专业版论文 12000 字</a-option>
              <a-option value="15000">硕博级论文 15000 字</a-option>
            </a-select>
          </a-form-item>

          <a-form-item label="论文标题" required>
            <a-input-search
              v-model="orderForm.title"
              placeholder="请输入完整标题..."
              button-text="AI 辅助起题"
              search-button
              @search="visibleGenerateTitle = true"
            />
          </a-form-item>

          <a-row :gutter="16">
            <a-col :xs="24" :sm="12">
              <a-form-item label="作者姓名 (选填)">
                <a-input v-model="orderForm.studentName" placeholder="署名用" />
              </a-form-item>
            </a-col>
            <a-col :xs="24" :sm="12">
              <a-form-item label="所属专业 (选填)">
                <a-input v-model="orderForm.major" placeholder="提升术语准确度" />
              </a-form-item>
            </a-col>
          </a-row>

          <a-form-item label="具体要求 (选填)">
            <a-textarea v-model="orderForm.requires" :auto-size="{ minRows: 3, maxRows: 5 }" placeholder="描述具体方向、核心论点、格式要求等..." />
          </a-form-item>

          <a-divider orientation="left">增值配套服务</a-divider>

          <div class="yy-field-row">
            <div class="yy-field-main">
              <div class="yy-field-label">生成专属任务书</div>
              <div class="yy-field-price">+ ¥{{ paperPrices.rwsPrice }} / 份</div>
            </div>
            <a-switch v-model="orderForm.rws" :checked-value="1" :unchecked-value="0" @change="calcOrderPrice" />
          </div>
          <div class="yy-field-row">
            <div class="yy-field-main">
              <div class="yy-field-label">配套开题报告</div>
              <div class="yy-field-price">+ ¥{{ paperPrices.ktbgPrice }} / 份</div>
            </div>
            <a-switch v-model="orderForm.ktbg" :checked-value="1" :unchecked-value="0" @change="calcOrderPrice" />
          </div>
          <div class="yy-field-row">
            <div class="yy-field-main">
              <div class="yy-field-label">强效降重与去 AIGC 痕迹</div>
              <div class="yy-field-price">+ ¥{{ paperPrices.jcPrice }} / 服务包</div>
            </div>
            <a-switch v-model="orderForm.jiangchong" :checked-value="1" :unchecked-value="0" @change="calcOrderPrice" />
          </div>

          <a-divider orientation="left">
            <a-space>
              <span>自定义排版模板</span>
              <a-button type="text" size="mini" @click="visibleTemplate = true">管理模板库</a-button>
            </a-space>
          </a-divider>

          <button type="button" class="yy-template-card" @click="visibleTemplate = true">
            <a-space>
              <IconFile />
              <span>{{ currentTemplateTitle || '使用系统默认标准排版 (免费)' }}</span>
            </a-space>
            <IconRight />
          </button>
        </a-form>
      </div>

      <!-- 右列：大纲 -->
      <div class="yy-col">
        <div class="yy-section-head">
          <h3 class="yy-section-title">
            <IconMindMapping />智能大纲规划
          </h3>
          <a-button type="primary" size="small" :loading="outlineLoading" @click="generateOutline">
            生成 / 刷新大纲
          </a-button>
        </div>

        <div class="yy-outline">
          <a-empty v-if="!outlineList.length" description="请先填写标题，然后点击上方生成按钮" />
          <div v-else class="yy-chapters">
            <div v-for="(chapter, idx) in outlineList" :key="idx" class="yy-chapter">
              <div class="yy-chapter-head">
                <a-tag color="arcoblue">第{{ Number(idx) + 1 }}章</a-tag>
                <a-input v-model="chapter.chapter_title" size="small" class="yy-chapter-title" />
              </div>
              <a-textarea v-model="chapter.chapter_desc" :auto-size="{ minRows: 1 }" size="small" />
              <template v-if="chapter.sections?.length">
                <div class="yy-section-label">章节内容</div>
                <div v-for="(sec, sIdx) in chapter.sections" :key="sIdx" class="yy-subsection">
                  <a-tag size="small">{{ Number(idx) + 1 }}.{{ Number(sIdx) + 1 }}</a-tag>
                  <a-input v-model="sec.section_title" size="small" class="yy-flex-1" />
                </div>
              </template>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 流程内弹窗 -->
    <GenerateTitleModal v-model:visible="visibleGenerateTitle" @select="onTitleSelected" />
    <TemplateModal v-model:visible="visibleTemplate" @select="onTemplateSelected" />
  </div>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import {
  IconFile,
  IconMindMapping,
  IconRight,
  IconSend
} from '@arco-design/web-vue/es/icon'
import { defineAsyncComponent, onBeforeUnmount, reactive, ref } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

defineOptions({ name: 'ZhiwenOrderCreateModule' })

const GenerateTitleModal = defineAsyncComponent(() => import('./GenerateTitleModal.vue'))
const TemplateModal = defineAsyncComponent(() => import('./TemplateModal.vue'))

const props = defineProps<{
  paperPrices: {
    paper6000: number
    paper8000: number
    paper10000: number
    paper12000: number
    paper15000: number
    rwsPrice: number
    ktbgPrice: number
    jcPrice: number
    [key: string]: number
  }
}>()

const { isMobile } = useDevice()

const orderForm = reactive({
  shopcode: '',
  title: '',
  studentName: '',
  major: '',
  requires: '',
  format: '',
  rws: 0,
  ktbg: 0,
  jiangchong: 0
})

const orderPrice = ref(0)
const orderLoading = ref(false)

// 弹窗 + 模板/标题桥接
const visibleGenerateTitle = ref(false)
const visibleTemplate = ref(false)
const currentTemplateTitle = ref('')

function onTitleSelected(title: string) {
  orderForm.title = title
}
function onTemplateSelected(template: { name: string, formatSettings: string }) {
  currentTemplateTitle.value = template.name
  orderForm.format = template.formatSettings
}

// 大纲
const outlineList = ref<any[]>([])
const outlineLoading = ref(false)
// 轮询句柄用 ReturnType<typeof setTimeout>，与 PptModule 一致：setInterval 的返回值类型在
// TS 里不能赋 null，改成 setTimeout 后才是可清空的合法类型。
let outlineTimer: ReturnType<typeof setTimeout> | null = null

function calcOrderPrice() {
  let p = 0
  const priceMap: Record<string, number> = {
    6000: props.paperPrices.paper6000,
    8000: props.paperPrices.paper8000,
    10000: props.paperPrices.paper10000,
    12000: props.paperPrices.paper12000,
    15000: props.paperPrices.paper15000
  }
  if (orderForm.shopcode && priceMap[orderForm.shopcode]) p += priceMap[orderForm.shopcode]
  if (orderForm.rws) p += props.paperPrices.rwsPrice
  if (orderForm.ktbg) p += props.paperPrices.ktbgPrice
  if (orderForm.jiangchong) p += props.paperPrices.jcPrice
  orderPrice.value = p
}

// 是否为可直接用于轮询的订单/任务标识：纯数字 / 32 位十六进制 / 带连字符 UUID
function looksLikeOutlineTaskId(value: string): boolean {
  const text = value.trim()
  if (!text) return false
  if (/^\d+$/.test(text)) return true
  if (/^[0-9a-fA-F]{32}$/.test(text)) return true
  return /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/.test(text)
}

// 优先取结构化字段，最后才退回到 envelope 的 message。
function pickOutlineOrderId(res: any): string {
  const data = res?.data
  if (typeof data === 'string' && data.trim()) return data.trim()
  for (const field of ['orderId', 'taskId', 'outlineId', 'id']) {
    const value = data?.[field]
    if (typeof value === 'string' && value.trim()) return value.trim()
    if (typeof value === 'number' && Number.isFinite(value)) return String(value)
  }
  const message = typeof res?.message === 'string' ? res.message.trim() : ''
  if (message && looksLikeOutlineTaskId(message)) return message
  return ''
}

const OUTLINE_POLL_INTERVAL = 3000
const OUTLINE_POLL_MAX_TICKS = 120

function finishOutline(timeoutMessage?: string) {
  if (outlineTimer) {
    clearTimeout(outlineTimer)
    outlineTimer = null
  }
  outlineLoading.value = false
  if (timeoutMessage) Message.error(timeoutMessage)
}

function pollOutline(orderId: string, attempt: number) {
  const tick = async () => {
    let lastError = ''
    try {
      const statusRes: any = await http.get('/paper/outline/status', { orderId })
      if (statusRes.message !== 'processing') {
        const chapters = statusRes.data?.chapters
        if (Array.isArray(chapters) && chapters.length) {
          outlineList.value = chapters
          Message.success('大纲生成完毕')
        } else {
          // 终态但没有章节：原来是静默结束，用户看不出发生了什么。
          // 注意：后端失败时 axios 拦截器已 toast，这里只在“成功但无章节”时提示。
          Message.warning('大纲未生成，请在订单列表查看')
        }
        finishOutline()
        return
      }
    } catch (e: unknown) {
      lastError = e instanceof Error ? e.message : ''
    }
    if (attempt + 1 >= OUTLINE_POLL_MAX_TICKS) {
      finishOutline(lastError || '大纲生成超时，请稍后在订单列表查看')
      return
    }
    outlineTimer = setTimeout(() => pollOutline(orderId, attempt + 1), OUTLINE_POLL_INTERVAL)
  }
  tick()
}

async function generateOutline() {
  if (!orderForm.title || !orderForm.shopcode) {
    return Message.warning('基础信息未完成')
  }
  outlineLoading.value = true
  outlineList.value = []

  try {
    const res: any = await http.post('/paper/outline/generate', {
      title: orderForm.title,
      wordCount: orderForm.shopcode,
      customRequirements: orderForm.requires
    })

    const orderId = pickOutlineOrderId(res)
    if (!orderId) {
      outlineLoading.value = false
      return Message.error('未获取到大纲生成任务的单号')
    }

    if (outlineTimer) clearTimeout(outlineTimer)
    pollOutline(orderId, 0)
  } catch {
    outlineLoading.value = false
  }
}

async function submitOrder() {
  if (orderLoading.value) return
  if (outlineLoading.value) {
    return Message.warning('大纲正在生成，请完成后再提交订单')
  }
  if (!orderForm.title || !orderForm.shopcode) {
    return Message.error('带星号字段必填')
  }
  orderLoading.value = true
  try {
    await http.post('/paper/orders', {
      ...orderForm,
      tigang: outlineList.value.length ? JSON.stringify({ chapters: outlineList.value }) : ''
    })
    Message.success('下单成功，系统正为您极速创作')
    // 重置
    Object.assign(orderForm, { shopcode: '', title: '', studentName: '', major: '', requires: '', format: '', rws: 0, ktbg: 0, jiangchong: 0 })
    currentTemplateTitle.value = ''
    outlineList.value = []
    calcOrderPrice()
  } finally {
    orderLoading.value = false
  }
}

onBeforeUnmount(() => {
  if (outlineTimer) {
    clearTimeout(outlineTimer)
    outlineTimer = null
  }
})
</script>

<style scoped lang="scss">
.yy-module {
  display: flex;
  flex-direction: column;
  gap: 24px;
  width: 100%;
  max-width: 1100px;
  margin: 0 auto;
}

.yy-header {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.yy-title {
  margin: 0;
  font-size: 1.375rem;
  font-weight: 600;
  line-height: 1.4;
  color: var(--color-text-1);
}

.yy-subtitle {
  margin: 0;
  line-height: 1.6;
  color: var(--color-text-3);
}

.yy-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.yy-section-head {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.yy-section-title {
  display: flex;
  gap: 6px;
  align-items: center;
  margin: 0;
  font-size: 1rem;
  font-weight: 600;
  color: var(--color-text-1);
}

/* 两列网格 */
.yy-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 24px;
}

.yy-col {
  min-width: 0;
}

/* 费用条 */
.yy-costbar {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  padding: 16px 20px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 12px;
}

.yy-cost {
  display: flex;
  gap: 10px;
  align-items: baseline;
}

.yy-cost-label {
  color: var(--color-text-3);
}

.yy-cost-amount {
  font-size: 1.5rem;
  font-weight: 600;
  line-height: 1.2;
  color: rgb(var(--danger-6));
}

.yy-submit {
  min-width: 140px;
}

/* 增值服务行 */
.yy-field-row {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 12px 16px;
  margin-bottom: 12px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-field-label {
  font-weight: 500;
  color: var(--color-text-1);
}

.yy-field-price {
  margin-top: 4px;
  color: rgb(var(--danger-6));
}

/* 模板卡片 */
.yy-template-card {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  padding: 14px 16px;
  color: var(--color-text-1);
  cursor: pointer;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.15s ease-out;

  &:hover {
    border-color: rgb(var(--primary-5));
  }
}

/* 大纲 */
.yy-outline {
  min-height: 200px;
  padding: 16px;
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-chapters {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.yy-chapter {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
  background: var(--color-fill-1);
  border-radius: 8px;
}

.yy-chapter-head {
  display: flex;
  gap: 8px;
  align-items: center;
}

.yy-chapter-title {
  width: 200px;
}

.yy-section-label {
  margin-top: 4px;
  color: var(--color-text-3);
}

.yy-subsection {
  display: flex;
  gap: 8px;
  align-items: center;
}

.yy-flex-1 {
  flex: 1;
}

/* 响应式 */
.yy-module.is-mobile {
  gap: 20px;

  .yy-grid {
    grid-template-columns: 1fr;
  }

  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }
}

@media (width <= 900px) {
  .yy-grid {
    grid-template-columns: 1fr;
  }
}

@media (prefers-reduced-motion: reduce) {
  .yy-template-card {
    transition: none;
  }
}
</style>
