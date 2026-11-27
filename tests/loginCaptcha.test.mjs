/* eslint-disable test/no-import-node-test */
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'

function transpile(source) {
  return ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 }
  }).outputText
}

const requirement = (required) => ({ data: { required, failures: required ? 3 : 0, threshold: 3, automatic: false } })

function deferred() {
  let resolve
  let reject
  const promise = new Promise((done, fail) => {
    resolve = done
    reject = fail
  })
  return { promise, resolve, reject }
}

// 执行完整页面 setup，保留真实 Vue watch/computed；仅隔离 API、浏览器与组件依赖。
function loadLogin(t, options = {}) {
  const source = readFileSync(new URL('../src/views/login/index.vue', import.meta.url), 'utf8')
  const script = parse(source).descriptor.scriptSetup.content
  const ast = ts.createSourceFile('login.ts', script, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const body = ast.statements.filter((statement) => !ts.isImportDeclaration(statement)).map((statement) => statement.getText(ast)).join('\n')
  const exports = {}
  const mounted = []
  const unmounted = []
  const requests = []
  const submissions = []
  const captchaCalls = { refresh: 0, prefetch: 0, verify: 0 }
  const timers = new Map()
  let nextTimer = 0
  const storage = new Map(options.username ? [['__REMEMBER_USER__', options.username]] : [])
  const scope = vue.effectScope()
  scope.run(() => runInNewContext(transpile(`${body}\nexports.state = { form, captchaRef, captchaRequired, canLogin, login, refreshCaptchaRequirement };`), {
    ...vue,
    exports,
    defineOptions() {},
    useTemplateRef: () => vue.ref(),
    onMounted: (callback) => mounted.push(callback),
    onBeforeUnmount: (callback) => unmounted.push(callback),
    onUnmounted: (callback) => unmounted.push(callback),
    setTimeout: (callback) => {
      const id = ++nextTimer
      timers.set(id, callback)
      return id
    },
    clearTimeout: (id) => timers.delete(id),
    localStorage: { getItem: (key) => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value), removeItem: (key) => storage.delete(key) },
    useRouter: () => ({ push() {}, currentRoute: vue.ref({ query: {} }) }),
    useTabsStore: () => ({ reset() {} }),
    useDictStore: () => ({ getDictOptions: () => [], getDictData: async () => {} }),
    useUserStore: () => ({
      login: async (payload) => {
        submissions.push(payload)
        return options.login?.(payload)
      }
    }),
    useLoading: () => {
      const loading = vue.ref(false)
      return {
        loading,
        setLoading: (value) => { loading.value = value }
      }
    },
    isPasskeySupported: () => false,
    getLoginCaptchaRequirement: (username) => {
      requests.push(username)
      return options.requirement?.(username) ?? Promise.resolve(requirement(false))
    },
    Message: { error() {}, info() {} }
  }))
  const state = exports.state
  state.captchaRef.value = {
    get showTrigger() { return options.captchaType !== 'turnstile' && state.captchaRequired.value },
    refresh() {
      captchaCalls.refresh++
      state.form.captchaTicket = ''
    },
    prefetch() { captchaCalls.prefetch++ },
    verify: async () => {
      captchaCalls.verify++
      return options.captchaType === 'turnstile' ? 'automatic-ticket' : state.captchaRequired.value ? state.form.captchaTicket : ''
    }
  }
  t.after(() => {
    unmounted.forEach((callback) => callback())
    scope.stop()
    timers.clear()
  })
  async function flush() {
    for (let i = 0; i < 6; i++) {
      await vue.nextTick()
      const current = [...timers.values()]
      timers.clear()
      current.forEach((callback) => callback())
      await Promise.resolve()
    }
  }
  return {
    ...state,
    requests,
    submissions,
    captchaCalls,
    flush,
    mount: async () => {
      await Promise.all(mounted.map((callback) => callback()))
      await flush()
    }
  }
}

test('first visit without a remembered account queries IP status and permits captcha-free login', async (t) => {
  const page = loadLogin(t)
  await page.mount()
  assert.ok(page.requests.includes(''), '首次挂载应查询空账号对应的 IP 验证码状态')
  assert.equal(page.captchaRequired.value, false)
  page.form.username = 'alice'
  page.form.password = 'password'
  page.form.agreement = true
  await page.flush()
  assert.ok(page.requests.includes('alice'), '输入账号后应重新查询')
  assert.equal(page.canLogin.value, true)
  await page.login()
  assert.equal(page.submissions.length, 1)
  assert.equal(page.submissions[0].captcha_ticket, '')
})

test('a remembered account is restored before its first requirement query', async (t) => {
  const page = loadLogin(t, { username: 'remembered-account' })
  await page.mount()
  assert.equal(page.form.username, 'remembered-account')
  assert.ok(page.requests.length > 0)
  assert.ok(page.requests.every((username) => username === 'remembered-account'))
  page.form.password = 'password'
  assert.equal(page.captchaRequired.value, false)
  assert.equal(page.canLogin.value, true)
})

test('switching accounts refreshes requirement and discards the previous captcha ticket', async (t) => {
  const page = loadLogin(t, { username: 'risky', requirement: async (username) => requirement(username === 'risky') })
  await page.mount()
  assert.equal(page.captchaRequired.value, true)
  page.form.captchaTicket = 'old-account-ticket'
  page.form.username = 'normal'
  await page.flush()
  assert.ok(page.requests.includes('normal'))
  assert.equal(page.form.captchaTicket, '')
  assert.equal(page.captchaRequired.value, false)
  page.form.username = 'risky'
  await page.flush()
  assert.equal(page.captchaRequired.value, true)
})

test('third password failure enables captcha for the following attempt', async (t) => {
  let failures = 0
  const page = loadLogin(t, {
    username: 'alice',
    requirement: async () => requirement(failures >= 3),
    login: async () => {
      failures++
      throw new Error('用户名或密码错误')
    }
  })
  await page.mount()
  page.form.password = 'wrong-password'
  page.form.agreement = true
  for (let attempt = 1; attempt <= 3; attempt++) {
    assert.equal(page.captchaRequired.value, false)
    assert.equal(page.canLogin.value, true)
    await page.login()
    await page.flush()
    assert.equal(failures, attempt)
  }
  assert.equal(page.captchaRequired.value, true)
  assert.equal(page.canLogin.value, false)
  assert.ok(page.submissions.every((payload) => payload.captcha_ticket === ''))
  page.form.captchaTicket = 'fourth-attempt-ticket'
  assert.equal(page.canLogin.value, true)
  await page.login()
  await page.flush()
  assert.equal(failures, 4)
  assert.equal(page.submissions[3].captcha_ticket, 'fourth-attempt-ticket')
})

test('slow responses from previous accounts cannot replace the current requirement', async (t) => {
  const pending = new Map()
  const page = loadLogin(t, {
    requirement: (username) => {
      if (!username) return Promise.resolve(requirement(false))
      const request = deferred()
      pending.set(username, request)
      return request.promise
    }
  })
  await page.mount()
  page.form.username = 'old-account'
  await page.flush()
  assert.ok(pending.has('old-account'), '账号变化应发起查询')
  page.form.username = 'current-account'
  await page.flush()
  pending.get('current-account').resolve(requirement(true))
  await page.flush()
  pending.get('old-account').resolve(requirement(false))
  await page.flush()
  assert.equal(page.captchaRequired.value, true)
})

test('switching A to B and back to A invalidates the first A request', async (t) => {
  const pending = []
  const page = loadLogin(t, {
    requirement: (username) => {
      if (!username) return Promise.resolve(requirement(false))
      const request = deferred()
      pending.push({ username, ...request })
      return request.promise
    }
  })
  await page.mount()
  for (const username of ['alice', 'bob', 'alice']) {
    page.form.username = username
    await page.flush()
  }
  assert.equal(pending.length, 3)
  pending[2].resolve(requirement(true))
  await page.flush()
  pending[0].resolve(requirement(false))
  pending[1].resolve(requirement(false))
  await page.flush()
  assert.equal(page.captchaRequired.value, true)
})

test('a failed requirement query falls back to requiring captcha', async (t) => {
  let fail = false
  const page = loadLogin(t, {
    username: 'alice',
    requirement: async () => {
      if (fail) throw new Error('network unavailable')
      return requirement(false)
    }
  })
  await page.mount()
  assert.equal(page.captchaRequired.value, false)
  fail = true
  await page.refreshCaptchaRequirement()
  await page.flush()
  assert.equal(page.captchaRequired.value, true)
})

test('an invalid requirement response cannot silently disable captcha', async (t) => {
  let invalid = false
  const page = loadLogin(t, { username: 'alice', requirement: async () => invalid ? { data: {} } : requirement(false) })
  await page.mount()
  assert.equal(page.captchaRequired.value, false)
  invalid = true
  await page.refreshCaptchaRequirement()
  await page.flush()
  assert.equal(page.captchaRequired.value, true)
})

test('login remains disabled while an account requirement is being resolved', async (t) => {
  const pending = deferred()
  const page = loadLogin(t, { username: 'alice', requirement: async (username) => username === 'bob' ? pending.promise : requirement(false) })
  await page.mount()
  page.form.password = 'password'
  assert.equal(page.canLogin.value, true)
  page.form.username = 'bob'
  assert.equal(page.canLogin.value, false, '防抖等待期间也不能沿用旧账号状态登录')
  await page.flush()
  assert.equal(page.canLogin.value, false)
  pending.resolve(requirement(false))
  await page.flush()
  assert.equal(page.canLogin.value, true)
})

test('submission rechecks a newly reached threshold before sending credentials', async (t) => {
  let required = false
  const page = loadLogin(t, { username: 'alice', requirement: async () => requirement(required) })
  await page.mount()
  page.form.password = 'password'
  page.form.agreement = true
  assert.equal(page.canLogin.value, true)
  required = true
  await page.login()
  assert.equal(page.captchaRequired.value, true)
  assert.equal(page.submissions.length, 0, '阈值变化后不能沿用旧的免验证码状态提交')
  page.form.captchaTicket = 'fresh-ticket'
  await page.login()
  assert.equal(page.submissions.length, 1)
  assert.equal(page.submissions[0].captcha_ticket, 'fresh-ticket')
})

test('Turnstile prefetch survives account changes and submit requirement refreshes', async (t) => {
  const page = loadLogin(t, {
    captchaType: 'turnstile',
    requirement: async () => ({ data: { required: false, failures: 0, threshold: 0, automatic: true } })
  })
  await page.mount()
  assert.equal(page.captchaCalls.prefetch, 1)
  const initialRefreshes = page.captchaCalls.refresh
  page.form.username = 'alice'
  page.form.password = 'password'
  page.form.agreement = true
  await page.flush()
  const afterTyping = page.captchaCalls.refresh
  await page.login()
  assert.deepEqual([afterTyping, page.captchaCalls.refresh], [initialRefreshes, initialRefreshes], '账号查询及提交前复查不能丢弃已预热的自动验证')
  assert.equal(page.captchaCalls.verify, 1)
  assert.equal(page.submissions[0].captcha_ticket, 'automatic-ticket')
})

test('Turnstile still verifies automatically when the login threshold is not reached', async () => {
  const source = readFileSync(new URL('../src/components/PuzzleCaptcha/index.vue', import.meta.url), 'utf8')
  const script = parse(source).descriptor.scriptSetup.content
  const ast = ts.createSourceFile('captcha.ts', script, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const verify = ast.statements.find((statement) => ts.isFunctionDeclaration(statement) && statement.name?.text === 'verify')
  assert.ok(verify)
  const exports = {}
  let automaticCalls = 0
  runInNewContext(transpile(`let pendingVerification; ${verify.getText(ast)}; exports.verify = verify; exports.complete = (ticket: string) => pendingVerification.resolve(ticket);`), {
    exports,
    props: { enabled: false, modelValue: '' },
    captchaType: vue.ref('turnstile'),
    verified: vue.ref(false),
    runAutomatic: () => { automaticCalls++ },
    loadChallenge: () => assert.fail('Turnstile 不应要求手动图形验证码')
  })
  const result = exports.verify()
  assert.equal(automaticCalls, 1)
  exports.complete('automatic-ticket')
  assert.equal(await result, 'automatic-ticket')
})
