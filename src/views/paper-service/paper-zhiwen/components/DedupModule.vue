<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <!-- 模块标题 -->
    <header class="yy-header">
      <h2 class="yy-title">智能降重</h2>
      <p class="yy-subtitle">智能论文降重与消除 AIGC 痕迹，支持 Word 全文处理与文本段落即时重写。</p>
    </header>

    <!-- 模式切换 -->
    <section class="yy-section">
      <a-radio-group v-model="dedupType" type="button">
        <a-radio :value="1">Word 文件模式</a-radio>
        <a-radio :value="2">文本段落模式</a-radio>
      </a-radio-group>
    </section>

    <!-- Word 文件模式 -->
    <template v-if="dedupType === 1">
      <section class="yy-section">
        <a-upload
          v-if="dedupFile.wordCount <= 0"
          draggable
          accept=".docx"
          :limit="1"
          :custom-request="customDedupUpload"
          :show-file-list="false"
          class="yy-upload"
        >
          <template #upload-button>
            <div class="yy-dropzone">
              <IconUpload :size="28" class="yy-dropzone-icon" />
              <div class="yy-dropzone-title">点击或拖拽文件到此处上传</div>
              <div class="yy-dropzone-tip">仅支持 DOCX 格式文档</div>
              <a-button type="primary">选择文件</a-button>
            </div>
          </template>
        </a-upload>

        <template v-else>
          <div class="yy-file-card">
            <div class="yy-file-head">
              <div class="yy-file-info">
                <div class="yy-file-icon"><IconFile :size="20" /></div>
                <div class="yy-file-meta">
                  <div class="yy-file-name">{{ dedupFile.name }}</div>
                  <a-tag color="green" size="small">解析成功</a-tag>
                </div>
              </div>
              <a-button type="text" @click="resetDedupFile">
                <template #icon><IconClose /></template>
              </a-button>
            </div>
            <div class="yy-file-stats">
              <div class="yy-file-stat">
                <div class="yy-file-stat-label">字数</div>
                <div class="yy-file-stat-value">{{ dedupFile.wordCount.toLocaleString() }}</div>
              </div>
            </div>
          </div>

          <div class="yy-field-row">
            <span class="yy-field-label">核心降重处理</span>
            <a-switch v-model="dedupFile.jiangchong" :checked-value="1" :unchecked-value="0" />
            <span class="yy-field-hint">费率 ¥{{ basePrice }} / 千字</span>
          </div>
          <div class="yy-field-row">
            <span class="yy-field-label">消除 AIGC 机器痕迹</span>
            <a-switch v-model="dedupFile.aigc" :checked-value="1" :unchecked-value="0" />
            <span class="yy-field-hint">费率 ¥{{ basePrice }} / 千字</span>
          </div>
        </template>
      </section>

      <section v-if="dedupFile.wordCount > 0" class="yy-section">
        <div class="yy-costbar">
          <div class="yy-cost">
            <span class="yy-cost-label">预估费用</span>
            <span class="yy-cost-amount">¥{{ fileDedupPrice.toFixed(2) }}</span>
          </div>
          <a-button
            type="primary"
            size="large"
            class="yy-submit"
            :loading="dedupLoading"
            :disabled="!dedupFile.jiangchong && !dedupFile.aigc"
            @click="submitFileDedup"
          >
            <template #icon><IconSend /></template>提交处理
          </a-button>
        </div>
      </section>
    </template>

    <!-- 文本段落模式 -->
    <template v-else>
      <section class="yy-section">
        <a-textarea
          v-model="dedupTextForm.content"
          :auto-size="{ minRows: 8, maxRows: 14 }"
          placeholder="请粘贴需要处理的内容，系统将自动进行深度重写分析..."
        />
        <div class="yy-input-meta">
          <span class="yy-meta-hint">当前录入 {{ dedupTextCount }} 字</span>
          <a-space>
            <a-button
              type="outline"
              :disabled="dedupTextCount === 0"
              :loading="dedupLoading"
              @click="submitTextDedup('/paper/dedup/text-rewrite')"
            >
              <template #icon><IconScissor /></template>降低重复率
            </a-button>
            <a-button
              status="success"
              type="primary"
              :disabled="dedupTextCount === 0"
              :loading="dedupLoading"
              @click="submitTextDedup('/paper/dedup/text-aigc')"
            >
              <template #icon><IconEraser /></template>消除 AIGC
            </a-button>
          </a-space>
        </div>
      </section>

      <Transition name="yy-reveal">
        <section v-if="dedupResultShow" class="yy-section">
          <div class="yy-section-head">
            <h3 class="yy-section-title">
              <IconCheckCircleFill v-if="!dedupLoading && !dedupError" class="yy-ok-icon" />
              <IconLoading v-else-if="dedupLoading" spin />
              处理结果
            </h3>
            <a-button size="small" :disabled="!dedupResult" @click="copyText(dedupResult)">
              <template #icon><IconCopy /></template>复制
            </a-button>
          </div>
          <div class="yy-result" :role="dedupError && !dedupResult ? 'alert' : undefined">{{ dedupResult || dedupError || dedupStatus }}</div>
          <p v-if="dedupError && dedupResult" role="alert">{{ dedupError }}</p>
        </section>
      </Transition>
    </template>
  </div>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import {
  IconCheckCircleFill,
  IconClose,
  IconCopy,
  IconEraser,
  IconFile,
  IconLoading,
  IconScissor,
  IconSend,
  IconUpload
} from '@arco-design/web-vue/es/icon'
import { computed, reactive, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import { fetchWithAuth, http } from '@/utils/http'
import { readZhiwenTextStream } from '../textStream'

defineOptions({ name: 'ZhiwenDedupModule' })

const props = defineProps<{
  paperPrices: {
    basePrice: number
    dedupPrice: number
    aigcRatePrice: number
    [key: string]: number
  }
}>()

const { isMobile } = useDevice()

const basePrice = computed(() => props.paperPrices.basePrice)
const dedupPrice = computed(() => props.paperPrices.dedupPrice)
const aigcRatePrice = computed(() => props.paperPrices.aigcRatePrice)

const dedupType = ref<number>(1)
const dedupLoading = ref(false)

// 文件模式
const dedupFile = reactive({ file: null as File | null, name: '', wordCount: 0, jiangchong: 0, aigc: 0 })

const fileDedupPrice = computed(() =>
  (Number(dedupFile.wordCount) / 1000)
  * ((dedupFile.jiangchong ? dedupPrice.value : 0) + (dedupFile.aigc ? aigcRatePrice.value : 0))
)

function resetDedupFile() {
  dedupFile.file = null
  dedupFile.name = ''
  dedupFile.wordCount = 0
  dedupFile.jiangchong = 0
  dedupFile.aigc = 0
}

const customDedupUpload = (async (option: any) => {
  const { fileItem, onSuccess, onError } = option
  const fd = new FormData()
  fd.append('file', fileItem.file)
  try {
    const res: any = await http.post('/paper/dedup/count-words', fd, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 5 * 60 * 1000 // docx 解析较慢，放宽到 5 分钟
    })
    dedupFile.file = fileItem.file
    dedupFile.name = fileItem.file.name
    dedupFile.wordCount = typeof res.data === 'number' ? res.data : Number(res.data) || 0
    onSuccess(res)
  } catch (e: unknown) {
    onError(e as Error)
  }
}) as any

const submitFileDedup = async () => {
  const fd = new FormData()
  fd.append('file', dedupFile.file!)
  fd.append('wordCount', String(dedupFile.wordCount))
  fd.append('jiangchong', String(dedupFile.jiangchong))
  fd.append('aigc', String(dedupFile.aigc))
  dedupLoading.value = true
  try {
    await http.post('/paper/dedup/file', fd, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 5 * 60 * 1000 // 文件降重上游耗时长，放宽到 5 分钟
    })
    Message.success('提交后台处理成功')
    resetDedupFile()
  } finally {
    dedupLoading.value = false
  }
}

// 文本模式
const dedupTextForm = reactive({ content: '' })
const dedupTextCount = ref(0)
watch(() => dedupTextForm.content, (val) => {
  dedupTextCount.value = val?.length || 0
})

const dedupError = ref('')
const dedupResult = ref('')
const dedupStatus = ref('')
const dedupResultShow = ref(false)

async function submitTextDedup(apiUrl: string) {
  dedupLoading.value = true
  dedupResultShow.value = true
  dedupResult.value = ''
  dedupError.value = ''
  dedupStatus.value = 'AI模型重构中...'
  try {
    // 只用 axios 的相对前缀：开发环境 VITE_API_BASE_URL 是源台绝对地址，
    // 拼上去会带着 Cookie + Bearer 请求第三方源；相对路径交给 Vite/Nginx 代理。
    // 注意：http.defaults.baseURL 由 VITE_API_PREFIX 提供，三套 .env 都非空，中间这级已删除。
    const baseURL = http.defaults?.baseURL || '/api'
    const response = await fetchWithAuth(baseURL.replace(/\/$/, '') + apiUrl, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(dedupTextForm)
    })
    const message = await readZhiwenTextStream(response, (chunk) => {
      dedupResult.value += chunk
    }, (status) => {
      dedupStatus.value = status
    }, {
      onPaperOrder: ({ id, mapping_pending }) => {
        dedupStatus.value = mapping_pending
          ? `订单已创建（订单号 ${id}），正在同步源台单号...`
          : `订单已创建（订单号 ${id}）`
      }
    })
    dedupStatus.value = message || '分析重构完毕'
  } catch (error: unknown) {
    dedupError.value = error instanceof Error ? error.message : '文本处理失败，请在订单列表查看'
    dedupStatus.value = ''
    Message.error(dedupError.value)
  } finally {
    dedupLoading.value = false
  }
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    Message.success('复制成功')
  } catch {
    Message.error('复制失败')
  }
}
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

.yy-ok-icon {
  color: rgb(var(--success-6));
}

/* 字段行 */
.yy-field-row {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  padding: 12px 16px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-field-label {
  font-weight: 500;
  color: var(--color-text-1);
}

.yy-field-hint {
  margin-left: auto;
  color: var(--color-text-3);
}

/* 上传 */
.yy-upload :deep(.arco-upload) {
  width: 100%;
}

.yy-upload :deep(.arco-upload-list) {
  display: none;
}

.yy-dropzone {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
  padding: 32px 16px;
  text-align: center;
  background: var(--color-fill-1);
  border: 1px dashed var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.15s ease-out, background-color 0.15s ease-out;

  &:hover {
    background: var(--color-fill-2);
    border-color: rgb(var(--primary-5));
  }
}

.yy-dropzone-icon {
  color: rgb(var(--primary-6));
}

.yy-dropzone-title {
  font-weight: 600;
  color: var(--color-text-1);
}

.yy-dropzone-tip {
  margin-bottom: 4px;
  color: var(--color-text-3);
}

/* 文件卡片 */
.yy-file-card {
  padding: 16px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-file-head {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-file-info {
  display: flex;
  gap: 12px;
  align-items: center;
  min-width: 0;
}

.yy-file-icon {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  color: rgb(var(--primary-6));
  background: var(--color-fill-2);
  border-radius: 8px;
}

.yy-file-name {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 500;
  color: var(--color-text-1);
  white-space: nowrap;
}

.yy-file-stats {
  display: flex;
  gap: 32px;
  padding-top: 12px;
  margin-top: 12px;
  border-top: 1px solid var(--color-border-1);
}

.yy-file-stat-label {
  margin-bottom: 4px;
  color: var(--color-text-3);
}

.yy-file-stat-value {
  font-size: 1rem;
  font-weight: 600;
  color: var(--color-text-1);
}

/* 输入区 */
.yy-input-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.yy-meta-hint {
  color: var(--color-text-3);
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

/* 结果 */
.yy-result {
  max-height: 400px;
  padding: 20px;
  overflow-y: auto;
  line-height: 1.7;
  color: var(--color-text-1);
  overflow-wrap: break-word;
  white-space: pre-wrap;
  background: var(--color-fill-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

/* 揭示动画 */
.yy-reveal-enter-active {
  transition: opacity 0.25s ease-out, transform 0.25s ease-out;
}

.yy-reveal-enter-from {
  opacity: 0;
  transform: translateY(8px);
}

/* 响应式 */
.yy-module.is-mobile {
  gap: 20px;

  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }
}

@media (width <= 768px) {
  .yy-costbar {
    flex-direction: column;
    align-items: stretch;
  }

  .yy-submit {
    width: 100%;
  }
}

@media (prefers-reduced-motion: reduce) {
  .yy-dropzone,
  .yy-reveal-enter-active {
    transition: none;
  }

  .yy-reveal-enter-from {
    opacity: 1;
    transform: none;
  }
}
</style>
