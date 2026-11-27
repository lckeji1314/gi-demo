/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'

// 执行真实组件 setup、watch 和第三方回调，仅替换 Turnstile 引擎及浏览器边界。
function loadCaptcha(t, overrides = {}) {
  const source = readFileSync(new URL('../src/components/TurnstileCaptcha/index.vue', import.meta.url), 'utf8')
  const script = parse(source).descriptor.scriptSetup.content
  const ast = ts.createSourceFile('turnstile.ts', script, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const body = ast.statements.filter((statement) => !ts.isImportDeclaration(statement)).map((statement) => statement.getText(ast)).join('\n')
  const code = ts.transpileModule(`${body}\nexports.state = { container, interactive };`, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  }).outputText
  const props = vue.reactive({ siteKey: 'test-site-key', scene: 'login', verifying: false, waiting: false, runId: 0, ...overrides })
  const exports = {}
  const mounted = []
  const unmounted = []
  const events = []
  const timers = new Map()
  const calls = { focus: 0, render: 0, execute: [], reset: [], remove: [] }
  let callbacks
  let timerId = 0
  let disposed = false
  const engine = {
    render: (_container, options) => {
      calls.render++
      callbacks = options
      return 'test-widget'
    },
    execute: (id) => calls.execute.push(id),
    reset: (id) => calls.reset.push(id),
    remove: (id) => calls.remove.push(id)
  }
  const scope = vue.effectScope()
  scope.run(() => runInNewContext(code, {
    ...vue,
    exports,
    defineProps: () => props,
    defineEmits: () => (...args) => events.push(args),
    loadTurnstile: async () => engine,
    onMounted: (callback) => mounted.push(callback),
    onBeforeUnmount: (callback) => unmounted.push(callback),
    document: { body: { getAttribute: () => null } },
    setTimeout: (callback, milliseconds) => {
      const id = ++timerId
      timers.set(id, { callback, milliseconds })
      return id
    },
    clearTimeout: (id) => timers.delete(id)
  }))
  const state = exports.state
  state.container.value = {
    focus: () => { calls.focus++ }
  }
  async function flush() {
    await vue.nextTick()
    await vue.nextTick()
  }
  function unmount() {
    if (disposed) return
    disposed = true
    unmounted.forEach((callback) => callback())
    state.container.value = undefined
    scope.stop()
  }
  t.after(unmount)
  function trigger(name, ...args) {
    assert.equal(typeof callbacks?.[name], 'function', `Turnstile 回调不存在：${name}`)
    callbacks[name](...args)
  }
  return {
    ...state,
    props,
    calls,
    events,
    trigger,
    flush,
    unmount,
    timeouts: () => [...timers.values()].map((timer) => timer.milliseconds),
    mount: async () => {
      await Promise.all(mounted.map((callback) => callback()))
      await flush()
    }
  }
}

test('an interactive challenge detected during prewarm activates when the user later submits', async (t) => {
  const captcha = loadCaptcha(t)
  await captcha.mount()
  assert.deepEqual(captcha.timeouts(), [240000])
  captcha.trigger('before-interactive-callback')
  await captcha.flush()
  assert.equal(captcha.interactive.value, true)
  assert.equal(captcha.calls.focus, 0, '预热阶段不能抢焦点')
  captcha.props.waiting = true
  await captcha.flush()
  assert.deepEqual(captcha.timeouts(), [120000], '迟到的等待状态也应启用交互验证期限')
  assert.equal(captcha.calls.focus, 1)
  assert.equal(captcha.calls.render, 1, '进入等待状态不应重建已有挑战')
})

test('an interactive callback after submission activates the same deadline and focus', async (t) => {
  const captcha = loadCaptcha(t, { waiting: true })
  await captcha.mount()
  assert.deepEqual(captcha.timeouts(), [30000])
  captcha.trigger('before-interactive-callback')
  await captcha.flush()
  assert.deepEqual(captcha.timeouts(), [120000])
  assert.equal(captcha.calls.focus, 1)
  captcha.trigger('after-interactive-callback')
  await captcha.flush()
  assert.equal(captcha.interactive.value, false)
  assert.deepEqual(captcha.timeouts(), [30000])
  assert.equal(captcha.calls.focus, 1)
})

test('cancelling before the next tick does not focus a hidden challenge', async (t) => {
  const captcha = loadCaptcha(t, { waiting: true })
  await captcha.mount()
  captcha.trigger('before-interactive-callback')
  captcha.props.waiting = false
  await captcha.flush()
  assert.equal(captcha.calls.focus, 0, '取消后排队中的聚焦必须失效')
  assert.equal(captcha.calls.render, 1)
  assert.deepEqual(captcha.calls.remove, [])
  assert.deepEqual(captcha.events, [])
})

test('cancelling an active challenge keeps the warmed widget and emits no failure', async (t) => {
  const captcha = loadCaptcha(t, { waiting: true })
  await captcha.mount()
  captcha.trigger('before-interactive-callback')
  await captcha.flush()
  captcha.props.waiting = false
  await captcha.flush()
  assert.equal(captcha.calls.focus, 1)
  assert.equal(captcha.calls.render, 1)
  assert.deepEqual(captcha.calls.remove, [])
  assert.deepEqual(captcha.calls.reset, [])
  assert.deepEqual(captcha.events, [])
})

test('unmount removes the widget, clears its deadline and ignores late callbacks', async (t) => {
  const captcha = loadCaptcha(t, { waiting: true })
  await captcha.mount()
  captcha.trigger('before-interactive-callback')
  captcha.unmount()
  captcha.trigger('before-interactive-callback')
  captcha.trigger('callback', 'late-token')
  captcha.trigger('error-callback')
  await captcha.flush()
  assert.deepEqual(captcha.calls.remove, ['test-widget'])
  assert.deepEqual(captcha.timeouts(), [])
  assert.equal(captcha.calls.focus, 0)
  assert.deepEqual(captcha.events, [])
})

test('silent verification completes without moving focus or opening an interactive challenge', async (t) => {
  const captcha = loadCaptcha(t)
  await captcha.mount()
  captcha.props.waiting = true
  await captcha.flush()
  captcha.trigger('callback', 'silent-token')
  await captcha.flush()
  assert.equal(captcha.calls.focus, 0)
  assert.equal(captcha.interactive.value, false)
  assert.deepEqual(captcha.timeouts(), [])
  assert.deepEqual(captcha.events, [['verified', 'silent-token']])
})
