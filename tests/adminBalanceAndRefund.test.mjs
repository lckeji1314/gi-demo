/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'

function load(source, globals = {}) {
  const { outputText } = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2020 }
  })
  const exports = {}
  runInNewContext(outputText, { ...vue, ...globals, exports })
  return exports
}
const { previewBalance } = load(readFileSync(new URL('../src/views/agent/user/balance.ts', import.meta.url), 'utf8'))

test('admin balance preview uses exact four-place amounts and sends the original balance', () => {
  const preview = previewBalance('0.1001', 'add', '0.20')
  assert.equal(preview.after, '0.3001')
  assert.deepEqual({ ...preview.adjustment }, { expectedBalance: '0.1001', mode: 'add', amount: '0.20' })
  assert.equal(previewBalance('100', 'subtract', '12.3456').after, '87.6544')
  assert.equal(previewBalance('0.0001', 'subtract', '0.0001').after, '0.0000')
  assert.equal(previewBalance('25', 'set', '0').after, '0.0000')
  assert.equal(previewBalance('10', 'add', '').adjustment, undefined)
  assert.equal(previewBalance('10', 'set', '10.00').adjustment, undefined)
})

test('admin balance preview blocks invalid, negative and excessive amounts', () => {
  for (const input of ['0', '-1', '1e5', '1.23456', 'abc', '1,000']) {
    assert.ok(previewBalance('100', 'add', input).error)
  }
  assert.ok(previewBalance('99', 'subtract', '99.0001').error)
  assert.ok(previewBalance('999999.9999', 'add', '0.0001').error)
})

function ticketScreen(admin = true) {
  const source = readFileSync(new URL('../src/views/extras/ticket/index.vue', import.meta.url), 'utf8')
  const script = parse(source).descriptor.scriptSetup.content
  const ast = ts.createSourceFile('ticket.ts', script, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const body = ast.statements.filter((node) => !ts.isImportDeclaration(node)).map((node) => node.getText(ast)).join('\n')
  const calls = []
  const dialogs = []
  const actions = load(`${body}\nexports.canOperateOrder = canOperateOrder; exports.handleOrderAction = handleOrderAction`, {
    defineOptions: () => {},
    hasRole: () => admin,
    useTableVirtual: () => ({}),
    useTable: () => ({ getTableData: async () => {} }),
    Modal: { confirm: (options) => dialogs.push(options) },
    Message: { success: () => {} },
    batchRefundOrder: async (ids, ticket) => {
      calls.push([ids[0], ticket])
      return { data: { details: [{ success: true }] } }
    }
  })
  return { ...actions, dialogs, calls }
}

test('refunded upstream progress allows local refund but never a refresh or a duplicate credit', async () => {
  const record = { id: 'ticket-10', order_id: '567749248704057344', order_exists: true, order_status: '已退款', order_dockstatus: '1' }
  const page = ticketScreen()
  assert.equal(page.canOperateOrder(record, 'refund'), true)
  assert.equal(page.canOperateOrder(record, 'refresh'), false)
  page.handleOrderAction(record, 'refund')
  assert.equal(await page.dialogs[0].onBeforeOk(), true)
  assert.deepEqual(page.calls, [[record.order_id, record.id]])
  assert.equal(record.answer, '管理员已退款')
  assert.equal(record.status, 1)
  assert.equal(page.canOperateOrder(record, 'refund'), false)
  assert.equal(await page.dialogs[0].onBeforeOk(), false)
  assert.equal(page.calls.length, 1)
})

test('refunding needs an admin and a locally matched, unsettled order', () => {
  const record = { order_exists: true, order_status: '进行中', order_dockstatus: '1' }
  const page = ticketScreen()
  assert.equal(ticketScreen(false).canOperateOrder(record, 'refund'), false)
  assert.equal(page.canOperateOrder({ ...record, order_exists: false }, 'refund'), false)
  assert.equal(page.canOperateOrder({ ...record, order_dockstatus: undefined }, 'refund'), false)
  assert.equal(page.canOperateOrder({ ...record, order_dockstatus: '4' }, 'refund'), false)
  assert.equal(page.canOperateOrder(record, 'refresh'), true)
})
