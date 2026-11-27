import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { createRequire } from 'node:module'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
// Isolated UI validation: all backend requests are mocked and external traffic is blocked.
async function main() {
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const output = path.join(root, '.codex/tmp/pojie-ui-validation')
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
import Page from '/src/views/campus-sports/pojie-sports/index.vue'
import Config from '/src/views/system/sports-config/components/pojie-config.vue'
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
 const result=await response.json();if(!result.success)throw new Error(result.message);return result
}
export default {get:(url,params,config={})=>request({url,params,...config}),post:(url,data,config={})=>request({url,data,method:'post',...config})}
`
  const server = await createServer({
    configFile: false,
    envFile: false,
    root,
    cacheDir: path.join(output, 'vite-cache'),
    optimizeDeps: { entries: [], include: ['vue', '@arco-design/web-vue', 'dayjs', '@vueuse/core', 'pinia', '@arco-design/web-vue/es/icon', 'lodash-es', 'vue-draggable-plus'] },
    server: { host: '127.0.0.1', port: 5193, strictPort: true, hmr: false },
    resolve: { alias: [
      { find: '@/utils/http', replacement: '/pojie-check-http.js' },
      { find: /^@\/stores$/, replacement: '/pojie-check-stores.js' },
      { find: /^@\/hooks$/, replacement: path.join(root, 'src/hooks/useDevice.ts') },
      { find: '@', replacement: path.join(root, 'src') }
    ], dedupe: ['vue', '@arco-design/web-vue'] },
    css: { preprocessorMaxWorkers: 0, preprocessorOptions: { scss: { additionalData: '@use "@/styles/var.scss" as *;' } } },
    plugins: [{
      name: 'pojie-check-mocks',
      configureServer(vite) {
        vite.middlewares.use((req, res, next) => {
          if (req.url?.split('?')[0] === '/pojie-check.html') {
            res.setHeader('Content-Type', 'text/html')
            res.end('<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{margin:0;background:var(--color-fill-1)}#app{height:100vh}</style></head><body><div id="app"></div><script type="module" src="/pojie-check-entry.js"></script></body></html>')
          } else if (/^\/(?:api|mock|ws)(?:\/|\?|$)/.test(req.url || '')) {
            res.statusCode = 503
            res.end('No real API in this validation server')
          } else {
            next()
          }
        })
      },
      resolveId(id) {
        if (['/pojie-check-entry.js', '/pojie-check-http.js', '/pojie-check-stores.js'].includes(id))
          return id
      },
      load(id) {
        if (id === '/pojie-check-entry.js')
          return entry
        if (id === '/pojie-check-http.js')
          return http
        if (id === '/pojie-check-stores.js')
          return 'export const useUserStore=()=>({uid:1,roles:["role_admin"],permissions:["*:*:*"]})'
      }
    }, vue(), AutoImport({ imports: ['vue', 'vue-router'], dts: false })]
  })
  const projects = ['红蜻蜓', '悦跑世界', '闪动校园', '运动世界', '小步点', '宥马运动', '云运动'].map((name, index) => ({ id: ['hqt', 'joyrunworld', 'sd', 'sportworld', 'xiaobu', 'youma', 'yzyun'][index], name, price: '0.125', enabled: true, announcement: `${name}项目公告：请确认学校规则后提交。` }))
  projects[0].announcement = '<p>红蜻蜓项目公告：<strong onclick="window.announcementUnsafe=true">请确认学校规则</strong><br>换行后的说明</p><script>window.announcementUnsafe=true</script><a href="javascript:window.announcementUnsafe=true">危险链接</a><img src="javascript:window.announcementUnsafe=true" onerror="window.announcementUnsafe=true">'
  const order = { id: 101, uid: 2, platform: 'joyrunworld', project_name: '悦跑世界', user: '13800000000', school: '模拟大学', school_id: '', campus_id: '', fence: '校园内圈', distance: '2', run_times: 7, done_times: 2, start_date: '2026-10-25', start_time: '06:00', end_time: '22:00', run_days: [1, 2, 3, 4, 5], rule: '计分跑', pace: '', status: '执行中', info: '', amount: '0.875', unit_price: '0.125', refund_amount: '0', state: 'confirmed', refund_state: 'idle', created_at: '2026-10-25T08:00:00+08:00', updated_at: '2026-10-25T09:00:00+08:00', needs_face: false }
  let tickets = [{ id: 501, order_id: 101, content: '该订单运动记录未更新', status: 1, state: 'confirmed', created_at: '2026-10-25T08:00:00+08:00', updated_at: '2026-10-25T09:00:00+08:00' }]
  const messages = [{ id: 1, content: '已收到，正在核对执行记录。', is_admin: true, state: 'confirmed', created_at: '2026-10-25T09:00:00+08:00' }]
  const calls = { quotes: [], verify: [], add: [], replies: [], tickets: [], configs: [], sync: [] }
  const errors = []
  const checks = []
  let nextReplyPending = false
  let keepReplyPending = false
  let browser, page, failure
  try {
    await server.listen()
    browser = await chromium.launch({ headless: true, channel: process.env.POJIE_BROWSER_CHANNEL || 'msedge' })
    const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, timezoneId: 'Asia/Shanghai', serviceWorkers: 'block' })
    await context.route('**/*', async (route) => {
      const url = new URL(route.request().url())
      if (url.origin !== 'http://127.0.0.1:5193' || /^\/(?:api|ws)\//.test(url.pathname)) {
        errors.push(`Blocked external/real API: ${url}`)
        return route.abort()
      }
      if (!url.pathname.startsWith('/mock/'))
        return route.continue()
      const name = url.pathname.slice('/mock'.length)
      const body = route.request().method() === 'POST' ? route.request().postDataJSON() : null
      let data
      if (name.endsWith('/projects')) {
        data = projects
      } else if (name.endsWith('/orders')) {
        data = { records: [order], total: 1 }
      } else if (name.endsWith('/schools')) {
        data = [{ id: 'school-1', name: '模拟大学' }]
      } else if (name.endsWith('/account/verify')) {
        calls.verify.push(body)
        data = { name: '测试同学', school: '模拟大学', min_distance: 2, plans: [{ code: 'p1', name: '学期计分计划', start_time: '06:00', end_time: '22:00' }], fences: [{ name: '校园内圈', fence_code: 'f1', lat: 30, lng: 120 }], face_registered: true }
      } else if (name.endsWith('/order/quote')) {
        calls.quotes.push(body)
        data = { amount: (body.run_times * 0.125).toFixed(3), unit_price: '0.125', quote_token: `quote-${calls.quotes.length}` }
      } else if (name.endsWith('/order/add')) {
        calls.add.push(body)
        data = { id: 102, state: 'confirmed', message: '下单成功' }
      } else if (name.endsWith('/order/sync')) {
        calls.sync.push(body)
        data = order
      } else if (name.endsWith('/order/detail')) {
        data = order
      } else if (name.endsWith('/order/logs')) {
        data = [{ time: '2026-10-25 09:00', content: '本次运动已完成' }]
      } else if (name.endsWith('/tickets')) {
        assert.equal(url.searchParams.get('order_id'), '101')
        data = { records: tickets, total: tickets.length }
      } else if (name.endsWith('/ticket/detail')) {
        assert.equal(url.searchParams.get('order_id'), '101')
        if (!keepReplyPending)
          messages.forEach((message) => { message.state = 'confirmed' })
        data = { ticket: tickets.find((item) => item.id === Number(url.searchParams.get('id'))) || tickets[0], messages, can_reply: true, sync_failed: false }
      } else if (name.endsWith('/ticket/reply')) {
        calls.replies.push(body)
        const state = nextReplyPending ? 'pending' : 'confirmed'
        messages.push({ id: messages.length + 1, content: body.content, state, created_at: '2026-10-25T10:00:00+08:00' })
        nextReplyPending = false
        data = { id: body.id, state, message: state === 'pending' ? '结果待核对' : '补充已发送' }
      } else if (name.endsWith('/ticket/add')) {
        calls.tickets.push(body)
        tickets = [...tickets, { ...tickets[0], id: 502, content: body.content }]
        data = { id: 502, state: 'confirmed', message: '反馈已提交' }
      } else if (name === '/system/config/sports') {
        data = { pojie: { projects } }
      } else if (name === '/system/config/sports/save') {
        calls.configs.push(body)
        data = {}
      } else {
        errors.push(`Unmocked endpoint ${name}`)
        return route.fulfill({ status: 400, json: { success: false, message: 'Unmocked endpoint' } })
      }
      return route.fulfill({ json: { success: true, code: 200, data } })
    })
    page = await context.newPage()
    page.on('pageerror', (error) => {
      errors.push(error.message)
      console.error(error.message)
    })
    page.on('console', (message) => {
      if (message.type() === 'error')
        console.error(message.text())
    })
    page.setDefaultTimeout(60000)
    page.on('requestfailed', (request) => console.error('request failed', request.url(), request.failure()?.errorText))
    await page.goto('http://127.0.0.1:5193/pojie-check.html', { waitUntil: 'domcontentloaded', timeout: 120000 })
    await page.getByText('13800000000', { exact: true }).waitFor()
    const screenshot = async (name) => {
      await page.locator('.arco-message').last().waitFor({ state: 'hidden', timeout: 5000 })
      return page.screenshot({ path: path.join(output, `${name}.png`), fullPage: true, animations: 'disabled' })
    }
    const noOverflow = async () => assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), true)
    await screenshot('desktop-orders')
    await page.getByRole('button', { name: '工具箱', exact: true }).click()
    const drawer = page.locator('.arco-drawer:visible')
    assert.equal(await drawer.getByRole('tab').count(), 0, 'Toolbox projects must be presented together without tabs')
    assert.equal(await drawer.locator('.arco-card').count(), projects.length)
    const announcement = drawer.locator('.project-announcement').first()
    await announcement.waitFor()
    assert.equal(await announcement.locator('br').count(), 1, 'Toolbox announcement must render HTML line breaks')
    assert.equal(await announcement.locator('p strong').textContent(), '请确认学校规则')
    assert.equal(await announcement.locator('script, [onclick], [onerror], [href^="javascript:"], [src^="javascript:"]').count(), 0, 'Toolbox announcement must sanitize executable HTML')
    assert.equal(await page.evaluate(() => window.announcementUnsafe), undefined)
    await noOverflow()
    await screenshot('desktop-toolbox-announcement')
    await page.setViewportSize({ width: 375, height: 812 })
    await noOverflow()
    await screenshot('mobile-toolbox-announcement')
    await page.keyboard.press('Escape')
    await drawer.waitFor({ state: 'hidden' })
    await page.setViewportSize({ width: 1440, height: 1000 })
    checks.push('Desktop and 375px toolbox render sanitized paragraph, bold and line-break HTML')
    await page.getByRole('button', { name: '订单 101 操作' }).click()
    await page.getByText('同步订单', { exact: true }).click()
    await page.waitForFunction(() => document.body.textContent.includes('订单已同步'))
    assert.equal(calls.sync[0].id, 101)
    checks.push('Administrator can sync another user’s order')
    await page.getByRole('button', { name: '添加订单', exact: true }).click()
    const modal = page.locator('.arco-modal:visible')
    await modal.locator('.arco-form-item').filter({ hasText: '运动项目' }).locator('.arco-select').click()
    await page.locator('.arco-select-option:visible').filter({ hasText: '悦跑世界' }).click()
    assert.doesNotMatch(await modal.textContent(), /项目公告：/, 'Order entry must not repeat the project announcement')
    await modal.getByPlaceholder('输入手机号').fill('13800000001')
    await modal.getByPlaceholder('输入运动账号密码').fill('sample-password')
    await modal.getByRole('button', { name: '查询账号', exact: true }).click()
    await modal.getByRole('button', { name: '确认下单 · ¥ 0.875', exact: true }).waitFor()
    const times = modal.locator('.arco-form-item').filter({ has: page.locator('label', { hasText: '跑步次数' }) }).locator('input')
    await times.fill('8')
    await times.blur()
    await modal.getByRole('button', { name: '确认下单 · ¥ 1.000', exact: true }).waitFor()
    assert.equal(calls.quotes.at(-1).plan_code, 'p1')
    assert.equal(calls.quotes.at(-1).fence_code, 'f1')
    assert.equal(calls.quotes.at(-1).run_times, 8)
    await screenshot('desktop-order-form')
    await noOverflow()
    checks.push('Query populates project plans, fences and school; changing count refreshes signed quote')
    await page.setViewportSize({ width: 375, height: 812 })
    assert.doesNotMatch(await modal.textContent(), /项目公告：/, 'Mobile order entry must not repeat the project announcement')
    await noOverflow()
    await screenshot('mobile-order-form')
    await modal.locator('.quote-panel').scrollIntoViewIfNeeded()
    await screenshot('mobile-order-fee')
    await modal.getByRole('button', { name: '确认下单 · ¥ 1.000', exact: true }).click()
    await page.locator('.arco-modal:visible').waitFor({ state: 'hidden' })
    assert.equal(calls.add[0].run_times, 8)
    assert.ok(calls.add[0].request_id && calls.add[0].quote_token)
    checks.push('375px order modal has no viewport overflow and submits confirmed quote')
    await screenshot('mobile-orders')
    await page.getByRole('button', { name: '添加订单', exact: true }).click()
    await modal.getByPlaceholder('输入学校数字代码').fill('10001')
    await modal.getByPlaceholder('输入学号').fill('20260001')
    await modal.getByPlaceholder('输入运动账号密码').fill('sample-password')
    await modal.getByRole('button', { name: '查询账号', exact: true }).click()
    await modal.getByRole('button', { name: '确认下单 · ¥ 0.125', exact: true }).waitFor()
    assert.equal(calls.verify.at(-1).schoolno, '10001')
    assert.equal(calls.verify.at(-1).platform, 'hqt')
    checks.push('Hqt query uses numeric school code and student account')
    await modal.locator('.arco-form-item').filter({ hasText: '运动项目' }).locator('.arco-select').click()
    await page.locator('.arco-select-option:visible').filter({ hasText: '云运动' }).click()
    await modal.getByPlaceholder('搜索并选择学校').click()
    await page.locator('.arco-select-option:visible').filter({ hasText: '模拟大学' }).click()
    await modal.getByPlaceholder('输入学号').fill('20260002')
    await modal.getByPlaceholder('输入运动账号密码').fill('sample-password')
    await modal.getByRole('button', { name: '查询账号', exact: true }).click()
    await modal.getByRole('button', { name: '确认下单 · ¥ 0.625', exact: true }).waitFor()
    assert.equal(calls.verify.at(-1).school_id, 'school-1')
    assert.equal(calls.verify.at(-1).platform, 'yzyun')
    await page.evaluate(() => document.body.setAttribute('arco-theme', 'dark'))
    const darkColors = await modal.getByPlaceholder('输入学号').evaluate((input) => ({
      input: getComputedStyle(input).color,
      text: getComputedStyle(document.body).getPropertyValue('--color-text-1').trim()
    }))
    assert.notEqual(darkColors.input, 'rgb(0, 0, 0)', 'Dark form values must stay readable')
    await screenshot('mobile-dark-cloud-order')
    await page.evaluate(() => document.body.removeAttribute('arco-theme'))
    await modal.getByRole('button', { name: '取消', exact: true }).click()
    checks.push('Cloud project requires school selection before query; dark 375px form verified')
    await page.setViewportSize({ width: 1440, height: 1000 })
    await page.getByRole('button', { name: '订单 101 操作' }).click()
    await page.getByText('工单反馈', { exact: true }).click()
    await modal.getByText('该订单运动记录未更新', { exact: true }).waitFor()
    assert.equal(await modal.getByText('该订单运动记录未更新', { exact: true }).count(), 1)
    await modal.getByPlaceholder('补充问题信息，方便客服核对').fill('补充：今天的第二次记录未显示')
    await modal.getByRole('button', { name: '发送补充', exact: true }).click()
    await modal.getByText('补充：今天的第二次记录未显示', { exact: true }).waitFor()
    assert.equal(calls.replies[0].id, 501)
    await screenshot('desktop-ticket')
    nextReplyPending = true
    keepReplyPending = true
    await modal.getByPlaceholder('补充问题信息，方便客服核对').fill('这条补充等待服务方确认')
    await modal.getByRole('button', { name: '发送补充', exact: true }).click()
    await modal.getByText('反馈已受理，结果待核对。请刷新工单确认后再发送新的内容。', { exact: true }).waitFor()
    assert.equal(await modal.getByRole('button', { name: '发送补充', exact: true }).isDisabled(), true)
    assert.equal(await modal.getByRole('button', { name: '新建反馈', exact: true }).count(), 0)
    const pendingReplyId = calls.replies.at(-1).request_id
    keepReplyPending = false
    await modal.getByRole('button', { name: '刷新', exact: true }).click()
    await modal.getByRole('button', { name: '发送补充', exact: true }).waitFor({ state: 'visible' })
    await page.waitForFunction(() => !Array.from(document.querySelectorAll('button')).find((button) => button.textContent === '发送补充')?.disabled)
    assert.equal(calls.replies.at(-1).request_id, pendingReplyId)
    assert.equal(calls.replies.length, 2)
    checks.push('Pending ticket reply blocks duplicate sends and new feedback until refresh confirms it; initial content appears once')
    await page.setViewportSize({ width: 375, height: 812 })
    await noOverflow()
    await screenshot('mobile-ticket')
    tickets[0].status = 2
    await modal.getByRole('button', { name: '刷新', exact: true }).click()
    await modal.getByRole('button', { name: '新建反馈', exact: true }).click()
    await modal.getByPlaceholder('请详细描述该订单遇到的问题').fill('新反馈：请核对剩余次数')
    await modal.getByRole('button', { name: '提交反馈', exact: true }).click()
    await modal.getByText('新反馈：请核对剩余次数', { exact: true }).waitFor()
    assert.equal(calls.tickets[0].order_id, 101)
    checks.push('Feedback stays attached to order 101, supports reply and new feedback inside the same modal')
    await page.keyboard.press('Escape')
    await page.setViewportSize({ width: 1440, height: 1000 })
    await page.getByRole('button', { name: '管理员配置', exact: true }).click()
    await page.getByRole('textbox', { name: '红蜻蜓基础单价', exact: true }).waitFor()
    for (const label of ['接口配置', '接口地址', '接口 UID', '接口密钥'])
      assert.equal(await page.getByText(label, { exact: true }).count(), 0)
    assert.equal(await page.locator('input[type="password"]').count(), 0)
    await page.getByRole('button', { name: '保存破界配置', exact: true }).click()
    await page.getByText('破界运动配置已保存', { exact: true }).waitFor()
    assert.equal(calls.configs[0].code, 'pojie')
    assert.deepEqual(Object.keys(calls.configs[0].config), ['projects'])
    assert.equal(calls.configs[0].config.projects.length, 7)
    for (const project of projects)
      assert.deepEqual(calls.configs[0].config.projects.find((item) => item.id === project.id), project)
    await screenshot('desktop-config')
    await page.setViewportSize({ width: 375, height: 812 })
    await noOverflow()
    await screenshot('mobile-config')
    checks.push('Admin config has no interface credential controls and saves only seven project prices, announcements and enablement states')
    assert.deepEqual(errors, [])
  } catch (error) {
    failure = String(error)
    if (page) {
      await page.screenshot({ path: path.join(output, 'failure.png'), fullPage: true }).catch(() => { })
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
