<template>
  <div class="yy-module" :class="{ 'is-mobile': isMobile }">
    <header class="yy-header">
      <h2 class="yy-title">订单管理</h2>
      <p class="yy-subtitle">查看与管理所有论文订单，支持按名称、分类、状态筛选，下载正文、任务书与开题报告。</p>
    </header>

    <!-- 筛选栏 -->
    <div class="yy-filterbar">
      <a-space wrap :size="12">
        <a-input-search
          v-model="searchForm.title"
          placeholder="论文名称搜索"
          allow-clear
          class="yy-filter-search"
          @search="fetchOrderList"
        />
        <a-input
          v-if="isAdmin"
          v-model="searchForm.uid"
          placeholder="UID"
          allow-clear
          class="yy-filter-uid"
          @press-enter="fetchOrderList"
        />
        <a-select v-model="searchForm.shopname" placeholder="商品分类" allow-clear class="yy-filter-select">
          <a-option v-for="item in shopTypeList" :key="item.name" :value="item.name">{{ item.name }}</a-option>
        </a-select>
        <a-select v-model="searchForm.state" placeholder="订单状态" allow-clear class="yy-filter-select">
          <a-option value="0">待处理</a-option>
          <a-option value="1">处理中</a-option>
          <a-option value="2">已完成</a-option>
          <a-option value="3">异常订单</a-option>
        </a-select>
        <a-button type="primary" @click="fetchOrderList">搜索</a-button>
        <a-button @click="resetSearch">重置</a-button>
      </a-space>
    </div>

    <!-- 表格 -->
    <div class="yy-section">
      <a-table
        class="gi_table"
        row-key="local_id"
        :data="orderList"
        :loading="listLoading"
        :pagination="pagination"
        :bordered="{ cell: true }"
        :scroll="tableScroll"
        stripe
        size="large"
      >
        <template #columns>
          <a-table-column title="本地订单号" data-index="local_id" :width="110" align="center" />
          <a-table-column title="商品分类" data-index="shopname" :width="130">
            <template #cell="{ record }">
              <a-tag color="arcoblue" size="small">{{ record.shopname }}</a-tag>
            </template>
          </a-table-column>
          <a-table-column v-if="isAdmin" title="UID" data-index="uid" :width="80" align="center" />
          <a-table-column title="论文名称" data-index="title" ellipsis tooltip :width="220" />
          <a-table-column title="客户姓名" data-index="studentName" :width="100" />
          <a-table-column title="专业" data-index="major" :width="120" />
          <a-table-column title="具体要求" data-index="requires" ellipsis tooltip :width="180" />
          <a-table-column title="下单信息" :width="110" align="center">
            <template #cell="{ record }">
              <a-button type="text" size="small" @click="openOrderDetails(record)">查看详情</a-button>
            </template>
          </a-table-column>
          <a-table-column title="报告/结果" :width="200" align="center">
            <template #cell="{ record }">
              <a-button v-if="(!record.mapping_conflict || record.result_saved) && getReportContent(record)" type="text" size="mini" @click="openReportModal(getReportContent(record))">
                <template #icon><IconFile /></template>查看
              </a-button>
              <span v-else class="yy-muted">-</span>
            </template>
          </a-table-column>
          <a-table-column title="总金额" :width="110" align="center">
            <template #cell="{ record }">
              <span class="yy-price">¥{{ record.price }}</span>
            </template>
          </a-table-column>
          <a-table-column title="增值服务" :width="150">
            <template #cell="{ record }">
              <a-space wrap size="mini">
                <a-tag v-if="record.jiangchong === 1" color="green" size="small">降重</a-tag>
                <a-tag v-if="record.aigc === 1" color="arcoblue" size="small">去AIGC</a-tag>
                <span v-if="!record.jiangchong && !record.aigc" class="yy-muted">-</span>
              </a-space>
            </template>
          </a-table-column>
          <a-table-column title="状态" :width="120" align="center">
            <template #cell="{ record }">
              <a-space direction="vertical" size="mini">
                <a-badge
                  :status="(['normal', 'processing', 'success', 'danger'][Number(record.state)] as any) || 'normal'"
                  :text="['待处理', '处理中', '已完成', '处理异常'][Number(record.state)] || '未知'"
                />
                <a-tag v-if="record.mapping_conflict" color="orange" size="small">订单关联待核对</a-tag>
                <a-tag v-else-if="record.source_deleted" color="red" size="small">源台已删除</a-tag>
                <a-tag v-else-if="record.result_saved" color="green" size="small">结果已保存</a-tag>
                <a-tag v-else-if="record.sync_pending || record.mapping_pending" color="orange" size="small">待同步</a-tag>
              </a-space>
            </template>
          </a-table-column>
          <a-table-column title="创建时间" data-index="createTime" :width="180" />
          <a-table-column title="操作" :width="120" fixed="right" align="center">
            <template #cell="{ record }">
              <a-tooltip v-if="record.mapping_conflict" content="订单关联待核对，请联系客服确认处理结果">
                <a-button size="small" disabled>待核对</a-button>
              </a-tooltip>
              <a-dropdown v-else trigger="click" position="br" @select="(val) => handleAction(val as string, record)">
                <a-button type="primary" size="small">
                  操作<IconDown style="margin-left: 4px;" />
                </a-button>
                <template #content>
                  <a-doption v-if="getReportContent(record)" value="report">
                    <template #icon><IconFile /></template>查看结果
                  </a-doption>
                  <a-doption v-if="record.url" value="download">
                    <template #icon><IconDownload /></template>下载正文 / 报告
                  </a-doption>
                  <a-doption v-if="!record.url && !getReportContent(record)" disabled>结果尚未生成</a-doption>
                  <template v-if="record.shopcode && !isNaN(Number(record.shopcode))">
                    <a-doption value="rws">
                      <template #icon><IconDownload v-if="record.rws" /><IconPlus v-else /></template>
                      {{ record.rws ? '下载任务书' : '生成任务书' }}
                    </a-doption>
                    <a-doption value="ktbg">
                      <template #icon><IconDownload v-if="record.ktbg" /><IconPlus v-else /></template>
                      {{ record.ktbg ? '下载开题报告' : '生成开题报告' }}
                    </a-doption>
                  </template>
                </template>
              </a-dropdown>
            </template>
          </a-table-column>
        </template>
      </a-table>
    </div>

    <a-modal v-model:visible="visibleOrderDetails" title="下单信息" :width="isMobile ? 'calc(100vw - 32px)' : 700" :footer="false">
      <dl class="yy-order-details">
        <dt>论文名称</dt>
        <dd>{{ currentOrderDetails.title || '未保存' }}</dd>
        <dt>客户姓名 / 专业</dt>
        <dd>{{ currentOrderDetails.studentName || '未填写或未保存' }} / {{ currentOrderDetails.major || '未填写或未保存' }}</dd>
        <dt>特殊要求</dt>
        <dd>{{ currentOrderDetails.requires || '未填写特殊要求（历史订单可能未保存）' }}</dd>
        <dt>论文大纲</dt>
        <dd>{{ currentOrderOutline || '未指定大纲（历史订单可能未保存，可查询源台大纲）' }}</dd>
        <dd v-if="!currentOrderOutline">
          <a-button :loading="orderOutlineLoading" :disabled="!!currentOrderDetails.mapping_conflict" @click="loadOrderOutline">查询源台大纲</a-button>
          <p v-if="currentOrderDetails.mapping_conflict" class="yy-muted">订单关联待核对，暂时无法查询源台大纲。</p>
        </dd>
      </dl>
    </a-modal>

    <!-- 报告弹窗 -->
    <a-modal v-model:visible="visibleReport" title="报告/结果详情" :width="700" :footer="false" unmount-on-enter>
      <div class="yy-report">
        <a-button type="primary" class="yy-report-copy" @click="copyReportContent">
          <template #icon><IconCopy /></template>复制文本
        </a-button>
        <div ref="reportText" class="yy-report-text" v-html="sanitizeHtml(currentReportContent)"></div>
      </div>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import { Message, Modal } from '@arco-design/web-vue'
import {
  IconCopy,
  IconDown,
  IconDownload,
  IconFile,
  IconPlus
} from '@arco-design/web-vue/es/icon'
import { computed, reactive, ref } from 'vue'
import { useDevice, useTable } from '@/hooks'
import { hasRole } from '@/utils/has'
import http from '@/utils/http'
import { sanitizeHtml } from '@/utils/sanitizeHtml'

defineOptions({ name: 'ZhiwenOrderManageModule' })

const { isMobile } = useDevice()
const isAdmin = computed(() => hasRole('role_admin'))

const searchForm = reactive({ title: '', uid: '', shopname: '', state: '' })

const queryParams = computed(() => {
  const params: Record<string, any> = {}
  if (searchForm.title) params.title = searchForm.title
  if (isAdmin.value && searchForm.uid) params.uid = searchForm.uid
  if (searchForm.shopname) params.shopname = searchForm.shopname
  if (searchForm.state) params.state = searchForm.state
  return params
})

const { loading: listLoading, tableData: orderList, pagination, search: fetchOrderList } = useTable(
  (p) => http.get('/paper/orders', { ...queryParams.value, ...p }),
  { immediate: true, rowKey: 'local_id' }
)

const tableScroll = computed(() => (isMobile.value
  ? { x: isAdmin.value ? 880 : 800 }
  : { x: isAdmin.value ? 1280 : 1200, y: '60vh' }))

const shopTypeList = ref([
  { name: '论文6000字' },
  { name: '论文8000字' },
  { name: '论文10000字' },
  { name: '论文12000字' },
  { name: '论文15000字' },
  { name: '论文降重' },
  { name: '降aigc' },
  { name: '段落修改' }
])

const resetSearch = () => {
  searchForm.title = ''
  searchForm.uid = ''
  searchForm.shopname = ''
  searchForm.state = ''
  pagination.current = 1
  fetchOrderList()
}

// 正文 / 任务书 / 开题报告共用同一资源表，必须显式声明下载类型，
// 否则后端按默认 type 取正文 url，会把正文当成任务书或开题报告下载。
const downloadFile = async (localId: string | number, title: string, type: 'paper' | 'rws' | 'ktbg' = 'paper') => {
  if (!localId) {
    return Message.error('下载地址不存在或尚未生成')
  }
  try {
    const res: any = await http.get('/paper/orders/download', { orderId: String(localId), type, fileName: `-${title}` })
    if (!res?.data?.url) return Message.error('下载地址尚未准备好')
    window.open(res.data.url.replace('http://', `${window.location.protocol}//`))
  } catch {
    // http 已提示业务错误，这里不再重复弹窗。
  }
}

const getReportContent = (record: Record<string, unknown>): string => {
  for (const value of [record.reportContent, record.content]) {
    if (typeof value === 'string' && value.trim()) return value
  }
  return ''
}

const getOutlineText = (value: unknown): string => {
  let outline = value
  if (typeof outline === 'string') {
    if (!outline.trim()) return ''
    try {
      outline = JSON.parse(outline)
    } catch {
      return outline as string
    }
  }
  if (!outline || typeof outline !== 'object') return ''
  const render = (item: unknown, depth = 0): string => {
    if (typeof item === 'string') return item
    if (!item || typeof item !== 'object') return ''
    if (Array.isArray(item)) return item.map((entry) => render(entry, depth)).filter(Boolean).join('\n')
    const entry = item as Record<string, unknown>
    const lines: string[] = []
    for (const key of ['chapter_title', 'chapter_desc', 'section_title', 'section_desc', 'sub_section_title', 'sub_section_desc']) {
      if (typeof entry[key] === 'string' && entry[key].trim()) lines.push(`${'  '.repeat(depth)}${entry[key]}`)
    }
    for (const key of ['chapters', 'sections', 'sub_sections']) {
      if (Array.isArray(entry[key])) lines.push(render(entry[key], key === 'chapters' ? depth : depth + 1))
    }
    return lines.filter(Boolean).join('\n')
  }
  return render(outline)
}

const visibleOrderDetails = ref(false)
const currentOrderDetails = ref<Record<string, any>>({})
const currentOrderOutline = ref('')
const orderOutlineLoading = ref(false)

const openOrderDetails = (record: Record<string, any>) => {
  currentOrderDetails.value = record
  currentOrderOutline.value = getOutlineText(record.tigang)
  visibleOrderDetails.value = true
}

const loadOrderOutline = async () => {
  const record = currentOrderDetails.value
  if (record.mapping_conflict || orderOutlineLoading.value) return
  orderOutlineLoading.value = true
  try {
    const res: any = await http.get('/paper/orders/outline', { localId: record.local_id })
    const outline = getOutlineText(res.data)
    if (currentOrderDetails.value === record) currentOrderOutline.value = outline
    if (!outline) Message.info(res.message || '源台暂无可查看的大纲')
  } catch {
    // http displays the business message.
  } finally {
    orderOutlineLoading.value = false
  }
}

const handleDocAction = async (record: any, type: 'rws' | 'ktbg') => {
  const hasDoc = !!record[type]
  const actGen = type === 'rws' ? 'generate-task' : 'generate-proposal'
  const fileName = type === 'rws' ? '任务书' : '开题报告'
  if (hasDoc) {
    downloadFile(record.local_id, `${fileName}-${record.title}`, type)
  } else {
    Modal.confirm({
      title: '生成确认',
      content: `将为论文《${record.title}》单独生成配套${fileName}，确认操作？`,
      onOk: async () => {
        await http.post(`/paper/orders/${actGen}`, { id: record.id })
        Message.success('已加入后台生成队列')
        fetchOrderList()
      }
    })
  }
}

// 报告弹窗
const visibleReport = ref(false)
const currentReportContent = ref('')
const reportText = ref<HTMLElement | null>(null)

const openReportModal = (content: string) => {
  currentReportContent.value = content
  visibleReport.value = true
}

// 待关联订单的 record.id 是占位串 local-<本地ID>，不是源台订单号，不能用于生成或下载。
// 用 record.order_no 判定：该字段始终存在，未映射时是空串或 api-pending:<纳秒>（见 zhiwenOrderDisplayRow），
// 所以只在确定是 >=10 位数字源台单号时才放行，与后端 zhiwenLooksLikeRemoteOrderNo 同一规则。
const hasRemoteOrderNo = (record: any): boolean => {
  const value = String(record?.order_no ?? '').trim()
  return value.length >= 10 && !Number.isNaN(Number(value))
}

const handleAction = (val: string, record: any) => {
  if (record.mapping_conflict) {
    Message.warning('订单关联待核对，请联系客服确认处理结果')
    return
  }
  if (val === 'rws' || val === 'ktbg') {
    if (!hasRemoteOrderNo(record)) {
      return Message.warning('订单尚未获得源台订单号，请稍后刷新后再试')
    }
    handleDocAction(record, val)
    return
  }
  if (val === 'report') {
    openReportModal(getReportContent(record))
  } else if (val === 'download') {
    downloadFile(record.local_id, record.title)
  }
}

const copyReportContent = async () => {
  try {
    // Preserve rendered paragraph breaks when copying an HTML report.
    // eslint-disable-next-line unicorn/prefer-dom-node-text-content
    await navigator.clipboard.writeText(reportText.value?.innerText || currentReportContent.value)
    Message.success('复制成功')
  } catch {
    Message.error('复制失败，请手动选择复制')
  }
}
</script>

<style scoped lang="scss">
.yy-module {
  display: flex;
  flex-direction: column;
  gap: 16px;
  width: 100%;
  max-width: 1280px;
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

/* 筛选栏卡片 */
.yy-filterbar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  padding: 16px;
  background: var(--color-bg-1);
  border: 1px solid var(--color-border-2);
  border-radius: 10px;
}

.yy-filter-search {
  width: 240px;
}

.yy-filter-select {
  width: 160px;
}

.yy-filter-uid {
  width: 120px;
}

.yy-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

/* 表格 */
.gi_table :deep(.arco-table-th) {
  font-weight: 600;
  background: var(--color-fill-2);
}

.gi_table :deep(.arco-table-container) {
  min-height: 400px;
}

.yy-price {
  font-weight: 600;
  color: rgb(var(--danger-6));
}

.yy-muted {
  color: var(--color-text-4);
}

.yy-order-details {
  max-height: 60vh;
  margin: 0;
  overflow-y: auto;
  line-height: 1.7;

  dt {
    margin-top: 16px;
    font-weight: 600;
    color: var(--color-text-1);
  }

  dt:first-child {
    margin-top: 0;
  }

  dd {
    margin: 6px 0 0;
    color: var(--color-text-2);
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }
}

/* 报告弹窗 */
.yy-report {
  position: relative;
  max-height: 60vh;
  padding: 16px;
  overflow-y: auto;
}

.yy-report-copy {
  position: sticky;
  top: 0;
  z-index: 1;
  float: right;
  margin-bottom: 12px;
}

.yy-report-text {
  clear: both;
  line-height: 1.6;
  color: var(--color-text-1);
  word-break: break-word;
  white-space: pre-wrap;
}

/* 响应式 */
.yy-module.is-mobile {
  .yy-filterbar {
    flex-direction: column;
  }

  .yy-filter-search,
  .yy-filter-select,
  .yy-filter-uid {
    width: 100%;
  }

  :deep(.arco-space),
  :deep(.arco-space-item) {
    width: 100%;
  }

  .gi_table :deep(.arco-table-container) {
    min-height: auto;
  }
}

@media (width <= 768px) {
  .yy-filterbar {
    flex-direction: column;
  }

  .yy-filter-search,
  .yy-filter-select,
  .yy-filter-uid {
    width: 100%;
  }
}
</style>
