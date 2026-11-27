/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'

// 使用页面实际的表单状态、绑定对象和保存序列化函数，跳过列表请求及弹窗依赖。
function loadForm() {
  const source = readFileSync(new URL('../src/views/system/WkTemplates/index.vue', import.meta.url), 'utf8')
  const script = parse(source).descriptor.scriptSetup.content
  const ast = ts.createSourceFile('template.ts', script, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const names = new Set([
    'form', 'respSuccessPath', 'respSuccessValue', 'respMapRows', 'respArrayPath', 'respMatchRows',
    'respTimeField', 'respContentField', 'respLogType', 'rawReturn', 'getclassMap',
    'batchPaginationMode', 'respNextOffsetPath', 'respNextCursorPath', 'respHasMorePath',
    'respOffsetStart', 'respOffsetStep', 'respPageStart', 'respInitialCursor',
    'respRowMapRows', 'respMatchKeyGroups', 'batchTestInput',
    'responseMappingConfig', 'batchSyncConfig', 'getclassConfig'
  ])
  const statements = ast.statements.filter((statement) => {
    if (ts.isVariableStatement(statement)) return statement.declarationList.declarations.some((d) => names.has(d.name.getText(ast)))
    if (ts.isFunctionDeclaration(statement)) return ['compileRespMapFromRows', 'parseSuccessValue'].includes(statement.name?.text)
    return ts.isExpressionStatement(statement) && statement.expression.getText(ast).startsWith('watch(rawReturn,')
  })
  const code = `${statements.map((statement) => statement.getText(ast)).join('\n')}\nexports.state = { ${[...names].join(', ')}, compileRespMapFromRows };`
  const exports = {}
  const scope = vue.effectScope()
  scope.run(() => runInNewContext(ts.transpileModule(code, { compilerOptions: { module: ts.ModuleKind.CommonJS } }).outputText, { ...vue, exports }))
  return { ...exports.state, stop: () => scope.stop() }
}

test('response field edits survive recomputation and are included in saved JSON', (t) => {
  const state = loadForm()
  t.after(state.stop)
  const config = vue.unref(state.responseMappingConfig)
  Object.assign(config, { timeField: 'addtime', contentField: 'text', logType: 'stream', arrayPath: 'data', successPath: 'status', successValue: '200' })
  config.matchRows.push({ key: 'user', value: '@Order.user' })
  const saved = state.compileRespMapFromRows()
  assert.equal(saved.time_field, 'addtime')
  assert.equal(saved.content_field, 'text')
  assert.equal(saved.log_type, 'stream')
  assert.equal(saved.array_path, 'data')
  assert.equal(saved.success_path, 'status')
  assert.equal(saved.success_value, 200)
  assert.equal(saved.match.user, '@Order.user')
  state.respMapRows.value = [{ outKey: 'logs', path: 'data.logs' }]
  assert.equal(vue.unref(state.responseMappingConfig).timeField, 'addtime')
  // 模拟打开另一模板时回填和替换数组，绑定对象必须立即读取新状态。
  state.respTimeField.value = 'created_at'
  state.respMatchRows.value = []
  assert.equal(vue.unref(state.responseMappingConfig).timeField, 'created_at')
  assert.equal(vue.unref(state.responseMappingConfig).matchRows.length, 0)
})

test('raw response checkbox updates the existing mapping watcher', async (t) => {
  const state = loadForm()
  t.after(state.stop)
  const config = vue.unref(state.responseMappingConfig)
  config.rawReturn = true
  await vue.nextTick()
  config.rawReturn = false
  await vue.nextTick()
  assert.equal(state.compileRespMapFromRows().map.raw, undefined)
  config.rawReturn = true
  await vue.nextTick()
  assert.equal(state.compileRespMapFromRows().map.raw, '')
})

test('batch and product mapping controls write to the same saved form state', (t) => {
  const state = loadForm()
  t.after(state.stop)
  state.form.action = 'query_order_batch'
  Object.assign(vue.unref(state.batchSyncConfig), { paginationMode: 'cursor', arrayPath: 'data.orders', nextCursorPath: 'data.next', pageStart: 3, testInput: '{"limit":20}' })
  const batch = state.compileRespMapFromRows()
  assert.equal(batch.pagination_mode, 'cursor')
  assert.equal(batch.array_path, 'data.orders')
  assert.equal(batch.next_cursor_path, 'data.next')
  assert.equal(batch.page_start, 3)
  assert.equal(state.batchTestInput.value, '{"limit":20}')
  state.form.action = 'getclass'
  vue.unref(state.getclassConfig).arrayPath = 'data.products'
  assert.equal(state.compileRespMapFromRows().array_path, 'data.products')
})
