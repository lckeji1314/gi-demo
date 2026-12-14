/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'
import * as vue from 'vue'

const source = readFileSync(new URL('../src/views/paper-service/paper-youyou/components/common/usePollTask.ts', import.meta.url), 'utf8')
const { outputText } = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
})

function setup(fetcher, options) {
  const timers = new Map()
  const exports = {}
  let dispose
  let next = 0
  runInNewContext(outputText, {
    exports,
    require: () => ({ ...vue, onUnmounted: (fn) => { dispose = fn } }),
    setTimeout(fn, ms) {
      timers.set(++next, { fn, ms })
      return next
    },
    clearTimeout(key) { timers.delete(key) }
  })
  const hook = exports.usePollTask(fetcher, options)
  const events = []
  const flush = () => new Promise((resolve) => setImmediate(resolve))
  function start(id) {
    hook.start(id, () => events.push(`${id}:done`), () => events.push(`${id}:failed`), (data) => events.push(`${id}:${data.progress}`))
  }
  async function tick() {
    for (const [key, timer] of [...timers]) {
      timers.delete(key)
      timer.fn()
    }
    await flush()
  }
  return { ...hook, timers, start, dispose, events, tick, flush }
}

test('three consecutive submissions keep independent progress, results and retries', async () => {
  const replies = {
    A: [{ status: 'processing', progress: 20 }, { status: 'processing', progress: 80 }, { status: 'completed' }],
    B: [{ status: 'queued', progress: 0 }, { status: 'failed' }],
    C: [null, { status: 'completed' }]
  }
  const h = setup(async (id) => {
    const reply = replies[id].shift()
    if (!reply) throw new Error('transient network error')
    return reply
  })
  for (const id of ['A', 'B', 'C']) {
    h.start(id)
    await h.flush()
  }
  assert.equal(h.timers.size, 3)
  await h.tick()
  assert.equal(h.polling.value, true)
  assert.equal(h.timers.size, 1)
  await h.tick()
  assert.deepEqual(h.events, ['A:20', 'B:0', 'A:80', 'B:failed', 'C:done', 'A:done'])
  assert.equal(h.polling.value, false)
  assert.equal(h.timers.size, 0)
})

test('history refresh deduplicates an active task and a late response cannot settle its replacement', async () => {
  const pending = []
  const h = setup(() => new Promise((resolve) => pending.push(resolve)))
  h.start('one')
  h.start('one')
  assert.equal(pending.length, 1)
  h.stop('one')
  h.start('one')
  pending[0]({ status: 'failed' })
  await h.flush()
  assert.equal(h.polling.value, true)
  assert.deepEqual(h.events, [])
  pending[1]({ status: 'completed' })
  await h.flush()
  assert.deepEqual(h.events, ['one:done'])
})

test('slow upstream reduces polling frequency without declaring failure or losing the result', async () => {
  let calls = 0
  const h = setup(async () => (++calls > 2 ? { status: 'completed' } : { status: 'processing', progress: calls }), { maxAttempts: 2 })
  h.start('slow')
  await h.flush()
  await h.tick()
  assert.deepEqual(h.events, ['slow:1', 'slow:2'])
  assert.equal([...h.timers.values()][0].ms, 30000)
  await h.tick()
  assert.equal(h.events.at(-1), 'slow:done')
})

test('history requests are bounded and disposal invalidates queued, pending and late starts', async () => {
  const pending = []
  const h = setup(() => new Promise((resolve) => pending.push(resolve)))
  for (let i = 0; i < 12; i++) h.start(String(i))
  assert.equal(pending.length, 4)
  pending[0]({ status: 'processing', progress: 1 })
  await h.flush()
  assert.equal(pending.length, 5)
  h.dispose()
  h.start('late')
  for (const resolve of pending) resolve({ status: 'completed' })
  await h.flush()
  assert.equal(pending.length, 5)
  assert.deepEqual(h.events, ['0:1'])
  assert.equal(h.polling.value, false)
  assert.equal(h.timers.size, 0)
})
