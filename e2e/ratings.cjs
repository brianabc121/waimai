// 商家评分 (docs/RATING_DESIGN.md) in a real browser: the platform's rules
// page, a store with no review showing the default 5 stars, a store whose
// recent reviews are too few under a stricter rule falling back to the
// default, and the store page following the rules. The numbers are worked
// out by hand from the demo data (cmd/seed/mall.go): 茶屿奶茶 has eight
// reviews of the last 25 days, seven 5s and a 4: 39 / 8 = 4.875, shown 4.9;
// 薯薯小食 has none.
// Usage: BASE_URL=http://localhost:8080 node e2e/ratings.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const ctx = await browser.newContext({ viewport: { width: 1360, height: 900 }, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
const step = (s) => console.log('✓ ' + s)
const shot = (p, name) => p.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
const text = async (p, sel) => (await p.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
// the rules as they ship, put back however the run ends
const reset = () => ctx.request.put(BASE + '/api/v1/admin/rating-rules', { data: { default_score: 5, months: 2, min_reviews: 1 },
  headers: { 'X-Requested-With': 'e2e' } })

await page.goto(BASE + '/admin/login')
await page.fill('input[autocomplete=username]', 'admin')
await page.fill('input[type=password]', 'demo1234')
await page.click('button.primary')
await page.waitForURL('**/admin/dashboard')

try {
  // an earlier run cut short may have left other rules
  expect((await reset()).ok(), true, 'the rules put back')
  await page.click('.adm-side a[href="/admin/ratings"]')
  await page.waitForSelector(tid('rating-rules'))
  expect(await page.locator(tid('rt-default')).inputValue(), '5', 'the default score')
  expect(await page.locator(tid('rt-months')).inputValue(), '2', 'two months')
  expect(await page.locator(tid('rt-min')).inputValue(), '1', 'one review is enough')
  await page.waitForSelector(tid('rt-row'))
  step('the rules page opens from the side menu with 5 stars, 2 months, 1 review')

  const row = async (q) => {
    // empty the box first, so the same name searched again after a save still asks the server
    await page.fill(tid('rt-search'), '')
    await Promise.all([page.waitForResponse(r => r.url().includes('/admin/rating-stores') && new URL(r.url()).searchParams.get('q') === q && r.ok()),
      page.fill(tid('rt-search'), q)])
    const r = page.locator(`${tid('rt-row')}[data-store="${q}"]`).first()
    await r.waitFor()
    return { score: await text(page, `${tid('rt-row')}[data-store="${q}"] ${tid('rt-score')}`),
      def: await r.locator(tid('rt-kind')).getAttribute('data-default'), line: (await r.innerText()).replace(/\s+/g, ' ') }
  }
  let r = await row('薯薯小食')
  expect(r.score, '★ 5.0', '薯薯小食, no review: the default')
  expect(r.def, 'true', '薯薯小食 shows the default')
  r = await row('茶屿奶茶')
  expect(r.score, '★ 4.9', '茶屿奶茶: (7 × 5 + 4) / 8 = 4.875')
  expect(r.def, 'false', '茶屿奶茶 by its reviews')
  if (!r.line.includes('8 条 · 4.9')) throw new Error('茶屿奶茶 has eight recent reviews: ' + r.line)
  await shot(page, 'rt1-rules')
  step('a store with no review shows 5.0, one with eight shows their average 4.9')

  // the customer's page of a store with no review: 5 stars
  const cust = await ctx.browser().newPage({ viewport: { width: 390, height: 844 }, locale: 'zh-CN' })
  cust.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  await cust.goto(BASE + '/s/fries')
  expect(await text(cust, tid('score')), '★5', '薯薯小食 on its page')
  await cust.click('[data-tab=reviews]')
  expect(await text(cust, tid('review-score')), '5', 'the reviews tab: the default')
  expect(await cust.locator(tid('review-recent')).count(), 0, 'a default score says nothing of recent reviews')
  await shot(cust, 'rt2-new-store')
  step('a store with no review shows 5 stars on its page')

  // ten reviews needed and a default of 4.5: 茶屿奶茶's eight are too few
  await page.fill(tid('rt-default'), '4.5')
  await page.fill(tid('rt-min'), '10')
  if (!(await text(page, tid('rt-summary'))).includes('4.5')) throw new Error('the summary follows the form')
  await Promise.all([page.waitForResponse(x => x.url().endsWith('/admin/rating-rules') && x.request().method() === 'PUT' && x.ok()),
    page.click(tid('rt-save'))])
  await page.waitForSelector(tid('rt-saved'))
  r = await row('茶屿奶茶')
  expect(r.score, '★ 4.5', '茶屿奶茶 with ten needed')
  expect(r.def, 'true', '茶屿奶茶 now shows the default')
  await shot(page, 'rt3-stricter')
  await cust.goto(BASE + '/s/tea')
  expect(await text(cust, tid('score')), '★4.5', '茶屿奶茶 on its page under the stricter rules')
  step('ten reviews needed: eight are too few and the store shows the default 4.5')

  // back to one: its page shows 4.9 from its eight reviews
  expect((await reset()).ok(), true, 'the rules put back')
  await cust.reload()
  expect(await text(cust, tid('score')), '★4.9', '茶屿奶茶 by its reviews again')
  await cust.click('[data-tab=reviews]')
  expect(await text(cust, tid('review-recent')), '按最近 2 个月 8 条评价', 'what the score is of')
  await shot(cust, 'rt4-by-reviews')
  step('back to the rules as they ship: 4.9 from 8 reviews of the last 2 months')
} finally {
  await reset()
}

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('ratings e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
