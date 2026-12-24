// A 商家拼单 sent to the fan groups, and running the groups, in a real browser
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ10, SJ13; the pre-order relays of
// docs/CUSTOMER_GROUP_DESIGN.md §10.5 became these, Q8): the owner starts one
// to everyone's own address (卤肉饭 and 冰柠檬茶 only, 3 orders at most) and,
// from its share sheet, "发到粉丝群" opens 发福利 with it picked: it cannot be
// scheduled, the group can take it, it is sent and listed. A member who joins
// the group sees its card (where and when, the deadline counted down, 0
// orders, room for 3), taps 我也要, orders on its page to her own address and
// gets 取餐号 01; the card then says so and has 1 order. The perks page links
// to the run's page; ending the card there is refused (a run ends on its
// page); closed now on its page, the card reads 已截单 · 1 单 with nothing
// to tap. The desk downloads a poster and turns on the code under receipts,
// which the run order's receipt prints; the numbers compare members ordering
// again; the platform's joining gift alerts open.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-run-perk.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  // the browser's clock is not the store's (Manila): the card says the store's times
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'UTC', deviceScaleFactor: 2, acceptDownloads: true })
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
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const call = (page, method, path, data, session = 'staff') =>
  page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'X-Session': session } })
const api = async (page, method, path, data, session = 'staff') => {
  const r = await call(page, method, path, data, session)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
const stamp = Date.now() % 100000
// tomorrow at noon, Manila time
const day = new Date(Date.now() + 8 * 3600e3 + 86400e3).toISOString().slice(0, 10)

// ---- the platform: no night hours for this run, room for the offers ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/group-rules', undefined, 'admin')
await api(admin, 'PUT', '/admin/community/group-rules', { ...rulesBefore, quiet_from: 0, quiet_to: 0, offers_day: 6 }, 'admin')
let owner, bid, run

try {
// ---- the owner: a fresh group, and a run to everyone's own address ----
owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const sf = await api(owner, 'GET', '/stores/makati?lang=zh')
bid = sf.branch.id
for (const g of (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.filter(x => x.status === 'active')) {
  await api(owner, 'POST', `/merchant/branches/${bid}/groups/${g.id}/dissolve`, {})
}
const gid = (await api(owner, 'POST', `/merchant/branches/${bid}/groups`, { name: `拼单群 e2e${stamp}`, speak: 'all', slow_secs: 0, is_default: true })).id
const code = (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.find(g => g.id === gid).code
const item = (name) => { const it = sf.categories.flatMap(c => c.items).find(i => i.name === name); expect(it, 'the demo store sells ' + name); return it }
const rice = item('卤肉饭'), tea = item('冰柠檬茶')
const note = `周五午市 e2e${stamp}`
run = await api(owner, 'POST', `/merchant/branches/${bid}/group-runs`, { mode: 'own', serve_at: `${day}T12:00:00+08:00`, max_orders: 3,
  items: [{ item_id: rice.id }, { item_id: tea.id, cap: 5 }], note })

// its share sheet: "发到粉丝群" opens 发福利 with it picked
await owner.goto(`${BASE}/merchant/group-runs?id=${run.id}`)
await owner.click(tid('gr-share'))
await owner.click(tid('gr-share-groups'))
await owner.waitForURL(u => u.pathname === '/merchant/groups/perks' && u.searchParams.get('tab') === 'run')
await owner.waitForSelector(`${tid('pkf-run')}.on[data-id="${run.id}"]`)
await owner.waitForSelector(`${tid('gpk-group')}[data-id="${gid}"] input:checked`)
const shown = owner.locator(`.gpk-preview ${tid('perk')}[data-kind=run]`)
await shown.waitFor()
expect((await shown.locator(tid('perk-run-title')).innerText()).includes('12:00 送到各自地址'), 'the card: when and where')
expect((await shown.locator(tid('perk-run-left')).innerText()).includes('11:00 截单'), 'the card: its deadline, on the store\'s clock')
expect(await owner.locator(tid('gpk-later')).count() === 0, 'a group order cannot be scheduled')
await owner.fill(tid('pkf-note'), '要的点卡片')
await owner.click(tid('gpk-check-btn'))
await owner.waitForSelector(`${tid('gpk-checks')}.ok`)
await shot(owner, 'grp-01-perk-form')
await owner.click(tid('gpk-send'))
await owner.waitForSelector(`${tid('gpk-note')}:has-text("已发到 1 个群")`)
await owner.waitForSelector(`${tid('gpk-row')}[data-kind=run]:has-text("送到各自地址")`)
step('发到粉丝群 from the run\'s share sheet: 发福利 has it picked, it cannot be scheduled; checked, sent, listed')

// ---- a member joins: the card, then 我也要 to her own address ----
const cust = await open({ width: 390, height: 844 })
const custPhone = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
await cust.goto(`${BASE}/g/${code}?from=qr`)
await cust.click(tid('gj-join'))
await cust.waitForURL(u => u.pathname === '/account/login')
await cust.fill(tid('login-phone'), custPhone)
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
// back from signing in to join, the customer is put in without a second tap
await cust.waitForURL(/\/groups\/\d+$/)
const groupUrl = cust.url()
const card = cust.locator(`${tid('perk')}[data-kind=run][data-code="${run.code}"]`).first()
await card.waitFor({ timeout: 40000 })
const count0 = await card.locator(tid('perk-run-count')).innerText()
expect(count0.includes('已有 0 单') && count0.includes('还能接 3 单'), `no orders, room for 3: ${count0}`)
expect((await card.locator(tid('perk-run-left')).innerText()).includes('还剩'), 'the deadline counted down')
await shot(cust, 'grp-02-group-card')
await card.locator(tid('perk-run-go')).click()
await cust.waitForURL(u => u.pathname === `/go/${run.code}`)
await api(cust, 'POST', '/customer/addresses', { contact_name: '安妮', phone: '+63' + custPhone, place_name: 'Ayala Triangle Tower',
  lat: sf.branch.lat + 0.004, lng: sf.branch.lng + 0.003, unit: '18F' }, 'customer')
await cust.click(tid('rnp-go'))
await cust.waitForURL(u => u.searchParams.get('run') === run.code)
await cust.waitForSelector(tid('run-banner'))
await cust.click('.item:has-text("卤肉饭") .stepper button.fill')
await cust.click(tid('go-checkout-bar'))
await cust.waitForURL(u => /\/checkout$/.test(u.pathname) && u.searchParams.get('run') === run.code)
await cust.waitForSelector(tid('checkout-run'))
expect(await cust.locator(tid('service-toggle')).count() === 0 && await cust.locator(tid('when-now')).count() === 0, 'the way and the time are the run\'s')
await cust.locator(`${tid('place-order')}:not(.off)`).waitFor()
await shot(cust, 'grp-03-checkout')
await cust.click(tid('place-order'))
await cust.waitForURL(u => u.pathname.startsWith('/o/'))
await cust.waitForSelector(tid('order-run'))
expect((await cust.innerText(tid('order-run-no'))).includes('01'), 'the 取餐号 01')
step('a member joins the group: the card says 12:00 to each one\'s address, the deadline, 0 orders and room for 3; 我也要 → its page → her order, 取餐号 01')

// ---- the card has her order ----
await cust.goto(groupUrl)
const after = cust.locator(`${tid('perk')}[data-kind=run][data-code="${run.code}"]`).first()
await after.locator(tid('perk-run-mine')).waitFor({ timeout: 40000 })
expect((await after.locator(tid('perk-run-mine')).innerText()).includes('01'), 'her number on the card')
expect((await after.locator(tid('perk-run-count')).innerText()).includes('已有 1 单'), 'one order')
await shot(cust, 'grp-04-card-mine')
step('back in the group the card has 1 order and her 取餐号 01')

// ---- the perks page: its row links to the run's page; the card ends with the run ----
await owner.reload()
const row = owner.locator(`${tid('gpk-row')}[data-kind=run]:has-text("送到各自地址")`).first()
await row.waitFor()
const perkId = (await api(owner, 'GET', `/merchant/branches/${bid}/group-perks?brand=0`)).perks.find(p => p.kind === 'run' && p.run?.id === run.id).id
const end = await call(owner, 'POST', `/merchant/branches/${bid}/group-perks/${perkId}/end`, {})
expect(end.status() === 409 && (await end.text()).includes('RUN_PERK_ENDS'), `a run's card is not ended on its own: ${end.status()}`)
await row.locator(tid('gpk-run-page')).click()
await owner.waitForURL(u => u.pathname === '/merchant/group-runs' && u.searchParams.get('id') === String(run.id))
await owner.click(tid('gr-close'))
await owner.waitForSelector(`${tid('gr-row')}:has-text("送到各自地址") >> nth=0`)
await cust.reload()
const ended = cust.locator(`${tid('perk')}[data-kind=run][data-code="${run.code}"][data-state=ended]`).first()
await ended.waitFor({ timeout: 40000 })
expect((await ended.locator(tid('perk-run-ended')).innerText()).includes('已截单 · 1 单'), 'the card: closed with its 1 order')
expect(await ended.locator(tid('perk-run-go')).count() === 0, 'nothing to tap once closed')
await shot(cust, 'grp-05-card-closed')
await owner.goto(`${BASE}/merchant/groups/perks?tab=run`)
await owner.waitForSelector(`${tid('gpk-row')}[data-kind=run][data-state=ended]:has-text("送到各自地址")`)
step('the perks page links to the run\'s page; its card is not ended alone; closed there, the card reads 已截单 · 1 单 and the list ended')

// ---- the desk: a poster, and the code under receipts ----
await owner.goto(`${BASE}/merchant/groups?g=${gid}`)
await owner.waitForSelector(tid('gd-poster-a5'))
const [poster] = await Promise.all([owner.waitForEvent('download'), owner.click(tid('gd-poster-a5'))])
expect(/group-.*-a5\.png$/.test(poster.suggestedFilename()), `the poster: ${poster.suggestedFilename()}`)
await poster.saveAs(`${SHOTS}/grp-06-poster-a5.png`)
await owner.check(tid('gd-receipt-qr'))
await shot(owner, 'grp-07-desk-receipt')
const rc = await api(owner, 'GET', `/merchant/branches/${bid}/group-receipt?brand=0`)
expect(rc.code, `the receipt's code: ${JSON.stringify(rc)}`)
const orders = (await api(owner, 'GET', `/merchant/branches/${bid}/group-runs/${run.id}/orders`)).orders
await owner.goto(`${BASE}/ticket/${orders[0].order_id}`)
await owner.waitForSelector(`${tid('ticket-group')} img`)
await shot(owner, 'grp-08-ticket')
step(`the desk downloads the A5 poster and turns on the code under receipts; the receipt of order ${orders[0].public_no} prints it`)

// ---- the numbers: members ordering again against the others ----
await owner.goto(`${BASE}/merchant/groups/plan`)
await owner.waitForSelector(tid('gpl-again'))
step('the numbers compare members ordering again with the others')

// ---- the platform: joining gift alerts ----
await admin.goto(`${BASE}/admin/community/groups?tab=alerts`)
await admin.waitForSelector(tid('cyg-alerts'))
await shot(admin, 'grp-09-gift-alerts')
step('the platform\'s joining gift alerts open')

// the store's phone: the group order's tab in one column
await owner.setViewportSize({ width: 390, height: 844 })
await owner.goto(`${BASE}/merchant/groups/perks?tab=run`)
await owner.waitForSelector(tid('pkf-runs'))
await shot(owner, 'grp-10-perk-phone')
} finally {
  await api(admin, 'PUT', '/admin/community/group-rules', rulesBefore, 'admin').catch(() => null)
  if (owner && run) await call(owner, 'POST', `/merchant/branches/${bid}/group-runs/${run.id}/cancel`, { reason: 'e2e' }).catch(() => null)
}

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('group orders in the groups: all good')
})().catch(e => { console.error(e); process.exit(1) })
