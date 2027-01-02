// The open API's pushed orders, batch 5 (docs/OPEN_API_DESIGN.md §5.3, §5.4,
// §7, §9.2, mockups 05, 06, 12), in a real browser, at a merchant of its own,
// with the delivery platform's server played from here (a callback receiver
// on this machine; the API runs with WEBHOOK_LOCAL=true):
//  - the platform's 开放平台 › 接入方: a partner made for Grab with its
//    callback address, the client secret and the callback secret shown once;
//    测试回调 gets through, signed with that secret;
//  - the owner's 开放接口 › 外卖平台接入: Grab not connected; a binding code
//    after the password, 8 characters (ABCD-EFGH), 30 minutes; the partner connects with
//    it and the shop's number shows;
//  - three orders pushed: one as priced, one whose customer paid ₱0.50 less
//    (金额不符), one with an item we do not know (未对应); the list, its
//    filters and today's numbers; the order desk shows where it came from,
//    the platform's amount and the difference, the line not matched;
//  - the item matched to ours: the order's line is ours now, the number known;
//  - 对账 lists the order whose amount differs;
//  - an order the store delivers itself (docs/PLATFORM_ORDER_CHANGES_DESIGN.md
//    §5): refused (422 STORE_DELIVERY_OFF) until the owner turns on 本店配送的单
//    for the platform; then taken with its delivery fee in the total, and the
//    order desk shows 商家配送, the address, the number and its 转接码;
//  - the platform changes that order's address and fee (§6): the desk has the
//    new address, the one before, and the change as the platform's;
//  - the platform's rider in full (§8): the number, the plate, when they are
//    due; another rider sent for a packed order puts a bar before the desk
//    (知道了), the order keeps who came before and says whom to hand it to;
//  - the platform changes an order it pushed (§7): the whole order again with
//    its version number; the desk is told in red what was added and the new
//    amount until 知道了, the order keeps the change; a credit (平台补款) shows on
//    the order, and its number is not taken twice with another amount;
//  - the platform's 调用监控 › 平台推单: the partner's numbers, the order as it
//    came; 接入方 lists the order that differs and the callback sent for an
//    item sold out; paused with a reason, the push is refused; its own limit
//    for pushes set from 单独调 on 额度规则.
// Usage: BASE_URL=http://localhost:8080 node e2e/open_platform.cjs   (API with WEBHOOK_LOCAL=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const http = require('node:http')
const crypto = require('node:crypto')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const SOFT = process.env.SOFT === '1'
const failed = []
let parts = 0
const part = async (name, fn) => {
  parts++
  try { await fn() } catch (e) {
    if (!SOFT) throw e
    failed.push(name)
    console.log(`✗ ${name}: ${String(e.message).split('\n')[0]}`)
  }
}

// ---- the platform's callback receiver ----
const got = []
const receiver = http.createServer((req, res) => {
  const chunks = []
  req.on('data', c => chunks.push(c))
  req.on('end', () => {
    const raw = Buffer.concat(chunks).toString('utf8')
    got.push({ path: req.url, headers: req.headers, raw, body: JSON.parse(raw || 'null') })
    res.writeHead(204)
    res.end()
  })
})
await new Promise(r => receiver.listen(0, '127.0.0.1', r))
const HOOK = `http://127.0.0.1:${receiver.address().port}/cb`
function signedBy(g, secret) {
  const key = Buffer.from(secret.replace(/^whsec_/, ''), 'base64')
  const want = crypto.createHmac('sha256', key).update(`${g.headers['webhook-id']}.${g.headers['webhook-timestamp']}.${g.raw}`).digest('base64')
  return String(g.headers['webhook-signature']).split(' ').includes('v1,' + want)
}

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  if (SOFT) page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user) {
  await page.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !/\/login/.test(u.pathname))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
// the platform's own server, from here
let token = ''
async function platform(method, path, body) {
  const r = await fetch(BASE + '/platform/v1' + path, { method, headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) },
    body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const until = async (what, fn, ms = 15000) => {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v) return v
    if (Date.now() > end) throw new Error('waited for ' + what)
    await new Promise(r => setTimeout(r, 250))
  }
}

const tag = String(Date.now()).slice(-5)
const OWNER = `e2epf${tag}`
const PARTNER = `E2E 聚合 ${tag}`
const SHOP = `GF-${tag}`

// ---- a merchant of its own: a tea with a code, Grab on; the owner signed in with two steps ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 推单 ${tag}`, branch_name: '总店', slug: `e2epf-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
const bid = m.branch_id
const B = `/merchant/branches/${bid}`

const desk = await open({ width: 1440, height: 900 })
await login(desk, OWNER)
must(await api(desk, 'POST', `${B}/features/open_api`, { on: true }), '商家 API on')
await desk.goto(BASE + '/merchant/open-api')
await desk.click(tid('oa-two-step-open'))
await desk.click(tid('two-step-start'))
await until('the code', async () => (await desk.inputValue(tid('two-step-code'))).length === 6)
await desk.fill(tid('two-step-password'), 'demo1234')
await desk.click(tid('two-step-save'))
await desk.click(tid('backup-codes-done'))
await desk.locator('.drawer-mask').click({ position: { x: 5, y: 5 } })
await desk.locator(tid('oa-two-step')).waitFor({ state: 'detached' })
const cat = must(await api(desk, 'POST', `${B}/categories`, { name: '饮品' }), 'a category')
const tea = must(await api(desk, 'POST', `${B}/items`, { category_id: cat.id, name: '柠檬茶', code: 'T1', price: 6900, published: true,
  pickup_available: true, delivery_available: true }), 'the tea')
const jelly = must(await api(desk, 'POST', `${B}/items`, { category_id: cat.id, name: '椰子冻', code: 'J2', price: 4500, published: true,
  pickup_available: true, delivery_available: true }), 'the jelly')
const grab = must(await api(desk, 'GET', `${B}/platforms`), 'the platforms').platforms.find(p => p.prefix === 'Grab')
if (!grab) throw new Error('no Grab for the store')
must(await api(desk, 'PUT', `${B}/platforms`, { platforms: [{ platform_id: grab.id, enabled: true, round_step: 0 }] }), 'Grab on')

let clientId = '', clientSecret = '', cbSecret = ''
const orders = {}

await part('the platform makes a partner; both secrets once; 测试回调 comes signed', async () => {
  await admin.goto(BASE + '/admin/open-partners')
  await admin.click(tid('op-new'))
  await admin.fill(tid('op-name'), PARTNER)
  await admin.fill(tid('op-contact'), 'ops@partner.example')
  await admin.click(`${tid('op-platforms')} [data-platform="${grab.name}"]`)
  await admin.fill(tid('op-callback'), HOOK)
  await admin.click(tid('op-save'))
  clientSecret = (await admin.locator(tid('op-secret-client')).textContent()).trim()
  cbSecret = (await admin.locator(tid('op-secret-callback')).textContent()).trim()
  if (!/^whsec_/.test(cbSecret) || clientSecret.length < 20) throw new Error(`secrets ${clientSecret} ${cbSecret}`)
  clientId = (await admin.locator(tid('op-client-id')).textContent()).trim()
  await admin.locator(`${tid('op-list')} [data-partner="${PARTNER}"]`).waitFor()
  await shot(admin, 'opf01-partner-made')
  await admin.click(tid('op-shown-done'))
  await admin.click(tid('op-cb-test'))
  await admin.locator(`${tid('op-cb-tested')}.ok`).waitFor()
  const g = await until('callback.test', async () => got.find(x => x.body?.type === 'callback.test'))
  if (!signedBy(g, cbSecret)) throw new Error('the test is not signed with the callback secret')
  step('partner made: client and callback secrets shown once, 测试回调 signed')
})

await part('the owner gives a binding code; the platform connects with it', async () => {
  token = must(await platform('POST', '/oauth/token', { client_id: clientId, client_secret: clientSecret }), 'the token').access_token
  await desk.goto(BASE + '/merchant/open-api?tab=platforms')
  const row = desk.locator(`${tid('pp-shops')} tr[data-platform="${grab.name}"]`)
  await row.locator(tid('pp-not-bound')).waitFor()
  await row.locator(tid('pp-code')).click()
  await desk.fill(tid('pp-password'), 'demo1234')
  await desk.click(tid('pp-make'))
  // 8 characters, shown as ABCD-EFGH; the platform may send it either way
  const code = (await desk.locator(tid('pp-code-shown')).textContent()).trim()
  if (!/^[0-9A-Z]{4}-[0-9A-Z]{4}$/.test(code)) throw new Error('the code: ' + code)
  await shot(desk, 'opf02-binding-code')
  must(await platform('POST', '/bindings', { code, shop_ref: SHOP }), 'the binding')
  await desk.click(tid('pp-sheet-done'))
  await desk.reload()
  await desk.locator(`${tid('pp-shops')} tr[data-platform="${grab.name}"] ${tid('pp-shop-ref')}`).filter({ hasText: SHOP }).waitFor()
  step('binding code made after the password; the shop connected shows its number')
})

await part('three orders pushed: as priced, ₱0.50 short, an item we do not know', async () => {
  const push = (no, items, paid) => platform('POST', '/orders', { platform_order_no: no, shop_ref: SHOP, customer: { name: 'A***' }, items, customer_paid: paid })
  // order_id is our order number (订单编号, 20 digits); the store's desk
  // finds the order by it (docs/ORDER_NO_DESIGN.md §6.4)
  const ours = async (r, what) => {
    const no = must(r, what).data.order_id
    if (!/^\d{20}$/.test(no)) throw new Error(`${what}: order_id ${no}`)
    const hit = must(await api(desk, 'GET', `${B}/order-lookup?q=${no}`), `${what} at the desk`).orders[0]
    if (!hit || hit.order_no !== no) throw new Error(`${what}: the desk does not find ${no}`)
    return hit.id
  }
  orders.ok = await ours(await push(`${SHOP}-1`, [{ ref: 'g-1', code: 'T1', name: 'Lemon tea', qty: 2, unit_price: 8500 }], 17000), 'the first')
  orders.short = await ours(await push(`${SHOP}-2`, [{ ref: 'g-1', code: 'T1', name: 'Lemon tea', qty: 1, unit_price: 8500 }], 8450), 'the second')
  orders.unm = await ours(await push(`${SHOP}-3`, [{ ref: 'g-1', code: 'T1', name: 'Lemon tea', qty: 1, unit_price: 8500 },
    { ref: 'g-9', name: '椰子冻 Coco jelly', qty: 2, unit_price: 5500 }], 19500), 'the third')
  await desk.reload()
  const pushes = desk.locator(tid('pp-pushes'))
  await pushes.locator(`tr[data-no="${SHOP}-3"]`).waitFor()
  await pushes.locator(`tr[data-no="${SHOP}-2"] ${tid('pp-diff')}`).filter({ hasText: '0.50' }).waitFor()
  await pushes.locator(`tr[data-no="${SHOP}-3"] ${tid('pp-unm')}`).waitFor()
  // the shops' "today" comes with a second request, after the list's: wait
  // for it rather than read what is there when the rows show
  const today = desk.locator(`${tid('pp-shops')} tr[data-platform="${grab.name}"] ${tid('pp-today')}`)
  await until('today: 3 张', async () => (await today.textContent()) === '3 张')
  await desk.click(`${tid('pp-what')} [data-what="mismatch"]`)
  await until('only the short one', async () => (await pushes.locator('tbody tr[data-no]').count()) === 1 &&
    await pushes.locator(`tr[data-no="${SHOP}-2"]`).count() === 1)
  await desk.click(`${tid('pp-what')} [data-what="all"]`)
  await desk.locator(`${tid('pp-unmatched')} tr[data-ref="g-9"]`).waitFor()
  await until('all three', async () => (await pushes.locator('tbody tr[data-no]').count()) === 3)
  // a slow answer for the filter before does not cover the one picked
  // after it (review a8647ba G-2)
  const slow = /platform-pushes\?what=mismatch/
  await desk.route(slow, async r => { await new Promise(res => setTimeout(res, 1500)); await r.continue() })
  await desk.click(`${tid('pp-what')} [data-what="mismatch"]`)
  await desk.click(`${tid('pp-what')} [data-what="all"]`)
  await desk.waitForTimeout(2500)
  expect(await pushes.locator('tbody tr[data-no]').count(), 3, 'all three after a slow 金额不符')
  await desk.unroute(slow)
  await shot(desk, 'opf03-pushes')
  step('three pushed: listed with 差 ₱0.50 and 1 行未对应, today 3, 金额不符 filter (a slow answer of it not shown over 全部), the item on 未对应商品')
})

await part('the order desk: where it came from, the amount that differs, the line not matched', async () => {
  await desk.goto(BASE + `/merchant/orders?order=${orders.short}`)
  await desk.locator(tid('pb-push')).filter({ hasText: PARTNER }).waitFor()
  await desk.locator(tid('pb-mismatch')).filter({ hasText: '0.50' }).waitFor()
  await shot(desk, 'opf04-order-mismatch')
  // the difference taken back once: the button goes, nothing to take twice (review a8647ba G-1)
  await desk.click(tid('pb-deduct-diff'))
  expect(await desk.locator(tid('pb-amount')).inputValue(), '0.5', 'the form filled with the difference')
  await desk.fill(tid('pb-reason'), '平台少付')
  await desk.click(tid('pb-save'))
  await desk.locator(tid('pb-deducted')).filter({ hasText: '0.50' }).waitFor()
  expect(await desk.locator(tid('pb-deduct-diff')).count(), 0, 'no difference left to deduct')
  await desk.goto(BASE + `/merchant/orders?order=${orders.unm}`)
  await desk.locator(tid('pb-unmatched')).filter({ hasText: '椰子冻 Coco jelly' }).waitFor()
  await desk.locator(tid('line-unmatched')).first().waitFor()
  expect(await desk.locator(tid('pb-mismatch')).count(), 0, 'no difference on the third')
  await shot(desk, 'opf05-order-unmatched')
  await desk.click(tid('pb-go-match'))
  await desk.waitForURL(u => u.pathname === '/merchant/open-api' && u.searchParams.get('tab') === 'platforms')
  step('order desk: 来源 the partner, the platform’s amount and 差 ₱0.50, taken back once; the line marked 未对应 with 去对上')
})

await part('the item matched to ours: the order’s line is ours, the number known', async () => {
  const row = desk.locator(`${tid('pp-unmatched')} tr[data-ref="g-9"]`)
  await row.locator(tid('pp-pick')).selectOption(String(jelly.id))
  await row.locator(tid('pp-match')).click()
  await desk.locator(tid('pp-notice')).filter({ hasText: '椰子冻' }).waitFor()
  await desk.locator(`${tid('pp-maps')} tr[data-ref="g-9"]`).waitFor()
  expect(await desk.locator(`${tid('pp-unmatched')} tr[data-ref]`).count(), 0, 'nothing left to match')
  await shot(desk, 'opf06-matched')
  await desk.goto(BASE + `/merchant/orders?order=${orders.unm}`)
  await desk.locator(tid('pb-push')).waitFor()
  expect(await desk.locator(tid('pb-unmatched')).count(), 0, 'the banner gone')
  expect(await desk.locator(tid('line-unmatched')).count(), 0, 'the line ours')
  step('matched: 未对应商品 empty, g-9 known, the order’s line is 椰子冻 now')
})

await part('对账 lists the pushed order whose amount differs', async () => {
  await desk.goto(BASE + '/merchant/reconcile')
  const list = desk.locator(tid('rc-push-mismatch'))
  await list.locator('tr[data-order]').first().waitFor()
  expect(await list.locator('tr[data-order]').count(), 1, 'one that differs')
  await shot(desk, 'opf07-reconcile')
  step('对账: 平台推单金额不符 lists the one order')
})

await part('an order the store delivers itself: refused until the owner turns it on, then with its address, number and fee', async () => {
  // docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5 (mockups 02, 04)
  const ship = { platform_order_no: `${SHOP}-5`, shop_ref: SHOP, customer: { name: 'A***' },
    items: [{ ref: 'g-1', code: 'T1', name: 'Lemon tea', qty: 1, unit_price: 8500 }],
    delivery: { by: 'store', address: { line: 'Ayala Ave 6789, Makati', unit: '12F', note: '前台代收' },
      recipient: { name: 'Ana', phone: '+639171234567', phone_pin: '8841' }, fee: 4900 }, customer_paid: 13400 }
  let r = await platform('POST', '/orders', ship)
  if (r.status !== 422 || r.body?.error?.code !== 'STORE_DELIVERY_OFF') throw new Error('pushed while it is off: ' + JSON.stringify(r))
  await desk.goto(BASE + '/merchant/open-api?tab=platforms')
  const row = desk.locator(`${tid('pp-shops')} tr[data-platform="${grab.name}"]`)
  await row.locator(tid('pp-ship-text')).filter({ hasText: '不接' }).waitFor()
  await desk.locator(tid('pp-ship-hint')).waitFor()
  await row.locator(tid('pp-ship')).check()
  await row.locator(tid('pp-ship-text')).filter({ hasText: /^接$/ }).waitFor()
  await shot(desk, 'opf11-store-delivery-on')
  expect(must(await platform('GET', `/stores/${SHOP}/status`), 'the status').data.store_delivery, true, 'the platform reads it is on')
  // 85.00 + 49.00 the fee = 134.00
  r = must(await platform('POST', '/orders', ship), 'the order the store delivers')
  if (r.data.total !== 13400 || r.data.amount_check !== 'ok' || r.data.delivery.by !== 'store' || r.data.delivery.fee !== 4900 || r.data.delivery.status !== 'waiting') {
    throw new Error('the store delivers: ' + JSON.stringify(r.data))
  }
  const hit = must(await api(desk, 'GET', `${B}/order-lookup?q=${r.data.order_id}`), 'it at the desk').orders[0]
  await desk.goto(BASE + `/merchant/orders?order=${hit.id}`)
  await desk.locator(tid('platform-block')).filter({ hasText: '商家配送' }).waitFor()
  await desk.locator(tid('detail-address')).filter({ hasText: 'Ayala Ave 6789' }).waitFor()
  await desk.locator(tid('od-phone')).filter({ hasText: '0917 123 4567' }).waitFor()
  await desk.locator(tid('od-phone-pin')).filter({ hasText: '8841' }).waitFor()
  await desk.locator(tid('pb-no-point')).waitFor()
  await shot(desk, 'opf12-store-delivery-order')
  // the platform's own rider has nothing to say of it
  r = await platform('POST', `/orders/${SHOP}-5/rider`, { status: 'assigned', rider_name: 'Ben' })
  if (r.status !== 409 || r.body?.error?.code !== 'NOT_PLATFORM_DELIVERY') throw new Error('a rider update of an order the store delivers: ' + JSON.stringify(r))
  step('the store delivers: 422 while off, the owner’s switch, 134.00 with the fee, the address, the number and its 转接码 at the desk')
})

await part('the platform changes that order’s address and fee: the desk has the new address, the one before and the change by the platform', async () => {
  // docs/PLATFORM_ORDER_CHANGES_DESIGN.md §6: a new fee comes with what the customer paid
  let r = await platform('PATCH', `/orders/${SHOP}-5/delivery`, { fee: 6900 })
  if (r.status !== 422 || r.body?.error?.details?.field !== 'customer_paid') throw new Error('a fee without what was paid: ' + JSON.stringify(r))
  r = await platform('PATCH', `/orders/${SHOP}-1/delivery`, { address: { unit: '3F' } })
  if (r.status !== 409 || r.body?.error?.code !== 'NOT_STORE_DELIVERY') throw new Error('the address of an order the store does not deliver: ' + JSON.stringify(r))
  // 85.00 + 69.00 the new fee = 154.00
  r = must(await platform('PATCH', `/orders/${SHOP}-5/delivery`, { address: { line: 'Paseo de Roxas 8747', unit: '3F' }, fee: 6900, customer_paid: 15400,
    reason: '顾客在平台改了地址' }), 'the address changed')
  if (r.data.total !== 15400 || r.data.amount_check !== 'ok' || r.data.delivery.fee !== 6900 || !r.data.delivery.changed_at) {
    throw new Error('the address changed: ' + JSON.stringify(r.data))
  }
  await desk.reload()
  await desk.locator(tid('detail-address')).filter({ hasText: 'Paseo de Roxas 8747' }).waitFor()
  await desk.locator(tid('old-address')).filter({ hasText: 'Ayala Ave 6789' }).waitFor()
  await desk.locator(tid('changed-place')).click()
  const row = desk.locator(`${tid('change-log')} ${tid('change-row')}[data-action="order.details_changed"]`).first()
  await row.filter({ hasText: '外卖平台' }).filter({ hasText: grab.name }).waitFor()
  await row.locator(tid('change-diff')).filter({ hasText: 'Paseo de Roxas 8747' }).waitFor()
  await row.locator(tid('change-money')).filter({ hasText: '₱49' }).filter({ hasText: '₱69' }).waitFor()
  await row.filter({ hasText: '顾客在平台改了地址' }).waitFor()
  await shot(desk, 'opf13-platform-address-change')
  step('the platform changed the address: 154.00 with the new fee; the desk shows the new address, the one before, and the change as the platform’s')
})

await part('the platform’s rider in full, and another rider for a packed order: who comes, who came before, 知道了 at the desk', async () => {
  // docs/PLATFORM_ORDER_CHANGES_DESIGN.md §8 (mockup 03): the first order, which the platform's rider collects
  const eta = new Date(Date.now() + 12 * 60000).toISOString()
  let r = must(await platform('POST', `/orders/${SHOP}-1/rider`, { status: 'assigned', rider_ref: 'R-7', rider_name: 'Pedro S.', rider_phone: '+639170000007',
    plate: 'NAB 1234', eta }), 'the rider assigned')
  expect(r.data.rider_status, 'assigned', 'the rider’s status')
  await desk.goto(BASE + `/merchant/orders?order=${orders.ok}`)
  await desk.locator(tid('pb-rider')).filter({ hasText: 'Pedro S.' }).filter({ hasText: 'R-7' }).waitFor()
  await desk.locator(tid('pb-rider-eta')).waitFor()
  await desk.locator(tid('pb-rider-plate')).filter({ hasText: 'NAB 1234' }).waitFor()
  await desk.locator(tid('pb-rider-phone')).filter({ hasText: '+639170000007' }).waitFor()
  expect(await desk.locator(tid('pb-rider-was')).count(), 0, 'no rider before the first')
  // the store makes and packs it; the platform takes Pedro off and sends Juan: the bag is waiting, the desk is told
  let o = must(await api(desk, 'GET', `/merchant/orders/${orders.ok}`), 'the order')
  if (o.acceptance_status !== 'accepted') o = must(await api(desk, 'POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version }), 'accepted')
  for (const it of o.items.filter(i => i.needs_prep)) o = must(await api(desk, 'POST', `/kitchen/items/${it.id}/ready`, {}), 'made')
  o = must(await api(desk, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version }), 'packed')
  expect(o.fulfillment_status, 'awaiting_pickup', 'packed and waiting')
  r = must(await platform('POST', `/orders/${SHOP}-1/rider`, { status: 'unassigned' }), 'the rider dropped it')
  expect(r.data.rider_status, 'unassigned', 'the rider’s status')
  must(await platform('POST', `/orders/${SHOP}-1/rider`, { status: 'assigned', rider_ref: 'R-9', rider_name: 'Juan D.', plate: 'XYZ 987' }), 'another rider')
  await desk.goto(BASE + '/merchant/orders')
  const bar = desk.locator(`${tid('rider-swap-bar')}[data-order="${o.public_no}"]`)
  await bar.filter({ hasText: 'Juan D.' }).filter({ hasText: 'XYZ 987' }).filter({ hasText: 'Pedro S.' }).waitFor()
  await shot(desk, 'opf14-rider-swap-bar')
  await bar.locator(tid('rider-swap-ok')).click()
  await bar.waitFor({ state: 'detached' })
  await desk.goto(BASE + `/merchant/orders?order=${orders.ok}`)
  await desk.locator(tid('pb-rider')).filter({ hasText: 'Juan D.' }).locator(tid('pb-rider-swapped')).waitFor()
  await desk.locator(tid('pb-rider-was')).filter({ hasText: 'Pedro S.' }).filter({ hasText: 'NAB 1234' }).waitFor()
  expect(await desk.locator(`${tid('pb-rider-log')} [data-status]`).count(), 3, 'the rider’s steps')
  await desk.locator(tid('hand-to')).filter({ hasText: 'Juan D.' }).waitFor()
  await desk.locator(tid('hand-not')).filter({ hasText: 'Pedro S.' }).waitFor()
  expect(await desk.locator(tid('rider-swap-bar')).count(), 0, 'the bar after 知道了')
  await shot(desk, 'opf15-rider-swapped')
  // Juan takes it: handed over as staff would tap it; nothing left to mind
  must(await platform('POST', `/orders/${SHOP}-1/rider`, { status: 'picked_up', rider_ref: 'R-9', rider_name: 'Juan D.' }), 'picked up')
  o = must(await api(desk, 'GET', `/merchant/orders/${orders.ok}`), 'the order after pickup')
  expect(o.fulfillment_status, 'picked_up', 'handed over')
  step('the rider in full: Pedro S. R-7 with plate, number and when due; packed, then Juan D. instead: the desk is told once, 知道了, 原来 Pedro S. kept, 交给 Juan D.')
})

await part('the platform changes an order it pushed, then credits the store: told in red at the desk, 知道了, the change and the credit on the order', async () => {
  // docs/PLATFORM_ORDER_CHANGES_DESIGN.md §7: pushed 2 × 85.00 = 170.00 with its line's number, changed to 3 × 85.00 = 255.00
  const line = qty => [{ line_ref: 'L1', ref: 'g-1', code: 'T1', name: 'Lemon tea', qty, unit_price: 8500 }]
  let r = must(await platform('POST', '/orders', { platform_order_no: `${SHOP}-6`, shop_ref: SHOP, customer: { name: 'B***' }, items: line(2),
    customer_paid: 17000 }), 'an order with its lines numbered')
  expect(r.data.revision, 1, 'pushed at version 1')
  const hit = must(await api(desk, 'GET', `${B}/order-lookup?q=${r.data.order_id}`), 'it at the desk').orders[0]
  const o = must(await api(desk, 'GET', `/merchant/orders/${hit.id}`), 'the order')
  // a change says each line's number, and who delivers stays
  r = await platform('PUT', `/orders/${SHOP}-6`, { revision: 2, reason: '顾客加了一杯', customer_paid: 25500,
    items: [{ ref: 'g-1', code: 'T1', name: 'Lemon tea', qty: 3, unit_price: 8500 }] })
  if (r.status !== 422 || r.body?.error?.code !== 'LINE_REF_NEEDED') throw new Error('a change without line numbers: ' + JSON.stringify(r))
  r = must(await platform('PUT', `/orders/${SHOP}-6`, { revision: 2, reason: '顾客加了一杯', items: line(3), customer_paid: 25500 }), 'the order changed')
  if (r.data.total !== 25500 || r.data.revision !== 2 || r.data.amount_check !== 'ok' || r.data.replayed) throw new Error('changed: ' + JSON.stringify(r.data))
  await desk.goto(BASE + '/merchant/orders')
  const bar = desk.locator(`${tid('platform-change-bar')}[data-order="${o.public_no}"]`)
  await bar.filter({ hasText: '顾客加了一杯' }).filter({ hasText: 'Lemon tea ×1' }).filter({ hasText: '₱170' }).filter({ hasText: '₱255' }).waitFor()
  await shot(desk, 'opf16-platform-change-bar')
  await bar.locator(tid('platform-change-ok')).click()
  await bar.waitFor({ state: 'detached' })
  await desk.goto(BASE + `/merchant/orders?order=${hit.id}`)
  await desk.locator(`${tid('pb-changes')} [data-revision="2"]`).filter({ hasText: '顾客加了一杯' }).filter({ hasText: '₱255' }).waitFor()
  expect(await desk.locator(tid('platform-change-bar')).count(), 0, 'the bar after 知道了')
  // the same version again, whatever it says, changes nothing
  r = must(await platform('PUT', `/orders/${SHOP}-6`, { revision: 2, reason: '重发', items: line(5), customer_paid: 42500 }), 'the same version again')
  if (!r.data.replayed || r.data.total !== 25500) throw new Error('the same version again: ' + JSON.stringify(r.data))
  // a credit: the order stays 255.00, the store is owed 20.00 more
  const payout = r.data.payout
  r = must(await platform('POST', `/orders/${SHOP}-6/adjustments`, { kind: 'credit', amount: 2000, reason: '平台活动返还', ref: 'C-1' }), 'the credit')
  if (r.data.credited !== 2000 || r.data.total !== 25500 || r.data.payout !== payout + 2000) throw new Error('credited: ' + JSON.stringify(r.data))
  r = await platform('POST', `/orders/${SHOP}-6/adjustments`, { kind: 'credit', amount: 2500, reason: '平台活动返还', ref: 'C-1' })
  if (r.status !== 409 || r.body?.error?.code !== 'IDEMPOTENCY_CONFLICT') throw new Error('the credit’s number with another amount: ' + JSON.stringify(r))
  await desk.reload()
  await desk.locator(tid('pb-credited')).filter({ hasText: '₱20' }).waitFor()
  await desk.locator(tid('platform-block')).filter({ hasText: '平台活动返还' }).waitFor()
  await shot(desk, 'opf17-platform-change-credit')
  step('the platform changed its order: 170.00 → 255.00, the desk told in red until 知道了, the change kept on the order; the same version again changed nothing; a credit of 20.00 on the order, its number not taken twice')
})

await part('the platform: 平台推单 numbers and the order as it came; the partner’s page; a callback; paused', async () => {
  await admin.goto(BASE + '/admin/open-api?tab=pushes')
  const row = admin.locator(`${tid('opp-summary')} tr[data-partner="${PARTNER}"]`)
  // three, the one the store delivers, and the one its platform changed
  await until('5 pushed, 1 differs', async () => {
    await admin.click(`.tabs [data-hours="24"]`)
    return (await row.locator(tid('opp-pushed')).textContent()).startsWith('5') && (await row.locator(tid('opp-mismatch')).textContent()).trim() === '1'
  })
  await row.click()
  await admin.locator(`${tid('opp-list')} tr[data-no="${SHOP}-3"]`).click()
  const drawer = admin.locator(tid('opp-push'))
  await drawer.locator(`${tid('opp-lines')} tr[data-matched="later"]`).waitFor()
  await drawer.locator(tid('opp-body')).filter({ hasText: 'Coco jelly' }).waitFor()
  await shot(admin, 'opf08-admin-push')
  await admin.keyboard.press('Escape')
  // the order its platform changed: the version it stands at, the change as it came, the credit
  await admin.locator(`${tid('opp-list')} tr[data-no="${SHOP}-6"]`).click()
  await drawer.locator(tid('opp-revision')).filter({ hasText: '2' }).waitFor()
  await drawer.locator(`${tid('opp-revision-row')}[data-revision="2"]`).filter({ hasText: '顾客加了一杯' }).waitFor()
  await drawer.locator(tid('opp-credits')).filter({ hasText: 'C-1' }).filter({ hasText: '平台活动返还' }).waitFor()
  await admin.keyboard.press('Escape')

  // an item sold out: the partner is told, signed
  must(await api(desk, 'PATCH', `${B}/items/${tea.id}`, { sold_out: true }), 'sold out')
  const g = await until('item.sold_out', async () => got.find(x => x.body?.type === 'item.sold_out'), 20000)
  if (!signedBy(g, cbSecret) || g.body.shop_ref !== SHOP) throw new Error('item.sold_out: ' + g.raw)

  await admin.goto(BASE + '/admin/open-partners')
  await admin.locator(`${tid('op-list')} tr[data-partner="${PARTNER}"]`).click()
  await admin.locator(`${tid('op-mismatch')} tr[data-no="${SHOP}-2"]`).waitFor()
  await admin.locator(`${tid('op-callbacks')} tr[data-type="item.sold_out"][data-status="ok"]`).waitFor()
  await shot(admin, 'opf09-admin-partner')
  await admin.fill(tid('op-reason'), '对接方要求暂停')
  await admin.click(tid('op-pause'))
  await admin.locator(`${tid('op-list')} tr[data-partner="${PARTNER}"] ${tid('op-state')}`).filter({ hasText: '已暂停' }).waitFor()
  const r = await platform('POST', '/orders', { platform_order_no: `${SHOP}-4`, shop_ref: SHOP, items: [{ ref: 'g-1', code: 'T1', name: 'Lemon tea', qty: 1, unit_price: 8500 }] })
  if (r.status < 400) throw new Error('a paused partner pushed: ' + r.status)
  step('平台推单: 5 pushed, 1 differs, the order as it came with its line matched later; the changed order with its version, what came and its credit; item.sold_out signed and listed; paused, refused')
})

await part('额度规则: the partner’s own limit for pushes, from its page', async () => {
  await admin.locator(`${tid('op-list')} tr[data-partner="${PARTNER}"]`).click()
  const pid = await until('its id', async () => new URL(admin.url()).searchParams.get('id'))
  await admin.click(tid('op-limits'))
  await admin.locator(tid('ol-partner-defaults')).locator('tr[data-layer="push"]').waitFor()
  expect(await admin.inputValue(tid('ol-scope')), 'partner', 'the scope')
  expect(await admin.inputValue(tid('ol-layer')), 'push', 'the layer')
  await admin.fill(tid('ol-rate'), '5')
  await admin.fill(tid('ol-burst'), '10')
  await admin.fill(tid('ol-note'), '先试 5 单每秒')
  await admin.click(tid('ol-save'))
  await admin.locator(`${tid('ol-rules')} tr[data-rule="partner:${pid}:push"]`).filter({ hasText: PARTNER }).waitFor()
  await shot(admin, 'opf10-partner-limit')
  step('额度规则: the partner’s defaults listed; its own 推单 5 / 10 from 单独调')
})

receiver.close()
await browser.close()
if (errors.length) { console.log(errors.join('\n')); if (!SOFT) process.exit(1) }
if (failed.length) { console.log(`${failed.length} of ${parts} parts failed: ${failed.join('; ')}`); process.exit(1) }
console.log('open platform pushes: all good')
})().catch(e => { console.error(e); process.exit(1) })
