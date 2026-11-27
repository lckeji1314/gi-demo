<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <header class="yy-header">
      <h2 class="yy-title">段落润色</h2>
      <p class="yy-subtitle">AI 智能润色论文段落，按你的指令调整学术措辞、逻辑连贯与表达规范。</p>
    </header>

    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">待润色原文</h3>
      </div>
      <a-textarea
        v-model="paraForm.content"
        :auto-size="{ minRows: 6, maxRows: 10 }"
        placeholder="在此粘贴需要修饰的论文段落..."
      />
    </section>

    <section class="yy-section">
      <div class="yy-section-head">
        <h3 class="yy-section-title">修改指令</h3>
      </div>
      <a-textarea
        v-model="paraForm.yijian"
        :auto-size="{ minRows: 2, maxRows: 4 }"
        placeholder="例如：请使用更严谨的学术词汇，增强句子的逻辑连贯性..."
      />
    </section>

    <section class="yy-section">
      <div class="yy-costbar">
        <div class="yy-cost">
          <span class="yy-cost-label">计费字数 {{ paraWordCount }} 字 · 预估</span>
          <span class="yy-cost-amount">¥{{ ((paraWordCount / 1000) * basePrice).toFixed(2) }}</span>
        </div>
        <a-button
          type="primary"
          size="large"
          class="yy-submit"
          :loading="paraLoading"
          :disabled="paraWordCount < 50"
          @click="submitParaEdit"
        >
          <template #icon><IconHighlight /></template>开始润色
        </a-button>
      </div>
      <p v-if="paraWordCount > 0 && paraWordCount < 50" class="yy-meta-hint">至少需要 50 字</p>
    </section>

    <Transition name="yy-reveal">
      <section v-if="paraResultShow" class="yy-section">
        <div class="yy-section-head">
          <h3 class="yy-section-title">
            <IconCheckCircleFill v-if="!paraLoading && !paraError" class="yy-ok-icon" />
            <IconLoading v-else-if="paraLoading" spin />
            生成结果
          </h3>
          <a-button size="small" :disabled="!paraResult" @click="copyText(paraResult)">
            <template #icon><IconCopy /></template>复制
          </a-button>
        </div>
        <div class="yy-result" :role="paraError && !paraResult ? 'alert' : undefined">{{ paraResult || paraError || paraStatus }}</div>
        <p v-if="paraError && paraResult" role="alert">{{ paraError }}</p>
      </section>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import {
  IconCheckCircleFill,
  IconCopy,
  IconHighlight,
  IconLoading
} from '@arco-design/web-vue/es/icon'
import { computed, reactive, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import { fetchWithAuth, http } from '@/utils/http'
import { readZhiwenTextStream } from '../textStream'

defineOptions({ name: 'ZhiwenParaEditModule' })

const props = defineProps<{
  paperPrices: { basePrice: number, [key: string]: number }
}>()

const { isMobile } = useDevice()
const basePrice = computed(() => props.paperPrices.basePrice)

const paraForm = reactive({ content: '', yijian: '' })
const paraWordCount = ref(0)
watch(() => paraForm.content, (val) => {
  paraWordCount.value = val?.length || 0
})

const paraError = ref('')
const paraResult = ref('')
const paraStatus = ref('')
const paraResultShow = ref(false)
const paraLoading = ref(false)

async function submitParaEdit() {
  paraLoading.value = true
  paraResultShow.value = true
  paraResult.value = ''
  paraError.value = ''
  paraStatus.value = '正自动润色优化...'
  try {
    // 同上：绝对地址只在开发环境出现，拼上去会把凭据发到第三方源，统一走相对前缀。
    const baseURL = http.defaults?.baseURL || '/api'
    const response = await fetchWithAuth(`${baseURL.replace(/\/$/, '')}/paper/para-edit`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(paraForm)
    })
    const message = await readZhiwenTextStream(response, (chunk) => {
      paraResult.value += chunk
    }, (status) => {
      paraStatus.value = status
    }, {
      onPaperOrder: ({ id }) => {
        paraStatus.value = `订单已创建（订单号 ${id}）`
      }
    })
    paraStatus.value = message || '操作完成'
  } catch (error: unknown) {
    paraError.value = error instanceof Error ? error.message : '文本处理失败，请在订单列表查看'
    paraStatus.value = ''
    Message.error(paraError.value)
  } finally {
    paraLoading.value = false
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

.yy-meta-hint {
  margin: 0;
  color: var(--color-text-3);
}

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

.yy-reveal-enter-active {
  transition: opacity 0.25s ease-out, transform 0.25s ease-out;
}

.yy-reveal-enter-from {
  opacity: 0;
  transform: translateY(8px);
}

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
  .yy-reveal-enter-active {
    transition: none;
  }

  .yy-reveal-enter-from {
    opacity: 1;
    transform: none;
  }
}
</style>
