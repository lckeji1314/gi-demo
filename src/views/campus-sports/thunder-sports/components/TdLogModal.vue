<template>
  <a-modal :visible="visible" title="订单执行日志" :width="isMobile ? '100%' : '800px'" :style="isMobile ? { maxWidth: '100%', padding: '0 12px' } : {}" :modal-style="isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}" :footer="false" @update:visible="emit('update:visible', $event)">
    <a-table :data="logList" :loading="logLoading" size="small" :pagination="false" :scroll="{ x: 770, y: '55vh' }">
      <template #columns>
        <a-table-column title="ID" data-index="id" :width="70" align="center" />
        <a-table-column title="开始跑步时间" data-index="runTime" :width="isMobile ? 140 : 180" align="center" />
        <a-table-column title="结束跑步时间" data-index="endTime" :width="isMobile ? 140 : 180" align="center" />
        <a-table-column title="执行状态 / 说明" :width="240" align="center">
          <template #cell="{ record }">
            <a-popover :trigger="isMobile ? 'click' : ['hover', 'click']" title="执行状态 / 说明" :content-style="{ maxWidth: 'min(420px, calc(100vw - 32px))' }">
              <button type="button" class="log-status-button" :aria-label="`查看完整说明：${statusText(record)}`">
                <a-tag :color="statusColor(record.statusCode)" class="log-status-tag">
                  <span class="log-status-text">{{ statusText(record) }}</span>
                </a-tag>
              </button>
              <template #content><div class="log-status-detail">{{ record.info || statusText(record) }}</div></template>
            </a-popover>
          </template>
        </a-table-column>
        <a-table-column title="操作" :width="100" align="center">
          <template #cell="{ record }">
            <a-button v-if="[0, -1].includes(Number(record.statusCode))" v-throttle-click type="primary" size="small" @click="openEditTime(record)">改时间</a-button>
          </template>
        </a-table-column>
      </template>
    </a-table>

    <a-modal v-model:visible="editDialog" title="修改单次跑步时间" :width="isMobile ? '100%' : '400px'" :ok-loading="editLoading" @ok="submitEditTime">
      <a-form :model="editForm" layout="vertical">
        <a-form-item label="新的开始时间" required>
          <a-date-picker v-model="editForm.start_time" show-time format="YYYY-MM-DD HH:mm:ss" value-format="YYYY-MM-DD HH:mm:ss" style="width: 100%" />
        </a-form-item>
      </a-form>
    </a-modal>
  </a-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { reactive, ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

const props = defineProps<{ visible: boolean, sourceOrderId: string }>()
const emit = defineEmits<{ (e: 'update:visible', val: boolean): void }>()

const { isMobile } = useDevice()

const logList = ref<any[]>([])
const logLoading = ref(false)
let loadSeq = 0

function statusText(record: any) {
  const code = Number(record.statusCode)
  if (code === 0) return '未完成'
  if (code === 1 || code === 2) return '跑步结束'
  if (code === -1) return record.info || '已过期'
  if (code === -2 || code === -3) return record.info || '运行异常'
  return record.info || '未知状态'
}

function statusColor(code: unknown) {
  return ({ '0': 'blue', '1': 'green', '2': 'green', '-1': 'orange', '-2': 'red', '-3': 'red' } as Record<string, string>)[String(code)] || 'gray'
}

async function loadLogs() {
  if (!props.sourceOrderId) return
  const seq = ++loadSeq
  logLoading.value = true
  try {
    const res: any = await http.post('/thunder/order/logs', { order_id: props.sourceOrderId })
    if (seq === loadSeq && props.visible) logList.value = res.data?.runTask || []
  } catch {
    if (seq === loadSeq) logList.value = []
  } finally {
    if (seq === loadSeq) logLoading.value = false
  }
}

watch(() => props.visible, async (val) => {
  if (val && props.sourceOrderId) {
    await loadLogs()
  } else if (!val) {
    loadSeq++
    logList.value = []
  }
})

const editDialog = ref(false)
const editLoading = ref(false)
const editForm = reactive({ order_id: '', id: '', start_time: '' })

function openEditTime(row: any) {
  editForm.order_id = props.sourceOrderId
  editForm.id = row.id
  editForm.start_time = ''
  editDialog.value = true
}

async function submitEditTime() {
  if (!editForm.start_time) {
    return Message.warning('请选择新的开始时间')
  }
  editLoading.value = true
  const normalizeTime = (value: unknown) => {
    const text = String(value || '').trim()
    const match = text.match(/^(\d{1,2}):(\d{2})(?::(\d{2}))?$/)
    return match ? `${String(Number(match[1])).padStart(2, '0')}:${match[2]}:${match[3] || '00'}` : text
  }
  try {
    const res: any = await http.post('/thunder/order/edit_time', { ...editForm, start_time: normalizeTime(editForm.start_time) })
    Message.success(res.message || '时间修改成功')
    editDialog.value = false
    // reload logs
    await loadLogs()
  } catch { /* 拦截器处理 */ } finally {
    editLoading.value = false
  }
}
</script>

<style scoped>
.log-status-button {
  max-width: 100%;
  min-height: 36px;
  padding: 4px 0;
  cursor: pointer;
  background: transparent;
  border: 0;
  border-radius: 4px;
}

.log-status-button:focus-visible {
  outline: 2px solid rgb(var(--primary-6));
  outline-offset: 2px;
}

.log-status-tag { max-width: 100%; }
.log-status-tag :deep(.arco-tag-text) { min-width: 0; overflow: hidden; }
.log-status-text { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.log-status-detail { max-height: 50vh; overflow: auto; line-height: 1.6; overflow-wrap: anywhere; white-space: pre-wrap; }

@media (width <= 767px) {
  .log-status-button { min-height: 44px; }
}
</style>
