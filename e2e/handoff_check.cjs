// 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md, first batch): the ticket
// of a delivery prints the order number under #23 with its last 3 digits big
// in a box; printing it is recorded and the rider's "not printed" warning
// goes. At the counter the rider's phone hides the full number and holds
// "开始送餐" until the 3 digits are typed: wrong ones say so, another rider's
// bag is named with its rider, the right ones let the order go. On the list
// one box checks whichever bag is typed and "开始送餐" takes the checked ones.
// Without signal the phone checks the digits itself and the pickup waits to
// be sent, checked again on the server. The dispatch desk turns it off (with
// a question) and on again.
// Usage: BASE_URL=http://localhost:8080 node e2e/handoff_check.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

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
for (const o of [A, B, D]) await counter.locator(`[data-hc="${o.public_no}"][data-checked=false]`).waitFor()
expect(!(await counter.locator(`[data-hc="${C.public_no}"]`).count()), "rider2's bag is not on rider1's list")
await shot(rider, '02-list')
await rider.locator(`[data-delivery="${A.public_no}"] [data-act=open]`).click()
const card = rider.locator(tid('hc-task'))
await card.waitFor()
const masked = (await rider.locator(tid('order-id-masked')).innerText()).replace(/\D/g, '')
expect(masked === A.order_no.slice(0, 17), `the number without its last 3 digits: ${masked}`)
expect(!(await rider.locator(tid('order-id')).count()), 'the full number is not on the phone before the check')
await rider.locator('[data-act=pickup][disabled]').waitFor()
await rider.locator(tid('hc-not-printed')).waitFor()
step('the phone hides the last 3 digits, holds 开始送餐 and says no ticket was printed yet')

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
expect(await card.getAttribute('data-checked') === 'false', 'still not checked')
// rider2's bag
const name = (await api(desk, 'GET', `/merchant/orders/${C.id}`)).delivery.rider_name
await typeIn(tid('hc-task'), tail(C))
await rider.locator(`${tid('hc-msg')}.bad:has-text("${name}")`).waitFor()
await shot(rider, '03-other-rider')
expect(await card.getAttribute('data-checked') === 'false', 'still not checked')
step(`…${wrong} is wrong; …${tail(C)} is ${C.public_no}, given to ${name}: "${(await said.innerText()).trim()}"`)
// the right ones
await typeIn(tid('hc-task'), tail(A))
await rider.locator(`${tid('hc-task')}[data-checked=true]`).waitFor()
await rider.locator(tid('hc-ok')).waitFor()
await rider.locator('[data-act=pickup]:not([disabled])').waitFor()
await shot(rider, '04-checked')
await rider.click('[data-act=pickup]')
await rider.locator('[data-act=arrive]').waitFor()
expect((await rider.locator(tid('order-id')).innerText()).replace(/\D/g, '') === A.order_no, 'the full number once on the way')
step(`…${tail(A)} typed: checked, 开始送餐, and the full number shown on the way`)

// ---- on the list: one box for whichever bag; 开始送餐 takes the checked one ----
await rider.click(tid('task-back'))
await counter.locator(`[data-hc="${B.public_no}"][data-checked=false]`).waitFor()
expect(!(await counter.locator(`[data-hc="${A.public_no}"]`).count()), 'A has left the counter')
await typeIn(tid('hc-counter'), tail(B))
await counter.locator(`[data-hc="${B.public_no}"][data-checked=true]`).waitFor()
await rider.locator(`${tid('hc-msg')}.ok`).waitFor()
const go = rider.locator(tid('hc-go'))
expect(/开始送餐|只带已核对/.test(await go.innerText()), 'the button takes the checked one')
await shot(rider, '05-list-checked')
await go.click()
await counter.locator(`[data-hc="${B.public_no}"]`).waitFor({ state: 'detached' })
expect((await api(desk, 'GET', `/merchant/orders/${B.id}`)).delivery.checked_at, 'B was checked before it left')
step(`…${tail(B)} typed on the list: ${B.public_no} checked and on its way`)

// ---- no signal: the phone checks the digits itself; the pickup waits ----
await rider.locator(`[data-delivery="${D.public_no}"] [data-act=open]`).click()
await card.waitFor()
await rider.context().setOffline(true)
await typeIn(tid('hc-task'), wrong)
await rider.locator(`${tid('hc-msg')}.bad:has-text("没信号")`).waitFor()
await typeIn(tid('hc-task'), tail(D))
await rider.locator(`${tid('hc-task')}[data-checked=true]`).waitFor()
await rider.locator(`${tid('hc-msg')}.ok:has-text("没信号")`).waitFor()
await shot(rider, '06-offline')
await rider.click('[data-act=pickup]:not([disabled])')
await rider.locator(tid('ops-waiting')).waitFor()
await rider.context().setOffline(false)
await rider.locator(tid('ops-waiting')).waitFor({ state: 'detached', timeout: 20000 })
const d = await api(desk, 'GET', `/merchant/orders/${D.id}`)
expect(d.delivery?.status === 'picked_up' && !!d.delivery.checked_at, `D went out checked once back online: ${JSON.stringify(d.delivery)}`)
step(`no signal: …${tail(D)} checked on the phone, the pickup sent and checked again once back online`)

// ---- the dispatch desk turns it off (with a question) and on again ----
try {
  await desk.goto(BASE + '/merchant/dispatch')
  const sw = desk.locator(tid('dp-handoff-check'))
  await desk.locator(`${tid('dp-handoff-check')}[data-on=true]`).waitFor()
  await sw.click()
  await desk.locator(`${tid('dp-handoff-check')}[data-on=false]`).waitFor()
  await shot(desk, '07-dispatch-off')
  // off: an order goes without typing, its full number on the phone
  const E = await place(9)
  await api(desk, 'POST', `/kitchen/orders/${E.id}/pack`, { bags: 1, manifest_version: E.manifest_version })
  await assign(E, 'rider1')
  await rider.click(tid('task-back'))
  await rider.locator(`[data-delivery="${E.public_no}"] [data-act=open]`).click()
  await rider.locator('[data-act=pickup]:not([disabled])').waitFor()
  expect(!(await card.count()), 'nothing to type with the check off')
  expect((await rider.locator(tid('order-id')).innerText()).replace(/\D/g, '') === E.order_no, 'the full number with the check off')
  await sw.click()
  await desk.locator(`${tid('dp-handoff-check')}[data-on=true]`).waitFor()
  // on again: the same order waits for its digits
  await rider.locator(tid('hc-task')).waitFor()
  await rider.locator('[data-act=pickup][disabled]').waitFor()
  step('turned off at the dispatch desk after a question: no digits to type; on again, the phone asks for them')
} finally {
  await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/settings`, { handoff_check: true })
}

for (const r of Object.values(riders)) await api(r, 'POST', '/rider/duty', { on_duty: false }).catch(() => {})
if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
console.log('handoff check e2e passed')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
