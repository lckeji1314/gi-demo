/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { webcrypto } from 'node:crypto'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'
import * as vue from 'vue'

const source = readFileSync(new URL('../src/views/order/match-submit/useMatchJobs.ts', import.meta.url), 'utf8')
const output = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS } }).outputText
const task = (overrides = {}) => ({
  jobId: 'job-1',
  cid: 6546,
  status: 'running',
  total: 2000,
  processed: 500,
  successCnt: 480,
  failedCnt: 20,
  totalCost: '420.096',
  message: '',
  createdAt: '2026-11-24T12:00:00Z',
  updatedAt: '2026-11-24T12:01:00Z',
  ...overrides
})
const detail = (job = task(), overrides = {}) => ({ data: { job, results: [], total: job.total, page: 1, pageSize: 50, ...overrides } })
const tick = () => new Promise((resolve) => setImmediate(resolve))

function fixture(overrides = {}, stored = new Map()) {
  const uid = vue.ref(42)
  const hooks = { mounted: [], activated: [], deactivated: [], unmounted: [] }
  const timers = new Map()
  let timerID = 0
  const api = {
    createMatchJob: async () => ({ data: task() }),
    getMatchJob: async () => detail(task({ status: 'completed' })),
    listMatchJobs: async () => ({ data: [task()] }),
    retryMatchJob: async () => ({ data: task() }),
    ...overrides
  }
  const exports = {}
  runInNewContext(output, {
    exports,
    AbortController,
    TextEncoder,
    crypto: webcrypto,
    setTimeout(fn, delay) {
      const id = ++timerID
      timers.set(id, { fn, delay })
      return id
    },
    clearTimeout(id) { timers.delete(id) },
    sessionStorage: { getItem: (key) => stored.get(key) || null, setItem: (key, value) => stored.set(key, value) },
    require(name) {
      if (name === '@/apis/order/match-job') return api
      if (name === 'vue') {
        return {
          ...vue,
          onMounted: (fn) => hooks.mounted.push(fn),
          onActivated: (fn) => hooks.activated.push(fn),
          onDeactivated: (fn) => hooks.deactivated.push(fn),
          onUnmounted: (fn) => hooks.unmounted.push(fn)
        }
      }
      throw new Error(`Unexpected dependency ${name}`)
    }
  })
  return { state: exports.useMatchJobs(() => uid.value), hooks, timers, stored, api, uid }
}

test('lost submit response reuses request ID, including after reload, without storing credentials', async () => {
  const requests = []
  const stored = new Map()
  const inputs = [{ school: 'auto', account: 'fixture-account', password: 'fixture-secret', course: 'course' }]
  const first = fixture({ createMatchJob: async (payload) => {
    requests.push(payload)
    throw new Error('response lost')
  } }, stored)
  assert.equal(await first.state.submit(6546, inputs), null)
  await first.state.submit(6546, inputs)
  assert.equal(requests[0].requestId, requests[1].requestId)
  const second = fixture({ createMatchJob: async (payload) => {
    requests.push(payload)
    return { data: task() }
  } }, stored)
  assert.ok(await second.state.submit(6546, inputs))
  assert.equal(requests[2].requestId, requests[0].requestId)
  const saved = [...stored.values()].join(' ')
  assert.ok(!saved.includes('fixture-secret') && !saved.includes('fixture-account'))
  assert.ok(saved.includes(requests[0].requestId))
  first.hooks.unmounted.forEach((fn) => fn())
  second.hooks.unmounted.forEach((fn) => fn())
})

test('poll failure preserves running task, retries with backoff, then recovers', async () => {
  let calls = 0
  const f = fixture({ getMatchJob: async () => {
    calls++
    if (calls === 2) throw new Error('offline')
    return detail(task({ processed: calls === 1 ? 500 : 600 }))
  } })
  f.state.selectedJobId.value = 'job-1'
  await f.state.refresh()
  assert.equal(f.state.job.value.processed, 500)
  assert.equal([...f.timers.values()][0].delay, 2000)
  await f.state.refresh()
  assert.equal(f.state.job.value.status, 'running')
  assert.equal(f.state.job.value.processed, 500)
  assert.ok(f.state.queryError.value)
  assert.equal([...f.timers.values()][0].delay, 4000)
  await f.state.refresh()
  assert.equal(f.state.job.value.processed, 600)
  assert.equal(f.state.queryError.value, '')
  assert.equal([...f.timers.values()][0].delay, 2000)
  f.hooks.unmounted.forEach((fn) => fn())
  assert.equal(f.timers.size, 0)
})

test('changing selected task ignores late responses and keeps result pages scoped', async () => {
  const requests = []
  const f = fixture({ getMatchJob: (id, page, pageSize, status, signal) => new Promise((resolve) => requests.push({ id, page, pageSize, status, signal, resolve })) })
  f.state.selectJob('old-job')
  f.state.selectJob('new-job')
  assert.equal(requests[0].signal.aborted, true)
  requests[1].resolve(detail(task({ jobId: 'new-job', status: 'completed' })))
  await tick()
  requests[0].resolve(detail(task({ jobId: 'old-job', status: 'completed' })))
  await tick()
  assert.equal(f.state.job.value.jobId, 'new-job')
  f.state.changePageSize(100)
  assert.equal(requests[2].page, 1)
  assert.equal(requests[2].pageSize, 100)
  f.hooks.deactivated.forEach((fn) => fn())
  assert.equal(requests[2].signal.aborted, true)
  assert.equal(f.timers.size, 0)
})

test('mount restores recent task and successful rows are not resubmitted on retry', async () => {
  let retried = ''
  let submitted = 0
  const f = fixture({
    createMatchJob: async () => {
      submitted++
      return { data: task() }
    },
    getMatchJob: async () => detail(task({ status: 'completed' })),
    retryMatchJob: async (id) => {
      retried = id
      return { data: task() }
    }
  })
  f.hooks.mounted.forEach((fn) => fn())
  await tick()
  assert.equal(f.state.selectedJobId.value, 'job-1')
  assert.equal(f.state.canRetry.value, true)
  assert.equal(await f.state.retry(), true)
  assert.equal(retried, 'job-1')
  assert.equal(submitted, 0)
  f.state.job.value = task({ status: 'running' })
  assert.equal(f.state.canRetry.value, false)
  f.hooks.unmounted.forEach((fn) => fn())
})

test('switching users clears retained task data and ignores previous user responses', async () => {
  const requests = []
  let resolveSubmit
  const f = fixture({
    createMatchJob: async () => new Promise((resolve) => { resolveSubmit = resolve }),
    getMatchJob: (id, page, pageSize, status, signal) => new Promise((resolve) => requests.push({ signal, resolve })),
    listMatchJobs: async () => ({ data: [] })
  })
  f.state.jobs.value = [task()]
  f.state.selectJob('job-1')
  f.state.results.value = [{ account: 'old-user-account' }]
  const submission = f.state.submit(6546, [{ school: 'auto', account: 'fixture', password: 'secret', course: 'course' }])
  for (let i = 0; i < 20; i++) {
    await tick()
    if (resolveSubmit) break
  }
  assert.equal(typeof resolveSubmit, 'function')
  f.uid.value = 43
  assert.equal(f.state.jobs.value.length, 0)
  assert.equal(f.state.job.value, null)
  assert.equal(f.state.results.value.length, 0)
  assert.equal(f.state.selectedJobId.value, '')
  assert.equal(requests[0].signal.aborted, true)
  requests[0].resolve(detail(task()))
  resolveSubmit({ data: task() })
  assert.equal(await submission, null)
  await tick()
  assert.equal(f.state.jobs.value.length, 0)
  assert.equal(f.state.job.value, null)
  assert.equal(f.state.selectedJobId.value, '')
  f.hooks.unmounted.forEach((fn) => fn())
})

test('failure filter requests server-side rows from page one and uses filtered total', async () => {
  const requests = []
  const failedRows = [{ index: 1951, account: 'failed-account', status: 'failed', msg: '查课超时' }]
  const f = fixture({ getMatchJob: async (id, page, pageSize, status) => {
    requests.push({ id, page, pageSize, status })
    return detail(task({ total: 2001, failedCnt: 75 }), { results: status === 'failed' ? failedRows : [], total: status === 'failed' ? 75 : 2001 })
  } })
  f.state.selectedJobId.value = 'job-1'
  f.state.page.value = 20
  f.state.changeResultStatus('failed')
  await tick()
  assert.equal(requests[0].status, 'failed')
  assert.equal(requests[0].page, 1)
  assert.equal(f.state.resultTotal.value, 75)
  assert.equal(f.state.job.value.total, 2001)
  assert.equal(f.state.results.value[0].account, 'failed-account')
  f.state.changePage(2)
  await tick()
  assert.equal(requests[1].status, 'failed')
  assert.equal(requests[1].page, 2)
  f.state.changePageSize(100)
  await tick()
  assert.equal(requests[2].page, 1)
  assert.equal(requests[2].pageSize, 100)
  assert.equal(requests[2].status, 'failed')
  f.state.selectJob('job-2')
  await tick()
  assert.equal(requests[3].id, 'job-2')
  assert.equal(requests[3].page, 1)
  assert.equal(requests[3].status, '')
  f.hooks.unmounted.forEach((fn) => fn())
})

test('filter change aborts prior page and ignores its late all-results response', async () => {
  const requests = []
  const f = fixture({ getMatchJob: (id, page, pageSize, status, signal) => new Promise((resolve) => requests.push({ status, signal, resolve })) })
  f.state.selectJob('job-1')
  f.state.changeResultStatus('failed')
  assert.equal(requests[0].signal.aborted, true)
  requests[1].resolve(detail(task(), { total: 1, results: [{ account: 'failed-account', status: 'failed' }] }))
  await tick()
  requests[0].resolve(detail(task(), { total: 2000, results: [{ account: 'wrong-all-page', status: 'success' }] }))
  await tick()
  assert.equal(f.state.resultTotal.value, 1)
  assert.equal(f.state.results.value[0].account, 'failed-account')
  assert.equal(f.state.resultStatus.value, 'failed')
  f.hooks.unmounted.forEach((fn) => fn())
})

test('retry resets failure page and accepts no remaining failed rows', async () => {
  const requests = []
  const f = fixture({
    getMatchJob: async (id, page, pageSize, status) => {
      requests.push({ page, status })
      return detail(task({ failedCnt: 0, processed: 1951 }), { total: 0, results: [] })
    },
    retryMatchJob: async () => ({ data: task({ failedCnt: 0, processed: 1951 }) })
  })
  f.state.selectedJobId.value = 'job-1'
  f.state.job.value = task({ status: 'completed', failedCnt: 75 })
  f.state.resultStatus.value = 'failed'
  f.state.resultTotal.value = 75
  f.state.page.value = 2
  assert.equal(await f.state.retry(), true)
  assert.equal(requests[0].page, 1)
  assert.equal(requests[0].status, 'failed')
  assert.equal(f.state.resultTotal.value, 0)
  assert.equal(f.state.results.value.length, 0)
  assert.equal(f.state.job.value.status, 'running')
  f.hooks.unmounted.forEach((fn) => fn())
})

test('shrinking filtered result during polling returns to first page', async () => {
  const requests = []
  const f = fixture({ getMatchJob: async (id, page, pageSize, status) => {
    requests.push({ page, status })
    return detail(task({ status: 'completed' }), { total: 1, results: page === 1 ? [{ account: 'remaining-failure', status: 'failed' }] : [] })
  } })
  f.state.selectedJobId.value = 'job-1'
  f.state.resultStatus.value = 'failed'
  f.state.page.value = 2
  await f.state.refresh()
  assert.equal(f.state.page.value, 1)
  assert.equal(f.state.resultTotal.value, 1)
  const scheduled = [...f.timers.values()][0]
  assert.equal(scheduled.delay, 1)
  await scheduled.fn()
  await tick()
  assert.equal(requests[1].page, 1)
  assert.equal(requests[1].status, 'failed')
  assert.equal(f.state.results.value[0].account, 'remaining-failure')
  f.hooks.unmounted.forEach((fn) => fn())
})
