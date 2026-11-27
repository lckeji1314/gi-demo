/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'

// 提取真实验证入口及其依赖，隔离网络、计时和无关的手动拖动 DOM。
function loadCaptcha(t, options = {}) {
  const source = readFileSync(new URL('../src/components/PuzzleCaptcha/index.vue', import.meta.url), 'utf8')
  const script = parse(source).descriptor.scriptSetup.content
  const ast = ts.createSourceFile('puzzle-captcha.ts', script, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const declarations = new Map()
  for (const statement of ast.statements) {
    if (ts.isFunctionDeclaration(statement) && statement.name) declarations.set(statement.name.text, statement)
    if (ts.isVariableStatement(statement)) {
      for (const declaration of statement.declarationList.declarations) {
        if (ts.isIdentifier(declaration.name)) declarations.set(declaration.name.text, statement)
      }
    }
  }
  const boundaries = new Set(['props', 'emit', 'cleanupTrace', 'dictStore'])
  const selected = new Set()
  function include(name) {
    if (boundaries.has(name)) return
    const declaration = declarations.get(name)
    if (!declaration || selected.has(declaration)) return
    selected.add(declaration)
    function visit(node) {
      if (ts.isIdentifier(node)) include(node.text)
      ts.forEachChild(node, visit)
    }
    visit(declaration)
  }
  const entries = ['verify', 'verifyTurnstile', 'onTurnstileError', 'closeCaptcha']
  entries.forEach(include)
  const body = ast.statements.filter((statement) => selected.has(statement)).map((statement) => statement.getText(ast)).join('\n')
  const code = ts.transpileModule(`${body}\nexports.state = { ${entries.join(', ')}, challenge, captchaType, automaticRunning, waiting, get hasTokenWaiter() { return Boolean(tokenWaiter) } };`, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  }).outputText.replaceAll('import.meta.env.VITE_API_PREFIX', JSON.stringify('/api'))
  const exports = {}
  const errors = []
  const requests = []
  const timers = new Map()
  const props = { enabled: true, modelValue: '', scene: 'login' }
  let now = 0
  let timerId = 0
  runInNewContext(code, {
    ...vue,
    exports,
    props,
    AbortSignal,
    cleanupTrace() {},
    emit: (event, value) => {
      if (event === 'update:modelValue') props.modelValue = value
    },
    Message: { error: (message) => errors.push(message) },
    setTimeout: (callback, milliseconds) => {
      const id = ++timerId
      timers.set(id, { callback, at: now + milliseconds })
      return id
    },
    clearTimeout: (id) => timers.delete(id),
    fetchWithAuth: async (url, init) => {
      requests.push({ url, body: JSON.parse(init.body) })
      return { json: async () => options.response ?? { success: true, data: { ticket: 'verified-ticket', expiresIn: 120 } } }
    }
  })
  const state = exports.state
  state.captchaType.value = 'turnstile'
  state.challenge.value = { captchaType: 'turnstile', token: 'challenge-token', siteKey: 'test-site-key' }
  state.automaticRunning.value = true
  t.after(() => timers.clear())
  async function flush() {
    for (let i = 0; i < 8; i++) await Promise.resolve()
  }
  async function advance(milliseconds) {
    const target = now + milliseconds
    while (true) {
      const due = [...timers.entries()].filter(([, timer]) => timer.at <= target).sort((left, right) => left[1].at - right[1].at)[0]
      if (!due) break
      now = due[1].at
      timers.delete(due[0])
      due[1].callback()
      await flush()
    }
    now = target
    await flush()
  }
  return { state, errors, requests, flush, advance }
}

function observe(promise) {
  const result = { settled: false, value: undefined }
  promise.then((value) => {
    result.settled = true
    result.value = value
  })
  return result
}

test('interactive Turnstile may take longer than twenty seconds before returning a token', async (t) => {
  const captcha = loadCaptcha(t)
  const result = observe(captcha.state.verify())
  await captcha.advance(45000)
  assert.equal(result.settled, false, '父组件不能在用户仍完成交互时自行提前超时')
  assert.equal(captcha.errors.length, 0)
  captcha.state.verifyTurnstile('cloudflare-token')
  await captcha.flush()
  assert.equal(result.settled, true)
  assert.equal(result.value, 'verified-ticket')
  assert.equal(captcha.requests[0].body.token, 'cloudflare-token')
  assert.equal(captcha.state.hasTokenWaiter, false)
})

test('cancelling settles the token wait silently and leaves an immediate retry intact', async (t) => {
  const captcha = loadCaptcha(t)
  const first = observe(captcha.state.verify())
  captcha.state.closeCaptcha()
  assert.equal(captcha.state.hasTokenWaiter, false, '关闭交互必须同时结束旧的 token 等待')
  const second = observe(captcha.state.verify())
  await captcha.flush()
  assert.equal(first.settled, true)
  assert.equal(first.value, '')
  assert.equal(second.settled, false, '旧异步任务不能完成新一次验证')
  assert.equal(captcha.errors.length, 0, '用户取消不应提示超时')
  assert.equal(captcha.state.automaticRunning.value, true, '重试必须重新挂载负责 token 和超时的 Turnstile 子组件')
  captcha.state.verifyTurnstile('retry-token')
  await captcha.flush()
  assert.equal(second.value, 'verified-ticket')
  assert.equal(captcha.requests.length, 1)
})

test('the child timeout after twenty seconds settles verification and the token wait exactly once', async (t) => {
  const captcha = loadCaptcha(t)
  const result = observe(captcha.state.verify())
  await captcha.advance(45000)
  assert.equal(result.settled, false)
  captcha.state.onTurnstileError('安全验证超时，请重新提交')
  await captcha.flush()
  assert.equal(result.settled, true)
  assert.equal(result.value, '')
  assert.equal(captcha.state.hasTokenWaiter, false)
  assert.deepEqual(captcha.errors, ['安全验证超时，请重新提交'])
  assert.equal(captcha.requests.length, 0)
})

test('server verification failure settles once without leaving a pending token waiter', async (t) => {
  const captcha = loadCaptcha(t, { response: { success: false, message: '验证已失效' } })
  const result = observe(captcha.state.verify())
  captcha.state.verifyTurnstile('rejected-token')
  await captcha.flush()
  assert.equal(result.settled, true)
  assert.equal(result.value, '')
  assert.equal(captcha.state.hasTokenWaiter, false)
  assert.deepEqual(captcha.errors, ['验证已失效'])
})
