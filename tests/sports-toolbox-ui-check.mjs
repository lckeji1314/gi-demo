import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { createRequire } from 'node:module'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

// Real parent pages, drawers and order modals; all backend traffic is mocked.
async function main() {
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const copNoticeMode = process.env.TOOLBOX_MODE === 'cop-notice'
  const output = path.join(root, copNoticeMode ? '.codex/tmp/cop-notice-validation' : '.codex/tmp/sports-toolbox-validation')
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
  const pages = {
    pojie: 'campus-sports/pojie-sports',
    xingtu: 'campus-sports/xingtu-sports',
    lightning: 'campus-sports/lightning-sports',
    thunder: 'campus-sports/thunder-sports',
    whale: 'campus-sports/whale-sports',
    killer: 'campus-sports/killer-sports',
    cop: 'qg_dk/cop_dk'
  }
  const entry = `
import { createApp, h } from 'vue'
import { createPinia } from 'pinia'
import Arco, { Modal, Drawer } from '@arco-design/web-vue'
import ArcoIcon from '@arco-design/web-vue/es/icon'
import GiPageLayout from '/src/components/GiPageLayout/GiPageLayout.vue'
import GiFilterBar from '/src/components/GiFilterBar/GiFilterBar.vue'
import GiTable from '/src/components/GiTable/GiTable.vue'
import '@arco-themes/vue-gi-demo/css/arco.css'
import '/src/styles/index.scss'
import '/src/styles/arco-ui/index.less'
const pages = { ${Object.entries(pages).map(([key, value]) => `${key}: () => import('/src/views/${value}/index.vue')`).join(',')} }
const Page = (await pages[new URL(location.href).searchParams.get('page')]()).default
const app = createApp({render:()=>h('main',{style:{height:'100vh',overflow:'auto'}},h(Page))})
app.use(createPinia());app.use(Arco);app.use(ArcoIcon)
app.component('GiPageLayout',GiPageLayout);app.component('GiFilterBar',GiFilterBar);app.component('GiTable',GiTable)
app.directive('throttle-click',{});app.directive('mobile-tabs',{});app.directive('permission',{})
Modal._context=app._context;Drawer._context=app._context
app.mount('#app')
`
  const http = `
async function request({url,method='get',params,data,signal}) {
 const query=params?'?'+new URLSearchParams(Object.entries(params).filter(([,v])=>v!==undefined)):''
 const response=await fetch('/mock'+url+query,{method:method.toUpperCase(),signal,headers:{'Content-Type':'application/json'},body:data?JSON.stringify(data):undefined})
 const result=await response.json();if(!result.success)throw new Error(result.message);return result
}
export default {get:(url,params,config={})=>request({url,params,...config}),post:(url,data,config={})=>request({url,data,method:'post',...config}),request}
export const http={};export const getToken=()=>'';export const executeTokenRefresh=async()=>'';export const fetchWithAuth=fetch
`
  const modules = {
    '/toolbox-entry.js': entry,
    '/toolbox-http.js': http,
    '/toolbox-stores.js': 'export const useUserStore=()=>({uid:1,roles:["role_admin"],permissions:["*:*:*"]})',
    '/toolbox-hooks.js': ['useDevice', 'useTable', 'useTableVirtual', 'useBreakpoint', 'usePagination'].map((name) => `export { ${name} } from '/src/hooks/${name}.ts'`).join('\n')
  }
  const server = await createServer({
    configFile: false,
    envFile: false,
    root,
    cacheDir: path.join(root, '.codex/tmp/sports-toolbox-validation/vite-cache'),
    optimizeDeps: { entries: [], include: ['vue', '@arco-design/web-vue', '@arco-design/web-vue/es/icon', '@arco-design/web-vue/es/icon/icon-info-circle', '@amap/amap-jsapi-loader', 'axios', 'dayjs', '@vueuse/core', 'pinia', 'lodash-es', 'vue-draggable-plus'] },
    server: { host: '127.0.0.1', port: 5196, strictPort: true, hmr: false },
    resolve: { alias: [
      { find: '@/utils/http', replacement: '/toolbox-http.js' },
      { find: /^@\/stores$/, replacement: '/toolbox-stores.js' },
      { find: /^@\/hooks$/, replacement: '/toolbox-hooks.js' },
      { find: '@', replacement: path.join(root, 'src') }
    ], dedupe: ['vue', '@arco-design/web-vue'] },
    css: { preprocessorMaxWorkers: 0, preprocessorOptions: { scss: { additionalData: '@use "@/styles/var.scss" as *;' } } },
    plugins: [{
      name: 'toolbox-isolated-check',
      configureServer(vite) {
        vite.middlewares.use((req, res, next) => {
          if (req.url?.split('?')[0] === '/toolbox-check.html') {
            res.setHeader('Content-Type', 'text/html')
            res.end('<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{margin:0;background:var(--color-fill-1)}#app{height:100vh}</style></head><body><div id="app"></div><script type="module" src="/toolbox-entry.js"></script></body></html>')
          } else if (/^\/(?:api|mock|ws)(?:\/|\?|$)/.test(req.url || '')) {
            res.statusCode = 503
            res.end('No real backend is available in this test')
          } else {
            next()
          }
        })
      },
      resolveId: (id) => id in modules ? id : undefined,
      load: (id) => modules[id]
    }, vue(), AutoImport({ imports: ['vue', 'vue-router'], dts: false })]
  })

  const announcement = '<p>项目公告：<strong onclick="window.announcementUnsafe=true">请确认学校规则</strong><br>换行后的说明 <a href="https://example.test/guide" target="_blank">查看教程</a> https://example.test/plain</p><script>window.announcementUnsafe=true</script><a href="javascript:window.announcementUnsafe=true">危险链接</a><img src="javascript:window.announcementUnsafe=true" onerror="window.announcementUnsafe=true">'
  const copNoticeFixture = copNoticeMode ? await fs.readFile(path.join(root, 'tests/fixtures/cop-upstream-notice.html'), 'utf8') : ''
  const plainNotice = '纯文本公告第一行\n第二行：请保留换行\n第三行：联系管理员'
  const unsafeNotice = '<div style="display:flex; gap:8px; color:#ee4444; position:fixed; inset:0; z-index:999999; background-image:url(https://example.test/pixel)" onclick="window.announcementUnsafe=true"><strong>安全样式校验</strong><span>可保留文字</span></div><script>window.announcementUnsafe=true</script><a href="javascript:window.announcementUnsafe=true">无效链接</a><img src="javascript:window.announcementUnsafe=true" onerror="window.announcementUnsafe=true">'
  const pojie = [{ id: 'hqt', name: '红蜻蜓' }, { id: 'joyrunworld', name: '悦跑世界' }].map((item) => ({ ...item, enabled: true, price: '0.125', announcement }))
  const xingtu = [{ id: 'first', name: '星途按次项目', is_school: 0 }, { id: 'second', name: '星途学校项目', is_school: 1 }].map((item) => ({ ...item, price: '0.250000', billing_method: 2, verification_method: 1, is_identity: 0, is_device: 0, is_running: 0, is_activation: 0, api_url: '', plan_name: 0, announcement }))
  const lightning = [{ id: 'shandian_xbd', name: '小步点' }, { id: 'shandian_ydsj', name: '运动世界' }].map((item) => ({ ...item, basePrice: '0.125', announcement }))
  const thunder = [{ id: 'leidian_bdlp', name: '步道乐跑' }, { id: 'leidian_bdlr', name: '步道人脸跑' }].map((item) => ({ ...item, price: '0.250', announcement, urls: [{ name: '授权教程', url: 'https://example.test/auth' }] }))
  const whale = [{ code: 'bdlp', name: '步道乐跑' }, { code: 'keep', name: 'Keep' }].map((item) => ({ ...item, basePrice: '0.500', calcType: 'KM', needPassword: true, announcement }))
  const copNames = ['职校家园', '黔职通', '工学云', '校友帮', '习讯云&宁夏', '学习通', '慧职教', '广西职业', '江西智慧教育', '成学云', '博行']
  const copPrices = Object.fromEntries(['zxjy', 'qzt', 'gxy', 'xyb', 'xxy', 'xxt', 'hzj', 'gxzy', 'jxzhjy', 'cxy', 'bx'].map((id) => [id, 0.25]))
  const cases = [
    { page: 'pojie', names: pojie.map((p) => p.name), field: '运动项目', selected: '悦跑世界' },
    { page: 'xingtu', names: xingtu.map((p) => p.name), field: '运动项目', selected: '星途学校项目' },
    { page: 'lightning', names: lightning.map((p) => p.name), field: '选择项目', selected: '运动世界' },
    { page: 'thunder', names: thunder.map((p) => p.name), field: '选择平台', selected: '步道人脸跑' },
    { page: 'whale', names: whale.map((p) => p.name), field: '选择平台', selected: 'Keep' },
    { page: 'killer', names: ['杀手运动'], field: '跑步类型' },
    { page: 'cop', names: copNames, field: '平台', selected: '黔职通' }
  ]
  const checks = []
  const requestedPages = (copNoticeMode ? 'cop' : process.env.TOOLBOX_PAGES || '').split(',').filter(Boolean)
  const selectedCases = requestedPages.length ? cases.filter((test) => requestedPages.includes(test.page)) : cases
  const resultName = requestedPages.length ? `results-${selectedCases.map((test) => test.page).join('-')}.json` : 'results.json'
  const calls = []
  const errors = []
  const measurements = []
  let browser, page, failure
  try {
    await server.listen()
    browser = await chromium.launch({ headless: true, channel: process.env.SPORTS_BROWSER_CHANNEL || 'msedge' })
    const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, timezoneId: 'Asia/Shanghai', serviceWorkers: 'block' })
    await context.route('**/*', async (route) => {
      const request = route.request()
      const url = new URL(request.url())
      if (url.origin !== 'http://127.0.0.1:5196' || /^\/(?:api|ws)(?:\/|$)/.test(url.pathname)) {
        errors.push(`Blocked external or real API: ${url}`)
        return route.abort()
      }
      if (!url.pathname.startsWith('/mock/')) return route.continue()
      const name = url.pathname.slice('/mock'.length)
      calls.push({ name, method: request.method(), query: Object.fromEntries(url.searchParams) })
      let data
      if (name === '/campus-sports/pojie/projects') {
        data = pojie
      } else if (name === '/xingtu/projects') {
        data = xingtu
      } else if (name === '/xingtu/schools') {
        data = ['预选项目学校']
      } else if (name === '/xingtu/tracks') {
        data = []
      } else if (name === '/lightning_order/config') {
        data = { lightningList: lightning }
      } else if (name === '/thunder/config') {
        data = { leidianList: thunder }
      } else if (name === '/whale/config') {
        data = whale
      } else if (name === '/whale/choice/const') {
        data = {}
      } else if (name === '/killer_sports/config') {
        data = { ydsj: [], base_price: '0.50', announcement }
      } else if (name === '/killer_sports/query_price') {
        data = [{ price: '0.50', priceMorning: '0.75' }]
      } else if (name === '/cop_order/config') {
        data = { announcement: copNoticeMode ? '' : announcement, prices: copPrices, addprice: 1 }
      } else if (name === '/cop_order/getNotice') {
        data = copNoticeMode ? [copNoticeFixture, plainNotice, unsafeNotice].map((content) => ({ content })) : []
      } else if (name === '/cop_order/getSchoolList') {
        data = []
      } else if (name === '/common/dict/getDictData') {
        data = { jg_price_scale: [{ value: '2' }] }
      } else if (/\/(?:orders|list)$/.test(name)) {
        data = { records: [], list: [], total: 0 }
      } else {
        errors.push(`Unmocked API ${request.method()} ${name}`)
        return route.fulfill({ status: 400, json: { success: false, message: 'No mock for this request' } })
      }
      return route.fulfill({ json: { success: true, code: 200, data } })
    })
    page = await context.newPage()
    page.setDefaultTimeout(20000)
    page.setDefaultNavigationTimeout(180000)
    page.on('pageerror', (error) => errors.push(error.message))
    const screenshot = (name) => page.screenshot({ path: path.join(output, `${name}.png`), fullPage: true, animations: 'disabled' })
    const settledDrawer = async (drawer, width) => {
      await drawer.waitFor()
      await page.waitForFunction((expectedWidth) => {
        const element = Array.from(document.querySelectorAll('.arco-drawer')).find((node) => node.getBoundingClientRect().width > 0)
        if (!element) return false
        const box = element.getBoundingClientRect()
        return Math.abs(box.width - expectedWidth) <= 1 && box.left >= -1 && box.right <= innerWidth + 1
      }, width)
    }
    const noOverflow = async (label) => {
      const sizes = await page.evaluate(() => ({ viewport: innerWidth, page: document.documentElement.scrollWidth }))
      assert.ok(sizes.page <= sizes.viewport + 1, `${label}: ${JSON.stringify(sizes)}`)
    }
    for (const test of selectedCases) {
      await page.setViewportSize({ width: 1440, height: 1000 })
      await page.goto(`http://127.0.0.1:5196/toolbox-check.html?page=${test.page}`, { waitUntil: 'domcontentloaded' })
      await page.getByRole('button', { name: '工具箱', exact: true }).click()
      const drawer = page.locator('.arco-drawer:visible')
      const cards = drawer.locator('.sports-toolbox-panel')
      await cards.last().waitFor()
      await settledDrawer(drawer, 520)
      assert.equal(await cards.count(), test.names.length, `${test.page}: all project cards must be present`)
      assert.equal(await drawer.getByRole('tab').count(), 0, `${test.page}: no tabs`)
      if (test.page !== 'killer') {
        for (const name of test.names) assert.ok(await cards.filter({ has: page.locator('.arco-card-header-title', { hasText: name }) }).isVisible(), `${name} card must be rendered`)
      }
      if (copNoticeMode) {
        await verifyCopNotice({ page, drawer, fixture: copNoticeFixture, plainNotice, screenshot, settledDrawer, noOverflow, checks, measurements })
        assert.ok(calls.some((call) => call.name === '/cop_order/getNotice'), 'The real parent page must fetch upstream notices')
        continue
      }
      const notice = test.page === 'cop' ? drawer.locator('.cop-toolbox-announcements__item').first() : cards.first().locator('.project-announcement')
      assert.equal(await notice.locator('br').count(), 1)
      assert.equal(await notice.locator('p strong').textContent(), '请确认学校规则')
      assert.equal(await notice.locator('a').filter({ hasText: '查看教程' }).getAttribute('href'), 'https://example.test/guide')
      assert.equal(await notice.locator('a').filter({ hasText: '查看教程' }).getAttribute('rel'), 'noopener noreferrer')
      if (test.page !== 'cop') assert.equal(await notice.locator('a[href="https://example.test/plain"]').textContent(), 'https://example.test/plain', 'Bare URLs should remain clickable without corrupting existing links')
      assert.equal(await notice.locator('script, [onclick], [onerror], [href^="javascript:"], [src^="javascript:"]').count(), 0)
      assert.equal(await page.evaluate(() => window.announcementUnsafe), undefined)
      assert.ok(Math.abs((await drawer.boundingBox()).width - 520) <= 1, `${test.page}: desktop drawer width`)
      await noOverflow(test.page)
      await screenshot(`${test.page}-desktop-toolbox`)
      await page.setViewportSize({ width: 375, height: 812 })
      await settledDrawer(drawer, 375)
      await noOverflow(`${test.page} mobile`)
      await screenshot(`${test.page}-mobile-toolbox`)
      await page.evaluate(() => document.body.setAttribute('arco-theme', 'dark'))
      await screenshot(`${test.page}-mobile-dark-toolbox`)
      await page.evaluate(() => document.body.removeAttribute('arco-theme'))
      const target = cards.nth(test.page === 'killer' ? 0 : 1)
      const addButton = target.getByRole('button', { name: /^添加.*订单$/ })
      await addButton.scrollIntoViewIfNeeded()
      await addButton.click()
      await drawer.waitFor({ state: 'hidden' })
      const modal = page.locator('.arco-modal:visible')
      await modal.waitFor()
      const field = modal.locator('.arco-form-item').filter({ has: page.locator('.arco-form-item-label', { hasText: test.field }) }).first()
      await field.waitFor()
      if (test.selected) assert.ok((await field.textContent()).includes(test.selected), `${test.page}: selected project must be ${test.selected}`)
      assert.doesNotMatch(await modal.textContent(), /项目公告：/, `${test.page}: order form must stay free of project announcements`)
      if (test.page === 'xingtu') {
        await modal.getByPlaceholder('搜索学校').click()
        await page.locator('.arco-select-option:visible').filter({ hasText: '预选项目学校' }).waitFor()
        assert.ok(calls.some((call) => call.name === '/xingtu/schools' && call.query.project_id === 'second'))
        await modal.locator('.arco-modal-header').click()
        await page.locator('.arco-select-dropdown:visible').waitFor({ state: 'hidden' })
      }
      await modal.locator('.arco-modal-body').evaluate((body) => {
        body.scrollTop = 0
      })
      await noOverflow(`${test.page} mobile order`)
      await screenshot(`${test.page}-mobile-preselected-order`)
      checks.push(`${test.page}: all cards, safe rich HTML, 520px desktop/375px mobile/dark, toolbox-to-order selection`)
      process.stdout.write(`Passed ${test.page}\n`)
    }
    assert.deepEqual(errors, [])
  } catch (error) {
    failure = String(error)
    if (page) {
      await screenshotFailure(page, output)
    }
    throw error
  } finally {
    await fs.writeFile(path.join(output, resultName), JSON.stringify({ status: failure ? 'failed' : 'passed', failure, checks, measurements, errors, calls }, null, 2))
    await browser?.close()
    await server.close()
    process.stdout.write(JSON.stringify({ status: failure ? 'failed' : 'passed', checks, output }, null, 2))
  }
}

async function verifyCopNotice({ page, drawer, fixture, plainNotice, screenshot, settledDrawer, noOverflow, checks, measurements }) {
  const notices = drawer.locator('.cop-toolbox-announcements__item')
  await notices.filter({ hasText: 'GXY打卡指引' }).waitFor()
  assert.equal(await notices.count(), 3, 'The upstream endpoint should supply HTML, plain text and the security probe')
  const rich = notices.filter({ hasText: 'GXY打卡指引' })
  const plain = notices.filter({ hasText: '纯文本公告第一行' })
  const security = notices.filter({ hasText: '安全样式校验' })
  const viewport = drawer.locator('.cop-announcement-viewport')
  const richLayout = await rich.evaluate((element) => ({
    whiteSpace: getComputedStyle(element).whiteSpace,
    height: element.getBoundingClientRect().height,
    flexRows: Array.from(element.querySelectorAll('div')).filter((node) => getComputedStyle(node).display === 'flex').length
  }))
  measurements.push({ name: 'desktop-rich-html', ...richLayout })
  assert.equal(richLayout.whiteSpace, 'normal', 'Indented HTML source must not create visible blank lines')
  assert.ok(richLayout.flexRows >= 4, 'The real upstream notice must keep its four flex rows')
  assert.ok(richLayout.height < 1000, `HTML notice is unexpectedly tall: ${richLayout.height}px`)
  assert.equal(await rich.locator('br').count(), (fixture.match(/<br\b[^>]*>/gi) || []).length)
  assert.equal(await rich.getByRole('link', { name: '链接1', exact: true }).getAttribute('href'), 'http://location.copilotai.top:3997/')
  assert.equal(await rich.getByRole('link', { name: '链接2', exact: true }).getAttribute('href'), 'http://location.tspost.top:3997/')
  assert.equal(await rich.getByRole('link', { name: '链接3', exact: true }).getAttribute('href'), 'http://82.156.247.209:3997/')
  assert.equal(await rich.getByText('260807', { exact: true }).evaluate((node) => getComputedStyle(node).fontWeight), '600')
  assert.equal(await plain.evaluate((node) => getComputedStyle(node).whiteSpace), 'pre-wrap')
  assert.equal((await plain.textContent()).trim(), plainNotice)
  assert.equal(await security.locator('strong').textContent(), '安全样式校验')
  assert.equal(await notices.locator('script, [onclick], [onerror], [href^="javascript:"], [src^="javascript:"]').count(), 0)
  const unsafeStyles = await notices.evaluateAll((elements) => elements.flatMap((element) => Array.from(element.querySelectorAll('[style]')).map((node) => node.getAttribute('style'))).filter((style) => /position\s*:|z-index\s*:|background-image\s*:|url\s*\(|expression\s*\(|!important|var\s*\(/i.test(style)))
  assert.deepEqual(unsafeStyles, [], 'Unsafe inline styles must remain stripped')
  assert.equal(await page.evaluate(() => window.announcementUnsafe), undefined)
  const defaultSanitizer = await page.evaluate(async () => {
    const { sanitizeHtml } = await import('/src/utils/sanitizeHtml.ts')
    return sanitizeHtml('<div style="display:flex;color:red">默认公告</div>')
  })
  assert.doesNotMatch(defaultSanitizer, /style=/, 'Presentation styles must remain opt-in for COP')
  checks.push('Real upstream HTML keeps flex, links, br and formatting without indentation gaps; plain text keeps its three lines; unsafe markup/styles remain stripped')

  const measureViewport = async (name, collapsed) => {
    const result = await viewport.evaluate((node) => ({ height: node.getBoundingClientRect().height, scrollHeight: node.scrollHeight, clientHeight: node.clientHeight }))
    measurements.push({ name, ...result })
    if (collapsed) {
      assert.ok(result.height >= 200 && result.height <= 262, `${name}: preview should be bounded to 240/260px: ${JSON.stringify(result)}`)
      assert.ok(result.scrollHeight > result.clientHeight + 20, `${name}: the long announcement must actually overflow its preview`)
    } else {
      assert.ok(result.height > 280 && result.height < 1200, `${name}: expanded notice must remain compact: ${JSON.stringify(result)}`)
      assert.ok(Math.abs(result.scrollHeight - result.clientHeight) <= 2, `${name}: expanded content must not remain clipped`)
    }
  }
  await drawer.getByRole('button', { name: '展开完整公告', exact: true }).waitFor()
  await measureViewport('desktop-collapsed', true)
  await noOverflow('COP desktop announcement')
  await screenshot('cop-notice-desktop-collapsed')
  await drawer.getByRole('button', { name: '展开完整公告', exact: true }).click()
  await drawer.getByRole('button', { name: '收起公告', exact: true }).waitFor()
  await measureViewport('desktop-expanded', false)
  await drawer.locator('.arco-drawer-body').evaluate((node) => {
    node.scrollTop = 0
  })
  await screenshot('cop-notice-desktop-expanded')
  await drawer.getByRole('button', { name: '收起公告', exact: true }).click()
  await measureViewport('desktop-recollapsed', true)
  checks.push('Desktop long notice expands fully and collapses back to its bounded preview')

  await page.setViewportSize({ width: 375, height: 812 })
  await settledDrawer(drawer, 375)
  await drawer.locator('.arco-drawer-body').evaluate((node) => {
    node.scrollTop = 0
  })
  await measureViewport('mobile-collapsed', true)
  await noOverflow('COP mobile announcement')
  assert.ok(await viewport.evaluate((node) => node.scrollWidth <= node.clientWidth + 1), 'The announcement itself must not overflow horizontally')
  await screenshot('cop-notice-mobile-collapsed')
  await rich.getByRole('link', { name: '链接1', exact: true }).focus()
  await drawer.getByRole('button', { name: '收起公告', exact: true }).waitFor()
  await measureViewport('mobile-expanded-by-focus', false)
  await drawer.locator('.arco-drawer-title').click()
  await drawer.locator('.arco-drawer-body').evaluate((node) => {
    node.scrollTop = 0
  })
  await noOverflow('COP mobile expanded announcement')
  await screenshot('cop-notice-mobile-expanded')
  await page.evaluate(() => document.body.setAttribute('arco-theme', 'dark'))
  await screenshot('cop-notice-mobile-dark-expanded')
  await drawer.getByRole('button', { name: '收起公告', exact: true }).click()
  await measureViewport('mobile-dark-recollapsed', true)
  await drawer.locator('.arco-drawer-body').evaluate((node) => {
    node.scrollTop = 0
  })
  await screenshot('cop-notice-mobile-dark-collapsed')
  checks.push('375px and dark layouts have no horizontal overflow; focusing an announcement link reveals its full content')
}

async function screenshotFailure(page, output) {
  await page.screenshot({ path: path.join(output, 'failure.png'), fullPage: true }).catch(() => {})
  await fs.writeFile(path.join(output, 'failure-dom.txt'), await page.locator('body').textContent().catch(() => ''))
}

main().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
