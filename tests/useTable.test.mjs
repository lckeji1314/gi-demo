/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'
import * as vue from 'vue'

// 执行真实 Hook，只替换浏览器断点和弹窗依赖；Vue 响应式和分页逻辑保持真实。
const hooks = { useBreakpoint: () => ({ breakpoint: vue.ref('lg') }) }
function loadHook(path) {
  const source = readFileSync(new URL(path, import.meta.url), 'utf8')
  const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS } })
  const exports = {}
  runInNewContext(outputText, {
    exports,
    ref: vue.ref,
    computed: vue.computed,
    require(name) {
      if (name === 'vue') return vue
      if (name === '@/hooks') return hooks
      if (name === '@arco-design/web-vue') return { Message: {}, Modal: {} }
      throw new Error(`Unexpected dependency: ${name}`)
    }
  })
  return exports
}
hooks.usePagination = loadHook('../src/hooks/usePagination.ts').usePagination
const { useTable } = loadHook('../src/hooks/useTable.ts')

for (const data of [{ records: null, total: 0 }, { total: 0 }, null, undefined]) {
  test(`empty API result remains usable by toolbar and refresh: ${JSON.stringify(data)}`, async () => {
    const table = useTable(async () => ({ data }), { immediate: false })
    await table.getTableData()
    assert.equal(Array.isArray(table.tableData.value), true)
    assert.equal(table.tableData.value.length, 0)
    assert.equal(table.loading.value, false)
    assert.equal(table.pagination.total, 0)
    assert.equal(table.getSelectedData().length, 0)
    table.selectAll(true)
  })
}

test('formatter and success callback also receive an empty list', async () => {
  let formatted = false
  let succeeded = false
  const table = useTable(async () => ({ data: { records: null, total: 0 } }), {
    immediate: false,
    formatResult: (rows) => {
      formatted = true
      return rows.map((row) => row)
    },
    onSuccess: () => { succeeded = true }
  })
  await table.getTableData()
  assert.equal(formatted && succeeded, true)
  assert.equal(table.tableData.value.length, 0)
})

test('populated and direct-array results retain rows and totals', async () => {
  for (const data of [{ records: [{ id: 1 }], total: 27 }, [{ id: 1 }]]) {
    const table = useTable(async () => ({ data }), { immediate: false })
    await table.getTableData()
    assert.equal(table.tableData.value[0].id, 1)
    assert.equal(table.pagination.total, Array.isArray(data) ? 1 : 27)
  }
})
