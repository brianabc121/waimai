// AI 搜索第二批“店铺事实” (docs/GEO_DESIGN.md §6, §9): the merchant says
// which languages the staff speak and what the store has; the store's page
// says the same three ways — the first screen a crawler reads (the glance,
// the facts, the reviews), the structured data (knowsLanguage,
// amenityFeature, paymentAccepted, priceRange, WebPage dateModified) and the
// app's "商家" tab; the merchant's "搜索和 AI" tab shows the thirteen checks
// and what AI reads, in each language; the order page's buttons have names.
// Usage: BASE_URL=http://localhost:8080 node e2e/geo2.cjs   (seed data, SEO_NOINDEX=false)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const step = s => console.log('✓ ' + s)
const fail = m => { throw new Error(m) }
const browser = await chromium.launch()
const errors = []

// ---- the merchant ticks the staff's languages and the store's features ----
const desk = await (await browser.newContext({ viewport: { width: 1280, height: 900 }, locale: 'zh-CN' })).newPage()
desk.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await desk.goto(BASE + '/login')
await desk.fill('input[autocomplete=username]', 'owner1')
await desk.fill('input[type=password]', 'demo1234')
await desk.click('button.primary')
await desk.waitForURL(u => !/\/login/.test(u.pathname))
await desk.goto(BASE + '/merchant/settings')
const card = desk.locator('[data-testid=store-facts]')
await card.locator('[data-testid=sfc-lang]').first().waitFor()
const tick = async (kind, code, on) => {
  const box = card.locator(`[data-testid=sfc-${kind}][data-code=${code}] input`)
  if ((await box.isChecked()) !== on) await box.click()
}
for (const code of ['zh', 'yue', 'en']) await tick('lang', code, true)
await card.locator('[data-testid=sfc-more]').click()
await tick('lang', 'ja', true)
for (const code of ['parking', 'wifi', 'groups']) await tick('feat', code, true)
// "none" alone: ticking it clears the features, a feature clears it
await tick('feat', 'none', true)
if (await card.locator('[data-testid=sfc-feat][data-code=parking] input').isChecked()) fail('"none" left a feature ticked')
for (const code of ['parking', 'wifi', 'groups']) await tick('feat', code, true)
if (await card.locator('[data-testid=sfc-feat][data-code=none] input').isChecked()) fail('a feature left "none" ticked')
await card.locator('[data-testid=sfc-save]').click()
await card.locator('[data-testid=sfc-saved]').waitFor()
await card.screenshot({ path: `${SHOTS}/geo2-01-settings.png` })
step('the merchant ticks Mandarin, Cantonese, English and Japanese; parking, Wi-Fi and good for groups')

// ---- the first screen a crawler reads, and its structured data ----
const ua = 'Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot'
const html = await (await fetch(BASE + '/mall/s/makati', { headers: { 'User-Agent': ua, 'Accept-Language': 'zh-CN' } })).text()
const glance = (html.match(/<p class="fs-text fs-glance">(.*?)<\/p>/) || [])[1]
if (!glance) fail('no glance in the first screen: ' + html.slice(0, 1500))
for (const w of ['店员会说普通话、粤语、英语、日语。', '特色：可停车、适合聚餐、有 Wi-Fi。', '付款方式：']) {
  if (!glance.includes(w)) fail(`the glance does not say ${w}: ${glance}`)
}
for (const w of ['<b>店员会说</b> 普通话、粤语、英语、日语', '<b>特色</b> 可停车、适合聚餐、有 Wi-Fi']) {
  if (!html.includes(w)) fail(`the facts do not say ${w}`)
}
const lds = [...html.matchAll(/<script type="application\/ld\+json" data-p>(.*?)<\/script>/g)].map(m => JSON.parse(m[1]))
const graph = lds.flatMap(x => x['@graph'] || [x])
const st = graph.find(x => x.hasMenu)
if (st) {
  // the store's own page here: the facts in its structured data too
  if (JSON.stringify(st.knowsLanguage) !== JSON.stringify(['zh', 'yue', 'en', 'ja'])) fail('knowsLanguage ' + JSON.stringify(st.knowsLanguage))
  if ((st.amenityFeature || []).map(x => x.name).join('|') !== 'Parking|Good for groups|Wi-Fi') fail('amenityFeature ' + JSON.stringify(st.amenityFeature))
  if (!st.paymentAccepted || !/^Cash/.test(st.paymentAccepted)) fail('paymentAccepted ' + st.paymentAccepted)
  if (st.priceRange && !glance.includes(st.priceRange.replace(/&/g, '&amp;'))) fail(`the glance's prices are not ${st.priceRange}`)
  const wp = graph.find(x => x['@type'] === 'WebPage')
  if (!wp || !wp.dateModified || wp.mainEntity['@id'] !== st['@id']) fail('WebPage ' + JSON.stringify(wp))
}
step('a crawler reads the same in the glance, the facts' + (st ? ' and the structured data' : '') + '')

// ---- the app's "商家" tab says the same words ----
const cu = await (await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'zh-CN' })).newPage()
cu.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await cu.goto(BASE + '/mall/s/makati')
await cu.waitForSelector('.item')
// the order page's buttons say what they do (§6.6)
const plus = await cu.locator('.item button.fill').first().getAttribute('aria-label')
if (!plus || !plus.startsWith('加一份 ')) fail('the + button is called ' + plus)
await cu.click('[data-tab=info]')
await cu.waitForSelector('[data-testid=store-glance]')
const tabText = (await cu.textContent('[data-testid=store-glance] .glance')).trim()
const plain = glance.replace(/&amp;/g, '&').replace(/&#39;/g, "'").replace(/&quot;/g, '"').replace(/&lt;/g, '<').replace(/&gt;/g, '>')
if (tabText !== plain) fail(`the "商家" tab says\n${tabText}\nthe first screen\n${plain}`)
if (!(await cu.textContent('[data-testid=store-facts]')).includes('可停车、适合聚餐、有 Wi-Fi')) fail('the tab does not list the features')
await cu.screenshot({ path: `${SHOTS}/geo2-02-store-tab.png` })
step('the app’s “商家” tab starts with the same glance and lists the facts; + is called “加一份 …”')

// ---- the merchant's "搜索和 AI": thirteen checks, what AI reads ----
await desk.goto(BASE + '/merchant/site-link?tab=seo')
await desk.waitForSelector('[data-testid=sx-read]')
if (await desk.locator('[data-testid=sx-checks] .sx-check').count() !== 13) fail('not thirteen checks')
for (const k of ['staff_langs', 'features', 'payment']) {
  if (!(await desk.locator(`[data-testid=sx-checks] [data-key=${k}][data-ok]`).count())) fail(`${k} is not done`)
}
if ((await desk.textContent('[data-testid=sx-glance]')).trim() !== plain) fail('the tab reads another glance')
const en = desk.locator('[data-testid=sx-preview] [data-lang=en]')
if (await en.count()) {
  await en.click()
  await desk.waitForFunction(() => (document.querySelector('[data-testid=sx-glance]')?.textContent || '').includes('Staff speak Mandarin, Cantonese, English, Japanese.'))
}
await desk.locator('[data-testid=sx-review]').fill('https://g.page/r/abc/review')
await desk.waitForSelector('[data-testid=sx-review-qr]')
await desk.screenshot({ path: `${SHOTS}/geo2-03-merchant.png`, fullPage: true })
step('the merchant’s “搜索和 AI” tab has thirteen checks and what AI reads, in each language; a review link makes a QR code')

if (errors.length) fail(errors.join('\n'))
await browser.close()
console.log('geo2 e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
