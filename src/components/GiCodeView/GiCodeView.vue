<template>
  <CodeMirror :model-value="codeValue" :tab-size="config.tabSize" :basic="config.basic" :dark="config.dark"
    :readonly="config.readonly" :extensions="extensions" />
</template>

<script lang="ts" setup>
import type { CodeViewProps as Props } from './type'
import { javascript } from '@codemirror/lang-javascript'
import { json } from '@codemirror/lang-json'
import { php } from '@codemirror/lang-php'
import { vue } from '@codemirror/lang-vue'
import { oneDark } from '@codemirror/theme-one-dark'
import CodeMirror from 'vue-codemirror6'

const props = withDefaults(defineProps<Props>(), {
  type: 'javascript',
  codeJson: ''
})

const defaultConfig = {
  tabSize: 2,
  basic: true,
  dark: true,
  readonly: true
}
const config = defaultConfig

const codeValue = computed(() => props.codeJson)
const extensions = computed(() => {
  const arr = [oneDark]
  if (props.type === 'javascript') {
    arr.push(javascript())
  }
  if (props.type === 'vue') {
    arr.push(vue())
  }
  if (props.type === 'php') {
    arr.push(php())
  }
  if (props.type === 'json') {
    arr.push(json())
  }
  return arr
})
</script>

<style lang="scss" scoped>
:deep(.ͼ1 .cm-scroller) {
  font-family: source-code-pro, Menlo, Monaco, Consolas, "Courier New", monospace;
}
</style>
