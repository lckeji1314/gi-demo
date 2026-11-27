<script setup lang="ts">
import type { GraduationDeliveryNode } from './GraduationFileTree.vue'
import type { GraduationCase, GraduationCategory } from '@/apis/paper-service/youyou-graduation'
import { IconFile, IconFolder, IconLeft, IconRight } from '@arco-design/web-vue/es/icon'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { getGraduationCase, getGraduationCaseImage } from '@/apis/paper-service/youyou-graduation'
import { useDevice } from '@/hooks'
import GraduationFileTree from './GraduationFileTree.vue'

const props = defineProps<{ visible: boolean, category: GraduationCategory }>()
const emit = defineEmits<{ 'update:visible': [value: boolean] }>()
const { isMobile } = useDevice()
const activeView = ref<'paper' | 'package'>('paper')
const caseData = ref<GraduationCase | null>(null)
const page = ref(1)
const loading = ref(false)
const imageLoading = ref(false)
const imageUrl = ref('')
const error = ref('')
let requestVersion = 0
let imageRequestVersion = 0
let controller: AbortController | undefined

const computerTree: GraduationDeliveryNode[] = [
  {
    name: 'backend',
    children: [
      { name: 'sql', children: [{ name: 'schema.sql' }, { name: 'seed.sql' }] },
      {
        name: 'src/main/java/com/library',
        children: [
          { name: 'common', children: [{ name: 'ApiResponse.java' }, { name: 'BizError.java' }, { name: 'GlobalExceptionHandler.java' }] },
          { name: 'config', children: [{ name: 'AuthInterceptor.java' }, { name: 'RedisConfig.java' }, { name: 'WebConfig.java' }] },
          { name: 'controller', children: [{ name: 'ApiController.java' }] },
          { name: 'entity', children: [{ name: 'Book.java' }, { name: 'BorrowRecord.java' }, { name: 'Category.java' }, { name: 'FineRecord.java' }, { name: 'Notice.java' }, { name: 'User.java' }] },
          { name: 'repository', children: [{ name: 'BookRepository.java' }, { name: 'BorrowRepository.java' }, { name: 'UserRepository.java' }] },
          { name: 'service', children: [{ name: 'LibraryService.java' }, { name: 'TokenService.java' }] },
          { name: 'Application.java' }
        ]
      },
      { name: 'src/main/resources', children: [{ name: 'application.yml' }] },
      { name: 'pom.xml' }
    ]
  },
  {
    name: 'frontend',
    children: [
      { name: 'css', children: [{ name: 'style.css' }] },
      { name: 'js', children: [{ name: 'api.js' }, { name: 'app.js' }, { name: 'charts.js' }, { name: 'ui.js' }] },
      { name: 'vendor', children: [{ name: 'vue.global.prod.js' }] },
      { name: 'index.html' },
      { name: 'login.html' },
      { name: 'book_list.html' },
      { name: 'my_borrow.html' },
      { name: 'admin_book.html' }
    ]
  },
  { name: 'README.md' }
]

const empiricalTree: GraduationDeliveryNode[] = [
  { name: 'data', children: [{ name: 'raw_export.csv' }, { name: 'clean_data.csv' }, { name: 'survey_data.sav' }, { name: 'variable_dictionary.csv' }, { name: 'design.json' }] },
  { name: 'scripts', children: [{ name: '01_clean_data.py' }, { name: '02_measurement_analysis.py' }, { name: '03_model_analysis.py' }, { name: '04_figures.py' }, { name: 'common.py' }, { name: 'spss_syntax.sps' }] },
  {
    name: 'results',
    children: [
      { name: '样本特征分布表.csv' },
      { name: '描述性统计表.csv' },
      { name: '信度分析表.csv' },
      { name: 'KMO与Bartlett检验表.csv' },
      { name: '相关系数矩阵表.csv' },
      { name: '层次回归分析表.csv' },
      { name: '结构方程模型拟合指标表.csv' },
      { name: '假设检验结果汇总表.csv' },
      { name: 'results_measurement.json' },
      { name: 'results_models.json' }
    ]
  },
  { name: 'figures', children: [{ name: 'fig_research_route.png' }, { name: 'fig_conceptual_model.png' }, { name: 'fig_sample_profile.png' }, { name: 'fig_correlation_heatmap.png' }, { name: 'fig_sem_paths.png' }] },
  { name: 'reports', children: [{ name: 'SPSS_output.spv' }, { name: 'SPSS_output.txt' }, { name: '实证分析报告.html' }] },
  { name: '调查问卷.docx' },
  { name: 'README.md' },
  { name: 'requirements.txt' }
]

const meta = computed(() => props.category === 'computer'
  ? {
      categoryName: '计算机类',
      fallbackTitle: '基于 SpringBoot 的图书借阅管理系统',
      packageLabel: '源码结构示意',
      packageHint: '后端源码、数据库脚本、前端页面及运行说明',
      tree: computerTree
    }
  : {
      categoryName: '实证分析类',
      fallbackTitle: '社交媒体使用强度对大学生学习投入的影响研究',
      packageLabel: '交付包结构示意',
      packageHint: '研究数据、SPSS 输出、分析脚本、结果表及插图',
      tree: empiricalTree
    })
const total = computed(() => caseData.value?.pages?.length || 0)
const caseTitle = computed(() => caseData.value?.title || meta.value.fallbackTitle)
const modalClass = computed(() => isMobile.value ? 'graduation-case-modal is-mobile' : 'graduation-case-modal')
const bodyStyle = { padding: '0', overflow: 'hidden', flex: '1', minHeight: '0' }

function disposeImage() {
  imageRequestVersion++
  controller?.abort()
  controller = undefined
  if (imageUrl.value) URL.revokeObjectURL(imageUrl.value)
  imageUrl.value = ''
}

async function loadImage() {
  disposeImage()
  if (!props.visible || activeView.value !== 'paper' || !total.value) return
  const version = imageRequestVersion
  controller = new AbortController()
  imageLoading.value = true
  error.value = ''
  try {
    const url = await getGraduationCaseImage(caseData.value!.pages[page.value - 1], controller.signal)
    if (version !== imageRequestVersion) {
      URL.revokeObjectURL(url)
      return
    }
    imageUrl.value = url
  } catch (err) {
    if (version === imageRequestVersion && !(err instanceof DOMException && err.name === 'AbortError')) {
      error.value = err instanceof Error ? err.message : '案例图片加载失败'
    }
  } finally {
    if (version === imageRequestVersion) imageLoading.value = false
  }
}

async function loadCase() {
  const version = ++requestVersion
  disposeImage()
  caseData.value = null
  page.value = 1
  error.value = ''
  loading.value = true
  try {
    const res = await getGraduationCase(props.category)
    if (version !== requestVersion) return
    caseData.value = res.data
    if (activeView.value === 'paper' && caseData.value.available) await loadImage()
  } catch (err) {
    if (version === requestVersion) error.value = err instanceof Error ? err.message : '案例加载失败'
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

watch(() => [props.visible, props.category], () => {
  requestVersion++
  activeView.value = 'paper'
  if (props.visible) loadCase()
  else disposeImage()
})
watch(page, () => {
  if (activeView.value === 'paper') loadImage()
})
watch(activeView, (view) => {
  error.value = ''
  if (view === 'paper' && caseData.value?.available && !imageUrl.value) loadImage()
})
onBeforeUnmount(() => {
  requestVersion++
  disposeImage()
})
</script>

<template>
  <a-modal
    :visible="visible"
    title="交付案例"
    :width="isMobile ? undefined : 920"
    :top="isMobile ? undefined : 32"
    :fullscreen="isMobile"
    :modal-class="modalClass"
    :body-style="bodyStyle"
    :footer="false"
    :mask-closable="false"
    unmount-on-close
    @update:visible="emit('update:visible', $event)"
  >
    <div class="case-shell">
      <div class="case-head">
        <div class="case-summary">
          <a-tag color="arcoblue">{{ meta.categoryName }}</a-tag>
          <div>
            <h3>{{ caseTitle }}</h3>
            <p>{{ activeView === 'paper' ? '论文成品页面预览' : meta.packageHint }}</p>
          </div>
        </div>
        <a-radio-group v-model="activeView" type="button" aria-label="案例内容">
          <a-radio value="paper"><IconFile /> 论文预览</a-radio>
          <a-radio value="package"><IconFolder /> 交付包结构</a-radio>
        </a-radio-group>
      </div>

      <div class="case-content">
        <template v-if="activeView === 'paper'">
          <a-spin :loading="loading || imageLoading" class="case-spin">
            <a-alert v-if="error" type="error" class="case-error">
              {{ error }}
              <template #action><a-link @click="caseData ? loadImage() : loadCase()">重新加载</a-link></template>
            </a-alert>
            <div v-if="caseData?.available && total" class="case-paper">
              <img v-if="imageUrl" :src="imageUrl" :alt="`${caseTitle}，第 ${page} 页`" @error="error = '案例图片无法显示，请重新加载'" />
            </div>
            <a-empty v-else-if="!loading && !error" description="暂无论文页面预览" />
          </a-spin>
        </template>
        <section v-else class="package-panel" aria-labelledby="package-title">
          <div class="package-heading">
            <div>
              <h3 id="package-title">{{ meta.packageLabel }}</h3>
              <p>{{ meta.packageHint }}</p>
            </div>
            <a-tag>结构示意</a-tag>
          </div>
          <GraduationFileTree :nodes="meta.tree" />
        </section>
      </div>

      <div v-if="activeView === 'paper' && caseData?.available && total" class="case-footer">
        <a-button :disabled="page <= 1 || imageLoading" aria-label="上一页案例" @click="page--">
          <template #icon><IconLeft /></template>上一页
        </a-button>
        <span aria-live="polite">{{ page }} / {{ total }}</span>
        <a-button :disabled="page >= total || imageLoading" aria-label="下一页案例" @click="page++">
          下一页<template #icon><IconRight /></template>
        </a-button>
      </div>
    </div>
  </a-modal>
</template>

<style scoped lang="scss">
.case-shell {
  display: flex;
  flex-direction: column;
  height: min(76vh, 760px);
  min-height: 520px;
  overflow: hidden;
}

.case-head {
  flex: none;
  padding: 16px 20px;
  border-bottom: 1px solid var(--color-border-2);
}

.case-summary {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  min-width: 0;
  margin-bottom: 16px;

  > div {
    min-width: 0;
  }

  h3,
  p {
    margin: 0;
    overflow-wrap: anywhere;
  }

  h3 {
    margin-bottom: 4px;
    font-size: 15px;
    line-height: 1.5;
  }

  p {
    font-size: 12px;
    line-height: 1.5;
    color: var(--color-text-3);
  }
}

.case-content {
  flex: 1;
  min-height: 0;
  padding: 20px;
  overflow: hidden auto;
  overscroll-behavior: contain;
  background: var(--color-fill-1);
}

.case-spin {
  display: block;
  width: 100%;
  min-height: 240px;
}

.case-error {
  max-width: 720px;
  margin: 0 auto 16px;
}

.case-paper {
  width: min(100%, 720px);
  min-height: 360px;
  margin: 0 auto;
  overflow: hidden;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);

  img {
    display: block;
    width: 100%;
    height: auto;
  }
}

.package-panel {
  width: min(100%, 780px);
  padding: 20px;
  margin: 0 auto;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
}

.package-heading {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  justify-content: space-between;
  padding-bottom: 16px;
  margin-bottom: 12px;
  border-bottom: 1px solid var(--color-border-2);

  h3,
  p {
    margin: 0;
  }

  h3 {
    margin-bottom: 4px;
    font-size: 15px;
  }

  p {
    font-size: 12px;
    line-height: 1.6;
    color: var(--color-text-3);
  }
}

.case-footer {
  display: flex;
  flex: none;
  gap: 16px;
  align-items: center;
  justify-content: space-between;
  padding: 12px 20px;
  font-variant-numeric: tabular-nums;
  text-align: center;
  background: var(--color-bg-1);
  border-top: 1px solid var(--color-border-2);
}

@media (width <= 767px) {
  .case-shell {
    height: 100%;
    min-height: 0;
  }

  .case-head,
  .case-content {
    padding: 16px;
  }

  .case-summary {
    margin-bottom: 12px;
  }

  .case-content {
    padding-bottom: max(16px, env(safe-area-inset-bottom));
  }

  .case-paper {
    min-height: 260px;
  }

  .package-panel {
    padding: 16px;
  }

  .case-footer {
    gap: 8px;
    padding: 10px 16px max(10px, env(safe-area-inset-bottom));
  }
}
</style>

<style lang="scss">
.graduation-case-modal.is-mobile {
  border-radius: 0;

  .arco-modal-header {
    flex: none;
    padding-top: max(16px, env(safe-area-inset-top));
  }

  .arco-modal-body {
    display: flex;
    flex: 1;
    min-height: 0;
  }
}
</style>
