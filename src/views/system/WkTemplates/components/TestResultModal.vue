<template>
  <a-modal v-model:visible="visible" title="测试结果" width="800px">
    <div style="max-height:60vh;overflow:auto;">
      <div style="margin-bottom:12px;"><strong>Status Code:</strong> {{ result?.status_code }}</div>
      <div style="margin-bottom:12px;"><strong>Success:</strong> {{ result?.success }}</div>
      <a-collapse :default-active-key="['mapped']">
        <a-collapse-item name="raw" title="Raw 响应">
          <pre style="padding:12px;white-space:pre-wrap; background:#f7f8fa; border-radius:4px;">{{ result?.prettyRaw || result?.raw }}</pre>
        </a-collapse-item>
        <a-collapse-item name="mapped" title="Mapped Data (映射后的数据)">
          <pre style="padding:12px;white-space:pre-wrap; background:#f7f8fa; border-radius:4px;">{{ JSON.stringify(result?.data, null, 2) }}</pre>
        </a-collapse-item>
      </a-collapse>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
const visible = defineModel<boolean>('visible', { required: true })

defineProps<{
  result: any
}>()
</script>
