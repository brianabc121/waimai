// The dispatch desk (docs/DISPATCH_DESIGN.md, first batch): delivery orders
// in three columns; an order still being made has no rider (§7.3); two packed
// orders go to the next rider in one tap, one push; over the most a trip
// holds only warns; "assign and hand over" sends one out at once and it is
// taken back while the rider is still at the store; a rider is taken off an
// order; the store reports a delivery failed for the rider and it comes back
// to the middle; an address changed after a rider has it is marked; on an
// iPad and a phone. Second batch: a rider back at the store, their orders
// confirmed at the desk and the cash they hold handed in with one tap; a paid
// order and one with cash to collect sent with outside couriers (the courier
// pays the store first, §26), two orders on the way of each other marked, and
// how busy the kitchen is.
// Usage: BASE_URL=http://localhost:8080 node e2e/dispatch.cjs   (needs seed data)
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
// every amount written in a text, in order ("₱1,614.00 ₱1,000.00" → [1614, 1000])
const amounts = (s) => (String(s).match(/\d[\d,]*(\.\d+)?/g) ?? []).map(x => Number(x.replace(/,/g, '')))

async function open(user, viewport) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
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

// ---- riders on duty at the store, rider1 before rider2 ----
const STORE = [14.5547, 121.0244]
const riders = {}
for (const r of ['rider1', 'rider2']) {
  riders[r] = await open(r, { width: 390, height: 844 })
  await api(riders[r], 'POST', '/rider/duty', { on_duty: false })
  await api(riders[r], 'POST', '/rider/duty', { on_duty: true })
  await api(riders[r], 'POST', '/rider/locations', { points: [{ lat: STORE[0] + 0.0003, lng: STORE[1], accuracy: 8, at: new Date().toISOString() }] })
  await riders[r].waitForTimeout(1100)   // rider2 comes on after rider1
}

// ---- orders: four bottles of water packed, a lemon tea still being made ----
const desk = await open('owner1', { width: 1680, height: 960 })
const bid = String((await api(desk, 'GET', '/auth/me')).roles[0].branch_id)
const menu = await api(desk, 'GET', `/merchant/branches/${bid}/menu`)
const items = menu.categories.flatMap(c => c.items)
const zone = menu.zones.find(z => z.name === '马卡蒂 CBD')
const water = items.find(i => i.name === '瓶装水'), tea = items.find(i => i.name === '冰柠檬茶')
const place = async (item, n) => (await api(desk, 'POST', `/merchant/branches/${bid}/staff-orders`, {
  member: { phone: `+63917${uniq}`, source: 'wechat', name: `E2E 调度 ${n}`, address_line: `Tower ${uniq}, 6750 Ayala Ave`, address_unit: `${n}F`, lat: 14.5551, lng: 121.0248 },
  service_type: 'delivery', zone_id: zone.id, items: [{ item_id: item.id, qty: 1 }], accept: true,
}, { 'Idempotency-Key': `dsp-${uniq}-${n}` })).order
const A = await place(water, 1), B = await place(water, 2), C = await place(water, 3), D = await place(tea, 4)
for (const o of [A, B, C]) await api(desk, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
step(`orders ${A.public_no} ${B.public_no} ${C.public_no} packed, ${D.public_no} still being made`)

// ---- the page, from the menu ----
await desk.goto(BASE + '/merchant/orders')
await desk.click(tid('nav-dlv'))
await desk.click(tid('nav-dispatch'))
await desk.waitForURL(u => u.pathname === '/merchant/dispatch')
const row = (o) => desk.locator(`[data-order="${o.public_no}"]`)
// with its rider: to check (yellow) or on the road (docs/RIDER_VERIFY_DESIGN.md §6)
const toCheck = (o) => desk.locator(`[data-col=right][data-wait="1"][data-order="${o.public_no}"]:has(${tid('dp-hc-todo')}:has-text("等待骑手验证"))`)
const onRoad = (o) => desk.locator(`[data-col=right][data-wait="0"][data-order="${o.public_no}"]`)
await row(D).waitFor()
expect(await row(D).getAttribute('data-col') === 'left', 'the lemon tea is still being made: left')
expect(!(await row(D).locator('input[type=checkbox]').count()), 'no rider for an order not packed: no checkbox on the left')
for (const o of [A, B, C]) {
  await row(o).waitFor()
  expect(await row(o).getAttribute('data-col') === 'mid', `${o.public_no} is packed: middle`)
}
// other scripts may have left riders on duty: whoever has waited longest is next
const board = await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)
const next = board.riders.find(r => r.next)
expect(next, 'someone is next in turn')
const queue = desk.locator(tid('dp-queue'))
const nextHint = desk.locator(tid('dp-queue-open'))
await nextHint.getByText(next.display_name, { exact: true }).waitFor()
await desk.screenshot({ path: `${SHOTS}/dsp-01-overview.png` })
await nextHint.click()
// The ranked queue starts with the next rider. Off-duty and returning riders are shown below it.
await desk.locator(`${tid('dp-riders')} [data-rider=${next.username}][data-rank="1"] ${tid('dp-queue-first')}`).waitFor()
expect(!(await queue.locator(tid('dp-rider-hand-in')).count())
  && !(await queue.locator(tid('dp-queue-save')).count()) && !(await queue.locator(tid('dp-queue-reason')).count()),
  'no hand-in, no reason or save until someone is moved')
const ranks = await queue.locator('[data-rank]').evaluateAll(els => els.map(e => [e.dataset.rider, Number(e.dataset.rank)]))
expect(ranks.every(([name, rank], i) => rank === i + 1 && board.riders.some(r => r.username === name && r.since)),
  `only waiting riders are ranked: ${JSON.stringify(ranks)}`)
for (const r of board.riders.filter(r => !r.since)) {
  const hasDelivery = board.orders.some(o => o.delivery?.rider_id === r.id && ['out_for_delivery', 'arrived'].includes(o.fulfillment_status))
  const group = r.state === 'off' && !r.left_at && !hasDelivery ? 'dp-queue-off' : 'dp-queue-road'
  const statusRow = queue.locator(`${tid(group)} [data-rider=${r.username}]`)
  await statusRow.waitFor()
  expect(!(await statusRow.locator(tid('dp-queue-handle')).count()), `${r.username} is shown without a reorder handle`)
}
expect(await desk.locator(tid('dp-rider')).inputValue() === String(next.id), 'the next rider in turn is picked')
// the queue is how long each has waited, nothing else (brian 2026-12-17)
const turn = board.riders.map(r => r.username), r1 = board.riders.find(r => r.username === 'rider1')
if (r1.since && board.riders.find(r => r.username === 'rider2').since)   // neither out on a trip left by another script
  expect(turn.indexOf('rider1') < turn.indexOf('rider2'), 'rider1 came on before rider2: ahead in the queue')
const waits = board.riders.filter(r => r.since).map(r => Date.parse(r.since))
expect(waits.every((w, i) => !i || waits[i - 1] <= w) && board.riders.slice(0, waits.length).every(r => r.since),
  'those at the store first, longest waiting first')
const second = board.riders.filter(r => r.since)[1]
if (second) {
  const save = queue.locator(tid('dp-queue-save'))
  const reason = queue.locator(tid('dp-queue-reason'))
  const riderRow = r => queue.locator(`[data-rider=${r.username}]`)
  // ↑ on the handle moves the second up; it says where it was, and only now the reason and save show
  await riderRow(second).locator(tid('dp-queue-handle')).press('ArrowUp')
  await riderRow(second).locator(`${tid('dp-queue-was')}:has-text("原来第 2 位")`).waitFor()
  expect(await riderRow(second).getAttribute('data-rank') === '1', 'moved to the top')
  expect(await save.isDisabled(), 'the queue requires a reason')
  // an order not saved yet: tapping a name does not pick the rider and close over it (review R11 F14-15)
  expect(await riderRow(second).locator('.dq-pick').isDisabled(), 'no rider is picked while the order is not saved')
  await desk.screenshot({ path: `${SHOTS}/dsp-13a-queue-moved.png` })
  // undo puts it back and hides them again
  await queue.locator(tid('dp-queue-undo')).click()
  await save.waitFor({ state: 'detached' })
  expect(await riderRow(next).getAttribute('data-rank') === '1', 'undone')
  await riderRow(second).locator(tid('dp-queue-handle')).press('ArrowUp')
  await queue.getByRole('button', { name: '吃饭', exact: true }).click()
  expect(await reason.inputValue() === '吃饭', 'a preset fills the reason')
  await save.click()
  await nextHint.getByText(second.display_name, { exact: true }).waitFor()
  await desk.reload()
  await nextHint.getByText(second.display_name, { exact: true }).waitFor()
  await nextHint.click()
  const adjusted = riderRow(second).locator(tid('dp-queue-adjusted'))
  await adjusted.filter({ hasText: '调过 · 吃饭' }).waitFor()
  expect(await adjusted.getAttribute('title') === '第 2 位 → 第 1 位 · 吃饭', 'the positions on hover')
  await desk.screenshot({ path: `${SHOTS}/dsp-13-queue.png` })
  // dragged by the handle this time: the first back on top
  const from = await riderRow(next).locator(tid('dp-queue-handle')).boundingBox()
  const to = await riderRow(second).boundingBox()
  await desk.mouse.move(from.x + from.width / 2, from.y + from.height / 2)
  await desk.mouse.down()
  await desk.mouse.move(from.x + from.width / 2, to.y + 4, { steps: 8 })
  await desk.mouse.up()
  await riderRow(next).locator(`${tid('dp-queue-was')}:has-text("原来第 2 位")`).waitFor()
  expect(await riderRow(next).getAttribute('data-rank') === '1', 'dragged to the top')
  await reason.fill('休息结束，恢复排队')
  await save.click()
  await nextHint.getByText(next.display_name, { exact: true }).waitFor()
  await nextHint.click()
  await riderRow(next).locator(tid('dp-queue-adjusted')).filter({ hasText: '调过 · 休息结束，恢复排队' }).waitFor()
  step('queue: moved with ↑ and by dragging, undone, saved with a preset and a typed reason, marked, the next rider updated')
  // a short window: the dialog shows less than its list, and a rider dragged to its lower edge scrolls the dialog,
  // not the page behind it (review R11 F14-9: the page moved, and the riders out of sight could not be reached)
  await desk.setViewportSize({ width: 1680, height: 300 })
  expect(await queue.evaluate(el => el.scrollHeight > el.clientHeight + 20), 'the dialog scrolls in a short window')
  const grip = riderRow(next).locator(tid('dp-queue-handle'))
  await grip.scrollIntoViewIfNeeded()
  const g = await grip.boundingBox(), dlg = await queue.boundingBox()
  const dlgTop = () => queue.evaluate(el => el.scrollTop)
  const top0 = await dlgTop()
  await desk.mouse.move(g.x + g.width / 2, g.y + g.height / 2)
  await desk.mouse.down()
  for (let i = 0; i < 15 && (await dlgTop()) <= top0; i++) {
    await desk.mouse.move(g.x + g.width / 2, dlg.y + dlg.height - 6 - (i % 2), { steps: 2 })
    await desk.waitForTimeout(80)
  }
  expect(await dlgTop() > top0, 'dragging to the lower edge scrolls the dialog')
  expect(await desk.evaluate(() => document.scrollingElement.scrollTop) === 0, 'the page behind stays where it was')
  await desk.mouse.up()
  if (await queue.locator(tid('dp-queue-undo')).count()) await queue.locator(tid('dp-queue-undo')).click()
  await desk.setViewportSize({ width: 1680, height: 960 })
  step('queue in a short window: dragging to the edge scrolls the dialog')
}
// the rider standing at the counter is rider1: tap the card
await queue.locator('[data-rider=rider1] .dq-pick').click()
expect(await desk.locator(tid('dp-rider')).inputValue() === String(board.riders.find(r => r.username === 'rider1').id), 'tapping a rider picks them')
step(`three columns: the order being made on the left without a checkbox, the packed ones in the middle; ${next.username} is next`)

// ---- two orders to rider1 in one tap ----
await row(A).locator('input[type=checkbox]').check()
await row(B).locator('input[type=checkbox]').check()
await desk.locator(`${tid('dp-assign')}:has-text("派单 2")`).waitFor()
await desk.click(tid('dp-assign'))
await desk.locator(`${tid('dp-toast')}:has-text("2")`).waitFor()
await toCheck(A).waitFor()
await toCheck(B).waitFor()
await desk.locator(`${tid('dp-wait-n')}[data-n]`).waitFor()
const tasks = (await api(riders.rider1, 'GET', '/rider/tasks')).tasks
expect([A, B].every(o => tasks.some(x => x.public_no === o.public_no)), 'rider1 has both on the phone')
await desk.screenshot({ path: `${SHOTS}/dsp-02-assigned.png` })
step(`${A.public_no} and ${B.public_no} given to rider1 in one tap: under the rider at once, 等待骑手验证`)

// ---- over the most a trip holds: a warning, not a stop ----
await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/settings`, { trip_max: 2 })
await desk.reload()
const settings = desk.locator(`${tid('dp-settings')} > summary`)
await settings.click()
await desk.locator(`${tid('dp-trip-max')}:has-text("2")`).waitFor()
await settings.click()
await row(C).locator('input[type=checkbox]').check()
await desk.locator(`${tid('dp-warn')}:has-text("超过每趟 2 单")`).waitFor()
await desk.screenshot({ path: `${SHOTS}/dsp-03-trip-warning.png` })
// the rider is at the counter: assign and hand over at once, the bag's ticket typed first (docs/HANDOFF_CHECK_DESIGN.md §6.1)
await desk.click(tid('dp-assign-go'))
await checkSheet(desk, [C])
await onRoad(C).waitFor()
await desk.locator(`[data-group="${tasks[0].delivery.rider_name}"]`).waitFor()
step('a third order warns over 2 a trip, and goes out at once with "assign and hand over"')

// ---- the rider has not left: the handover is taken back ----
await row(C).locator(tid('dp-undo')).click()
await toCheck(C).waitFor()
step(`${C.public_no} taken back to the counter, still rider1's, to check again`)

// ---- a rider taken off an order ----
await row(B).locator(tid('dp-unassign')).click()
await row(B).and(desk.locator('[data-col=mid]')).locator('.d-rd:has-text("没派")').waitFor()
expect(!(await api(riders.rider1, 'GET', '/rider/tasks')).tasks.some(x => x.public_no === B.public_no && x.delivery.status === 'assigned'), 'rider1 no longer has it')
step(`${B.public_no} taken off rider1`)

// ---- an address changed once the rider has it is marked ----
await api(desk, 'POST', `/merchant/orders/${C.id}/details`, { address_unit: '9F', reason: 'call', expected_version: 0 }, { 'Idempotency-Key': `dsp-${uniq}-edit` })
await row(C).locator(tid('dp-addr-changed')).waitFor()
await row(C).locator('.old:has-text("3F")').waitFor()
step(`${C.public_no}: the unit changed after a rider had it, marked, the old one struck out`)

// ---- on the road, then reported failed by the store for the rider ----
// at the counter rider1 types the last 3 digits on the bag's ticket, then sets off (docs/HANDOFF_CHECK_DESIGN.md §5.3)
const setOff = async (task, o) => {
  const c = await api(riders.rider1, 'POST', `/rider/tasks/${task}/check`, { digits: o.order_no.slice(-3) })
  expect(c.ok, `the ticket of ${o.public_no} checks: ${JSON.stringify(c)}`)
  await api(riders.rider1, 'POST', `/rider/tasks/${task}/pickup`, {})
}
const taskA = (await api(riders.rider1, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === A.public_no).delivery.id
await setOff(taskA, A)
await onRoad(A).waitFor()
await desk.screenshot({ path: `${SHOTS}/dsp-04-on-the-road.png` })
await row(A).locator(tid('dp-fail')).click()
await desk.locator(tid('dp-fail-sheet')).waitFor()
await desk.screenshot({ path: `${SHOTS}/dsp-05-fail-sheet.png` })
await desk.click(`${tid('dp-fail-sheet')} [data-reason=unreachable]`)
await desk.click(tid('dp-fail-go'))
await row(A).and(desk.locator('[data-col=mid]')).waitFor()
// sent again with the rider it had, named on the button (review 4985cb9 F2-1)
await row(A).locator(`${tid('dp-redeliver')}:has-text("重新配送给 ${tasks[0].delivery.rider_name}")`).waitFor()
step(`${A.public_no} reported failed for the rider: back in the middle, to send again with them`)

// ---- second batch: rider1 back at the store, the desk confirms for them and takes the cash in ----
const taskC = (await api(riders.rider1, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === C.public_no).delivery.id
await setOff(taskC, C)
await onRoad(C).waitFor()
const cNow = (await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)).orders.find(o => o.id === C.id)
expect(cNow.payment_status === 'unpaid' && cNow.due > 0, `${C.public_no} is cash on delivery`)
await desk.locator(tid('dp-due-right')).waitFor()
const group = desk.locator(`[data-group="${tasks[0].delivery.rider_name}"]`)
// 完成 on the group (docs/RIDER_FINISH_DESIGN.md §4.2, Q4): one sheet, every order collected in full by default
const fin = (await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)).finish[String(r1.id)]
expect(fin && fin.back >= cNow.due, `the board's finish for rider1: ${JSON.stringify(fin)}`)
await group.locator(tid('dp-back')).click()
const sheet = desk.locator(tid('dp-back-sheet'))
await sheet.locator(`[data-back="${C.public_no}"]`).waitFor()
expect(Math.round(amounts(await sheet.locator(`[data-back="${C.public_no}"] ${tid('dp-back-door')}`).innerText())[0] * 100) === cNow.due,
  'collected in full by default: what is due at the door')
expect(Math.round(Number(await sheet.locator(tid('dp-back-counted')).inputValue()) * 100) === fin.back, 'counted: what is due, by default')
await desk.screenshot({ path: `${SHOTS}/dsp-08-back.png` })
// counted wrong: the order confirmed all the same, the cash not taken, the difference said (Q5)
await sheet.locator(tid('dp-back-counted')).fill(((fin.back + 100) / 100).toFixed(2))
await sheet.locator(tid('dp-back-go')).click()
await sheet.locator(`${tid("dp-back-diff")}:has-text("差 ₱1，")`).waitFor()
await row(C).waitFor({ state: 'detached' })
await desk.screenshot({ path: `${SHOTS}/dsp-09-hand-in-diff.png` })
await sheet.locator(tid('dp-back-close')).click()
await sheet.waitFor({ state: 'detached' })
const held = (await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)).riders.find(r => r.username === 'rider1')
expect(held.cash_taken + held.float_back === fin.back, `rider1 still holds it all: ${JSON.stringify(held)}`)
// handed in later, as counted again
await api(desk, 'POST', `/merchant/branches/${bid}/riders/${r1.id}/hand-in`, { returned: fin.back }, { 'Idempotency-Key': `dsp-${uniq}-hand-in` })
expect((await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)).riders.find(r => r.username === 'rider1').cash_held === 0,
  'rider1 holds nothing after the hand-in')
const cash = (await api(desk, 'GET', `/merchant/branches/${bid}/cash-collections`)).collections.find(c => c.order_id === C.id)
expect(cash && cash.rider_id === tasks[0].delivery.rider_id && cash.reconcile_status === 'reconciled' && cash.amount_returned === cNow.due,
  `${C.public_no}'s cash is rider1's and handed in: ${JSON.stringify(cash)}`)
step(`rider1 back: 完成 confirmed ${C.public_no} delivered; counted ₱1 over, the cash left for the cash page, then handed in`)

// A goes out again with rider1
await row(A).locator(tid('dp-redeliver')).click()
await toCheck(A).waitFor()
const taskA2 = (await api(riders.rider1, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === A.public_no).delivery.id
await setOff(taskA2, A)
await onRoad(A).waitFor()
// back again with A not delivered: 完成 at the top, rider1 picked, 没送到 (Q6); its change, if any, handed in
await desk.locator(tid('dp-finish')).click()
await desk.locator(`${tid('dp-finish-pop')} [data-rider="${tasks[0].delivery.rider_name}"]`).click()
await sheet.locator(`[data-back="${A.public_no}"] [data-act=failed]`).click()
await sheet.locator(`[data-back="${A.public_no}"] ${tid('dp-back-failed')}`).waitFor()
// no reason is picked beforehand: the sheet asks, and does not go until one is (review 21f1e0c F14-11)
await sheet.locator(`[data-back="${A.public_no}"] ${tid('dp-back-why')}`).waitFor()
expect(await sheet.locator(tid('dp-back-go')).isDisabled(), '完成 waits for the reason')
expect(await sheet.locator(`[data-back="${A.public_no}"] [data-reason].on`).count() === 0, 'no reason picked beforehand')
await sheet.locator(`[data-back="${A.public_no}"] [data-reason=address]`).click()
await sheet.locator(tid('dp-back-go')).click()
await desk.locator(tid('dp-toast')).filter({ hasText: tasks[0].delivery.rider_name }).waitFor()
await sheet.waitFor({ state: 'detached' })
await row(A).and(desk.locator('[data-col=mid]')).waitFor()
step(`${A.public_no} sent again with rider1; 完成 with it not delivered: back in the middle`)

// ---- an outside courier: written down first, the bag handed over when it comes (docs/COURIER_PICKUP_DESIGN.md, PS13);
// any packed order, cash on delivery too: the courier pays the store what is to collect at the door as it leaves and
// the order is paid (PS5, docs/DISPATCH_DESIGN.md §26); the platform, the rider and the link typed by the staff, the
// fee may be left out and is kept apart (§23), who pays it written down (§14.1) ----
const opts = await api(desk, 'GET', `/merchant/branches/${bid}/pay-options`)
expect(opts.channels.length, 'the store takes an online payment')
const E = (await api(desk, 'POST', `/merchant/branches/${bid}/staff-orders`, {
  member: { phone: `+63918${uniq}`, source: 'wechat', name: 'E2E 跑腿', address_line: `Tower ${uniq}, 6750 Ayala Ave`, address_unit: '12F', lat: 14.5553, lng: 121.0249 },
  service_type: 'delivery', zone_id: zone.id, items: [{ item_id: water.id, qty: 1 }], accept: true, pay: { type: 'online', channel_id: opts.channels[0].id },
}, { 'Idempotency-Key': `dsp-${uniq}-paid` })).order
const F = await place(water, 5)
for (const o of [E, F]) await api(desk, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
await row(E).and(desk.locator('[data-col=mid]')).waitFor()
await row(F).and(desk.locator('[data-col=mid]')).waitFor()
// two orders a few doors apart, nobody has them yet: marked as on the way of each other
await row(E).locator(tid('dp-near')).waitFor()
expect(await desk.locator(tid('dp-courier')).isDisabled(), 'nothing picked: no courier')
// two picked: one at a time, a button to close; no form
await row(E).locator('input[type=checkbox]').check()
await row(F).locator('input[type=checkbox]').check()
await desk.click(tid('dp-courier'))
const cr = desk.locator(tid('dp-courier-sheet'))
await cr.locator(tid('dp-courier-one')).waitFor()
expect(!(await cr.locator(tid('dp-courier-go')).count()) && !(await cr.locator(tid('dp-courier-name')).count()),
  'two picked: no form, no send button')
await cr.locator(tid('dp-courier-close')).click()
await cr.waitFor({ state: 'detached' })
await row(F).locator('input[type=checkbox]').uncheck()
await desk.click(tid('dp-courier'))
await cr.locator(tid('dp-courier-name')).waitFor()
expect(!(await cr.locator(tid('dp-courier-due')).count()), `${E.public_no} is paid: nothing for the courier to pay first`)
// the platform is any name typed (no list), the rider as typed
expect(await cr.locator(tid('dp-courier-go')).isDisabled(), 'no platform typed: cannot send')
await cr.locator(tid('dp-courier-name')).fill('Lalamove')
await cr.locator(tid('dp-courier-rider')).fill(`Rico 0917 ${uniq}`)
await cr.locator(tid('dp-courier-fee')).fill('95')
await cr.locator(tid('dp-courier-track')).fill('https://share.lalamove.com/e2e')
// the store checks the ticket for its riders (on by default), not for a courier: no 3 boxes, it goes as typed
// (brian 2026-12-31, docs/HANDOFF_CHECK_DESIGN.md §16)
expect(!(await cr.locator('[data-hc-row]').count()), 'no ticket digits asked for a courier')
expect(!(await cr.locator(tid('dp-courier-go')).isDisabled()), 'a platform typed: the courier can be written down')
expect(await cr.locator(`${tid('dp-courier-fee-by')}.on`).getAttribute('data-fee-by') === 'store_cash', 'the store pays the fee in cash unless said')
await desk.screenshot({ path: `${SHOTS}/dsp-10-courier.png` })
// written down: the bag stays at the counter, a courier coming for it (PS13)
await cr.locator(tid('dp-courier-go')).click()
await cr.waitFor({ state: 'detached' })
const eInfo = row(E).and(desk.locator('[data-col=mid]')).locator(`${tid('courier-info')}[data-status=booked]`)
await eInfo.locator(`${tid('courier-who')}:has-text("Rico 0917 ${uniq}")`).waitFor()
expect((await eInfo.locator(tid('courier-fee')).innerText()).includes('店付现金'), 'the fee and who pays it on the card')
expect(!(await row(E).locator('input[type=checkbox]').count()) && await row(E).locator(tid('dp-courier-nopick')).count() === 1,
  'a courier coming for it: not for the store\'s riders')
const strip = desk.locator(tid('dp-courier-waiting'))
await strip.locator(`${tid('dp-courier-waiting-row')}[data-order="${E.public_no}"]`).waitFor()
let b2 = await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)
expect(b2.couriers[E.id] && b2.couriers[E.id].status === 'booked' && b2.couriers[E.id].fee === 9500 && b2.couriers[E.id].service === 'Lalamove' &&
  b2.couriers[E.id].rider === `Rico 0917 ${uniq}` && b2.couriers[E.id].fee_by === 'store_cash' && !b2.couriers[E.id].handed_at,
  `the courier written down, its rider and its fee kept: ${JSON.stringify(b2.couriers)}`)
expect((b2.courier_names || []).includes('Lalamove'), `the platform is offered next time: ${JSON.stringify(b2.courier_names)}`)
const eBooked = await api(desk, 'GET', `/merchant/orders/${E.id}`)
expect(eBooked.fulfillment_status === 'awaiting_handoff' && eBooked.courier?.status === 'booked', `${E.public_no} still at the counter: ${eBooked.fulfillment_status}`)
await desk.screenshot({ path: `${SHOTS}/dsp-10b-courier-booked.png` })
// the platform said it was paid in the app: written down again
await row(E).locator(tid('dp-courier-edit')).click()
await cr.locator(`${tid('dp-courier-fee-by')}[data-fee-by=store_app]`).click()
await cr.locator(tid('dp-courier-save')).click()
await cr.waitFor({ state: 'detached' })
await eInfo.locator(tid('courier-fee')).filter({ hasText: '店已在跑腿 App 付' }).waitFor()
// the courier comes: handed over from the strip on top, nothing to collect (paid)
await strip.locator(`${tid('dp-courier-waiting-row')}[data-order="${E.public_no}"]`).locator(tid('dp-courier-waiting-hand')).click()
const hs = desk.locator(tid('courier-hand-sheet'))
await hs.locator(`${tid('courier-hand-who')}:has-text("Lalamove")`).waitFor()
expect(await hs.locator(tid('courier-hand-paid')).count() === 1 && !(await hs.locator(tid('courier-hand-due')).count()), 'paid: nothing to collect')
expect(!(await hs.locator('[data-hc-row]').count()), 'no ticket digits asked for a courier')
await desk.screenshot({ path: `${SHOTS}/dsp-10c-courier-hand.png` })
await hs.locator(tid('courier-hand-go')).click()
await hs.waitFor({ state: 'detached' })
await row(E).and(desk.locator('[data-col=right]')).waitFor()
const crGroup = desk.locator('[data-courier=Lalamove]')
await crGroup.waitFor()
await row(E).locator(`${tid('dp-courier-rider')}:has-text("Rico 0917 ${uniq}")`).waitFor()
await row(F).and(desk.locator('[data-col=mid]')).waitFor()
b2 = await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)
expect(b2.couriers[E.id]?.status === 'active' && b2.couriers[E.id].handed_at && b2.couriers[E.id].fee_by === 'store_app', `handed over: ${JSON.stringify(b2.couriers[E.id])}`)
// F, cash on delivery: the card says what the courier pays the store first; sent, F is paid in cash
const fo = await api(desk, 'GET', `/merchant/orders/${F.id}`)
const fCash = fo.cash_due ?? fo.due
expect(fo.payment_status === 'unpaid' && fCash > 0, `${F.public_no} has cash to collect: ${fo.payment_status} ${fCash}`)
await row(F).locator('input[type=checkbox]').check()
await desk.click(tid('dp-courier'))
const dueText = await cr.locator(tid('dp-courier-due')).innerText()
// as money() writes it: ₱89, ₱148.50, ₱1,234
const fv = fCash / 100
const fShown = (Number.isInteger(fv) ? String(fv) : fv.toFixed(2)).replace(/\B(?=(\d{3})+(?!\d))/g, ',')
expect(dueText.includes(`₱${fShown}`), `the card says the courier pays ${fCash} first: ${dueText}`)
await cr.locator(tid('dp-courier-name')).fill('Move It')
// its fee paid by the store in cash (the default): about half of what is due, in whole pesos
const fFee = Math.max(100, Math.floor(fCash / 200) * 100)
await cr.locator(tid('dp-courier-fee')).fill(String(fFee / 100))
await desk.screenshot({ path: `${SHOTS}/dsp-10a-courier-cash.png` })
const day = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
const reconF0 = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${day}&to=${day}`)
// the courier is at the counter already (Q5): written down, then the hand-over sheet: it hands over what is due less
// its fee, the store's to change (docs/COURIER_PICKUP_DESIGN.md §14.2, PS13)
await cr.locator(tid('dp-courier-hand')).click()
await cr.waitFor({ state: 'detached' })
const fh = desk.locator(tid('courier-hand-sheet'))
await fh.locator(`${tid('courier-hand-who')}:has-text("Move It")`).waitFor()
expect(!(await fh.locator(tid('courier-hand-edit')).count()), 'written down just now: nothing to check it against')
expect(await fh.locator(tid('courier-hand-cash-fee')).count() === 1, 'the fee the store pays in cash is taken off what the courier hands over')
const take = (fCash - fFee) / 100
expect(await fh.locator(tid('courier-hand-take')).inputValue() === take.toFixed(2), `the courier hands over ${fCash} less ${fFee} at first`)
const takeShown = (Number.isInteger(take) ? String(take) : take.toFixed(2)).replace(/\B(?=(\d{3})+(?!\d))/g, ',')
expect((await fh.locator(tid('courier-hand-go')).innerText()).includes(`₱${takeShown}`), 'the button says what the courier hands over')
await fh.locator(tid('courier-hand-out')).waitFor()
await desk.screenshot({ path: `${SHOTS}/dsp-10d-courier-take.png` })
await fh.locator(tid('courier-hand-go')).click()
await fh.waitFor({ state: 'detached' })
await row(F).and(desk.locator('[data-col=right]')).waitFor()
await desk.locator('[data-courier="Move It"]').waitFor()
const fGone = await api(desk, 'GET', `/merchant/orders/${F.id}`)
expect(fGone.payment_status === 'paid' && fGone.pay_type === 'cash', `${F.public_no} paid in cash as the courier left: ${fGone.payment_status} ${fGone.pay_type}`)
b2 = await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)
expect(b2.couriers[F.id] && b2.couriers[F.id].paid_in && b2.couriers[F.id].cash === fCash && b2.couriers[F.id].fee_cash === fFee &&
  b2.couriers[F.id].fee === fFee, `the order paid ${fCash} in full, ${fFee} of it kept by the courier: ${JSON.stringify(b2.couriers[F.id])}`)
// the drawer: what is due in, the fee out on its own line (PS13)
const reconF1 = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${day}&to=${day}`)
expect((reconF1.cash.courier_fee ?? 0) - (reconF0.cash.courier_fee ?? 0) === fFee &&
  reconF1.cash.expected - reconF0.cash.expected === fCash - fFee,
  `the drawer: fees in cash ${reconF0.cash.courier_fee} → ${reconF1.cash.courier_fee}, expected ${reconF0.cash.expected} → ${reconF1.cash.expected}`)
await desk.screenshot({ path: `${SHOTS}/dsp-11-courier-road.png` })
// the couriers' apps say delivered: tap it, nothing more taken, no rider's cash for either
for (const o of [E, F]) {
  await row(o).locator(tid('dp-courier-done')).click()
  await row(o).waitFor({ state: 'detached' })
  const done = await api(desk, 'GET', `/merchant/orders/${o.id}`)
  expect(done.fulfillment_status === 'delivered' && done.payment_status === 'paid', `${o.public_no} delivered, paid: ${done.fulfillment_status} ${done.payment_status}`)
}
expect(!(await api(desk, 'GET', `/merchant/branches/${bid}/cash-collections`)).collections.some(c => c.order_id === E.id || c.order_id === F.id),
  'no rider\'s cash for an order a courier took')
step(`two picked: one at a time; ${E.public_no} (paid) written down with a typed platform and rider, fee ₱95 kept apart, edited, handed over when it came; ${F.public_no} (cash at the door) handed over at once, the courier paid the store what was due less its fee, paid out of the drawer; both delivered with one tap`)

// ---- how busy the kitchen is: moves the time customers see, never the money (PS7) ----
await settings.click()
await desk.click(`${tid('dp-busy')} [data-busy="2"]`)
await desk.locator(`${tid('dp-busy')} [data-busy="2"].on`).waitFor()
b2 = await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)
expect(b2.busy.level === 2, 'busy now: ' + JSON.stringify(b2.busy))
await desk.screenshot({ path: `${SHOTS}/dsp-12-busy.png` })
await settings.click()
await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/busy`, { level: 1 })
step('the desk says the kitchen is busy (+15 minutes) with one tap, then back to normal')

// ---- iPad and phone ----
await desk.setViewportSize({ width: 820, height: 1180 })
await desk.waitForTimeout(300)
await desk.screenshot({ path: `${SHOTS}/dsp-06-ipad.png` })
const phone = await open('cashier1', { width: 390, height: 844 })
await phone.goto(BASE + '/merchant/dispatch')
await phone.locator(tid('dp-tab-mid')).waitFor()
expect(await phone.locator(tid('dp-left')).isHidden(), 'one column at a time on a phone')
await phone.locator(`[data-order="${B.public_no}"] input[type=checkbox]`).check()
await phone.locator(`${tid('dp-tools')}.act`).waitFor()
await phone.screenshot({ path: `${SHOTS}/dsp-07-phone.png` })
await phone.click(tid('dp-tab-left'))
await phone.locator(`[data-order="${D.public_no}"]`).waitFor()
expect(await phone.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), 'the phone page fits without scrolling sideways')
step('an iPad shows two columns, a phone one at a time with the bar to assign at the bottom')

// ---- the kitchen has no such page ----
const kitchen = await open('kitchen1', { width: 1280, height: 800 })
const r = await kitchen.evaluate(async (bid) => (await fetch(`/api/v1/merchant/branches/${bid}/dispatch`, { headers: { 'X-Requested-With': 'e2e' } })).status, bid)
expect(r === 403, 'the kitchen cannot read the dispatch desk: ' + r)
step('the kitchen cannot open it')

// ---- leave the store as it was ----
await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/settings`, { trip_max: 3 })
for (const r of Object.values(riders)) await api(r, 'POST', '/rider/duty', { on_duty: false })

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
console.log('dispatch e2e passed')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
