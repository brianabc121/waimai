// Review d70f746 (R12), batch 1 (money and cash), the pages, in a real browser:
//  - 平台服务费 → 流水: opened from 看账, another merchant's number typed and
//    查找 shows that merchant (F18-1: the address won and the page jumped
//    back); a number that is nobody's leaves no book of the one before, with
//    its buttons (F18-4);
//  - 减免 whose answer is lost: put away and opened again, the same change is
//    booked once (F18-3); not to be put away while it is on its way; the
//    months under the book follow (F18-16);
//  - an own limit, a small amount and a cap typed as "5,000" are refused, not
//    taken for "none" (F18-2);
//  - a merchant's timed rate says what counts after it (M3-5);
//  - 账单: last month's answer, late, does not stand under 今天 (F06…F09b-7);
//  - checkout: "1,000" as what they pay with is refused, not dropped (F17+F01-4);
//  - 找零存余额 of an order that grew past what the customer said: how much is
//    missing, not "刚好付清" (F18-18);
//  - a table's discount stays when asking for it again gets no answer: nothing
//    is taken until 重试 has the amount (F02+F03+F04-4);
//  - 开店注册: a country's money and rate that could not be read are not the
//    ones read before (F02+F03+F04-11).
// The failures are made with page.route. What it changes at the demo store:
// a waiver of ₱0.01 of its platform fee, an order for a delivery (rejected),
// a table opened and paid.
// Usage: BASE_URL=http://localhost:8080 node e2e/review_r12b1.cjs   (needs seed data, OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin, deskOrderId } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// SOFT=1 goes on after a part fails and says which did (to show what the
// pages before the fix get wrong); without it the first failure stops the run
const SOFT = process.env.SOFT === '1'
const failed = []
let parts = 0
const part = async (name, fn) => {
  parts++
  try { await fn() } catch (e) {
    if (!SOFT) throw e
    failed.push(name)
    console.log(`✗ ${name}: ${String(e.message).split('\n')[0]}`)
  }
}
async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  if (SOFT) page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  // the failures made here are the browser's own lines, not the page's
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_FAILED|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.asked = []
  page.on('dialog', d => { page.asked.push(d.message()); void d.accept() })
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + (user === 'admin' ? '/admin/login' : '/login' + next))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', user === 'admin' ? (process.env.ADMIN_PASSWORD || 'demo1234') : 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'waimai-web', 'X-Session': path.startsWith('/admin/') ? 'admin' : 'staff', 'Content-Type': 'application/json',
    'Idempotency-Key': crypto.randomUUID() }, body: body ? JSON.stringify(body) : undefined })
  const j = await r.json().catch(() => null)
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(j)}`)
  return j
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const money = n => '₱' + (n % 100 ? (n / 100).toFixed(2) : String(n / 100))
const major = c => (c / 100).toFixed(2)

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
const admin = await open({ width: 1440, height: 1000 })
await login(admin, 'admin')
const mine = (await api(owner, 'GET', `/merchant/branches/${bid}/fees`)).merchant_id
const others = (await api(admin, 'GET', '/admin/merchants')).items.filter(m => m.id !== mine)
const other = others[0]
const feeBook = async () => (await api(admin, 'GET', `/admin/fees/merchants/${mine}`)).books.find(b => b.currency === 'PHP')

try {
  // ---- a fee to waive: the demo store owes something ----
  if (((await feeBook())?.due ?? 0) < 100) await api(admin, 'POST', `/admin/fees/merchants/${mine}/adjust`, { currency: 'PHP', amount: 500, note: 'e2e：先欠一点' })

  await part('流水 → 查找', async () => {
    await admin.goto(`${BASE}/admin/fees?tab=lines&merchant=${mine}&currency=PHP`)
    await admin.waitForSelector(`${tid('afee-book')}:has-text("#${mine}")`)
    await admin.fill(tid('afee-l-merchant'), String(other.id))
    await admin.click(tid('afee-l-go'))
    await admin.waitForSelector(`${tid('afee-book')}:has-text("#${other.id} ")`)
    ok(await admin.inputValue(tid('afee-l-merchant')) === String(other.id), 'the number typed stays')
    ok(new URL(admin.url()).searchParams.get('merchant') === String(other.id), 'the address follows, so a reload finds the same')
    // nobody's number: no book, and none of the one before
    await admin.fill(tid('afee-l-merchant'), '99999999')
    await admin.click(tid('afee-l-go'))
    await admin.waitForSelector(tid('afee-error'))
    ok(!(await admin.locator(tid('afee-book')).count()), 'a number that is nobody\'s leaves the book of the merchant before, with its buttons')
    await shot(admin, 'r12b1-01-nobody')
    await admin.fill(tid('afee-l-merchant'), '')
    await admin.click(tid('afee-l-go'))
    await admin.waitForSelector(tid('afee-error'), { state: 'detached' })
    await admin.waitForSelector(tid('afee-line'))
    ok(!(await admin.locator(tid('afee-book')).count()) && !new URL(admin.url()).searchParams.get('merchant'), 'the number emptied: every merchant\'s lines')
    step(`流水: from ${mine}'s book, ${other.id} typed shows ${other.id}'s; nobody's number shows no book; emptied, every merchant's`)
  })

  await part('减免 with the answer lost', async () => {
    await admin.goto(`${BASE}/admin/fees?tab=lines&merchant=${mine}&currency=PHP`)
    await admin.waitForSelector(tid('afee-months'))
    // one kind of line picked: the list is as long after the waiver as before
    await admin.selectOption(tid('afee-l-kind'), 'fee_charge')
    await admin.click(tid('afee-l-go'))
    await admin.click(tid('afee-months'))
    const waived = () => admin.locator(`${tid('fee-statement')} >> nth=0`).locator('td').nth(6).innerText()
    await admin.waitForSelector(tid('fee-statement'))
    const w0 = await waived(), due0 = (await feeBook()).due
    // the server books it, the answer is lost; before that it is on its way for a while
    let lose = true, late = null
    await admin.route('**/waive', async r => {
      const res = await r.fetch()
      if (!lose) return r.fulfill({ response: res })
      await new Promise(go => { late = go })
      return r.abort()
    })
    const fill = async () => {
      await admin.click(tid('afee-hand-waive'))
      await admin.waitForSelector(tid('afee-hand'))
      await admin.fill(tid('afee-hand-amount'), '0.01')
      await admin.fill(tid('afee-hand-note'), 'e2e：答复丢了')
      await admin.click(tid('afee-hand-save'))
    }
    await fill()
    for (let i = 0; !late && i < 100; i++) await admin.waitForTimeout(50)
    await admin.mouse.click(5, 5) // beside the sheet
    ok(await admin.locator(tid('afee-hand')).count() === 1, 'the sheet went away while the change was on its way')
    late(); lose = false
    await admin.waitForSelector(tid('afee-hand-error'))
    await admin.mouse.click(5, 5)
    await admin.waitForSelector(tid('afee-hand'), { state: 'detached' })
    ok((await feeBook()).due === due0 - 1, 'the server booked it the first time')
    await fill()
    await admin.waitForSelector(tid('afee-notice'))
    ok((await feeBook()).due === due0 - 1, `the same change booked twice: ${due0} → ${(await feeBook()).due}`)
    await admin.waitForFunction(w => document.querySelectorAll('[data-testid=fee-statement] td')[6]?.innerText !== w, w0)
    await admin.unroute('**/waive')
    step('减免: not put away while on its way; the answer lost, put away and made again: booked once, and the months under the book follow')
  })

  await part('amounts that cannot be read', async () => {
    await admin.click(`${tid('afee-lock-book')}[data-currency=PHP] ${tid('afee-own-open')}`)
    await admin.fill(tid('afee-own-limit'), '5,000')
    await admin.fill(tid('afee-own-note'), 'e2e：带逗号')
    await admin.click(tid('afee-own-save'))
    await admin.waitForSelector(tid('afee-own-error'))
    await shot(admin, 'r12b1-02-own-limit')
    await admin.locator(`${tid('afee-own')} .sheet-foot .btn`).first().click()
    await admin.goto(`${BASE}/admin/fees?tab=rates`)
    await admin.waitForSelector(tid('afee-limits'))
    await admin.locator(`${tid('afee-limit-edit')}, ${tid('afee-limit-use')}`).first().click()
    if (!await admin.inputValue(tid('afee-limit-amount'))) await admin.fill(tid('afee-limit-amount'), '9999999')
    let sent = false
    const seen = r => { if (/\/admin\/fees\/(limits|rates)/.test(r.url()) && r.method() !== 'GET') sent = true }
    admin.on('request', seen)
    await admin.fill(tid('afee-limit-small'), '1,000')
    await admin.click(tid('afee-limit-save'))
    await admin.waitForSelector(tid('afee-limit-error'))
    await admin.selectOption(tid('afee-f-scope'), 'merchant')
    await admin.fill(tid('afee-f-merchant'), String(other.id))
    await admin.fill(tid('afee-f-rate'), '3')
    await admin.fill(tid('afee-f-cap'), '1,000')
    await admin.click(tid('afee-f-save'))
    await admin.waitForSelector(tid('afee-error'))
    admin.off('request', seen)
    ok(!sent, 'an amount that cannot be read was sent all the same')
    step('5,000 as a merchant\'s own limit, 1,000 as the small amount and as a cap: refused, nothing sent')
  })

  await part('a timed rate', async () => {
    // of a merchant that sells nothing here: 0% for two days from now, on goods at the counter
    await admin.goto(`${BASE}/admin/fees?tab=rates`)
    await admin.waitForSelector(tid('afee-limits'))
    await admin.selectOption(tid('afee-f-scope'), 'merchant')
    await admin.fill(tid('afee-f-merchant'), String(other.id))
    await admin.selectOption(tid('afee-f-source'), 'walk_in')
    for (const k of ['service', 'parcel']) await admin.uncheck(tid('afee-f-kind-' + k))
    await admin.fill(tid('afee-f-rate'), '0')
    const until = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Manila', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false })
      .format(new Date(Date.now() + 2 * 86400000)).replace(' ', 'T')
    await admin.fill(tid('afee-f-until'), until)
    await admin.waitForSelector(tid('afee-f-until-hint'))
    await admin.click(tid('afee-f-save'))
    await admin.waitForSelector(tid('afee-notice'))
    const said = await text(admin, tid('afee-notice'))
    ok(/到期/.test(said) && /平台默认|国家的|商户自己的|没设费率/.test(said), 'saved, it says what counts after it: ' + said)
    const row = admin.locator(`${tid('afee-rates')} ${tid('afee-rate')}[data-scope=merchant]:has-text("#${other.id}")`).last()
    ok(/之后/.test(await row.locator(tid('afee-rate-after')).innerText()), 'and so does its line')
    await shot(admin, 'r12b1-03-timed-rate')
    step('a merchant\'s rate for two days: ' + said)
  })

  await part('账单 days', async () => {
    let hold = null, late = false
    await admin.route('**/api/v1/admin/bills?**', async r => {
      const q = new URL(r.request().url()).searchParams
      const res = await r.fetch()
      if (late && q.get('to') !== q.get('from') && !hold) {
        await new Promise(go => { hold = go })
        const j = await res.json()
        return r.fulfill({ response: res, json: { ...j, stores: [{ branch_id: 1, name: 'LATE', slug: 'late', currency: 'PHP', orders: 1, food: 1, merchant_discount: 0, platform_discount: 0, paid: 1 }] } })
      }
      return r.fulfill({ response: res })
    })
    // the last seven days, held: this month, which the page opens on, is today alone on its first day (CI, 2027-01-01)
    const month = admin.waitForResponse(r => /\/admin\/bills\?/.test(r.url()))
    await admin.goto(`${BASE}/admin/bills`)
    await month
    late = true
    await admin.click('button:has-text("近 7 天")')
    for (let i = 0; !hold && i < 100; i++) await admin.waitForTimeout(50)
    const today = admin.waitForResponse(r => /\/admin\/bills\?/.test(r.url()))
    await admin.click('button:has-text("今天")')
    await today
    hold()
    await admin.waitForTimeout(600)
    ok(!(await admin.locator(`${tid('abl-store')}:has-text("LATE")`).count()), 'the answer of the days chosen before stands under 今天')
    await admin.unroute('**/api/v1/admin/bills?**')
    // the older statements: the name searched for goes to both lists
    const asked = admin.waitForRequest(r => /\/admin\/settlements\?q=/.test(r.url()))
    await admin.click(tid('abl-tab-settle'))
    await asked
    step('账单: the seven days\' answer, late, does not stand under 今天')
  })

  // ---- checkout, and the desk's 找零存余额 ----
  let no = '', orderId = 0
  await part('checkout: 1,000', async () => {
    const cust = await open({ width: 390, height: 844 })
    await cust.goto(BASE + '/s/makati')
    await cust.waitForSelector('.item')
    for (let i = 0; i < 2; i++) await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
    await cust.click('.bottombar .btn.primary')
    await customerLogin(cust, null, { name: '周先生', unit: '9C' })
    await cust.waitForSelector(tid('co-tender-key'))
    await cust.click(tid('co-tender-other'))
    await cust.fill(tid('co-tender-input'), '1,000')
    await cust.waitForSelector(tid('co-tender-bad'))
    ok(!/NaN/.test(await cust.locator('.co-body').innerText()), 'NaN on the page')
    await cust.locator('.bottombar .btn.primary').click()
    await cust.waitForTimeout(500)
    ok(/\/checkout$/.test(new URL(cust.url()).pathname), 'the order went without what they pay with')
    await shot(cust, 'r12b1-04-tender')
    await cust.fill(tid('co-tender-input'), '1000')
    await cust.waitForSelector(tid('co-tender-bad'), { state: 'detached' })
    await cust.locator('.bottombar .btn.primary').click()
    await cust.waitForURL('**/o/**')
    no = (await cust.locator(tid('order-no')).innerText()).trim()
    const token = new URL(cust.url()).pathname.split('/').pop()
    const placed = await cust.evaluate(async tk => (await fetch('/api/v1/customer/orders/' + tk)).json(), token)
    ok(placed.cash_tender === 100000, `they pay with ₱1,000: ${placed.cash_tender}`)
    orderId = await deskOrderId(owner, BASE, placed)
    await cust.context().close()
    step('checkout: “1,000” is refused where it is typed and nothing is sent; 1000 goes with the order')
  })

  await part('找零存余额: not enough any more', async () => {
    ok(orderId, 'no order to look at')
    // the order as if goods had been added since: ₱1,000 is ₱120 short
    await owner.route(`**/merchant/orders/${orderId}/change-to`, async r => {
      if (r.request().method() !== 'GET') return r.continue()
      const res = await r.fetch(), j = await res.json()
      return r.fulfill({ response: res, json: { ...j, open: true, due: 112000, cash_tender: 100000 } })
    })
    await owner.goto(BASE + '/merchant/orders')
    await owner.click(`.ord:has-text("${no}")`)
    await owner.click(tid('detail-more'))
    await owner.click(tid('order-change-edit'))
    await owner.waitForSelector(tid('change-way-tender'))
    ok(!(await owner.locator(tid('change-way-none')).count()), '“刚好付清，没有找零” of an order that is ₱120 short')
    ok(await owner.locator(tid('change-way-short')).getAttribute('data-short') === '12000', 'how much is missing')
    ok(await owner.locator(tid('change-way-save')).isDisabled(), 'nothing to save before an amount is picked')
    await shot(owner, 'r12b1-05-short')
    await owner.unroute(`**/merchant/orders/${orderId}/change-to`)
    step('找零存余额: ' + await text(owner, tid('change-way-short')))
  })

  await part('a table\'s discount', async () => {
    const kitchen = await open({ width: 1280, height: 860 })
    await login(kitchen, 'kitchen1', '?next=/work')
    await api(owner, 'PUT', '/auth/approve-pin', { pin: '246810', password: 'demo1234' })
    const table = (await api(owner, 'GET', `/merchant/branches/${bid}/tables`)).tables.find(x => x.active && !x.session)
    ok(table, 'no free table; reseed the database')
    const bill = await api(owner, 'POST', `/merchant/tables/${table.id}/open`, { guests: 2, tags: [] })
    const rice = (await api(owner, 'GET', '/stores/makati')).categories.flatMap(c => c.items).find(i => i.name === '卤肉饭')
    const b2 = await api(owner, 'POST', `/merchant/table-sessions/${bill.session_id}/batches`, { items: [{ item_id: rice.id, qty: 3 }] })
    for (const it of b2.order.items) {
      if (it.needs_prep) await api(kitchen, 'POST', `/kitchen/items/${it.id}/ready`, {})
      await api(owner, 'POST', `/merchant/bill-items/${it.id}/serve`, {})
    }
    await owner.goto(BASE + '/merchant/order/dine')
    await owner.click(tid(`dd-table-${table.name}`))
    await owner.click(tid('dd-pay')).catch(() => null)
    await owner.waitForSelector(tid('dd-pay-panel'))
    await owner.click(tid('dd-adj'))
    await owner.waitForSelector(tid('adj-sheet'))
    await owner.locator(tid('adj-pct')).nth(1).click() // 9 折
    await owner.locator(tid('adj-reason')).first().click()
    await owner.waitForSelector(tid('adj-apply') + ':not([disabled])')
    await owner.click(tid('adj-apply'))
    await owner.waitForSelector(`${tid('dd-adj')}.set`)
    const before = await text(owner, tid('dd-due'))
    // the line drops just as the discount is asked again
    let drop = true
    await owner.route('**/adjust-preview', r => drop ? r.abort() : r.continue())
    // and the answer to the void comes after the notice of it: it is still the cashier's own change
    await owner.route('**/bill-items/*/void', async r => { const x = await r.fetch(); await new Promise(y => setTimeout(y, 1500)); await r.fulfill({ response: x }) })
    const item = owner.locator(`${tid('dd-bill-item')}:has-text("卤肉饭")`).first()
    await item.click()
    if (!await owner.locator(tid('dd-void')).isVisible()) await item.click()
    await owner.click(tid('dd-void'))
    await owner.waitForSelector(tid('void-sheet'))
    await owner.locator(tid('void-reason')).first().click()
    await owner.click(tid('void-ok'))
    await Promise.race([owner.waitForSelector(tid('approve-dialog')), owner.locator(`${tid('dd-bill-item')}.void`).waitFor()])
    if (await owner.locator(tid('approve-dialog')).count()) {
      await owner.fill(tid('approve-pin'), '246810')
      await owner.click(tid('approve-go'))
    }
    await owner.locator(`${tid('dd-bill-item')}.void`).waitFor()
    await owner.waitForSelector(tid('dd-unpriced'))
    ok(await owner.locator(`${tid('dd-adj')}.set`).count(), 'the discount is gone because an answer was')
    ok(await owner.locator(tid('dd-close')).isDisabled(), 'nothing is taken before the amount is known')
    ok(await owner.locator(tid('dd-due-wait')).count() && !(await text(owner, tid('dd-received'))).includes('₱'), 'no amount of the bill before')
    await shot(owner, 'r12b1-06-unpriced')
    drop = false
    await owner.click(tid('dd-reprice'))
    await owner.waitForSelector(tid('dd-unpriced'), { state: 'detached' })
    const order = (await api(owner, 'GET', `/merchant/table-sessions/${bill.session_id}`)).order
    const want = (await api(owner, 'POST', `/merchant/orders/${order.id}/adjust-preview`, { percent_bp: 9000, mode: '', amount: 0, reason: '熟客' })).total
    await owner.locator(`${tid('dd-due')}:has-text("${money(want)}")`).waitFor()
    await owner.click(tid('dd-close'))
    await owner.waitForSelector(tid('dd-closed'))
    const closed = (await api(owner, 'GET', `/merchant/table-sessions/${bill.session_id}`)).order
    ok(closed.totals.total === want, `closed at ${major(want)}: ${closed.totals.total}`)
    await owner.unroute('**/adjust-preview')
    await kitchen.context().close()
    step(`堂食: ${before} with 9 折; a dish off with the line down keeps the discount and takes nothing; 重试: ${money(want)}, closed`)
  })

  await part('开店注册', async () => {
    const page = await open({ width: 390, height: 844 }, { geolocation: { latitude: 14.5547, longitude: 121.0244 }, permissions: ['geolocation'] })
    const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
    await page.goto(BASE + '/signup')
    await page.fill(tid('su-phone'), '+63' + local)
    await page.locator(tid('su-phone')).blur()
    await page.click(tid('su-send'))
    await page.waitForSelector(tid('su-sent'))
    await page.fill(tid('su-password'), 'password1')
    await page.fill(tid('su-name'), '阿明')
    await page.check(tid('su-agree'))
    await page.click(tid('su-next'))
    await page.waitForSelector(tid('signup') + '[data-step="2"]')
    await page.fill(tid('su-store'), '阿明 ' + local.slice(-4))
    await page.click(tid('su-type-quick'))
    await page.click(tid('su-next'))
    await page.waitForSelector(tid('signup') + '[data-step="3"]')
    const put = async () => {
      await page.click(tid('su-place'))
      await page.waitForSelector(tid('picker'))
      await page.click(tid('pin-confirm') + ':not([disabled])')
      await page.waitForSelector(tid('picker'), { state: 'detached' })
    }
    await put()
    await page.locator(tid('su-currency'), { hasText: 'PHP' }).waitFor()
    await page.waitForSelector(tid('su-fee'))
    // another way of selling is another rate: asked again, and the line drops
    let drop = true
    await page.route('**/signup/where?**', r => drop ? r.abort() : r.continue())
    await page.click(tid('su-prev'))
    await page.click(tid('su-mode-dine_in'))
    await page.click(tid('su-next'))
    await page.waitForSelector(tid('su-where-lost'))
    ok(!(await page.locator(`${tid('su-fee')}, ${tid('su-currency')}`).count()), 'the money and the rate read before are still said')
    await shot(page, 'r12b1-07-signup')
    drop = false
    await page.click(tid('su-where-retry'))
    await page.waitForSelector(tid('su-where-lost'), { state: 'detached' })
    await page.waitForSelector(tid('su-fee'))
    await page.context().close()
    step('开店注册: a rate that could not be read is not the one read before; 重试 reads it')
  })
} finally {
  // the order made here is not for the kitchen
  const o = (await api(owner, 'GET', `/merchant/branches/${bid}/orders?scope=active`)).orders.find(x => x.customer_name === '周先生' && x.acceptance_status === 'pending')
  if (o) await api(owner, 'POST', `/merchant/orders/${o.id}/reject`, { expected_version: o.version, reason: 'e2e' }).catch(e => console.log(e.message))
}

if (failed.length) { console.log(`\n${failed.length} of ${parts} parts failed: ${failed.join(', ')}`); await browser.close(); process.exit(1) }
if (errors.length) { console.log([...new Set(errors)].join('\n')); await browser.close(); process.exit(1) }
console.log(`\nall ${parts} parts passed`)
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
