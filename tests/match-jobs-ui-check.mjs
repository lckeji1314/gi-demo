import assert from 'node:assert/strict'
import { Buffer } from 'node:buffer'
import fs from 'node:fs/promises'
import { createRequire } from 'node:module'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

// 真实 Vue 页面、Arco 组件及任务 composable；后端全部模拟，拒绝真实 API 和外网请求。
async function main() {
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
  const output = path.join(root, '.codex/tmp/match-jobs-ui-validation')
  const require = createRequire(path.join(root, 'package.json'))
  const pkg = (name) => import(pathToFileURL(require.resolve(name)).href)
  const { chromium } = await import(pathToFileURL(path.resolve(root, '../killer-ui-validation/node_modules/playwright/index.mjs')).href)
  const { createServer } = await pkg('vite')
  const vue = (await pkg('@vitejs/plugin-vue')).default
  const AutoImport = (await pkg('unplugin-auto-import/vite')).default
  await fs.mkdir(output, { recursive: true })
  const modules = {
    '/match-check-entry.js': `
import { createApp, h } from 'vue'
import Arco from '@arco-design/web-vue'
import ArcoIcon from '@arco-design/web-vue/es/icon'
import Page from '/src/views/order/match-submit/index.vue'
import GiPageLayout from '/src/components/GiPageLayout/GiPageLayout.vue'
import '@arco-themes/vue-gi-demo/css/arco.css'
import '/src/styles/index.scss'
import '/src/styles/arco-ui/index.less'
const app=createApp({render:()=>h(Page)})
app.use(Arco);app.use(ArcoIcon);app.component('GiPageLayout',GiPageLayout);app.mount('#app')
`,
    '/match-check-stores.js': `export const useUserStore=()=>({uid:42});export const useDictStore=()=>({dictData:{},getDictOptions:()=>[]})`,
    '/match-check-http.js': `
async function request({url,method='get',params,data,signal}) {
 const query=params?'?'+new URLSearchParams(Object.entries(params).filter(([,v])=>v!==undefined)):''
 const response=await fetch('/mock'+url+query,{method:method.toUpperCase(),signal,headers:{'Content-Type':'application/json'},body:data?JSON.stringify(data):undefined})
 const result=await response.json();if(!result.success){const error=new Error(result.message);error.response={status:response.status,data:result};throw error}return result
}
export default {get:(url,params,config={})=>request({url,params,...config}),post:(url,data,config={})=>request({url,data,method:'post',...config}),request}
`
  }
  const server = await createServer({
    configFile: false,
    envFile: false,
    root,
    cacheDir: path.join(output, 'vite-cache'),
    optimizeDeps: { entries: [], include: ['vue', '@arco-design/web-vue', '@arco-design/web-vue/es/icon', 'dayjs', 'xlsx'] },
    server: { host: '127.0.0.1', port: 5198, strictPort: true, hmr: false },
    resolve: { alias: [
      { find: '@/utils/http', replacement: '/match-check-http.js' },
      { find: /^@\/stores$/, replacement: '/match-check-stores.js' },
      { find: '@', replacement: path.join(root, 'src') }
    ], dedupe: ['vue', '@arco-design/web-vue'] },
    css: { preprocessorMaxWorkers: 0, preprocessorOptions: { scss: { additionalData: '@use "@/styles/var.scss" as *;' } } },
    plugins: [{
      name: 'match-job-isolated-check',
      configureServer(vite) {
        vite.middlewares.use((req, res, next) => {
          if (req.url?.split('?')[0] === '/match-check.html') {
            res.setHeader('Content-Type', 'text/html')
            res.end('<!doctype html><html lang="zh-CN"><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{margin:0;background:var(--color-fill-1)}#app{height:100vh}</style></head><body><div id="app"></div><script type="module" src="/match-check-entry.js"></script></body></html>')
          } else if (/^\/(?:api|mock|ws)(?:\/|\?|$)/.test(req.url || '')) {
            res.statusCode = 503
            res.end('No real API in validation server')
          } else {
            next()
          }
        })
      },
      resolveId: (id) => id in modules ? id : undefined,
      load: (id) => modules[id]
    }, vue(), AutoImport({ imports: ['vue', 'vue-router'], dts: false })]
  })
  const checks = []
  const errors = []
  const submissions = []
  const detailCalls = []
  let failNextPoll = false
  let jobs = []
  let browser, page
  const newJob = (overrides = {}) => ({
    jobId: 'fixture-job-2001',
    cid: 6546,
    status: 'running',
    total: 2001,
    processed: 0,
    successCnt: 0,
    failedCnt: 0,
    totalCost: '0',
    message: '',
    createdAt: '2026-11-24T12:00:00+08:00',
    updatedAt: '2026-11-24T12:01:00+08:00',
    ...overrides
  })
  try {
    await server.listen()
    browser = await chromium.launch({ headless: true, channel: 'msedge' })
    const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, reducedMotion: 'reduce', timezoneId: 'Asia/Shanghai', serviceWorkers: 'block' })
    await context.route('**/*', async (route) => {
      const url = new URL(route.request().url())
      if (url.origin !== 'http://127.0.0.1:5198' || /^\/(?:api|ws)\//.test(url.pathname)) {
        errors.push(`blocked external request ${url.pathname}`)
        return route.abort()
      }
      if (!url.pathname.startsWith('/mock/')) return route.continue()
      const name = url.pathname.slice(5)
      const body = route.request().method() === 'POST' ? route.request().postDataJSON() : null
      let data
      if (name === '/order/categories') {
        data = [{ id: 1, name: '示例课程', sort: 1 }]
      } else if (name === '/order/products') {
        data = [{ cid: 6546, name: '模拟匹配商品', price: '0.8752', fenlei: 1 }]
      } else if (name === '/order/product/detail') {
        data = { content: '用于验证批量匹配任务，无真实订单。' }
      } else if (name === '/order/favorites/cids') {
        data = []
      } else if (name === '/order/match_create') {
        submissions.push(body)
        data = newJob()
        jobs = [data]
      } else if (name === '/order/match_jobs') {
        data = jobs
      } else if (name.endsWith('/retry')) {
        jobs[0] = newJob({ processed: 1926, successCnt: 1926, failedCnt: 0 })
        data = jobs[0]
      } else if (name.startsWith('/order/match_jobs/')) {
        if (failNextPoll) {
          failNextPoll = false
          return route.fulfill({ status: 503, json: { success: false, message: '模拟连接中断，后台任务仍在处理' } })
        }
        const job = jobs.find((item) => item.jobId === name.split('/').at(-1))
        assert.ok(job)
        const current = Number(url.searchParams.get('page'))
        const pageSize = Number(url.searchParams.get('pageSize'))
        const filterStatus = url.searchParams.get('status') || ''
        const total = filterStatus === 'failed' ? job.failedCnt : job.total
        detailCalls.push({ jobId: job.jobId, current, pageSize, status: filterStatus })
        const offset = (current - 1) * pageSize
        const results = Array.from({ length: Math.max(0, Math.min(pageSize, total - offset)) }, (_, index) => {
          const row = (filterStatus === 'failed' ? job.successCnt : 0) + offset + index
          const status = row < job.successCnt ? 'success' : row < job.processed ? 'failed' : 'pending'
          return { index: row, school: '自动识别', account: `fixture-${row}`, inputCourse: '管理英语1', status, matchedCourse: status === 'success' ? '管理英语1' : '', matchedKcid: '', similarity: status === 'success' ? 100 : 0, msg: status === 'failed' ? '查课超时，已重试 3 次' : status === 'success' ? '订单已创建' : '等待处理', oid: status === 'success' ? `order-${row}` : '' }
        })
        data = { job, results, total, page: current, pageSize }
      } else {
        errors.push(`unmocked endpoint ${name}`)
        return route.fulfill({ status: 400, json: { success: false, message: 'Unmocked endpoint' } })
      }
      return route.fulfill({ json: { success: true, code: 200, data } })
    })
    page = await context.newPage()
    page.on('pageerror', (error) => errors.push(error.message))
    page.setDefaultTimeout(20000)
    await page.goto('http://127.0.0.1:5198/match-check.html', { waitUntil: 'domcontentloaded', timeout: 240000 })
    await page.getByRole('button', { name: '提交匹配任务', exact: true }).waitFor()
    await page.locator('.gi-order-top-panel .arco-select').click()
    await page.getByText('模拟匹配商品', { exact: true }).last().click()
    await page.locator('textarea').fill(Array.from({ length: 2001 }, (_, i) => `fixture-${i} fixture-password 管理英语1`).join('\n'))
    await page.getByRole('button', { name: '提交匹配任务', exact: true }).click()
    await page.getByText('已处理 0 / 2001 条', { exact: true }).waitFor()
    assert.equal(submissions.length, 1)
    assert.equal(submissions[0].inputs.length, 2001)
    assert.ok(submissions[0].requestId)
    assert.equal(await page.getByText('成功 0 条', { exact: true }).count(), 1)
    assert.equal(await page.locator('.match-job-results .arco-table-body tbody tr').count(), 50)
    checks.push('2001 rows accepted as background task; zero success shown until persisted progress; 50 result rows rendered')
    jobs[0] = newJob({ status: 'completed', processed: 2001, successCnt: 1926, failedCnt: 75, totalCost: '1685.6352' })
    await page.getByRole('button', { name: '刷新任务', exact: true }).click()
    await page.getByText('已处理 2001 / 2001 条', { exact: true }).waitFor()
    const pagination = page.locator('.match-job-pagination')
    await pagination.locator('.arco-pagination-item-next').click()
    await page.getByText('fixture-50', { exact: true }).waitFor()
    assert.ok(detailCalls.some((call) => call.current === 2))
    await page.getByText('只看失败', { exact: true }).click()
    await page.getByText('fixture-1926', { exact: true }).waitFor()
    await page.getByText('查课超时，已重试 3 次', { exact: true }).first().waitFor()
    assert.ok(detailCalls.some((call) => call.current === 1 && call.status === 'failed'))
    assert.equal(await pagination.getByText('共 75 条', { exact: true }).count(), 1)
    assert.equal(await page.getByText('fixture-0', { exact: true }).count(), 0)
    assert.equal(await page.locator('.match-job-results .arco-table-body tbody tr').count(), 50)
    await pagination.locator('.arco-pagination-item-next').click()
    await page.getByText('fixture-1976', { exact: true }).waitFor()
    assert.ok(detailCalls.some((call) => call.current === 2 && call.status === 'failed'))
    assert.equal(await page.locator('.match-job-results .arco-table-body tbody tr').count(), 25)
    checks.push('failure filter finds accounts beyond the first all-results page, uses server filtered total 75 and paginates failures')
    await page.locator('.match-job-panel').evaluate((element) => element.scrollIntoView({ block: 'start' }))
    await page.screenshot({ path: path.join(output, 'desktop-failures.png'), fullPage: true, animations: 'disabled' })
    await page.reload()
    await page.getByText('已处理 2001 / 2001 条', { exact: true }).waitFor()
    assert.equal(submissions.length, 1)
    checks.push('server pagination requests page 2; reload restores task without resubmission')
    await page.getByText('只看失败', { exact: true }).click()
    await page.getByText('fixture-1926', { exact: true }).waitFor()
    await pagination.locator('.arco-pagination-item-next').click()
    await page.getByText('fixture-1976', { exact: true }).waitFor()
    await page.getByRole('button', { name: '仅重试失败项', exact: true }).click()
    await page.getByText('已处理 1926 / 2001 条', { exact: true }).waitFor()
    await page.getByText('暂无失败记录', { exact: true }).waitFor()
    assert.equal(detailCalls.at(-1).current, 1)
    assert.equal(detailCalls.at(-1).status, 'failed')
    assert.equal(submissions.length, 1)
    checks.push('retry uses existing job endpoint, resets filtered page to 1, and shows empty failures without resubmitting successes')
    failNextPoll = true
    await page.getByRole('button', { name: '刷新任务', exact: true }).click()
    await page.getByText('模拟连接中断，后台任务仍在处理', { exact: true }).waitFor()
    assert.equal(await page.getByText('处理中', { exact: true }).count() > 0, true)
    await page.getByRole('button', { name: '立即刷新', exact: true }).click()
    await page.getByText('模拟连接中断，后台任务仍在处理', { exact: true }).waitFor({ state: 'hidden' })
    checks.push('poll error keeps running status; manual reconnect recovers')
    jobs.push(newJob({ jobId: 'fixture-old-job', status: 'paused', total: 12, processed: 10, successCnt: 10, totalCost: '8.752', message: '余额不足，请充值后继续', createdAt: '2026-11-23T10:00:00+08:00' }))
    await page.getByRole('button', { name: '刷新任务', exact: true }).click()
    await page.locator('.match-job-select').click()
    await page.getByText(/12 条 · 已暂停/).last().click()
    await page.getByRole('button', { name: '继续处理剩余订单', exact: true }).waitFor()
    assert.equal(detailCalls.at(-1).status, '')
    await page.getByText('fixture-0', { exact: true }).waitFor()
    checks.push('recent job switch shows paused state and resume action')
    await page.getByText('文件导入', { exact: true }).click()
    const csv = `账号,密码,课程\n${Array.from({ length: 2001 }, (_, i) => `file-fixture-${i},fixture-password,管理英语1`).join('\n')}`
    await page.locator('#matchFileInput').setInputFiles({ name: 'fixture-2001.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) })
    await page.getByText('解析成功！共 2001 条数据', { exact: true }).waitFor()
    assert.equal(await page.locator('.match-file-preview-row').count(), 50)
    await page.locator('.match-file-preview .arco-pagination-item-next').click()
    await page.getByText('file-fixture-50', { exact: true }).waitFor()
    checks.push('2001-row CSV parsed with only 50 preview rows rendered, next page retains correct row indices')
    await page.locator('.arco-message').first().waitFor({ state: 'hidden' })
    const shot = async (name) => {
      await page.locator('.match-job-panel').evaluate((element) => element.scrollIntoView({ block: 'start' }))
      await page.screenshot({ path: path.join(output, `${name}.png`), fullPage: true, animations: 'disabled' })
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), true)
    }
    await shot('desktop-light')
    await page.evaluate(() => document.body.setAttribute('arco-theme', 'dark'))
    await shot('desktop-dark')
    await page.setViewportSize({ width: 390, height: 844 })
    await shot('mobile-dark')
    await page.evaluate(() => document.body.removeAttribute('arco-theme'))
    await shot('mobile-light')
    await page.getByRole('button', { name: '刷新任务', exact: true }).focus()
    await page.keyboard.press('Tab')
    assert.equal(await page.evaluate(() => document.activeElement?.tagName !== 'BODY'), true)
    assert.equal(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches), true)
    checks.push('1440/390 light and dark screenshots; no document overflow; keyboard focus and reduced motion')
    assert.deepEqual(errors, [])
    await fs.writeFile(path.join(output, 'report.json'), JSON.stringify({ checks, errors, submissions: submissions.length, detailCalls }, null, 2))
    process.stdout.write(`${JSON.stringify({ checks, output }, null, 2)}\n`)
  } catch (error) {
    if (page) await page.screenshot({ path: path.join(output, 'failure.png'), fullPage: true, timeout: 10000 }).catch(() => {})
    throw error
  } finally {
    await browser?.close()
    await server.close()
  }
}

main().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
