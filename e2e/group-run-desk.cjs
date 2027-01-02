// 商家拼单 in the back office (docs/MERCHANT_GROUP_ORDER_DESIGN.md §5, §8,
// §8.1, mockups 01 and 02): the owner puts up the store's GCash code under
// 设置 → 收款码, starts a group order to one place from 市场营销 → 拼单 (the
// place picked on the map, a fee each, 成团 at 2 orders, 40 at most) and gets
// its link and poster at once; two customers order on it (through the API:
// their pages come in the next batch) and the roster lists them by number
// with how to find them and what each pays at the door, the kitchen's sum
// beside it. Changed: the line and a larger limit save, the fee is locked.
// A second one is paid first: a customer's transfer screenshot is checked
// and said to have come, and the order reads paid. Postponed, then both are
// called off with a reason: no order stays. Every amount is the server's.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-run-desk.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
// a new customer, signed in
async function customer() {
  const p = await open()
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/orders')}`)
  await p.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/orders')
  return p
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
const stamp = String(Date.now() % 100000)
const runs = []

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati?lang=zh')
const bid = store.branch.id
const item = (name) => { const it = store.categories.flatMap(c => c.items).find(i => i.name === name); expect(it, 'the demo store sells ' + name); return it }
const rice = item('卤肉饭'), tea = item('冰柠檬茶')
const minor = (s) => { const m = String(s).replace(/,/g, '').match(/₱(\d+)(?:\.(\d\d))?/); if (!m) throw new Error('no amount in: ' + s); return Number(m[1]) * 100 + Number(m[2] ?? 0) }

try {
// ---- 1. the store's GCash code, under 设置 → 收款码 ----
await owner.goto(BASE + '/merchant/settings#set-paycodes')
await owner.waitForSelector(tid('pay-code'))
const code = owner.locator(tid('pay-code')).first()
const channel = Number(await code.getAttribute('data-channel'))
await code.locator(tid('pay-code-file')).setInputFiles({ name: 'gcash.png', mimeType: 'image/png', buffer: await picture(owner, 'image/png') })
await code.locator(tid('pay-code-img')).waitFor()
await code.locator(tid('pay-code-holder')).fill('马卡蒂小馆')
await code.locator(tid('pay-code-account')).fill('0917 000 0000')
await code.locator(tid('pay-code-save')).click()
await owner.waitForSelector(`${tid('pay-code')}[data-channel="${channel}"][data-has=true]`)
await owner.locator(tid('pay-codes')).scrollIntoViewIfNeeded()
await shot(owner, 'grd-01-pay-codes')
const codes = (await staff(owner, 'GET', `/merchant/branches/${bid}/pay-codes`)).codes
expect(codes.find(c => c.channel_id === channel)?.holder === '马卡蒂小馆', 'the code is kept with its holder')
step('设置 → 收款码: the GCash code is uploaded, made a JPEG and kept with the holder and the account')

// ---- 2. a group order to one place, from 市场营销 → 拼单 ----
await owner.goto(BASE + '/merchant/group-runs')
await owner.click(tid('gr-new'))
await owner.waitForSelector(tid('group-run-form'))
await owner.click(tid('grf-pick'))
await owner.locator(tid('pin-place')).first().click()
await owner.waitForSelector(tid('pin-confirm') + ':not([disabled])')
await owner.click(tid('pin-confirm'))
await owner.waitForSelector(tid('grf-line'))
const place = `Ayala Tower One 大堂 ${stamp}`
await owner.fill(tid('grf-name'), place)
await owner.fill(tid('grf-shelf'), '大堂前台左边的架子')
// tomorrow at noon, closing at 11
const days = await owner.locator(`${tid('grf-day')} option`).evaluateAll(os => os.map(o => o.value))
await owner.selectOption(tid('grf-day'), days[1])
await owner.fill(tid('grf-time'), '12:00')
expect(await owner.inputValue(tid('grf-ctime')) === '11:00', 'the deadline follows: an hour before')
await owner.fill(tid('grf-fee'), '10')
await owner.click(tid('grf-need-orders'))
await owner.fill(tid('grf-need-n'), '2')
await owner.fill(tid('grf-max'), '40')
await owner.fill(tid('grf-note'), '中午 12 点送到大堂，每人配送费只要 ₱10')
expect((await owner.innerText(tid('grf-card'))).includes(place), 'the card customers see has the place')
await shot(owner, 'grd-02-form')
await owner.click(tid('grf-go'))
await owner.waitForSelector(tid('gr-share-img'))
const link = await owner.getAttribute(tid('gr-share-img'), 'data-link')
expect(/\/go\/[a-z0-9]{8}$/.test(link), 'the link is the brand page\'s /go/<code>: ' + link)
expect(!(await owner.innerText(tid('gr-share'))).includes('发到广场'), 'the share sheet does not offer the plaza (brian 2027-01-02)')
await shot(owner, 'grd-03-share')
await owner.click(tid('gr-share-close'))
const one = owner.locator(tid('gr-run'))
const runId = Number(await one.getAttribute('data-id'))
runs.push(runId)
expect((await owner.innerText(tid('gr-state'))).includes('还差 2 单成团'), 'it needs 2 orders')
step(`拼单 → 发起拼单: a place picked on the map, ₱10 each, 成团 at 2, 40 at most; started, its poster and link (${link}) at once`)

// ---- 3. two customers order on it ----
const ann = await customer(), bob = await customer()
const order = async (p, name, items, note) => {
  const q = await api(p, 'POST', '/stores/makati/quotes', { group_run: runId, items })
  expect(q.run && q.totals, 'a quote of the run')
  return api(p, 'POST', '/stores/makati/orders', { quote_id: q.id, customer_name: name, address_note: note }, { 'Idempotency-Key': `grd-${name}-${stamp}` })
}
const oa = await order(ann, 'Ann', [{ item_id: rice.id, qty: 2 }], '15 楼 Globe 前台旁')
const ob = await order(bob, 'Bob', [{ item_id: tea.id, qty: 1 }, { item_id: rice.id, qty: 1 }], '9 楼')
await owner.waitForSelector(`${tid('gr-order')}[data-no="2"]`)
const rowA = owner.locator(`${tid('gr-order')}[data-no="1"]`)
expect((await rowA.innerText()).includes('15 楼 Globe 前台旁'), 'how to find Ann')
const annOrder = await api(ann, 'GET', `/customer/orders/${oa.access_token}`)
expect(minor(await rowA.locator('td.r').innerText()) === annOrder.totals.total, 'Ann pays her total')
expect((await rowA.innerText()).includes('到了付'), 'Ann pays at the door')
expect((await owner.innerText(tid('gr-state'))).includes('已成团'), 'two orders: it goes ahead')
const prep = await owner.locator(tid('gr-prep-row')).allInnerTexts()
expect(prep.some(x => x.includes('卤肉饭') && x.includes('×3')), 'the kitchen makes 3 卤肉饭: ' + prep.join(' / '))
await shot(owner, 'grd-04-roster')
step('two customers order on it: the roster lists 01 and 02 with how to find them and what each pays at the door; 已成团; the kitchen\'s sum is 卤肉饭 ×3')

// ---- 4. changed after people ordered: the line and more room yes, the fee no ----
await owner.click(tid('gr-edit'))
await owner.waitForSelector(tid('grf-locked'))
expect(await owner.locator(tid('grf-fee')).isDisabled(), 'the fee is locked once people ordered')
await owner.fill(tid('grf-max'), '50')
await owner.fill(tid('grf-note'), '中午 12 点送到大堂，还能再接 48 单')
await owner.click(tid('grf-go'))
await owner.waitForSelector(`${tid('gr-run')}[data-id="${runId}"]`)
await owner.waitForSelector(`${tid('gr-run')}:has-text("还能再接 48 单")`)
step('改 after two orders: the fee, place and condition are locked; the line and a larger limit (50) are saved')

// ---- 5. paid first: a transfer checked and said to have come ----
await owner.click(tid('gr-new'))
await owner.waitForSelector(tid('group-run-form'))
await owner.click(tid('grf-mode-pickup'))
await owner.selectOption(tid('grf-day'), days[1])
await owner.fill(tid('grf-time'), '12:30')
await owner.check(tid('grf-pay-first'))
await owner.click(tid('grf-go'))
await owner.waitForSelector(tid('gr-share-img'))
await owner.click(tid('gr-share-close'))
const firstId = Number(await owner.locator(tid('gr-run')).getAttribute('data-id'))
runs.push(firstId)
expect(firstId !== runId && (await owner.innerText(tid('gr-pay'))).includes('必须先付款'), 'the second one is paid first')
const cy = await customer()
const q = await api(cy, 'POST', '/stores/makati/quotes', { group_run: firstId, items: [{ item_id: rice.id, qty: 1 }] })
const oc = await api(cy, 'POST', '/stores/makati/orders', { quote_id: q.id, customer_name: 'Cy' }, { 'Idempotency-Key': `grd-cy-${stamp}` })
const mine = await api(cy, 'GET', `/customer/orders/${oc.access_token}`)
expect(mine.run_pay && mine.run_pay.due === mine.totals.total && mine.run_pay.ways.some(w => w.channel_id === channel), 'Cy owes it all, to the store\'s GCash')
const r = await cy.request.fetch(`${BASE}/api/v1/customer/orders/${oc.access_token}/run-pay/proofs`, { method: 'POST', data: await picture(cy, 'image/jpeg'),
  headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'image/jpeg' } })
expect(r.ok(), 'the screenshot is sent: ' + r.status())
const proof = (await r.json()).id
await api(cy, 'POST', `/customer/orders/${oc.access_token}/run-pay`, { channel_id: channel, proof_id: proof, ref: 'GC-1001', amount: mine.run_pay.due })
await owner.waitForSelector(`${tid('gr-order')}[data-no="1"] ${tid('gr-look')}`)
expect((await owner.innerText(tid('gr-waiting'))).trim().startsWith('1'), 'one transfer to check')
await owner.click(tid('gr-look'))
await owner.waitForSelector(tid('gr-claim-img'))
expect(minor(await owner.innerText(tid('gr-claim-amount'))) === mine.run_pay.due, 'the screenshot beside what is owed')
await shot(owner, 'grd-05-claim')
await owner.click(tid('gr-claim-ok'))
await owner.waitForSelector(`${tid('gr-order')}[data-no="1"][data-paid=true]`)
expect((await owner.innerText(`${tid('gr-order')}[data-no="1"] ${tid('gr-order-pay')}`)).includes('已付清'), 'the order reads paid')
await shot(owner, 'grd-06-paid')
const after = await api(cy, 'GET', `/customer/orders/${oc.access_token}`)
expect(after.payment_status === 'paid' && after.run_pay?.paid, 'Cy\'s order is paid')
step('必须先付款: Cy\'s screenshot of a GCash transfer is checked beside what is owed and said to have come; the order reads paid')

// ---- 6. postponed, then both called off ----
await owner.click(`${tid('gr-row')}[data-id="${runId}"]`)
await owner.waitForSelector(`${tid('gr-run')}[data-id="${runId}"]`)
await owner.click(tid('gr-postpone'))
await owner.fill(tid('gr-pp-time'), '12:30')
await owner.click(tid('gr-pp-go'))
await owner.waitForSelector(`${tid('gr-run')} h2:has-text("12:30")`)
step('推迟送达 to 12:30: the run says so')
for (const id of runs) {
  await owner.click(tid('gr-tab-open'))
  await owner.click(`${tid('gr-row')}[data-id="${id}"]`)
  await owner.waitForSelector(`${tid('gr-run')}[data-id="${id}"]`)
  await owner.click(tid('gr-cancel'))
  await owner.fill(tid('gr-cc-reason'), 'e2e 测试结束')
  await owner.click(tid('gr-cc-go'))
  await owner.waitForSelector(`${tid('gr-run')}[data-id="${id}"][data-status=cancelled]`)
}
runs.length = 0
for (const o of [oa, ob, oc]) {
  const p = o === oa ? ann : o === ob ? bob : cy
  const x = await api(p, 'GET', `/customer/orders/${o.access_token}`)
  expect(x.acceptance_status === 'rejected', `${x.public_no} is called off: ${x.acceptance_status}`)
}
expect((await owner.innerText(tid('gr-why'))).includes('e2e 测试结束'), 'the reason shows')
await shot(owner, 'grd-07-cancelled')
step('取消拼单 with a reason: every order is cancelled, the run lists under 已取消 with why')
} finally {
  // nothing of this run is left open for the scripts after it
  for (const id of runs) await call(owner, 'POST', `/merchant/branches/${bid}/group-runs/${id}/cancel`, { reason: 'e2e' }, { 'X-Session': 'staff' }).catch(() => null)
}

expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('group-run-desk: all good')
})().catch(e => { console.error(e); process.exit(1) })
