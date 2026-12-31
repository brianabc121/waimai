// A delivery that does not reach the customer, in a real browser
// (docs/DELIVERY_FAIL_DESIGN.md, first batch): the rider who cannot reach
// the customer waits at the door first and cannot report it before the wait
// is over, the customer's order page says the rider is at the door; a
// refusal needs a photo of the door; the rider brings it back; the customer
// reads why, is not told the order is closed, and says they are in now; the
// dispatch desk's yellow card shows why, who, the photo and the customer's
// ask; the store's minutes are set on the desk; the store closes it in the
// dialog (the customer's side, nothing paid; the bottle that came back on a
// waste of 送失败带回); the customer's next order
// carries "30 天 1 次送失败" on the orders page; a store order paid by GCash
// closed keeping the delivery fee: the rest to give back, the takings the fee;
// an outside courier brings one back (送失败带回: what it paid back to it), and
// it goes with another courier from the yellow card.
// Usage: BASE_URL=http://localhost:8080 node e2e/delivery_fail.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
const amt = v => (v / 100).toFixed(2).replace(/\.00$/, '')
let answer = ''   // what a prompt() is answered with

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept(answer))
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
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e' },
    body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  return r.ok ? out : { error: out?.error ?? out, status: r.status }
}, [method, path, body])

// ---- the customer orders a bottle of water and pays the rider ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("瓶装水") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '送不到' })
await cust.waitForSelector('.totals')
await cust.click('.bottombar .btn.primary')
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
const status = async text => cust.waitForFunction(t => document.querySelector('[data-testid=status]')?.textContent?.includes(t), text, { timeout: 10000 })

// ---- the desk takes it, packs it and gives it to rider1, who takes it out ----
const desk = await open({ width: 1600, height: 950 })
await login(desk, 'owner1')
const bid = String((await api(desk, 'GET', '/auth/me')).roles[0].branch_id)
const find = async no => (await api(desk, 'GET', `/merchant/branches/${bid}/orders`)).orders.find(x => x.public_no === no)
let o = await find(orderNo)
expect(o, `the desk sees ${orderNo}`)
await api(desk, 'POST', `/merchant/orders/${o.id}/accept`, {})
o = await find(orderNo)
await api(desk, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
const rider = await open({ width: 390, height: 844 })
await login(rider, 'rider1')
const riderId = (await api(rider, 'GET', '/auth/me')).id
const assigned = await api(desk, 'POST', `/merchant/orders/${o.id}/assign-rider`, { rider_id: riderId })
expect(!assigned.error, `assigned to rider1: ${JSON.stringify(assigned.error)}`)
const taskId = (await api(rider, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === orderNo).delivery.id
const checked = await api(rider, 'POST', `/rider/tasks/${taskId}/check`, { digits: o.order_no.slice(-3) })
expect(checked.ok, `the ticket checks: ${JSON.stringify(checked)}`)
expect(!(await api(rider, 'POST', `/rider/tasks/${taskId}/pickup`, {})).error, 'picked up')
await status('配送中')
step(`${orderNo} is on its way with rider1`)

// ---- cannot reach the customer: wait at the door first (§4.1, Q1) ----
await rider.goto(BASE + '/work')
const task = rider.locator(`[data-delivery="${orderNo}"]`)
await task.waitFor()
await task.locator('[data-act=open]').click()
await rider.click('[data-act=problem]')
await rider.click(`${tid('problem-sheet')} button[data-code=unreachable]`)
await rider.locator(tid('wait-hint')).filter({ hasText: '10 分钟' }).waitFor()
expect(!(await rider.locator('[data-act=submit-problem]').count()), 'no report before the wait starts')
await rider.click('[data-act=start-wait]')
const waitCard = rider.locator(tid('rider-wait'))
await waitCard.waitFor()
await waitCard.locator(tid('rider-wait-left')).filter({ hasText: '还要等 9:' }).waitFor()
expect(await waitCard.locator('[data-act=wait-report]').isDisabled(), 'reporting waits for the end of the wait')
// the server says so too, with the time left
const early = await api(rider, 'POST', `/rider/tasks/${taskId}/fail`, { code: 'unreachable' })
expect(early.error?.code === 'WAIT_NOT_OVER' && early.error.details?.left > 500, `refused before the wait is over: ${JSON.stringify(early)}`)
// two calls, counted for the store
await api(rider, 'POST', `/rider/tasks/${taskId}/contact`, { kind: 'call' })
await api(rider, 'POST', `/rider/tasks/${taskId}/contact`, { kind: 'call' })
await waitCard.locator(tid('rider-wait-counts')).filter({ hasText: '打了 2 次电话' }).waitFor()
await rider.screenshot({ path: `${SHOTS}/sb-01-rider-wait.png` })
// the customer reads that the rider is at the door, until when
await status('骑手在门口等你')
await cust.locator(tid('state-hint')).filter({ hasText: '联系不上你，会等到' }).waitFor()
await cust.locator(`${tid('act-rider')}:has-text("打给骑手")`).waitFor()
await cust.screenshot({ path: `${SHOTS}/sb-02-customer-wait.png` })
step('cannot reach them: the rider waits 10 minutes at the door, the report waits too, the customer is told')

// ---- the customer comes to the door and refuses it: a photo, no wait (Q3) ----
await rider.click('[data-act=problem]')
await rider.click(`${tid('problem-sheet')} button[data-code=refused]`)
await rider.locator(tid('fail-photo')).waitFor()
expect(await rider.locator('[data-act=submit-problem]').isDisabled(), 'a refusal without a photo cannot be reported')
const photo = await desk.screenshot({ type: 'jpeg', quality: 60, clip: { x: 0, y: 0, width: 400, height: 300 } })
await rider.setInputFiles('input[name=fail-proof]', { name: 'door.jpg', mimeType: 'image/jpeg', buffer: photo })
await rider.locator(tid('fail-photo-done')).waitFor()
await rider.fill(`${tid('problem-sheet')} textarea`, '说没点过')
await rider.click('[data-act=submit-problem]')
const back = rider.locator(`[data-back="${orderNo}"]`)
await back.waitFor()
await back.filter({ hasText: '带回店里' }).waitFor()
await rider.screenshot({ path: `${SHOTS}/sb-03-rider-back.png` })
step('refused: reported with a photo of the door, and the task says to bring it back')

// ---- the customer: why, not closed, "I'm in" (§4.2, Q4, Q5) ----
await status('没能送到')
await cust.locator(tid('state-hint')).filter({ hasText: '订单被拒收' }).waitFor()
await cust.locator(tid('state-hint')).filter({ hasText: '门店会联系你安排再送' }).waitFor()
expect(!(await cust.locator(tid('state-hint')).innerText()).includes('关闭'), 'a failed delivery is not said to be closed')
await cust.locator('.steps li.bad:has-text("配送异常")').waitFor()
await cust.locator(tid('act-fail-edit')).waitFor()
await cust.click(tid('act-redeliver'))
await cust.locator(tid('fail-asked')).waitFor()
expect(await cust.locator(tid('act-redeliver')).isDisabled(), 'asked once: the button waits 10 minutes')
await cust.screenshot({ path: `${SHOTS}/sb-04-customer-failed.png` })
step('the customer reads why, the steps stop at 配送异常, and says they are in now')

// ---- the dispatch desk: the yellow card says it all (§4.3) ----
await desk.goto(BASE + '/merchant/dispatch')
const row = desk.locator(`[data-col=mid][data-order="${orderNo}"]`)
await row.waitFor()
const info = row.locator(tid('fail-info'))
await info.filter({ hasText: '顾客拒收' }).waitFor()
await info.filter({ hasText: '说没点过' }).waitFor()
await info.locator(tid('fail-wait')).filter({ hasText: '打了 2 次电话' }).waitFor()
await info.locator(tid('fail-photo')).waitFor()
await info.locator(tid('fail-asked')).waitFor()
const img = await desk.request.get(BASE + await info.locator(tid('fail-photo')).getAttribute('href'))
expect(img.ok() && img.headers()['content-type'] === 'image/jpeg', 'the store opens the door photo')
await desk.screenshot({ path: `${SHOTS}/sb-05-dispatch-card.png` })
step('the dispatch desk shows why, the rider\'s words, the calls, the door photo and the customer\'s ask')

// ---- the store's minutes, in 调度设置 (§6) ----
await desk.click(`${tid('dp-settings')} summary`)
answer = '12'
await desk.click(tid('dp-fail-wait'))
await desk.locator(tid('dp-fail-wait')).filter({ hasText: '12 分钟' }).waitFor()
answer = '20'
await desk.click(tid('dp-fail-remind'))
await desk.locator(tid('dp-fail-remind')).filter({ hasText: '20 分钟' }).waitFor()
answer = ''
expect((await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/settings`, { fail_wait: 2 })).status === 422, 'under 3 minutes is refused')
await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/settings`, { fail_wait: 10, fail_remind: 15 })
step('the wait at the door and the reminder are set on the desk')

// ---- closed in the dialog (§4.4, mockup 04): the rider's reason, the customer's
// side; paid at the door, nothing was paid, so nothing is kept or given back ----
const failedId = (await find(orderNo)).id
await row.locator(tid('dp-close-failed')).click()
const sheet = desk.locator(tid('fail-close'))
await sheet.waitFor()
await sheet.locator(`${tid('fc-code')}[data-code=refused].on`).waitFor()
await sheet.locator(`${tid('fc-fault')}[data-fault=customer].on`).waitFor()
await sheet.locator(tid('fc-unpaid')).filter({ hasText: '顾客没付钱' }).waitFor()
expect(!(await sheet.locator(tid('fc-kept')).count()), 'nothing paid: nothing to keep')
await sheet.locator(`${tid('fc-code')}[data-code=other]`).click()
expect(await sheet.locator(tid('fc-go')).isDisabled(), '其他 needs words and whose side')
await sheet.locator(`${tid('fc-code')}[data-code=refused]`).click()
// what came back (docs/FAIL_WASTE_STATS_DESIGN.md §3.1, mockup 01): the
// bottle is written off by default; put back and taken back out again
const bottle = sheet.locator(`${tid('fc-good')}[data-item="瓶装水"]`)
await bottle.locator(tid('fc-good-waste')).filter({ hasText: '1' }).waitFor()
await bottle.locator(tid('fc-more')).click()
await bottle.locator(tid('fc-good-back')).filter({ hasText: '1' }).waitFor()
await bottle.locator(tid('fc-good-waste')).filter({ hasText: '0' }).waitFor()
expect(await bottle.locator(tid('fc-more')).isDisabled(), 'no more back than came back')
await bottle.locator(tid('fc-less')).click()
await sheet.locator(tid('fc-doc-note')).filter({ hasText: orderNo }).waitFor()
await desk.screenshot({ path: `${SHOTS}/sb-07-close-dialog.png` })
// the order changed meanwhile: said, read again, and the next press goes out
// with the order as it is (it kept the old one: refused every time)
const closeAsk = u => /\/merchant\/orders\/\d+\/close-failed$/.test(u.pathname)
let turned = 0
const changed = r => r.request().method() === 'POST' && !turned++
  ? r.fulfill({ status: 409, json: { error: { code: 'VERSION_CONFLICT', message: 'the order changed, reload and retry' } } }) : r.fallback()
await desk.route(closeAsk, changed)
const reread = desk.waitForResponse(r => r.request().method() === 'GET' && /\/merchant\/orders\/\d+$/.test(new URL(r.url()).pathname), { timeout: 10000 })
await sheet.locator(tid('fc-go')).click()
await reread
await sheet.locator(tid('fc-error')).filter({ hasText: '已刷新' }).waitFor()
await desk.unroute(closeAsk, changed)
await sheet.locator(`${tid('fc-go')}:enabled`).waitFor()
await sheet.locator(tid('fc-go')).click()
await sheet.waitFor({ state: 'detached' })
await row.waitFor({ state: 'detached' })
o = await api(desk, 'GET', `/merchant/orders/${failedId}`)
expect(o.acceptance_status === 'cancelled' && o.close_reason === 'fail_refused' && o.fail_fault === 'customer' && !o.fail_kept,
  `closed on the customer's side: ${o.acceptance_status} ${o.close_reason} ${o.fail_fault} ${o.fail_kept}`)
step('closed in the dialog: the rider\'s reason, the customer\'s side, nothing paid so nothing kept')
// the bottle came back on a waste of 送失败带回, tied to the order (§3.3)
const wastes = await api(desk, 'GET', `/merchant/branches/${bid}/stock/wastes`)
const fw = wastes.wastes.find(w => w.order?.no === orderNo)
expect(fw && fw.status === 'posted' && fw.reason.code === 'failed_delivery' && fw.order.code === 'refused' &&
  fw.goods?.[0]?.name === '瓶装水' && fw.goods[0].qty === 1, `the waste of ${orderNo}: ${JSON.stringify(fw)}`)
await desk.goto(BASE + '/merchant/stock/waste')
const wrow = desk.locator(`[data-doc="${fw.no}"]`)
await wrow.filter({ hasText: '送失败带回' }).locator(tid('waste-order')).filter({ hasText: orderNo }).waitFor()
await wrow.click()
await desk.locator(tid('waste-fail')).filter({ hasText: '顾客拒收' }).waitFor()
await desk.screenshot({ path: `${SHOTS}/sb-07b-waste-list.png` })
step(`the bottle came back on ${fw.no} (送失败带回, ${orderNo})`)

// ---- the customer's next order carries the failed one (§4.6, Q9) ----
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("瓶装水") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust)
await cust.waitForSelector('.totals')
await cust.click('.bottombar .btn.primary')
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('order-no'))
const next = (await cust.locator(tid('order-no')).innerText()).trim()
expect(!(await cust.locator(tid('fail-record')).count()), 'the customer never sees the tag')
await desk.goto(BASE + '/merchant/orders')
const tag = desk.locator(`.ord:has-text("${next}") ${tid('fail-record')}`)
await tag.filter({ hasText: '30 天 1 次送失败' }).waitFor()
await tag.locator('button').click()
await tag.locator(tid('fail-record-list')).filter({ hasText: orderNo }).filter({ hasText: '顾客拒收' }).filter({ hasText: '已关闭' }).waitFor()
await desk.screenshot({ path: `${SHOTS}/sb-06-fail-record.png` })
const n = await find(next)
await api(desk, 'POST', `/merchant/orders/${n.id}/reject`, { reason: 'e2e' })
step(`the next order ${next} is marked: 1 failed delivery in 30 days, the customer's side`)

// ---- paid by GCash in advance, the customer's side, keep the delivery fee
// (§4.4, SB3, SB4): the takings are what is kept, the rest is to give back ----
const menu = await api(desk, 'GET', `/merchant/branches/${bid}/menu`)
// the bottled water: nothing to cook, packed at once
const water = menu.categories.flatMap(c => c.items).find(i => /瓶装水/.test(i.name))
expect(water, 'the bottled water')
const opts = await api(desk, 'GET', `/merchant/branches/${bid}/pay-options`)
const channel = (opts?.channels ?? []).find(c => c.enabled !== false)
expect(channel, 'an online payment to pay in advance with')
const placed = await desk.evaluate(async ([bid, body]) => {
  const r = await fetch(`/api/v1/merchant/branches/${bid}/staff-orders`, { method: 'POST', body: JSON.stringify(body),
    headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e', 'Idempotency-Key': 'sb2-' + Date.now() } })
  return r.json()
}, [bid, { member: { phone: '+639171' + String(Date.now()).slice(-6), source: 'wechat', name: 'E2E 预付', address_line: 'Ayala Tower One',
  lat: 14.5547, lng: 121.0244, pin_source: 'staff' }, service_type: 'delivery', accept: true,
  items: [{ item_id: water.id, qty: 2 }], pay: { type: 'online', channel_id: channel.id } }])
let p = placed.order
expect(p?.payment_status === 'paid' && p.totals.delivery_fee > 0, `paid in advance with a delivery fee: ${JSON.stringify(placed).slice(0, 300)}`)
await api(desk, 'POST', `/kitchen/orders/${p.id}/pack`, { bags: 1, manifest_version: p.manifest_version })
expect(!(await api(desk, 'POST', `/merchant/orders/${p.id}/assign-rider`, { rider_id: riderId })).error, 'the prepaid one assigned')
const pTask = (await api(rider, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === p.public_no).delivery.id
await api(rider, 'POST', `/rider/tasks/${pTask}/check`, { digits: p.order_no.slice(-3) })
expect(!(await api(rider, 'POST', `/rider/tasks/${pTask}/pickup`, {})).error, 'the prepaid one picked up')
expect(!(await api(desk, 'POST', `/merchant/orders/${p.id}/staff-fail`, { code: 'address' })).error, 'the prepaid one failed')
const today = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
const recon0 = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${today}&to=${today}`)
await desk.goto(BASE + '/merchant/dispatch')
const pRow = desk.locator(`[data-col=mid][data-order="${p.public_no}"]`)
await pRow.locator(tid('dp-close-failed')).click()
const pSheet = desk.locator(tid('fail-close'))
await pSheet.locator(tid('fc-kept')).waitFor()
const fee = p.totals.delivery_fee, total = p.totals.total
await pSheet.locator('[data-preset=keep_fee]').click()
await pSheet.locator(tid('fc-takings')).filter({ hasText: amt(fee) }).waitFor()
await pSheet.locator(tid('fc-give-back')).filter({ hasText: amt(total - fee) }).waitFor()
await pSheet.locator(tid('fc-kept')).fill(amt(total + 100))
expect(await pSheet.locator(tid('fc-go')).isDisabled(), 'no more than was paid')
await pSheet.locator('[data-preset=keep_fee]').click()
await desk.screenshot({ path: `${SHOTS}/sb-08-close-kept.png` })
await pSheet.locator(tid('fc-go')).click()
await pSheet.waitFor({ state: 'detached' })
p = await api(desk, 'GET', `/merchant/orders/${p.id}`)
expect(p.acceptance_status === 'cancelled' && p.fail_kept === fee && p.overpaid_owed === total - fee && p.close_reason === 'fail_address',
  `kept the fee: ${p.acceptance_status} kept ${p.fail_kept} owed ${p.overpaid_owed} ${p.close_reason}`)
const recon1 = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${today}&to=${today}`)
expect(recon1.total - recon0.total === fee - total && recon1.fail_kept - recon0.fail_kept === fee,
  `the takings: ${recon0.total} → ${recon1.total}, kept ${recon0.fail_kept} → ${recon1.fail_kept}; ${total} paid becomes ${fee}`)
await desk.goto(BASE + '/merchant/reconcile')
await desk.locator(tid('rc-fail-kept')).filter({ hasText: '其中送失败扣下' }).waitFor()
step(`paid ${amt(total)} by ${channel.name}, closed keeping the delivery fee ${amt(fee)}: ${amt(total - fee)} to give back, takings ${amt(fee)}`)

// ---- an outside courier brings it back (§4.5, SB1): what it paid goes back to it, a failed delivery; then it
// goes with a courier straight from the yellow card (SB2), paid again as it leaves ----
const placed3 = await desk.evaluate(async ([bid, body]) => {
  const r = await fetch(`/api/v1/merchant/branches/${bid}/staff-orders`, { method: 'POST', body: JSON.stringify(body),
    headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e', 'Idempotency-Key': 'sb3-' + Date.now() } })
  return r.json()
}, [bid, { member: { phone: '+639172' + String(Date.now()).slice(-6), source: 'wechat', name: 'E2E 跑腿', address_line: 'Ayala Tower One',
  lat: 14.5547, lng: 121.0244, pin_source: 'staff' }, service_type: 'delivery', accept: true, items: [{ item_id: water.id, qty: 1 }] }])
let c = placed3.order
expect(c?.payment_status === 'unpaid', `cash on delivery: ${JSON.stringify(placed3).slice(0, 300)}`)
await api(desk, 'POST', `/kitchen/orders/${c.id}/pack`, { bags: 1, manifest_version: c.manifest_version })
c = await api(desk, 'GET', `/merchant/orders/${c.id}`)
const cDue = c.cash_due ?? c.due
c = await api(desk, 'POST', `/merchant/orders/${c.id}/courier`, { service: 'Lalamove', rider: 'Mark', fee: 9000, hand: true, due: cDue })
expect(!c.error && c.payment_status === 'paid', `with the courier, paid ${cDue}: ${JSON.stringify(c.error ?? c.payment_status)}`)
await desk.goto(BASE + '/merchant/dispatch')
const cRow = desk.locator(`[data-col=right][data-order="${c.public_no}"]`)
// on the road: delivered or brought back; "didn't come" is before the hand-over (docs/COURIER_PICKUP_DESIGN.md §3.3)
await cRow.locator(tid('dp-courier-done')).waitFor()
expect(!(await cRow.locator(tid('dp-courier-cancel')).count()), 'no "didn\'t come" once handed over')
await cRow.locator(tid('dp-courier-fail')).click()
const cSheet = desk.locator(tid('cf-sheet'))
await cSheet.locator(tid('cf-money')).filter({ hasText: amt(cDue) }).waitFor()
expect(await cSheet.locator(tid('cf-go')).isDisabled(), 'a reason first')
await cSheet.locator(`${tid('cf-code')}[data-code=unreachable]`).click()
expect((await cSheet.locator(tid('cf-fee')).inputValue()) === '90.00', 'the fee as typed when it left')
await desk.screenshot({ path: `${SHOTS}/sb-09-courier-back.png` })
// the board reads the order again before the answer is here, as on a slow
// connection: the sheet waits for it, closes and says so
const slowFail = /\/courier\/fail$/
await desk.route(slowFail, async r => {
  const res = await r.fetch()
  await desk.locator(`[data-col=mid][data-order="${c.public_no}"]`).waitFor()
  expect(await cSheet.isVisible(), 'the sheet stays until its answer is here')
  await r.fulfill({ response: res })
})
await cSheet.locator(tid('cf-go')).click()
await cSheet.waitFor({ state: 'detached' })
await desk.locator(tid('dp-toast')).filter({ hasText: c.public_no }).filter({ hasText: 'Lalamove' }).waitFor()
await desk.unroute(slowFail)
c = await api(desk, 'GET', `/merchant/orders/${c.id}`)
expect(c.fulfillment_status === 'delivery_failed' && c.payment_status === 'unpaid' && c.courier_fail?.code === 'unreachable' && c.courier_fail?.fee === 9000,
  `back with the courier: ${c.fulfillment_status} ${c.payment_status} ${JSON.stringify(c.courier_fail)}`)
const cMid = desk.locator(`[data-col=mid][data-order="${c.public_no}"]`)
await cMid.locator(tid('fail-courier')).filter({ hasText: 'Lalamove 跑腿带回' }).waitFor()
await cMid.locator(tid('fail-info')).filter({ hasText: '联系不上顾客' }).waitFor()
await desk.screenshot({ path: `${SHOTS}/sb-10-courier-failed-card.png` })
step(`${c.public_no}: Lalamove brought it back, the ${amt(cDue)} back to it, a failed delivery on the yellow card`)
await cMid.locator(tid('dp-fail-courier')).click()
const crSheet = desk.locator(tid('dp-courier-sheet'))
await crSheet.locator(tid('dp-courier-name')).fill('Move It')
await crSheet.locator(tid('dp-courier-hand')).click()
await crSheet.waitFor({ state: 'detached' })
// written down, then handed over: no fee typed, it hands over all that is due
const cHand = desk.locator(tid('courier-hand-sheet'))
await cHand.locator(tid('courier-hand-go')).click()
await cHand.waitFor({ state: 'detached' })
c = await api(desk, 'GET', `/merchant/orders/${c.id}`)
expect(c.fulfillment_status === 'out_for_delivery' && c.payment_status === 'paid' && !c.courier_fail,
  `with a courier again: ${c.fulfillment_status} ${c.payment_status}`)
c = await api(desk, 'POST', `/merchant/orders/${c.id}/courier/done`, {})
expect(c.fulfillment_status === 'delivered', `delivered by the courier: ${c.fulfillment_status}`)
step(`${c.public_no} went with another courier from the yellow card, paid as it left, delivered`)

// ---- 店铺统计 (docs/FAIL_WASTE_STATS_DESIGN.md §4) ----
await desk.goto(BASE + '/merchant/stock/report?v=waste')
await desk.locator(tid('rw-stats')).click()
await desk.waitForURL('**/merchant/stats?tab=waste')
await desk.locator(tid('nav-stats')).waitFor()
const fdRow = desk.locator(`${tid('stats-waste-reasons')} [data-reason=failed_delivery]`)
await fdRow.waitFor()
await fdRow.click()
await desk.locator(`${tid('stats-waste-docs')} [data-doc="${fw.no}"]`).filter({ hasText: orderNo }).waitFor()
const ws = await api(desk, 'GET', `/merchant/branches/${bid}/stats/waste?period=month`)
expect(ws.fail.n >= 1 && ws.fail.wasted >= 1 && ws.reasons.some(x => x.reason.code === 'failed_delivery'),
  `the waste statistics: ${JSON.stringify(ws.fail)}`)
await desk.locator(tid('stats-waste-chart')).locator('svg').waitFor()
await desk.screenshot({ path: `${SHOTS}/sb-11-stats-waste.png`, fullPage: true })
step(`店铺统计 · 报损: 送失败带回 ${ws.fail.n}, the row opens ${fw.no}`)
await desk.locator(tid('stats-tab-failed')).click()
const fRow = desk.locator(`${tid('stats-failed-rows')} tr[data-order="${orderNo}"]`)
await fRow.filter({ hasText: '关闭 · 顾客原因' }).filter({ hasText: fw.no }).waitFor()
await desk.locator(`${tid('stats-failed-rows')} tr[data-order="${c.public_no}"][data-result=delivered]`).waitFor()
await desk.locator(`${tid('stats-failed-who')} [data-who="Lalamove"]`).waitFor()
await desk.screenshot({ path: `${SHOTS}/sb-12-stats-failed.png`, fullPage: true })
step(`店铺统计 · 送失败: ${orderNo} closed with ${fw.no}, ${c.public_no} delivered in the end, Lalamove on the list`)
await fRow.locator(tid('stats-failed-waste')).click()
await desk.waitForURL('**/merchant/stock/waste?doc=*')
await desk.locator(tid('waste-fail')).filter({ hasText: '顾客拒收' }).waitFor()
step(`the waste number opens ${fw.no} on the waste page`)
const phone = await open({ width: 390, height: 844 })
await login(phone, 'owner1')
await phone.goto(BASE + '/merchant/stats?tab=failed')
await phone.locator(tid('stats-period')).waitFor()
await phone.locator(`${tid('stats-failed-rows')} tr[data-order="${orderNo}"]`).waitFor()
await phone.screenshot({ path: `${SHOTS}/sb-13-stats-phone.png` })
step('店铺统计 on a phone: the period in a list, a card for each one')

// 概况 (§4.4, TJ3): the takings are the takings page's for the same days
await desk.goto(BASE + '/merchant/stats')
await desk.locator(tid('stats-tab-overview')).waitFor()
const ov = await api(desk, 'GET', `/merchant/branches/${bid}/stats/overview?period=month`)
const rc = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${ov.period.from}&to=${ov.period.to}`)
expect(ov.money && ov.total === rc.total && ov.count === rc.count && ov.count > 0 && ov.fail_orders >= 1,
  `the overview is the takings page: ${ov.count}/${ov.total} vs ${rc.count}/${rc.total}, failed ${ov.fail_orders}`)
expect(ov.days.reduce((n, d) => n + d.amount, 0) === ov.total && ov.channels.reduce((n, d) => n + d.count, 0) === ov.count,
  'the days and the channels add up to the takings')
const digits = async id => (await desk.locator(tid(id)).innerText()).replace(/\D/g, '')
await desk.locator(tid('stats-total')).waitFor()
// ₱138 or ₱138.50: the digits shown
const shown = v => String(v % 100 ? v : v / 100)
expect(await digits('stats-total') === shown(ov.total) && await digits('stats-orders') === String(ov.count),
  `the tiles: ${await digits('stats-total')}, ${await digits('stats-orders')}`)
await desk.locator(tid('stats-overview-chart')).locator('svg').waitFor()
await desk.locator(`${tid('stats-overview-items')} [data-item]`).first().waitFor()
await desk.locator(`${tid('stats-overview-channels')} [data-channel]`).first().waitFor()
await desk.screenshot({ path: `${SHOTS}/sb-14-stats-overview.png`, fullPage: true })
step(`店铺统计 · 概况: ${amt(ov.total)} from ${ov.count} orders, as the takings page; ${ov.fail_orders} failed to deliver`)

// ---- the store paid the courier its fee in cash as it left (docs/COURIER_PICKUP_DESIGN.md §14.3, PS13, Q11 A):
// brought back, the courier keeps its fee unless it is lowered; lowered, it gives back the difference ----
const placed5 = await desk.evaluate(async ([bid, body]) => {
  const r = await fetch(`/api/v1/merchant/branches/${bid}/staff-orders`, { method: 'POST', body: JSON.stringify(body),
    headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e', 'Idempotency-Key': 'sb5-' + Date.now() } })
  return r.json()
}, [bid, { member: { phone: '+639173' + String(Date.now()).slice(-6), source: 'wechat', name: 'E2E 跑腿费', address_line: 'Ayala Tower One',
  lat: 14.5547, lng: 121.0244, pin_source: 'staff' }, service_type: 'delivery', accept: true, items: [{ item_id: water.id, qty: 1 }] }])
let k = placed5.order
expect(k?.payment_status === 'unpaid', `cash on delivery: ${JSON.stringify(placed5).slice(0, 300)}`)
await api(desk, 'POST', `/kitchen/orders/${k.id}/pack`, { bags: 1, manifest_version: k.manifest_version })
k = await api(desk, 'GET', `/merchant/orders/${k.id}`)
const kDue = k.cash_due ?? k.due
const kFee = Math.min(6000, Math.floor(kDue / 200) * 100)
const kDay = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
const reconK0 = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${kDay}&to=${kDay}`)
k = await api(desk, 'POST', `/merchant/orders/${k.id}/courier`, { service: 'Lalamove', rider: 'Nico', fee: kFee, fee_by: 'store_cash', hand: true,
  due: kDue, fee_cash: kFee })
expect(!k.error && k.payment_status === 'paid' && k.courier?.fee_cash === kFee, `handed, ${kFee} paid to the courier: ${JSON.stringify(k.error ?? k.courier)}`)
await desk.goto(BASE + '/merchant/dispatch')
const kRow = desk.locator(`[data-col=right][data-order="${k.public_no}"]`)
await kRow.locator(tid('dp-courier-fail')).click()
const kSheet = desk.locator(tid('cf-sheet'))
await kSheet.locator(tid('cf-fee-cash')).filter({ hasText: amt(kFee) }).waitFor()
// it keeps its fee: the store gives back all it paid in for the order
await kSheet.locator(tid('cf-settle')).filter({ hasText: '店里还给跑腿' }).filter({ hasText: amt(kDue) }).waitFor()
// lowered by 20.00: it gives that back, the store hands it 20.00 less
await kSheet.locator(tid('cf-fee')).fill(String((kFee - 2000) / 100))
await kSheet.locator(tid('cf-settle')).filter({ hasText: amt(kDue - 2000) }).waitFor()
await kSheet.locator(`${tid('cf-code')}[data-code=refused]`).click()
await desk.screenshot({ path: `${SHOTS}/sb-15-courier-fee-back.png` })
await kSheet.locator(tid('cf-go')).click()
await kSheet.waitFor({ state: 'detached' })
k = await api(desk, 'GET', `/merchant/orders/${k.id}`)
expect(k.fulfillment_status === 'delivery_failed' && k.payment_status === 'unpaid', `back: ${k.fulfillment_status} ${k.payment_status}`)
const reconK1 = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${kDay}&to=${kDay}`)
expect((reconK1.cash.courier_fee ?? 0) - (reconK0.cash.courier_fee ?? 0) === kFee - 2000 &&
  reconK1.cash.expected - reconK0.cash.expected === -(kFee - 2000),
  `the drawer: fees in cash ${reconK0.cash.courier_fee} → ${reconK1.cash.courier_fee}, expected ${reconK0.cash.expected} → ${reconK1.cash.expected}`)
step(`${k.public_no}: ${amt(kFee)} paid to the courier in cash, brought back with its fee lowered by 20: the drawer −${amt(kFee - 2000)} in all`)

expect(!errors.length, 'errors on the pages:\n' + errors.join('\n'))
await browser.close()
console.log('delivery fail: all checks passed')
})().catch(e => { console.error(e); process.exit(1) })
