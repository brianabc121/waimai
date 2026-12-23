// A merchant stopped for unpaid platform fees (docs/PLATFORM_FEE_DESIGN.md
// §13.3, the third batch): the platform sets the limit of a currency and a
// limit of one merchant's own; near it the owner is reminded on top of every
// page; at it the whole merchant can only look: a red bar, a dialog where a
// write is refused, the store closed to customers and gone from the mall,
// while the orders in hand are finished. The platform lets it through for a
// day and ends that; the owner pays all that is owed, the platform confirms
// it, and everything works again by itself.
// Every amount on a page is the server's (FW10).
// Usage: BASE_URL=http://localhost:8080 node e2e/platform_fee_lock.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  // a write refused with 402 is what this script is about
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const major = (c) => (c / 100).toFixed(2)
// the amounts of money a text shows (the demo store's pesos), in cents: ₱1,234.50, ₱30
const amounts = (s) => (s.match(/₱\s?[\d,]+(?:\.\d+)?/g) || []).map(x => Math.round(parseFloat(x.replace(/[₱,\s]/g, '')) * 100))
async function signIn(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  // the answer whatever its status: a refusal is read here, not thrown
  const raw = async (method, path, data, headers = {}) => {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    return { status: r.status(), body: await r.json().catch(() => ({})) }
  }
  const call = async (method, path, data, headers) => {
    const r = await raw(method, path, data, headers)
    if (r.status >= 300) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(r.body)}`)
    return r.body
  }
  call.raw = raw
  return call
}
let tidy = async () => {}
try {
  const owner = await open({ width: 1366, height: 900 })
  const ownerApi = await signIn(owner, 'owner1')
  const admin = await open({ width: 1366, height: 900 })
  const adminApi = await signIn(admin, 'admin')
  admin.on('dialog', d => d.accept())
  const store = await ownerApi('GET', '/stores/makati')
  const bid = store.branch.id
  const sum = () => ownerApi('GET', `/merchant/branches/${bid}/fees`)
  const book = async () => { const s = await sum(); return { sum: s, ...(s.books.find(b => b.currency === s.currency) || { due: 0 }) } }
  const b0 = await book()
  const mid = b0.sum.merchant_id, cur = b0.sum.currency
  const key = () => ({ 'Idempotency-Key': 'e2e-lock-' + Date.now() + '-' + Math.random().toString(36).slice(2) })
  // however the script ends, the demo store is left working: its own limit is taken away
  tidy = async () => {
    await adminApi.raw('DELETE', `/admin/fees/merchants/${mid}/pass`)
    await adminApi.raw('PUT', `/admin/fees/merchants/${mid}/limit`, { currency: cur, limit: 0, note: 'e2e 收尾' })
  }
  await tidy()
  // start from nothing owed, so that what follows is this script's own
  if (b0.due > 0) await adminApi('POST', `/admin/fees/merchants/${mid}/waive`, { currency: cur, amount: b0.due, note: 'e2e 开始前清零' }, key())
  else if (b0.due < 0) await adminApi('POST', `/admin/fees/merchants/${mid}/refund`, { currency: cur, amount: -b0.due, note: 'e2e 开始前清零' }, key())
  expect((await book()).due, 0, 'nothing owed to begin with')

  // a customer's order from the mall, as far as accepted; finish() hands it over, which is when its fee is owed
  const place = async () => {
    const cust = await open({ width: 390, height: 844 })
    await cust.goto(BASE + '/s/makati')
    await cust.waitForSelector('.item')
    for (const d of ['卤肉饭', '卤肉饭', '冰柠檬茶']) await cust.click(`.item:has-text("${d}") .stepper button.fill`)
    await cust.click('.cartbar .btn.primary')
    await customerLogin(cust, '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'), { pickup: true })
    await cust.fill('input[autocomplete=name]', '陈小姐')
    await cust.locator('.bottombar .btn.primary').click()
    await cust.waitForURL('**/o/**')
    const no = (await cust.locator(tid('order-no')).innerText()).trim()
    const o = (await ownerApi('GET', `/merchant/branches/${bid}/orders?scope=active`)).orders.filter(x => x.public_no === no).sort((p, q) => q.id - p.id)[0]
    await cust.context().close()
    return ownerApi('POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
  }
  const finish = async (o) => {
    for (const it of o.items.filter(i => i.needs_prep)) o = await ownerApi('POST', `/kitchen/items/${it.id}/ready`, {})
    o = await ownerApi('POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
    await ownerApi('POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
  }
  await finish(await place())
  const fee = (await book()).due
  if (!(fee >= 100)) throw new Error('an order from the mall should owe a fee, owes ' + fee)
  // near the first order's fee, under two of them
  const limit = Math.round(fee * 1.3)
  step(`an order from the mall is picked up: ${major(fee)} is owed, and no limit is set yet`)

  // ---- the platform: the limit of the currency, and one of this merchant's own ----
  await admin.goto(BASE + '/admin/fees?tab=rates')
  await admin.waitForSelector(tid('afee-limits'))
  const set = admin.locator(`${tid('afee-limit')}[data-currency=${cur}] ${tid('afee-limit-edit')}`)
  const unset = admin.locator(`${tid('afee-limit-missing')} [data-currency=${cur}] ${tid('afee-limit-use')}`)
  await set.or(unset).first().waitFor()
  if (await unset.count()) {
    // a currency in use without a limit is listed with what the design suggests
    expect((await text(admin, `${tid('afee-limit-missing')} [data-currency=${cur}]`)).includes('建议'), true, 'a limit is suggested for the currency')
    await unset.click()
  } else await set.click()
  await admin.waitForSelector(tid('afee-limit-form'))
  await admin.fill(tid('afee-limit-warn1'), '95')
  await admin.click(tid('afee-limit-save'))
  await admin.waitForSelector(tid('afee-limit-error')) // the first reminder is below the second
  await admin.fill(tid('afee-limit-warn1'), '70')
  // far above anything the demo stores owe: nobody else is stopped by this script
  await admin.fill(tid('afee-limit-amount'), '9999999')
  await admin.click(tid('afee-limit-save'))
  await admin.waitForSelector(tid('afee-limit-notice'))
  const lrow = await text(admin, `${tid('afee-limit')}[data-currency=${cur}]`)
  expect(amounts(lrow)[0], 999999900, 'the limit of the currency, listed: ' + lrow)
  await shot(admin, 'feelock1-admin-limits')

  await admin.goto(BASE + `/admin/fees?tab=lines&merchant=${mid}&currency=${cur}`)
  await admin.waitForSelector(tid('afee-lock'))
  const abook = admin.locator(`${tid('afee-lock-book')}[data-currency=${cur}]`)
  await abook.locator(tid('afee-own-open')).click()
  await admin.waitForSelector(tid('afee-own'))
  await admin.fill(tid('afee-own-limit'), major(limit))
  await admin.click(tid('afee-own-save'))
  await admin.waitForSelector(tid('afee-own-error')) // why is needed
  await admin.fill(tid('afee-own-note'), '新店，先给小额度')
  await admin.click(tid('afee-own-save'))
  await admin.waitForSelector(tid('afee-own'), { state: 'detached' })
  expect(amounts(await text(admin, tid('afee-lock-own')))[0], limit, 'the merchant\'s own limit')
  let b = await book()
  expect(JSON.stringify([b.limit, b.own, b.level, b.locked]), JSON.stringify([limit, true, 1, false]), 'the book: its own limit, past the first reminder')
  await admin.goto(BASE + '/admin/fees')
  const arow = admin.locator(`${tid('afee-merchant')}[data-merchant="${mid}"]`).first()
  await arow.locator(tid('afee-row-near')).waitFor()
  expect((await arow.locator(tid('afee-row-limit')).innerText()).includes('单独上限'), true, 'the list says the limit is the merchant\'s own')
  await admin.waitForSelector(tid('afee-near'))
  step(`the platform sets the currency's limit and gives the merchant a limit of its own, ${major(limit)}: it is past the first reminder`)

  // ---- the owner is reminded on top of every page ----
  await owner.goto(BASE + '/merchant/orders')
  const bar = owner.locator(tid('fee-bar'))
  await owner.waitForSelector(`${tid('fee-bar')}[data-kind=warn1]`)
  expect(JSON.stringify(amounts(await bar.innerText())), JSON.stringify([fee, limit]), 'the reminder: owed and the limit')
  await shot(owner, 'feelock2-merchant-reminder')
  await owner.click(tid('fee-bar-go'))
  await owner.waitForSelector(`${tid('fees-limit')}[data-level="1"]`)
  expect(JSON.stringify(amounts(await text(owner, tid('fees-limit-of')))), JSON.stringify([fee, limit]), 'the fee page: owed of the limit')
  await owner.click(tid('fee-bar-hide'))
  await bar.waitFor({ state: 'detached' })
  // the orders page has a stream: what changes at the server shows on it by itself
  const live = async () => {
    await Promise.all([owner.waitForRequest(r => r.resourceType() === 'eventsource'), owner.goto(BASE + '/merchant/orders')])
    await owner.waitForTimeout(1500)
  }
  await live()
  expect(await bar.count(), 0, 'a reminder hidden for today stays hidden')
  step('the owner reads the reminder with what is owed and the limit, on the fee page too, and hides it for today')

  // ---- at the limit: the whole merchant can only look ----
  const mall = async () => (await ownerApi('GET', '/mall/stores?lat=14.5547&lng=121.0244')).stores.some(s => s.slug === 'makati')
  expect(await mall(), true, 'the store is in the mall')
  const second = await place(), inHand = await place()
  await finish(second)
  b = await book()
  expect(JSON.stringify([b.due, b.locked, b.lock_why, b.sum.locked]), JSON.stringify([2 * fee, true, 'limit', true]), 'two fees owed: at the limit, stopped')
  // the red bar comes by itself, hidden reminders or not
  await owner.waitForSelector(`${tid('fee-bar')}[data-kind=locked]`, { timeout: 20000 })
  expect(JSON.stringify(amounts(await bar.innerText())), JSON.stringify([2 * fee, limit]), 'the red bar: owed and the limit')
  expect(await owner.locator(tid('fee-bar-hide')).count(), 0, 'the red bar cannot be hidden')
  await shot(owner, 'feelock3-merchant-stopped')
  // a write is refused, and says why
  await owner.goto(BASE + '/merchant/settings')
  await owner.waitForSelector(tid('settings-save'))
  await owner.click(tid('settings-save'))
  await owner.waitForSelector(tid('fee-locked-dialog'))
  expect(JSON.stringify(amounts(await text(owner, tid('fee-locked-why')))), JSON.stringify([2 * fee, limit]), 'the dialog: owed and the limit')
  await shot(owner, 'feelock4-merchant-refused')
  await owner.click(tid('fee-locked-go'))
  await owner.waitForURL('**/merchant/fees')
  await owner.waitForSelector(tid('fees-locked'))
  const refused = await ownerApi.raw('POST', `/merchant/branches/${bid}/tables`, { name: 'e2e' })
  expect(JSON.stringify([refused.status, refused.body.error?.code]), JSON.stringify([402, 'FEE_LOCKED']), 'a write of the store answers 402')
  // customers: the store takes no orders and is not in the mall; why is not said
  const pub = await ownerApi('GET', '/stores/makati')
  expect(JSON.stringify([pub.branch.paused, 'fee_locked' in pub.branch, 'fee_lock' in pub.branch]), JSON.stringify([true, false, false]), 'customers read a store that takes no orders, not why')
  expect(await mall(), false, 'the store is gone from the mall')
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/s/makati')
  await cust.waitForSelector('.item')
  await cust.getByText('暂停接单').first().waitFor()
  expect(/服务费|欠费/.test(await cust.locator('body').innerText()), false, 'the store page does not say why')
  await shot(cust, 'feelock5-customer-paused')
  // the order accepted before is finished as usual, and its fee is owed too
  await finish(inHand)
  expect((await book()).due, 3 * fee, 'the order in hand is finished: three fees owed')
  step(`a second fee reaches the limit: a red bar, the write refused with why, the store closed to customers and out of the mall; the order in hand is finished (${major(3 * fee)} owed)`)

  // ---- the platform lets the merchant through for a day, and ends it ----
  await live()
  await owner.waitForSelector(`${tid('fee-bar')}[data-kind=locked]`)
  await admin.goto(BASE + '/admin/fees')
  await admin.waitForSelector(tid('afee-stopped'))
  await arow.locator(tid('afee-row-locked')).waitFor()
  await shot(admin, 'feelock6-admin-stopped')
  await admin.goto(BASE + `/admin/fees?tab=lines&merchant=${mid}&currency=${cur}`)
  await admin.waitForSelector(tid('afee-lock-locked'))
  await admin.click(tid('afee-pass'))
  await admin.waitForSelector(tid('afee-pass-form'))
  await admin.click(tid('afee-pass-d1'))
  await admin.click(tid('afee-pass-save'))
  await admin.waitForSelector(tid('afee-pass-error')) // why is needed
  await admin.fill(tid('afee-pass-note'), '店主说明天转账')
  await admin.click(tid('afee-pass-save'))
  await admin.waitForSelector(tid('afee-pass-form'), { state: 'detached' })
  await admin.waitForSelector(tid('afee-lock-pass'))
  await shot(admin, 'feelock7-admin-pass')
  let s = await sum()
  expect(JSON.stringify([s.locked, s.stopped, !!s.pass_until]), JSON.stringify([false, true, true]), 'let through: stopped, but working')
  await owner.waitForSelector(`${tid('fee-bar')}[data-kind=pass]`, { timeout: 20000 })
  const peek = await owner.context().newPage()
  await peek.goto(BASE + '/merchant/fees')
  await peek.waitForSelector(tid('fees-pass'))
  await peek.close()
  expect((await ownerApi('GET', '/stores/makati')).branch.paused, false, 'customers can order while it is let through')
  expect(await mall(), true, 'and the store is back in the mall')
  await admin.click(tid('afee-pass-end'))
  await admin.waitForSelector(tid('afee-lock-pass'), { state: 'detached' })
  await owner.waitForSelector(`${tid('fee-bar')}[data-kind=locked]`, { timeout: 20000 })
  expect((await ownerApi('GET', '/stores/makati')).branch.paused, true, 'stopped again once letting through ends')
  step('the platform lets the merchant through for a day with why: the store works and the bar says until when; ended, it is stopped again')

  // ---- the owner pays all of it, the platform confirms: working again ----
  const title = 'GCash ' + String(Date.now()).slice(-6)
  const acct = (await adminApi('POST', '/admin/fees/pay-accounts', { country: 'PH', title, holder: 'Hippo Order Inc.', account_no: '0917 000 5678', active: true })).account
  const picture = await owner.screenshot({ type: 'jpeg', quality: 70, clip: { x: 0, y: 0, width: 640, height: 480 } })
  await owner.goto(BASE + '/merchant/fees')
  await owner.waitForSelector(tid('fees-cards'))
  await owner.click(tid('fees-pay'))
  await owner.waitForSelector(tid('fee-pay-account'))
  await owner.locator(`${tid('fee-pay-way')}:has-text("${title}")`).click()
  expect(await owner.inputValue(tid('fee-pay-amount')), major(3 * fee), 'the amount offered is all that is owed')
  await owner.fill(tid('fee-pay-ref'), 'LK77')
  await owner.setInputFiles(tid('fee-pay-photo'), { name: 'p.jpg', mimeType: 'image/jpeg', buffer: picture })
  await owner.waitForSelector(tid('fee-pay-shot'))
  expect(await owner.locator(tid('fee-locked-dialog')).count(), 0, 'sending the screenshot is not refused')
  await owner.click(tid('fee-pay-submit'))
  await owner.waitForSelector(tid('fees-waiting'))
  expect((await sum()).locked, true, 'sent in is not paid: still stopped')
  const pid = (await adminApi('GET', `/admin/fees/payments?status=submitted&merchant_id=${mid}`)).payments.find(p => p.method === title).id
  await adminApi('POST', `/admin/fees/payments/${pid}/confirm`, { amount: 0, note: '' }, key())
  b = await book()
  expect(JSON.stringify([b.due, b.locked, b.sum.locked, b.sum.stopped]), JSON.stringify([0, false, false, false]), 'paid off: working again')
  // the fee page has no stream: the bar looks again every half minute
  await bar.waitFor({ state: 'detached', timeout: 50000 })
  await owner.reload()
  await owner.waitForSelector(tid('fees-limit'))
  expect(await owner.locator(tid('fees-locked')).count(), 0, 'the fee page: not stopped')
  await owner.click(tid('fees-events-open'))
  const kinds = await owner.locator(`${tid('fees-events')} li`).evaluateAll(l => l.map(x => x.dataset.kind))
  // newest first: paid off, stopped when letting through ended, let through, stopped, reminded
  expect(kinds.slice(0, 5).join(), 'unlocked,pass_off,pass,locked,warn1', 'what happened, newest first: ' + kinds.join())
  await shot(owner, 'feelock8-merchant-working')
  await owner.goto(BASE + '/merchant/settings')
  await owner.waitForSelector(tid('settings-save'))
  const [saved] = await Promise.all([
    owner.waitForResponse(r => r.request().method() !== 'GET' && /\/merchant\/branches\/\d+\/settings/.test(r.url())),
    owner.click(tid('settings-save')),
  ])
  expect(saved.status(), 200, 'the write refused before goes through')
  expect(await owner.locator(tid('fee-locked-dialog')).count(), 0, 'no dialog')
  expect((await ownerApi('GET', '/stores/makati')).branch.paused, false, 'customers can order again')
  expect(await mall(), true, 'the store is back in the mall')
  await adminApi('POST', `/admin/fees/pay-accounts/${acct.id}`, { country: 'PH', title, holder: 'Hippo Order Inc.', account_no: '0917 000 5678', active: false })
  step(`the owner says ${major(3 * fee)} was transferred, still stopped; the platform confirms it: working again by itself, with what happened listed`)
} finally {
  await tidy().catch(() => {})
  await browser.close()
}
if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('platform fee lock: all good')
})().catch(e => { console.error(e); process.exit(1) })
