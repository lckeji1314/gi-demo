import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { createRequire } from 'node:module'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
// Isolated UI validation: all backend requests are mocked and external traffic is blocked.
async function main() {
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const output = path.join(root, '.codex/tmp/juzi-ui-validation')
  const require = createRequire(path.join(root, 'package.json'))
  const pkg = (name) => import(pathToFileURL(require.resolve(name)).href)
  let playwright = process.env.PLAYWRIGHT_MODULE_PATH
  if (!playwright) {
    try {
      playwright = require.resolve('playwright')
    } catch {
      playwright = path.resolve(root, '../killer-ui-validation/node_modules/playwright/index.mjs')
    }
  }
  const { chromium } = await import(pathToFileURL(playwright).href)
  const { createServer } = await pkg('vite')
  const vue = (await pkg('@vitejs/plugin-vue')).default
  const AutoImport = (await pkg('unplugin-auto-import/vite')).default
  await fs.mkdir(output, { recursive: true })
  const entry = `
import { createApp, h, ref } from 'vue'
import { createPinia } from 'pinia'
import Arco, { Button, Modal, Drawer } from '@arco-design/web-vue'
import ArcoIcon from '@arco-design/web-vue/es/icon'
import Page from '/src/views/campus-sports/juzi-sports/index.vue'
import Config from '/src/views/system/sports-config/components/juzi-config.vue'
import GiPageLayout from '/src/components/GiPageLayout/GiPageLayout.vue'
import GiFilterBar from '/src/components/GiFilterBar/GiFilterBar.vue'
import GiTable from '/src/components/GiTable/GiTable.vue'
import '@arco-themes/vue-gi-demo/css/arco.css'
import '/src/styles/index.scss'
import '/src/styles/arco-ui/index.less'
const app = createApp({ setup() {
  const config = ref(false)
  return () => h('main', { style: { height:'100vh', overflow:'auto' } }, [
    h('div', { style:{padding:'8px 16px'} }, h(Button, {onClick:()=> config.value=!config.value},()=>config.value?'返回订单':'管理员配置')),
    config.value ? h('div',{style:{padding:'16px',maxWidth:'960px',margin:'auto'}},h(Config)) : h(Page)
  ])
} })
app.use(createPinia());app.use(Arco);app.use(ArcoIcon)
app.component('GiPageLayout',GiPageLayout);app.component('GiFilterBar',GiFilterBar);app.component('GiTable',GiTable)
app.directive('throttle-click',{})
Modal._context=app._context;Drawer._context=app._context
app.mount('#app')
`
  const http = `
async function request({url,method='get',params,data}) {
 const query=params?'?'+new URLSearchParams(Object.entries(params).filter(([,v])=>v!==undefined)):''
 const response=await fetch('/mock'+url+query,{method:method.toUpperCase(),headers:{'Content-Type':'application/json'},body:data?JSON.stringify(data):undefined})
 const result=await response.json();if(!result.success){const error=new Error(result.message);error.response={status:response.status,data:result};throw error}return result
}
export default {get:(url,params,config={})=>request({url,params,...config}),post:(url,data,config={})=>request({url,data,method:'post',...config})}
`
  const server = await createServer({
    configFile: false,
    envFile: false,
    root,
    cacheDir: path.join(output, 'vite-cache'),
    optimizeDeps: { entries: [], include: ['vue', '@arco-design/web-vue', 'dayjs', '@vueuse/core', 'pinia', '@arco-design/web-vue/es/icon', 'lodash-es', 'vue-draggable-plus'] },
    server: { host: '127.0.0.1', port: 5195, strictPort: true, hmr: false },
    resolve: { alias: [
      { find: '@/utils/http', replacement: '/juzi-check-http.js' },
      { find: /^@\/stores$/, replacement: '/juzi-check-stores.js' },
      { find: /^@\/hooks$/, replacement: path.join(root, 'src/hooks/useDevice.ts') },
      { find: '@', replacement: path.join(root, 'src') }
    ], dedupe: ['vue', '@arco-design/web-vue'] },
    css: { preprocessorMaxWorkers: 0, preprocessorOptions: { scss: { additionalData: '@use "@/styles/var.scss" as *;' } } },
    plugins: [{
      name: 'juzi-check-mocks',
      configureServer(vite) {
        vite.middlewares.use((req, res, next) => {
          if (req.url?.split('?')[0] === '/juzi-check.html') {
            res.setHeader('Content-Type', 'text/html')
            res.end('<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{margin:0;background:var(--color-fill-1)}#app{height:100vh}</style></head><body><div id="app"></div><script type="module" src="/juzi-check-entry.js"></script></body></html>')
          } else if (/^\/(?:api|mock|ws)(?:\/|\?|$)/.test(req.url || '')) {
            res.statusCode = 503
            res.end('No real API in this validation server')
          } else {
            next()
          }
        })
      },
      resolveId(id) {
        if (['/juzi-check-entry.js', '/juzi-check-http.js', '/juzi-check-stores.js'].includes(id))
          return id
      },
      load(id) {
        if (id === '/juzi-check-entry.js')
          return entry
        if (id === '/juzi-check-http.js')
          return http
        if (id === '/juzi-check-stores.js')
          return 'export const useUserStore=()=>({uid:1,roles:["role_admin"],permissions:["*:*:*"]})'
      }
    }, vue(), AutoImport({ imports: ['vue', 'vue-router'], dts: false })]
  })

  const names = ['天天跳绳', '隐藏体适能', '体适能新', '云运动', '红蜻蜓']
  const services = ['ttts', 'tsn', 'tsn2', 'yyd', 'hqt']
  const projects = services.map((id, index) => ({ id, name: names[index], price: '0.125', enabled: true, billing: ['tsn', 'tsn2'].includes(id) ? 'km' : 'times', announcement: `${names[index]}项目公告：请确认学校规则。` }))
  projects[0].announcement = '<p>项目公告：<strong onclick="window.unsafe=true">请确认学校规则</strong><br>第二行说明</p><script>window.unsafe=true</script>'
  const baseOrder = { id: 101, uid: 1, service: 'ttts', service_name: '天天跳绳', user: '13800000000', school: '模拟大学', sportNum: 7, quantity: 7, finished: 2, yid: 7001, startDate: '2026-10-25', startTimeRange: '06:00~22:00', workMode: 'run_homework', distance: '1', fence: '', runWeekDay: [], norunWeekDay: [], runWeekTimes: 5, speedRange: [6, 8], state: 'confirmed', status: '正常', today_status: '待跑步', amount: '0.875', unit_price: '0.125', refund_amount: '0', pending_operation: null, can_manage: true, can_renew: true, detail: { records: ['2026-10-25 · 本次运动已完成'], remark: '正常执行' }, created_at: '2026-10-25T08:00:00+08:00', updated_at: '2026-10-25T09:00:00+08:00' }
  const drills = [
    { drillKey: 'free_jump', name: '自由开合跳', gradeOptions: ['S', 'A', 'B'], defaultGrade: 'S', enabled: true, freePractice: true, kindText: '自由练习' },
    { drillKey: 'situp', name: '仰卧起坐', gradeOptions: ['S', 'A'], defaultGrade: 'S', enabled: true, freePractice: false, kindText: '学校作业' },
    { drillKey: 'stretch', name: '拉伸练习', gradeOptions: ['S', 'A'], defaultGrade: 'A', enabled: true, freePractice: null, kindText: '类型未提供' },
    { drillKey: 'disabled', name: '已停用作业', gradeOptions: ['S'], defaultGrade: 'S', enabled: false, freePractice: null, kindText: '类型未提供' }
  ]
  const records = [baseOrder, { ...baseOrder, id: 102, uid: 2, user: '13800000002', can_manage: false, can_renew: false }, { ...baseOrder, id: 103, service: 'hqt', service_name: '红蜻蜓', school: '西南林业大学', user: '20260003', can_renew: false }, { ...baseOrder, id: 104, user: '13800000004', school: '', drillPlan: [{ key: 'free_jump', name: '自由开合跳', grade: 'A' }] }]
  const calls = { quotes: [], add: [], renew: [], schools: [], drills: [], orders: [], sync: [], password: [], status: [], refund: [], recover: [] }
  const errors = []
  const checks = []
  let rejectNextAdd = false
  let rejectRenew = false
  let rejectRefund = false
  let rejectNextDrill = false
  const rejectSyncIds = new Set()
  let settledRefundId = null
  let activeSync = 0
  let maxSync = 0
  let browser, page, failure
  try {
    await server.listen()
    browser = await chromium.launch({ headless: true, channel: process.env.JUZI_BROWSER_CHANNEL || 'msedge' })
    const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, timezoneId: 'Asia/Shanghai', serviceWorkers: 'block', reducedMotion: 'reduce' })
    await context.route('**/*', async (route) => {
      const url = new URL(route.request().url())
      if (url.origin !== 'http://127.0.0.1:5195' || /^\/(?:api|ws)\//.test(url.pathname)) {
        errors.push(`Blocked real request ${url}`)
        return route.abort()
      }
      if (!url.pathname.startsWith('/mock/')) return route.continue()
      const name = url.pathname.slice('/mock'.length)
      const body = route.request().method() === 'POST' ? route.request().postDataJSON() : null
      const current = records.find((item) => item.id === Number(body?.id || url.searchParams.get('id'))) || baseOrder
      let data
      if (name.endsWith('/projects')) {
        data = projects
      } else if (name.endsWith('/orders')) {
        calls.orders.push(Object.fromEntries(url.searchParams))
        data = { records, total: records.length }
      } else if (name.endsWith('/info')) {
        const service = url.searchParams.get('service')
        data = { service, schools: ['模拟大学', '西南林业大学'], schoolOptions: [{ name: '模拟大学', distances: ['2', '3'], fences: ['主校区', '南校区'] }, { name: '西南林业大学', distances: ['1.5'], fences: ['本部'] }], schoolSearch: service === 'ttts', canOrder: true, today: '2026-10-25', unitPrice: '0.125', notice: '' }
      } else if (name.endsWith('/schools')) {
        calls.schools.push(Object.fromEntries(url.searchParams))
        data = { schools: [{ id: 's-2', name: '测试大学', value: '测试大学', province: '测试省', city: '测试市' }], hasMore: false }
      } else if (name.endsWith('/drill')) {
        calls.drills.push(Object.fromEntries(url.searchParams))
        if (rejectNextDrill) {
          rejectNextDrill = false
          return route.fulfill({ status: 503, json: { success: false, message: '模拟作业清单暂不可用' } })
        }
        data = drills
      } else if (name.endsWith('/order/quote')) {
        calls.quotes.push(body)
        data = { amount: (body.sportNum * 0.125 * (['tsn', 'tsn2'].includes(body.service) ? Number(body.distance) : 1)).toFixed(3), unitPrice: '0.125', quoteToken: `q-${calls.quotes.length}`, backfill: body.startDate < '2026-10-25' }
      } else if (name.endsWith('/order/add')) {
        calls.add.push(body)
        if (rejectNextAdd) {
          rejectNextAdd = false
          return route.fulfill({ status: 503, json: { success: false, message: '模拟网络中断' } })
        }
        data = { id: 104, state: 'confirmed', message: '下单成功' }
      } else if (name.endsWith('/order/renew/quote')) {
        data = { amount: (body.addTimes * 0.125).toFixed(3), unitPrice: '0.125', quoteToken: 'renew-quote', backfill: false }
      } else if (name.endsWith('/order/renew')) {
        calls.renew.push(body)
        if (rejectRenew) {
          rejectRenew = false
          return route.fulfill({ status: 400, json: { success: false, message: '模拟明确拒绝续费', data: { operation_state: 'rejected' } } })
        }
        data = { ...current, quantity: current.quantity + body.addTimes }
      } else if (name.endsWith('/order/password')) {
        calls.password.push(body)
        data = current
      } else if (name.endsWith('/order/status')) {
        calls.status.push(body)
        data = { ...current, today_status: body.status }
      } else if (name.endsWith('/order/refund')) {
        calls.refund.push(body)
        if (rejectRefund) {
          rejectRefund = false
          return route.fulfill({ status: 400, json: { success: false, message: '模拟明确拒绝退款', data: { operation_state: 'rejected' } } })
        }
        data = { ...current, status: '已退款', refund_amount: '0.625' }
      } else if (name.endsWith('/order/sync')) {
        calls.sync.push(body)
        activeSync++
        maxSync = Math.max(maxSync, activeSync)
        try {
          await new Promise((resolve) => setTimeout(resolve, 75))
          if (rejectSyncIds.has(body.id)) return route.fulfill({ status: 503, json: { success: false, message: '模拟单笔同步失败' } })
          if (body.id === settledRefundId) Object.assign(current, { status: '已退款', refund_amount: '0.625' })
        } finally {
          activeSync--
        }
        data = current
      } else if (name.endsWith('/order/recover')) {
        calls.recover.push(body)
        data = { ...current, pending_operation: null }
      } else if (name.endsWith('/order/detail')) {
        data = current
      } else if (name.endsWith('/order/facerecord')) {
        data = [{ atttime: '2026-10-25 08:30', machinesn: '校园设备1' }]
      } else if (name === '/system/config/sports') {
        data = { juzi: { projects } }
      } else if (name === '/system/config/sports/save') {
        data = {}
      } else {
        errors.push(`Unmocked endpoint ${name}`)
        return route.fulfill({ status: 400, json: { success: false, message: 'Unmocked endpoint' } })
      }
      return route.fulfill({ json: { success: true, code: 200, data } })
    })
    page = await context.newPage()
    page.on('pageerror', (error) => errors.push(error.message))
    page.setDefaultTimeout(20000)
    await page.goto('http://127.0.0.1:5195/juzi-check.html', { waitUntil: 'domcontentloaded', timeout: 240000 })
    await page.getByText('13800000000', { exact: true }).waitFor()
    const modal = page.locator('.arco-modal:visible')
    const screenshot = async (name) => {
      await page.waitForTimeout(400)
      return page.screenshot({ path: path.join(output, `${name}.png`), fullPage: true, animations: 'disabled' })
    }
    const noOverflow = async () => {
      await page.waitForTimeout(400)
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), true)
    }
    const menu = async (id, action) => {
      await page.getByRole('button', { name: `订单 ${id} 操作`, exact: true }).click()
      await page.getByText(action, { exact: true }).click()
    }
    const selectProject = async (name) => {
      await modal.locator('.arco-form-item').filter({ has: page.locator('label', { hasText: '运动项目' }) }).locator('.arco-select').click()
      await page.locator('.arco-select-option:visible').filter({ hasText: name }).click()
    }
    const chooseSchool = async (name = '模拟大学') => {
      await modal.locator('.arco-form-item').filter({ has: page.locator('label', { hasText: '学校' }) }).locator('.arco-select').click()
      await page.locator('.arco-select-option:visible').filter({ hasText: name }).first().click()
    }
    const fillAccount = async () => {
      await modal.getByPlaceholder('输入运动账号', { exact: true }).fill('13800000001')
      await modal.getByPlaceholder('输入运动账号密码', { exact: true }).fill('sample-password')
    }
    await screenshot('desktop-orders')
    await page.getByRole('button', { name: '工具箱', exact: true }).click()
    const drawer = page.locator('.arco-drawer:visible')
    assert.equal(await drawer.locator('.arco-card').count(), 5)
    assert.equal(await drawer.getByText('/ 公里', { exact: true }).count(), 2)
    assert.equal(await drawer.locator('script, [onclick], [onerror]').count(), 0)
    assert.equal(await page.evaluate(() => window.unsafe), undefined)
    await screenshot('desktop-toolbox')
    await page.setViewportSize({ width: 375, height: 812 })
    await noOverflow()
    await screenshot('mobile-toolbox')
    await page.keyboard.press('Escape')
    await drawer.waitFor({ state: 'hidden' })
    checks.push('Five project toolbox, correct per-kilometer/per-time prices, sanitized HTML, 375px layout')
    await page.setViewportSize({ width: 1440, height: 1000 })
    await page.getByRole('button', { name: '订单 102 操作', exact: true }).click()
    assert.equal(await page.getByText('申请退款', { exact: true }).count(), 0)
    assert.equal(await page.getByText('更新密码', { exact: true }).count(), 0)
    await page.getByText('同步订单', { exact: true }).click()
    await page.getByText('订单已同步', { exact: true }).waitFor()
    assert.equal(calls.sync.at(-1).id, 102)
    checks.push('Administrator can sync another buyer order but cannot renew/refund/change its password')
    for (const [index, service] of services.entries()) {
      await page.getByRole('button', { name: '添加订单', exact: true }).click()
      if (index) await selectProject(names[index])
      await chooseSchool()
      await fillAccount()
      if (service === 'yyd') assert.equal(await modal.getByText('单次距离（km）', { exact: true }).count(), 0)
      if (['tsn', 'tsn2'].includes(service)) await modal.getByText('执行星期', { exact: true }).waitFor()
      else await modal.getByText('休息日（可不选）', { exact: true }).waitFor()
      if (service === 'ttts') {
        const schoolSearch = modal.locator('.arco-form-item').filter({ has: page.locator('label', { hasText: '学校' }) }).locator('input')
        await modal.locator('.arco-form-item').filter({ has: page.locator('label', { hasText: '学校' }) }).locator('.arco-select').click()
        await schoolSearch.fill('测试')
        await page.locator('.arco-select-option:visible').filter({ hasText: '测试大学' }).click()
        assert.equal(calls.schools.at(-1).query, '测试')
      }
      await modal.getByRole('button', { name: '核算费用', exact: true }).click()
      await modal.getByRole('button', { name: /^确认下单/ }).waitFor()
      assert.equal(calls.quotes.at(-1).service, service)
      assert.equal(calls.quotes.at(-1).school, service === 'ttts' ? '测试大学' : '模拟大学')
      if (['tsn2', 'hqt'].includes(service)) assert.equal(calls.quotes.at(-1).fence, '主校区')
      if (service === 'ttts') {
        const bounds = await modal.locator('.sports-price-summary').evaluate((element) => {
          const card = element.getBoundingClientRect()
          const body = element.closest('.arco-modal-body')
          const rectangle = body.getBoundingClientRect()
          return { right: card.right, limit: rectangle.right - Number.parseFloat(getComputedStyle(body).paddingRight) }
        })
        assert.ok(bounds.right <= bounds.limit + 1, 'Price summary stays inside modal content boundary')
        await screenshot('desktop-order-form')
        await page.setViewportSize({ width: 375, height: 812 })
        await noOverflow()
        await screenshot('mobile-order-form')
        await modal.locator('.sports-price-summary').scrollIntoViewIfNeeded()
        await screenshot('mobile-order-fee')
        await page.evaluate(() => document.body.setAttribute('arco-theme', 'dark'))
        const color = await modal.getByPlaceholder('输入运动账号', { exact: true }).evaluate((element) => getComputedStyle(element).color)
        assert.notEqual(color, 'rgb(0, 0, 0)')
        await screenshot('mobile-dark-order')
        await page.evaluate(() => document.body.removeAttribute('arco-theme'))
        await page.setViewportSize({ width: 1440, height: 1000 })
        rejectNextAdd = true
        await modal.getByRole('button', { name: /^确认下单/ }).click()
        await modal.getByRole('button', { name: '核对原请求', exact: true }).waitFor()
        const original = calls.add.at(-1)
        assert.equal(await modal.getByPlaceholder('输入运动账号', { exact: true }).isDisabled(), true)
        await modal.getByRole('button', { name: '核对原请求', exact: true }).click()
        await modal.waitFor({ state: 'hidden' })
        assert.deepEqual(calls.add.at(-1), original, 'Unknown submission must reuse exact request and quote')
      } else {
        await modal.getByRole('button', { name: /^确认下单/ }).click()
        await modal.waitFor({ state: 'hidden' })
      }
    }
    assert.equal(calls.drills.length, 0, 'Default orders do not depend on the drill dictionary')
    checks.push('All five service forms submit valid quoted payloads; TTTS searches schools and retries unknown result with exact original request')
    await menu(104, '订单详情 / 执行记录')
    await modal.getByText('学校自动识别中', { exact: true }).waitFor()
    await modal.getByText('自由开合跳（A）', { exact: true }).waitFor()
    await modal.getByText('学校正在由运动平台识别。请先同步订单，确认学校后再更新运动密码。', { exact: true }).waitFor()
    await page.keyboard.press('Escape')
    await modal.waitFor({ state: 'hidden' })
    await page.getByRole('button', { name: '订单 104 操作', exact: true }).click()
    assert.equal(await page.getByText('更新密码', { exact: true }).evaluate((element) => Boolean(element.closest('.arco-dropdown-option-disabled'))), true)
    await page.keyboard.press('Escape')
    checks.push('Unknown TTTS school and selected drill grades display in list/detail; password update waits for school recognition')
    await page.getByRole('button', { name: '添加订单', exact: true }).click()
    await selectProject('隐藏体适能')
    await fillAccount()
    const beforeRequiredSchool = calls.quotes.length
    await modal.getByRole('button', { name: '核算费用', exact: true }).click()
    await modal.getByText('请选择当前项目支持的完整学校名称', { exact: true }).waitFor()
    assert.equal(calls.quotes.length, beforeRequiredSchool)
    assert.equal(await modal.getByText('自选作业与等级', { exact: true }).count(), 0)
    await modal.getByRole('button', { name: '取消', exact: true }).click()
    await modal.waitFor({ state: 'hidden' })
    await page.getByRole('button', { name: '添加订单', exact: true }).click()
    await fillAccount()
    rejectNextDrill = true
    await modal.getByText('自选作业与等级', { exact: true }).click()
    await modal.getByText('作业清单加载失败，请重试；关闭自选仍可使用全部作业模式。', { exact: true }).waitFor()
    const beforeFailedDrill = calls.quotes.length
    await modal.getByRole('button', { name: '核算费用', exact: true }).click()
    await modal.getByText('请先成功加载作业清单，或关闭自选以使用全部作业模式', { exact: true }).waitFor()
    assert.equal(calls.quotes.length, beforeFailedDrill)
    await modal.getByText('自选作业与等级', { exact: true }).click()
    await modal.getByRole('button', { name: '核算费用', exact: true }).click()
    await modal.getByRole('button', { name: /^确认下单/ }).waitFor()
    assert.equal(calls.quotes.at(-1).school, '')
    assert.equal(calls.quotes.at(-1).drillPlan, undefined)
    await modal.getByRole('button', { name: /^确认下单/ }).click()
    await modal.waitFor({ state: 'hidden' })
    checks.push('Only TTTS allows empty school; failed drill lookup can fall back to default all-homework order without dictionary dependency')
    await page.getByRole('button', { name: '添加订单', exact: true }).click()
    await fillAccount()
    rejectNextDrill = true
    await modal.getByText('自选作业与等级', { exact: true }).click()
    await modal.getByText('作业清单加载失败，请重试；关闭自选仍可使用全部作业模式。', { exact: true }).waitFor()
    await modal.getByRole('button', { name: '重新加载作业清单', exact: true }).click()
    await modal.getByText('共 3 项，当前显示 3 项，已选 0 项', { exact: true }).waitFor()
    assert.equal(calls.drills.at(-1).service, 'ttts')
    assert.equal(await modal.getByText('已停用作业', { exact: true }).count(), 0)
    await modal.getByRole('button', { name: '核算费用', exact: true }).click()
    await modal.getByText('请至少选择一项作业，或关闭自选以使用全部作业模式', { exact: true }).waitFor()
    await modal.getByText('自由开合跳', { exact: true }).click()
    await modal.locator('[data-drill-key="free_jump"] .arco-select').click()
    await page.locator('.arco-select-option:visible').getByText('B', { exact: true }).click()
    const chooseDrillType = async (name) => {
      await modal.locator('.drill-type .arco-select').click()
      await page.locator('.arco-select-option:visible').getByText(name, { exact: true }).click()
    }
    await chooseDrillType('学校作业')
    assert.equal(await modal.locator('.drill-item').count(), 1)
    await modal.getByText('仰卧起坐', { exact: true }).click()
    await modal.getByPlaceholder('输入作业名称').fill('没有匹配')
    await modal.getByText('没有匹配的作业，请调整筛选', { exact: true }).waitFor()
    await modal.getByText('共 3 项，当前显示 0 项，已选 2 项', { exact: true }).waitFor()
    await modal.getByPlaceholder('输入作业名称').fill('')
    await chooseDrillType('类型未提供')
    await modal.getByText('拉伸练习', { exact: true }).click()
    await chooseDrillType('全部类型')
    assert.equal(await modal.getByRole('checkbox', { name: '自由开合跳', exact: true }).isChecked(), true)
    assert.equal(await modal.locator('[data-drill-key="free_jump"] .arco-select').textContent(), 'B')
    await modal.getByPlaceholder('输入作业名称').fill('开合')
    assert.equal(await modal.locator('.drill-item').count(), 1)
    await modal.getByPlaceholder('输入作业名称').fill('')
    await modal.locator('.drill-picker').scrollIntoViewIfNeeded()
    const checkDrillLayout = async () => {
      const sizes = await modal.locator('[data-drill-key="free_jump"]').evaluate((element) => ({ label: element.querySelector('.drill-item-label').getBoundingClientRect().width, grade: element.querySelector('.drill-grade').getBoundingClientRect().width, height: element.getBoundingClientRect().height }))
      assert.ok(sizes.label >= 120, 'Drill names retain readable horizontal space')
      assert.ok(sizes.grade >= 70 && sizes.grade <= 100, 'Grade selector keeps its compact width')
      assert.ok(sizes.height <= 120, 'Short drill names do not collapse into vertical text')
    }
    await checkDrillLayout()
    await screenshot('desktop-drill-selection')
    await page.setViewportSize({ width: 375, height: 812 })
    await noOverflow()
    await modal.locator('.drill-list').scrollIntoViewIfNeeded()
    await checkDrillLayout()
    await screenshot('mobile-drill-selection')
    const drillBounds = await modal.locator('.drill-list').evaluate((element) => ({ width: element.scrollWidth, client: element.clientWidth }))
    assert.ok(drillBounds.width <= drillBounds.client + 1, 'Drill choices stay within the narrow modal')
    await page.evaluate(() => document.body.setAttribute('arco-theme', 'dark'))
    await screenshot('mobile-dark-drill-selection')
    await page.setViewportSize({ width: 812, height: 375 })
    await noOverflow()
    await screenshot('landscape-drill-selection')
    await page.evaluate(() => document.body.removeAttribute('arco-theme'))
    await page.setViewportSize({ width: 1440, height: 1000 })
    await modal.getByText('仅跑步', { exact: true }).click()
    assert.equal(await modal.getByText('自选作业与等级', { exact: true }).count(), 0)
    await modal.getByRole('button', { name: '核算费用', exact: true }).click()
    await modal.getByRole('button', { name: /^确认下单/ }).waitFor()
    assert.equal(calls.quotes.at(-1).drillPlan, undefined)
    await modal.getByText('仅体育作业', { exact: true }).click()
    await modal.getByText('共 3 项，当前显示 3 项，已选 3 项', { exact: true }).waitFor()
    await modal.getByRole('button', { name: '核算费用', exact: true }).click()
    await modal.getByRole('button', { name: /^确认下单/ }).waitFor()
    const expectedDrills = [{ key: 'free_jump', grade: 'B' }, { key: 'situp', grade: 'S' }, { key: 'stretch', grade: 'A' }]
    assert.deepEqual(calls.quotes.at(-1).drillPlan, expectedDrills)
    assert.equal(calls.quotes.at(-1).school, '')
    assert.equal(calls.quotes.at(-1).distance, '0')
    rejectNextAdd = true
    await modal.getByRole('button', { name: /^确认下单/ }).click()
    await modal.getByRole('button', { name: '核对原请求', exact: true }).waitFor()
    const originalDrillOrder = calls.add.at(-1)
    assert.deepEqual(originalDrillOrder.drillPlan, expectedDrills)
    assert.equal(await modal.getByRole('checkbox', { name: '自选作业与等级', exact: true }).isDisabled(), true)
    await modal.getByRole('button', { name: '核对原请求', exact: true }).click()
    await modal.waitFor({ state: 'hidden' })
    assert.deepEqual(calls.add.at(-1), originalDrillOrder)
    checks.push('Dynamic enabled drill dictionary, grades, categories including unknown, name filtering and preserved selections work at desktop/mobile/dark/landscape; run omits plan and uncertain order retries preserve it exactly')
    await menu(101, '续费')
    await modal.locator('.arco-input-number input').fill('3')
    await modal.getByRole('button', { name: '核算费用', exact: true }).click()
    rejectRenew = true
    await modal.getByRole('button', { name: '确认续费 · ¥ 0.375', exact: true }).click()
    await modal.getByRole('button', { name: '核算费用', exact: true }).waitFor()
    assert.equal(await page.getByText('续费已完成', { exact: true }).count(), 0)
    assert.equal(await modal.getByRole('button', { name: '恢复原请求', exact: true }).count(), 0)
    await modal.getByRole('button', { name: '核算费用', exact: true }).click()
    await modal.getByRole('button', { name: '确认续费 · ¥ 0.375', exact: true }).click()
    await modal.waitFor({ state: 'hidden' })
    assert.equal(calls.renew.at(-1).addTimes, 3)
    assert.equal(calls.renew.at(-1).quoteToken, 'renew-quote')
    await menu(101, '更新密码')
    await modal.getByPlaceholder('填写已在运动平台修改的密码').fill('updated-password')
    await modal.getByRole('button', { name: '保存密码', exact: true }).click()
    await modal.waitFor({ state: 'hidden' })
    assert.equal(calls.password.at(-1).pass, 'updated-password')
    await menu(101, '设为未登录')
    await modal.getByRole('button', { name: '确定', exact: true }).click()
    await modal.waitFor({ state: 'hidden' })
    assert.equal(calls.status.at(-1).status, '未登录')
    await menu(101, '订单详情 / 执行记录')
    await modal.getByText('2026-10-25 · 本次运动已完成', { exact: true }).waitFor()
    await screenshot('desktop-order-detail')
    await page.keyboard.press('Escape')
    await modal.waitFor({ state: 'hidden' })
    await menu(103, '刷脸记录')
    await modal.getByText('2026-10-25 08:30 · 校园设备1', { exact: true }).waitFor()
    await page.setViewportSize({ width: 375, height: 812 })
    await noOverflow()
    await screenshot('mobile-face-records')
    await page.keyboard.press('Escape')
    await modal.waitFor({ state: 'hidden' })
    checks.push('TTTS signed renewal, password update, status change, execution records and HQT face records')
    await page.setViewportSize({ width: 1440, height: 1000 })
    rejectRefund = true
    await menu(101, '申请退款')
    await modal.getByRole('button', { name: '确定', exact: true }).click()
    await page.waitForTimeout(500)
    assert.equal(await page.getByText('退款申请已处理', { exact: true }).count(), 0)
    await modal.getByRole('button', { name: '取消', exact: true }).click()
    await modal.waitFor({ state: 'hidden' })
    baseOrder.pending_operation = { kind: 'refund', state: 'unknown', requestId: 'pending-refund-request' }
    await page.getByRole('button', { name: '查询', exact: true }).click()
    await page.getByText('退款待核对', { exact: true }).waitFor()
    await menu(101, '恢复原请求')
    await page.getByText('原请求已核对', { exact: true }).waitFor()
    assert.equal(calls.recover.at(-1).id, 101)
    assert.equal(calls.recover.at(-1).requestId, 'pending-refund-request')
    checks.push('Explicit rejected renewal/refund never report success; original pending request recovery is available')
    const syncsBeforeSearch = calls.sync.length
    await page.getByPlaceholder('搜索订单编号、账号或学校').fill('138000')
    await page.getByRole('button', { name: '查询', exact: true }).click()
    await page.waitForTimeout(200)
    assert.equal(calls.sync.length, syncsBeforeSearch, 'Searching remains local-only')
    rejectSyncIds.add(102)
    settledRefundId = 104
    maxSync = 0
    await page.getByRole('button', { name: '刷新列表', exact: true }).click()
    await page.getByText('列表已刷新，1 笔订单同步失败，请稍后重试；其他订单已继续处理', { exact: true }).waitFor()
    assert.equal(calls.sync.length - syncsBeforeSearch, 4)
    assert.ok(maxSync <= 3, 'Refresh limits upstream sync concurrency to three')
    assert.equal(calls.orders.at(-1).keyword, '138000')
    await page.getByText('已退款', { exact: true }).first().waitFor()
    assert.equal(records.find((item) => item.id === 104).refund_amount, '0.625')
    rejectSyncIds.clear()
    checks.push('Explicit list refresh limits sync concurrency, continues after one failure, displays settled refund, and preserves local search filters')
    await page.getByRole('button', { name: '管理员配置', exact: true }).click()
    await page.getByRole('button', { name: '保存橘子配置', exact: true }).waitFor()
    assert.equal(await page.locator('input[type=password]').count(), 0)
    assert.equal(await page.getByText('接口配置', { exact: true }).count(), 0)
    await screenshot('desktop-config')
    await page.setViewportSize({ width: 375, height: 812 })
    await noOverflow()
    await screenshot('mobile-config')
    await page.evaluate(() => document.body.setAttribute('arco-theme', 'dark'))
    await screenshot('mobile-dark-config')
    checks.push('Admin project price/announcement configuration renders without supplier credential controls')
    assert.deepEqual(errors, [])
  } catch (error) {
    failure = String(error)
    if (page) {
      await page.screenshot({ path: path.join(output, 'failure.png'), fullPage: true, timeout: 10000 }).catch(() => {})
      await fs.writeFile(path.join(output, 'failure-dom.txt'), await page.locator('body').textContent().catch(() => ''))
    }
    throw error
  } finally {
    await fs.writeFile(path.join(output, 'results.json'), JSON.stringify({ status: failure ? 'failed' : 'passed', failure, checks, errors, calls }, null, 2))
    await browser?.close()
    await server.close()
    process.stdout.write(JSON.stringify({ status: failure ? 'failed' : 'passed', checks, output }, null, 2))
  }
}
main().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
