// 页面首次打开（NET=1 时按慢 4G：1.6 Mbps、延迟 150 毫秒）下载多少、首屏多快；再打开一次看缓存。
// 要量真实的下载量，BASE_URL 用 Caddy + Nginx 的地址（docs/DEPLOY.md），直接连 api 没有压缩。
// 用法：BASE_URL=https://localhost:8443 node scripts/perf/pages.cjs / /s/makati owner1:/merchant/orders admin:/admin
//       LANG_CODE=th 换语言，CPU=4 模拟慢手机，V=1 列出每个接口
const { chromium } = require('playwright')
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const kb = n => Math.round(n / 1024)
const kind = (p, type) => /\.js$/.test(p) ? 'js' : /\.css$/.test(p) ? 'css' : /^\/assets\/texts\//.test(p) ? '文字' : /^\/api\//.test(p) && type !== 'Image' ? '接口' : type === 'Image' ? '图片' : '其他'

;(async () => {
const browser = await chromium.launch(), signedIn = {}
const context = user => browser.newContext({ ignoreHTTPSErrors: true, locale: 'zh-CN', serviceWorkers: 'block', storageState: signedIn[user],
  viewport: user ? { width: 1440, height: 900 } : { width: 390, height: 844 } })
async function signIn(user) {
  const ctx = await context(), page = await ctx.newPage()
  await page.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', process.env.PASSWORD || 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  signedIn[user] = await ctx.storageState()
  await ctx.close()
}
for (const arg of process.argv.slice(2)) {
  const [, user, path] = arg.match(/^(?:([^:/]+):)?(\/.*)$/)
  if (user && !signedIn[user]) await signIn(user)
  const ctx = await context(user)
  if (process.env.LANG_CODE) await ctx.addCookies([{ name: 'lang', value: process.env.LANG_CODE, url: BASE }])
  const page = await ctx.newPage(), cdp = await ctx.newCDPSession(page)
  let got = {}
  await cdp.send('Network.enable')
  cdp.on('Network.requestWillBeSent', e => { got[e.requestId] = { url: e.request.url, type: e.type, b: 0 } })
  cdp.on('Network.loadingFinished', e => { if (got[e.requestId]) got[e.requestId].b = e.encodedDataLength })
  if (process.env.NET) await cdp.send('Network.emulateNetworkConditions', { offline: false, latency: 150, downloadThroughput: 1.6e6 / 8, uploadThroughput: 750e3 / 8 })
  if (process.env.CPU) await cdp.send('Emulation.setCPUThrottlingRate', { rate: Number(process.env.CPU) })
  for (const again of [false, true]) {
    got = {}
    await page.goto(BASE + path, { waitUntil: 'load', timeout: 120000 })
    for (let n = -1; n !== Object.keys(got).length;) { n = Object.keys(got).length; await page.waitForTimeout(1500) }
    const paint = await page.evaluate(() => new Promise(done => {
      const o = { fcp: performance.getEntriesByName('first-contentful-paint')[0]?.startTime }
      new PerformanceObserver(l => { o.lcp = l.getEntries().at(-1)?.startTime }).observe({ type: 'largest-contentful-paint', buffered: true })
      setTimeout(() => done(o), 100)
    }))
    const by = {}, all = Object.values(got).filter(r => r.url.startsWith('http'))
    for (const r of all) { const k = by[kind(new URL(r.url).pathname, r.type)] ??= [0, 0]; k[0]++; k[1] += r.b }
    console.log(`${arg}${again ? '（再次打开）' : ''}  ${all.length} 个 ${kb(all.reduce((n, r) => n + r.b, 0))} KB  ` +
      Object.entries(by).map(([k, [n, b]]) => `${k} ${n}/${kb(b)}`).join(' ') + `  首次显示 ${Math.round(paint.fcp)} 毫秒，最大内容 ${Math.round(paint.lcp)} 毫秒`)
    if (process.env.V) for (const r of all.filter(r => /\/api\//.test(r.url))) console.log('   ', r.b, r.url.replace(BASE, ''))
  }
  await ctx.close()
}
await browser.close()
})().catch(e => { console.error(e.message); process.exit(1) })
