// 竞价推广 第三批 (docs/MALL_ADS_DESIGN.md §18.4, §18.5): search words. The
// platform turns sponsored listings on and keeps “最便宜” off. 金黄鸡排's owner
// ticks 搜索 and buys three words at ₱3.00: “鸡” (it sells 鸡排: usable at
// once), “宵夜” (nothing in the store by that name: waits for the platform) and
// “最便宜” (kept off: not usable); the page shows each word's quality points
// and what a day would bring before saving. The platform looks at “宵夜” and
// lets it go. A customer at the Makati spot searches “鸡”: 金黄鸡排 is first,
// marked 广告 ⓘ, why says it pays for “鸡”, and the store is not also lower
// down; opening it is charged the search floor ₱2.00 (nobody next). The owner
// reads the click at 搜索“鸡” · 第 1 位, and the rules tab with the floors and
// their changes. At the end the campaign and the switch are off again and the
// word is let go.
// Every amount on a page is the server's.
// Usage: BASE_URL=http://localhost:8080 node e2e/tg_search.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport, init) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  if (init) await ctx.addInitScript(init)
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const cents = (s) => Math.round(parseFloat(s.replace(/[^0-9.]/g, '')) * 100)
async function signIn(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return async (method, path, data, headers = {}) => {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
    return r.json()
  }
}
try {
  const admin = await open({ width: 1366, height: 900 })
  const adminApi = await signIn(admin, 'admin')
  const owner = await open({ width: 1366, height: 900 })
  const ownerApi = await signIn(owner, 'owner6')
  const bid = (await ownerApi('GET', '/stores/cutlet')).branch.id

  // ---- the platform turns the ads on and keeps a word off ----
  await admin.goto(BASE + '/admin/tg-ads')
  await admin.waitForSelector(tid('atga-countries'))
  if ((await text(admin, tid('atga-switch-state'))) === '关着') {
    await admin.click(tid('atga-switch'))
    await admin.waitForFunction(() => document.querySelector('[data-testid=atga-switch-state]')?.textContent?.trim() === '开着')
  }
  const ph = `${tid('atga-country')}[data-cc=PH]`
  if (!(await admin.locator(`${ph}[data-on="1"]`).count())) await admin.click(`${ph} ${tid('atga-country-flip')}`)
  await admin.waitForSelector(`${ph}[data-on="1"]`)
  await admin.click(tid('atga-tab-banned'))
  await admin.waitForSelector(tid('atga-banned'))
  await admin.fill(tid('atga-ban-cc'), 'ph')
  await admin.fill(tid('atga-ban-word'), '最便宜')
  await admin.fill(tid('atga-ban-note'), '比较别家的话，平台不卖')
  await admin.click(tid('atga-ban-save'))
  await admin.waitForSelector(`${tid('atga-banned-word')}[data-word="最便宜"]`)
  expect((await text(admin, `${tid('atga-banned-word')}[data-word="最便宜"]`)).includes('PH'), true, 'kept off in the Philippines')
  step('the platform turns sponsored listings on and keeps “最便宜” off in the Philippines')

  // ---- the owner buys three words ----
  await owner.goto(BASE + '/merchant/tg?tab=plan')
  await owner.waitForSelector(tid('tg-plan-search'))
  if (!(await owner.isChecked(tid('tg-plan-search')))) await owner.check(tid('tg-plan-search'))
  await owner.waitForSelector(tid('tg-plan-word'))
  // an idea from what the store sells adds a row; the × takes it off again
  await owner.waitForSelector(tid('tg-plan-idea'))
  const rows = async () => owner.locator(tid('tg-plan-word')).count()
  const before = await rows()
  const idea = (await owner.locator(tid('tg-plan-idea')).first().innerText()).trim()
  await owner.locator(tid('tg-plan-idea')).first().click()
  expect(await rows(), before + 1, 'the idea adds a row')
  await owner.locator(`${tid('tg-plan-word')}[data-term="${idea}"] button.x`).click()
  expect(await rows(), before, 'the × takes it off')
  // the empty row the tick added gets “鸡”, then two more
  const words = [['鸡', '3.00'], ['宵夜', '3.00'], ['最便宜', '3.00']]
  for (let i = 0; i < words.length; i++) {
    if (await rows() <= i) await owner.click(tid('tg-plan-word-add'))
    const r = owner.locator(tid('tg-plan-word')).nth(i)
    await r.locator(tid('tg-plan-word-term')).fill(words[i][0])
    await r.locator(tid('tg-plan-word-bid')).fill(words[i][1])
  }
  if (!(await owner.isChecked(tid('tg-plan-nearby')))) await owner.check(tid('tg-plan-nearby'))
  await owner.fill(tid('tg-plan-bid'), '1.00')
  await owner.fill(tid('tg-plan-budget'), '50.00')
  if (!(await owner.isChecked(tid('tg-plan-active')))) await owner.check(tid('tg-plan-active'))
  // before saving: the points of “鸡” (its goods: relevance 1.20) and what a day would bring
  const chicken = `${tid('tg-plan-word')}[data-term="鸡"]`
  await owner.waitForSelector(`${chicken} ${tid('tg-plan-word-points')}`)
  const points = Number((await text(owner, `${chicken} ${tid('tg-plan-word-points')}`)).replace('/10', ''))
  if (!(points >= 1 && points <= 10)) throw new Error(`the points of “鸡”: ${points}`)
  expect(await owner.locator(`${chicken} ${tid('tg-plan-word-state')}`).innerText(), '保存后定', 'not saved yet')
  await owner.waitForSelector(tid('tg-plan-estimate-clicks'))
  if (!/^\d+–\d+ 次$/.test(await text(owner, tid('tg-plan-estimate-clicks')))) throw new Error('the estimate: ' + await text(owner, tid('tg-plan-estimate-clicks')))
  await owner.click(`${tid('tg-plan-quality')} button:has-text("“鸡”")`)
  await owner.waitForSelector(`${tid('tg-plan-quality')}:has-text("1.20")`)
  await shot(owner, 'tg-search-plan')
  await owner.click(tid('tg-plan-save'))
  await owner.waitForSelector(tid('tg-plan-notice'))
  const state = async (w) => (await owner.locator(`${tid('tg-plan-word')}[data-term="${w}"] ${tid('tg-plan-word-state')}`).innerText()).trim()
  expect(await state('鸡'), '能用', '“鸡”: the store sells 鸡排')
  expect(await state('宵夜'), '等平台看', '“宵夜”: nothing by that name')
  expect(await state('最便宜'), '不能用', '“最便宜”: kept off')
  expect((await text(owner, `${tid('tg-plan-word')}[data-term="最便宜"]`)).includes('平台不让买这个词'), true, 'why “最便宜” is not usable')
  expect((await text(owner, `${tid('tg-plan-word')}[data-term="宵夜"]`)).includes('平台看过前不出广告、不扣钱'), true, 'why “宵夜” waits')
  await shot(owner, 'tg-search-words')
  step(`the owner buys “鸡” (usable, ${points}/10), “宵夜” (waits) and “最便宜” (kept off); the page estimated a day first`)

  // ---- the platform writes ₱100.00 in, and lets “宵夜” go ----
  const plans = await ownerApi('GET', `/merchant/branches/${bid}/tg/plans`)
  const plan = plans.brands.find(b => b.plan && b.plan.words?.length).plan
  await adminApi('POST', `/admin/tg/merchants/${plan.merchant_id}/receipt`, { currency: 'PHP', amount: 10000, method: '现金', note: '业务员当面收' },
    { 'Idempotency-Key': 'e2e-tg-search-' + Date.now() })
  await admin.goto(BASE + '/admin/tg-ads?tab=words')
  const night = `${tid('atga-word')}[data-term="宵夜"]`
  await admin.waitForSelector(night)
  expect((await text(admin, night)).includes('金黄鸡排'), true, 'whose word')
  await shot(admin, 'tg-search-admin-words')
  await admin.click(`${night} ${tid('atga-w-yes')}`)
  await admin.waitForSelector(night, { state: 'detached' })
  await owner.reload()
  await owner.waitForSelector(`${tid('tg-plan-word')}[data-term="宵夜"]`)
  expect(await state('宵夜'), '能用', 'the platform let “宵夜” go')
  step('the platform writes ₱100.00 in and lets “宵夜” go: the owner sees it usable')

  // ---- a customer at the Makati spot searches “鸡” ----
  const spot = { lat: 14.5547, lng: 121.0244 }
  const customer = await open({ width: 390, height: 844 },
    `localStorage.setItem('mall_loc', JSON.stringify({ source: 'place', lat: ${spot.lat}, lng: ${spot.lng}, name: 'Makati 测试点', manual: true }))`)
  await customer.goto(BASE + '/')
  await customer.waitForSelector(tid('mall-stores'))
  // the list near the spot may hold an ad of its own (second batch), and
  // the header says “鸡” before the answer comes: wait for the search's
  // answer, then for the list drawn from it (not dimmed)
  const searched = customer.waitForResponse(r => r.url().includes('/api/v1/mall/stores?') && new URL(r.url()).searchParams.get('q') === '鸡')
  await customer.fill(tid('mall-search'), '鸡')
  await customer.press(tid('mall-search'), 'Enter')
  expect((await searched).status(), 200, 'the search is answered')
  await customer.waitForSelector(`${tid('mall-found')}:has-text("鸡")`)
  await customer.waitForSelector(`${tid('mall-stores')}:not(.dim)`)
  const ad = `${tid('mall-store')}[data-ad="1"]`
  await customer.waitForSelector(ad)
  const slugs = await customer.locator(`${tid('mall-stores')} ${tid('mall-store')}`).evaluateAll(els => els.map(e => e.getAttribute('data-slug')))
  expect(slugs[0], 'cutlet', 'the ad is first in the search')
  expect(slugs.filter(s => s === 'cutlet').length, 1, 'the store once on the page')
  expect(await customer.locator(ad).count(), 1, 'one ad among the results')
  await customer.click(`${ad} ${tid('mall-ad')}`)
  await customer.waitForSelector(`${tid('mall-ad-why')}:has-text("这家店付费推广了“鸡”")`)
  await shot(customer, 'tg-search-why')
  await customer.click(tid('mall-ad-why-ok'))
  await customer.waitForSelector(tid('mall-ad-why'), { state: 'detached' })
  await customer.waitForTimeout(1300) // seen: half on the screen for a second
  const click = customer.waitForResponse(r => r.url().endsWith('/api/v1/mall/tg/click'))
  await customer.click(`${ad} h3`)
  expect((await click).status(), 200, 'the click is booked')
  await customer.waitForURL(u => u.pathname === '/mall/s/cutlet')
  step('the customer searches “鸡”: 金黄鸡排 first, marked 广告 ⓘ, why says it pays for “鸡”; opens it')

  // ---- the owner reads the click and the rules ----
  await owner.goto(BASE + '/merchant/tg?tab=clicks')
  const paid = `${tid('tg-cl-row')}[data-charged="1"]:has-text("搜索“鸡” · 第 1 位")`
  await owner.waitForSelector(paid)
  expect(await owner.locator(paid).count(), 1, 'one charged click in the search')
  expect(cents(await text(owner, `${paid} ${tid('tg-cl-price')}`)), 200, 'charged the search floor: nobody next')
  await owner.click(tid('tg-tab-rules'))
  await owner.waitForSelector(tid('tg-rules-floors'))
  expect(cents(await text(owner, `${tid('tg-rules-floors')} tr[data-kind=search] td:nth-child(2)`)), 200, 'the search floor on the rules')
  expect(cents(await text(owner, `${tid('tg-rules-floors')} tr[data-kind=nearby] td:nth-child(2)`)), 100, 'the floor near the customer on the rules')
  if (await owner.locator(tid('tg-rules-change')).count() < 3) throw new Error('the rules list the floors set')
  expect((await text(owner, tid('tg-rules-change'))).includes('平台'), true, 'who changed it: the platform, no name')
  await shot(owner, 'tg-search-rules')
  step('the owner reads the click at 搜索“鸡” · 第 1 位 for ₱2.00, and the floors and their changes on the rules tab')

  // ---- off again ----
  await owner.goto(BASE + '/merchant/tg?tab=plan')
  await owner.waitForSelector(tid('tg-plan-stop'))
  await owner.click(tid('tg-plan-stop'))
  await owner.waitForSelector(tid('tg-plan-stop'), { state: 'detached' })
  await admin.goto(BASE + '/admin/tg-ads?tab=banned')
  await admin.waitForSelector(`${tid('atga-banned-word')}[data-word="最便宜"]`)
  await admin.click(`${tid('atga-banned-word')}[data-word="最便宜"] ${tid('atga-unban')}`)
  await admin.waitForSelector(`${tid('atga-banned-word')}[data-word="最便宜"]`, { state: 'detached' })
  await admin.click(tid('atga-tab-setup'))
  await admin.waitForSelector(tid('atga-switch'))
  await admin.click(tid('atga-switch'))
  await admin.waitForFunction(() => document.querySelector('[data-testid=atga-switch-state]')?.textContent?.trim() === '关着')
  step('the owner stops the campaign; the platform lets the word go and turns the switch off')

  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('tg_search e2e passed')
  await browser.close()
} catch (e) {
  console.error(e)
  console.error(errors.join('\n'))
  await browser.close()
  process.exit(1)
}
})()
