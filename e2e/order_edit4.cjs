// Parcel orders and home visits changed after ordering (docs/ORDER_EDIT_DESIGN.md
// §16.5, second batch below ①; rules GZ11, GZ12). At the seed's parcel
// forwarder (owner15), with a second delivery area 黎刹 at ₱250 and a second
// pickup point: a customer asks for one parcel to their door in 大马尼拉 (₱150)
// and one at 王彬街自提点. The desk moves the first to 黎刹 on the map, the
// fee and the amount ₱150 → ₱250 shown before saving, the old address kept on
// the panel and on the customer's page; it moves the second to the new point,
// and the customer, whose changes count at once, moves it back. At the
// seed's cleaning service (owner13), with a second area BGC at ₱150: a home
// visit booked for tomorrow is moved to BGC by the desk (₱100 → ₱150), the
// old address on the panel and on the customer's page; the customer changes
// the unit themselves.
// Usage: BASE_URL=http://localhost:8080 node e2e/order_edit4.cjs   (needs seed data, OTP_DEV_ECHO=true, GOOGLE_MAPS_API_KEY=stub)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { deskOrderId } = require('./lib.cjs')

const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
const pages = []
;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const stamp = Date.now().toString().slice(-7)
const H = { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' }

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1),
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  pages.push(page)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user) {
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
// a customer signed in by a new phone (the code comes back in dev); says the phone
async function customer(store, next) {
  const page = await open({ width: 390, height: 844 })
  const digits = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
  await page.goto(BASE + '/account/login?store=' + store + '&next=' + encodeURIComponent(next))
  await page.fill(tid('login-phone'), digits)
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname === next)
  return { page, phone: '+63' + digits }
}
// the API as the page's own session
async function api(page, method, path, data, more = {}) {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, headers: { ...H, ...more }, data })
  const text = await r.text()
  expect(r.ok(), `${method} ${path}: ${r.status()} ${text}`)
  return text ? JSON.parse(text) : {}
}
const shot = (page, name, full = false) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: full })
// the new place, picked on the map of the panel by its coordinates
async function pickAt(page, at) {
  await page.click(tid('oe-map'))
  await page.waitForSelector(tid('picker'))
  await page.fill(tid('pin-search'), at)
  await page.click(`${tid('picker')} ${tid('pin-place')}:has-text("${at}")`)
  await page.click(tid('pin-confirm') + ':not([disabled])')
  await page.waitForSelector(tid('picker'), { state: 'detached' })
}
// an option picked by the text it starts with (a point shows its address after it)
async function choose(page, sel, text) {
  await page.selectOption(sel, await page.locator(`${sel} option:has-text("${text}")`).first().getAttribute('value'))
}
const box = (n, s, w, e) => [[n, w], [n, e], [s, e], [s, w]]

try {
  // ---- the forwarder: a second area and a second pickup point ----
  const desk = await open({ width: 1440, height: 900 })
  await login(desk, 'owner15')
  const bid = (await api(desk, 'GET', '/auth/me')).roles[0].branch_id
  const P = `/merchant/branches/${bid}/parcel`
  const RIZAL = '黎刹 ' + stamp, POINT = '奎松自提点 ' + stamp
  await api(desk, 'POST', `/merchant/branches/${bid}/zones`, { name: RIZAL, fee: 25000, active: true, color: '#16a34a',
    polygon: box(14.6500, 14.5500, 121.1300, 121.2200) })
  await api(desk, 'POST', `${P}/points`, { name: POINT, address: 'Timog Ave 9, Quezon City', keep_days: 7, active: true })
  const store = await api(desk, 'GET', '/stores/parcel/parcel')
  const line = store.lines.find(l => l.name === '空运普货')

  // ---- a customer joins; two parcels come in; one to the door, one to the point ----
  const { page: cust, phone } = await customer('parcel', '/me/parcels/parcel')
  await api(cust, 'POST', '/stores/parcel/parcel/join', { name: 'E2E 改地址' })
  const T = [1, 2].map(i => `SFOE4${stamp}${i}`)
  await api(cust, 'POST', '/stores/parcel/parcel/forecast', { parcels: T.map(tr => ({ tracking: tr, goods: '衣服', qty: 1, goods_type: 'general' })) })
  const ids = []
  for (const tr of T) ids.push((await api(desk, 'POST', `${P}/inbound`, { tracking: tr, warehouse_id: line.warehouse_id, weight_g: 2000, shelf: 'E-04' })).id)
  const home = await api(cust, 'POST', '/customer/addresses', { contact_name: '林小姐', phone, place_name: 'Binondo Tower',
    lat: 14.6010, lng: 120.9760, unit: '7F' })
  const door = await api(cust, 'POST', '/stores/parcel/parcel/request', { parcel_ids: [ids[0]], line_id: line.id, how: 'delivery',
    address_id: home.id }, { 'Idempotency-Key': 'oe4-d-' + stamp })
  const seedPoint = (await api(desk, 'GET', `${P}/points`)).points.find(p => p.name === '王彬街自提点')
  const pick = await api(cust, 'POST', '/stores/parcel/parcel/request', { parcel_ids: [ids[1]], line_id: line.id, how: 'pickup',
    point_id: seedPoint.id }, { 'Idempotency-Key': 'oe4-p-' + stamp })
  step(`the customer asked for ${door.public_no} to Binondo Tower and ${pick.public_no} at 王彬街自提点`)
  // the customer got the order numbers only; the desk finds its own ids with them
  door.order_id = await deskOrderId(desk, BASE, { branch_id: bid, order_no: door.order_no })
  pick.order_id = await deskOrderId(desk, BASE, { branch_id: bid, order_no: pick.order_no })

  // ---- the desk moves the door one to 黎刹: ₱150 → ₱250 before saving ----
  await desk.goto(`${BASE}/merchant/parcel/orders?o=${door.order_id}`)
  await desk.waitForSelector(`${tid('panel-how')}:has-text("Binondo Tower")`)
  await desk.click(tid('parcel-edit'))
  await desk.waitForSelector(tid('oe-move'))
  expect(!(await desk.locator(tid('oe-note')).count()), 'a parcel keeps its note')
  await desk.click(tid('oe-move'))
  await pickAt(desk, '14.6000, 121.2000')
  await desk.waitForSelector(`${tid("oe-m-zone")}:has-text("黎刹")`)
  expect((await desk.locator(tid('oe-m-zone')).innerText()).includes('大马尼拉'), 'the area it was in')
  const fee = await desk.locator(tid('oe-m-fee')).innerText()
  expect(fee.includes('150') && fee.includes('250'), `the fee ₱150 → ₱250: ${fee}`)
  const total = await desk.locator(tid('oe-m-total')).innerText()
  expect(total.includes('150') && total.includes('250'), `the amount ₱150 → ₱250: ${total}`)
  expect(!(await desk.locator(tid('oe-fee-input')).count()), 'a parcel never asks for a typed fee')
  await desk.click(`${tid('oe-reasons')} [data-reason=call]`)
  await shot(desk, 'order-edit-20-parcel-move')
  await desk.click(tid('oe-save') + ':not([disabled])')
  await desk.waitForSelector(tid('oe-panel'), { state: 'detached' })
  await desk.waitForSelector(`${tid('panel-how')}:not(:has-text("Binondo Tower"))`)
  await desk.waitForSelector(`${tid('panel-old-address')}:has-text("Binondo Tower")`)
  await shot(desk, 'order-edit-21-parcel-moved')
  step(`${door.public_no} moved to 黎刹: ₱150 → ₱250 shown before saving, the old address kept`)

  // ---- the desk moves the other to the new point; nothing about money ----
  await desk.goto(`${BASE}/merchant/parcel/orders?o=${pick.order_id}`)
  await desk.waitForSelector(`${tid('panel-how')}:has-text("王彬街自提点")`)
  await desk.click(tid('parcel-edit'))
  await desk.waitForSelector(tid('oe-point'))
  expect(!(await desk.locator(tid('oe-move')).count()), 'a pickup has no address to move')
  await choose(desk, tid('oe-point'), POINT)
  expect(!(await desk.locator(tid('oe-money')).count()), 'another point moves no money')
  await desk.click(`${tid('oe-reasons')} [data-reason=message]`)
  await desk.click(tid('oe-save') + ':not([disabled])')
  await desk.waitForSelector(tid('oe-panel'), { state: 'detached' })
  await desk.waitForSelector(`${tid('panel-how')}:has-text("${POINT}")`)
  step(`${pick.public_no} moved to ${POINT} by the desk`)

  // ---- the customer moves it back themselves, at once ----
  await cust.goto(`${BASE}/o/${pick.access_token}`)
  await cust.waitForSelector(`${tid('act-self-edit')}:has-text("换自提点")`)
  await cust.click(tid('act-self-edit'))
  await cust.waitForSelector(`${tid('self-edit-mode')}[data-mode=direct]:has-text("改了马上生效")`)
  expect(!(await cust.locator(tid('self-edit-note')).count()), 'a parcel has no note to change')
  await cust.waitForSelector(`${tid('self-edit-sheet')}:has-text("取件人")`)
  await choose(cust, tid('self-edit-point'), '王彬街自提点')
  await shot(cust, 'order-edit-22-parcel-point')
  await cust.click(tid('self-edit-save') + ':not([disabled])')
  await cust.waitForSelector(`${tid('self-edit-done')}:has-text("已改好")`)
  await desk.reload()
  await desk.waitForSelector(`${tid('panel-how')}:has-text("王彬街自提点")`)
  step('the customer moved it back to 王彬街自提点 themselves, at once')

  // ---- the customer's page of the door one shows the old address ----
  await cust.goto(`${BASE}/o/${door.access_token}`)
  await cust.waitForSelector(`${tid('parcel-old-address')}:has-text("Binondo Tower")`)
  await shot(cust, 'order-edit-23-parcel-old')
  step('the customer sees the old address of the door one')

  // ---- the cleaning service: a second area, a home visit tomorrow ----
  const svc = await open({ width: 1440, height: 900 })
  await login(svc, 'owner13')
  const cid = (await api(svc, 'GET', '/auth/me')).roles[0].branch_id
  const BGC = 'BGC ' + stamp
  await api(svc, 'POST', `/merchant/branches/${cid}/zones`, { name: BGC, fee: 15000, active: true, color: '#16a34a',
    polygon: box(14.5600, 14.5400, 121.0500, 121.0650) })
  const menu = await api(svc, 'GET', '/stores/clean')
  const item = menu.categories.flatMap(c => c.items).find(i => i.name === '日常保洁')
  const rosa = (await api(svc, 'GET', '/stores/clean/booking')).staff.find(s => s.name === 'Rosa')
  const day = new Date(Date.now() + 86400e3).toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
  const { page: guest, phone: gphone } = await customer('clean', '/mall/s/clean')
  const visit = await api(svc, 'POST', `/merchant/branches/${cid}/service-orders`, { start: `${day}T14:00:00+08:00`, customer_name: 'Maya',
    lines: [{ guest: 1, item_id: item.id, staff_id: rosa.id }], member: { phone: gphone, name: 'Maya', source: 'phone' },
    where: 'home', address_line: 'Salcedo Place, 120 Tordesillas St', address_unit: '9F-901', lat: 14.5600, lng: 121.0200,
    force: true }, { 'Idempotency-Key': 'oe4-v-' + stamp })
  const vid = visit.order_id
  await svc.goto(`${BASE}/merchant/service-orders?day=${day}&o=${vid}`)
  await svc.waitForSelector(`${tid('svc-panel-home')}:has-text("Salcedo Place")`)
  await svc.click(tid('svc-edit'))
  await svc.waitForSelector(tid('oe-move'))
  await svc.click(tid('oe-move'))
  await pickAt(svc, '14.5500, 121.0580')
  await svc.waitForSelector(`${tid("oe-m-zone")}:has-text("BGC")`)
  const vfee = await svc.locator(tid('oe-m-fee')).innerText()
  expect(vfee.includes('上门费') && vfee.includes('100') && vfee.includes('150'), `the fee for coming ₱100 → ₱150: ${vfee}`)
  await svc.click(`${tid('oe-reasons')} [data-reason=call]`)
  await shot(svc, 'order-edit-24-visit-move')
  await svc.click(tid('oe-save') + ':not([disabled])')
  await svc.waitForSelector(tid('oe-panel'), { state: 'detached' })
  await svc.waitForSelector(`${tid("svc-panel-home")}:has-text("BGC")`)
  await svc.waitForSelector(`${tid('svc-panel-old-address')}:has-text("Salcedo Place")`)
  await shot(svc, 'order-edit-25-visit-moved')
  step(`the visit tomorrow moved to BGC: the fee for coming ₱100 → ₱150, the old address kept`)

  // ---- the guest sees the old address and changes the unit themselves ----
  const vtoken = visit.access_token
  await guest.goto(`${BASE}/o/${vtoken}`)
  await guest.waitForSelector(`${tid('svc-old-address')}:has-text("Salcedo Place")`)
  await guest.click(tid('act-self-edit'))
  await guest.waitForSelector(`${tid('self-edit-mode')}[data-mode=direct]`)
  await guest.waitForSelector(`${tid('self-edit-sheet')}:has-text("上门地址"):has-text("联系人")`)
  await guest.fill(tid('self-edit-unit'), '10F-1001')
  await guest.waitForSelector(`${tid('self-edit-money')}:has-text("上门费 ₱150 不变")`)
  await shot(guest, 'order-edit-26-visit-guest')
  await guest.click(tid('self-edit-save') + ':not([disabled])')
  await guest.waitForSelector(`${tid('self-edit-done')}:has-text("已改好")`)
  await guest.waitForSelector(`${tid('svc-home')}:has-text("10F-1001")`)
  step('the guest sees the old address and changes the unit to 10F-1001 at once')
} catch (e) {
  errors.push(String(e && e.stack || e))
  for (const [i, p] of pages.entries()) await shot(p, `order-edit4-fail-${i}`, true).catch(() => {})
}
await browser.close()
if (errors.length) {
  console.error(errors.join('\n'))
  process.exit(1)
}
console.log('order_edit4: all good')
})()
