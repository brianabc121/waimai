// An outside courier written down, where whoever packs sees it (docs/COURIER_PICKUP_DESIGN.md §5.1, §6; brian
// 2026-12-31), in a real browser: the 全部订单 page's rider column says the platform and the rider as typed, a blue
// "等跑腿来取" tag stands in for "待交骑手", the rider bar puts it in 等取餐, the search finds it by the plate the
// courier gives, and a packed one is handed over from its row with the desk's sheet (what the courier hands over
// is the door's money less the fee the store pays in cash, PS13). On the kitchen's pass screen the courier's card
// is blue, the rider large, "货到付款，跑腿先交钱" (the board has no money), and 交给跑腿 opens the same sheet on the
// order read again with its money.
// Usage: BASE_URL=http://localhost:8080 node e2e/courier_list.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const uniq = String(Date.now()).slice(-7)
const four = uniq.slice(-4)
const amt = v => (v / 100).toFixed(2)

const ctx = await browser.newContext({ viewport: { width: 1600, height: 950 }, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
  ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
page.on('dialog', d => d.accept())
await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', 'owner1')
await page.fill('input[type=password]', 'demo1234')
await page.click('button.primary')
await page.waitForURL(u => !/\/login$/.test(u.pathname))
const shot = (name) => page.screenshot({ path: `${SHOTS}/${name}.png` })

const call = (method, path, body, headers = {}) => page.evaluate(async ([method, path, body, headers]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'fetch', ...headers },
    body: body ? JSON.stringify(body) : undefined, credentials: 'include' })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body, headers])
const key = () => ({ 'Idempotency-Key': 'cl-' + uniq + '-' + Math.random() })
const bid = String((await call('GET', '/auth/me')).body.roles[0].branch_id)
const menu = (await call('GET', `/merchant/branches/${bid}/menu`)).body
// bottled water needs no cooking: packed straight away
const item = menu.categories.flatMap(c => c.items).find(i => /瓶装水/.test(i.name))
expect(item, 'bottled water to order')

// a cash-on-delivery order taken at the desk, packed or not
async function place(n, pack) {
  const r = await call('POST', `/merchant/branches/${bid}/staff-orders`, {
    member: { phone: `+63917${uniq.slice(0, 5)}${n}${n}`, source: 'wechat', name: 'E2E 跑腿来取 ' + n, address_line: 'Ayala Tower One', lat: 14.5547, lng: 121.0244, pin_source: 'staff' },
    service_type: 'delivery', accept: true, items: [{ item_id: item.id, qty: 2 }] }, key())
  let o = r.body?.order
  expect(o?.payment_status === 'unpaid', 'cash on delivery: ' + JSON.stringify(r.body).slice(0, 300))
  if (pack) {
    const p = await call('POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
    expect(p.status === 200, 'packed: ' + JSON.stringify(p.body))
  }
  o = (await call('GET', `/merchant/orders/${o.id}`)).body
  return o
}
async function book(o, body) {
  const r = await call('POST', `/merchant/orders/${o.id}/courier`, body)
  expect(r.status === 200 && r.body.courier?.status === 'booked' && r.body.payment_status === 'unpaid', 'written down, nothing paid: ' + JSON.stringify(r.body).slice(0, 300))
  return r.body
}

// ---- A packed, Lalamove written down with its rider, the store paying a 10.00 fee in cash; B still cooking, no rider known ----
const fee = 1000
const plate = `NBC ${four}`
let A = await place(1, true)
A = await book(A, { service: 'Lalamove', rider: `Rico 0917 555 ${four} · ${plate}`, fee, fee_by: 'store_cash' })
const B = await book(await place(2, false), { service: 'GrabExpress', rider: '', fee_by: 'customer' })
const due = A.cash_due ?? A.due
expect(due > fee, `what is due at the door ${due} is more than the fee`)
step(`${A.public_no} packed with Lalamove coming, ${B.public_no} still cooking with GrabExpress coming`)

// ---- the 全部订单 page: the rider column, the tag, the button on the packed one ----
await page.goto(BASE + '/merchant/orders')
const rowA = page.locator(`tr.ord[data-order="${A.id}"]`), rowB = page.locator(`tr.ord[data-order="${B.id}"]`)
await rowA.locator(tid('ord-courier')).waitFor()
const cellA = (await rowA.locator(tid('ord-courier')).innerText()).replace(/\s+/g, ' ')
expect(/跑腿/.test(cellA) && /Lalamove/.test(cellA) && cellA.includes(plate) && /叫车/.test(cellA) && /等了 \d+ 分钟/.test(cellA), `A's rider column: ${cellA}`)
expect(await rowA.locator(tid('ord-courier-tag')).innerText() === '等跑腿来取', 'A tagged 等跑腿来取')
expect(await rowA.locator('.order-tags .tag', { hasText: '待交骑手' }).count() === 0, 'no 待交骑手 beside it')
expect(await rowA.locator(tid('ord-courier-hand')).isVisible(), 'A, packed, can be handed over from its row')
const cellB = (await rowB.locator(tid('ord-courier')).innerText()).replace(/\s+/g, ' ')
expect(/GrabExpress/.test(cellB) && /司机还没定/.test(cellB), `B's rider column: ${cellB}`)
expect(await rowB.locator(tid('ord-courier-tag')).count() === 1 && await rowB.locator(tid('ord-courier-hand')).count() === 0, 'B tagged, not packed: no button')
step('the rider column names the courier, the tag says 等跑腿来取, only the packed one has 交给跑腿')

// ---- the rider bar: both in 等取餐, "#n Lalamove · Rico" ----
const coming = page.locator(tid('orb-coming'))
await coming.waitFor()
expect(await page.locator(`${tid('orb-lane-wait')} ${tid('orb-coming')}`).count() === 1, 'the couriers coming are in 等取餐')
const chipA = (await coming.locator(`[data-order="${A.id}"]`).innerText()).replace(/\s+/g, ' ')
expect(/Lalamove · Rico/.test(chipA) && /等 \d+ 分/.test(chipA), `A's tag on the bar: ${chipA}`)
expect(await coming.locator(`[data-order="${B.id}"]`).count() === 1, 'B on the bar too')
await shot('courier-list-01-orders')
step(`the rider bar: ${chipA}`)

// ---- the search finds it by the plate as the courier says it, no space, small letters ----
await page.fill(tid('ord-search'), plate.replace(' ', '').toLowerCase())
await page.locator(`tr.ord:not([data-order="${A.id}"])`).first().waitFor({ state: 'detached', timeout: 5000 }).catch(() => {})
const found = await page.locator('tr.ord').evaluateAll(rs => rs.map(r => r.getAttribute('data-order')))
expect(found.length === 1 && found[0] === String(A.id), `the plate finds A alone: ${found}`)
await page.fill(tid('ord-search'), '')
step(`"${plate.replace(' ', '').toLowerCase()}" finds ${A.public_no}`)

// ---- 交给跑腿 from the row: the courier hands over what is due less the store's cash fee ----
await rowA.locator(tid('ord-courier-hand')).click()
const sheet = page.locator(tid('courier-hand-sheet'))
await sheet.waitFor()
expect(await sheet.locator(tid('courier-hand-take')).inputValue() === amt(due - fee), `the courier hands over ${amt(due - fee)} at first`)
expect(/Rico/.test(await sheet.locator(tid('courier-hand-who')).locator('..').innerText()), 'who should come: Rico')
await shot('courier-list-02-hand')
await sheet.locator(tid('courier-hand-go')).click()
await sheet.waitFor({ state: 'detached' })
await page.locator(tid('quick-done'), { hasText: 'Lalamove' }).waitFor()
let a = (await call('GET', `/merchant/orders/${A.id}`)).body
expect(a.payment_status === 'paid' && a.fulfillment_status === 'out_for_delivery' && a.courier?.status === 'active' && a.courier.fee_cash === fee,
  `A out with Lalamove, paid, the store paid ${fee} in cash: ${a.payment_status} ${a.fulfillment_status} ${JSON.stringify(a.courier)}`)
await rowA.locator(`${tid('ord-courier')}[data-status=active]`).waitFor()
expect(await rowA.locator(tid('ord-courier-tag')).count() === 0, 'out: no 等跑腿来取 tag')
expect((await rowA.locator(tid('ord-courier')).innerText()).includes(plate), 'out: the rider column still names the courier')
await page.locator(`${tid('orb-couriers')} [data-order="${A.id}"]`).waitFor()
step(`${A.public_no} handed over from its row: ${amt(due - fee)} taken, ${amt(fee)} out of the drawer, on the road with the couriers`)

// ---- the kitchen's pass: C packed with a courier coming, blue, the rider large, 交给跑腿 ----
let C = await place(3, true)
C = await book(C, { service: 'Lalamove', rider: `Ben ${four}`, fee: 0, fee_by: 'store_app' })
const dueC = C.cash_due ?? C.due
await page.goto(BASE + '/kitchen')
await page.click('[data-test=tab-out]')
const card = page.locator(`[data-k-order="${C.public_no}"]`)
await card.locator(tid('ks-courier')).waitFor()
expect(await card.locator('.ks-xh.cr').count() === 1 && /跑腿 Lalamove/.test(await card.locator('.ks-xwho').innerText()), 'a blue head: 跑腿 Lalamove')
expect((await card.locator(tid('ks-courier')).innerText()).includes(`Ben ${four}`), 'the rider large')
const meta = await card.locator(tid('ks-courier-meta')).innerText()
// the board carries no money: cash on delivery, that the courier pays first; how much is on the sheet
expect(/叫车/.test(meta) && meta.includes('货到付款，跑腿先交钱'), `when called and that the courier pays first: ${meta}`)
await shot('courier-list-03-kitchen')
await card.locator(tid('k-courier-hand')).click()
await page.locator(tid('courier-hand-sheet')).waitFor()
expect(await page.locator(tid('courier-hand-take')).inputValue() === amt(dueC), 'the store paid the fee in the app: the courier hands over all of it')
await page.locator(tid('courier-hand-go')).click()
await card.waitFor({ state: 'detached' })
const c = (await call('GET', `/merchant/orders/${C.id}`)).body
expect(c.payment_status === 'paid' && c.courier?.status === 'active' && !c.courier.fee_cash, `C handed over from the pass: ${c.payment_status} ${JSON.stringify(c.courier)}`)
step(`the pass: ${C.public_no}'s card blue with Ben, handed over from there`)

// leave nothing coming for the next scripts: B's courier did not come
await call('POST', `/merchant/orders/${B.id}/courier/cancel`, { job_id: B.courier.id, fee: 0 })

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
console.log('courier list e2e passed')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
