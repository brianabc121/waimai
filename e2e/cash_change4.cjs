// The riders' change float (docs/CASH_CHANGE_DESIGN.md §5.4, batch 3; PRICING_CHECK.md LQ8–LQ10, samples
// LQ-S6, LQ-S7): the owner sets ₱1,000 handed back at the end of the shift; the desk sees rider2 has none
// yet and gives it from the dispatch desk; rider2 carries a cash order and is back: the desk confirms it,
// the sheet shows what was taken and the float apart, the float ticked to go back with it (the shift is
// over), counted ₱1 wrong first and refused, then all in one tap. Another float of ₱500 comes back ₱14
// short on the cash page: the gap in rider2's name, handed in after all. The reconciliation's drawer has
// the floats out and back, no takings from them. The customer said ₱2,000: the desk says the change this
// trip is more than rider2 holds, and his own page shows what he holds, the float apart (batch 3 part
// two). The settings are put back as they came.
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
const was = (await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)).float
// the store's day so far (a run before may have given floats today too)
const day = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })   // the demo store's day
const rc0 = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${day}&to=${day}`)
const me = () => api(desk, 'GET', `/merchant/branches/${bid}/dispatch`).then(b => b.riders.find(r => r.username === 'rider2'))
try {
  // ---- the owner: ₱1,000 a rider, back at the end of the shift, made up of ₱100 × 6 and ₱50 × 8 ----
  await desk.goto(BASE + '/merchant/dispatch')
  const settings = desk.locator(`${tid('dp-settings')} > summary`)
  await settings.click()
  await desk.click(tid('dp-float-set'))
  const set = desk.locator(tid('dp-float-settings'))
  await set.locator(tid('dp-float-default')).fill('1000')
  await set.locator('[data-return=shift]').click()
  for (const [v, n] of [['100', '6'], ['50', '8']]) {
    await set.locator('button:has-text("加一行")').click()
    const line = set.locator('.fl-row').last()
    await line.locator('input').nth(0).fill(v)
    await line.locator('input').nth(1).fill(n)
  }
  await set.locator(tid('dp-float-save')).click()
  await set.waitFor({ state: 'detached' })
  // the board is read again after saving: wait for the new amount, not the words (下班交回 may be there already)
  await until(async () => amounts(await desk.locator(tid('dp-float-set')).innerText({ timeout: 1000 })).includes(1000), 'the button says ₱1,000')
  expect((await desk.locator(tid('dp-float-set')).innerText()).includes('下班交回'), 'the button says 下班交回')
  await settings.click()
  step('the owner set the float: ₱1,000, back at the end of the shift, ₱100 × 6 + ₱50 × 8')

  // ---- rider2 has none yet; it is given on the cash page, beside taking it back (the queue no longer has it,
  // docs/DISPATCH_DESIGN.md §24) ----
  let r2 = await me()
  const before = { taken: r2.cash_taken }
  if (r2.float) {   // left by a run before: take it back first
    await api(desk, 'POST', `/merchant/branches/${bid}/riders/${r2.id}/float/return`, { returned: r2.float }, K())
    await desk.reload()
  }
  await desk.goto(BASE + '/merchant/cash')
  const pick = desk.locator(tid('float-give-rider'))
  await pick.locator(`option[value="${r2.id}"]:has-text("还没领零钱")`).waitFor({ state: 'attached' })
  await pick.selectOption(String(r2.id))
  await desk.locator(tid('float-give')).click()
  const give = desk.locator(tid('dp-float-sheet'))
  expect(Number(await give.locator(tid('dp-float-amount')).inputValue()) === 1000, 'the store\'s ₱1,000 by default')
  await give.locator('.fl-mix:has-text("× 6")').waitFor()
  await desk.screenshot({ path: `${SHOTS}/cash-change4-01-give.png` })
  await give.locator(tid('dp-float-go')).click()
  await desk.locator(`${tid('float-note')}:has-text("零钱")`).waitFor()
  r2 = await me()
  expect(r2.float === 100000 && !r2.no_float && r2.cash_held === before.taken + 100000, `rider2 holds the float: ${JSON.stringify(r2)}`)
  await desk.locator(`${tid('float-row')}[data-float=out]:has-text("${r2.display_name}")`).waitFor()
  await pick.locator(`option[value="${r2.id}"]:has-text("零钱 ₱1,000")`).waitFor({ state: 'attached' })
  step('rider2 had no float yet: ₱1,000 given on the cash page, listed there to take back')

  // ---- a cash order, packed, given to rider2 and on its way ----
  const menu = await api(desk, 'GET', `/merchant/branches/${bid}/menu`)
  const water = menu.categories.flatMap(c => c.items).find(i => i.name === '瓶装水')
  const zone = menu.zones.find(z => z.name === '马卡蒂 CBD')
  const A = (await api(desk, 'POST', `/merchant/branches/${bid}/staff-orders`, {
    member: { phone: `+63918${uniq}`, source: 'wechat', name: 'E2E 零钱', address_line: `Tower ${uniq}, 6750 Ayala Ave`, address_unit: '9F', lat: 14.5551, lng: 121.0248 },
    service_type: 'delivery', zone_id: zone.id, items: [{ item_id: water.id, qty: 2 }], accept: true, cash_tender: 200000 }, K())).order
  await api(desk, 'POST', `/kitchen/orders/${A.id}/pack`, { bags: 1, manifest_version: A.manifest_version })
  await api(desk, 'POST', `/merchant/branches/${bid}/dispatch/assign`, { rider_id: r2.id, orders: [{ id: A.id, was: 0 }] }, K())
  // the customer said ₱2,000: more change to give than rider2 holds, said on the desk (not refused)
  r2 = await me()
  const owe = (await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)).orders.find(o => o.id === A.id)
  expect(r2.trip_change === 200000 - (owe.cash_due ?? owe.due) && r2.trip_change > r2.cash_held, `the change this trip: ${JSON.stringify(r2)}`)
  // said under the rider picked on the dispatch desk (it was on his card in the queue, docs/DISPATCH_DESIGN.md §24)
  await desk.goto(BASE + '/merchant/dispatch')
  await desk.locator(`${tid('dp-rider')} option[value="${r2.id}"]`).waitFor({ state: 'attached' })
  await desk.selectOption(tid('dp-rider'), String(r2.id))
  const hint = desk.locator(`${tid('dp-warn')}:has-text("找零")`)
  await hint.waitFor()
  const said = await hint.innerText()
  expect(JSON.stringify(amounts(said.slice(said.indexOf('找零')))) === JSON.stringify([peso(r2.trip_change), peso(r2.cash_held)]), `the change and what he holds: ${said}`)
  await desk.screenshot({ path: `${SHOTS}/cash-change4-05-trip-change.png` })
  // on his phone: what he holds, the float apart
  await rider.goto(BASE + '/work')
  const mine = rider.locator(tid('rider-mycash'))
  await until(async () => amounts(await mine.locator(tid('rider-mycash-held')).innerText({ timeout: 1000 }))[0] === peso(r2.cash_held),
    'his page: what he holds')
  expect(amounts(await mine.locator(tid('rider-mycash-parts')).innerText())[1] === 1000, 'his page: the float apart')
  await rider.screenshot({ path: `${SHOTS}/cash-change4-06-my-cash.png` })
  step(`the customer said ₱2,000: 这趟要找零 ₱${peso(r2.trip_change)} under rider2 on the desk; his page says he holds ₱${peso(r2.cash_held)}, ₱1,000 of it the float`)
  const task = (await api(rider, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === A.public_no).delivery.id
  // at the counter he types the last 3 digits on the ticket (docs/HANDOFF_CHECK_DESIGN.md §5.3)
  const checked = await api(rider, 'POST', `/rider/tasks/${task}/check`, { digits: A.order_no.slice(-3) })
  expect(checked.ok, `the ticket checks: ${JSON.stringify(checked)}`)
  await api(rider, 'POST', `/rider/tasks/${task}/pickup`, {})
  const row = desk.locator(`[data-order="${A.public_no}"]`)
  await row.and(desk.locator('[data-col=right]')).waitFor()
  const due = (await api(desk, 'GET', `/merchant/branches/${bid}/dispatch`)).orders.find(o => o.id === A.id)
  const take = due.cash_due ?? due.due
  expect(due.payment_status === 'unpaid' && take > 0, `${A.public_no} is cash on delivery`)
  step(`${A.public_no} (₱${peso(take)} at the door) on its way with rider2`)

  // ---- back at the store: confirmed, then all handed in, the float with it ----
  await desk.locator(`[data-group="${r2.display_name}"]`).locator(tid('dp-back')).click()
  const sheet = desk.locator(tid('dp-back-sheet'))
  await sheet.locator(`[data-back="${A.public_no}"]`).waitFor()
  await sheet.locator(tid('dp-back-go')).click()
  await sheet.locator(tid('dp-back-held')).waitFor()
  r2 = await me()
  expect(r2.cash_taken === before.taken + take && r2.float === 100000 && r2.cash_held === r2.cash_taken + 100000,
    `rider2 holds the takings and the float: ${JSON.stringify(r2)}`)
  expect(amounts(await sheet.locator(tid('dp-back-taken')).innerText())[0] === peso(r2.cash_taken), 'the takings apart')
  expect(amounts(await sheet.locator(tid('dp-back-float')).innerText())[0] === 1000, 'the float apart')
  // the end of the shift: not ticked unless said
  expect(!(await sheet.locator(tid('dp-back-with-float')).isChecked()), 'back at the end of the shift: the float stays unless ticked')
  expect(amounts(await sheet.locator(tid('dp-back-held')).innerText()).includes(peso(r2.cash_taken)), 'the takings alone to hand in')
  await sheet.locator(tid('dp-back-with-float')).check()
  expect(amounts(await sheet.locator(tid('dp-back-held')).innerText()).includes(peso(r2.cash_held)), 'with the float: all he holds')
  await sheet.locator(tid('dp-back-counted')).fill(((r2.cash_held - 100) / 100).toFixed(2))
  await sheet.locator(tid('dp-back-hand-in')).click()
  await sheet.locator(`${tid('dp-back-diff')}:has-text("差 ₱1，")`).waitFor()
  await desk.screenshot({ path: `${SHOTS}/cash-change4-02-back.png` })
  await sheet.locator(tid('dp-back-counted')).fill((r2.cash_held / 100).toFixed(2))
  await sheet.locator(tid('dp-back-hand-in')).click()
  await desk.locator(`${tid('dp-toast')}:has-text("含零钱")`).waitFor()
  await sheet.waitFor({ state: 'detached' })
  r2 = await me()
  expect(r2.cash_held === 0 && r2.float === 0 && r2.float_short === 0, `rider2 holds nothing: ${JSON.stringify(r2)}`)
  await rider.reload()
  await until(async () => !(await rider.locator(tid('rider-mycash')).count()), 'his page: nothing held')
  step(`rider2 back: ${A.public_no} confirmed, ₱${peso(take)} and the ₱1,000 float handed in with one tap (₱1 wrong refused first)`)

  // ---- ₱500 more, back ₱14 short on the cash page: the gap in his name, then handed in ----
  await api(desk, 'POST', `/merchant/branches/${bid}/riders/${r2.id}/float`, { amount: 50000 }, K())
  await desk.goto(BASE + '/merchant/cash')
  const fl = desk.locator(`${tid('float-row')}:has-text("${r2.display_name}")`)
  await fl.waitFor()
  expect(Number(await fl.locator(tid('float-back')).inputValue()) === 500, 'the box starts at the float')
  await fl.locator(tid('float-back')).fill('486')
  await fl.locator(tid('float-return')).click()
  const gap = desk.locator(`${tid('float-row')}[data-float=short]:has-text("${r2.display_name}")`)
  await gap.locator(`${tid('float-gap')}:has-text("少交 ₱14")`).waitFor()
  await desk.screenshot({ path: `${SHOTS}/cash-change4-03-short.png`, fullPage: true })
  r2 = await me()
  expect(r2.float === 0 && r2.float_short === 1400, `₱14 short in his name: ${JSON.stringify(r2)}`)
  await gap.locator(tid('float-paid')).click()
  await gap.waitFor({ state: 'detached' })
  expect((await me()).float_short === 0, 'the gap handed in')
  step('₱500 more, ₱486 back on the cash page: ₱14 short in rider2\'s name (少交 ₱14 on the cash page), then handed in')

  // ---- the reconciliation: the floats out of the drawer and back, no takings ----
  await desk.goto(BASE + '/merchant/reconcile')
  await desk.waitForSelector(tid('rc-cash-float-out'))
  const rc = await api(desk, 'GET', `/merchant/branches/${bid}/reconcile?from=${day}&to=${day}`)
  expect(rc.cash.float_out - rc0.cash.float_out === 150000 && rc.cash.float_in - rc0.cash.float_in === 150000,
    `the reconciliation's drawer: ${JSON.stringify(rc.cash)}, before ${JSON.stringify(rc0.cash)}; given ₱1,000 + ₱500, back ₱1,000 + ₱486 + ₱14`)
  expect(amounts(await desk.locator(tid('rc-cash-float-out')).innerText()).includes(peso(rc.cash.float_out)), 'given on the page')
  expect(amounts(await desk.locator(tid('rc-cash-float-in')).innerText()).includes(peso(rc.cash.float_in)), 'back on the page')
  expect(!(await desk.locator(tid('rc-float-owed')).count()), 'nothing out')
  await desk.locator(tid('rc-cash-float-out')).scrollIntoViewIfNeeded()
  await desk.screenshot({ path: `${SHOTS}/cash-change4-04-reconcile.png` })
  step('the reconciliation: ₱1,500 of float out of the drawer and ₱1,500 back, not takings')
} finally {
  // the settings as they came
  await api(desk, 'PUT', `/merchant/branches/${bid}/dispatch/settings`, { float: { default: was.own, return: was.return, mix: was.mix } }).catch(() => null)
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('cash_change4 ok')
})().catch(e => { console.error(e); process.exit(1) })
