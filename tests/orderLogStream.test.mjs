/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

const source = readFileSync(new URL('../src/views/order/list/utils/logStream.ts', import.meta.url), 'utf8')
const exports = {}
runInNewContext(ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS } }).outputText, { exports })
const { createLogStreamParser, formatOrderLogTimestamp, getOrderLogEntries } = exports

test('formats ISO timestamps without T, timezone or milliseconds', () => {
  assert.equal(formatOrderLogTimestamp('2026-10-15T20:59:58+08:00'), '2026-10-15 20:59:58')
  assert.equal(formatOrderLogTimestamp('2026-10-15T20:59:58.123Z'), '2026-10-15 20:59:58')
  assert.equal(formatOrderLogTimestamp('2026-10-15 20:59:58'), '2026-10-15 20:59:58')
})

test('fragmented SSE preserves batch IDs, CRLF, multiline data and ignores keep-alive', () => {
  const events = []
  const parse = createLogStreamParser((event) => events.push(event))
  const wire = ': keep-alive\r\n\r\nevent: connected\ndata: {"connected":true}\n\nid: 9007199254740993\r\nevent: message\r\ndata: {"entries":\r\ndata: [{"id":"7","orderId":"A","message":"历史日志"}]}\r\n\r\nevent: error\ndata:{"message":"暂不可用"}\n\n'
  for (const char of wire) parse(char)
  assert.equal(events.length, 3)
  assert.equal(events[1].id, '9007199254740993')
  assert.equal(events[1].type, 'message')
  assert.equal(getOrderLogEntries(JSON.parse(events[1].data), 'A')[0].message, '历史日志')
  assert.equal(events[2].type, 'error')
})

test('does not emit partial records or turn connection events into logs', () => {
  const events = []
  const parse = createLogStreamParser((event) => events.push(event))
  parse('event: message\ndata: {"entries":[]}\n')
  assert.equal(events.length, 0)
  parse('\n: ping\n\nevent: connected\ndata: {"connected":true}\n\n')
  assert.equal(events.length, 2)
  assert.equal(getOrderLogEntries(JSON.parse(events[0].data), 'A').length, 0)
  assert.equal(getOrderLogEntries(JSON.parse(events[1].data), 'A').length, 0)
})

test('only accepts the selected order and renders messages as unmodified text', () => {
  const entries = getOrderLogEntries({ entries: [
    { id: 1, orderId: 'A', message: '<img src=x onerror=alert(1)>' },
    { id: 2, orderId: 'B', message: '其他订单' },
    { orderId: 'A', message: '无 ID' },
    { id: 3, orderId: 'A', message: null },
    null
  ] }, 'A')
  assert.equal(entries.length, 1)
  assert.equal(entries[0].message, '<img src=x onerror=alert(1)>')
  assert.equal(getOrderLogEntries(null, 'A').length, 0)
})
