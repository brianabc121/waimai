// Pre-order relays and running the groups in a real browser
// (docs/CUSTOMER_GROUP_DESIGN.md, third batch): the owner writes a relay on
// 发福利 (two goods without choices, pickup at one of the store's times, at
// most three) and checks the group can take it; a member picks how many on
// its card and lands on the checkout with the relay's time and service kept;
// the order is placed, the card's list shows "安** · …" and what is left; the
// stepper stops at what is left; the perks page lists the relay's orders and
// opens one on the orders desk, which says where it came from; the desk
// downloads a poster and turns on the code under receipts, which the receipt
// prints; the numbers compare members ordering again; the platform's
// joining gift alerts open; the relay is ended at the desk.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-relay.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  // the store's times are written as this browser's own: UTC here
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
const api = async (page, method, path, data, session = 'staff') => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'X-Session': session } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
const stamp = Date.now() % 100000
// a datetime-local field of the relay on the store's clock (Manila, UTC+8 with
// no summer time), whatever the browser's is (review 5b80f72 F10b-13)
const local = (d) => new Date(new Date(d).getTime() + 8 * 3600_000).toISOString().slice(0, 16)

// ---- the platform: no night hours for this run, room for the offers ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/group-rules', undefined, 'admin')
await api(admin, 'PUT', '/admin/community/group-rules', { ...rulesBefore, quiet_from: 0, quiet_to: 0, offers_day: 6 }, 'admin')

try {
// ---- the owner: a fresh group; two goods without choices and a time the store takes ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const sf = await api(owner, 'GET', '/stores/makati')
const bid = sf.branch.id
for (const g of (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.filter(x => x.status === 'active')) {
  await api(owner, 'POST', `/merchant/branches/${bid}/groups/${g.id}/dissolve`, {})
}
const gid = (await api(owner, 'POST', `/merchant/branches/${bid}/groups`, { name: `接龙群 e2e${stamp}`, speak: 'all', slow_secs: 0, is_default: true })).id
const code = (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.find(g => g.id === gid).code
const plain = sf.categories.flatMap(c => c.items).filter(i => i.pickup_available !== false && !(i.groups ?? []).some(g => g.min_select > 0))
expect(plain.length >= 2 && sf.slots.length >= 4, `goods without choices and the store's times: ${plain.length}, ${sf.slots.length}`)
const serve = sf.slots[3]
const ends = Date.now() + 20 * 60_000
expect(Date.parse(serve) > ends, 'the time it is served comes after the deadline')

await owner.goto(`${BASE}/merchant/groups/perks?tab=relay&g=${gid}`)
await owner.waitForSelector(`${tid('gpk-group')}[data-id="${gid}"] input:checked`)
const title = `周五午市 · 限量 e2e${stamp}`
await owner.fill(tid('pkf-title'), title)
await owner.click(tid('pkf-add-good'))
await owner.waitForSelector(tid('card-picker'))
for (const it of plain.slice(0, 2)) await owner.click(`${tid('card-pick')}[data-kind=item][data-id="${it.id}"]`)
await owner.click(tid('card-send'))
await owner.waitForSelector(`${tid('pkf-good')} >> nth=1`)
await owner.click(tid('pkf-service-pickup'))
await owner.fill(tid('pkf-serve'), local(serve))
await owner.fill(tid('pkf-ends'), local(ends))
await owner.fill(tid('pkf-cap'), '3')
await owner.fill(tid('pkf-note'), '要的接龙')
expect(await owner.locator(tid('gpk-later')).count() === 0, 'a relay cannot be scheduled')
await owner.waitForSelector(`.gpk-preview ${tid('perk')}[data-kind=relay] ${tid('relay-good')} >> nth=1`)
await owner.click(tid('gpk-check-btn'))
await owner.waitForSelector(`${tid('gpk-checks')}.ok`)
await shot(owner, 'grl-01-relay-form')
await owner.click(tid('gpk-send'))
await owner.waitForSelector(`${tid('gpk-note')}:has-text("已发到 1 个群")`)
await owner.waitForSelector(`${tid('gpk-row')}[data-kind=relay]:has-text("e2e${stamp}")`)
step('发福利 writes a relay: two goods without choices, pickup at the store\'s time, at most 3; checked, sent, listed')

// ---- a member joins with two: the checkout keeps the relay's time and service ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(`${BASE}/g/${code}?from=qr`)
await cust.click(tid('gj-join'))
await cust.waitForURL(u => u.pathname === '/account/login')
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname === `/g/${code}`)
await cust.click(tid('gj-join'))
await cust.waitForURL(/\/groups\/\d+$/)
const groupUrl = cust.url()
const card = cust.locator(`${tid('perk')}[data-kind=relay]`).first()
await card.waitFor({ timeout: 40000 })
expect((await card.locator(tid('relay-count')).innerText()).includes('还剩 3 份'), 'three left')
await card.locator(tid('relay-plus')).nth(0).click()
await card.locator(tid('relay-plus')).nth(1).click()
await card.locator(`${tid('relay-join')}:has-text("接龙 2 份")`).waitFor()
await shot(cust, 'grl-02-relay-card')
await card.locator(tid('relay-join')).click()
await cust.waitForURL(u => /checkout$/.test(u.pathname) && u.searchParams.has('relay'))
await cust.waitForSelector(`${tid('checkout-relay')}:has-text("e2e${stamp}")`)
expect(await cust.locator(tid('service-toggle')).count() === 0 && await cust.locator(tid('when-now')).count() === 0, 'the service and the time are kept')
await cust.fill('input[autocomplete=name]', '安妮')
await cust.locator(`${tid('place-order')}:not(.off)`).waitFor()
await shot(cust, 'grl-03-checkout')
await cust.click(tid('place-order'))
await cust.waitForURL(/\/o\//)
await cust.waitForSelector(`${tid('relay')}:has-text("e2e${stamp}")`)
step('the member picks two on the card; the checkout keeps the relay\'s pickup time, the order says it came from the relay')

// ---- the card's list; the stepper stops at what is left ----
await cust.goto(groupUrl)
const after = cust.locator(`${tid('perk')}[data-kind=relay]`).first()
await after.locator(`${tid('relay-line')}:has-text("安**")`).waitFor({ timeout: 40000 })
expect((await after.locator(tid('relay-count')).innerText()).includes('已接 2 份'), 'two taken')
await after.locator(tid('relay-plus')).first().click()
expect(await after.locator(tid('relay-plus')).first().isDisabled(), 'no more than what is left')
await shot(cust, 'grl-04-relay-list')
step('the list shows "安** · …" as the member\'s own; one is left and the stepper stops there')

// ---- the perks page lists the relay's orders; one opens on the orders desk ----
await owner.reload()
await owner.waitForSelector(`${tid('gpk-row')}[data-kind=relay]:has-text("e2e${stamp}")`)
await owner.locator(`${tid('gpk-row')}[data-kind=relay]:has-text("e2e${stamp}") ${tid('gpk-orders')}`).click()
await owner.waitForSelector(`${tid('gpk-relay-order')}:has-text("安妮")`)
await shot(owner, 'grl-05-relay-orders')
await owner.locator(`${tid('gpk-relay-order')} a`).first().click()
await owner.waitForURL(u => u.pathname === '/merchant/orders' && u.searchParams.has('order'))
await owner.waitForSelector(`${tid('relay-banner')}:has-text("e2e${stamp}")`)
step('the perks page lists the relay\'s orders; one opens on the orders desk, which says it came from the relay')

// ---- the desk: a poster, and the code under receipts ----
await owner.goto(`${BASE}/merchant/groups?g=${gid}`)
await owner.waitForSelector(tid('gd-poster-a5'))
const [poster] = await Promise.all([owner.waitForEvent('download'), owner.click(tid('gd-poster-a5'))])
expect(/group-.*-a5\.png$/.test(poster.suggestedFilename()), `the poster: ${poster.suggestedFilename()}`)
await poster.saveAs(`${SHOTS}/grl-06-poster-a5.png`)
await owner.check(tid('gd-receipt-qr'))
await shot(owner, 'grl-07-desk-receipt')
const rc = await api(owner, 'GET', `/merchant/branches/${bid}/group-receipt?brand=0`)
expect(rc.code, `the receipt's code: ${JSON.stringify(rc)}`)
const lines = (await api(owner, 'GET', `/merchant/branches/${bid}/group-perks?brand=0`)).perks
const relay = lines.find(p => p.kind === 'relay' && p.question === title)
const orders = (await api(owner, 'GET', `/merchant/branches/${bid}/group-perks/${relay.id}/orders`)).orders
await owner.goto(`${BASE}/ticket/${orders[0].order_id}`)
await owner.waitForSelector(`${tid('ticket-group')} img`)
await shot(owner, 'grl-08-ticket')
step(`the desk downloads the A5 poster and turns on the code under receipts; the receipt of order ${orders[0].public_no} prints it`)

// ---- the numbers: members ordering again against the others ----
await owner.goto(`${BASE}/merchant/groups/plan`)
await owner.waitForSelector(tid('gpl-again'))
step('the numbers compare members ordering again with the others')

// ---- the platform: joining gift alerts ----
await admin.goto(`${BASE}/admin/community/groups?tab=alerts`)
await admin.waitForSelector(tid('cyg-alerts'))
await shot(admin, 'grl-09-gift-alerts')
step('the platform\'s joining gift alerts open')

// ---- the relay ended at the desk: the card says so ----
await owner.goto(`${BASE}/merchant/groups/perks?tab=relay`)
await owner.locator(`${tid('gpk-row')}[data-kind=relay]:has-text("e2e${stamp}") ${tid('gpk-end')}`).click()
await owner.waitForSelector(`${tid('gpk-row')}[data-kind=relay][data-state=ended]:has-text("e2e${stamp}")`)
await cust.reload()
await cust.locator(`${tid('perk')}[data-kind=relay][data-state=ended]`).first().waitFor({ timeout: 40000 })
expect(await cust.locator(`${tid('perk')}[data-kind=relay][data-state=ended] ${tid('relay-join')}`).count() === 0, 'no joining once ended')
step('the relay ended at the desk; the card no longer takes anyone')

// the store's phone: the relay form in one column
await owner.setViewportSize({ width: 390, height: 844 })
await owner.goto(`${BASE}/merchant/groups/perks?tab=relay`)
await owner.waitForSelector(tid('pkf-title'))
await shot(owner, 'grl-10-relay-phone')
} finally {
  await api(admin, 'PUT', '/admin/community/group-rules', rulesBefore, 'admin').catch(() => null)
}

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('group relays: all good')
})().catch(e => { console.error(e); process.exit(1) })
