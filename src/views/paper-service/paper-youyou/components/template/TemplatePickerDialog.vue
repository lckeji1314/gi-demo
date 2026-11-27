<template>
  <a-modal
    :visible="visible"
    title="选择论文模板"
    :width="isMobile ? '96%' : 860"
    :top="isMobile ? 16 : 40"
    :body-style="{ maxHeight: '70vh', overflowY: 'auto' }"
    unmount-on-close
    @update:visible="(v) => emit('update:visible', v)"
    @cancel="close"
  >
    <!-- 工具栏：筛选 + 搜索 + 操作 -->
    <div class="yy-pick-toolbar">
      <a-radio-group v-model="filter" type="button" size="small">
        <a-radio value="all">全部</a-radio>
        <a-radio value="public">公共</a-radio>
        <a-radio value="personal">个人</a-radio>
      </a-radio-group>
      <div class="yy-pick-toolbar-right">
        <a-input-search
          v-model="search"
          placeholder="搜索模板名称"
          allow-clear
          class="yy-pick-search"
        />
        <a-button size="small" :loading="listLoading" @click="fetchList">
          <template #icon><IconRefresh /></template>刷新
        </a-button>
        <a-button type="primary" size="small" @click="openCreate">
          <template #icon><IconPlus /></template>新建模板
        </a-button>
      </div>
    </div>

    <a-spin :loading="listLoading" class="yy-pick-spin">
      <a-empty v-if="!filteredList.length" description="暂无可用模板，点击「新建模板」创建第一个模板" />
      <div v-else class="yy-pick-grid">
        <button
          v-for="t in filteredList"
          :key="String(t.id)"
          type="button"
          class="yy-tile yy-pick-card"
          :class="{ 'is-active': pickedId === String(t.id) }"
          :aria-pressed="pickedId === String(t.id)"
          @click="pickedId = String(t.id)"
        >
          <span class="yy-pick-cover">
            <img v-if="t.previewImage" :src="t.previewImage" :alt="t.name" class="yy-pick-cover-img" loading="lazy" />
            <template v-else>
              <IconFile class="yy-pick-cover-icon" />
              <span class="yy-pick-cover-name">未上传封面</span>
            </template>
          </span>
          <span class="yy-pick-body">
            <span class="yy-pick-name" :title="t.name">{{ t.name }}</span>
            <span class="yy-pick-tags">
              <a-tag v-if="isPublicTpl(t)" color="green" size="small">公共</a-tag>
              <a-tag v-else color="gray" size="small">个人</a-tag>
              <a-tag v-if="t.source === 'remote'" color="purple" size="small">远程</a-tag>
              <a-tag v-if="pickedId === String(t.id)" color="arcoblue" size="small">
                <template #icon><IconCheck /></template>已选
              </a-tag>
            </span>
          </span>
          <span class="yy-pick-actions">
            <a-button size="mini" @click.stop="openEdit(t)">
              <template #icon>
                <IconEye v-if="isLocked(t)" />
                <IconEdit v-else />
              </template>
              {{ isLocked(t) ? '预览' : '编辑' }}
            </a-button>
            <a-popconfirm
              v-if="!isLocked(t)"
              :content="`确定要删除模板「${t.name}」吗？此操作不可恢复。`"
              type="warning"
              @ok="remove(t)"
            >
              <a-button size="mini" status="danger" @click.stop>
                <template #icon><IconDelete /></template>删除
              </a-button>
            </a-popconfirm>
          </span>
        </button>
      </div>
    </a-spin>

    <template #footer>
      <a-button @click="close">取消</a-button>
      <a-button type="primary" @click="confirm">使用选中模板</a-button>
    </template>

    <TemplateEditorDialog
      v-model:visible="editorVisible"
      :template="editing"
      @saved="fetchList"
    />
  </a-modal>
</template>

<script setup lang="ts">
import type { YouyouTemplate } from '@/apis/paper-service/youyou-template'
import { Message } from '@arco-design/web-vue'
import {
  IconCheck,
  IconDelete,
  IconEdit,
  IconEye,
  IconFile,
  IconPlus,
  IconRefresh
} from '@arco-design/web-vue/es/icon'
import { computed, ref, watch } from 'vue'
import {
  deleteYouyouTemplate,
  getYouyouTemplateList
} from '@/apis/paper-service/youyou-template'
import { useDevice } from '@/hooks'
import TemplateEditorDialog from './TemplateEditorDialog.vue'

defineOptions({ name: 'TemplatePickerDialog' })

const props = defineProps<{ visible: boolean, selectedId?: string }>()
const emit = defineEmits<{
  (e: 'update:visible', v: boolean): void
  (e: 'pick', template: YouyouTemplate): void
}>()

const { isMobile } = useDevice()

// 公共模板：isPublic 或 userId 为空 或 source=remote（与 vendor filteredTemplates 一致）。
function isPublicTpl(t: YouyouTemplate) {
  return Boolean(t.isPublic) || t.userId == null || t.source === 'remote'
}

// 系统/远程/公共模板只读：仅预览，不能编辑/删除。
function isLocked(t: YouyouTemplate) {
  return Boolean(t.isReadOnly) || t.source === 'remote' || t.userId == null
}

// ============ 列表 ============
const list = ref<YouyouTemplate[]>([])
const listLoading = ref(false)
const search = ref('')
const filter = ref<'all' | 'public' | 'personal'>('all')
const pickedId = ref('')

const filteredList = computed(() => {
  let result = list.value.slice()
  if (filter.value === 'public') {
    result = result.filter(isPublicTpl)
  } else if (filter.value === 'personal') {
    result = result.filter((t) => t.userId != null && t.source !== 'remote')
  }
  const kw = search.value.trim().toLowerCase()
  if (kw) result = result.filter((t) => (t.name || '').toLowerCase().includes(kw))
  // 通用标准模板置顶，其余按 ID 倒序（与 vendor 排序一致）。
  result.sort((a, b) => {
    if (a.id === 'template-default-001') return -1
    if (b.id === 'template-default-001') return 1
    return String(b.id).localeCompare(String(a.id))
  })
  return result
})

async function fetchList() {
  listLoading.value = true
  try {
    const res = await getYouyouTemplateList()
    list.value = res.data?.items || []
  } catch {
    /* 拦截器已提示 */
  } finally {
    listLoading.value = false
  }
}

// 打开时加载列表并回填已选项。
watch(
  () => props.visible,
  (v) => {
    if (!v) return
    pickedId.value = props.selectedId ? String(props.selectedId) : ''
    fetchList()
  },
  { immediate: true }
)

// ============ 编辑器 ============
const editorVisible = ref(false)
const editing = ref<YouyouTemplate | null>(null)

function openCreate() {
  editing.value = null
  editorVisible.value = true
}

function openEdit(t: YouyouTemplate) {
  editing.value = t
  editorVisible.value = true
}

// ============ 删除 ============
async function remove(t: YouyouTemplate) {
  if (isLocked(t)) {
    Message.warning('公共/远程模板不可删除')
    return
  }
  try {
    await deleteYouyouTemplate(t.id)
    Message.success('模板删除成功')
    if (pickedId.value === String(t.id)) pickedId.value = ''
    fetchList()
  } catch {
    /* 拦截器已提示 */
  }
}

// ============ 选择 ============
function confirm() {
  if (!pickedId.value) {
    Message.warning('请先选择一个模板')
    return
  }
  const t = list.value.find((x) => String(x.id) === pickedId.value)
  if (!t) {
    Message.warning('所选模板已不存在，请重新选择')
    return
  }
  emit('pick', t)
  emit('update:visible', false)
}

function close() {
  emit('update:visible', false)
}
</script>

<style scoped lang="scss">
/* ---------- 工具栏 ---------- */
.yy-pick-toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}

.yy-pick-toolbar-right {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.yy-pick-search {
  width: 200px;
}

.yy-pick-spin {
  width: 100%;
}

/* ---------- 模板网格 ---------- */
.yy-pick-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
  gap: 16px;
}

/* 复用 .yy-tile 卡片观感（Arco token，圆角 ≤12px，150-250ms 过渡）。 */
.yy-tile {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  text-align: left;
  cursor: pointer;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
  transition: border-color 0.15s ease-out, background-color 0.15s ease-out;

  &:hover {
    border-color: rgb(var(--primary-4));
  }

  &:focus-visible {
    outline: 2px solid rgb(var(--primary-6));
    outline-offset: 2px;
  }

  &.is-active {
    background: rgb(var(--primary-1));
    border-color: rgb(var(--primary-6));
  }
}

.yy-pick-card {
  gap: 12px;
}

.yy-pick-cover {
  display: flex;
  flex-direction: column;
  gap: 6px;
  align-items: center;
  justify-content: center;
  width: 100%;

  /* A4 竖版比例 (1:1.414)，完整显示封面文档不裁剪 */
  aspect-ratio: 1 / 1.414;
  padding: 8px;
  overflow: hidden;
  background: var(--color-fill-2);
  border-radius: 8px;
}

.yy-pick-cover-img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  background: #fff;
  border-radius: 4px;
}

.yy-pick-cover-icon {
  font-size: 36px;
  color: var(--color-text-3);
}

.yy-pick-cover-name {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 0.75rem;
  color: var(--color-text-3);
  white-space: nowrap;
}

.yy-pick-body {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.yy-pick-name {
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 0.9375rem;
  font-weight: 600;
  color: var(--color-text-1);
  white-space: nowrap;
}

.yy-pick-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.yy-pick-actions {
  display: flex;
  gap: 8px;
  padding-top: 12px;
  margin-top: auto;
  border-top: 1px solid var(--color-border-2);
}

/* ---------- 响应式 ---------- */
@media (width <= 768px) {
  .yy-pick-toolbar-right {
    width: 100%;
  }

  .yy-pick-search {
    flex: 1;
    width: auto;
  }

  .yy-pick-grid {
    grid-template-columns: 1fr;
  }
}

@media (prefers-reduced-motion: reduce) {
  .yy-tile {
    transition: none;
  }
}
</style>
