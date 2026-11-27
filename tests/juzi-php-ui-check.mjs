import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import fs from 'node:fs/promises'
import http from 'node:http'
import { createRequire } from 'node:module'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

// Render the actual PHP template with inert identity fixtures. Never include host config or connect to real APIs.
async function main() {
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const packageRoot = process.env.JUZI_PHP_PACKAGE || 'C:/Users/LeChuangbb/Desktop/29对接/套娃/juzi_sport_multi_taowa_20261025_php_go'
  const php = process.env.JUZI_PHP_BINARY || 'C:/Users/LeChuangbb/.codex/tmp/whale-php74/php.exe'
  const output = path.join(root, '.codex/tmp/juzi-php-ui-validation')
  const require = createRequire(path.join(root, 'package.json'))
  let playwright = process.env.PLAYWRIGHT_MODULE_PATH
  if (!playwright) {
    try {
      playwright = require.resolve('playwright')
    } catch {
      playwright = path.resolve(root, '../killer-ui-validation/node_modules/playwright/index.mjs')
    }
  }
  const { chromium } = await import(pathToFileURL(playwright).href)
  await fs.mkdir(output, { recursive: true })
  const source = (await fs.readFile(path.join(packageRoot, 'index/juzi_sport.php'), 'utf8'))
    .replace(/require_once __DIR__\.'\/head\.php';/, '')
    .replace(/<\?php require __DIR__\.'\/footer\.php'; \?>/, '')
  assert.equal(/\b(?:require|include)(?:_once)?\b/.test(source), false, 'Isolated rendering cannot include site configuration')
  const pages = new Map()
  const services = ['ttts', 'tsn', 'tsn2', 'yyd', 'hqt']
  for (const service of services) {
    const fixture = `$userrow=['uid'=>'1','pass'=>'mock'];define('SYS_KEY','mock');$_GET['service']='${service}';?>`
    const rendered = execFileSync(php, ['-r', fixture + source], { encoding: 'utf8' })
    pages.set(service, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{margin:0;font-family:system-ui,sans-serif;background:#f5f7fa}html.dark body{background:#151c28}</style></head><body>${rendered}`)
  }
  const [script, style] = await Promise.all([
    fs.readFile(path.join(packageRoot, 'juzi_sport/app.js'), 'utf8'),
    fs.readFile(path.join(packageRoot, 'juzi_sport/style.css'), 'utf8')
  ])
  const server = http.createServer((request, response) => {
    const url = new URL(request.url, 'http://127.0.0.1')
    if (url.pathname === '/index/juzi_sport.php') {
      response.setHeader('Content-Type', 'text/html; charset=utf-8')
      response.end(pages.get(url.searchParams.get('service')) || pages.get('ttts'))
    } else if (url.pathname === '/juzi_sport/app.js') {
      response.setHeader('Content-Type', 'text/javascript; charset=utf-8')
      response.end(script)
    } else if (url.pathname === '/juzi_sport/style.css') {
      response.setHeader('Content-Type', 'text/css; charset=utf-8')
      response.end(style)
    } else {
      response.statusCode = 503
      response.end('No real backend in this validation server')
    }
  })
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve))
  const origin = `http://127.0.0.1:${server.address().port}`
  const rows = Array.from({ length: 6 }, (_, index) => ({ id: index + 1, yid: 1000 + index, account: `1380000000${index}`, school: index ? '模拟大学' : '', workMode: 'run_homework', quantity: 10, finished: index, status: '正常', todayStatus: '待跑步', canManage: index !== 1, detail: { startDate: '2026-11-02', drillPlan: [{ key: 'free_jump', name: '自由开合跳', grade: 'A' }], records: ['2026-11-02 执行成功'] } }))
  const drills = [
    { drillKey: 'free_jump', name: '自由开合跳', gradeOptions: ['S', 'A', 'B'], defaultGrade: 'S', freePractice: true, kindText: '自由练习', enabled: true },
    { drillKey: 'situp', name: '仰卧起坐', gradeOptions: ['S', 'A'], defaultGrade: 'S', freePractice: false, kindText: '学校作业', enabled: true },
    { drillKey: 'stretch', name: '拉伸练习', gradeOptions: ['S', 'A'], defaultGrade: 'A', freePractice: null, kindText: '类型未提供', enabled: true },
    { drillKey: 'disabled', name: '停用练习', gradeOptions: ['S'], defaultGrade: 'S', freePractice: null, enabled: false }
  ]
  const calls = []
  const errors = []
  const checks = []
  let failDrill = false
  let failList = false
  let failOrder = false
  let refundOnRefresh = false
  let browser, page, failure
  try {
    browser = await chromium.launch({ headless: true, channel: process.env.JUZI_BROWSER_CHANNEL || 'msedge' })
    const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, serviceWorkers: 'block', reducedMotion: 'reduce', timezoneId: 'Asia/Shanghai' })
    await context.route('**/*', async (route) => {
      const url = new URL(route.request().url())
      if (url.origin !== origin) {
        errors.push(`Blocked external request ${url.origin}`)
        return route.abort()
      }
      if (url.pathname !== '/juzi_sport/api.php') return route.continue()
      const params = new URLSearchParams(route.request().postData())
      const act = params.get('act')
      const payload = JSON.parse(params.get('payload'))
      calls.push({ act, payload })
      const reply = (data, message = '操作成功') => route.fulfill({ json: { success: true, code: 200, message, data } })
      const reject = (message, data = {}) => route.fulfill({ json: { success: false, code: 503, message, data } })
      if (act === 'info') return reply({ service: payload.service, schools: payload.service === 'ttts' ? [] : ['模拟大学'], schoolSearch: payload.service === 'ttts', schoolOptions: [{ name: '模拟大学', distances: ['2'], fences: ['主校区'] }], allowCustomSchool: payload.service === 'ttts', unitPrice: '0.125', canOrder: true, today: '2026-11-02' })
      if (act === 'list') {
        if (failList) {
          failList = false
          return reject('模拟列表查询失败')
        }
        if (refundOnRefresh && payload.refresh) rows[0].status = '已退款'
        const matching = payload.search ? rows.filter((row) => `${row.account} ${row.yid} ${row.school}`.includes(payload.search)) : rows
        const last = Math.max(1, Math.ceil(matching.length / 2))
        const current = Math.min(last, payload.page || 1)
        return reply({ data: matching.slice((current - 1) * 2, current * 2), pending: [], page: current, page_size: 2, last_page: last, total: matching.length, warning: null })
      }
      if (act === 'drill') {
        if (failDrill) {
          failDrill = false
          return reject('模拟作业清单暂不可用')
        }
        return reply({ data: drills })
      }
      if (act === 'schools') return reply({ schools: [{ id: 'school-1', name: '模拟大学', value: '模拟大学', province: '测试省', city: '测试市', district: '测试区' }], hasMore: false })
      if (act === 'quote') return reply({ amount: '0.125', backfill: false })
      if (act === 'order') {
        if (failOrder) {
          failOrder = false
          return reject('模拟提交结果待核对', { requestId: payload.requestId, operationState: 'unknown', operationKind: 'order' })
        }
        return reply({ id: 99, requestId: payload.requestId, operationState: 'success', operationKind: 'order' }, '下单成功')
      }
      if (act === 'operation') return reply({ requestId: payload.requestId, operationState: 'unknown', operationKind: 'order' })
      if (act === 'recover') return reply({ requestId: payload.requestId, operationState: 'success', operationKind: 'order' }, '原请求已恢复')
      if (act === 'sync') return reply({ data: rows.find((row) => row.id === payload.id) })
      if (act === 'settings_get') return reply({ url: 'https://upstream.example.test/base', uid: 'mock_uid', hasKey: true, prices: { ttts: '0.125', tsn: '0.25', tsn2: '0.3', yyd: '0.4', hqt: '0.5' }, enabled: true })
      if (act === 'settings_test') return reply({}, '统一接口对接检测通过')
      if (act === 'settings_save') return reply({}, '配置已保存')
      errors.push(`Unmocked action ${act}`)
      return reject('Unmocked action')
    })
    page = await context.newPage()
    page.setDefaultTimeout(10000)
    page.on('pageerror', (error) => errors.push(error.message))
    page.on('dialog', (dialog) => dialog.accept())
    const shot = async (name) => page.screenshot({ path: path.join(output, `${name}.png`), fullPage: !(await page.locator('dialog[open]').count()), animations: 'disabled' })
    const idle = () => page.waitForFunction(() => !document.querySelector('#juzi-sport').hasAttribute('aria-busy') && !document.querySelector('#refresh-list').disabled)
    const actionCalls = (act) => calls.filter((call) => call.act === act)
    const openOrder = async () => {
      await page.locator('#new-order').click()
      await page.locator('#order-dialog').waitFor({ state: 'visible' })
      await page.locator('[name=sport_account]').fill('13800000099')
      await page.locator('[name=sport_password]').fill('mock-password')
    }
    await page.goto(`${origin}/index/juzi_sport.php?service=ttts`)
    await page.locator('#order-rows tr').first().waitFor()
    await idle()
    assert.equal(await page.locator('.js-pages').count(), 1)
    await page.getByRole('button', { name: '第 3 页', exact: true }).click()
    await page.waitForFunction(() => document.querySelector('#page-number').textContent === '第 3 / 3 页')
    assert.equal(actionCalls('list').at(-1).payload.refresh, false)
    failList = true
    await page.locator('#prev-page').click()
    await page.getByText('模拟列表查询失败', { exact: true }).waitFor()
    assert.equal(await page.locator('#page-number').textContent(), '第 3 / 3 页')
    await page.locator('#order-search').fill('13800000004')
    await page.locator('.js-order-search').getByRole('button', { name: '搜索', exact: true }).click()
    await page.waitForFunction(() => document.querySelector('#page-number').textContent === '第 1 / 1 页')
    assert.equal(actionCalls('list').at(-1).payload.search, '13800000004')
    assert.equal(actionCalls('list').at(-1).payload.refresh, false)
    await page.locator('#refresh-list').click()
    await idle()
    assert.equal(actionCalls('list').at(-1).payload.search, '13800000004')
    assert.equal(actionCalls('list').at(-1).payload.refresh, true)
    await page.locator('.js-order-search').getByRole('button', { name: '清空', exact: true }).click()
    await idle()
    await shot('desktop-orders')
    checks.push('Unified response, bottom numeric pagination, cross-page local search, failed navigation preserves page and refresh preserves filters')
    const firstRow = page.locator('#order-rows tr').first()
    assert.equal(await firstRow.getByRole('button', { name: '更新密码', exact: true }).isDisabled(), true)
    assert.equal(await page.locator('#order-rows tr').nth(1).getByRole('button', { name: '更新密码', exact: true }).count(), 0)
    await firstRow.getByRole('button', { name: '进度 / 记录', exact: true }).click()
    await page.locator('#detail-dialog').waitFor({ state: 'visible' })
    await page.locator('#detail-content').getByText(/自由开合跳（A）/).waitFor()
    await page.locator('#detail-dialog [data-close]').click()
    await openOrder()
    assert.equal(await page.locator('[name=school]').evaluate((element) => element.required), false)
    assert.equal(actionCalls('drill').length, 0)
    await page.locator('[name=workMode]').selectOption('run_homework')
    failDrill = true
    await page.locator('#custom-drills').check()
    await page.locator('#drill-status').getByText('模拟作业清单暂不可用', { exact: true }).waitFor()
    await page.locator('#custom-drills').uncheck()
    await page.locator('#submit-order').click()
    await page.locator('#order-dialog').waitFor({ state: 'hidden' })
    assert.equal(actionCalls('order').at(-1).payload.school, '')
    assert.equal(actionCalls('order').at(-1).payload.drillPlan, undefined)
    checks.push('TTTS empty school, unknown-school password protection, detailed drill display, failed dictionary fallback to all homework')
    await idle()
    await openOrder()
    await page.locator('[name=workMode]').selectOption('homework')
    await page.locator('#custom-drills').check()
    await page.locator('#drill-retry').click()
    await page.locator('#drill-status').getByText(/共 3 项/).waitFor()
    assert.equal(await page.getByText('停用练习', { exact: true }).count(), 0)
    await page.locator('#drill-list input[value=free_jump]').check()
    await page.getByRole('combobox', { name: '自由开合跳目标等级', exact: true }).selectOption('B')
    await page.locator('#drill-type').selectOption('school')
    await page.locator('#drill-list input[value=situp]').check()
    await page.locator('#drill-search').fill('不匹配')
    await page.locator('#drill-status').getByText(/当前显示 0 项，已选 2 项/).waitFor()
    await page.locator('#drill-search').fill('')
    await page.locator('#drill-type').selectOption('unknown')
    await page.locator('#drill-list input[value=stretch]').check()
    await page.locator('#drill-type').selectOption('all')
    assert.equal(await page.locator('#drill-list input[value=free_jump]').isChecked(), true)
    assert.equal(await page.getByRole('combobox', { name: '自由开合跳目标等级', exact: true }).inputValue(), 'B')
    await page.locator('#drill-section').scrollIntoViewIfNeeded()
    await shot('desktop-drills')
    await page.setViewportSize({ width: 375, height: 812 })
    await page.locator('#drill-section').scrollIntoViewIfNeeded()
    assert.equal(await page.locator('#order-dialog').evaluate((element) => element.scrollWidth <= element.clientWidth + 1), true)
    await shot('mobile-drills')
    await page.evaluate(() => document.documentElement.classList.add('dark'))
    await shot('mobile-dark-drills')
    await page.setViewportSize({ width: 812, height: 375 })
    await shot('landscape-drills')
    await page.evaluate(() => document.documentElement.classList.remove('dark'))
    await page.setViewportSize({ width: 1440, height: 1000 })
    failOrder = true
    await page.locator('#submit-order').click()
    await page.locator('#order-dialog').getByRole('button', { name: '核对原请求', exact: true }).waitFor()
    const order = actionCalls('order').at(-1).payload
    assert.deepEqual(order.drillPlan, [{ key: 'free_jump', grade: 'B' }, { key: 'situp', grade: 'S' }, { key: 'stretch', grade: 'A' }])
    assert.equal(order.school, '')
    const submitted = actionCalls('order').length
    await page.locator('#order-dialog').getByRole('button', { name: '核对原请求', exact: true }).click()
    await page.locator('#order-dialog').waitFor({ state: 'hidden' })
    assert.equal(actionCalls('recover').at(-1).payload.requestId, order.requestId)
    assert.equal(actionCalls('order').length, submitted)
    await idle()
    await openOrder()
    await page.locator('[name=workMode]').selectOption('run_homework')
    await page.locator('#custom-drills').check()
    await page.locator('#drill-list input[value=free_jump]').check()
    await page.locator('[name=workMode]').selectOption('run')
    await page.locator('#submit-order').click()
    await page.locator('#order-dialog').waitFor({ state: 'hidden' })
    assert.equal(actionCalls('order').at(-1).payload.drillPlan, undefined)
    checks.push('Dynamic enabled drills, grades and type/name filters preserve selection; mobile/dark/landscape; recovery reuses request; run omits plan')
    await idle()
    await page.locator('#settings-open').click()
    await page.locator('#settings-dialog').waitFor({ state: 'visible' })
    assert.equal(await page.locator('[name=config_url]').inputValue(), 'https://upstream.example.test/base')
    assert.equal(await page.locator('[name=config_price_ttts]').inputValue(), '0.125')
    assert.equal(await page.locator('[name=config_key]').inputValue(), '')
    assert.equal(await page.locator('[name^=config_cid_]').count(), 0)
    await page.locator('[name=config_price_ttts]').fill('0.234567')
    await page.locator('#settings-test').click()
    await page.locator('#settings-status').getByText('统一接口对接检测通过', { exact: true }).waitFor()
    await page.locator('#settings-form button[type=submit]').click()
    await page.locator('#settings-dialog').waitFor({ state: 'hidden' })
    assert.equal(actionCalls('settings_save').at(-1).payload.prices.ttts, '0.234567')
    assert.equal(actionCalls('settings_save').at(-1).payload.key, '')
    checks.push('Supplier URL/UID/key and decimal base prices preserved; blank key retains saved secret; no CID configuration introduced')
    for (const service of services.slice(1)) {
      await page.goto(`${origin}/index/juzi_sport.php?service=${service}`)
      await page.locator('#order-rows tr').first().waitFor()
      await idle()
      await openOrder()
      assert.equal(await page.locator('[name=school]').evaluate((element) => element.required), true)
      assert.equal(await page.locator('#drill-section').isVisible(), false)
      await page.locator('[name=school]').fill('模拟大学')
      await page.locator('#submit-order').click()
      await page.locator('#order-dialog').waitFor({ state: 'hidden' })
      assert.equal(actionCalls('order').at(-1).payload.service, service)
      assert.equal(actionCalls('order').at(-1).payload.school, '模拟大学')
      assert.equal(actionCalls('order').at(-1).payload.drillPlan, undefined)
    }
    checks.push('All four other routes still require supported school and submit without drill plans')
    await page.goto(`${origin}/index/juzi_sport.php?service=ttts`)
    await page.locator('#order-rows tr').first().waitFor()
    await idle()
    refundOnRefresh = true
    await page.locator('#refresh-list').click()
    await firstRow.getByText('已退款', { exact: true }).first().waitFor()
    await page.setViewportSize({ width: 375, height: 812 })
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), true)
    await shot('mobile-orders')
    checks.push('Refresh displays remotely settled refunds and narrow order cards fit viewport')
    assert.deepEqual(errors, [])
  } catch (error) {
    failure = String(error)
    if (page) {
      await page.screenshot({ path: path.join(output, 'failure.png'), fullPage: true, timeout: 10000 }).catch(() => {})
      await fs.writeFile(path.join(output, 'failure-dom.txt'), await page.locator('body').textContent().catch(() => ''))
    }
    throw error
  } finally {
    const result = { status: failure ? 'failed' : 'passed', failure, checks, errors, calls }
    await fs.writeFile(path.join(output, 'results.json'), JSON.stringify(result, null, 2))
    await browser?.close()
    await new Promise((resolve) => server.close(resolve))
    process.stdout.write(JSON.stringify({ status: result.status, checks, output }, null, 2))
  }
}
main().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
