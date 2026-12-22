// One review an order, never changed, deleted for good (docs/STORE_REVIEW_DESIGN.md)
// in a real browser. A customer reviews three finished orders from the sheet
// that a star opens (what was typed stays when the sheet is closed), and
// deletes each review from one of its three places: the store page, "my
// reviews" and the order's page. A deleted review is gone from the store
// page, its order says "评价已删除" and is never reviewed again, and the
// platform's 商家评分 page counts what customers deleted.
// Usage: BASE_URL=http://localhost:8080 node e2e/review-remove.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport, ctx) {
  ctx = ctx || await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  if (viewport) await page.setViewportSize(viewport)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
async function login(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const has = (got, part, what) => { if (!String(got).includes(part)) throw new Error(`${what}: ${JSON.stringify(got)} has no ${JSON.stringify(part)}`) }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const listReady = (page) => page.waitForSelector(`${tid('order-list')}[data-state=ready]`)
const fits = async (page, what) => { if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) throw new Error(`${what} scrolls sideways`) }
// the words of this run's reviews, so that a second run on the same data finds its own
const TAG = Math.random().toString(36).replace(/[^a-z]/g, '').slice(0, 6)
const GOOD = `卤肉饭很香，柠檬茶也够冰 ${TAG}`
const BAD = `等了快四十分钟，汤洒了一点 ${TAG}`

const owner = await open({ width: 1280, height: 860 })
await login(owner, 'owner1')
const call = async (page, method, path, data) => page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
const api = async (method, path, data) => {
  const r = await call(owner, method, path, data)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
const store = await api('GET', '/stores/makati')
const deskOrder = async (no) => {
  for (const scope of ['active', 'history']) {
    const l = await api('GET', `/merchant/branches/${store.branch.id}/orders?scope=${scope}`)
    const o = l.orders.filter(x => x.public_no === no).sort((p, q) => q.id - p.id)[0]
    if (o) return o
  }
  throw new Error(`order ${no} is not on the desk`)
}
async function finish(no) {
  let o = await deskOrder(no)
  o = await api('POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
  for (const it of o.items.filter(i => i.needs_prep)) o = await api('POST', `/kitchen/items/${it.id}/ready`, {})
  o = await api('POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
  await api('POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
}
const reviews = async () => (await api('GET', '/stores/makati/reviews?filter=all&offset=0')).summary.count

// ---- three pickup orders of one customer, finished ----
const cust = await open({ width: 390, height: 844 })
async function order(dishes) {
  await cust.goto(BASE + '/s/makati')
  await cust.waitForSelector('.item')
  for (const d of dishes) await cust.click(`.item:has-text("${d}") .stepper button.fill`)
  await cust.click('.cartbar .btn.primary')
  await customerLogin(cust, null, { pickup: true })
  await cust.fill('input[autocomplete=name]', '陈小姐')
  await cust.locator('.bottombar .btn.primary').click()
  await cust.waitForURL('**/o/**')
  await cust.waitForSelector(tid('status'))
  const no = (await cust.locator(tid('order-no')).innerText()).trim()
  return { no, url: cust.url(), token: new URL(cust.url()).pathname.split('/').pop() }
}
const A = await order(['卤肉饭', '冰柠檬茶'])
expect(await cust.locator(tid('review-card')).count(), 0, 'no review before the order is finished')
await finish(A.no)
const B = await order(['卤肉饭'])
await finish(B.no)
const C = await order(['瓶装水'])
await finish(C.no)
const before = await reviews()
step(`three orders finished (${A.no}, ${B.no}, ${C.no}); the store has ${before} reviews`)

// ---- writing a review: a star opens the sheet, which keeps what was typed ----
await cust.goto(A.url)
await cust.waitForSelector(tid('review-card'))
has(await text(cust, tid('review-hint')), '点星星写评价', 'the hint under the stars')
has(await text(cust, tid('review-hint')), '还可以评 30 天', 'the days left')
await cust.click(`${tid('rate-quick')} .starpick button:nth-child(5)`)
await cust.waitForSelector(tid('review-form'))
expect(await text(cust, tid('review-word')), '非常满意', 'the word under five stars')
has(await text(cust, tid('review-rule')), '提交后不能修改', 'the rule above the button')
has(await text(cust, tid('review-rule')), '删除后这一单不能再评价', 'the rule above the button')
has(await text(cust, tid('review-form')), '评价显示为“用户-', 'the name the review is shown under')
expect(await cust.locator(`${tid('review-form')} [data-score]`).count(), 3, 'a pickup asks for overall, taste and packaging')
await cust.fill(`${tid('review-form')} textarea`, GOOD)
await cust.click(`${tid('review-form')} [data-score=taste] .starpick button:nth-child(5)`)
await shot(cust, 'rr1-sheet')
await cust.click(tid('review-close'))
await cust.waitForSelector(tid('review-form'), { state: 'detached' })
await cust.click(`${tid('rate-quick')} .starpick button:nth-child(4)`)
await cust.waitForSelector(tid('review-form'))
expect(await cust.locator(`${tid('review-form')} textarea`).inputValue(), GOOD, 'what was typed is kept when the sheet is closed')
expect(await text(cust, tid('review-word')), '满意', 'the word under four stars')
await cust.locator(`${tid('review-form')} button.primary`).click()
await cust.locator(`${tid('review-form')} .banner.bad`).waitFor()   // packaging has no stars yet
await cust.click(`${tid('review-form')} [data-score=rating] .starpick button:nth-child(5)`)
await cust.click(`${tid('review-form')} [data-score=packaging] .starpick button:nth-child(4)`)
await cust.locator(`${tid('review-form')} button.primary`).click()
await cust.waitForSelector(tid('review-done'))
has(await text(cust, tid('review-toast')), '评价已提交', 'the word after sending')
const done = await text(cust, tid('review-done'))
for (const part of ['我的评价', '非常满意', '味道 5', '包装 4', GOOD, '显示为 用户-', '不能修改', '删除评价']) has(done, part, 'the written review on the order page')
expect(await cust.locator(tid('rate-quick')).count(), 0, 'a written review has no stars to pick')
expect((await call(cust, 'POST', `/customer/orders/${A.token}/review`, { rating: 1, taste: 1, packaging: 1, comment: '' })).status(), 409, 'a second review of the order')
await fits(cust, 'the order page')
await shot(cust, 'rr2-written')
step('order A reviewed from the sheet: 5 stars, 味道 5, 包装 4; it cannot be changed or written twice')

// B: two stars and words; C: stars only
async function review(o, rating, taste, packaging, words) {
  await cust.goto(o.url)
  await cust.click(`${tid('rate-quick')} .starpick button:nth-child(${rating})`)
  await cust.waitForSelector(tid('review-form'))
  await cust.click(`${tid('review-form')} [data-score=taste] .starpick button:nth-child(${taste})`)
  await cust.click(`${tid('review-form')} [data-score=packaging] .starpick button:nth-child(${packaging})`)
  if (words) await cust.fill(`${tid('review-form')} textarea`, words)
  await cust.locator(`${tid('review-form')} button.primary`).click()
  await cust.waitForSelector(tid('review-done'))
}
await review(B, 2, 3, 2, BAD)
await review(C, 5, 5, 5, '')
expect(await reviews(), before + 3, 'three reviews more at the store')

// ---- the list of orders ----
await cust.goto(BASE + '/orders')
await listReady(cust)
has(await text(cust, `[data-order="${A.no}"] ${tid('card-status')}`), '已评价', 'the card of a reviewed order')
expect(await cust.locator(`[data-order="${A.no}"] ${tid('card-status')} [data-stars="5"]`).count(), 1, 'its stars on the card')
expect(await cust.locator(`[data-order="${A.no}"] ${tid('card-review')}`).count(), 0, 'no review button once reviewed')
step('the list of orders says 已评价 with the stars')

// ---- the store page: "my review" on one's own, nothing of it for a guest ----
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('[data-tab=reviews]')
const mineA = cust.locator(`${tid('review')}:has-text("${GOOD}")`)
await mineA.waitFor()
await mineA.locator(tid('review-mine')).waitFor()
has(await text(cust, `${tid('review')}:has-text("${GOOD}")`), '味道 5', 'the parts on the store page')
await mineA.locator('.chips span:has-text("冰柠檬茶")').waitFor()
expect(await cust.locator(tid('review-mine')).count(), 3, 'the three reviews of this customer are marked')
await cust.locator(`${tid('review-summary')} [data-part=taste]`).waitFor()
await fits(cust, 'the reviews tab on a phone')
await shot(cust, 'rr3-store-mine')
const guest = await open({ width: 1440, height: 900 })
await guest.goto(BASE + '/s/makati')
await guest.waitForSelector('.item')
await guest.click('[data-tab=reviews]')
await guest.locator(`${tid('review')}:has-text("${GOOD}")`).waitFor()
expect(await guest.locator(tid('review-mine')).count(), 0, 'a guest sees no "my review"')
expect(await guest.locator(tid('review-remove')).count(), 0, 'a guest has nothing to delete')
expect(await guest.locator('.reviews .list').evaluate(e => getComputedStyle(e).gridTemplateColumns.split(' ').length), 2, 'two reviews abreast on a computer')
await fits(guest, 'the reviews tab on a computer')
await shot(guest, 'rr4-store-pc')
expect((await call(guest, 'DELETE', `/customer/orders/${A.token}x/review`)).status(), 404, 'a link that is not an order')
step('the store page marks the customer\'s own reviews; a guest sees them as anyone\'s')

// ---- deleted from the store page: asked first, then gone for good ----
await mineA.locator(tid('review-remove')).click()
await cust.waitForSelector(tid('review-remove-sheet'))
const ask = await text(cust, tid('review-remove-sheet'))
for (const part of ['删除这条评价？', '删除后不能恢复', '这一单不能再评价', '评分会按剩下的评价重新计算', GOOD]) has(ask, part, 'the sheet before deleting')
await shot(cust, 'rr5-ask')
await cust.click(tid('review-remove-keep'))
await cust.waitForSelector(tid('review-remove-sheet'), { state: 'detached' })
await mineA.waitFor()   // kept
await mineA.locator(tid('review-remove')).click()
await cust.click(tid('review-remove-go'))
await mineA.waitFor({ state: 'detached' })
has(await text(cust, tid('review-toast')), '评价已删除', 'the word after deleting')
expect(await reviews(), before + 2, 'one review fewer at the store')
await guest.reload()
await guest.waitForSelector('.item')
await guest.click('[data-tab=reviews]')
await guest.locator(`${tid('review')}:has-text("${BAD}")`).waitFor()
expect(await guest.locator(`${tid('review')}:has-text("${GOOD}")`).count(), 0, 'the deleted review is gone for everyone')
step('order A\'s review deleted on the store page: asked first, then gone from the store')

// its order: deleted, and never reviewed again
await cust.goto(A.url)
await cust.waitForSelector(tid('review-removed'))
has(await text(cust, tid('review-removed')), '评价已删除', 'the order of a deleted review')
has(await text(cust, tid('review-removed')), '这一单不能再评价', 'the order of a deleted review')
expect(await cust.locator(tid('rate-quick')).count(), 0, 'no stars to pick on it')
const again = await call(cust, 'POST', `/customer/orders/${A.token}/review`, { rating: 5, taste: 5, packaging: 5, comment: '' })
expect(again.status(), 409, 'reviewing it again')
expect((await again.json()).error.code, 'REVIEW_DELETED', 'reviewing it again')
expect((await call(cust, 'DELETE', `/customer/orders/${A.token}/review`)).status(), 200, 'deleting twice answers the same')
await shot(cust, 'rr6-order-removed')
await cust.goto(BASE + '/orders')
await listReady(cust)
expect(await text(cust, `[data-order="${A.no}"] ${tid('card-status')}`), '评价已删除', 'the card of the order')
expect(await cust.locator(`[data-order="${A.no}"] ${tid('card-review')}`).count(), 0, 'no review button on it')
await cust.click('[data-tab=review]')
await listReady(cust)
await cust.locator(tid('orders-empty')).waitFor()   // nothing left to review: A deleted, B and C reviewed
step('order A says 评价已删除 and is refused a new review (REVIEW_DELETED)')

// ---- deleted from "my reviews" ----
await cust.goto(BASE + '/me/reviews')
await cust.waitForSelector(tid('my-review'))
expect(await cust.locator(tid('my-review')).count(), 2, 'my reviews: B and C (A is deleted)')
has(await text(cust, `${tid('my-review')}:has-text("${BAD}")`), '味道 3', 'the parts in my reviews')
has(await text(cust, `${tid('my-review')}:has-text("${BAD}")`), '较差', 'the word of two stars')
await fits(cust, 'my reviews')
await shot(cust, 'rr7-mine')
await cust.locator(`${tid('my-review')}:has-text("只打了分，没有写文字") ${tid('my-review-remove')}`).click()
await cust.waitForSelector(tid('review-remove-sheet'))
has(await text(cust, tid('review-remove-sheet')), '马卡蒂小馆', 'the store on the sheet')
await cust.click(tid('review-remove-go'))
await cust.waitForFunction(() => document.querySelectorAll('[data-testid=my-review]').length === 1)
await cust.locator(tid('reviews-gone')).waitFor()
await cust.goto(C.url)
await cust.waitForSelector(tid('review-removed'))
step('order C\'s review (stars only) deleted in my reviews')

// ---- deleted on the order's page ----
await cust.goto(B.url)
await cust.waitForSelector(tid('review-done'))
await cust.click(tid('review-remove'))
await cust.waitForSelector(tid('review-remove-sheet'))
await cust.click(tid('review-remove-go'))
await cust.waitForSelector(tid('review-removed'))
expect(await cust.locator(tid('review-done')).count(), 0, 'the written review is off the page')
expect(await reviews(), before, 'the store has the reviews it had')
await cust.goto(BASE + '/me/reviews')
await cust.waitForSelector(tid('reviews-empty'))
step('order B\'s review deleted on its page; my reviews is empty')

// ---- the platform counts what customers deleted ----
const admin = await open({ width: 1360, height: 900 })
await login(admin, 'admin')
await admin.goto(BASE + '/admin/ratings')
await admin.waitForSelector(tid('rt-row'))
await Promise.all([admin.waitForResponse(r => r.url().includes('/admin/rating-stores') && new URL(r.url()).searchParams.get('q') === '马卡蒂小馆' && r.ok()),
  admin.fill(tid('rt-search'), '马卡蒂小馆')])
const cell = admin.locator(`${tid('rt-row')}[data-store="马卡蒂小馆"] ${tid('rt-removed')}`).first()
await cell.waitFor()
const removed = Number(await cell.getAttribute('data-removed')), bad = Number(await cell.getAttribute('data-bad'))
if (removed < 3 || bad < 1) throw new Error(`the platform's count of deleted reviews: ${removed}, bad ${bad}`)
has((await cell.innerText()).replace(/\s+/g, ' '), `${removed} 条，其中差评 ${bad} 条`, 'the column')
has(await text(admin, '[data-show=removed]'), '删除多的', 'the filter')
has(await text(admin, tid('rt-removed-note')), '平台看不到被删评价的文字', 'the note under the table')
await shot(admin, 'rr8-admin')
step(`商家评分: 马卡蒂小馆 has ${removed} deleted by customers, ${bad} of them bad`)

if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('ALL OK')
await browser.close()

})().catch(e => { console.error(e); process.exit(1) })
