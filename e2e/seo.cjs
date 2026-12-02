// Search engines (docs/SEO_DESIGN.md, first and second batches): a browser,
// Googlebot, a chat app and a plain fetch all get the same store page, with
// the address the store is known by (canonical), its title, its structured
// data and its first screen in plain HTML; the app takes the page over
// without errors and keeps that address and title; going on to another page
// drops the server's tags, and private pages say noindex; robots.txt and the
// sitemaps answer; a store that never was is 404, the old link 301; a page in
// a language (/th/…) is in it, and the app keeps the language as the visitor
// goes on. Third batch: the city pages (/mall/ph, /mall/ph/makati and its
// kinds, /jobs/ph/makati) in plain HTML with their structured data, listed
// from three stores, 404 for a city that is not; the app takes them over and
// goes from kind to kind; "按城市看" on the mall; the platform's page of the
// search engines shows what the server gives an address. Fourth batch:
// second-hand and the plaza by city (/market/ph/makati, /plaza/ph/makati), a
// listing, a person, 404 for what is not there, the sitemaps; the app opens a
// city's plaza and second-hand from their addresses; a customer turns
// "让搜索引擎显示我发的内容" off and on in the privacy settings. Fifth
// batch: a customer who came from the store's Google Business Profile orders,
// and the order says so; the merchant's "搜索引擎" tab (how complete the
// store is, the search result, the link for Google, its other pages, which
// go into the store's structured data, where customers came from) and the
// opening guide's card leading there; the platform keeps a city's plaza out
// of search engines and lets it in again.
// Usage: BASE_URL=http://localhost:8080 node e2e/seo.cjs   (seed data, SEO_NOINDEX=false)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { customerLogin } = require('./lib.cjs')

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

// ---- the city pages (third batch) ----
const cityURL = BASE + '/zh/mall/ph/makati'
r = await fetch(cityURL, { headers: { 'User-Agent': agents.googlebot } })
const cityHTML = await r.text()
if (r.status !== 200 || !cityHTML.includes(`<link rel="canonical" href="${cityURL}" data-p />`) || /name="robots"/.test(cityHTML)) fail(`city page: ${r.status} ` + cityHTML.slice(0, 900))
const cityBody = (cityHTML.match(/<div id="app">([\s\S]*)<\/div>/) || [])[1] || ''
if (!/<h1>Makati[^<]*外卖[^<]*<\/h1>/.test(cityBody) || !cityBody.includes('/zh/mall/s/makati"') || !cityBody.includes('/zh/mall/ph/makati/snacks')) fail('city first screen: ' + cityBody.slice(0, 900))
const cityLD = JSON.parse((cityHTML.match(/<script type="application\/ld\+json" data-p>(.*?)<\/script>/) || [])[1] || '{}')
const types = (cityLD['@graph'] || []).map(x => x['@type'])
const list = (cityLD['@graph'] || []).find(x => x['@type'] === 'CollectionPage')?.mainEntity
if (!types.includes('CollectionPage') || !types.includes('BreadcrumbList') || !(list?.numberOfItems >= 3)) fail('city structured data: ' + JSON.stringify(cityLD).slice(0, 600))
for (const [u, want] of [['/mall/ph', 200], ['/mall/ph/no-such-city', 404], ['/mall/ph/makati/no-such-kind', 404], ['/mall/ph/makati?page=99', 404], ['/jobs/ph/makati', 200]]) {
  r = await fetch(BASE + u)
  if (r.status !== want) fail(`${u}: ${r.status}, not ${want}`)
}
const country = await (await fetch(BASE + '/zh/mall/ph')).text()
if (!country.includes('href="/zh/mall/ph/makati"')) fail('the country page has no link to the city: ' + country.slice(0, 900))
// Pasay, 3 km from Makati, went into it by itself (docs/PLAZA_RADIUS_DESIGN.md §5.3, §10): its address leads there
r = await fetch(BASE + '/mall/ph/pasay', { redirect: 'manual' })
if (r.status !== 301 || !/\/mall\/ph\/makati$/.test(r.headers.get('location') || '')) fail(`Pasay merged into Makati: ${r.status} ${r.headers.get('location')}`)
const mallMap = await (await fetch(BASE + '/sitemap-mall.xml')).text()
if (!mallMap.includes('/mall/ph/makati</loc>') || mallMap.includes('/mall/ph/pasay</loc>')) fail('sitemap-mall: ' + mallMap.slice(0, 900))
if (!first.includes('/mall/ph/makati')) fail('the store page does not link its city')
step('city pages: the country, the city and its kinds in plain HTML with structured data; a city merged into another leads there (301); 404 for what is not there')

const cp = await ctx.newPage()
cp.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await cp.goto(cityURL)
await cp.waitForSelector('[data-testid=city-stores] .card, [data-testid=city-stores] > *')
if (await cp.locator('main.fs').count()) fail('the first screen stayed on the city page')
let cl = await cp.$$eval('link[rel=canonical]', ls => ls.map(l => l.href))
if (cl.length !== 1 || cl[0] !== cityURL) fail('canonical of the city after the app took over: ' + cl)
const all = Number(await cp.getAttribute('[data-testid=city-page]', 'data-total'))
await cp.click('[data-testid=city-kinds] a[data-code=snacks]')
await cp.waitForURL(u => u.pathname === '/zh/mall/ph/makati/snacks')
await cp.waitForFunction(n => Number(document.querySelector('[data-testid=city-page]')?.getAttribute('data-total')) < n, all)
await cp.waitForFunction(c => [...document.querySelectorAll('link[rel=canonical]')].map(l => l.href).join() === c, cityURL + '/snacks')
await cp.screenshot({ path: `${SHOTS}/seo-03-city.png` })
await cp.goto(BASE + '/zh/')
await cp.waitForSelector('[data-testid=city-links] a[href="/zh/mall/ph/makati"]', { state: 'attached' })
step('the app takes the city page over, goes from kind to kind with the address and canonical; the mall links its cities')

// ---- second-hand and the plaza (fourth batch) ----
for (const [u, want] of [['/market', 200], ['/zh/market/ph/makati', 200], ['/market/ph/no-such-city', 404], ['/market/ph/makati/no-such-kind', 404],
  ['/market/999999999', 404], ['/plaza', 200], ['/zh/plaza/ph/makati', 200], ['/plaza/ph/no-such-city', 404], ['/u/zzzzzzzzzz', 404]]) {
  r = await fetch(BASE + u, { headers: { 'User-Agent': agents.googlebot } })
  if (r.status !== want) fail(`${u}: ${r.status}, not ${want}`)
  if (want === 200) {
    const html = await r.text()
    if (!html.includes(`<link rel="canonical" href="${BASE}${u}" data-p />`)) fail(`${u}: canonical ` + html.slice(0, 900))
  }
}
const plazaHTML = await (await fetch(BASE + '/zh/plaza/ph/makati')).text()
if (/name="robots"/.test(plazaHTML) || !/<h1>[^<]*附近广场<\/h1>/.test(plazaHTML)) fail('plaza city: ' + plazaHTML.slice(0, 1200))
const smIndex = await (await fetch(BASE + '/sitemap.xml')).text()
if (!smIndex.includes('/sitemap-market.xml') || !smIndex.includes('/sitemap-plaza.xml')) fail('sitemap index: ' + smIndex)
const plazaMap = await (await fetch(BASE + '/sitemap-plaza.xml')).text()
if (!plazaMap.includes('/plaza/ph/makati</loc>')) fail('sitemap-plaza: ' + plazaMap.slice(0, 900))
step('second-hand and the plaza by city, listings and people: their pages, 404 for what is not there, the sitemaps')

const makatiPlaza = (await (await fetch(BASE + '/api/v1/plaza/cities?lang=zh')).json()).countries.flatMap(c => c.cities).find(c => c.slug === 'makati')
if (!makatiPlaza) fail('the plaza cities have no makati')
const pz = await ctx.newPage()
pz.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await pz.goto(BASE + '/zh/plaza/ph/makati')
await pz.waitForSelector(`[data-testid=plaza][data-city="${makatiPlaza.id}"]`)
if (await pz.locator('main.fs').count()) fail('the first screen stayed on the plaza')
await pz.goto(BASE + '/zh/market/ph/makati')
await pz.waitForSelector('[data-testid=market-city-page]')
cl = await pz.$$eval('link[rel=canonical]', ls => ls.map(l => l.href))
if (cl.length !== 1 || cl[0] !== BASE + '/zh/market/ph/makati') fail('canonical of second-hand in Makati: ' + cl)
await pz.screenshot({ path: `${SHOTS}/seo-05-market-city.png` })
step('the app opens the plaza and second-hand of a city from their addresses')

// a customer's switch
await pz.goto(BASE + `/account/login?next=${encodeURIComponent('/me/privacy')}`)
await pz.fill('[data-testid=login-phone]', '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await pz.check('[data-testid=login-agree]')
await pz.click('[data-testid=login-send]')
await pz.waitForURL(u => u.pathname === '/me/privacy')
await pz.waitForSelector('[data-testid=privacy-search]')
if (!(await pz.isChecked('[data-testid=privacy-search]'))) fail('the switch starts off')
await pz.click('[data-testid=privacy-search]')
await pz.waitForSelector('[data-testid=privacy-saved]')
await pz.screenshot({ path: `${SHOTS}/seo-06-privacy.png` })
await pz.reload()
await pz.waitForSelector('[data-testid=privacy-search]')
if (await pz.isChecked('[data-testid=privacy-search]')) fail('the switch did not stay off')
await pz.click('[data-testid=privacy-search]')
await pz.waitForSelector('[data-testid=privacy-saved]')
step('a customer turns “让搜索引擎显示我发的内容” off, it stays off, and back on')

// ---- fifth batch: where customers came from, the merchant's tab ----
const gbpCtx = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'zh-CN' })
const cu = await gbpCtx.newPage()
cu.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
let sent = null
cu.on('request', q => { if (q.method() === 'POST' && /"quote_id"/.test(q.postData() || '')) sent = JSON.parse(q.postData()) })
await cu.goto(BASE + '/mall/s/makati?utm_source=google&utm_medium=gbp')
await cu.waitForSelector('.item')
await cu.click('.item:has-text("盐酥鸡") button')
await cu.waitForSelector('.sheet')
await cu.click('.sheet label.opt:has-text("中辣")')
await cu.click('.sheet-foot .btn.primary')
await cu.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cu.click('.bottombar .btn.primary')
await customerLogin(cu, null, { name: '谷歌来的' })
await cu.waitForSelector('.totals')
await cu.click('.bottombar .btn.primary')
await cu.waitForURL('**/o/**')
if (!sent || sent.came_from !== 'gbp') fail('the order did not say it came from Google: ' + JSON.stringify(sent))
await gbpCtx.close()
step('a customer from the store’s Google Business Profile orders, and the order says so')

const desk = await (await browser.newContext({ viewport: { width: 1280, height: 900 }, locale: 'zh-CN' })).newPage()
desk.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await desk.goto(BASE + '/login')
await desk.fill('input[autocomplete=username]', 'owner1')
await desk.fill('input[type=password]', 'demo1234')
await desk.click('button.primary')
await desk.waitForURL(u => !/\/login/.test(u.pathname))
await desk.goto(BASE + '/merchant/start')
await desk.click('[data-testid=start-google-go]')
await desk.waitForURL(u => u.pathname === '/merchant/site-link' && u.searchParams.get('tab') === 'seo')
await desk.waitForSelector('[data-testid=sx-checks] [data-key]')
// nine for search engines, four for AI (docs/GEO_DESIGN.md §9.1)
if (await desk.locator('[data-testid=sx-checks] [data-key]').count() !== 13) fail('资料完整度 has not thirteen lines')
if (!(await desk.textContent('[data-testid=sx-gbp-url]')).includes('utm_medium=gbp')) fail('the Google link is not marked')
if (!(await desk.textContent('[data-testid=sx-title]')).trim()) fail('the search result has no title')
if (Number(await desk.textContent('[data-from=gbp] b')) < 1) fail('the order from Google is not counted')
await desk.fill('[data-testid=sx-instagram]', 'https://evil.example/makati')
await desk.click('[data-testid=sx-save]')
await desk.waitForSelector('[data-testid=sx-error]')
await desk.fill('[data-testid=sx-instagram]', 'instagram.com/makati.kitchen')
await desk.click('[data-testid=sx-save]')
await desk.waitForSelector('[data-testid=sx-saved]')
if (await desk.inputValue('[data-testid=sx-instagram]') !== 'https://instagram.com/makati.kitchen') fail('the page was not kept as https')
if (!(await desk.locator('[data-testid=sx-checks] [data-key=same_as][data-ok]').count())) fail('其他主页 not ticked')
const withSame = await (await fetch(BASE + '/mall/s/makati')).text()
if (!withSame.includes('"sameAs":["https://instagram.com/makati.kitchen"]')) fail('the structured data lacks sameAs')
await desk.screenshot({ path: `${SHOTS}/seo-07-merchant.png`, fullPage: true })
await desk.fill('[data-testid=sx-instagram]', '')
await desk.click('[data-testid=sx-save]')
await desk.waitForSelector('[data-testid=sx-checks] [data-key=same_as]:not([data-ok])')
await desk.click('[data-testid=sl-tab-link]')
await desk.waitForSelector('[data-testid=sl-url]')
step('the merchant’s “搜索引擎” tab: checks, the search result, the Google link, other pages into the structured data, where customers came from')

// the platform's page of the search engines
const ap = await ctx.newPage()
ap.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await ap.goto(BASE + '/admin/login')
await ap.fill('input[autocomplete=username]', 'admin')
await ap.fill('input[type=password]', 'demo1234')
await ap.click('button.primary')
await ap.waitForURL(u => !/\/login$/.test(u.pathname))
await ap.goto(BASE + '/admin/seo')
await ap.waitForSelector('[data-testid=seo-cities] tbody tr')
if (!(await ap.locator('[data-sitemap=market]').count()) || !(await ap.locator('[data-testid=seo-index-plaza]').isChecked())) fail('the platform page lacks second-hand and the plaza')
await ap.fill('[data-testid=seo-inspect-url]', cityURL)
await ap.click('[data-testid=seo-inspect]')
await ap.waitForSelector('[data-testid=seo-seen-status]')
if ((await ap.textContent('[data-testid=seo-seen-status]')).trim() !== '200') fail('看首屏: ' + await ap.textContent('[data-testid=seo-seen]'))
await ap.screenshot({ path: `${SHOTS}/seo-04-admin.png`, fullPage: true })
step('the platform sees the cities and what the server gives an address')

// a city's plaza kept out, then let in again
const plazaRobots = async () => /name="robots" content="noindex, follow"/.test(await (await fetch(BASE + '/zh/plaza/ph/makati')).text())
const plazaBtn = ap.locator('[data-city=makati] [data-testid=seo-city-plaza]')
ap.once('dialog', d => d.accept())
await plazaBtn.click()
await ap.waitForSelector('[data-city=makati] [data-testid=seo-city-plaza]:has-text("恢复收录")')
if (!(await plazaRobots())) fail('the plaza of Makati is still listed')
if (Number(await ap.textContent('[data-from=gbp] b').then(s => s.replace(/\D.*$/, ''))) < 1) fail('the platform does not count the order from Google')
await plazaBtn.click()
await ap.waitForSelector('[data-city=makati] [data-testid=seo-city-plaza]:has-text("暂停收录")')
if (await plazaRobots()) fail('the plaza of Makati is not let in again')
step('the platform keeps the plaza of a city out of search engines and lets it in again; it counts orders by where customers came from')

if (errors.length) fail(errors.join('\n'))
await browser.close()
console.log('seo e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
