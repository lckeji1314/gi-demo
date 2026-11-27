<template>
  <div class="sync-config">
    <div class="sync-toolbar">
      <div class="sync-toolbar__stat">
        <span class="num">{{ syncTaskList.length }}</span> 个同步配置
        <span class="divider">·</span>
        <span class="num on">{{ syncEnabledCount }}</span> 启用
      </div>
      <a-space>
        <a-button size="small" @click="logDrawerVisible = true">
          <template #icon><IconFile /></template>
          查看日志
        </a-button>
        <a-button size="small" :loading="syncLoading" @click="fetchSyncTasks">
          <template #icon><IconRefresh /></template>
          刷新
        </a-button>
        <a-button type="primary" size="small" @click="openSyncDrawer()">
          <template #icon><IconPlus /></template>
          添加配置
        </a-button>
      </a-space>
    </div>

    <a-table
      class="sync-table"
      :data="syncTaskList"
      :loading="syncLoading"
      row-key="id"
      :pagination="false"
      :bordered="false"
      :scroll="{ x: 1200 }"
    >
      <template #columns>
        <a-table-column title="关联接口" :width="200">
          <template #cell="{ record }">
            <div class="col-iface">
              <a-switch
                v-model="record.is_enabled"
                size="small"
                class="col-iface__sw"
                @change="handleSyncToggle(record)"
              />
              <div class="col-iface__text">
                <div class="col-iface__name">{{ record.interface_name || '未命名接口' }}</div>
                <div class="col-iface__sub">ID {{ record.interface_id }}</div>
              </div>
            </div>
          </template>
        </a-table-column>

        <a-table-column title="同步内容" :width="240">
          <template #cell="{ record }">
            <div class="tag-row">
              <span v-if="record.config?.sync?.price" class="soft-tag">价格</span>
              <span v-if="record.config?.sync?.name" class="soft-tag">名称</span>
              <span v-if="record.config?.sync?.content" class="soft-tag">说明</span>
              <span v-if="record.config?.sync?.status" class="soft-tag">上下架</span>
              <span v-if="record.config?.sync?.autoAddNew" class="soft-tag soft-tag--accent">自动上新</span>
              <span v-if="!hasSyncContent(record)" class="col-empty">—</span>
            </div>
          </template>
        </a-table-column>

        <a-table-column title="排除配置" :width="200">
          <template #cell="{ record }">
            <a-tooltip v-if="excludeSummary(record)" :content="excludeTooltip(record)">
              <span class="soft-tag soft-tag--muted">{{ excludeSummary(record) }}</span>
            </a-tooltip>
            <span v-else class="col-empty">无</span>
          </template>
        </a-table-column>

        <a-table-column title="执行频率" :width="160">
          <template #cell="{ record }">
            <code v-if="record.cron_expression" class="cron-code">{{ record.cron_expression }}</code>
            <span v-else class="col-empty">未配置</span>
          </template>
        </a-table-column>

        <a-table-column title="上次执行" :width="180">
          <template #cell="{ record }">
            <span v-if="record.last_run_time" class="run-time">{{ fmtTime(record.last_run_time) }}</span>
            <span v-else class="col-empty">从未执行</span>
          </template>
        </a-table-column>

        <a-table-column title="操作" align="center" :width="80" fixed="right">
          <template #cell="{ record }">
            <a-dropdown trigger="click">
              <a-button type="text" size="small">操作 <IconDown /></a-button>
              <template #content>
                <a-doption v-throttle-click @click="openSyncDrawer(record)">
                  <IconEdit /> 编辑
                </a-doption>
                <a-doption v-throttle-click @click="handleSyncDelete(record.id)">
                  <IconDelete /> 删除
                </a-doption>
              </template>
            </a-dropdown>
          </template>
        </a-table-column>
      </template>
    </a-table>
  </div>

  <!-- 商品同步编辑抽屉 -->
  <a-drawer
    v-model:visible="syncDrawerVisible"
    :title="isSyncEdit ? '编辑监控配置' : '新增监控配置'"
    :width="isMobile ? '100%' : 800"
    placement="right"
  >
    <a-form :model="syncFormData" layout="vertical">
      <a-divider orientation="left">基本关联</a-divider>
      <a-form-item label="关联数据源接口" required>
        <a-select
          v-model="syncFormData.interface_id"
          :options="interfaceOptions"
          placeholder="请选择货源接口"
          :disabled="isSyncEdit"
          allow-clear
        />
      </a-form-item>

      <a-divider orientation="left">同步选项</a-divider>
      <a-form-item>
        <a-checkbox v-model="syncFormData.config.sync.price">同步价格</a-checkbox>
        <a-checkbox v-model="syncFormData.config.sync.name">同步名称</a-checkbox>
        <a-checkbox v-model="syncFormData.config.sync.content">同步说明</a-checkbox>
        <a-checkbox v-model="syncFormData.config.sync.status">同步状态(下架联动)</a-checkbox>
        <a-checkbox v-model="syncFormData.config.sync.autoAddNew">自动上新</a-checkbox>
      </a-form-item>

      <a-divider orientation="left">执行频率</a-divider>
      <a-form-item label="Cron 表达式">
        <a-input v-model="syncFormData.cron_expression" placeholder="如: 0 */30 * * * *" allow-clear />
        <template #extra>
          <div class="cron-hint-row">
            <span>格式: 秒 分 时 日 月 星期</span>
            <a-link @click="openCronHelp">查看示例</a-link>
          </div>
          <div class="cron-examples">
            <span v-for="ex in cronExamples" :key="ex.value" class="cron-ex-tag" @click="syncFormData.cron_expression = ex.value">
              {{ ex.label }}
            </span>
          </div>
        </template>
      </a-form-item>

      <a-divider orientation="left">全局价格公式</a-divider>
      <a-form-item label="价格计算公式 (变量: price=原价)">
        <a-input v-model="syncFormData.config.priceFormula" placeholder="例: price*1.2+1" />
      </a-form-item>

      <a-divider orientation="left">排除设置 (防覆盖)</a-divider>
      <a-form-item label="更新排除 (不同步价格的API·CID，逗号分隔)">
        <a-input v-model="syncFormData.config.excludes.updateCids" placeholder="如: 101,102" />
      </a-form-item>
      <a-form-item label="上架排除 (不自动上新的API·CID，逗号分隔)">
        <a-input v-model="syncFormData.config.excludes.addCids" placeholder="如: 201,202" />
      </a-form-item>
      <a-form-item label="上下架排除 (不同步上下架状态的API·CID，逗号分隔)">
        <a-input v-model="syncFormData.config.excludes.statusCids" placeholder="如: 301,302" />
      </a-form-item>

      <a-divider v-if="syncFormData.config.sync.autoAddNew" orientation="left">自动上新设置</a-divider>

      <template v-if="syncFormData.config.sync.autoAddNew">
        <a-form-item label="新项目名称处理">
          <a-select v-model="syncFormData.config.sync.newNameRule.type" placeholder="选择名称处理方式" style="width: 100%">
            <a-option value="fixed">固定名称</a-option>
            <a-option value="replace">关键字替换</a-option>
          </a-select>
        </a-form-item>

        <a-form-item v-if="syncFormData.config.sync.newNameRule?.type === 'fixed'" label="固定名称">
          <a-input v-model="syncFormData.config.sync.newNameRule.fixedName" placeholder="新项目统一使用此名称" />
        </a-form-item>

        <template v-if="syncFormData.config.sync.newNameRule?.type === 'replace'">
          <a-form-item label="关键字替换规则">
            <div style=" display: flex; flex-direction: column; gap: 10px;width: 100%;">
              <div v-for="(rule, index) in syncFormData.config.sync.newNameRule.replaceRules" :key="index" class="replace-rule-item" style="margin-bottom: 0;">
                <a-row :gutter="12">
                  <a-col :span="9"><a-input v-model="rule.from" placeholder="原关键字" /></a-col>
                  <a-col :span="9"><a-input v-model="rule.to" placeholder="替换为" /></a-col>
                  <a-col :span="6" style="display: flex; align-items: flex-end">
                    <a-button type="primary" status="danger" @click="syncFormData.config.sync.newNameRule.replaceRules?.splice(index, 1)">删除</a-button>
                  </a-col>
                </a-row>
              </div>
              <div>
                <a-button type="outline" @click="syncFormData.config.sync.newNameRule.replaceRules?.push({ from: '', to: '' })">+ 新增替换规则</a-button>
              </div>
            </div>
          </a-form-item>
        </template>

        <a-divider orientation="left">分类映射规则</a-divider>
        <div v-for="(rule, index) in syncFormData.config.categoryMappings" :key="index" class="category-rule-item">
          <a-row :gutter="12">
            <a-col :span="5">
              <a-select v-model="rule.sourceType" placeholder="来源类型" style="width: 100%">
                <a-option value="apiCategory">API分类ID</a-option>
                <a-option value="nameKeyword">名称关键字</a-option>
              </a-select>
            </a-col>
            <a-col :span="5">
              <a-input v-if="rule.sourceType === 'apiCategory'" v-model="rule.apiCategoryId" placeholder="API分类ID" />
              <a-input v-else v-model="rule.nameKeyword" placeholder="名称关键字" />
            </a-col>
            <a-col :span="5"><a-input v-model="rule.targetCategory" placeholder="本地分类ID" /></a-col>
            <a-col :span="7">
              <a-input v-model="rule.priceFormula" placeholder="价格公式(可选，覆盖全局)" />
            </a-col>
            <a-col :span="2" style="display: flex; align-items: flex-end">
              <a-button type="primary" status="danger" @click="syncFormData.config.categoryMappings?.splice(index, 1)">删除</a-button>
            </a-col>
          </a-row>
        </div>
        <a-button
          type="outline"
          @click="syncFormData.config.categoryMappings?.push({ sourceType: 'apiCategory', apiCategoryId: '', nameKeyword: '', targetCategory: '', priceFormula: '' })"
        >
          + 新增分类映射规则
        </a-button>
      </template>
    </a-form>
    <template #footer>
      <a-button @click="syncDrawerVisible = false">取消</a-button>
      <a-button type="primary" :loading="syncSaveLoading" @click="handleSyncSave">保存配置</a-button>
    </template>
  </a-drawer>

  <!-- 商品同步日志抽屉 -->
  <a-drawer
    v-model:visible="logDrawerVisible"
    title="商品同步日志"
    :width="isMobile ? '100%' : 920"
    placement="right"
    :footer="false"
    unmount-on-close
  >
    <TaskLogViewer v-if="logDrawerVisible" task-type="product_sync" />
  </a-drawer>
</template>

<script setup lang="ts">
import type { GoodsSyncConfig, GoodsSyncTaskItem } from '@/apis/system/syncTask'
import { Message, Modal } from '@arco-design/web-vue'
import { IconDelete, IconDown, IconEdit, IconFile, IconPlus, IconRefresh } from '@arco-design/web-vue/es/icon'
import dayjs from 'dayjs'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { deleteSyncTask, getSyncTaskList, saveSyncTask } from '@/apis/system/syncTask'
import TaskLogViewer from '@/views/system/cron-task/components/TaskLogViewer.vue'
import http from '@/utils/http'

defineOptions({ name: 'SyncConfigList' })

const logDrawerVisible = ref(false)

// 把 ISO(2026-07-04T08:30:06+08:00) 或标准时间统一显示成 YYYY-MM-DD HH:mm:ss
const fmtTime = (t?: string) => {
  if (!t) return ''
  const d = dayjs(t)
  return d.isValid() ? d.format('YYYY-MM-DD HH:mm:ss') : t
}

const hasSyncContent = (record: any) => {
  const s = record?.config?.sync
  return !!(s && (s.price || s.name || s.content || s.status || s.autoAddNew))
}

// 排除配置：表格里只显示一个概要 tag，完整内容放 tooltip
const excludeSummary = (record: any) => {
  const e = record?.config?.excludes
  if (!e) return ''
  const cnt = ['updateCids', 'addCids', 'statusCids'].filter((k) => e[k]).length
  return cnt ? `${cnt} 项排除` : ''
}
const excludeTooltip = (record: any) => {
  const e = record?.config?.excludes || {}
  const parts: string[] = []
  if (e.updateCids) parts.push(`更新排除: ${e.updateCids}`)
  if (e.addCids) parts.push(`上架排除: ${e.addCids}`)
  if (e.statusCids) parts.push(`上下架排除: ${e.statusCids}`)
  return parts.join('\n')
}

const isMobile = ref(false)

const checkMobile = () => {
  isMobile.value = window.innerWidth <= 768
}

const syncTaskList = ref<GoodsSyncTaskItem[]>([])
const syncEnabledCount = computed(() => syncTaskList.value.filter((t) => t.is_enabled).length)
const syncLoading = ref(false)
const syncDrawerVisible = ref(false)
const syncSaveLoading = ref(false)
const isSyncEdit = ref(false)
const interfaceOptions = ref<Array<{ label: string; value: number }>>([])

const syncDefaultConfig = (): GoodsSyncConfig => ({
  sync: {
    price: true, name: false, content: false, status: false, autoAddNew: false,
    newNameRule: { type: 'fixed', fixedName: '', replaceRules: [] }
  },
  priceFormula: '',
  excludes: { updateCids: '', addCids: '', statusCids: '' },
  categoryMappings: []
})

const syncDefaultForm = () => ({
  interface_id: undefined as number | undefined,
  is_enabled: true,
  cron_expression: '0 */30 * * * *',
  config: syncDefaultConfig()
})

const syncFormData = reactive(syncDefaultForm())

const cronExamples = [
  { label: '每分钟', value: '0 * * * * *' },
  { label: '每30分钟', value: '0 */30 * * * *' },
  { label: '每小时', value: '0 0 * * * *' },
  { label: '每两小时', value: '0 0 */2 * * *' },
  { label: '每天凌晨', value: '0 0 0 * * *' },
  { label: '每天8点', value: '0 0 8 * * *' },
  { label: '每周一', value: '0 0 0 * * 1' },
  { label: '每月1号', value: '0 0 0 1 * *' }
]

const fetchSyncTasks = async () => {
  syncLoading.value = true
  try {
    const res = await getSyncTaskList()
    syncTaskList.value = (res.data || []).map((item) => ({
      ...item,
      config: item.config || syncDefaultConfig()
    }))
  } finally {
    syncLoading.value = false
  }
}

const fetchInterfaces = async () => {
  try {
    const res = await http.get('/system/wk/tpl/getList', { action: 'getclass', page: 1, pageSize: 100 })
    interfaceOptions.value = res.data.records.map((item: { id: number; remark: string }) => ({
      label: `${item.remark}${item.id}`,
      value: item.id
    }))
  } catch (error) {
    console.error('获取接口列表失败:', error)
  }
}

const openSyncDrawer = (record?: GoodsSyncTaskItem) => {
  if (record) {
    isSyncEdit.value = true
    syncFormData.interface_id = record.interface_id
    syncFormData.is_enabled = record.is_enabled
    syncFormData.cron_expression = record.cron_expression || ''
    const cfg = record.config || syncDefaultConfig()
    syncFormData.config.sync = cfg.sync || syncDefaultConfig().sync
    syncFormData.config.priceFormula = cfg.priceFormula ?? ''
    syncFormData.config.excludes = cfg.excludes || syncDefaultConfig().excludes
    syncFormData.config.categoryMappings = cfg.categoryMappings || []
  } else {
    isSyncEdit.value = false
    Object.assign(syncFormData, syncDefaultForm())
  }
  syncDrawerVisible.value = true
}

const handleSyncSave = async () => {
  if (!syncFormData.interface_id) {
    Message.warning('请选择关联接口')
    return
  }
  syncSaveLoading.value = true
  try {
    await saveSyncTask({
      interface_id: syncFormData.interface_id,
      is_enabled: syncFormData.is_enabled,
      cron_expression: syncFormData.cron_expression,
      config: syncFormData.config
    })
    Message.success('保存成功')
    syncDrawerVisible.value = false
    fetchSyncTasks()
  } finally {
    syncSaveLoading.value = false
  }
}

const handleSyncToggle = async (record: GoodsSyncTaskItem) => {
  try {
    await saveSyncTask({
      interface_id: record.interface_id,
      is_enabled: record.is_enabled,
      cron_expression: record.cron_expression || '',
      config: record.config
    })
    Message.success('状态已切换')
  } catch (error) {
    console.error('切换失败', error)
    record.is_enabled = !record.is_enabled
  }
}

const handleSyncDelete = (id?: number) => {
  Modal.confirm({
    title: '确认删除',
    content: '确定要删除此监控配置吗？',
    okText: '确定',
    cancelText: '取消',
    onOk: async () => {
      if (!id) return
      await deleteSyncTask(id)
      Message.success('删除成功')
      fetchSyncTasks()
    }
  })
}

const openCronHelp = () => {
  Modal.info({
    title: 'Cron 表达式说明',
    content:
      '格式: 秒 分 时 日 月 星期\n\n'
      + '示例:\n'
      + '0 */5 * * * * — 每5分钟\n'
      + '0 */30 * * * * — 每30分钟\n'
      + '0 0 * * * * — 每小时整点\n'
      + '0 0 */2 * * * — 每两小时\n'
      + '0 0 0 * * * — 每天凌晨\n'
      + '0 0 8 * * * — 每天8点'
  })
}

onMounted(() => {
  checkMobile()
  window.addEventListener('resize', checkMobile)
  fetchSyncTasks()
  fetchInterfaces()
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', checkMobile)
})
</script>

<style lang="scss" scoped>
.sync-config { padding: 2px; }

.sync-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 14px;

  &__stat {
    font-size: 13px;
    color: var(--color-text-3);

    .num {
      margin-right: 2px;
      font-size: 18px;
      font-weight: 700;
      color: var(--color-text-1);
      &.on { color: rgb(var(--green-6)); }
    }
    .divider { margin: 0 10px; color: var(--color-text-4); }
  }
}

.sync-table {
  :deep(.arco-table-th) {
    font-weight: 600;
    color: var(--color-text-2);
    background: var(--color-fill-1);
  }

  :deep(.arco-table-td) {
    padding-top: 12px;
    padding-bottom: 12px;
  }

  :deep(.arco-table-tr:hover .arco-table-td) {
    background: var(--color-fill-1);
  }
}

// 关联接口列：开关 + 名称/副标题
.col-iface {
  display: flex;
  gap: 10px;
  align-items: center;

  &__sw { flex-shrink: 0; }

  &__name {
    font-size: 13.5px;
    font-weight: 600;
    line-height: 1.3;
    color: var(--color-text-1);
  }

  &__sub {
    margin-top: 2px;
    font-size: 12px;
    color: var(--color-text-4);
  }
}

// 统一淡色标签（替代原来一堆彩色 tag）
.tag-row {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.soft-tag {
  display: inline-block;
  padding: 1px 9px;
  font-size: 12px;
  line-height: 20px;
  color: var(--color-text-2);
  white-space: nowrap;
  background: var(--color-fill-2);
  border-radius: 5px;

  &--accent {
    color: rgb(var(--primary-6));
    background: rgb(var(--primary-6), 0.1);
  }

  &--muted {
    color: var(--color-text-3);
    cursor: default;
  }
}

.cron-code {
  padding: 2px 8px;
  font-family: 'JetBrains Mono', 'Courier New', monospace;
  font-size: 12.5px;
  color: var(--color-text-2);
  background: var(--color-fill-1);
  border-radius: 5px;
}

.run-time {
  font-size: 13px;
  font-variant-numeric: tabular-nums;
  color: var(--color-text-2);
}

.col-empty {
  font-size: 13px;
  color: var(--color-text-4);
}

.cron-hint-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 4px;
  font-size: 12px;
  color: var(--color-text-3);
}

.cron-examples {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 10px;

  .cron-ex-tag {
    padding: 2px 10px;
    font-size: 12px;
    color: var(--color-text-2);
    cursor: pointer;
    background: var(--color-fill-reading);
    border: 1px solid var(--color-border);
    border-radius: 4px;
    transition: all 0.2s;

    &:hover {
      color: var(--color-primary);
      background: var(--color-fill-reading-hover);
      border-color: var(--color-primary);
    }
  }
}

.replace-rule-item,
.category-rule-item {
  padding: 12px;
  margin-bottom: 10px;
  border-radius: 4px;
}
</style>
