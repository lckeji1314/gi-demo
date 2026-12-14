<template>
  <a-modal
    :visible="visible"
    title="工单详情"
    title-align="start"
    modal-class="ticket-detail-modal"
    :width="720"
    :closable="!replyLoading"
    :mask-closable="!replyLoading"
    :esc-to-close="!replyLoading"
    unmount-on-close
    @update:visible="handleVisibleChange"
  >
    <div v-if="record" class="ticket-detail">
      <header class="ticket-detail__summary">
        <div class="ticket-detail__summary-heading">
          <h2>{{ record.title || '未填写标题' }}</h2>
          <a-tag :color="record.status === 0 ? 'orange' : 'green'">
            {{ record.status === 0 ? '待回复' : '已回复' }}
          </a-tag>
        </div>
        <div class="ticket-detail__time">
          <IconClockCircle aria-hidden="true" />
          <span>提交于 {{ record.created_at || '—' }}</span>
        </div>
      </header>

      <section class="ticket-detail__section" aria-labelledby="ticket-order-heading">
        <div class="ticket-detail__section-header">
          <h3 id="ticket-order-heading" class="ticket-detail__section-title">
            <IconBook aria-hidden="true" />
            关联订单
          </h3>
          <a-space v-if="isAdmin" :size="8">
            <a-button size="small" status="danger" :disabled="refundDisabled || replyLoading" @click="emit('order-action', 'refund')">
              <template #icon><IconUndo aria-hidden="true" /></template>
              退款
            </a-button>
            <a-button size="small" type="primary" :disabled="refreshDisabled || replyLoading" @click="emit('order-action', 'refresh')">
              <template #icon><IconRefresh aria-hidden="true" /></template>
              补刷
            </a-button>
          </a-space>
        </div>
        <dl class="ticket-detail__order-grid">
          <div class="ticket-detail__field ticket-detail__field--wide">
            <dt>订单号</dt>
            <dd><a-typography-text :copyable="Boolean(record.order_id)" class="ticket-detail__mono">{{ record.order_id || '—' }}</a-typography-text></dd>
          </div>
          <div class="ticket-detail__field">
            <dt>账号</dt>
            <dd><a-typography-text :copyable="Boolean(record.account)" class="ticket-detail__mono">{{ record.account || '—' }}</a-typography-text></dd>
          </div>
          <div class="ticket-detail__field">
            <dt>密码</dt>
            <dd><a-typography-text :copyable="Boolean(record.password)" class="ticket-detail__mono">{{ record.password || '—' }}</a-typography-text></dd>
          </div>
          <div class="ticket-detail__field ticket-detail__field--wide">
            <dt>课程名称</dt>
            <dd>{{ record.course_name || '—' }}</dd>
          </div>
          <div class="ticket-detail__field ticket-detail__field--wide">
            <dt>订单状态</dt>
            <dd>
              <a-space wrap>
                <a-tag :color="getStatusConfig(record.order_status).color">{{ record.order_status || '—' }}</a-tag>
                <template v-if="isAdmin && record.order_exists">
                  <span v-if="record.order_dockstatus === '4'">本地已退款或已取消，请核对资金流水</span>
                  <span v-else-if="!record.order_dockstatus">无法确认本地处理状态</span>
                  <span v-else-if="record.order_status === '已退款'">本地待退款</span>
                </template>
              </a-space>
            </dd>
          </div>
          <div class="ticket-detail__field ticket-detail__field--wide">
            <dt>详细信息</dt>
            <dd>{{ record.remarks || '暂无详细信息' }}</dd>
          </div>
          <template v-if="isAdmin">
            <div class="ticket-detail__field">
              <dt>用户 UID</dt>
              <dd class="ticket-detail__mono">{{ record.uid || '—' }}</dd>
            </div>
            <div class="ticket-detail__field">
              <dt>源台 ID</dt>
              <dd class="ticket-detail__mono">{{ record.super_order_id || '—' }}</dd>
            </div>
          </template>
        </dl>
      </section>

      <section class="ticket-detail__section" aria-labelledby="ticket-content-heading">
        <h3 id="ticket-content-heading" class="ticket-detail__section-title">
          <IconFile aria-hidden="true" />
          反馈内容
        </h3>
        <div class="ticket-detail__content">{{ record.content || '暂无反馈内容' }}</div>
      </section>

      <section v-if="record.answer" class="ticket-detail__section" aria-labelledby="ticket-answer-heading">
        <h3 id="ticket-answer-heading" class="ticket-detail__section-title ticket-detail__section-title--answered">
          <IconMessage aria-hidden="true" />
          官方回复
        </h3>
        <div class="ticket-detail__content ticket-detail__content--answer">{{ record.answer }}</div>
      </section>
      <section v-else-if="isAdmin" class="ticket-detail__section" aria-labelledby="ticket-reply-heading">
        <h3 id="ticket-reply-heading" class="ticket-detail__section-title">
          <IconEdit aria-hidden="true" />
          <label for="ticket-reply-content">回复用户</label>
        </h3>
        <a-textarea
          ref="replyInput"
          v-model="replyContent"
          placeholder="请填写处理结果或需要用户补充的信息"
          :max-length="500"
          :error="Boolean(replyError)"
          :disabled="replyLoading"
          :auto-size="{ minRows: 4, maxRows: 8 }"
          :textarea-attrs="{
            'id': 'ticket-reply-content',
            'aria-invalid': Boolean(replyError),
            'aria-describedby': replyError ? 'ticket-reply-error' : undefined,
          }"
          show-word-limit
          @input="replyError = ''"
        />
        <p v-if="replyError" id="ticket-reply-error" class="ticket-detail__error" role="alert">{{ replyError }}</p>
      </section>
      <div v-else class="ticket-detail__pending" role="status">
        <IconClockCircle aria-hidden="true" />
        <span>工单已提交，等待客服回复</span>
      </div>
    </div>
    <template #footer>
      <a-button :disabled="replyLoading" @click="handleVisibleChange(false)">关闭</a-button>
      <a-button v-if="isAdmin && record && !record.answer" type="primary" :loading="replyLoading" @click="handleReply">
        <template #icon><IconSend aria-hidden="true" /></template>
        提交回复
      </a-button>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import type { TextareaInstance } from '@arco-design/web-vue'
import type { TicketItem } from '@/apis/extras'
import { Message } from '@arco-design/web-vue'
import { IconBook, IconClockCircle, IconEdit, IconFile, IconMessage, IconRefresh, IconSend, IconUndo } from '@arco-design/web-vue/es/icon'
import { nextTick, ref, watch } from 'vue'
import { replyTicket } from '@/apis/extras'
import { getStatusConfig } from '@/views/order/list/utils/status'

defineOptions({ name: 'TicketDetailModal' })

const props = defineProps<{
  visible: boolean
  record: TicketItem | null
  isAdmin: boolean
  refundDisabled: boolean
  refreshDisabled: boolean
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'replied'): void
  (e: 'order-action', action: 'refund' | 'refresh'): void
}>()

const replyInput = ref<TextareaInstance>()
const replyContent = ref('')
const replyLoading = ref(false)
const replyError = ref('')

const handleVisibleChange = (value: boolean) => {
  if (replyLoading.value) return
  emit('update:visible', value)
}

const handleReply = async () => {
  if (!props.record || !props.isAdmin || props.record.answer || replyLoading.value) return
  const content = replyContent.value.trim()
  if (!content) {
    replyError.value = '请输入回复内容'
    await nextTick()
    replyInput.value?.focus()
    return
  }
  try {
    replyLoading.value = true
    replyError.value = ''
    await replyTicket({ id: props.record.id, reply: content })
    Message.success('回复成功')
    emit('update:visible', false)
    emit('replied')
  } catch {
    replyError.value = '回复提交失败，请稍后重试'
  } finally {
    replyLoading.value = false
  }
}

watch([() => props.visible, () => props.record?.id], () => {
  replyContent.value = ''
  replyError.value = ''
})
</script>

<style lang="scss" scoped>
/* 弹窗通过 Teleport 挂载到页面根部，使用专属类名限定外层样式。 */
:global(.ticket-detail-modal) {
  max-width: calc(100vw - 32px);
  border-radius: 12px;
}

:global(.ticket-detail-modal .arco-modal-body) {
  max-height: calc(100dvh - 200px);
  padding: 16px;
  overflow-y: auto;
  overscroll-behavior: contain;
}

.ticket-detail {
  display: flex;
  flex-direction: column;
  gap: 16px;
  color: var(--color-text-1);

  &__summary-heading {
    display: flex;
    gap: 12px;
    align-items: flex-start;
    justify-content: space-between;

    h2 {
      min-width: 0;
      margin: 0;
      font-size: 18px;
      font-weight: 600;
      line-height: 1.5;
      overflow-wrap: anywhere;
    }

    :deep(.arco-tag) {
      flex-shrink: 0;
      margin-top: 3px;
    }
  }

  &__time {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-top: 6px;
    font-size: 13px;
    line-height: 1.5;
    color: var(--color-text-2);
  }

  &__section-header {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 8px;

    .ticket-detail__section-title {
      margin-bottom: 0;
    }
  }

  &__section-title {
    display: flex;
    gap: 8px;
    align-items: center;
    margin: 0 0 8px;
    font-size: 14px;
    font-weight: 600;
    line-height: 1.5;

    .arco-icon {
      font-size: 17px;
      color: rgb(var(--primary-6));
    }

    &--answered .arco-icon {
      color: rgb(var(--success-6));
    }
  }

  &__order-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px 20px;
    padding: 12px;
    margin: 0;
    background: var(--color-fill-1);
    border: 1px solid var(--color-border-2);
    border-radius: 8px;
  }

  &__field {
    display: grid;
    grid-template-columns: 64px minmax(0, 1fr);
    gap: 8px;
    align-items: baseline;
    min-width: 0;

    dt {
      font-size: 13px;
      line-height: 1.6;
      color: var(--color-text-2);
    }

    dd {
      margin: 0;
      font-size: 14px;
      line-height: 1.6;
      overflow-wrap: anywhere;
      white-space: pre-wrap;
      user-select: text;
    }

    &--wide {
      grid-column: 1 / -1;
    }

  }

  &__mono {
    font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }

  &__content {
    padding: 12px;
    font-size: 14px;
    line-height: 1.8;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
    user-select: text;
    border: 1px solid var(--color-border-2);
    border-radius: 8px;

    &--answer {
      background: var(--color-fill-1);
      border-left: 3px solid rgb(var(--success-6));
    }
  }

  &__pending {
    display: flex;
    gap: 8px;
    align-items: center;
    padding: 12px;
    font-size: 14px;
    line-height: 1.5;
    color: var(--color-text-2);
    background: var(--color-fill-1);
    border-radius: 8px;
  }

  &__error {
    margin: 8px 0 0;
    font-size: 13px;
    color: rgb(var(--danger-6));
  }

  :deep(.arco-textarea) {
    line-height: 1.7;
  }
}

@media (width <= 575px) {
  :global(.ticket-detail-modal .arco-modal-body) {
    max-height: calc(100dvh - 176px);
    padding: 16px;
  }

  .ticket-detail {
    &__order-grid {
      grid-template-columns: minmax(0, 1fr);
    }

    :deep(.arco-textarea) {
      font-size: 16px;
    }
  }
}
</style>
