// A 商家拼单's paper in a real browser (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// SJ25, SJ26): a run to one place, Ann orders 卤肉饭 "不要葱" and 冰柠檬茶,
// Bob 卤肉饭 ×2, and it is closed now. On the run's page the kitchen's sum
// is 卤肉饭 ×3 with "不要葱 ×1" under it and 冰柠檬茶 ×1; 打印备餐单 opens
// the same list on paper with the numbers 01 02. 打印袋子标签 opens one label
// for each bag: the number big, the first letter of the name, where to find
// them, the goods with the note, what to take at the door (= what the run's
// list says is left to pay) and the order number's last 3 digits in a box for
// the rider; printing them records each order's ticket as printed. The
// order's own ticket says 拼单 01.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-run-print.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const watch = (page) => {
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 2 })
  // the browser's print dialog is not opened in a test: what it prints is the page
  await ctx.addInitScript(() => { window.print = () => window.dispatchEvent(new Event('beforeprint')) })
  return watch(await ctx.newPage())
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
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
async function customer() {
  const p = await open()
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/orders')}`)
  await p.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/orders')
  return p
}
const stamp = String(Date.now() % 100000)
// tomorrow at noon, Manila time
const day = new Date(Date.now() + 8 * 3600e3 + 86400e3).toISOString().slice(0, 10)
const text = async (loc) => (await loc.innerText()).replace(/\s+/g, ' ').trim()

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati?lang=zh')
const bid = store.branch.id
const item = (name) => { const it = store.categories.flatMap(c => c.items).find(i => i.name === name); expect(it, 'the demo store sells ' + name); return it }
const rice = item('卤肉饭'), tea = item('冰柠檬茶')
let run

try {
// ---- a run to one place, two orders, closed now ----
run = await staff(owner, 'POST', `/merchant/branches/${bid}/group-runs`, { mode: 'drop', place_name: `Ayala Tower One ${stamp}`, place_line: 'Ayala Ave, Makati',
  place_lat: 14.5547, place_lng: 121.0244, place_shelf: '一楼大堂前台左边', serve_at: `${day}T12:00:00+08:00`, fee: 1000 }, { 'Idempotency-Key': `grp-print-${stamp}` })
const order = async (p, name, items, note) => {
  const q = await api(p, 'POST', '/stores/makati/quotes', { group_run: run.id, items })
  return api(p, 'POST', '/stores/makati/orders', { quote_id: q.id, customer_name: name, address_note: note }, { 'Idempotency-Key': `grp-print-${name}-${stamp}` })
}
const ann = await customer(), bob = await customer()
const oa = await order(ann, 'Ann', [{ item_id: rice.id, qty: 1, note: '不要葱' }, { item_id: tea.id, qty: 1 }], '18 楼前台找我')
const ob = await order(bob, 'Bob', [{ item_id: rice.id, qty: 2 }], '')
await staff(owner, 'POST', `/merchant/branches/${bid}/group-runs/${run.id}/close`, {})
const list = (await staff(owner, 'GET', `/merchant/branches/${bid}/group-runs/${run.id}/orders`)).orders
expect(list.length === 2 && list.every(o => o.status === 'accepted'), 'both orders are accepted at the close: ' + JSON.stringify(list.map(o => o.status)))
const A = list.find(o => o.public_no === oa.public_no), B = list.find(o => o.public_no === ob.public_no)
expect(A.run_no === 1 && B.run_no === 2 && A.order_no.length === 20, 'the numbers 01 and 02')
step(`a run to one place: Ann 卤肉饭 不要葱 + 冰柠檬茶, Bob 卤肉饭 ×2, closed and accepted (01 ${A.public_no}, 02 ${B.public_no})`)

// ---- the run's page: the kitchen's sum with the note ----
await owner.goto(BASE + `/merchant/group-runs?id=${run.id}`)
await owner.waitForSelector(tid('gr-prep-row'))
const rows = owner.locator(`${tid('gr-prep')} ${tid('gr-prep-row')}`)
expect(await rows.count() === 2, 'two lines to make')
const r1 = await text(rows.nth(0)), r2 = await text(rows.nth(1))
expect(/卤肉饭/.test(r1) && /×3$/.test(r1) && /不要葱 ×1/.test(r1), 'rice ×3, its note under it: ' + r1)
expect(/冰柠檬茶/.test(r2) && /×1$/.test(r2) && !/×1 ×1/.test(r2), 'tea ×1: ' + r2)
await owner.locator(tid('gr-prep')).scrollIntoViewIfNeeded()
await shot(owner, 'grpr-01-desk-prep')
step('the run\'s page: 卤肉饭 ×3 with 不要葱 ×1 under it, 冰柠檬茶 ×1, and the two print buttons')

// ---- 打印备餐单 ----
const [prep] = await Promise.all([owner.context().waitForEvent('page'), owner.click(tid('gr-side-prep'))])
watch(prep)
await prep.setViewportSize({ width: 420, height: 800 })
await prep.waitForSelector(tid('rpr-prep-row'))
const pr = prep.locator(tid('rpr-prep-row'))
expect(await pr.count() === 2, 'the paper has the two lines')
expect(/卤肉饭.*不要葱 ×1.*×3/.test(await text(pr.nth(0))), 'the paper: rice with its note, ×3: ' + await text(pr.nth(0)))
const sheet = await text(prep.locator(tid('rpr-prep')))
expect(/2 单/.test(sheet) && /取餐号：01 02/.test(sheet) && sheet.includes(`Ayala Tower One ${stamp}`), 'the paper names the run, its 2 orders and their numbers: ' + sheet)
await shot(prep, 'grpr-02-prep-paper')
step('打印备餐单: the run, 2 单, 卤肉饭 不要葱 ×1 ×3, 冰柠檬茶 ×1, 取餐号 01 02')
await prep.close()

// ---- 打印袋子标签 ----
const [labels] = await Promise.all([owner.context().waitForEvent('page'), owner.click(tid('gr-side-labels'))])
watch(labels)
await labels.setViewportSize({ width: 420, height: 900 })
await labels.waitForSelector(tid('rpr-label'))
const lbl = labels.locator(tid('rpr-label'))
expect(await lbl.count() === 2, 'one label each')
for (const [i, o, name] of [[0, A, 'A**'], [1, B, 'B**']]) {
  const l = lbl.nth(i)
  expect(await l.getAttribute('data-no') === String(o.run_no), 'the labels go by number')
  expect((await text(l.locator(tid('rpr-no')))) === String(o.run_no).padStart(2, '0'), 'the number big')
  expect((await text(l.locator(tid('rpr-name')))) === name, `the first letter of the name: ${name}`)
  const pay = await text(l.locator(tid('rpr-pay')))
  const due = (o.due / 100).toLocaleString('en-US', { maximumFractionDigits: 2 })
  expect(!o.paid && pay.includes('到了收') && pay.replace(/,/g, '').includes(due.replace(/,/g, '')), `what to take = what is left to pay (${o.due}): ${pay}`)
  expect((await text(l.locator(tid('rpr-check-tail')))) === o.order_no.slice(-3), 'the order number\'s last 3 in a box')
}
const la = await text(lbl.nth(0))
expect(la.includes('18 楼前台找我') && la.includes('1 × 卤肉饭') && la.includes('不要葱') && la.includes('1 × 冰柠檬茶'), 'Ann\'s label: where, the goods and the note: ' + la)
const nf = await labels.locator(tid('rpr-no')).first().evaluate(el => parseFloat(getComputedStyle(el).fontSize))
expect(nf >= 48, 'the number is the biggest thing on the label: ' + nf)
await shot(labels, 'grpr-03-labels')
await labels.click(tid('rpr-print'))
for (const o of [A, B]) {
  let at = null
  for (let i = 0; i < 20 && !at; i++) {
    at = (await staff(owner, 'GET', `/merchant/orders/${o.order_id}`)).ticket_printed_at
    if (!at) await labels.waitForTimeout(250)
  }
  expect(at, `${o.public_no}'s ticket is recorded as printed`)
}
step('打印袋子标签: 01 A** and 02 B**, where to find them, the goods and the note, 到了收 = what is left, the last 3 digits boxed; printing records both tickets')
await labels.close()

// ---- the order's own ticket ----
await owner.goto(BASE + `/ticket/${A.order_id}`)
await owner.waitForSelector(tid('ticket-run'))
expect((await text(owner.locator(tid('ticket-run')))) === '拼单 01', 'the ticket says 拼单 01')
step('the order\'s ticket says 拼单 01')

expect(!errors.length, errors.join('\n'))
console.log('a group order\'s paper: all good')
} finally {
  if (run) await staff(owner, 'POST', `/merchant/branches/${bid}/group-runs/${run.id}/cancel`, { reason: 'e2e 结束' }).catch(() => null)
  await browser.close()
}
})().catch(e => { console.error(e); process.exit(1) })
