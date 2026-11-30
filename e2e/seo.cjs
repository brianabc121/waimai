// Search engines (docs/SEO_DESIGN.md, first and second batches): a browser,
// Googlebot, a chat app and a plain fetch all get the same store page, with
// the address the store is known by (canonical), its title, its structured
// data and its first screen in plain HTML; the app takes the page over
// without errors and keeps that address and title; going on to another page
// drops the server's tags, and private pages say noindex; robots.txt and the
// sitemaps answer; a store that never was is 404, the old link 301; a page in
// a language (/th/…) is in it, and the app keeps the language as the visitor
// goes on.
// Usage: BASE_URL=http://localhost:8080 node e2e/seo.cjs   (seed data, SEO_NOINDEX=false)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const step = s => console.log('✓ ' + s)
const fail = m => { throw new Error(m) }

// ---- what the server gives every visitor ----
const agents = {
  browser: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36',
  googlebot: 'Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)',
  whatsapp: 'WhatsApp/2.23.20.0',
  fetch: 'curl/8.5.0',
}
const store = await (await fetch(BASE + '/api/v1/stores/makati')).json()
if (!store.canonical) fail('the storefront has no canonical address')
const pages = {}
for (const [who, ua] of Object.entries(agents)) {
  const r = await fetch(BASE + '/mall/s/makati', { headers: { 'User-Agent': ua, 'Accept-Language': 'zh-CN' } })
  if (r.status !== 200) fail(`${who}: ${r.status}`)
  pages[who] = await r.text()
}
const first = pages.browser
for (const [who, html] of Object.entries(pages)) {
  if (html !== first) fail(`${who} gets another page than a browser`)
}
if (!first.includes(`<link rel="canonical" href="${store.canonical}" data-p />`)) fail('no canonical in the page: ' + first.slice(0, 600))
if (!/<meta property="og:title" content="[^"]+" data-p \/>/.test(first)) fail('no og:title in the page')
if (/name="robots"/.test(first)) fail('an open store says noindex')
step('browser, Googlebot, WhatsApp and a plain fetch get the same page, with its canonical address')

// what a crawler that runs no script reads: the title, the products and
// their prices, the structured data
const title = (first.match(/<title>([^<]*)<\/title>/) || [])[1] || ''
if (!title.includes('外卖') || title.includes('外卖点餐')) fail('title: ' + title)
const body = (first.match(/<div id="app">([\s\S]*)<\/div>/) || [])[1] || ''
if (!/<h1>[^<]+<\/h1>/.test(body) || !body.includes('瓶装水') || !/class="fs-price">₱[\d,.]+/.test(body)) fail('first screen: ' + body.slice(0, 600))
const ld = JSON.parse((first.match(/<script type="application\/ld\+json" data-p>(.*?)<\/script>/) || [])[1] || '{}')
const st = (ld['@graph'] || []).find(x => x['@type'] !== 'WebSite')
if (!st || !st.hasMenu || !/Restaurant|FoodEstablishment|Cafe|Bakery|Grocery/.test(st['@type'])) fail('structured data: ' + JSON.stringify(ld).slice(0, 400))
step('the page has its title, products with prices and structured data before any script runs')

let r = await fetch(BASE + '/mall/s/no-such-store-x1')
if (r.status !== 404) fail('no such store: ' + r.status)
if (!(await r.text()).includes('<div id="app">')) fail('the 404 page is not the app')
r = await fetch(BASE + '/s/makati?lang=zh', { redirect: 'manual' })
if (r.status !== 301 || !/\/mall\/s\/makati\?lang=zh$|^https:\/\/10001\./.test(r.headers.get('location') || '')) fail(`old link: ${r.status} ${r.headers.get('location')}`)
r = await fetch(BASE + '/o/some-order-token')
if (r.headers.get('x-robots-tag') !== 'noindex, nofollow') fail('an order page may be listed')
step('404 for a store that never was, 301 for the old link, noindex for an order')

const robots = await (await fetch(BASE + '/robots.txt')).text()
if (!robots.includes('Disallow: /merchant') || !robots.includes('Sitemap: ')) fail('robots.txt: ' + robots)
const sitemap = await (await fetch(BASE + '/sitemap-stores.xml')).text()
if (!sitemap.includes(`<loc>${store.canonical}</loc>`)) fail('the store is not in the sitemap: ' + sitemap.slice(0, 400))
step('robots.txt keeps crawlers off private pages; the sitemap lists the store')

// ---- the app takes the page over ----
const browser = await chromium.launch()
const errors = []
const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'zh-CN' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
await page.goto(BASE + '/mall/s/makati')
await page.waitForSelector('.item')
const links = await page.$$eval('link[rel=canonical]', ls => ls.map(l => l.href))
if (links.length !== 1 || links[0] !== store.canonical) fail('canonical after the app took over: ' + links)
if (await page.locator('meta[name=robots]').count()) fail('the store page says noindex')
if (await page.locator('main.fs').count()) fail('the first screen stayed after the app took over')
if (await page.title() !== title.replace(/&amp;/g, '&')) fail(`the app changed the title: ${await page.title()}`)
await page.screenshot({ path: `${SHOTS}/seo-01-store.png` })
step('the app takes over the store page and keeps the same canonical address')

// to the checkout, which sends a guest to sign in: both private
await page.click('.item:has-text("瓶装水") .stepper button.fill')
await page.click('.bottombar .btn.primary')
await page.waitForURL(u => u.pathname === '/account/login')
if (await page.locator('[data-p]').count()) fail("the store page's tags stayed on the next page")
if (await page.locator('meta[name=robots][content=noindex]').count() !== 1) fail('the sign-in page does not say noindex')
await page.goBack()
await page.waitForURL(u => u.pathname === '/mall/s/makati')
await page.waitForSelector('.item')
await page.waitForFunction(c => [...document.querySelectorAll('link[rel=canonical]')].map(l => l.href).join() === c, store.canonical)
if (await page.locator('meta[name=robots]').count()) fail('the store page still says noindex')
step('going on drops the server’s tags; a private page says noindex; back on the store, its address again')

// in Thai: the page and the app in Thai; the address keeps the language as
// the visitor goes on (Thai is not given to search engines for a store in the
// Philippines: shown, not listed)
const th = await fetch(BASE + '/th/mall/s/makati')
const thHTML = await th.text()
if (th.status !== 200 || !thHTML.includes('<html lang="th" dir="ltr">') || !thHTML.includes('<meta name="robots" content="noindex" data-p />')) fail('Thai page: ' + thHTML.slice(0, 600))
const zh = await (await fetch(BASE + '/zh/mall/s/makati')).text()
const zhCanon = store.canonical.replace(/^(https?:\/\/[^/]+)\//, '$1/zh/')
if (!zh.includes(`<link rel="canonical" href="${zhCanon}" data-p />`) || !zh.includes('hreflang="x-default"') || /name="robots"/.test(zh)) fail('Chinese page: ' + zh.slice(0, 900))
const tp = await ctx.newPage()
tp.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await tp.goto(BASE + '/th/mall/s/makati')
await tp.waitForSelector('.item')
if (await tp.evaluate(() => document.documentElement.lang) !== 'th') fail('the app is not in Thai')
await tp.click('.item:has-text("瓶装水") .stepper button.fill, .item .stepper button.fill')
await tp.click('.bottombar .btn.primary')
await tp.waitForURL(u => u.pathname === '/th/account/login')
if (await tp.locator('meta[name=robots][content=noindex]').count() !== 1) fail('the sign-in page in Thai does not say noindex')
await tp.screenshot({ path: `${SHOTS}/seo-02-thai.png` })
step('/th/…: the page in Thai, not listed for this store; the app keeps /th/ as the visitor goes on')

const zp = await ctx.newPage()
await zp.goto(BASE + '/zh/mall/s/makati')
await zp.waitForSelector('.item')
const zl = await zp.$$eval('link[rel=canonical]', ls => ls.map(l => l.href))
if (zl.length !== 1 || zl[0] !== zhCanon) fail('canonical in Chinese after the app took over: ' + zl)
step('/zh/…: the app keeps the address in Chinese as the canonical one')

if (errors.length) fail(errors.join('\n'))
await browser.close()
console.log('seo e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
