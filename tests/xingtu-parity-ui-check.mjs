import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { createRequire } from 'node:module'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

// Run with node tests/xingtu-parity-ui-check.mjs. All API traffic is mocked.
// PLAYWRIGHT_MODULE_PATH can point to an existing Playwright installation.
async function main() {
  const repo = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const output = path.join(repo, '.codex/tmp/xingtu-parity-validation')
  const require = createRequire(path.join(repo, 'package.json'))
  const pkg = (name) => import(pathToFileURL(require.resolve(name)).href)
  let playwrightPath = process.env.PLAYWRIGHT_MODULE_PATH
  if (!playwrightPath) {
    try {
      playwrightPath = require.resolve('playwright')
    } catch {
      playwrightPath = path.resolve(repo, '../killer-ui-validation/node_modules/playwright/index.mjs')
    }
  }
  const { chromium } = await import(pathToFileURL(playwrightPath).href)
  const { createServer } = await pkg('vite')
  const vue = (await pkg('@vitejs/plugin-vue')).default
  const AutoImport = (await pkg('unplugin-auto-import/vite')).default
  await fs.mkdir(output, { recursive: true })
  const report = (message) => process.stdout.write(`${message}\n`)

  const entry = `
import { createApp, h, onMounted, ref } from 'vue'
import { createPinia } from 'pinia'
import Arco, { Button, Modal, Drawer } from '@arco-design/web-vue'
import OrderModal from '/src/views/campus-sports/xingtu-sports/components/order-modal.vue'
import BatchOrderModal from '/src/views/campus-sports/xingtu-sports/components/batch-order-modal.vue'
import ToolsDrawer from '/src/views/campus-sports/xingtu-sports/components/tools-drawer.vue'
import { getProjects } from '/src/apis/campus-sports/xingtu/index.ts'
import '@arco-design/web-vue/dist/arco.css'
import '/src/styles/index.scss'
import '/src/styles/arco-ui/index.less'
const app = createApp({ setup() {
  const modal = ref(), batchModal = ref(), tools = ref(), projects = ref([])
  onMounted(async () => { projects.value = (await getProjects()).data })
  return () => h('main', { style: { padding: '16px' } }, [
    h(Button, { disabled: !projects.value.length, onClick: () => modal.value.add() }, () => '添加订单'),
    h(Button, { disabled: !projects.value.length, onClick: () => batchModal.value.add() }, () => '批量下单'),
    h(Button, { disabled: !projects.value.length, onClick: () => tools.value.open() }, () => '工具箱'),
    h(OrderModal, { ref: modal, projects: projects.value }),
    h(BatchOrderModal, { ref: batchModal, projects: projects.value }),
    h(ToolsDrawer, { ref: tools, projects: projects.value })
  ])
} })
app.use(createPinia()); app.use(Arco)
app.directive('mobile-tabs', {})
Modal._context = app._context; Drawer._context = app._context
app.mount('#app')
`
  const mockHTTP = `
async function request({ url, method = 'get', params, data, signal }) {
  const query = params ? '?' + new URLSearchParams(params) : ''
  const response = await fetch('/mock' + url + query, {
    method: method.toUpperCase(), signal, headers: { 'Content-Type': 'application/json' },
    body: data ? JSON.stringify(data) : undefined
  })
  const value = await response.json()
  if (!value.success) throw new Error(value.message)
  return value
}
export default { get: (url, params, config = {}) => request({ url, params, ...config }),
  post: (url, data, config = {}) => request({ url, data, method: 'post', ...config }), request }
export const http = {}; export const getToken = () => ''
export const executeTokenRefresh = async () => ''; export const fetchWithAuth = fetch
`
  const server = await createServer({
    configFile: false,
    envFile: false,
    root: repo,
    cacheDir: path.join(output, 'vite-cache'),
    optimizeDeps: { entries: [], include: ['vue', '@arco-design/web-vue', 'dayjs', '@vueuse/core', 'pinia'] },
    server: { host: '127.0.0.1', port: 5187, strictPort: true, hmr: false },
    resolve: { alias: [
      { find: '@/utils/http', replacement: '/xingtu-parity-http.js' },
      { find: /^@\/hooks$/, replacement: path.join(repo, 'src/hooks/useDevice.ts') },
      { find: '@', replacement: path.join(repo, 'src') }
    ], dedupe: ['vue', '@arco-design/web-vue'] },
    css: { preprocessorMaxWorkers: 0, preprocessorOptions: { scss: { additionalData: '@use "@/styles/var.scss" as *;' } } },
    plugins: [{
      name: 'xingtu-parity-mock',
      configureServer(vite) {
        vite.middlewares.use((req, res, next) => {
          if (req.url?.split('?')[0] === '/xingtu-parity.html') {
            res.setHeader('Content-Type', 'text/html')
            res.end('<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{margin:0;background:#f5f6f8}#app{height:100vh}</style></head><body><div id="app"></div><script type="module" src="/xingtu-parity-entry.js"></script></body></html>')
          } else if (/^\/(?:api|mock|ws)(?:\/|\?|$)/.test(req.url || '')) {
            res.statusCode = 503
            res.end('This validation server has no real API backend')
          } else {
            next()
          }
        })
      },
      resolveId(id) { if (['/xingtu-parity-entry.js', '/xingtu-parity-http.js'].includes(id)) return id },
      load(id) {
        if (id === '/xingtu-parity-entry.js') return entry
        if (id === '/xingtu-parity-http.js') return mockHTTP
      }
    }, vue(), AutoImport({ imports: ['vue', 'vue-router'], dts: false })]
  })

  const projects = [
    { id: '1', name: '公里精度项目', price: '0.123456', billing_method: 1, verification_method: 1, is_school: 1, is_identity: 1, is_device: 1, is_running: 1, is_activation: 1, api_url: 'configured', plan_name: 0, activation_fee: '0.234567', activation_fee_configured: true },
    { id: '2', name: '次数项目', price: '1.25', billing_method: 2, verification_method: 2, is_school: 0, is_identity: 0, is_device: 0, is_running: 0, is_activation: 0, api_url: '', plan_name: 0, activation_fee: null, activation_fee_configured: false },
    { id: '3', name: '学期项目', price: '35.00', billing_method: 3, verification_method: 2, is_school: 0, is_identity: 0, is_device: 0, is_running: 0, is_activation: 1, api_url: '', plan_name: 0, activation_fee: '5.00', activation_fee_configured: true },
    { id: '4', name: '开通费未配置项目', price: '1.00', billing_method: 2, verification_method: 2, is_school: 0, is_identity: 0, is_device: 0, is_running: 0, is_activation: 1, api_url: '', plan_name: 0, activation_fee: null, activation_fee_configured: false }
  ]
  for (const project of projects) project.announcement = `${project.name}项目公告：<strong>请确认学校规则</strong><br>换行后的说明`
  const calls = { activation: [], verify: [], tracks: [], quotes: [], mutations: [] }
  const checks = []
  const errors = []
  let browser
  let page
  let delayedVerification
  let shouldDelayVerification = false
  let activationConfirmation = 'activated'
  let passed = false
  let failure
  const startedAt = Date.now()
  try {
    await server.listen()
    await fs.writeFile(path.join(output, 'server-process.json'), JSON.stringify({ pid: process.pid, host: '127.0.0.1', port: 5187, startedAt: new Date().toISOString() }, null, 2))
    report(`Mock Vite ready at http://127.0.0.1:5187 (PID ${process.pid})`)
    browser = await chromium.launch({ headless: true, channel: process.env.XINGTU_BROWSER_CHANNEL || 'msedge' })
    report('Headless browser launched')
    const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, timezoneId: 'Asia/Shanghai', serviceWorkers: 'block' })
    await context.route('**/*', async (route) => {
      const url = new URL(route.request().url())
      if (url.origin !== 'http://127.0.0.1:5187') {
        errors.push(`Unexpected external request: ${url.origin}`)
        return route.abort('blockedbyclient')
      }
      if (url.pathname.startsWith('/api/') || url.pathname.startsWith('/ws')) {
        errors.push(`Unexpected real API request: ${url.pathname}`)
        return route.abort('blockedbyclient')
      }
      if (!url.pathname.startsWith('/mock/')) return route.continue()
      const request = route.request()
      const pathname = url.pathname.slice('/mock'.length)
      let data
      if (pathname === '/xingtu/projects') {
        data = projects
      } else if (pathname === '/xingtu/orders') {
        data = { records: [], total: 0 }
      } else if (pathname === '/xingtu/schools') {
        data = ['模拟大学']
      } else if (pathname === '/xingtu/tracks') {
        calls.tracks.push(url.searchParams.get('keyword') || '')
        data = [{ id: 'public-1', name: '公共模板一' }]
      } else if (pathname === '/xingtu/account/verify') {
        const form = request.postDataJSON()
        calls.verify.push(form)
        if (shouldDelayVerification) {
          shouldDelayVerification = false
          await new Promise((resolve) => {
            delayedVerification = resolve
          })
        }
        data = { school: '模拟大学', records: [{ id: `private-${form.account}`, name: `${form.account}的晨跑轨迹` }] }
      } else if (pathname === '/xingtu/activation/check') {
        const form = request.postDataJSON()
        calls.activation.push(form)
        data = form.account.startsWith('batch-')
          ? { required: false, activated: false, amount: '0' }
          : { required: true, activated: false, amount: '0.234567', quote_token: 'mock-activation-quote' }
      } else if (pathname === '/xingtu/order/quote') {
        const form = request.postDataJSON()
        calls.quotes.push(form)
        data = { amount: '0.740736', unit_price: '0.123456', billing_method: 1, quote_token: 'mock-order-quote' }
      } else if (pathname === '/xingtu/activation/confirm') {
        calls.mutations.push(pathname)
        data = activationConfirmation === 'activated'
          ? { required: true, activated: true, amount: '0.234567' }
          : { required: false, activated: false, amount: '0' }
      } else if (/\/(?:add|confirm|edit|delete|reply)$/.test(pathname)) {
        calls.mutations.push(pathname)
        errors.push(`Unexpected mutation: ${pathname}`)
        return route.fulfill({ status: 400, json: { success: false, message: 'Mutations are disabled in this check' } })
      } else {
        errors.push(`Unmocked API: ${pathname}`)
        return route.fulfill({ status: 400, json: { success: false, message: `Unmocked API: ${pathname}` } })
      }
      return route.fulfill({ json: { success: true, code: 200, data } })
    })
    page = await context.newPage()
    page.setDefaultTimeout(15000)
    page.setDefaultNavigationTimeout(120000)
    page.on('pageerror', (error) => errors.push(error.message))
    await page.goto('http://127.0.0.1:5187/xingtu-parity.html', { waitUntil: 'domcontentloaded' })
    report('Current Xingtu order modal loaded')
    await page.getByRole('button', { name: '添加订单', exact: true }).click()
    const modal = page.locator('.arco-modal:visible')
    const field = (name) => modal.locator('.arco-form-item').filter({ has: page.locator('.arco-form-item-label', { hasText: name }) })
    const selectProject = async (name) => {
      await field('运动项目').locator('.arco-select').click()
      await page.locator('.arco-select-option:visible').filter({ hasText: name }).click()
      if (name === '公里精度项目') {
        await modal.getByPlaceholder('搜索学校').click()
        await page.locator('.arco-select-option:visible').filter({ hasText: '模拟大学' }).click()
      }
    }
    const numberField = async (label, value) => {
      const input = field(label).locator('input').first()
      await input.fill(String(value))
      await input.blur()
    }
    const valueFor = async (label) => {
      const element = modal.getByText(label, { exact: true })
      return element.evaluate((node) => {
        const cell = node.closest('td,th')
        return cell?.nextElementSibling?.textContent || node.parentElement?.textContent || ''
      })
    }
    const assertMoney = async (label, amount) => assert.match((await valueFor(label)).replace(/\s/g, ''), new RegExp(amount.replace('.', '\\.')))
    const checkOverflow = async (name) => {
      const sizes = await page.evaluate(() => ({ viewport: innerWidth, page: document.documentElement.scrollWidth, body: document.body.scrollWidth }))
      assert.ok(sizes.page <= sizes.viewport + 1 && sizes.body <= sizes.viewport + 1, `${name}: ${JSON.stringify(sizes)}`)
      checks.push(name)
    }
    const screenshot = (name) => page.screenshot({ path: path.join(output, `${name}.png`), fullPage: true, animations: 'disabled' })
    await selectProject('公里精度项目')
    assert.doesNotMatch(await modal.textContent(), /项目公告：/, 'Single order entry must not repeat the project announcement')
    await modal.getByText('结束 自动计算', { exact: true }).waitFor()
    await numberField('每次距离', 2)
    await numberField('跑步次数', 3)
    await assertMoney('预计跑步费用', '0.740736')
    await assertMoney('首次开通费', '0.234567')
    await assertMoney('首次下单预计合计', '0.975303')
    assert.equal(calls.quotes.length, 0, 'The preview should not request a billable confirmation quote')
    checks.push('Six-decimal kilometer fee and first-order total appear before account entry')
    report('Fee preview passed')
    await modal.getByText('费用预览', { exact: true }).scrollIntoViewIfNeeded()
    await screenshot('desktop-fee-preview')

    await numberField('每次距离', 0)
    await numberField('跑步次数', '')
    await modal.getByPlaceholder('请输入运动平台账号').fill('account-a')
    await modal.getByPlaceholder('请输入运动平台密码').fill('password-a')
    await modal.getByRole('button', { name: '查询开通状态', exact: true }).click()
    await page.waitForFunction(() => document.body.textContent.includes('未开通'))
    assert.equal(calls.activation.length, 1)
    assert.equal(calls.activation[0].account, 'account-a')
    assert.equal(calls.activation[0].school, '模拟大学')
    assert.deepEqual(Object.keys(calls.activation[0]).sort(), ['account', 'password', 'project_id', 'school'])
    assert.equal(calls.quotes.length, 0)
    assert.equal(calls.mutations.length, 0)
    checks.push('Activation lookup works with identity only and does not quote or pay')
    report('Identity-only activation lookup passed')

    await modal.getByRole('button', { name: '验证账号并获取历史轨迹', exact: true }).click()
    await modal.getByText('已获取 1 条个人历史轨迹', { exact: true }).waitFor()
    const track = field('跑步轨迹').locator('.arco-select')
    await track.click()
    await page.locator('.arco-select-option:visible').filter({ hasText: '个人历史 · account-a的晨跑轨迹' }).click()
    await track.click()
    await track.locator('input').fill('公共')
    await page.waitForResponse((response) => response.url().includes('/xingtu/tracks?') && response.url().includes('%E5%85%AC%E5%85%B1'))
    await page.locator('.arco-select-option:visible').filter({ hasText: '个人历史 · account-a的晨跑轨迹' }).waitFor()
    await page.keyboard.press('Escape')
    assert.match(await field('跑步轨迹').textContent(), /account-a的晨跑轨迹/)
    checks.push('Personal history remains available and selected after a public track search')
    await numberField('每次距离', 2)
    await numberField('跑步次数', 3)
    await modal.getByPlaceholder('请输入身份号码').fill('12345678901234567X')
    await modal.getByPlaceholder('请输入设备型号或设备标识').fill('mock-device')
    await modal.getByRole('button', { name: '下一步，确认费用', exact: true }).click()
    await modal.getByRole('button', { name: '返回修改', exact: true }).waitFor()
    assert.equal(calls.quotes.at(-1).template_name, 'account-a的晨跑轨迹')
    await modal.getByRole('button', { name: '返回修改', exact: true }).click()
    checks.push('The order quote carries the original personal track name')

    await modal.getByPlaceholder('请输入运动平台账号').fill('account-b')
    assert.equal(await modal.getByText('账号尚未开通，首次需另付开通费 ¥ 0.234567。', { exact: true }).count(), 0)
    await modal.getByText('首次下单预计合计', { exact: true }).waitFor()
    await track.click()
    assert.equal(await page.locator('.arco-select-option:visible').filter({ hasText: 'account-a的晨跑轨迹' }).count(), 0)
    await page.keyboard.press('Escape')
    assert.doesNotMatch(await field('跑步轨迹').textContent(), /account-a的晨跑轨迹/)
    checks.push('Changing the account clears personal history and its selected track')

    shouldDelayVerification = true
    await modal.getByRole('button', { name: '验证账号并获取历史轨迹', exact: true }).click()
    for (let attempt = 0; attempt < 600; attempt++) {
      if (delayedVerification) break
      await new Promise((resolve) => setTimeout(resolve, 25))
    }
    assert.ok(delayedVerification, 'The delayed verification request was not sent')
    await modal.getByPlaceholder('请输入运动平台账号').fill('account-c')
    const delayedResponse = page.waitForResponse((response) => response.url().endsWith('/xingtu/account/verify'))
    delayedVerification()
    await delayedResponse
    await modal.getByRole('button', { name: '验证账号并获取历史轨迹', exact: true }).waitFor()
    await track.click()
    assert.equal(await page.locator('.arco-select-option:visible').filter({ hasText: 'account-b的晨跑轨迹' }).count(), 0)
    await page.keyboard.press('Escape')
    checks.push('A delayed verification result cannot restore a previous account history')
    report('Personal track isolation passed')

    await numberField('每次距离', 2)
    await numberField('跑步次数', 3)
    await modal.getByPlaceholder('请输入身份号码').fill('12345678901234567X')
    await modal.getByPlaceholder('请输入设备型号或设备标识').fill('mock-device')
    await track.click()
    await page.locator('.arco-select-option:visible').filter({ hasText: '公共模板一' }).click()
    const time = modal.getByPlaceholder('开始时间')
    await time.fill('06:30')
    await time.press('Enter')
    await time.blur()
    await modal.getByText('结束 07:30', { exact: true }).waitFor()
    await screenshot('desktop-history-and-time')
    await checkOverflow('Desktop form has no page overflow')
    await modal.getByRole('button', { name: '下一步，确认费用', exact: true }).click()
    await modal.getByRole('button', { name: '返回修改', exact: true }).waitFor()
    assert.equal(calls.quotes.at(-1).run_time_slot, '06:30-07:30')
    assert.equal(calls.quotes.at(-1).account, 'account-c')
    checks.push('06:30 produces a one-hour 06:30–07:30 window in the confirmation quote')
    await modal.getByRole('button', { name: '确认支付开通费', exact: true }).click()
    await modal.getByText('账号已开通，可以提交订单。', { exact: true }).waitFor()
    await modal.getByRole('button', { name: '返回修改', exact: true }).click()
    await assertMoney('本次下单预计合计', '0.740736')
    checks.push('A successful mock activation removes its fee when returning to the form')

    activationConfirmation = 'not-required'
    await modal.getByPlaceholder('请输入运动平台账号').fill('account-d')
    await assertMoney('首次下单预计合计', '0.975303')
    await track.click()
    await page.locator('.arco-select-option:visible').filter({ hasText: '公共模板一' }).click()
    await modal.getByRole('button', { name: '下一步，确认费用', exact: true }).click()
    await modal.getByRole('button', { name: '确认支付开通费', exact: true }).click()
    await modal.getByText('当前账号无需开通，可以提交订单。', { exact: true }).waitFor()
    assert.equal(await modal.getByRole('button', { name: '确认支付并下单', exact: true }).isDisabled(), false)
    await modal.getByRole('button', { name: '返回修改', exact: true }).click()
    await assertMoney('本次下单预计合计', '0.740736')
    checks.push('An unneeded-activation receipt permits ordering and removes the opening fee')
    report('Minute-based timing and mock activation confirmation passed')

    await selectProject('次数项目')
    // Changing conditional project fields must not hide required identity inputs.
    await modal.getByPlaceholder('请输入姓名').waitFor({ state: 'visible' })
    await modal.getByPlaceholder('请输入学号').waitFor({ state: 'visible' })
    await numberField('每次距离', 9)
    await numberField('跑步次数', 3)
    await assertMoney('预计跑步费用', '3.75')
    checks.push('Per-run preview charges by count')
    await selectProject('学期项目')
    await numberField('跑步次数', 30)
    await assertMoney('预计跑步费用', '35.00')
    await assertMoney('首次下单预计合计', '40.00')
    checks.push('Semester preview charges once and includes the opening fee')
    await selectProject('开通费未配置项目')
    assert.match(await valueFor('首次开通费'), /未配置/)
    checks.push('An unconfigured opening fee is displayed as unconfigured')

    await page.setViewportSize({ width: 375, height: 812 })
    await selectProject('公里精度项目')
    assert.doesNotMatch(await modal.textContent(), /项目公告：/, 'Mobile single order entry must not repeat the project announcement')
    await numberField('每次距离', 2)
    await numberField('跑步次数', 3)
    await assertMoney('首次下单预计合计', '0.975303')
    await checkOverflow('375px mobile form has no page overflow')
    await modal.getByRole('button', { name: '下一步，确认费用', exact: true }).scrollIntoViewIfNeeded()
    assert.ok(await modal.getByRole('button', { name: '下一步，确认费用', exact: true }).isVisible())
    await screenshot('mobile-fee-preview')
    await modal.getByRole('button', { name: '取消', exact: true }).click()
    await modal.waitFor({ state: 'hidden' })
    for (const width of [1440, 375]) {
      await page.setViewportSize({ width, height: width === 375 ? 812 : 1000 })
      await page.getByRole('button', { name: '批量下单', exact: true }).click()
      await selectProject('公里精度项目')
      assert.doesNotMatch(await modal.textContent(), /项目公告：/, 'Batch order entry must not repeat the project announcement')
      if (width === 1440) {
        await numberField('每次距离', 3.5)
        await numberField('跑步次数', 7)
        await field('跑步轨迹').locator('.arco-select').click()
        await page.locator('.arco-select-option:visible').filter({ hasText: '公共模板一' }).click()
        await modal.getByPlaceholder('每行：账号或姓名 密码或学号。需要身份、设备时依次追加在后面。').fill('batch-account batch-password 12345678901234567X batch-device')
        await modal.getByRole('button', { name: '预检查并计算费用', exact: true }).click()
        await modal.getByText('可提交', { exact: true }).waitFor()
        assert.equal(calls.quotes.at(-1).school, '模拟大学')
        assert.equal(calls.quotes.at(-1).distance, 3.5)
        assert.equal(calls.quotes.at(-1).count, 7)
        await modal.getByRole('button', { name: '返回修改', exact: true }).click()
        assert.match(await field('学校').textContent(), /模拟大学/)
        assert.equal(Number(await field('每次距离').locator('input').first().inputValue()), 3.5)
        assert.equal(Number(await field('跑步次数').locator('input').first().inputValue()), 7)
        assert.match(await field('跑步轨迹').textContent(), /公共模板一/)
        checks.push('Returning from batch precheck preserves school, distance, count and selected track')
      }
      await checkOverflow(`${width}px batch form has no page overflow`)
      await screenshot(`${width === 375 ? 'mobile' : 'desktop'}-batch-order-form`)
      await modal.getByRole('button', { name: '取消', exact: true }).click()
      await modal.waitFor({ state: 'hidden' })
      await page.getByRole('button', { name: '工具箱', exact: true }).click()
      const drawer = page.locator('.arco-drawer:visible')
      const announcement = drawer.locator('.project-announcement').first()
      await announcement.waitFor()
      assert.equal(await drawer.getByRole('tab').count(), 0, 'Toolbox projects must be presented together without tabs')
      assert.equal(await drawer.locator('.arco-card').count(), projects.length)
      assert.match(await announcement.textContent(), /公里精度项目项目公告：/)
      assert.equal(await announcement.locator('br').count(), 1)
      assert.equal(await announcement.locator('strong').textContent(), '请确认学校规则')
      await checkOverflow(`${width}px toolbox retains rendered project announcements without page overflow`)
      await screenshot(`${width === 375 ? 'mobile' : 'desktop'}-toolbox-announcement`)
      await page.keyboard.press('Escape')
      await drawer.waitFor({ state: 'hidden' })
    }
    checks.push('Single and batch order forms omit project announcements on desktop and mobile; toolbox keeps rich announcements')
    assert.deepEqual(calls.mutations, ['/xingtu/activation/confirm', '/xingtu/activation/confirm'])
    assert.deepEqual(errors, [])
    passed = true
    for (const name of ['failure.png', 'failure-dom.txt']) await fs.rm(path.join(output, name), { force: true })
    report(JSON.stringify({ status: 'passed', checks, durationSeconds: (Date.now() - startedAt) / 1000 }, null, 2))
  } catch (error) {
    failure = String(error)
    if (page) {
      await page.screenshot({ path: path.join(output, 'failure.png'), fullPage: true }).catch(() => {})
      await fs.writeFile(path.join(output, 'failure-dom.txt'), await page.locator('body').textContent().catch(() => ''))
    }
    throw error
  } finally {
    delayedVerification?.()
    await fs.writeFile(path.join(output, 'results.json'), JSON.stringify({ status: passed ? 'passed' : 'failed', failure, checks, errors, calls, durationSeconds: (Date.now() - startedAt) / 1000 }, null, 2))
    await browser?.close()
    await server.close()
    await fs.writeFile(path.join(output, 'server-process.json'), JSON.stringify({ pid: process.pid, host: '127.0.0.1', port: 5187, stoppedAt: new Date().toISOString() }, null, 2))
  }
}

main().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
