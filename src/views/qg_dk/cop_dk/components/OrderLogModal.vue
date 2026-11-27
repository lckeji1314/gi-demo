<template>
  <a-modal
    :visible="visible"
    :hide-title="true"
    :width="isMobile ? '100%' : '680px'"
    :footer="false"
    :body-style="{ padding: 0 }"
    :modal-style="{ background: 'transparent', boxShadow: 'none', ...(isMobile ? { overflow: 'hidden', maxWidth: '100vw' } : {}) }"
    :style="isMobile ? { maxWidth: '100%' } : {}"
    @update:visible="emit('update:visible', $event)"
  >
    <div class="terminal-window">
      <div class="terminal-header">
        <div class="window-controls">
          <span class="control close" @click="emit('update:visible', false)"></span>
          <span class="control minimize"></span>
          <span class="control maximize"></span>
        </div>
        <div class="terminal-title">订单日志</div>
        <div class="terminal-status"></div>
      </div>
      <div class="terminal-body">
        <div v-if="loading" class="empty-state">
          加载中...
        </div>
        <div v-else-if="logData.length === 0" class="empty-state">
          暂无日志记录
        </div>
        <template v-else>
          <div v-for="(log, index) in logData" :key="index" class="log-line">
            <span class="log-time">[{{ log.logTime || '-' }}]</span>
            <span v-if="log.logType" class="log-type">[{{ log.logType }}]</span>
            <span class="log-message">{{ log.logText || '-' }}</span>
          </div>
        </template>
      </div>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useDevice } from '@/hooks'
import http from '@/utils/http'

interface OrderItem {
  id: number
}

const props = defineProps<{
  visible: boolean
  record: OrderItem | null
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
}>()

const { isMobile } = useDevice()

const loading = ref(false)
const logData = ref<any[]>([])

watch(() => props.visible, (val) => {
  if (val && props.record) {
    loadLog(props.record)
  } else if (!val) {
    logData.value = []
  }
})

async function loadLog(record: OrderItem) {
  logData.value = []
  loading.value = true
  try {
    const res: any = await http.get('/cop_order/getLog', { id: record.id })
    logData.value = res.data || []
  } finally {
    loading.value = false
  }
}
</script>

<style scoped lang="scss">
.terminal-window {
  overflow: hidden;
  background-color: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  box-shadow: 0 4px 20px rgb(0 0 0 / 15%);
}

.terminal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px;
  background-color: var(--color-fill-2);
  border-bottom: 1px solid var(--color-border-2);
}

.window-controls {
  display: flex;
  gap: 8px;
  width: 60px;
}

.control {
  width: 12px;
  height: 12px;
  border-radius: 50%;
}

.close {
  cursor: pointer;
  background-color: #ff5f56;
}
.minimize { background-color: #ffbd2e; }
.maximize { background-color: #27c93f; }

.terminal-title {
  flex: 1;
  font-family: Consolas, Monaco, "Courier New", monospace;
  font-size: 13px;
  font-weight: 500;
  color: var(--color-text-2);
  text-align: center;
}

.terminal-status {
  width: 60px;
}

.terminal-body {
  height: calc(70vh - 120px);
  min-height: 300px;
  padding: 12px 16px;
  overflow-y: auto;
  font-family: "Fira Code", Consolas, Monaco, "Courier New", monospace;
  font-size: 13px;
  color: var(--color-text-1);

  &::-webkit-scrollbar {
    width: 8px;
    height: 8px;
  }

  &::-webkit-scrollbar-track {
    background: transparent;
  }

  &::-webkit-scrollbar-thumb {
    background: var(--color-fill-4);
    border-radius: 4px;
  }
}

.empty-state {
  margin-top: 100px;
  font-style: italic;
  color: var(--color-text-3);
  text-align: center;
}

.log-line {
  padding: 5px 8px;
  line-height: 1.7;
  word-break: break-all;
  border-radius: 4px;

  &:nth-child(odd) {
    background-color: var(--color-fill-1);
  }

  &:hover {
    background-color: var(--color-fill-3);
  }
}

.log-time {
  margin-right: 8px;
  color: rgb(var(--primary-6));
}

.log-type {
  margin-right: 8px;
  color: var(--color-text-3);
}

.log-message {
  font-weight: 500;
  color: var(--color-text-1);
}
</style>
