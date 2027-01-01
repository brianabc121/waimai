// 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md, first batch): the ticket
// of a delivery prints the order number under #23 with its last 3 digits big
// in a box; printing it is recorded and the rider's "not printed" warning
// goes. At the counter the rider's phone hides the full number and holds
// "开始送餐" until the 3 digits are typed: wrong ones say so, another rider's
// bag is named with its rider, the right ones let the order go. On the list
// one box checks whichever bag is typed and "开始送餐" takes the checked ones.
// Without signal the phone checks the digits itself and the pickup waits to
// be sent, checked again on the server. The dispatch desk turns it off (with
// a question) and on again. The desk (second batch) marks the bags checked,
// not printed and stopped; "交给骑手" and "派单并出发" ask the staff for every
// bag's digits in a sheet, row by row, and the order's log says so.
// Usage: BASE_URL=http://localhost:8080 node e2e/handoff_check.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { checkSheet } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const uniq = String(Date.now()).slice(-7)

async function open(user, viewport) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_INTERNET_DISCONNECTED/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  await page.goto(BASE + (/^(rider|wang|kitchen)\d/.test(user) ? '/login?next=/work' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return page
}
const api = (page, method, path, body, headers = {}) => page.evaluate(async ([method, path, body, headers]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e', ...headers },
    body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(out)}`)
  return out
}, [method, path, body, headers])
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/hc-${name}.png`, fullPage: true })

// ---- two riders on duty at the store ----
const STORE = [14.5547, 121.0244]
const riders = {}
for (const r of ['rider1', 'rider2']) {
  riders[r] = await open(r, { width: 390, height: 844 })
  await api(riders[r], 'POST', '/rider/duty', { on_duty: true })
  await api(riders[r], 'POST', '/rider/locations', { points: [{ lat: STORE[0] + 0.0003, lng: STORE[1], accuracy: 8, at: new Date().toISOString() }] })
}
const rider = riders.rider1

const desk = await open('owner1', { width: 1280, height: 900 })
const bid = String((await api(desk, 'GET', '/auth/me')).roles[0].branch_id)
// on by default (Q11); a run that stopped half way may have left it off
await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/settings`, { handoff_check: true })
const water = (await api(desk, 'GET', `/merchant/branches/${bid}/menu`)).categories.flatMap(c => c.items).find(i => i.name === '瓶装水')
const place = async (n) => (await api(desk, 'POST', `/merchant/branches/${bid}/staff-orders`, {
  member: { phone: `+63919${uniq}`, source: 'wechat', name: `E2E 核对 ${n}`, address_line: `Tower ${uniq}, 6750 Ayala Ave`, address_unit: `${n}F`, lat: 14.5551, lng: 121.0248 },
  service_type: 'delivery', items: [{ item_id: water.id, qty: 1 }], accept: true,
}, { 'Idempotency-Key': `hc-${uniq}-${n}` })).order
const tail = (o) => o.order_no.slice(-3)
const board = await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)
expect(board.handoff_check === true, 'the dispatch desk says the store checks')
const riderId = (u) => board.riders.find(r => r.username === u).id
const assign = (o, u) => api(desk, 'POST', `/merchant/branches/${bid}/dispatch/assign`,
  { rider_id: riderId(u), orders: [{ id: o.id, was: 0 }] }, { 'Idempotency-Key': `hc-${uniq}-as-${o.id}` })

// ---- four packed orders whose last 3 digits all differ: A, B, D for rider1, C for rider2 ----
const made = []
for (let n = 1; made.length < 4; n++) {
  const o = await place(n)
  if (!made.some(x => tail(x) === tail(o))) made.push(o)
}
const [A, B, C, D] = made
for (const o of made) await api(desk, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
for (const o of [A, B, D]) await assign(o, 'rider1')
await assign(C, 'rider2')
const ends = made.map(tail)
let wrong = '000'
for (let i = 0; ends.includes(wrong); i++) wrong = String(i).padStart(3, '0')
step(`${made.map(o => `${o.public_no} …${tail(o)}`).join(', ')} packed; A, B, D to rider1, C to rider2`)

// ---- the ticket: the order number under #23, the last 3 digits big in a box ----
await desk.goto(`${BASE}/ticket/${A.id}`)
const block = desk.locator(tid('ticket-check')).first()
await block.waitFor()
expect((await desk.locator(tid('ticket-check-tail')).first().innerText()).trim() === tail(A), 'the big digits are the last 3')
const seqBox = await desk.locator(tid('ticket-seq')).boundingBox(), blockBox = await block.boundingBox()
expect(blockBox.y > seqBox.y, 'the number is under #23')
const sizes = await block.evaluate(el => [el.querySelector('.tk-hc-n span'), el.querySelector('.tk-hc-t')].map(x => parseFloat(getComputedStyle(x).fontSize)))
expect(sizes[1] >= sizes[0] * 1.5, `the last 3 digits are big: ${sizes}`)
expect(await desk.locator(tid('ticket-order-no')).count() === 0, 'the number is not printed twice')
await shot(desk, '01-ticket')
step(`A's ticket: the number under #23 with …${tail(A)} big in a box`)

// ---- rider1 at the counter: three bags to check, the full number hidden ----
await rider.goto(BASE + '/work')
const counter = rider.locator(tid('hc-counter'))
for (const o of [A, B, D]) await counter.locator(`[data-hc="${o.public_no}"]`).waitFor()
expect(!(await counter.locator(`[data-hc="${C.public_no}"]`).count()), "rider2's bag is not on rider1's list")
await shot(rider, '02-list')
// theirs at once, and nothing of the customer before the digits: not on the page, not in what the server sent
// (docs/RIDER_VERIFY_DESIGN.md §3)
const taskOf = async (o) => (await api(rider, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === o.public_no)
const hidden = JSON.stringify(await taskOf(A))
for (const secret of [`E2E 核对`, `Tower ${uniq}`, uniq, '14.5551', A.order_no]) expect(!hidden.includes(secret), `the phone is sent "${secret}" before the digits`)
expect(!(await rider.locator(`[data-delivery="${A.public_no}"]`).innerText()).includes('Tower'), 'the address on the card before the digits')
const early = await api(rider, 'GET', `/rider/chat/${A.id}`).then(r => r, e => ({ error: String(e) }))
expect(!early.can_send, `the rider can write before the digits: ${JSON.stringify(early)}`)
await rider.locator(`[data-delivery="${A.public_no}"] [data-act=open]`).click()
const card = rider.locator(tid('hc-task'))
await card.waitFor()
const masked = (await rider.locator(tid('order-id-masked')).innerText()).replace(/\D/g, '')
expect(masked === A.order_no.slice(0, 17), `the number without its last 3 digits: ${masked}`)
expect(!(await rider.locator(tid('order-id')).count()), 'the full number is not on the phone before the check')
await rider.locator(tid('rider-locked-card')).waitFor()
expect(!(await rider.locator('[data-act=call], [data-act=navigate], [data-act=arrive]').count()), 'nothing to call, drive to or arrive at before the digits')
await rider.locator(tid('hc-not-printed')).waitFor()
step('the phone hides the customer and the last 3 digits, and says no ticket was printed yet')

// printed: recorded, and the warning goes from the rider's phone
await desk.evaluate(() => window.dispatchEvent(new Event('beforeprint')))
await rider.locator(tid('hc-not-printed')).waitFor({ state: 'detached', timeout: 15000 })
expect(!!(await api(desk, 'GET', `/merchant/orders/${A.id}`)).ticket_printed_at, 'the order says its ticket was printed')
step('the ticket printed: recorded on the order, the warning gone from the phone')

const typeIn = (where, digits) => rider.locator(`${where} ${tid('hc-input')}`).fill(digits)
const said = rider.locator(tid('hc-msg'))
// wrong digits
await typeIn(tid('hc-task'), wrong)
await rider.locator(`${tid('hc-msg')}.bad`).waitFor()
expect(await rider.locator(tid('rider-locked-card')).count() === 1, 'still locked')
// rider2's bag
const name = (await api(desk, 'GET', `/merchant/orders/${C.id}`)).delivery.rider_name
await typeIn(tid('hc-task'), tail(C))
await rider.locator(`${tid('hc-msg')}.bad:has-text("${name}")`).waitFor()
await shot(rider, '03-other-rider')
expect(await rider.locator(tid('rider-locked-card')).count() === 1, 'still locked')
step(`…${wrong} is wrong; …${tail(C)} is ${C.public_no}, given to ${name}: "${(await said.innerText()).trim()}"`)
// the right ones
await typeIn(tid('hc-task'), tail(A))
await rider.locator('[data-act=arrive]').waitFor()
await rider.locator(tid('hc-left')).waitFor()
await rider.locator('[data-act=call]').waitFor()
expect((await rider.locator(tid('work-rider')).innerText()).includes(`Tower ${uniq}`), 'the address is there once the digits are right')
expect((await api(desk, 'GET', `/merchant/orders/${A.id}`)).fulfillment_status === 'out_for_delivery', 'the right digits are the departure')
await shot(rider, '04-checked')
expect((await rider.locator(tid('order-id')).innerText()).replace(/\D/g, '') === A.order_no, 'the full number once on the way')
step(`…${tail(A)} typed: on its way with nothing more to press, the customer and the full number shown`)

// ---- on the list: one box for whichever bag; the right digits take it out ----
await rider.click(tid('task-back'))
await counter.locator(`[data-hc="${B.public_no}"]`).waitFor()
expect(!(await counter.locator(`[data-hc="${A.public_no}"]`).count()), 'A has left the counter')
await typeIn(tid('hc-counter'), tail(B))
await rider.locator(`${tid('hc-msg')}.ok`).waitFor()
await counter.locator(`[data-hc="${B.public_no}"]`).waitFor({ state: 'detached' })
const bCard = rider.locator(`[data-delivery="${B.public_no}"][data-locked="0"]`)
await bCard.locator('[data-act=card-call]').waitFor()
await bCard.locator(tid('rider-card-customer')).waitFor()
await shot(rider, '05-list-checked')
expect((await api(desk, 'GET', `/merchant/orders/${B.id}`)).delivery.checked_at, 'B was checked before it left')
step(`…${tail(B)} typed on the list: ${B.public_no} checked and on its way`)

// ---- no signal: the phone checks the digits itself; the pickup waits ----
await rider.locator(`[data-delivery="${D.public_no}"] [data-act=open]`).click()
await card.waitFor()
await rider.context().setOffline(true)
await typeIn(tid('hc-task'), wrong)
await rider.locator(`${tid('hc-msg')}.bad:has-text("没信号")`).waitFor()
await typeIn(tid('hc-task'), tail(D))
await rider.locator(`${tid('hc-msg')}:has-text("没信号")`).waitFor()
await rider.locator(tid('ops-waiting')).waitFor()
// on its way for the phone, the customer's details once the server knows
await rider.locator(tid('rider-locked-card')).waitFor()
await shot(rider, '06-offline')
await rider.context().setOffline(false)
await rider.locator(tid('ops-waiting')).waitFor({ state: 'detached', timeout: 20000 })
await rider.locator('[data-act=call]').waitFor()
const d = await api(desk, 'GET', `/merchant/orders/${D.id}`)
expect(d.delivery?.status === 'picked_up' && !!d.delivery.checked_at, `D went out checked once back online: ${JSON.stringify(d.delivery)}`)
step(`no signal: …${tail(D)} checked on the phone, sent and checked again once back online, then the customer's details`)

// ---- the owner turns it off and on again in 进阶功能 ----
let E
try {
  await desk.goto(BASE + '/merchant/dispatch')
  // 调度设置 says whether it is on and links to its switch (docs/MERCHANT_FEATURES_DESIGN.md GJ21)
  await desk.locator(`${tid('dp-settings')} > summary`).click()
  await desk.locator(`${tid('dp-handoff-check')}[data-on=true]`).click()
  const row = desk.locator(`${tid('feature-row')}[data-feature=handoff_check]`)
  const sw = row.locator(tid('feature-switch'))
  await desk.locator(`${tid('feature-row')}[data-feature=handoff_check][data-on=true]`).waitFor()
  await sw.click()
  await desk.click(tid('feature-off-go'))
  await desk.locator(`${tid('feature-row')}[data-feature=handoff_check][data-on=false]`).waitFor()
  await shot(desk, '07-dispatch-off')
  // off: an order leaves as soon as it is given, everything on the phone (docs/RIDER_VERIFY_DESIGN.md §5)
  E = await place(9)
  await api(desk, 'POST', `/kitchen/orders/${E.id}/pack`, { bags: 1, manifest_version: E.manifest_version })
  await assign(E, 'rider1')
  await rider.click(tid('task-back'))
  await rider.locator(`[data-delivery="${E.public_no}"] [data-act=open]`).click()
  await rider.locator('[data-act=arrive]').waitFor()
  await rider.locator('[data-act=call]').waitFor()
  expect(!(await card.count()), 'nothing to type with the check off')
  expect((await api(desk, 'GET', `/merchant/orders/${E.id}`)).fulfillment_status === 'out_for_delivery', 'given is gone with the check off')
  expect((await rider.locator(tid('order-id')).innerText()).replace(/\D/g, '') === E.order_no, 'the full number with the check off')
  await sw.click()
  await desk.click(tid('feature-on-go'))
  await desk.locator(`${tid('feature-row')}[data-feature=handoff_check][data-on=true]`).waitFor()
  // on again, and taken back to the counter: the same order is locked and waits for its digits
  await api(desk, 'POST', `/merchant/orders/${E.id}/undo-handoff`, {})
  await rider.locator(tid('hc-task')).waitFor()
  await rider.locator(tid('rider-locked-card')).waitFor()
  expect(!(await rider.locator('[data-act=call]').count()), 'locked again at the counter')
  step('turned off in 进阶功能 from the dispatch settings: given is gone, no digits; on again and back at the counter, locked until they are typed')
} finally {
  await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/settings`, { handoff_check: true })
}

// ---- the desk (second batch): what it shows of the checks (§6.2, 图 05) ----
await desk.goto(BASE + '/merchant/dispatch')
const drow = (o, col = 'right') => desk.locator(`[data-order="${o.public_no}"][data-col=${col}]`)
// C: rider2 has not typed yet, no ticket printed, and rider1 held its bag for A a moment ago
await drow(C).locator(tid('dp-hc-todo')).waitFor()
await drow(C).locator(tid('dp-hc-no-ticket')).waitFor()
await drow(C).locator(tid('dp-hc-took')).waitFor()
await desk.locator(tid('dp-hc-alert')).first().waitFor()
const stoppedBtn = desk.locator(tid('dp-hc-stopped'))
const n0 = Number(await stoppedBtn.getAttribute('data-n'))
expect(n0 >= 1, `today's wrong bags stopped: ${n0}`)
await stoppedBtn.click()
await desk.locator(tid('dp-hc-li')).first().waitFor()
await shot(desk, '08-dispatch-checks')
step(`the desk: ${C.public_no} under rider2, 等待骑手验证 · 没打小票, rider1 held its bag and was stopped; 今天拦下拿错 ${n0} 次`)

// ---- 替骑手验证 at the desk: the bag's ticket first, row by row (§6.1) ----
await desk.goto(`${BASE}/merchant/orders?order=${C.id}`)
await desk.click(tid('handoff-rider'))
const sheet = desk.locator(tid('hc-sheet'))
await sheet.waitFor()
const crow = sheet.locator(`[data-hc-row="${C.id}"]`)
expect(await sheet.locator(tid('hc-sheet-go')).isDisabled(), 'nothing handed over before the digits')
// E's bag (rider1's, still at the counter) for C: said whose, nothing handed over
const other = tail(E) !== tail(C) ? tail(E) : wrong
await crow.locator(tid('hc-input')).fill(other)
await sheet.locator(`[data-hc-row="${C.id}"][data-state=bad]`).waitFor()
const told = (await crow.locator(tid('hc-row-msg')).innerText()).trim()
expect(told.length > 0, 'the row says why')
await shot(desk, '09-desk-wrong')
await crow.locator(tid('hc-input')).fill(tail(C))
await sheet.locator(`[data-hc-row="${C.id}"][data-state=ok]`).waitFor()
// the hand-over held on its way for a moment: the sheet does not close under it, by the mask or by 取消, and
// nothing says "cancelled" for a hand-over that then goes through (review R11 F17-5)
let letGo
const held = new Promise(r => { letGo = r })
await desk.route(`**/merchant/orders/${C.id}/handoff`, async route => { await held; await route.continue() })
await sheet.locator(tid('hc-sheet-go')).click()
await sheet.locator(`${tid('hc-sheet-cancel')}:disabled`).waitFor()
await desk.locator('.hcs-mask').click({ position: { x: 5, y: 5 } })
await desk.waitForTimeout(300)
expect(await sheet.isVisible(), 'the sheet stays while the hand-over is on its way')
letGo()
await sheet.waitFor({ state: 'detached' })
await desk.unroute(`**/merchant/orders/${C.id}/handoff`)
const c2 = await api(desk, 'GET', `/merchant/orders/${C.id}`)
expect(c2.fulfillment_status === 'out_for_delivery' && !!c2.delivery.checked_at, `C handed over checked: ${c2.fulfillment_status}`)
// the order's log: rider1 stopped with its bag, the desk's check (in the
// change-details popup's second tab, docs/ORDER_EDIT_POPUP_DESIGN.md §2.3)
await desk.click(tid('oe-open-place'))
await desk.click(tid('oe-tab-log'))
await desk.locator(`${tid('change-row')}[data-action="handoff.checked"] ${tid('change-row-check')}:has-text("${tail(C)}")`).waitFor()
await desk.locator(`${tid('change-row')}[data-action="handoff.check_wrong"]`).first().waitFor()
step(`替骑手验证 at the desk: …${other} said "${told}", …${tail(C)} handed ${C.public_no} over; its log says both`)

// ---- 派单并出发: every bag in one sheet ----
const two = []
for (let n = 21; two.length < 2; n++) {
  const o = await place(n)
  if (!two.some(x => tail(x) === tail(o))) two.push(o)
}
for (const o of two) await api(desk, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
await desk.goto(BASE + '/merchant/dispatch')
for (const o of two) await drow(o, 'mid').locator(`[data-pick="${o.public_no}"]`).check()
await desk.locator(tid('dp-rider')).selectOption(String(riderId('rider1')))
await desk.click(tid('dp-assign-go'))
await desk.locator(tid('hc-sheet')).waitFor()
await shot(desk, '10-assign-go')
await checkSheet(desk, two)
for (const o of two) await drow(o, 'right').waitFor()
for (const o of two) expect((await api(desk, 'GET', `/merchant/orders/${o.id}`)).fulfillment_status === 'out_for_delivery', `${o.public_no} out`)
const n1 = (await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)).stopped_today
expect(other === wrong || n1 > n0, `the desk's wrong bag counted too: ${n0} → ${n1}`)
step(`派单并出发: ${two.map(o => o.public_no).join(', ')} typed in one sheet and out with rider1`)

// ---- the kitchen's packing screen: 交给骑手 asks the same ----
const H = await place(31)
await api(desk, 'POST', `/kitchen/orders/${H.id}/pack`, { bags: 2, manifest_version: H.manifest_version })
await assign(H, 'rider2')
await desk.goto(BASE + '/kitchen')
await desk.click('[data-test=tab-out]')
await desk.locator(`[data-k-order="${H.public_no}"] ${tid('k-handoff')}`).click()
await desk.locator(`${tid('hc-sheet')} [data-hc-row="${H.id}"]:has-text("2")`).waitFor()
await shot(desk, '11-kitchen')
await checkSheet(desk, [H])
await desk.locator(`[data-k-order="${H.public_no}"]`).waitFor({ state: 'detached' })
expect((await api(desk, 'GET', `/merchant/orders/${H.id}`)).fulfillment_status === 'out_for_delivery', `${H.public_no} handed over from the kitchen`)
step(`the kitchen's 交给骑手: ${H.public_no} (2 bags) typed and handed to rider2`)

for (const r of Object.values(riders)) await api(r, 'POST', '/rider/duty', { on_duty: false }).catch(() => {})
if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
console.log('handoff check e2e passed')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
