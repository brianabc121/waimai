// 配送途中换骑手 in a real browser (docs/RIDER_SWAP_DESIGN.md, first batch):
// rider1 takes a cash order out and his vehicle breaks down on the way; he
// says so on his phone (车坏了, where, the food fine) and is out of the
// queue; the dispatch desk's red bar names him, opens 换骑手, rider2 at the
// store is sent to meet him with the order's change going with the bag and
// the customer told; the customer's order page says 正在换骑手 and who
// comes; rider1's card says who comes and what to give; rider2's phone has
// 去接手 with the bag: wrong digits refused and emptied, the right ones make
// it his; the desk marks it taken over, rider1's card says handed over and
// 车修好了 puts him back; rider2 delivers, the cash in his name; the work
// summary counts 接手 and 交接出去. Second batch: the food of another order
// spilled, the store makes it again (rider1 throws his portion away), the
// kitchen packs it again marked, rider2 takes it from the store; today's
// deliveries, 换过骑手, list both.
// Usage: BASE_URL=http://localhost:8080 node e2e/rider_swap.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user) {
  await page.goto(BASE + (/^rider/.test(user) ? '/login?next=/work' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
// the API from inside a page, its session; a refusal comes back as { error }
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e',
    'Idempotency-Key': 'e2e-' + Math.random().toString(36).slice(2) }, body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  return r.ok ? out : { error: out?.error ?? out, status: r.status }
}, [method, path, body])

// ---- riders on duty at the store, nothing left on the road from other scripts ----
const STORE = [14.5547, 121.0244]
const riders = {}
for (const r of ['rider1', 'rider2']) {
  riders[r] = await open({ width: 390, height: 844 })
  await login(riders[r], r)
  for (const x of (await api(riders[r], 'GET', '/rider/tasks')).tasks ?? []) {
    if (x.delivery?.status !== 'picked_up' && x.delivery?.status !== 'arrived') continue
    const due = x.payment_status === 'unpaid' ? x.due : 0
    await api(riders[r], 'POST', `/rider/tasks/${x.delivery.id}/deliver`, { collected_amount: due, expect_due: due })
  }
  await api(riders[r], 'POST', '/rider/trouble/fixed', {})
  await api(riders[r], 'POST', '/rider/duty', { on_duty: false })
  await api(riders[r], 'POST', '/rider/duty', { on_duty: true })
  await api(riders[r], 'POST', '/rider/locations', { points: [{ lat: STORE[0] + 0.0003, lng: STORE[1], accuracy: 8, at: new Date().toISOString() }] })
}
const r1 = await api(riders.rider1, 'GET', '/auth/me')
const r2 = await api(riders.rider2, 'GET', '/auth/me')

// ---- the customer orders a bottle of water, paid at the door ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("瓶装水") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '换骑手' })
await cust.waitForSelector('.totals')
await cust.click('.bottombar .btn.primary')
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
const status = async text => cust.waitForFunction(t => document.querySelector('[data-testid=status]')?.textContent?.includes(t), text, { timeout: 15000 })

// ---- the desk takes it, packs it, the ticket checked, rider1 takes it out ----
const desk = await open({ width: 1600, height: 950 })
await login(desk, 'owner1')
const bid = String((await api(desk, 'GET', '/auth/me')).roles[0].branch_id)
const board0 = await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)
const checkWas = !!board0.handoff_check
await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/settings`, { handoff_check: true })
const find = async no => (await api(desk, 'GET', `/merchant/branches/${bid}/orders`)).orders.find(x => x.public_no === no)
let o = await find(orderNo)
expect(o, `the desk sees ${orderNo}`)
await api(desk, 'POST', `/merchant/orders/${o.id}/accept`, {})
o = await find(orderNo)
await api(desk, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
const assigned = await api(desk, 'POST', `/merchant/orders/${o.id}/assign-rider`, { rider_id: r1.id })
expect(!assigned.error, `assigned to rider1: ${JSON.stringify(assigned.error)}`)
const taskOf = async (page, no) => (await api(page, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === no)
const t1 = await taskOf(riders.rider1, orderNo)
const tail = o.order_no.slice(-3)
expect((await api(riders.rider1, 'POST', `/rider/tasks/${t1.delivery.id}/check`, { digits: tail })).ok, 'the ticket checks')
expect(!(await api(riders.rider1, 'POST', `/rider/tasks/${t1.delivery.id}/pickup`, {})).error, 'picked up')
await status('配送中')
const due = (await find(orderNo)).due
step(`${orderNo} is on its way with ${r1.display_name}, ₱${due / 100} at the door`)

// ---- the vehicle breaks down: rider1 says so on his phone (§4.1) ----
const rider1 = riders.rider1
await rider1.goto(BASE + '/work')
await rider1.click(tid('rider-trouble-open'))
const sheet = rider1.locator(tid('trouble-sheet'))
await sheet.waitFor()
await sheet.locator('button[data-kind=vehicle]').click()
await sheet.locator('button[data-food=ok]').click()
// no position on this phone: the place is written
await sheet.locator(tid('trouble-pos')).filter({ hasText: '定位不到' }).waitFor()
expect(await sheet.locator(tid('trouble-send')).isDisabled(), 'nothing to send without where')
await sheet.locator('input[name=place_note]').fill('Ayala 大道 7-Eleven 门口')
await rider1.screenshot({ path: `${SHOTS}/jj-01-rider-report.png` })
await sheet.locator(tid('trouble-send')).click()
const card1 = rider1.locator(tid('rider-trouble'))
await card1.and(rider1.locator('[data-status=open]')).waitFor()
await card1.locator(tid('rider-trouble-told')).waitFor()
// the server says it once: told again, the same one
const again = await api(rider1, 'POST', '/rider/trouble', { kind: 'vehicle', place_note: 'x' })
expect(again.id && again.status === 'open', `told again: ${JSON.stringify(again)}`)
step('rider1 says his vehicle broke down, where, and is out of the queue')

// ---- the desk: the red bar, 换骑手, rider2 sent with the change going with the bag (§4.2, §4.3) ----
await desk.goto(BASE + '/merchant/dispatch')
const alarm = desk.locator(`${tid('trouble-alarm')}[data-rider="${r1.display_name}"]`)
await alarm.waitFor()
const group = desk.locator(`[data-group="${r1.display_name}"]`)
await group.locator(tid('dp-trouble')).waitFor()
await desk.screenshot({ path: `${SHOTS}/jj-02-desk-alarm.png` })
// the queue says so too
const q = (await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)).riders?.find(x => x.id === r1.id)
expect(q && q.state === 'trouble', `rider1 out of the queue: ${q?.state}`)
await alarm.locator(tid('trouble-alarm-go')).click()
const sw = desk.locator(tid('swap-sheet'))
await sw.waitFor()
await sw.locator(`${tid('swap-order')}[data-order="${orderNo}"]`).waitFor()
await sw.locator(`label[data-rider="${r2.display_name}"]`).click()
await sw.locator(tid('swap-meet-note')).fill('7-Eleven 门口')
await desk.screenshot({ path: `${SHOTS}/jj-03-swap-sheet.png` })
await sw.locator(tid('swap-go')).click()
await sw.waitFor({ state: 'detached' })
const row = desk.locator(`[data-order="${orderNo}"]`).filter({ has: desk.locator(tid('dp-swap-wait')) })
await row.first().waitFor()
await alarm.waitFor({ state: 'detached' })
step(`${r2.display_name} sent from the store to meet him, the red bar gone`)

// ---- the customer is told: who comes and when (§4.6) ----
await status('正在换骑手')
await cust.locator(tid('swap-line')).filter({ hasText: r2.display_name }).waitFor()
await cust.locator(tid('swap-line')).filter({ hasText: '车坏了' }).waitFor()
await cust.screenshot({ path: `${SHOTS}/jj-04-customer.png` })
// rider1's card: who comes, the bag to give
await rider1.reload()
await card1.locator(`${tid('rider-trouble-coming')}[data-rider="${r2.display_name}"]`).waitFor()
await card1.locator(`${tid('rider-trouble-bag')}[data-order="${orderNo}"]`).waitFor()
step('the customer reads why and who comes; rider1 sees who comes and what to give')

// ---- rider2 takes the bag over: the last 3 digits (§4.4) ----
const rider2 = riders.rider2
await rider2.goto(BASE + '/work')
// (a card from an earlier breakdown stays a few minutes after it is over)
const take = rider2.locator(`${tid('rider-takeover')}[data-from="${r1.display_name}"]`)
  .filter({ has: rider2.locator(`${tid('rider-takeover-bag')}[data-order="${orderNo}"]`) })
await take.waitFor()
const bag = take.locator(`${tid('rider-takeover-bag')}[data-order="${orderNo}"]`)
await bag.waitFor()
await rider2.screenshot({ path: `${SHOTS}/jj-05-new-rider.png` })
const wrong = tail === '000' ? '111' : '000'
await bag.locator(tid('hc-input')).fill(wrong)
await bag.locator(tid('rider-takeover-msg')).waitFor()
expect((await bag.getAttribute('data-status')) === 'going', 'wrong digits take nothing over')
expect((await bag.locator(tid('hc-input')).inputValue()) === '', 'the boxes emptied for another try')
// the change, when there is one, is ticked as taken
if (await bag.locator(tid('rider-takeover-float')).count()) await bag.locator(tid('rider-takeover-float')).check()
await bag.locator(tid('hc-input')).fill(tail)
await bag.locator(tid('rider-takeover-done')).waitFor()
await take.locator(tid('rider-takeover-all')).waitFor()
await rider2.screenshot({ path: `${SHOTS}/jj-06-taken-over.png` })
step(`wrong digits refused, the right ones make ${orderNo} ${r2.display_name}'s`)

// ---- the desk and rider1 see it handed over; 车修好了 ----
await desk.locator(`[data-group="${r2.display_name}"]`).waitFor()
await desk.locator(`[data-order="${orderNo}"]`).filter({ has: desk.locator(tid('dp-swap-taken')) }).first().waitFor()
await cust.locator(tid('swap-taken')).filter({ hasText: r2.display_name }).waitFor()
await rider1.reload()
await card1.and(rider1.locator('[data-status=done]')).waitFor()
await card1.locator(tid('rider-trouble-handed')).filter({ hasText: orderNo }).waitFor()
await rider1.screenshot({ path: `${SHOTS}/jj-07-handed.png` })
await card1.locator(tid('rider-trouble-fixed')).click()
await card1.waitFor({ state: 'detached' })
step('the desk marks it taken over, rider1 handed over and back in the queue once fixed')

// ---- rider2 delivers: the cash in his name (JJ2); the work summary (Q12) ----
const t2 = await taskOf(rider2, orderNo)
expect(t2 && t2.delivery.status === 'picked_up', `rider2 carries it: ${JSON.stringify(t2?.delivery)}`)
const got = await api(rider2, 'POST', `/rider/tasks/${t2.delivery.id}/deliver`, { collected_amount: due, expect_due: due })
expect(!got.error, `delivered: ${JSON.stringify(got.error)}`)
await status('已送达')
const day = new Date(Date.now() + 8 * 3600e3).toISOString().slice(0, 10)
const rep = await api(desk, 'GET', `/merchant/branches/${bid}/reports/riders?from=${day}&to=${day}`)
const l1 = rep.riders?.find(x => x.id === r1.id), l2 = rep.riders?.find(x => x.id === r2.id)
expect(l1?.handed_out >= 1 && l2?.took_over >= 1, `work summary: ${JSON.stringify([l1, l2])}`)
const held = (await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)).riders?.find(x => x.id === r2.id)
expect(held && held.cash_taken >= due, `the cash in rider2's name: ${JSON.stringify(held)}`)
step(`${r2.display_name} delivers and holds the ₱${due / 100}; the work summary counts 接手 and 交接出去`)

// ---- second batch: the food spilled, the store makes it again (§4.9, JJ6) ----
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("瓶装水") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await cust.waitForSelector('.totals')
await cust.click('.bottombar .btn.primary')
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('order-no'))
const no2 = (await cust.locator(tid('order-no')).innerText()).trim()
expect(no2 && no2 !== orderNo, `a second order: ${no2}`)
let o2 = await find(no2)
await api(desk, 'POST', `/merchant/orders/${o2.id}/accept`, {})
o2 = await find(no2)
await api(desk, 'POST', `/kitchen/orders/${o2.id}/pack`, { bags: 1, manifest_version: o2.manifest_version })
expect(!(await api(desk, 'POST', `/merchant/orders/${o2.id}/assign-rider`, { rider_id: r1.id })).error, 'D assigned to rider1')
const d1 = await taskOf(rider1, no2)
expect((await api(rider1, 'POST', `/rider/tasks/${d1.delivery.id}/check`, { digits: o2.order_no.slice(-3) })).ok, 'D checks')
expect(!(await api(rider1, 'POST', `/rider/tasks/${d1.delivery.id}/pickup`, {})).error, 'D picked up')
const tr2 = await api(rider1, 'POST', '/rider/trouble', { kind: 'vehicle', food: 'damaged', place_note: 'EDSA 天桥下' })
expect(tr2.id && tr2.status === 'open', `rider1 breaks down again: ${JSON.stringify(tr2)}`)
await desk.goto(BASE + '/merchant/dispatch')
await alarm.waitFor()
await alarm.locator(tid('trouble-alarm-go')).click()
await sw.waitFor()
const so = sw.locator(`${tid('swap-order')}[data-order="${no2}"]`)
await so.waitFor()
// the food spilled: made again is what the sheet offers first
expect(await so.locator('button[data-mode=remake]').evaluate(b => b.classList.contains('on')), 'made again by default when the food spilled')
await so.locator(`${tid('swap-old')} input[data-old=toss]`).check()
await sw.locator(tid('swap-tell-remake')).waitFor()
await desk.screenshot({ path: `${SHOTS}/jj-08-remake-sheet.png` })
await sw.locator(tid('swap-go')).click()
await sw.waitFor({ state: 'detached' })
await alarm.waitFor({ state: 'detached' })
await desk.locator(`[data-order="${no2}"]`).filter({ has: desk.locator(tid('dp-remake')) }).first().waitFor()
step(`${no2} made again: no rider, back to the kitchen, the red bar gone`)
// the kitchen packs it again, marked; the customer is told; rider1's card says what he did with it
await desk.goto(BASE + '/kitchen')
await desk.click('[data-test=tab-pack]')
await desk.locator(`[data-k-order="${no2}"]`).locator(tid('k-remake')).waitFor()
await desk.screenshot({ path: `${SHOTS}/jj-09-kitchen-remake.png` })
await cust.locator(tid('swap-remake')).waitFor()
await cust.screenshot({ path: `${SHOTS}/jj-10-customer-remake.png` })
await rider1.reload()
await card1.locator(`${tid('rider-trouble-remake')}[data-old=toss]`).filter({ hasText: no2 }).waitFor()
await card1.locator(tid('rider-trouble-fixed')).click()
await card1.waitFor({ state: 'detached' })
step('the kitchen packs it again, the customer is told, rider1 threw his portion away')
// made, packed, out with rider2 from the store and delivered
o2 = await find(no2)
expect(o2.fulfillment_status === 'none' && !o2.delivery, `made again: ${JSON.stringify([o2.fulfillment_status, o2.delivery])}`)
await api(desk, 'POST', `/kitchen/orders/${o2.id}/pack`, { bags: 1, manifest_version: o2.manifest_version })
expect(!(await api(desk, 'POST', `/merchant/orders/${o2.id}/assign-rider`, { rider_id: r2.id })).error, 'D assigned to rider2')
const d2 = await taskOf(rider2, no2)
expect((await api(rider2, 'POST', `/rider/tasks/${d2.delivery.id}/check`, { digits: o2.order_no.slice(-3) })).ok, 'D checks again')
expect(!(await api(rider2, 'POST', `/rider/tasks/${d2.delivery.id}/pickup`, {})).error, 'D picked up again')
const due2 = (await find(no2)).due
expect(!(await api(rider2, 'POST', `/rider/tasks/${d2.delivery.id}/deliver`, { collected_amount: due2, expect_due: due2 })).error, 'D delivered')
await status('已送达')
// today's deliveries: 换过骑手 lists both, each how
await desk.goto(BASE + '/merchant/dispatch')
await desk.click(tid('dp-delivered'))
const dl = desk.locator(tid('delivered-sheet'))
await dl.waitFor()
await dl.locator(tid('dl-swapped')).click()
await dl.locator(`${tid('dl-row')}[data-order="${no2}"]`).locator(tid('dl-swap')).waitFor()
await dl.locator(`${tid('dl-row')}[data-order="${orderNo}"]`).locator(tid('dl-swap')).waitFor()
await dl.locator(`${tid('dl-row')}[data-swapped=false]`).first().waitFor({ state: 'detached' }) // only orders that changed rider
await desk.screenshot({ path: `${SHOTS}/jj-11-delivered.png` })
step(`${no2} delivered by ${r2.display_name}; 今天已送达 · 换过骑手 lists both`)

await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/settings`, { handoff_check: checkWas })
expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('rider_swap: all good')
})().catch(e => { console.error(e); process.exit(1) })
