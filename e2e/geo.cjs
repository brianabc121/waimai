// AI 搜索第一批“看得见” (docs/GEO_DESIGN.md §5, §9.3, §10): ChatGPT's
// crawlers get the same store page as a browser, robots.txt says what the
// pages may be used for; a customer who comes from ChatGPT orders and the
// order says so, with the AI; a visit from Perplexity is counted; the
// merchant's tab shows "AI 助手来过" (an AI opened the page for a customer,
// the visits and orders by AI) and "AI 助手" among where customers came
// from; the platform's "AI 搜索" tab lists the crawlers, the AIs reading for
// someone and the AI sources.
// Usage: BASE_URL=http://localhost:8080 node e2e/geo.cjs   (seed data, SEO_NOINDEX=false)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { customerLogin } = require('./lib.cjs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const step = s => console.log('✓ ' + s)
const fail = m => { throw new Error(m) }

// ---- the crawlers get the same page; robots.txt says what it may be used for ----
const agents = {
  browser: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36',
  chatgptUser: 'Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot',
  oaiSearch: 'Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot',
  perplexity: 'Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)',
}
const pages = {}
for (const [who, ua] of Object.entries(agents)) {
  const r = await fetch(BASE + '/mall/s/makati', { headers: { 'User-Agent': ua, 'Accept-Language': 'zh-CN' } })
  if (r.status !== 200) fail(`${who}: ${r.status}`)
  pages[who] = await r.text()
}
for (const [who, html] of Object.entries(pages)) if (html !== pages.browser) fail(`${who} gets another page than a browser`)
const robots = await (await fetch(BASE + '/robots.txt', { headers: { 'User-Agent': agents.oaiSearch } })).text()
if (!/User-agent: \*\nContent-Signal: search=yes, ai-input=yes, ai-train=(yes|no)\n/.test(robots)) fail('robots.txt: ' + robots.slice(0, 600))
step('ChatGPT’s and Perplexity’s crawlers get the page a browser gets; robots.txt says what the pages may be used for')

// ---- a customer from ChatGPT orders; one from Perplexity looks ----
const browser = await chromium.launch()
const errors = []
const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'zh-CN' })
const cu = await ctx.newPage()
cu.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
let sent = null
cu.on('request', q => { if (q.method() === 'POST' && /"quote_id"/.test(q.postData() || '')) sent = JSON.parse(q.postData()) })
await cu.goto(BASE + '/mall/s/makati', { referer: 'https://chatgpt.com/' })
await cu.waitForSelector('.item')
await cu.click('.item:has-text("盐酥鸡") button')
await cu.waitForSelector('.sheet')
await cu.click('.sheet label.opt:has-text("中辣")')
await cu.click('.sheet-foot .btn.primary')
await cu.click('.bottombar .btn.primary')
await customerLogin(cu, null, { name: 'ChatGPT 来的' })
await cu.waitForSelector('.totals')
await cu.click('.bottombar .btn.primary')
await cu.waitForURL('**/o/**')
if (!sent || sent.came_from !== 'ai' || sent.came_ai !== 'chatgpt') fail('the order did not say it came from ChatGPT: ' + JSON.stringify(sent))
await ctx.close()
const pp = await (await browser.newContext({ locale: 'zh-CN' })).newPage()
await pp.goto(BASE + '/mall/s/makati?utm_source=perplexity')
await pp.waitForSelector('.item')
if (await pp.evaluate(() => sessionStorage.getItem('came_from') + '/' + sessionStorage.getItem('came_ai')) !== 'ai/perplexity') fail('the visit from Perplexity is not known')
step('a customer from ChatGPT orders and the order says so; a visit from Perplexity is known as one')

// ---- the merchant's tab ----
const desk = await (await browser.newContext({ viewport: { width: 1280, height: 900 }, locale: 'zh-CN' })).newPage()
desk.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await desk.goto(BASE + '/login')
await desk.fill('input[autocomplete=username]', 'owner1')
await desk.fill('input[type=password]', 'demo1234')
await desk.click('button.primary')
await desk.waitForURL(u => !/\/login/.test(u.pathname))
await desk.goto(BASE + '/merchant/site-link?tab=seo')
await desk.waitForSelector('[data-testid=sx-ai]')
const n = async sel => Number((await desk.textContent(sel)).replace(/\D/g, ''))
if (await n('[data-testid=sx-ai-reads]') < 1) fail('ChatGPT reading the page for a customer is not counted')
if (await n('[data-testid=sx-ai-visits]') < 2) fail('the visits from ChatGPT and Perplexity are not counted')
if (await n('[data-testid=sx-ai-orders]') < 1) fail('the order from ChatGPT is not counted')
if (!(await desk.locator('[data-testid=sx-ai] [data-ai=chatgpt]').count()) || !(await desk.locator('[data-testid=sx-ai] [data-ai=perplexity]').count())) fail('the AIs are not listed')
if (Number(await desk.textContent('[data-testid=sx-from] [data-from=ai] b')) < 1) fail('“AI 助手” is not among where customers came from')
await desk.locator('[data-testid=sx-ai]').screenshot({ path: `${SHOTS}/geo-01-merchant.png` })
step('the merchant sees “AI 助手来过”: the reads for customers, the visits and the orders by AI')

// ---- the platform's "AI 搜索" tab ----
const ap = await (await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })).newPage()
ap.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await ap.goto(BASE + '/admin/login')
await ap.fill('input[autocomplete=username]', 'admin')
await ap.fill('input[type=password]', 'demo1234')
await ap.click('button.primary')
await ap.waitForURL(u => !/\/login$/.test(u.pathname))
await ap.goto(BASE + '/admin/seo?tab=ai')
await ap.waitForSelector('[data-testid=geo-bots] [data-bot=ChatGPT-User]')
const week = async bot => Number((await ap.textContent(`[data-testid=geo-bots] [data-bot="${bot}"] td:nth-child(3)`)).replace(/\D/g, ''))
if (await week('ChatGPT-User') < 1 || await week('OAI-SearchBot') < 2 || await week('PerplexityBot') < 1) fail('the crawlers are not counted')
if (!(await ap.locator('[data-testid=geo-sources] [data-ai=chatgpt]').count()) || !(await ap.locator('[data-testid=geo-sources] [data-ai=perplexity]').count())) fail('the AI sources are not listed')
if (!(await ap.textContent('[data-testid=geo-signal]')).includes('Content-Signal: search=yes')) fail('the Content-Signal line is not shown')
await ap.screenshot({ path: `${SHOTS}/geo-02-admin.png`, fullPage: true })
await ap.click('[data-testid=seo-tab-engines]')
await ap.waitForSelector('[data-testid=seo-from] [data-from=ai]')
step('the platform’s “AI 搜索” tab lists the crawlers, the AIs reading for someone and the AI sources')

if (errors.length) fail(errors.join('\n'))
await browser.close()
console.log('geo e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
