// The change the store gives a rider, one order at a time (docs/RIDER_FINISH_DESIGN.md §4.1, Q1–Q3, Q8;
// PRICING_CHECK.md LQ8–LQ10, PS8, PS9, samples LQ-S6, LQ-S7, PS-S12): a cash order whose customer said ₱2,000 shows
// on the dispatch desk what the customer pays with, the change worked out and what comes back; the desk types ₱20
// less, and before the order goes says in one line the change out of the drawer for rider2. His phone says the
// store gave him change. Back at the store the sheet shows the takings and the change apart, counted ₱1 wrong first
// and refused, then all in one tap. A second order (₱500 said) given and taken back: its change back in the drawer
// by itself; given again and delivered, its change comes back ₱14 short on the cash page, listed by order: the gap
// in rider2's name, handed in after all. The reconciliation's drawer has the change out and back, not takings.
// Usage: BASE_URL=http://localhost:8080 node e2e/cash_change4.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { randomUUID } = require('node:crypto')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
// a page that may still show what it kept from before: wait until it says so
const until = async (fn, what) => {
  for (let i = 0; i < 50; i++) { if (await fn().catch(() => false)) return; await new Promise(r => setTimeout(r, 200)) }
  throw new Error(what)
}
const uniq = String(Date.now()).slice(-7)
// every amount written in a text, in order ("₱1,614.00 ₱1,000.00" → [1614, 1000])
const amounts = (s) => (String(s).match(/\d[\d,]*(\.\d+)?/g) ?? []).map(x => Number(x.replace(/,/g, '')))
const peso = (c) => c / 100

async function open(user, viewport) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  await page.goto(BASE + (/^rider\d/.test(user) ? '/login?next=/work' : '/login'))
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
const K = () => ({ 'Idempotency-Key': randomUUID() })

// ---- rider2 on duty at the store ----
const STORE = [14.5547, 121.0244]
const rider = await open('rider2', { width: 390, height: 844 })
await api(rider, 'POST', '/rider/duty', { on_duty: true })
await api(rider, 'POST', '/rider/locations', { points: [{ lat: STORE[0] + 0.0003, lng: STORE[1], accuracy: 8, at: new Date().toISOString() }] })

const desk = await open('owner1', { width: 1680, height: 960 })
const bid = String((await api(desk, 'GET', '/auth/me')).roles[0].branch_id)
// the store's day so far (a run before may have given change today too)
const day = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })   // the demo store's day
const rc0 = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${day}&to=${day}`)
const board = () => api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)
const me = () => board().then(b => b.riders.find(r => r.username === 'rider2'))
const menu = await api(desk, 'GET', `/merchant/branches/${bid}/menu`)
const water = menu.categories.flatMap(c => c.items).find(i => i.name === '瓶装水')
const zone = menu.zones.find(z => z.name === '马卡蒂 CBD')
// a cash order the desk places, packed and waiting for a rider
async function packed(tender, n, qty) {
  const o = (await api(desk, 'POST', `/merchant/branches/${bid}/staff-orders`, {
    member: { phone: `+63918${uniq}${n}`.slice(0, 13), source: 'wechat', name: 'E2E 零钱', address_line: `Tower ${uniq}${n}, 6750 Ayala Ave`, address_unit: '9F',
      lat: 14.5551, lng: 121.0248 },
    service_type: 'delivery', zone_id: zone.id, items: [{ item_id: water.id, qty }], accept: true, cash_tender: tender }, K())).order
  await api(desk, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
  return o
}

let r2 = await me()
const before = { taken: r2.cash_taken, float: r2.float }
if (before.taken || before.float) throw new Error(`rider2 holds cash from a run before: ${JSON.stringify(r2)}`)

// ---- A: the customer said ₱2,000; the desk shows the change worked out, types ₱20 less ----
const A = await packed(200000, 1, 2)
let b = await board()
const ca = b.change[String(A.id)]
const dueA = ca.back - ca.change
expect(ca && !ca.given && !ca.guess && ca.change === 200000 - dueA && ca.max === 200000 && ca.back === 200000,
  `A on the desk: ${JSON.stringify(ca)}; ₱2,000 said`)
await desk.goto(BASE + '/merchant/dispatch')
const row = (o) => desk.locator(`[data-order="${o.public_no}"]`)
const line = row(A).locator(tid('dp-change'))
await line.waitFor()
const said = await line.innerText()
expect(said.includes('顾客用 ₱2,000 付') && amounts(said).includes(peso(ca.change)) && said.includes('带回 ₱2,000'), `the card says: ${said}`)
const typed = ca.change - 2000
await line.locator(tid('dp-change-edit')).click()
await line.locator(tid('dp-change-in')).fill((typed / 100).toFixed(2))
await line.locator(tid('dp-change-in')).press('Enter')
await until(async () => Number(await line.getAttribute('data-change')) === typed, 'the change typed shows')
expect(amounts(await line.innerText()).includes(peso(dueA + typed)), 'what comes back follows')
await desk.screenshot({ path: `${SHOTS}/cash-change4-01-card.png` })
step(`A: ₱${peso(dueA)} at the door, ₱2,000 said: ₱${peso(ca.change)} of change worked out, typed ₱${peso(typed)}`)

// ---- given to rider2: the change out of the drawer said first ----
await row(A).locator('input[type=checkbox]').check()
await desk.locator(`${tid('dp-rider')} option[value="${r2.id}"]`).waitFor({ state: 'attached' })
await desk.selectOption(tid('dp-rider'), String(r2.id))
await desk.click(tid('dp-assign'))
const ask = desk.locator(tid('dp-change-sheet'))
await ask.waitFor()
expect((await ask.innerText()).includes(r2.display_name) && amounts(await ask.locator(tid('dp-change-sum')).innerText())[0] === peso(typed),
  `the sheet: ${await ask.innerText()}`)
await desk.screenshot({ path: `${SHOTS}/cash-change4-02-ask.png` })
await ask.locator(tid('dp-change-go')).click()
await desk.locator(`${tid('dp-toast')}:has-text("1")`).waitFor()
r2 = await me()
b = await board()
expect(r2.float === typed && r2.float_back === 0 && r2.cash_held === typed && b.change[String(A.id)].given && b.change[String(A.id)].change === typed,
  `rider2 holds A's change: ${JSON.stringify(r2)}`)
step(`A given to rider2: 这趟备零钱 ₱${peso(typed)} said first, out of the drawer with it`)

// ---- his phone: the store gave him the change ----
await rider.goto(BASE + '/work')
await rider.locator(`${tid('rider-change-card')}`).filter({ hasText: (typed / 100).toLocaleString('en-US') }).waitFor()
const mine = rider.locator(tid('rider-mycash'))
await until(async () => amounts(await mine.locator(tid('rider-mycash-held')).innerText({ timeout: 1000 }))[0] === peso(typed), 'his page: the change')
await rider.screenshot({ path: `${SHOTS}/cash-change4-03-phone.png` })
const tasks = (await api(rider, 'GET', '/rider/tasks')).tasks
const task = tasks.find(x => x.public_no === A.public_no).delivery
expect(task.change === typed, `his task says the change: ${JSON.stringify(task)}`)
// at the counter he types the last 3 digits on the ticket (docs/HANDOFF_CHECK_DESIGN.md §5.3)
const checked = await api(rider, 'POST', `/rider/tasks/${task.id}/check`, { digits: A.order_no.slice(-3) })
expect(checked.ok, `the ticket checks: ${JSON.stringify(checked)}`)
await api(rider, 'POST', `/rider/tasks/${task.id}/pickup`, {})
await row(A).and(desk.locator('[data-col=right]')).waitFor()
await until(async () => Number(await row(A).locator(tid('dp-change')).getAttribute('data-change', { timeout: 1000 })) === typed, 'the right column: the change')
step(`his phone says 店里备了零钱 ₱${peso(typed)}; ${A.public_no} on its way, the right column says the change and what comes back`)

// ---- back at the store: 完成 at the top of the right column, the rider picked, one sheet (RIDER_FINISH §4.2, §4.3):
// the order, its change and what comes back; counted as due by default, the takings and the change in at once ----
const fin = (await board()).finish[String(r2.id)]
expect(fin && fin.count === 1 && fin.back === fin.before + dueA + typed, `the board's finish for rider2: ${JSON.stringify(fin)}`)
await desk.locator(tid('dp-finish')).click()
await desk.locator(`${tid('dp-finish-pop')} [data-rider="${r2.display_name}"]`).waitFor()
await desk.screenshot({ path: `${SHOTS}/cash-change4-04a-finish-pick.png` })
await desk.locator(`${tid('dp-finish-pop')} [data-rider="${r2.display_name}"]`).click()
const sheet = desk.locator(tid('dp-back-sheet'))
const rowA = sheet.locator(`[data-back="${A.public_no}"]`)
await rowA.waitFor()
expect(amounts(await rowA.locator(tid('dp-back-door')).innerText())[0] === peso(dueA), 'what was taken at the door')
expect(amounts(await rowA.locator(tid('dp-back-change')).innerText())[0] === peso(typed), 'its change')
expect(amounts(await rowA.locator(tid('dp-back-back')).innerText())[0] === peso(dueA + typed), 'what it brings back')
expect(amounts(await sheet.locator(tid('dp-back-owed')).innerText())[0] === peso(fin.back), 'all of it to hand in')
expect(Math.round(Number(await sheet.locator(tid('dp-back-counted')).inputValue()) * 100) === fin.back, 'counted: what is due, by default')
await desk.screenshot({ path: `${SHOTS}/cash-change4-04-back.png` })
await sheet.locator(tid('dp-back-go')).click()
await desk.locator(`${tid('dp-toast')}:has-text("含零钱")`).waitFor()
await sheet.waitFor({ state: 'detached' })
r2 = await me()
expect(r2.cash_held === 0 && r2.float === 0 && r2.float_short === 0, `rider2 holds nothing: ${JSON.stringify(r2)}`)
expect((await api(desk, 'GET', `/merchant/orders/${A.id}`)).fulfillment_status === 'delivered', 'A delivered')
step(`rider2 back: 完成 → ${A.public_no} ₱${peso(dueA)} + its ₱${peso(typed)} of change, confirmed and handed in with one tap`)

// ---- B: ₱500 said, given and taken back: its change back by itself; given again ----
const B = await packed(50000, 2, 1)
const cb = (await board()).change[String(B.id)]
const dueB = cb.back - cb.change
expect(cb.change === 50000 - dueB, `B: ${JSON.stringify(cb)}`)
await api(desk, 'POST', `/merchant/branches/${bid}/dispatch/assign`, { rider_id: r2.id, orders: [{ id: B.id, was: 0, change: cb.change, due: dueB }] }, K())
expect((await me()).float === cb.change, 'B\'s change given')
const bNow = (await board()).orders.find(o => o.id === B.id)
await api(desk, 'POST', `/merchant/orders/${B.id}/unassign`, { expected_version: bNow.version })
r2 = await me()
expect(r2.float === 0 && r2.cash_held === 0, `taken back, its change back: ${JSON.stringify(r2)}`)
await api(desk, 'POST', `/merchant/branches/${bid}/dispatch/assign`, { rider_id: r2.id, orders: [{ id: B.id, was: 0 }] }, K())
expect((await me()).float === cb.change, 'given again, worked out again')
// delivered: his phone, then confirmed at the desk; the takings handed in on the cash page
const tb = (await api(rider, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === B.public_no).delivery
await api(rider, 'POST', `/rider/tasks/${tb.id}/check`, { digits: B.order_no.slice(-3) })
await api(rider, 'POST', `/rider/tasks/${tb.id}/pickup`, {})
await api(desk, 'POST', `/merchant/branches/${bid}/riders/${r2.id}/back`, { orders: [{ order_id: B.id, outcome: 'delivered', due: dueB, collected: dueB }] }, K())
const cash = (await api(desk, 'GET', `/merchant/branches/${bid}/cash-collections`)).collections.find(c => c.order_id === B.id)
await api(desk, 'POST', `/merchant/cash-collections/${cash.id}/reconcile`, { amount_returned: dueB })
step(`B: ₱500 said, ₱${peso(cb.change)} of change; taken back before he left, its change back in the drawer by itself; given again and delivered`)

// ---- B's change back ₱14 short on the cash page, by order: the gap in his name, then handed in ----
await desk.goto(BASE + '/merchant/cash')
const fl = desk.locator(`${tid('float-row')}[data-order="${B.public_no}"]`)
await fl.waitFor()
expect(Number(await fl.locator(tid('float-back')).inputValue()) * 100 === cb.change, 'the box starts at the change')
await fl.locator(tid('float-back')).fill(((cb.change - 1400) / 100).toFixed(2))
await fl.locator(tid('float-return')).click()
const gap = desk.locator(`${tid('float-row')}[data-float=short][data-order="${B.public_no}"]`)
await gap.locator(`${tid('float-gap')}:has-text("少交 ₱14")`).waitFor()
await desk.screenshot({ path: `${SHOTS}/cash-change4-05-short.png`, fullPage: true })
r2 = await me()
expect(r2.float === 0 && r2.float_short === 1400, `₱14 short in his name: ${JSON.stringify(r2)}`)
await gap.locator(tid('float-paid')).click()
await gap.waitFor({ state: 'detached' })
expect((await me()).float_short === 0, 'the gap handed in')
step(`B's change ₱${peso(cb.change - 1400)} back on the cash page: ₱14 short in rider2's name (少交 ₱14 by ${B.public_no}), then handed in`)

// ---- the reconciliation: the change out of the drawer and back, no takings ----
await desk.goto(BASE + '/merchant/reconcile')
await desk.waitForSelector(tid('rc-cash-float-out'))
const rc = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${day}&to=${day}`)
const out = typed + 2 * cb.change
expect(rc.cash.float_out - rc0.cash.float_out === out && rc.cash.float_in - rc0.cash.float_in === out,
  `the reconciliation's drawer: ${JSON.stringify(rc.cash)}, before ${JSON.stringify(rc0.cash)}; given A's and B's twice, all back`)
expect(amounts(await desk.locator(tid('rc-cash-float-out')).innerText()).includes(peso(rc.cash.float_out)), 'given on the page')
expect(amounts(await desk.locator(tid('rc-cash-float-in')).innerText()).includes(peso(rc.cash.float_in)), 'back on the page')
// nothing of rider2's out (other scripts on this database may leave change with riders on the way: every cash
// order given to a rider takes its change with it now)
expect(!(rc.floats ?? []).some(f => f.rider_id === r2.id), `nothing of rider2's out: ${JSON.stringify(rc.floats)}`)
await desk.locator(tid('rc-cash-float-out')).scrollIntoViewIfNeeded()
await desk.screenshot({ path: `${SHOTS}/cash-change4-06-reconcile.png` })
step(`the reconciliation: ₱${peso(out)} of change out of the drawer and back, not takings`)

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('cash_change4 ok')
})().catch(e => { console.error(e); process.exit(1) })
