<template>
  <a-form-item label="跑步类型" :required="!isEdit">
    <div class="inline-control-row">
      <a-radio-group
        :model-value="runType"
        type="button"
        :disabled="isEdit || disabled"
        style="flex-wrap: wrap;"
        @update:model-value="(val) => emit('update:runType', String(val))"
      >
        <!-- 步道乐跑 -->
        <template v-if="platform === 'bdlp'">
          <a-radio value="VAL" :disabled="banValidRun">有效跑</a-radio>
          <a-radio value="FREE">自由跑</a-radio>
        </template>

        <!-- Keep/瓜大 -->
        <template v-else-if="['keep', 'gd'].includes(platform)">
          <a-radio value="1">自由跑</a-radio>
        </template>

        <!-- 云跑世纪 -->
        <template v-else-if="platform === 'ypsj'">
          <a-radio value="1">阳光跑</a-radio>
          <a-radio value="2">自由跑</a-radio>
        </template>

        <!-- 小步道 -->
        <template v-else-if="platform === 'xbd'">
          <a-radio value="1">学分跑</a-radio>
          <a-radio value="4">休闲跑</a-radio>
        </template>

        <!-- 益米体育 -->
        <template v-else-if="platform === 'ymty'">
          <a-radio value="4">晨跑</a-radio>
          <a-radio value="5">长跑</a-radio>
          <a-radio value="6">重修</a-radio>
          <a-radio value="2">自由跑</a-radio>
        </template>

        <!-- 运动世界 -->
        <template v-else-if="platform === 'yyd'">
          <a-radio value="valid">阳光跑</a-radio>
        </template>

        <!-- 闪动校园 -->
        <template v-else-if="platform === 'sdxy'">
          <a-radio value="SUN" :disabled="isTermOut">阳光跑</a-radio>
          <a-radio value="FREE">自由跑</a-radio>
        </template>

        <!-- 运动世界校园 -->
        <template v-else-if="platform === 'ydsjxy'">
          <a-radio value="1">计分跑</a-radio>
          <a-radio value="4">自由跑</a-radio>
        </template>
      </a-radio-group>
      <slot name="tips" />
    </div>
  </a-form-item>
</template>

<script setup lang="ts">
interface Props {
  platform: string
  runType: string
  isEdit?: boolean
  disabled?: boolean
  banValidRun?: boolean
  isTermOut?: boolean
}

withDefaults(defineProps<Props>(), {
  isEdit: false,
  disabled: false,
  banValidRun: false,
  isTermOut: false
})

const emit = defineEmits<{
  'update:runType': [value: string]
}>()
</script>

<style scoped>
.inline-control-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  width: 100%;
}
</style>
