<template>
  <div>
    <a-divider orientation="left">响应映射 & 日志</a-divider>
    <a-row :gutter="16">
      <a-col :span="12">
        <a-form-item label="成功判断字段">
          <a-input v-model="config.successPath" placeholder="默认: code" />
        </a-form-item>
      </a-col>
      <a-col :span="12">
        <a-form-item label="成功期望值">
          <a-input v-model="config.successValue" placeholder="默认: 1" />
        </a-form-item>
      </a-col>
      <a-col :span="12">
        <a-form-item label="日志时间字段 (仅查日志需要)">
          <a-input v-model="config.timeField" placeholder="例如: addtime" />
        </a-form-item>
      </a-col>
      <a-col :span="12">
        <a-form-item label="日志内容字段 (仅查日志需要)">
          <a-input v-model="config.contentField" placeholder="例如: text" />
        </a-form-item>
      </a-col>
      <a-col :span="24">
        <a-form-item label="日志类型">
          <a-radio-group v-model="config.logType" :options="logTypeOptions" />
        </a-form-item>
      </a-col>
    </a-row>

    <div style="padding: 12px; margin-bottom: 16px;background-color: var(--color-fill-2); border-radius: 4px;">
      <div style="margin-bottom: 12px;font-weight: 500;">高级：数组多条件匹配 (可选)</div>
      <a-form-item label="数组路径 (Array Path)" tooltip="如果是多条件匹配，这里填包含数据的数组路径，如: data" style="margin-bottom: 12px;">
        <a-input v-model="config.arrayPath" placeholder="例如: data (留空则默认走常规 Map 映射)" />
      </a-form-item>

      <div v-if="config.arrayPath" style="margin-bottom: 8px; font-size: 13px; color: var(--color-text-3);">添加过滤条件 (必须全部满足才会提取该行)：</div>
      <div v-for="(mr, mri) in config.matchRows" :key="`mr${mri}`" style="display:flex;gap:8px;align-items:center;margin-bottom:8px;">
        <a-input v-model="mr.key" placeholder="上游字段名 (如: user)" style="flex: 1;" />
        <a-input v-model="mr.value" placeholder="匹配期望值 (如: @Order.user)" style="flex: 1;" />
        <a-button type="text" status="danger" @click="config.matchRows.splice(mri, 1)">删除</a-button>
      </div>
      <a-button v-if="config.arrayPath" type="dashed" size="small" style="margin-bottom: 8px;" @click="config.matchRows.push({ key: '', value: '' })">
        + 添加过滤条件
      </a-button>
    </div>

    <div style="margin-bottom:12px;">
      <a-checkbox v-model="config.rawReturn">返回原始响应全文（Raw）</a-checkbox>
    </div>

    <div v-for="(m, mi) in config.mapRows" :key="`m${mi}`" style="display:flex;gap:8px;align-items:center;margin-bottom:12px;">
      <a-input v-model="m.outKey" placeholder="输出给系统用的字段名" style="flex: 1;" />
      <a-input v-model="m.path" placeholder="gjson 路径 (例如: data.0.id，留空表示 raw)" style="flex: 1;" />
      <a-button type="text" status="danger" @click="config.mapRows.splice(mi, 1)">删除</a-button>
    </div>
    <a-button type="outline" @click="config.mapRows.push({ outKey: '', path: '' })">
      + 添加映射字段
    </a-button>
  </div>
</template>

<script setup lang="ts">
type MapRow = { outKey: string, path: string }

type ResponseMappingConfig = {
  successPath: string
  successValue: string
  timeField: string
  contentField: string
  logType: string
  arrayPath: string
  matchRows: Array<{ key: string, value: string }>
  rawReturn: boolean
  mapRows: MapRow[]
}

defineProps<{
  config: ResponseMappingConfig
}>()

const logTypeOptions = [
  { label: '普通查询', value: 'query' },
  { label: 'SSE 实时推送', value: 'stream' }
]
</script>
