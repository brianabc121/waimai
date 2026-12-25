// 几个页面开着不动，SECS 秒里自己发了多少请求；HIDDEN=1 时当作标签页被切到后台。
// HINT='{"b":1,"o":123}' 时先发一次“有变化”的通知（要 DATABASE_URL 和 psql），看它引起多少请求。
// 用法：SECS=60 BASE_URL=http://localhost:8080 node scripts/perf/open-pages.cjs owner1:/merchant/orders owner1:/kitchen /s/makati
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const BASE = process.env.BASE_URL || 'http://localhost:8080', SECS = Number(process.env.SECS) || 60

;(async () => {
const browser = await chromium.launch(), desks = {}, open = []
for (const arg of process.argv.slice(2)) {
  const [, user, path] = arg.match(/^(?:([^:/]+):)?(\/.*)$/)
  let ctx = user && desks[user]
  if (!ctx) {
    ctx = await browser.newContext({ ignoreHTTPSErrors: true, locale: 'zh-CN', viewport: user ? { width: 1440, height: 900 } : { width: 390, height: 844 } })
    if (user) {
      desks[user] = ctx
      const p = await ctx.newPage()
      await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
      await p.fill('input[autocomplete=username]', user)
      await p.fill('input[type=password]', process.env.PASSWORD || 'demo1234')
      await p.click('button.primary')
      await p.waitForURL(u => !/\/login$/.test(u.pathname))
      await p.close()
    }
  }
  const page = await ctx.newPage(), row = { arg, page, by: {}, n: 0, b: 0 }
  page.on('requestfinished', async r => {
    const p = new URL(r.url()).pathname
    if (!p.startsWith('/api/')) return
    const k = p.replace('/api/v1', '').replace(/\d+/g, 'N')
    row.n++; row.by[k] = (row.by[k] || 0) + 1
    row.b += (await r.sizes().catch(() => ({ responseBodySize: 0 }))).responseBodySize
  })
  await page.goto(BASE + path)
  open.push(row)
}
await new Promise(r => setTimeout(r, 6000))
if (process.env.HIDDEN) for (const { page } of open) await page.evaluate(() => {
  Object.defineProperty(document, 'visibilityState', { get: () => 'hidden' })
  Object.defineProperty(document, 'hidden', { get: () => true })
  document.dispatchEvent(new Event('visibilitychange'))
})
await new Promise(r => setTimeout(r, 500))
for (const row of open) Object.assign(row, { by: {}, n: 0, b: 0 })
if (process.env.HINT) execFileSync('psql', ['-qAt', process.env.DATABASE_URL, '-v', 'hint=' + process.env.HINT, '-f', '-'], { input: "SELECT pg_notify('waimai_events', :'hint')" })
await new Promise(r => setTimeout(r, SECS * 1000))
for (const { arg, n, b, by } of open) {
  console.log(`${arg}  ${SECS} 秒 ${n} 个请求 ${Math.round(b / 1024)} KB`)
  for (const [k, c] of Object.entries(by).sort((x, y) => y[1] - x[1])) console.log(`   ${c} ${k}`)
}
console.log(`合计 ${open.reduce((n, r) => n + r.n, 0)} 个请求 ${Math.round(open.reduce((n, r) => n + r.b, 0) / 1024)} KB`)
await browser.close()
})().catch(e => { console.error(e.message); process.exit(1) })
