<template>
  <div>
    <a-divider orientation="left">批量拉单同步配置 (query_order_batch)</a-divider>
    <div style="margin-bottom: 12px; font-size: 13px; color: var(--color-text-3);">
      定时任务「批量拉单同步」按 hid 使用本模板：按时间水位分页请求上游批量查单接口，
      用行映射取字段、用匹配键反查本地订单后回写进度。分页参数用
      <code>@Input.offset</code>、<code>@Input.timestamp</code>、<code>@Input.end_timestamp</code>、
      <code>@Input.limit</code>、<code>@Input.page</code>、<code>@Input.cursor</code> 占位符引用。
    </div>
    <a-alert v-if="validationError" type="error" role="alert" style="margin-bottom: 12px">{{ validationError }}</a-alert>

    <a-row :gutter="16">
      <a-col :xs="24" :sm="12">
        <a-form-item label="分页模式" tooltip="offset 传偏移量；page 传页码；cursor 传游标；none 只请求一次">
          <a-select v-model="config.paginationMode" :options="paginationOptions" />
        </a-form-item>
      </a-col>
      <a-col :xs="24" :sm="12">
        <a-form-item label="成功判断字段" tooltip="留空时按 HTTP 成功状态及有效 JSON 判断，可用于根数组响应">
          <a-input v-model="config.successPath" placeholder="例如: code；无该字段可留空" />
        </a-form-item>
      </a-col>
      <a-col :xs="24" :sm="12">
        <a-form-item label="成功期望值" tooltip="支持数字、布尔值、文本或 JSON 数组，例如 1、true、success、[0,1]">
          <a-input v-model="config.successValue" placeholder="默认: 1" :disabled="!config.successPath.trim()" />
        </a-form-item>
      </a-col>
      <a-col :xs="24" :sm="12">
        <a-form-item label="数组路径 (Array Path)" tooltip="上游订单列表在响应里的路径，留空则自动尝试根数组或 data">
          <a-input v-model="config.arrayPath" placeholder="例如: data 或 list" />
        </a-form-item>
      </a-col>

      <a-col v-if="config.paginationMode === 'offset'" :xs="24" :sm="12">
        <a-form-item label="下一偏移量路径 (next_offset_path)" tooltip="上游返回的下一页偏移量路径，留空则按偏移步长或本页返回条数推进">
          <a-input v-model="config.nextOffsetPath" placeholder="例如: data.next_offset" />
        </a-form-item>
      </a-col>
      <a-col v-if="config.paginationMode === 'cursor'" :xs="24" :sm="12">
        <a-form-item label="下一页令牌路径 (next_cursor_path)" tooltip="cursor 模式下填写上游返回的下一页令牌路径">
          <a-input v-model="config.nextCursorPath" placeholder="例如: data.next_cursor" />
        </a-form-item>
      </a-col>
      <a-col v-if="config.paginationMode !== 'none'" :xs="24" :sm="12">
        <a-form-item label="还有下一页字段 (has_more_path)" tooltip="上游是否还有下一页的标记路径；未配置时由游标或本页原始返回条数判断">
          <a-input v-model="config.hasMorePath" placeholder="例如: data.has_more" />
        </a-form-item>
      </a-col>

      <a-col v-if="config.paginationMode === 'offset'" :xs="24" :sm="12">
        <a-form-item label="起始偏移量 (offset_start)" tooltip="offset 模式首次请求的偏移量；后续水位会保存并从该值继续">
          <a-input-number v-model="config.offsetStart" :min="0" :precision="0" style="width: 100%" />
        </a-form-item>
      </a-col>
      <a-col v-if="config.paginationMode === 'offset'" :xs="24" :sm="12">
        <a-form-item label="偏移步长 (offset_step)" tooltip="0 表示使用本页原始行数；大于 0 时每页固定递增该值">
          <a-input-number v-model="config.offsetStep" :min="0" :precision="0" style="width: 100%" />
        </a-form-item>
      </a-col>
      <a-col v-if="config.paginationMode === 'page'" :xs="24" :sm="12">
        <a-form-item label="起始页码 (page_start)" tooltip="page 模式首次请求页码，通常为 1；部分接口从 0 开始">
          <a-input-number v-model="config.pageStart" :min="0" :precision="0" style="width: 100%" />
        </a-form-item>
      </a-col>
      <a-col v-if="config.paginationMode === 'cursor'" :xs="24" :sm="12">
        <a-form-item label="初始游标 (initial_cursor)" tooltip="cursor 模式首次请求使用的游标；留空表示从空游标开始">
          <a-input v-model="config.initialCursor" placeholder="留空或填写接口要求的初始游标" allow-clear />
        </a-form-item>
      </a-col>
    </a-row>

    <a-divider orientation="left">行字段映射 (row_map)</a-divider>
    <div style="margin-bottom: 8px; font-size: 13px; color: var(--color-text-3);">
      左侧选本地订单字段，右侧填该字段在上游每一行内的 gjson 路径。匹配类字段用于反查本地订单，更新类字段会被回写。
    </div>
    <div v-for="(r, ri) in config.rowMapRows" :key="'rmap' + ri" class="batch-config-row">
      <a-select v-model="r.key" :options="rowFieldOptions" filterable placeholder="本地订单字段" style="flex: 1; min-width: 150px;" />
      <a-input v-model="r.path" placeholder="上游行内路径，如 user / kcname / status" style="flex: 1; min-width: 150px;" />
      <a-button type="text" status="danger" @click="config.rowMapRows.splice(ri, 1)">删除</a-button>
    </div>
    <a-button type="outline" style="margin-bottom: 16px;" @click="config.rowMapRows.push({ key: '', path: '' })">
      + 添加字段映射
    </a-button>
    <a-button v-if="!config.rowMapRows.length" type="text" style="margin-bottom: 16px;" @click="fillExample">填入同名字段示例</a-button>

    <a-divider orientation="left">匹配键分组 (match_keys)</a-divider>
    <div style="margin-bottom: 8px; font-size: 13px; color: var(--color-text-3);">
      按顺序尝试：前一组没命中的行才交给后一组。默认先按 yid 匹配，再按 账号+密码+课程名 兜底。
    </div>
    <div v-for="(g, gi) in config.matchKeyGroups" :key="'mkg' + gi" class="batch-config-row">
      <span style="width: 72px; color: var(--color-text-3);">第 {{ gi + 1 }} 组</span>
      <a-select
        v-model="g.fields"
        :options="matchFieldOptions"
        multiple
        :max-tag-count="4"
        placeholder="选择参与匹配的字段，可多选"
        style="flex: 1;"
      />
      <a-button type="text" status="danger" @click="config.matchKeyGroups.splice(gi, 1)">删除</a-button>
    </div>
    <a-button type="outline" style="margin-bottom: 16px;" @click="config.matchKeyGroups.push({ fields: [] })">
      + 添加匹配键分组
    </a-button>

    <a-divider orientation="left">连通测试输入</a-divider>
    <a-form-item label="测试分页参数 (JSON)" tooltip="仅影响本次测试，不写入任务水位。时间戳请按上游要求填写秒或毫秒。">
      <a-textarea v-model="config.testInput" :auto-size="{ minRows: 4, maxRows: 9 }" />
      <template #extra>测试使用已保存的模板，只请求上游，不回写订单。修改模板后请先保存再重新打开测试；示例时间范围为最近一天，默认使用秒。</template>
    </a-form-item>
  </div>
</template>

<script setup lang="ts">
type BatchPaginationMode = 'offset' | 'page' | 'cursor' | 'none'

type BatchConfig = {
  paginationMode: BatchPaginationMode
  successPath: string
  successValue: string
  arrayPath: string
  nextOffsetPath: string
  nextCursorPath: string
  hasMorePath: string
  offsetStart: number
  offsetStep: number
  pageStart: number
  initialCursor: string
  rowMapRows: Array<{ key: string, path: string }>
  matchKeyGroups: Array<{ fields: string[] }>
  testInput: string
}

defineProps<{
  config: BatchConfig
  validationError: string
}>()

const emit = defineEmits<{
  fillExample: []
}>()

function fillExample() {
  emit('fillExample')
}

const paginationOptions = [
  { label: 'Offset 偏移量', value: 'offset' },
  { label: 'Page 页码', value: 'page' },
  { label: 'Cursor 游标', value: 'cursor' },
  { label: 'None 单页', value: 'none' }
]

const matchFieldOptions = [
  { label: '上游订单号 (yid)', value: 'yid' },
  { label: '账号 (user)', value: 'user' },
  { label: '密码 (pass)', value: 'pass' },
  { label: '课程名 (kcname)', value: 'kcname' },
  { label: '第几讲 (noun)', value: 'noun' },
  { label: '课程ID (kcid)', value: 'kcid' },
  { label: '学校 (school)', value: 'school' },
  { label: '平台名 (ptname)', value: 'ptname' }
]

const rowFieldOptions = [
  ...matchFieldOptions,
  { label: '状态 (status)', value: 'status' },
  { label: '备注 (remarks)', value: 'remarks' },
  { label: '进度 (process)', value: 'process' },
  { label: '考试开始 (examStartTime)', value: 'examStartTime' },
  { label: '考试结束 (examEndTime)', value: 'examEndTime' }
]
</script>

<style scoped>
.batch-config-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin-bottom: 8px;
}
</style>
