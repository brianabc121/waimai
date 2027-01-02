// 商家拼单 as its customers see it (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ15–SJ24,
// SJ45, mockups 04–06): the store starts one to an office lobby (₱10 each,
// only 卤肉饭 and 冰柠檬茶, 5 teas at most) shown on its page; one not signed in
// finds it there, reads its page (where, when, the deadline, the fee, the
// goods), signs in from "我也要" and lands on the store's page in the run's
// mode: its bar, its goods only, its fee and minimum in the cart bar. The
// checkout has the run's place and time, nothing to choose, her name and
// how to find her; the delivery fee is the run's. Her order's page has the
// big 取餐号 01 and the run; the link now takes her to it. A second one is
// paid first: the checkout says so with no cash to choose, the order's page
// shows what is left to transfer and the store's GCash code; she sends a
// screenshot, and once the store says it came her page reads paid by
// itself. Every amount is the server's.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-run-customer.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
async function login(p, user) {
  await p.goto(BASE + '/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const call = (page, method, path, data, headers = {}) => page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
const api = async (page, method, path, data, headers) => {
  const r = await call(page, method, path, data, headers)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const staff = (page, method, path, data, headers = {}) => api(page, method, path, data, { 'X-Session': 'staff', ...headers })
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// signs in on the login page it was sent to, and waits to be sent on
async function signIn(p) {
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname !== '/account/login')
}
// a picture drawn in the page: a QR-like square (PNG) or a screenshot (JPEG)
const picture = async (page, type) => {
  const url = await page.evaluate((type) => {
    const c = document.createElement('canvas'); c.width = c.height = 240
    const x = c.getContext('2d'); x.fillStyle = '#fff'; x.fillRect(0, 0, 240, 240); x.fillStyle = '#123'
    for (let i = 0; i < 12; i++) for (let j = 0; j < 12; j++) if ((i * 7 + j * 3) % 5 < 2) x.fillRect(i * 20, j * 20, 20, 20)
    return c.toDataURL(type, 0.9)
  }, type)
  return Buffer.from(url.split(',')[1], 'base64')
}
const minor = (s) => { const m = String(s).replace(/,/g, '').match(/₱(\d+)(?:\.(\d\d))?/); if (!m) throw new Error('no amount in: ' + s); return Number(m[1]) * 100 + Number(m[2] ?? 0) }
const stamp = String(Date.now() % 100000)
const runs = []

const owner = await open({ width: 1280, height: 860 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati?lang=zh')
const bid = store.branch.id
const item = (name) => { const it = store.categories.flatMap(c => c.items).find(i => i.name === name); expect(it, 'the demo store sells ' + name); return it }
const rice = item('卤肉饭'), tea = item('冰柠檬茶')
// tomorrow at noon, Manila time
const day = new Date(Date.now() + 8 * 3600e3 + 86400e3).toISOString().slice(0, 10)
const start = (x) => staff(owner, 'POST', `/merchant/branches/${bid}/group-runs`, { serve_at: `${day}T12:00:00+08:00`, on_page: true, ...x },
  { 'Idempotency-Key': `grc-${x.mode}-${x.pay ?? 'any'}-${stamp}` })

try {
// ---- 1. a run to an office lobby, on the store's page ----
const place = `Ayala Tower One 大堂 ${stamp}`
const drop = await start({ mode: 'drop', place_name: place, place_line: 'Ayala Ave, Makati', place_lat: store.branch.lat + 0.004, place_lng: store.branch.lng + 0.003,
  fee: 1000, min_order: 0, need_orders: 2, items: [{ item_id: rice.id }, { item_id: tea.id, cap: 5 }], note: '中午 12 点送到大堂' })
runs.push(drop.id)

const ann = await open()
await ann.goto(BASE + '/mall/s/makati')
await ann.waitForSelector(`${tid('run-strip')}[href="/go/${drop.code}"]`)
const strip = await ann.innerText(`${tid('run-strip')}[href="/go/${drop.code}"]`)
expect(strip.includes(place) && strip.includes('11:00'), `the strip says where and the deadline: ${strip}`)
await shot(ann, 'grc-01-store-strip')
await ann.click(`${tid('run-strip')}[href="/go/${drop.code}"]`)
await ann.waitForSelector(`${tid('run-page')}[data-open]`)
expect((await ann.innerText(tid('rnp-title'))).includes(place), 'its page: where')
expect((await ann.innerText(tid('rnp-fee'))).includes('₱10'), 'its page: ₱10 each')
expect((await ann.innerText(tid('rnp-need'))).includes('还差 2 单'), 'its page: 2 orders to go ahead')
const items = await ann.innerText(tid('rnp-items'))
expect(items.includes('卤肉饭') && items.includes('冰柠檬茶') && items.includes('5'), `its page: the goods, 5 teas: ${items}`)
expect((await ann.innerText(tid('rnp-go'))).includes('登录后下单'), 'one not signed in signs in to order')
expect(!(await ann.innerText(tid('run-page'))).includes('发到广场'), 'its page does not offer the plaza (brian 2027-01-02)')
await shot(ann, 'grc-02-run-page')
step('the store\'s page lists the run; its page: the place, the deadline, ₱10 each, 2 to go ahead, only 卤肉饭 and 冰柠檬茶 (5 at most)')

// ---- 2. "我也要": signed in, the store's page in the run's mode ----
await ann.click(tid('rnp-go'))
await signIn(ann)
await ann.waitForURL(u => u.pathname === '/mall/s/makati' && u.searchParams.get('run') === drop.code)
await ann.waitForSelector(tid('run-banner'))
const banner = await ann.innerText(tid('run-banner'))
expect(banner.includes(place) && banner.includes('11:00') && banner.includes('还剩'), `the bar says the run: ${banner}`)
await ann.waitForSelector('.item')
const names = await ann.locator('.item').allInnerTexts()
expect(!names.some(n => n.includes('红烧牛肉面')) && names.some(n => n.includes('卤肉饭')), `only the run's goods: ${names.slice(0, 8).join(' / ')}`)
expect(await ann.locator(tid('run-strips')).count() === 0, 'no strips while ordering in one')
const hint = await ann.innerText('.hm-cart .sums .hint')
expect(hint.includes('每人配送费 ₱10'), `the cart bar says the run's fee: ${hint}`)
await ann.click('.item:has-text("卤肉饭") .stepper button.fill')
await ann.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await shot(ann, 'grc-03-store-run')
step('我也要 → signed in → the store\'s page with the run\'s bar, its goods only')

// ---- 3. the checkout: the run's place and time, her name and how to find her ----
await ann.click(tid('go-checkout-bar'))
await ann.waitForURL(u => u.pathname === '/mall/s/makati/checkout' && u.searchParams.get('run') === drop.code)
await ann.waitForSelector(tid('checkout-run'))
expect(await ann.locator(tid('service-toggle')).count() === 0 && await ann.locator(tid('when-now')).count() === 0, 'nothing to choose of the way or the time')
expect((await ann.innerText(tid('checkout-run-place'))).includes(place), 'the run\'s place')
expect((await ann.innerText(tid('checkout-run'))).includes('12:00'), 'the run\'s time')
await ann.fill(tid('co-run-name'), 'Ann')
await ann.fill(tid('co-run-find'), '15 楼 Globe 前台旁')
await ann.waitForSelector(tid('delivery-fee'))
expect(minor(await ann.innerText(tid('delivery-fee'))) === 1000, 'the delivery fee is the run\'s ₱10')
await ann.waitForSelector(tid('co-tender'))
await shot(ann, 'grc-04-checkout')
const due = minor(await ann.innerText(`${tid('checkout-total')} .line1 b`))
await ann.click(tid('place-order'))
await ann.waitForURL(u => u.pathname.startsWith('/o/'))
const tok = ann.url().split('/o/')[1].split(/[?#]/)[0]
await ann.waitForSelector(tid('order-run'))
expect((await ann.innerText(tid('order-run-no'))).includes('01'), 'the 取餐号 01')
expect((await ann.innerText(tid('order-run-state'))).includes('11:00'), 'made after the deadline')
const o = await api(ann, 'GET', `/customer/orders/${tok}`)
expect(o.totals.total === due && o.totals.delivery_fee === 1000 && o.address_note === '15 楼 Globe 前台旁' && o.customer_name === 'Ann',
  `the order: ${o.totals.total} vs ${due}, fee ${o.totals.delivery_fee}, note ${o.address_note}, name ${o.customer_name}`)
await shot(ann, 'grc-05-order')
step(`the checkout: the run's place and 12:00, nothing to choose, her name and how to find her, ₱10 delivery; her order is 取餐号 01 (${o.public_no})`)

// ---- 4. the link takes her to her order; the list has her ----
await ann.goto(BASE + `/go/${drop.code}`)
await ann.waitForSelector(tid('rnp-mine'))
expect((await ann.innerText(tid('rnp-mine'))).includes('01'), 'her number on the run\'s page')
expect((await ann.locator(`${tid('rnp-row')}.mine`).count()) === 1, 'her line in the list')
await ann.click(tid('rnp-mine'))
await ann.waitForURL(u => u.pathname === `/o/${tok}`)
await ann.goto(BASE + `/mall/s/makati?run=${drop.code}`)
await ann.waitForSelector(tid('run-banner'))
await ann.click('.item:has-text("卤肉饭") .stepper button.fill')
await ann.click(tid('go-checkout-bar'))
await ann.waitForURL(u => u.pathname === `/o/${tok}`)
step('the run\'s page shows her number and line; ordering in it again goes to her order (one each, more as 加单)')

// ---- 5. paid first: the checkout says so; the order's page takes a screenshot of a GCash transfer ----
const codes = (await staff(owner, 'GET', `/merchant/branches/${bid}/pay-codes`)).codes
const gc = codes[0]
const up = await owner.request.fetch(`${BASE}/api/v1/merchant/branches/${bid}/pay-codes/files`, { method: 'POST', data: await picture(owner, 'image/jpeg'),
  headers: { 'X-Requested-With': 'e2e', 'X-Session': 'staff', 'Content-Type': 'image/jpeg' } })
expect(up.ok(), 'the code is put up: ' + up.status())
await staff(owner, 'PUT', `/merchant/branches/${bid}/pay-codes/${gc.channel_id}`, { file_id: (await up.json()).id, holder: '马卡蒂小馆', account: '0917 000 0000' })
const first = await start({ mode: 'pickup', min_order: 0, pay: 'first' })
runs.push(first.id)
const cy = await open()
await cy.goto(BASE + `/go/${first.code}`)
await cy.waitForSelector(tid('rnp-pay'))
expect((await cy.innerText(tid('rnp-pay'))).includes('必须先付款'), 'its page says it is paid first')
await cy.click(tid('rnp-go'))
await signIn(cy)
await cy.waitForSelector(tid('run-banner'))
await cy.click('.item:has-text("卤肉饭") .stepper button.fill')
await cy.click(tid('go-checkout-bar'))
await cy.waitForSelector(tid('co-run-pay'))
expect(await cy.locator(tid('co-tender')).count() === 0 && (await cy.innerText(tid('co-paywith'))).includes('转账'), 'by transfer, no cash to choose')
await cy.fill('input[autocomplete=name]', 'Cy')
await shot(cy, 'grc-06-checkout-first')
await cy.click(tid('place-order'))
await cy.waitForURL(u => u.pathname.startsWith('/o/'))
const ctok = cy.url().split('/o/')[1].split(/[?#]/)[0]
await cy.waitForSelector(tid('order-run-pay'))
const mine = await api(cy, 'GET', `/customer/orders/${ctok}`)
expect(minor(await cy.innerText(tid('order-run-due'))) === mine.run_pay.due && mine.run_pay.due === mine.totals.total, 'what is left to transfer is the server\'s: all of it')
await cy.waitForFunction(() => { const i = document.querySelector('[data-testid=order-run-code]'); return i && i.complete && i.naturalWidth > 0 })
expect((await cy.innerText(tid('order-run-holder'))).includes('马卡蒂小馆'), 'the code\'s holder')
await cy.locator(tid('order-run-file')).setInputFiles({ name: 'shot.jpg', mimeType: 'image/jpeg', buffer: await picture(cy, 'image/jpeg') })
await cy.waitForSelector(tid('order-run-shot'))
await cy.fill(tid('order-run-ref'), 'GC-2002')
await shot(cy, 'grc-07-order-pay')
await cy.click(tid('order-run-send'))
await cy.waitForSelector(tid('order-run-sent'))
step('必须先付款: the checkout says transfer, no cash; the order\'s page has what is left (its total), the GCash code and holder; the screenshot is sent')

// ---- 6. the store says it came: her page reads paid by itself ----
const rows = (await staff(owner, 'GET', `/merchant/branches/${bid}/group-runs/${first.id}/orders`)).orders
await staff(owner, 'POST', `/merchant/branches/${bid}/group-runs/${first.id}/orders/${rows[0].order_id}/pay`, { ok: true, claim: rows[0].claim.id })
await cy.waitForSelector(tid('order-run-paid'), { timeout: 15000 })
expect(await cy.locator(tid('act-addon')).count() === 0, 'paid, it takes nothing more: no 加单')
await shot(cy, 'grc-08-order-paid')
step('the store says the transfer came: her order\'s page reads 已付清 without reloading, and has no 加单')
} finally {
  for (const id of runs) await call(owner, 'POST', `/merchant/branches/${bid}/group-runs/${id}/cancel`, { reason: 'e2e' }, { 'X-Session': 'staff' }).catch(() => null)
}

expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('group-run-customer: all good')
})().catch(e => { console.error(e); process.exit(1) })
