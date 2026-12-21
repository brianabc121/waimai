// The store's number of the day (docs/ORDER_SEQ_DESIGN.md): every goods order
// of the store takes the next number when the store takes it on, whatever
// brought it in: a staff pickup order accepted at once, one left waiting with
// no number until accepted, a Grab order, a table's first round (its second
// round keeps it) and a delivery; the number on the orders page (searched by
// #n, sorted by number), the kitchen, the dispatch desk and the customer's
// page ("取餐号", or the wait before acceptance); the reset time changed in the
// settings applies from the next business day.
// Usage: BASE_URL=http://localhost:8080 node e2e/orderseq.cjs   (needs seed data)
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

function watch(page) {
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
}
const context = (viewport) => browser.newContext({ viewport, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
  ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
async function open(user, viewport) {
  const page = await (await context(viewport)).newPage()
  watch(page)
  await page.goto(BASE + '/login')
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

const desk = await open('owner1', { width: 1440, height: 900 })
const bid = String((await api(desk, 'GET', '/auth/me')).roles[0].branch_id)
const menu = await api(desk, 'GET', `/merchant/branches/${bid}/menu`)
const items = menu.categories.flatMap(c => c.items)
const water = items.find(i => i.name === '瓶装水'), tea = items.find(i => i.name === '冰柠檬茶')
expect(water && tea, 'the demo store sells 瓶装水 and 冰柠檬茶')
const staffOrder = async (n, service_type, item, accept) => api(desk, 'POST', `/merchant/branches/${bid}/staff-orders`, {
  member: { phone: `+63918${uniq}`, source: 'wechat', name: `E2E 序号 ${n}`, address_line: `Tower ${uniq}, 6750 Ayala Ave`, address_unit: `${n}F`, lat: 14.5551, lng: 121.0248 },
  service_type, items: [{ item_id: item.id, qty: 1 }], accept,
}, { 'Idempotency-Key': `sq-${uniq}-${n}` })

// ---- a staff pickup order accepted at once takes the next number ----
const A = await staffOrder(1, 'pickup', water, true)
const n = A.order.day_seq
expect(Number.isInteger(n) && n >= 1, `an accepted order has a number: ${JSON.stringify(A.order.day_seq)}`)
expect(A.order.seq_today === true, 'taken today')
step(`${A.order.public_no} accepted at once: #${n}`)

// ---- one left waiting has none; the customer is told it comes with acceptance ----
const P = await staffOrder(2, 'pickup', tea, false)
expect(P.order.day_seq == null, 'an order waiting to be accepted has no number')
const cust = await (await context({ width: 390, height: 844 })).newPage()
watch(cust)
await cust.goto(`${BASE}/o/${P.access_token}`)
await cust.waitForSelector(`${tid('pickup-seq')}:has-text("接单后给你取餐号")`)
await cust.screenshot({ path: `${SHOTS}/sq-01-customer-waiting.png` })
const Pa = await api(desk, 'POST', `/merchant/orders/${P.order.id}/accept`, { expected_version: P.order.version })
expect(Pa.day_seq === n + 1, `accepted, it takes the next number: #${Pa.day_seq}, wanted #${n + 1}`)
await cust.reload()
await cust.waitForSelector(`${tid('pickup-seq')}:has-text("取餐号"):has-text("#${n + 1}")`)
await cust.screenshot({ path: `${SHOTS}/sq-02-customer-number.png` })
step(`${P.order.public_no} had no number while waiting; accepted it is #${n + 1}, the customer's 取餐号`)

// ---- a Grab order takes the same count ----
const plats = (await api(desk, 'GET', `/merchant/branches/${bid}/platforms`)).platforms
const grab = plats.find(p => p.name === 'Grab')
expect(grab, 'Grab sells in the demo store\'s country')
if (!grab.enabled) await api(desk, 'PUT', `/merchant/branches/${bid}/platforms`, { platforms: [{ platform_id: grab.id, enabled: true, shop_ref: '', round_step: 0 }] })
const G = (await api(desk, 'POST', `/merchant/branches/${bid}/platform-orders`, {
  platform_id: grab.id, platform_no: `GF-${uniq}`, customer_name: 'E2E Grab', items: [{ item_id: water.id, qty: 1 }],
}, { 'Idempotency-Key': `sq-${uniq}-grab` })).order
expect(G.day_seq === n + 2, `the Grab order is #${G.day_seq}, wanted #${n + 2}`)
step(`Grab ${G.public_no} is #${n + 2}: one count for the platforms too`)

// ---- a table: its first round takes the number, the second keeps it ----
const table = (await api(desk, 'POST', `/merchant/branches/${bid}/tables`, { name: `SQ${uniq.slice(-3)}`, active: true, area: '大厅', seats: 4 })).id
const bill = await api(desk, 'POST', `/merchant/tables/${table}/open`, { guests: 2, tags: [] })
expect(bill.order == null || bill.order.day_seq == null, 'a table opened with nothing ordered has no number')
const r1 = await api(desk, 'POST', `/merchant/table-sessions/${bill.session_id}/batches`, { items: [{ item_id: water.id, qty: 1 }] }, { 'Idempotency-Key': `sq-${uniq}-r1` })
expect(r1.order.day_seq === n + 3, `the table's first round is #${r1.order.day_seq}, wanted #${n + 3}`)
const r2 = await api(desk, 'POST', `/merchant/table-sessions/${bill.session_id}/batches`, { items: [{ item_id: tea.id, qty: 1 }] }, { 'Idempotency-Key': `sq-${uniq}-r2` })
expect(r2.order.day_seq === n + 3, 'its second round keeps the number')
const tables = (await api(desk, 'GET', `/merchant/branches/${bid}/tables`)).tables
expect(tables.find(x => x.id === table)?.session?.day_seq === n + 3, 'the tables list shows the table\'s number')
step(`table ${r1.order.table_name}: #${n + 3} from its first round, kept on the second`)

// ---- a delivery, packed, on the dispatch desk ----
const D = (await staffOrder(3, 'delivery', water, true)).order
expect(D.day_seq === n + 4, `the delivery is #${D.day_seq}, wanted #${n + 4}`)
await api(desk, 'POST', `/kitchen/orders/${D.id}/pack`, { bags: 1, manifest_version: D.manifest_version })
await desk.goto(BASE + '/merchant/dispatch')
await desk.locator(`[data-order="${D.public_no}"] ${tid('dp-seq')}:text-is("#${n + 4}")`).waitFor()
await desk.screenshot({ path: `${SHOTS}/sq-03-dispatch.png` })
step(`delivery ${D.public_no} is #${n + 4} on the dispatch desk`)

// ---- the orders page: the number on the card, found by #n, sorted by number ----
await desk.goto(BASE + '/merchant/orders')
await desk.locator(`${tid('ord-seq')}:text-is("#${n + 1}")`).first().waitFor()
await desk.fill(tid('ord-search'), `#${n + 2}`)
await desk.locator(`.ord ${tid('ord-seq')}:text-is("#${n + 2}")`).waitFor()
// the number first; a phone or member number with the same digits may follow
await desk.waitForFunction((want) => document.querySelector('.ord [data-testid=ord-seq]')?.textContent?.trim() === want, `#${n + 2}`)
await desk.click(`.ord:has(${tid('ord-seq')}:text-is("#${n + 2}"))`)
await desk.locator(`${tid('detail-seq')}:text-is("#${n + 2}")`).waitFor()
await desk.screenshot({ path: `${SHOTS}/sq-04-orders-search.png` })
await desk.click(tid('order-back')) // the order's window closed, back to the list
await desk.fill(tid('ord-search'), '')
await desk.click(tid('ord-sort-seq'))
// another day's number has its date on a line of its own under it: today's only
const seqs = await desk.locator(`.ord:not(:has(${tid('ord-seq-day')})) ${tid('ord-seq')}`).allTextContents()
const nums = seqs.map(s => /^#(\d+)$/.exec(s.trim())).filter(Boolean).map(m => Number(m[1]))
expect(nums.length >= 3, `today's numbers on the cards: ${seqs.join(' ')}`)
expect(nums.every((x, i) => !i || nums[i - 1] < x), `today's in number order: ${nums.join(' ')}`)
await desk.screenshot({ path: `${SHOTS}/sq-05-orders-by-number.png` })
await desk.click(tid('ord-sort-time'))
step(`orders page: #${n + 2} found by its number, the list sorted by number`)

// ---- the kitchen: the number big on the card ----
await desk.goto(BASE + '/kitchen')
await desk.locator(`${tid('k-seq')}:has-text("#${n + 1}")`).first().waitFor()
await desk.screenshot({ path: `${SHOTS}/sq-06-kitchen.png` })
step(`kitchen: ${P.order.public_no} under #${n + 1}`)

// ---- the reset time: a change applies from the next business day ----
const branchNow = async () => (await api(desk, 'GET', `/merchant/branches/${bid}/menu`)).branch
const branch0 = await branchNow()
const was = branch0.day_reset_time || '04:00'
const other = was === '05:00' ? '06:00' : '05:00'
await desk.goto(BASE + '/merchant/settings#set-numbers')
await desk.waitForSelector(tid('order-numbering'))
await desk.selectOption(tid('reset-time'), other)
await desk.click(tid('on-save'))
await desk.locator(`${tid('reset-next')}:has-text("${other}")`).waitFor()
await desk.locator(tid('order-numbering')).screenshot({ path: `${SHOTS}/sq-07-reset-next.png` })
const branch1 = await branchNow()
expect(branch1.day_reset_time === was && branch1.day_reset_next === other && branch1.day_reset_from, `still ${was} today, ${other} from the next business day: ${JSON.stringify([branch1.day_reset_time, branch1.day_reset_next, branch1.day_reset_from])}`)
const E = (await staffOrder(4, 'pickup', water, true)).order
expect(E.day_seq === n + 5, `today's numbers run on: #${E.day_seq}, wanted #${n + 5}`)
await desk.selectOption(tid('reset-time'), was)
await desk.click(tid('on-save'))
await desk.waitForSelector(tid('reset-next'), { state: 'detached' })
const branch2 = await branchNow()
expect(branch2.day_reset_time === was && !branch2.day_reset_next, 'back as it was, nothing waiting')
step(`reset at ${other} waits for the next business day, today's numbers run on (#${n + 5}); back to ${was}`)

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('order seq e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
